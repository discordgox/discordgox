package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	discord "github.com/discordgox/discord.go"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/cache"
	"github.com/discordgox/discord.go/formatters"
	"github.com/discordgox/discord.go/gateway"
	"github.com/discordgox/discord.go/types"
)

func TestLoadDotEnvAndConfig(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	content := `# Comment line
DISCORD_TOKEN="Bot secret.test.token"
export DISCORD_GUILD_ID='123456789012345678'
DISCORD_LOG_CHANNEL_ID=987654321098765432
DISCORD_PRIVILEGED_INTENTS=false
DISCORD_LOG_LEVEL=debug
DISCORD_WEBHOOK_PUBLIC_KEY=deadbeef
DISCORD_WEBHOOK_ADDR=:9090
`
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp .env: %v", err)
	}

	// Ensure OS environment overrides .env, and isolated test keys don't leak.
	for _, k := range []string{
		"DISCORD_TOKEN",
		"DISCORD_GUILD_ID",
		"DISCORD_LOG_CHANNEL_ID",
		"DISCORD_PRIVILEGED_INTENTS",
		"DISCORD_LOG_LEVEL",
		"DISCORD_WEBHOOK_PUBLIC_KEY",
		"DISCORD_WEBHOOK_ADDR",
	} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	t.Setenv("DISCORD_LOG_LEVEL", "warn")

	cfg, err := loadConfig(envPath)
	if err != nil {
		t.Fatalf("loadConfig failed: %v", err)
	}
	if cfg.Token != "secret.test.token" {
		t.Fatalf("Token = %q, want secret.test.token", cfg.Token)
	}
	if cfg.GuildID != 123456789012345678 {
		t.Fatalf("GuildID = %d, want 123456789012345678", cfg.GuildID)
	}
	if cfg.LogChannelID != 987654321098765432 {
		t.Fatalf("LogChannelID = %d, want 987654321098765432", cfg.LogChannelID)
	}
	if cfg.PrivilegedIntents {
		t.Fatalf("PrivilegedIntents = true, want false")
	}
	if cfg.LogLevel != slog.LevelWarn {
		t.Fatalf("LogLevel = %v, want LevelWarn (OS env precedence)", cfg.LogLevel)
	}
	if cfg.WebhookPublicKey != "deadbeef" || cfg.WebhookAddr != ":9090" {
		t.Fatalf("unexpected webhook config: %+v", cfg)
	}

	// Missing .env file with empty token should fail gracefully.
	_ = os.Unsetenv("DISCORD_TOKEN")
	if _, err := loadConfig(filepath.Join(dir, "missing.env")); err == nil {
		t.Fatal("expected error when DISCORD_TOKEN is unset")
	}
}

func TestBuildClientAndValidateAllDefinitions(t *testing.T) {
	tel := NewBotTelemetry()
	cfg := BotConfig{
		Token:             "dummy.bot.token",
		GuildID:           111222333444555666,
		PrivilegedIntents: true,
		LogLevel:          slog.LevelInfo,
	}
	client, err := buildClient(cfg, tel, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("buildClient failed: %v", err)
	}

	defs := client.Router().Definitions()
	expected := map[string]types.ApplicationCommandType{
		"ping":              types.ApplicationCommandTypeChatInput,
		"stats":             types.ApplicationCommandTypeChatInput,
		"cache":             types.ApplicationCommandTypeChatInput,
		"presence":          types.ApplicationCommandTypeChatInput,
		"format":            types.ApplicationCommandTypeChatInput,
		"permissions":       types.ApplicationCommandTypeChatInput,
		"file":              types.ApplicationCommandTypeChatInput,
		"panic":             types.ApplicationCommandTypeChatInput,
		"components":        types.ApplicationCommandTypeChatInput,
		"v2":                types.ApplicationCommandTypeChatInput,
		"modal":             types.ApplicationCommandTypeChatInput,
		"search":            types.ApplicationCommandTypeChatInput,
		"poll":              types.ApplicationCommandTypeChatInput,
		"collector":         types.ApplicationCommandTypeChatInput,
		"admin":             types.ApplicationCommandTypeChatInput,
		"voice":             types.ApplicationCommandTypeChatInput,
		"Kullanıcı Bilgisi": types.ApplicationCommandTypeUser,
		"Mesajı İncele":     types.ApplicationCommandTypeMessage,
	}

	if len(defs) != len(expected) {
		t.Fatalf("registered command count = %d, want %d", len(defs), len(expected))
	}

	seen := make(map[string]types.ApplicationCommandType, len(defs))
	for _, d := range defs {
		seen[d.Name] = d.Type.ValueOr(types.ApplicationCommandTypeChatInput)
	}
	for name, wantTyp := range expected {
		gotTyp, ok := seen[name]
		if !ok {
			t.Errorf("missing registered command %q", name)
			continue
		}
		if gotTyp != wantTyp {
			t.Errorf("command %q type = %d, want %d", name, gotTyp, wantTyp)
		}
	}

	// Pre-READY sync with appID=0 must return ErrApplicationIDUnknown.
	if _, err := client.Router().SmartSyncGlobal(context.Background(), 0); !errors.Is(err, discord.ErrApplicationIDUnknown) {
		t.Fatalf("SmartSyncGlobal pre-READY err = %v, want ErrApplicationIDUnknown", err)
	}
}

func TestBuildersValidationOffline(t *testing.T) {
	tel := NewBotTelemetry()
	client, err := buildClient(BotConfig{Token: "dummy", PrivilegedIntents: false}, tel, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("buildClient: %v", err)
	}

	// Components v2 card (both blurple & green variants).
	for _, green := range []bool{false, true} {
		v2Msg := buildV2Message("", green, 3)
		cb, files, err := v2Msg.BuildInteractionReply(false)
		if err != nil {
			t.Fatalf("buildV2Message(green=%t) BuildInteractionReply failed: %v", green, err)
		}
		if len(files) != 1 || files[0].Name != "v2-sample.txt" {
			t.Fatalf("unexpected v2 files: %+v", files)
		}
		if len(cb.Data.Attachments) != 1 || cb.Data.Attachments[0].ID != 0 || cb.Data.Attachments[0].Filename != "v2-sample.txt" {
			t.Fatalf("unexpected v2 callback attachments: %+v", cb.Data.Attachments)
		}
		if n := builders.CountComponents(cb.Data.Components); n == 0 || n > 40 {
			t.Fatalf("v2 nested component count = %d, must be in 1..40", n)
		}
	}

	// Stats card.
	if _, err := buildStatsMessage(client, tel).Build(); err != nil {
		t.Fatalf("buildStatsMessage Build failed: %v", err)
	}

	// Interactive v1 card (5 ActionRows).
	for _, disabled := range []bool{false, true} {
		if _, err := buildInteractiveDemo(123456789, "test", formatters.ColorBlurple, disabled).Build(); err != nil {
			t.Fatalf("buildInteractiveDemo(disabled=%t) Build failed: %v", disabled, err)
		}
	}

	// Feedback Modal + delimiter sanitization.
	cb, err := buildFeedbackModal("test:topic/1").BuildCallback()
	if err != nil {
		t.Fatalf("buildFeedbackModal BuildCallback failed: %v", err)
	}
	if cb.Data == nil || cb.Data.CustomID != "modal:feedback:test-topic-1" {
		t.Fatalf("sanitized modal custom_id = %v, want modal:feedback:test-topic-1", cb.Data)
	}

	// Collector counter card.
	if _, err := buildCollectorCounterMsg(2, "col_inc_1", "col_stop_1", false, "aktif").Build(); err != nil {
		t.Fatalf("buildCollectorCounterMsg Build failed: %v", err)
	}
}

func TestTelemetryConcurrency(t *testing.T) {
	tel := NewBotTelemetry()
	rec := tel.Recorder()

	const workers = 8
	const iters = 50
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for i := range iters {
				rec.OnRESTRequest("GET", "/channels/:id", 200, time.Millisecond)
				if i%10 == 0 {
					rec.OnRESTRequest("POST", "/channels/:id/messages", 429, 2*time.Millisecond)
					rec.OnRESTRateLimit("/channels/:id/messages", false, time.Second)
				}
				rec.OnGatewayEvent(0, "MESSAGE_CREATE", time.Millisecond)
				rec.OnGatewayHeartbeat(0, 42*time.Millisecond)
				rec.OnGatewayReconnect(0, true)
				rec.OnCacheAccess("users", i%2 == 0)
				rec.OnCacheEvict("messages", 1)
				tel.RecordSweep(cache.SweepReport{Total: 2})
				tel.RecordPanic()
				_, _ = tel.LastREST()
				_ = tel.TopEvents(5)
			}
		}()
	}
	wg.Wait()

	if got, want := tel.GatewayEvents.Load(), int64(workers*iters); got != want {
		t.Fatalf("GatewayEvents = %d, want %d", got, want)
	}
	if got, want := tel.PanicsRecovered.Load(), int64(workers*iters); got != want {
		t.Fatalf("PanicsRecovered = %d, want %d", got, want)
	}
}

func TestLoggingSessionStore(t *testing.T) {
	ctx := context.Background()
	store := NewLoggingSessionStore(slog.New(slog.DiscardHandler))

	got, err := store.Load(ctx, 0)
	if err != nil || got != nil {
		t.Fatalf("initial Load = (%v, %v), want (nil, nil)", got, err)
	}

	in := gateway.SessionInfo{
		ShardID:    0,
		SessionID:  "sess-1",
		Sequence:   99,
		ResumeURL:  "wss://gateway.discord.gg",
		ShardCount: 1,
	}
	if err := store.Save(ctx, in); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err = store.Load(ctx, 0)
	if err != nil || got == nil || got.SessionID != "sess-1" || got.Sequence != 99 {
		t.Fatalf("Load after Save = (%+v, %v)", got, err)
	}

	if err := store.Delete(ctx, 0); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	got, err = store.Load(ctx, 0)
	if err != nil || got != nil {
		t.Fatalf("Load after Delete = (%v, %v), want (nil, nil)", got, err)
	}
}
