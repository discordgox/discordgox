package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	discord "github.com/discordgox/discord.go"
	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/cache"
	"github.com/discordgox/discord.go/collectors"
	"github.com/discordgox/discord.go/formatters"
	"github.com/discordgox/discord.go/gateway"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/rest"
	"github.com/discordgox/discord.go/types"
)

type stressResult struct {
	Name     string
	Passed   bool
	Duration time.Duration
	Summary  string
	Err      error
}

type stressRLTracker struct {
	callbacks atomic.Int64
	mu        sync.Mutex
	routes    map[string]int
}

func newStressRLTracker() *stressRLTracker {
	return &stressRLTracker{
		routes: make(map[string]int),
	}
}

func (s *stressRLTracker) Record(info rest.RateLimitInfo) {
	s.callbacks.Add(1)
	s.mu.Lock()
	s.routes[info.BucketRoute]++
	s.mu.Unlock()
}

func (s *stressRLTracker) Count() int64 {
	return s.callbacks.Load()
}

func (s *stressRLTracker) HasRoute(route string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.routes[route] > 0
}

func (s *stressRLTracker) RoutesSummary() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.routes) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(s.routes))
	for r, cnt := range s.routes {
		parts = append(parts, fmt.Sprintf("%s(%d)", r, cnt))
	}
	slices.Sort(parts)
	return strings.Join(parts, ", ")
}

func runStressSuite(ctx context.Context, cfg BotConfig, logger *slog.Logger) error {
	if cfg.GuildID == 0 {
		return errors.New("stress testi icin DISCORD_GUILD_ID zorunludur")
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	suiteStart := time.Now()
	fmt.Println("=== discord.go Canli Stres & Dayaniklilik Test Paketi ===")
	fmt.Printf("Hedef Sunucu: %d | Log Kanali: %d | Privileged Intents: %t\n\n",
		cfg.GuildID, cfg.LogChannelID, cfg.PrivilegedIntents)

	results, runErr := executeStressTests(ctx, cfg, logger)

	totalDur := time.Since(suiteStart).Round(time.Millisecond)
	passedCount := 0
	fmt.Println("\n=== CANLI STRES TEST RAPORU ===")
	for i, res := range results {
		status := "FAIL"
		if res.Passed {
			status = "PASS"
			passedCount++
		}
		fmt.Printf("%d. [%s] %-42s (%s)\n", i+1, status, res.Name, res.Duration.Round(time.Millisecond))
		if res.Summary != "" {
			fmt.Printf("   Detay: %s\n", res.Summary)
		}
		if res.Err != nil {
			fmt.Printf("   Hata : %v\n", res.Err)
		}
	}
	fmt.Printf("Toplam: %d/%d PASS | Sure: %s\n", passedCount, len(results), totalDur)

	if cfg.LogChannelID != 0 && len(results) > 0 {
		if postErr := postStressSummaryEmbed(cfg, results, passedCount, totalDur); postErr != nil {
			logger.Warn("Stres raporu log kanalina gonderilemedi", "err", postErr)
		}
	}

	if runErr != nil {
		return runErr
	}
	if passedCount != len(results) {
		return fmt.Errorf("%d/%d stres testi basarisiz oldu", len(results)-passedCount, len(results))
	}
	return nil
}

func executeStressTests(ctx context.Context, cfg BotConfig, logger *slog.Logger) ([]stressResult, error) {
	intents := bitfield.IntentsNonPrivileged
	if cfg.PrivilegedIntents {
		intents |= bitfield.IntentsPrivileged
	}

	tel := NewBotTelemetry()
	store1 := gateway.NewMemorySessionStore()
	rlTracker := newStressRLTracker()

	c1, err := discord.New(
		cfg.Token,
		discord.WithIntents(intents),
		discord.WithCompression(gateway.CompressionZstdStream),
		discord.WithCacheConfig(cache.WithSafeClones(cache.DefaultConfig())),
		discord.WithSessionStore(store1),
		discord.WithMetrics(tel.Recorder()),
		discord.WithOrderedChannelEvents(8),
		discord.WithLogger(logger),
		discord.WithRESTOptions(
			rest.WithMaxRetryAfter(60*time.Second),
			rest.WithOnRateLimit(rlTracker.Record),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("stress client olusturulamadi: %w", err)
	}
	defer func() { _ = c1.Close(context.Background()) }()

	guildReadyCh := make(chan struct{}, 1)
	unsubGuild := c1.OnGuildCreate(func(e *discord.GuildCreateEvent) {
		if e != nil && e.Guild != nil && e.ID() == cfg.GuildID {
			select {
			case guildReadyCh <- struct{}{}:
			default:
			}
		}
	})
	defer unsubGuild()

	connCtx, connCancel := context.WithTimeout(ctx, 20*time.Second)
	defer connCancel()
	if err := c1.Connect(connCtx); err != nil {
		return nil, fmt.Errorf("stress Gateway baglantisi kurulamadi: %w", err)
	}

	if _, ok := c1.Guilds.Cache(cfg.GuildID); !ok {
		select {
		case <-guildReadyCh:
		case <-time.After(15 * time.Second):
			return nil, fmt.Errorf("sunucu %d GUILD_CREATE beklenirken zaman asimi", cfg.GuildID)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	g, ok := c1.Guilds.Cache(cfg.GuildID)
	if !ok {
		return nil, fmt.Errorf("sunucu %d StateCache'te bulunamadi", cfg.GuildID)
	}

	var botUserID discord.Snowflake
	if self, ok := c1.SelfUser(); ok && self != nil {
		botUserID = self.ID()
	}

	sandboxCh, isTempChannel, cleanupSandbox, err := createStressSandbox(ctx, c1, g, botUserID, cfg.LogChannelID, logger)
	if err != nil {
		return nil, err
	}
	defer cleanupSandbox()

	var trackedMsgIDs []discord.Snowflake
	trackMsg := func(id discord.Snowflake) {
		if !isTempChannel && id != 0 {
			trackedMsgIDs = append(trackedMsgIDs, id)
		}
	}
	defer func() {
		if isTempChannel || len(trackedMsgIDs) == 0 {
			return
		}
		cleanCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, id := range trackedMsgIDs {
			_ = c1.REST.DeleteMessage(cleanCtx, sandboxCh.ID(), id)
		}
	}()

	var results []stressResult
	record := func(name string, fn func() (string, error)) {
		start := time.Now()
		fmt.Printf("[RUN ] %s...\n", name)
		summary, testErr := fn()
		dur := time.Since(start)
		passed := testErr == nil
		results = append(results, stressResult{
			Name:     name,
			Passed:   passed,
			Duration: dur,
			Summary:  summary,
			Err:      testErr,
		})
		if passed {
			fmt.Printf("[PASS] %s (%s) — %s\n", name, dur.Round(time.Millisecond), summary)
		} else {
			fmt.Printf("[FAIL] %s (%s) — %v\n", name, dur.Round(time.Millisecond), testErr)
		}
	}

	record("Test 1: REST Rate-Limit & Concurrency", func() (string, error) {
		return stressRESTRateLimit(ctx, sandboxCh, tel, rlTracker, trackMsg)
	})
	record("Test 2: Live StateCache Event Sync", func() (string, error) {
		return stressStateCacheSync(ctx, c1, g, sandboxCh, isTempChannel, trackMsg)
	})
	record("Test 3: Collector Lifecycle & Leak Check", func() (string, error) {
		return stressCollectorLifecycle(ctx, c1, sandboxCh, botUserID, trackMsg)
	})
	record("Test 4: High-Volume iter.Seq2 Paginators", func() (string, error) {
		return stressIterSeq2Paginators(ctx, g, sandboxCh, cfg.PrivilegedIntents)
	})
	record("Test 5: Components v2 File Create & Edit", func() (string, error) {
		return stressComponentsV2Edit(ctx, c1, sandboxCh, trackMsg)
	})
	record("Test 6: Gateway CloseResumable & RESUME", func() (string, error) {
		return stressGatewayResume(ctx, c1, cfg, intents, store1, sandboxCh, trackMsg, logger)
	})

	return results, nil
}

func createStressSandbox(
	ctx context.Context,
	c *discord.Client,
	g *discord.Guild,
	botUserID discord.Snowflake,
	fallbackChannelID discord.Snowflake,
	logger *slog.Logger,
) (ch *discord.Channel, isTemp bool, cleanup func(), err error) {
	chanPerms := bitfield.PermissionViewChannel |
		bitfield.PermissionSendMessages |
		bitfield.PermissionManageMessages |
		bitfield.PermissionAddReactions |
		bitfield.PermissionReadMessageHistory |
		bitfield.PermissionAttachFiles

	cb := builders.NewChannel("discordgo-stress-test", types.ChannelTypeGuildText).
		SetTopic("discord.go canli stres ve dayaniklilik test kanali").
		AddRoleOverwrite(g.ID(), 0, bitfield.PermissionViewChannel)
	if botUserID != 0 {
		cb.AddMemberOverwrite(botUserID, chanPerms, 0)
	}

	created, createErr := g.Channels().CreateBuilder(ctx, cb, rest.WithReason("discord.go canli stres testi izole kanal"))
	if createErr == nil {
		cleanupFn := func() {
			cleanCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if _, delErr := c.REST.DeleteChannel(cleanCtx, created.ID(), rest.WithReason("discord.go canli stres testi temizligi")); delErr != nil {
				logger.Warn("Gecici stres test kanali silinemedi", "channel_id", created.ID(), "err", delErr)
			}
		}
		return created, true, cleanupFn, nil
	}

	if (errors.Is(createErr, types.ErrCodeMissingPermissions) || errors.Is(createErr, types.ErrCodeMissingAccess)) && fallbackChannelID != 0 {
		logger.Warn("Gecici kanal olusturma yetkisi yok, fallback log kanalina geciliyor", "channel_id", fallbackChannelID, "err", createErr)
		fb, fetchErr := c.Channels.Fetch(ctx, fallbackChannelID)
		if fetchErr != nil {
			return nil, false, func() {}, fmt.Errorf("gecici kanal (%w) ve fallback kanal fetch (%v) basarisiz", createErr, fetchErr)
		}
		return fb, false, func() {}, nil
	}

	return nil, false, func() {}, fmt.Errorf("gecici stres kanali olusturulamadi: %w", createErr)
}

func stressRESTRateLimit(
	ctx context.Context,
	sandboxCh *discord.Channel,
	tel *BotTelemetry,
	rlTracker *stressRLTracker,
	trackMsg func(discord.Snowflake),
) (string, error) {
	rlHTTPBefore := tel.RateLimits.Load()
	rlCBBefore := rlTracker.Count()

	const msgCount = 15
	var (
		mu   sync.Mutex
		msgs []*discord.Message
		errs []error
		wg   sync.WaitGroup
	)
	wg.Add(msgCount)
	for i := range msgCount {
		go func(idx int) {
			defer wg.Done()
			m, err := sandboxCh.SendContent(ctx, fmt.Sprintf("[stress-msg-%02d] concurrent burst", idx+1))
			mu.Lock()
			if err != nil {
				errs = append(errs, fmt.Errorf("msg %d: %w", idx+1, err))
			} else if m != nil {
				msgs = append(msgs, m)
				trackMsg(m.ID())
			}
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if len(errs) > 0 {
		return "", fmt.Errorf("%d/%d paralel mesaj basarisiz (ilk: %w)", len(errs), msgCount, errs[0])
	}
	if len(msgs) != msgCount {
		return "", fmt.Errorf("olusan mesaj sayisi = %d, beklenen %d", len(msgs), msgCount)
	}

	slices.SortFunc(msgs, func(a, b *discord.Message) int {
		if a.ID() < b.ID() {
			return -1
		}
		if a.ID() > b.ID() {
			return 1
		}
		return 0
	})
	targetMsg := msgs[0]

	emojis := []string{"1️⃣", "2️⃣", "3️⃣", "4️⃣", "5️⃣", "6️⃣", "7️⃣", "8️⃣"}
	var reactErrs []error
	wg.Add(len(emojis))
	for _, em := range emojis {
		go func(emoji string) {
			defer wg.Done()
			if err := targetMsg.React(ctx, emoji); err != nil {
				mu.Lock()
				reactErrs = append(reactErrs, fmt.Errorf("react %s: %w", emoji, err))
				mu.Unlock()
			}
		}(em)
	}
	wg.Wait()
	if len(reactErrs) > 0 {
		return "", fmt.Errorf("%d/%d paralel tepki basarisiz (ilk: %w)", len(reactErrs), len(emojis), reactErrs[0])
	}

	http429 := tel.RateLimits.Load() - rlHTTPBefore
	cbDelta := rlTracker.Count() - rlCBBefore
	proactive := max(cbDelta-http429, 0)

	seenReactionsRoute := rlTracker.HasRoute("/channels/:id/messages/:id/reactions/:reaction")
	seenMessagesRoute := rlTracker.HasRoute("/channels/:id/messages")
	if !seenReactionsRoute && !seenMessagesRoute {
		return "", fmt.Errorf("beklenen normalize rate-limit rotasi gozlemlenmedi (gorulen: %s)", rlTracker.RoutesSummary())
	}

	return fmt.Sprintf("15/15 mesaj + 8/8 tepki basarili | proaktif bekleme: %d | HTTP 429 retry: %d | rotalar: %s",
		proactive, http429, rlTracker.RoutesSummary()), nil
}

func stressStateCacheSync(
	ctx context.Context,
	c *discord.Client,
	g *discord.Guild,
	sandboxCh *discord.Channel,
	isTempChannel bool,
	trackMsg func(discord.Snowflake),
) (string, error) {
	roleCreatedCh := make(chan *discord.RoleCreateEvent, 32)
	roleUpdatedCh := make(chan *discord.RoleUpdateEvent, 32)
	roleDeletedCh := make(chan *discord.RoleDeleteEvent, 32)
	chanUpdatedCh := make(chan *discord.ChannelUpdateEvent, 16)
	msgCreatedCh := make(chan *discord.MessageCreateEvent, 32)
	msgUpdatedCh := make(chan *discord.MessageUpdateEvent, 32)
	msgDeletedCh := make(chan *discord.MessageDeleteEvent, 32)

	unsubs := []func(){
		c.OnRoleCreate(func(e *discord.RoleCreateEvent) {
			if e != nil && e.GuildID == g.ID() {
				select {
				case roleCreatedCh <- e:
				default:
				}
			}
		}),
		c.OnRoleUpdate(func(e *discord.RoleUpdateEvent) {
			if e != nil && e.GuildID == g.ID() {
				select {
				case roleUpdatedCh <- e:
				default:
				}
			}
		}),
		c.OnRoleDelete(func(e *discord.RoleDeleteEvent) {
			if e != nil && e.GuildID == g.ID() {
				select {
				case roleDeletedCh <- e:
				default:
				}
			}
		}),
		c.OnChannelUpdate(func(e *discord.ChannelUpdateEvent) {
			if e != nil && e.After != nil && e.After.ID() == sandboxCh.ID() {
				select {
				case chanUpdatedCh <- e:
				default:
				}
			}
		}),
		c.OnMessageCreate(func(e *discord.MessageCreateEvent) {
			if e != nil && e.Message != nil && e.ChannelID() == sandboxCh.ID() {
				select {
				case msgCreatedCh <- e:
				default:
				}
			}
		}),
		c.OnMessageUpdate(func(e *discord.MessageUpdateEvent) {
			if e != nil && e.After != nil && e.After.ChannelID() == sandboxCh.ID() {
				select {
				case msgUpdatedCh <- e:
				default:
				}
			}
		}),
		c.OnMessageDelete(func(e *discord.MessageDeleteEvent) {
			if e != nil && e.ChannelID == sandboxCh.ID() {
				select {
				case msgDeletedCh <- e:
				default:
				}
			}
		}),
	}
	defer func() {
		for _, fn := range unsubs {
			fn()
		}
	}()

	// 1. Role create -> update -> delete strictly via c.REST so Gateway events mutate StateCache.
	roleParams, err := builders.NewRole().SetName("discordgo-cache-test").Build()
	if err != nil {
		return "", err
	}
	createdRole, err := c.REST.CreateGuildRole(ctx, g.ID(), roleParams, rest.WithReason("discord.go stres testi rol olusturma"))
	if err != nil {
		return "", fmt.Errorf("CreateGuildRole hatasi: %w", err)
	}

	roleDeleted := false
	defer func() {
		if !roleDeleted {
			cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = c.REST.DeleteGuildRole(cleanCtx, g.ID(), createdRole.ID, rest.WithReason("discord.go stres testi rol temizligi"))
		}
	}()

	rcEv, err := waitMatch(ctx, roleCreatedCh, 8*time.Second, "GUILD_ROLE_CREATE", func(e *discord.RoleCreateEvent) bool {
		return e.Role.ID == createdRole.ID
	})
	if err != nil {
		return "", err
	}
	if rcEv.Role.Name != "discordgo-cache-test" {
		return "", fmt.Errorf("RoleCreate name = %q, want discordgo-cache-test", rcEv.Role.Name)
	}
	if cachedRole, ok := g.Roles().Cache(createdRole.ID); !ok || cachedRole.Name != "discordgo-cache-test" {
		return "", fmt.Errorf("StateCache rol create sonrasi eslesmedi: ok=%t role=%+v", ok, cachedRole)
	}

	// Update role name & color via REST.
	_, err = c.REST.ModifyGuildRole(ctx, g.ID(), createdRole.ID, rest.RoleParams{
		Name:  option.Value("discordgo-cache-test-v2"),
		Color: option.Value(0x57F287),
	}, rest.WithReason("discord.go stres testi rol guncelleme"))
	if err != nil {
		return "", fmt.Errorf("ModifyGuildRole hatasi: %w", err)
	}
	ruEv, err := waitMatch(ctx, roleUpdatedCh, 8*time.Second, "GUILD_ROLE_UPDATE", func(e *discord.RoleUpdateEvent) bool {
		return e.After.ID == createdRole.ID
	})
	if err != nil {
		return "", err
	}
	if ruEv.Before == nil || ruEv.Before.Name != "discordgo-cache-test" {
		return "", fmt.Errorf("RoleUpdate Before snapshot hatali: %+v", ruEv.Before)
	}
	if ruEv.After.Name != "discordgo-cache-test-v2" || ruEv.After.Color != 0x57F287 {
		return "", fmt.Errorf("RoleUpdate After hatali: name=%q color=0x%X", ruEv.After.Name, ruEv.After.Color)
	}
	if cachedRole, ok := g.Roles().Cache(createdRole.ID); !ok || cachedRole.Name != "discordgo-cache-test-v2" || cachedRole.Color != 0x57F287 {
		return "", fmt.Errorf("StateCache rol update sonrasi guncellenmedi: ok=%t role=%+v", ok, cachedRole)
	}

	// Delete role via REST.
	if err := c.REST.DeleteGuildRole(ctx, g.ID(), createdRole.ID, rest.WithReason("discord.go stres testi rol silme")); err != nil {
		return "", fmt.Errorf("DeleteGuildRole hatasi: %w", err)
	}
	roleDeleted = true
	rdEv, err := waitMatch(ctx, roleDeletedCh, 8*time.Second, "GUILD_ROLE_DELETE", func(e *discord.RoleDeleteEvent) bool {
		return e.RoleID == createdRole.ID
	})
	if err != nil {
		return "", err
	}
	if rdEv.Before == nil || rdEv.Before.Name != "discordgo-cache-test-v2" {
		return "", fmt.Errorf("RoleDelete Before snapshot bekleniyordu, gelen: %+v", rdEv.Before)
	}
	if _, ok := g.Roles().Cache(createdRole.ID); ok {
		return "", errors.New("silinen rol StateCache'ten tahliye edilmedi (ok=true)")
	}

	// 2. Channel StateCache sync.
	if _, ok := c.Channels.Cache(sandboxCh.ID()); !ok {
		return "", fmt.Errorf("sandbox kanal (%d) Channels.Cache icinde bulunamadi", sandboxCh.ID())
	}
	channelSynced := false
	if isTempChannel {
		updatedTopic := fmt.Sprintf("stress-sync-topic-%d", time.Now().UnixNano())
		if _, err := c.REST.ModifyChannel(ctx, sandboxCh.ID(), rest.ModifyChannelParams{
			Topic: option.Value(updatedTopic),
		}, rest.WithReason("discord.go stres testi kanal guncelleme")); err != nil {
			return "", fmt.Errorf("ModifyChannel hatasi: %w", err)
		}
		cuEv, err := waitMatch(ctx, chanUpdatedCh, 8*time.Second, "CHANNEL_UPDATE", func(e *discord.ChannelUpdateEvent) bool {
			return e.After != nil && e.After.Data.Topic.ValueOr("") == updatedTopic
		})
		if err != nil {
			return "", err
		}
		if cuEv.After == nil || cuEv.After.Data.Topic.ValueOr("") != updatedTopic {
			return "", fmt.Errorf("ChannelUpdate After topic hatali: %q", cuEv.After.Data.Topic.ValueOr(""))
		}
		cachedCh, ok := c.Channels.Cache(sandboxCh.ID())
		if !ok || cachedCh.Data.Topic.ValueOr("") != updatedTopic {
			return "", fmt.Errorf("StateCache kanal topic eslesmedi: ok=%t got=%q", ok, cachedCh.Data.Topic.ValueOr(""))
		}
		channelSynced = true
	}

	// 3. Message create -> edit -> delete via REST (pure Gateway cache lifecycle).
	probeMsg, err := c.REST.CreateMessage(ctx, sandboxCh.ID(), rest.CreateMessageParams{
		Content: option.Some("cache-sync-v1"),
	})
	if err != nil {
		return "", fmt.Errorf("CreateMessage (cache sync) hatasi: %w", err)
	}
	trackMsg(probeMsg.ID)

	if _, err := waitMatch(ctx, msgCreatedCh, 8*time.Second, "MESSAGE_CREATE", func(e *discord.MessageCreateEvent) bool {
		return e.ID() == probeMsg.ID
	}); err != nil {
		return "", err
	}
	cachedMsg, ok := c.Messages.Cache(sandboxCh.ID(), probeMsg.ID)
	if !ok || cachedMsg.Content() != "cache-sync-v1" {
		return "", fmt.Errorf("StateCache MESSAGE_CREATE sonrasi mesaj hatali: ok=%t content=%q", ok, cachedMsg.Content())
	}

	if _, err := c.REST.EditMessage(ctx, sandboxCh.ID(), probeMsg.ID, rest.EditMessageParams{
		Content: option.Value("cache-sync-v2"),
	}); err != nil {
		return "", fmt.Errorf("EditMessage (cache sync) hatasi: %w", err)
	}
	muEv, err := waitMatch(ctx, msgUpdatedCh, 8*time.Second, "MESSAGE_UPDATE", func(e *discord.MessageUpdateEvent) bool {
		return e.After != nil && e.After.ID() == probeMsg.ID
	})
	if err != nil {
		return "", err
	}
	if muEv.Before == nil || muEv.Before.Content() != "cache-sync-v1" {
		return "", fmt.Errorf("MessageUpdate Before hatali: %+v", muEv.Before)
	}
	if muEv.After == nil || muEv.After.Content() != "cache-sync-v2" {
		return "", fmt.Errorf("MessageUpdate After hatali: %+v", muEv.After)
	}
	if cachedUpdated, ok := c.Messages.Cache(sandboxCh.ID(), probeMsg.ID); !ok || cachedUpdated.Content() != "cache-sync-v2" {
		return "", fmt.Errorf("StateCache MESSAGE_UPDATE sonrasi icerik eslesmedi: ok=%t", ok)
	}

	if err := c.REST.DeleteMessage(ctx, sandboxCh.ID(), probeMsg.ID); err != nil {
		return "", fmt.Errorf("DeleteMessage (cache sync) hatasi: %w", err)
	}
	mdEv, err := waitMatch(ctx, msgDeletedCh, 8*time.Second, "MESSAGE_DELETE", func(e *discord.MessageDeleteEvent) bool {
		return e.ID == probeMsg.ID
	})
	if err != nil {
		return "", err
	}
	if mdEv.Message == nil || mdEv.Message.Content() != "cache-sync-v2" {
		return "", fmt.Errorf("MessageDelete snapshot hatali: %+v", mdEv.Message)
	}
	if _, ok := c.Messages.Cache(sandboxCh.ID(), probeMsg.ID); ok {
		return "", errors.New("silinen mesaj StateCache'ten tahliye edilmedi (ok=true)")
	}

	return fmt.Sprintf("Rol(create/update/delete+Before/evict OK), Kanal(topicSync=%t), Mesaj(create/edit/delete+Before/evict OK)", channelSynced), nil
}

func stressCollectorLifecycle(
	ctx context.Context,
	c *discord.Client,
	sandboxCh *discord.Channel,
	botUserID discord.Snowflake,
	trackMsg func(discord.Snowflake),
) (string, error) {
	runtime.GC()
	time.Sleep(150 * time.Millisecond)
	baseGoroutines := runtime.NumGoroutine()

	// Subtest A: Live AwaitMessage
	nonce := fmt.Sprintf("collector-probe-%d", time.Now().UnixNano())
	type msgRes struct {
		ev  *discord.MessageCreateEvent
		err error
	}
	msgAwaitCh := make(chan msgRes, 1)
	go func() {
		ev, err := sandboxCh.AwaitMessage(ctx, collectors.Options[*discord.MessageCreateEvent]{
			Timeout: 8 * time.Second,
			Filter: func(e *discord.MessageCreateEvent) bool {
				return e != nil && e.Message != nil && strings.Contains(e.Content(), nonce)
			},
		})
		msgAwaitCh <- msgRes{ev: ev, err: err}
	}()
	time.Sleep(50 * time.Millisecond)

	sent, err := c.REST.CreateMessage(ctx, sandboxCh.ID(), rest.CreateMessageParams{
		Content: option.Some("canli collector testi: " + nonce),
	})
	if err != nil {
		return "", fmt.Errorf("AwaitMessage probe mesaji gonderilemedi: %w", err)
	}
	trackMsg(sent.ID)

	select {
	case res := <-msgAwaitCh:
		if res.err != nil {
			return "", fmt.Errorf("AwaitMessage hata dondu: %w", res.err)
		}
		if res.ev == nil || res.ev.ID() != sent.ID {
			return "", fmt.Errorf("AwaitMessage yanlis mesaj yakaladi")
		}
	case <-time.After(10 * time.Second):
		return "", errors.New("AwaitMessage sonucu zaman asimina ugradi")
	}

	// Subtest B: Live AwaitReaction
	msgObj, err := sandboxCh.Messages().Fetch(ctx, sent.ID)
	if err != nil {
		return "", fmt.Errorf("reaction testi icin mesaj fetch edilemedi: %w", err)
	}

	type reactRes struct {
		ev  *discord.ReactionAddEvent
		err error
	}
	reactAwaitCh := make(chan reactRes, 1)
	go func() {
		ev, err := msgObj.AwaitReaction(ctx, collectors.Options[*discord.ReactionAddEvent]{
			Timeout: 8 * time.Second,
			Filter: func(re *discord.ReactionAddEvent) bool {
				if re == nil || re.Emoji.Name.ValueOr("") != "🔥" {
					return false
				}
				return botUserID == 0 || re.UserID == botUserID
			},
		})
		reactAwaitCh <- reactRes{ev: ev, err: err}
	}()
	time.Sleep(50 * time.Millisecond)

	if err := msgObj.React(ctx, "🔥"); err != nil {
		return "", fmt.Errorf("React 🔥 basarisiz: %w", err)
	}
	select {
	case res := <-reactAwaitCh:
		if res.err != nil {
			return "", fmt.Errorf("AwaitReaction hata dondu: %w", res.err)
		}
		if res.ev == nil || res.ev.MessageID != sent.ID {
			return "", errors.New("AwaitReaction yanlis olay yakaladi")
		}
	case <-time.After(10 * time.Second):
		return "", errors.New("AwaitReaction sonucu zaman asimina ugradi")
	}

	// Subtest C: 25 concurrent timeout / idle / cancel collectors + goroutine leak check.
	var (
		wg      sync.WaitGroup
		leakMu  sync.Mutex
		colErrs []error
	)
	recordColErr := func(err error) {
		leakMu.Lock()
		colErrs = append(colErrs, err)
		leakMu.Unlock()
	}

	// 10 AwaitMessage with 300ms Timeout
	wg.Add(10)
	for i := range 10 {
		go func(idx int) {
			defer wg.Done()
			_, err := sandboxCh.AwaitMessage(ctx, collectors.Options[*discord.MessageCreateEvent]{
				Timeout: 300 * time.Millisecond,
				Filter: func(_ *discord.MessageCreateEvent) bool {
					return false
				},
			})
			if !errors.Is(err, collectors.ErrTimeout) {
				recordColErr(fmt.Errorf("timeout collector[%d]: err=%v, want ErrTimeout", idx, err))
			}
		}(i)
	}

	// 10 CollectMessages with 300ms IdleTimeout
	wg.Add(10)
	for i := range 10 {
		go func(idx int) {
			defer wg.Done()
			col := sandboxCh.CollectMessages(ctx, collectors.Options[*discord.MessageCreateEvent]{
				IdleTimeout: 300 * time.Millisecond,
				Filter: func(_ *discord.MessageCreateEvent) bool {
					return false
				},
			})
			<-col.Done()
			if col.EndReason() != collectors.EndReasonIdleTimeout {
				recordColErr(fmt.Errorf("idle collector[%d]: reason=%q, want idle", idx, col.EndReason()))
			}
		}(i)
	}

	// 5 CollectMessages with context.WithCancel at 150ms
	wg.Add(5)
	for i := range 5 {
		go func(idx int) {
			defer wg.Done()
			cCtx, cancel := context.WithCancel(ctx)
			col := sandboxCh.CollectMessages(cCtx, collectors.Options[*discord.MessageCreateEvent]{
				Timeout: 10 * time.Second,
			})
			time.AfterFunc(150*time.Millisecond, cancel)
			<-col.Done()
			if col.EndReason() != collectors.EndReasonContext {
				recordColErr(fmt.Errorf("cancel collector[%d]: reason=%q, want context", idx, col.EndReason()))
			}
		}(i)
	}
	wg.Wait()
	if len(colErrs) > 0 {
		return "", fmt.Errorf("%d concurrent collector dogrulamasi basarisiz (ilk: %w)", len(colErrs), colErrs[0])
	}

	time.Sleep(300 * time.Millisecond)
	runtime.GC()
	afterGoroutines := runtime.NumGoroutine()
	delta := afterGoroutines - baseGoroutines
	if delta > 2 {
		return "", fmt.Errorf("goroutine sizintisi tespit edildi: base=%d after=%d (delta=+%d)", baseGoroutines, afterGoroutines, delta)
	}

	return fmt.Sprintf("AwaitMessage + AwaitReaction OK | 25/25 collector (10 timeout, 10 idle, 5 cancel) OK | goroutine: %d->%d (delta=%+d)",
		baseGoroutines, afterGoroutines, delta), nil
}

func stressIterSeq2Paginators(
	ctx context.Context,
	g *discord.Guild,
	sandboxCh *discord.Channel,
	privilegedIntents bool,
) (string, error) {
	// Part A: Backward message pagination (Limit: 5 across multiple cursor pages)
	seenBack := make(map[discord.Snowflake]struct{})
	var (
		prevBackID discord.Snowflake
		oldestID   discord.Snowflake
		backCount  int
	)
	for m, err := range sandboxCh.Messages().Paginate(ctx, rest.GetMessagesParams{Limit: 5}) {
		if err != nil {
			return "", fmt.Errorf("backward PaginateMessages hatasi: %w", err)
		}
		if _, dup := seenBack[m.ID()]; dup {
			return "", fmt.Errorf("backward PaginateMessages mukerrer mesaj ID=%d", m.ID())
		}
		seenBack[m.ID()] = struct{}{}
		if prevBackID != 0 && m.ID() >= prevBackID {
			return "", fmt.Errorf("backward PaginateMessages sira ihlali: prev=%d cur=%d", prevBackID, m.ID())
		}
		prevBackID = m.ID()
		oldestID = m.ID()
		backCount++
	}
	if backCount < 15 {
		return "", fmt.Errorf("backward PaginateMessages sayisi = %d, en az 15 bekleniyordu", backCount)
	}

	// Forward pagination (After: oldestID, Limit: 5). Discord returns each page newest-to-oldest,
	// so verify uniqueness and expected item count without assuming cross-page strict monotonicity.
	seenFwd := make(map[discord.Snowflake]struct{})
	fwdCount := 0
	for m, err := range sandboxCh.Messages().Paginate(ctx, rest.GetMessagesParams{After: oldestID, Limit: 5}) {
		if err != nil {
			return "", fmt.Errorf("forward PaginateMessages hatasi: %w", err)
		}
		if m.ID() <= oldestID {
			return "", fmt.Errorf("forward PaginateMessages After=%d kuralini asti: got %d", oldestID, m.ID())
		}
		if _, dup := seenFwd[m.ID()]; dup {
			return "", fmt.Errorf("forward PaginateMessages mukerrer mesaj ID=%d", m.ID())
		}
		seenFwd[m.ID()] = struct{}{}
		fwdCount++
	}
	if fwdCount < backCount-1 {
		return "", fmt.Errorf("forward PaginateMessages sayisi = %d, beklenen >= %d", fwdCount, backCount-1)
	}

	// Early break test on PaginateMessages.
	breakCount := 0
	for _, err := range sandboxCh.Messages().Paginate(ctx, rest.GetMessagesParams{Limit: 5}) {
		if err != nil {
			return "", fmt.Errorf("early break PaginateMessages hatasi: %w", err)
		}
		breakCount++
		if breakCount == 3 {
			break
		}
	}
	if breakCount != 3 {
		return "", fmt.Errorf("early break sayisi = %d, want 3", breakCount)
	}

	// Part B: Audit Log pagination (Limit: 5, max 15 items)
	seenAudit := make(map[discord.Snowflake]struct{})
	var (
		prevAuditID discord.Snowflake
		auditCount  int
	)
	for entry, err := range g.AuditLogs().Paginate(ctx, rest.GetGuildAuditLogParams{Limit: 5}) {
		if err != nil {
			return "", fmt.Errorf("PaginateAuditLog hatasi: %w", err)
		}
		if _, dup := seenAudit[entry.ID]; dup {
			return "", fmt.Errorf("PaginateAuditLog mukerrer entry ID=%d", entry.ID)
		}
		seenAudit[entry.ID] = struct{}{}
		if prevAuditID != 0 && entry.ID >= prevAuditID {
			return "", fmt.Errorf("PaginateAuditLog sira ihlali: prev=%d cur=%d", prevAuditID, entry.ID)
		}
		prevAuditID = entry.ID
		auditCount++
		if auditCount >= 15 {
			break
		}
	}
	if auditCount < 5 {
		return "", fmt.Errorf("PaginateAuditLog yetersiz kayit: %d", auditCount)
	}

	// Part C: Guild Members pagination (Limit: 50)
	memberCount := 0
	if privilegedIntents {
		seenMembers := make(map[discord.Snowflake]struct{})
		var prevUserID discord.Snowflake
		for mem, err := range g.Members().Paginate(ctx, rest.ListGuildMembersParams{Limit: 50}) {
			if err != nil {
				return "", fmt.Errorf("PaginateGuildMembers hatasi: %w", err)
			}
			uid := mem.UserID()
			if _, dup := seenMembers[uid]; dup {
				return "", fmt.Errorf("PaginateGuildMembers mukerrer user ID=%d", uid)
			}
			seenMembers[uid] = struct{}{}
			if prevUserID != 0 && uid <= prevUserID {
				return "", fmt.Errorf("PaginateGuildMembers artan sira ihlali: prev=%d cur=%d", prevUserID, uid)
			}
			prevUserID = uid
			memberCount++
		}
		if memberCount < 100 {
			return "", fmt.Errorf("PaginateGuildMembers uye sayisi = %d, en az 100 bekleniyordu", memberCount)
		}
	}

	return fmt.Sprintf("Mesajlar(back=%d, fwd=%d, 0 dup) | AuditLog(%d, 0 dup) | Uyeler(%d, 0 dup)",
		backCount, fwdCount, auditCount, memberCount), nil
}

func findFileComponentURL(comps []types.AnyComponent) string {
	for _, ac := range comps {
		switch c := ac.Value.(type) {
		case *types.FileComponent:
			if c != nil && c.File.URL != "" {
				return c.File.URL
			}
		case types.FileComponent:
			if c.File.URL != "" {
				return c.File.URL
			}
		case *types.ContainerComponent:
			if c != nil {
				if u := findFileComponentURL(c.Components); u != "" {
					return u
				}
			}
		case types.ContainerComponent:
			if u := findFileComponentURL(c.Components); u != "" {
				return u
			}
		case *types.SectionComponent:
			if c != nil {
				if u := findFileComponentURL(c.Components); u != "" {
					return u
				}
			}
		case types.SectionComponent:
			if u := findFileComponentURL(c.Components); u != "" {
				return u
			}
		}
	}
	return ""
}

func stressComponentsV2Edit(
	ctx context.Context,
	c *discord.Client,
	sandboxCh *discord.Channel,
	trackMsg func(discord.Snowflake),
) (string, error) {
	msg, err := sandboxCh.SendBuilder(ctx, buildV2Message(botAvatarURL(c), false, 0))
	if err != nil {
		return "", fmt.Errorf("Components v2 ilk gonderim hatasi: %w", err)
	}
	trackMsg(msg.ID())

	if !msg.Data.Flags.ValueOr(0).Has(bitfield.MessageFlagIsComponentsV2) {
		return "", fmt.Errorf("ilk v2 bayragi eksik: flags=%v", msg.Data.Flags)
	}
	initURL := findFileComponentURL(msg.Data.Components)
	if !strings.HasPrefix(initURL, "https://") || !strings.Contains(initURL, "v2-sample.txt") {
		return "", fmt.Errorf("ilk v2 FileComponent URL hatali: %q", initURL)
	}

	edited, err := msg.EditBuilder(ctx, buildV2Message(botAvatarURL(c), true, 1))
	if err != nil {
		return "", fmt.Errorf("Components v2 EditBuilder hatasi: %w", err)
	}
	if !edited.Data.Flags.ValueOr(0).Has(bitfield.MessageFlagIsComponentsV2) {
		return "", fmt.Errorf("duzenlenmis v2 bayragi eksik: flags=%v", edited.Data.Flags)
	}
	editURL := findFileComponentURL(edited.Data.Components)
	if !strings.HasPrefix(editURL, "https://") || !strings.Contains(editURL, "v2-sample.txt") {
		return "", fmt.Errorf("duzenlenmis v2 FileComponent URL hatali: %q", editURL)
	}

	return fmt.Sprintf("v2 olusturma & dosya ekli duzenleme basarili (msg=%d, dosya=v2-sample.txt)", edited.ID()), nil
}

func stressGatewayResume(
	ctx context.Context,
	c1 *discord.Client,
	cfg BotConfig,
	intents discord.Intents,
	store1 *gateway.MemorySessionStore,
	sandboxCh *discord.Channel,
	trackMsg func(discord.Snowflake),
	logger *slog.Logger,
) (string, error) {
	sh0, ok := c1.Gateway.Shard(0)
	if !ok || sh0 == nil {
		return "", errors.New("c1 shard 0 bulunamadi")
	}
	if err := sh0.CloseResumable(ctx); err != nil {
		return "", fmt.Errorf("CloseResumable hatasi: %w", err)
	}

	preSess, err := store1.Load(ctx, 0)
	if err != nil {
		return "", fmt.Errorf("store1.Load hatasi: %w", err)
	}
	if preSess == nil || preSess.SessionID == "" || preSess.ResumeURL == "" || preSess.Sequence <= 0 {
		return "", fmt.Errorf("gecersiz pre-resume SessionInfo: %+v", preSess)
	}

	store2 := gateway.NewMemorySessionStore()
	if err := store2.Save(ctx, *preSess); err != nil {
		return "", fmt.Errorf("store2.Save hatasi: %w", err)
	}

	probeText := fmt.Sprintf("offline-resume-probe-%d", time.Now().UnixNano())
	offlineMsg, err := c1.REST.CreateMessage(ctx, sandboxCh.ID(), rest.CreateMessageParams{
		Content: option.Some(probeText),
	})
	if err != nil {
		return "", fmt.Errorf("offline probe mesaji gonderilemedi: %w", err)
	}
	trackMsg(offlineMsg.ID)

	time.Sleep(500 * time.Millisecond)

	tel2 := NewBotTelemetry()
	c2, err := discord.New(
		cfg.Token,
		discord.WithIntents(intents),
		discord.WithCompression(gateway.CompressionZstdStream),
		discord.WithSessionStore(store2),
		discord.WithMetrics(tel2.Recorder()),
		discord.WithLogger(logger),
	)
	if err != nil {
		return "", fmt.Errorf("resume client c2 olusturulamadi: %w", err)
	}
	defer func() { _ = c2.Close(context.Background()) }()

	resumedCh := make(chan *discord.ResumedEvent, 1)
	readyCh := make(chan *discord.ReadyEvent, 1)
	replayedCh := make(chan *discord.MessageCreateEvent, 1)

	c2.OnResumed(func(e *discord.ResumedEvent) {
		select {
		case resumedCh <- e:
		default:
		}
	})
	c2.OnReady(func(e *discord.ReadyEvent) {
		select {
		case readyCh <- e:
		default:
		}
	})
	c2.OnMessageCreate(func(e *discord.MessageCreateEvent) {
		if e != nil && e.Message != nil && e.ID() == offlineMsg.ID {
			select {
			case replayedCh <- e:
			default:
			}
		}
	})

	resumeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := c2.Connect(resumeCtx); err != nil {
		return "", fmt.Errorf("c2 resume Connect basarisiz: %w", err)
	}

	if _, err := waitChan(ctx, resumedCh, 5*time.Second, "RESUMED"); err != nil {
		select {
		case <-readyCh:
			return "", errors.New("RESUME yerine taze READY olayi geldi")
		default:
			return "", err
		}
	}
	select {
	case <-readyCh:
		return "", errors.New("RESUMED sonrasinda READY beklenmiyordu")
	default:
	}

	replayed, err := waitChan(ctx, replayedCh, 5*time.Second, "offline MESSAGE_CREATE replay")
	if err != nil {
		return "", err
	}
	if replayed.Content() != probeText {
		return "", fmt.Errorf("replay mesaj icerigi uyusmadi: %q != %q", replayed.Content(), probeText)
	}

	postSess, err := store2.Load(ctx, 0)
	if err != nil {
		return "", fmt.Errorf("store2.Load hatasi: %w", err)
	}
	if postSess == nil || postSess.SessionID != preSess.SessionID {
		return "", fmt.Errorf("SessionID degisti: pre=%q post=%+v", preSess.SessionID, postSess)
	}
	if postSess.Sequence <= preSess.Sequence {
		return "", fmt.Errorf("Sequence ilerlemedi: pre=%d post=%d", preSess.Sequence, postSess.Sequence)
	}

	return fmt.Sprintf("RESUMED OK (READY yok) | offline mesaj (id=%d) sifir kayipla yakalandi | seq: %d->%d",
		offlineMsg.ID, preSess.Sequence, postSess.Sequence), nil
}

func postStressSummaryEmbed(cfg BotConfig, results []stressResult, passed int, totalDur time.Duration) error {
	restClient := rest.New(cfg.Token, rest.WithMaxRetryAfter(15*time.Second))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	color := formatters.ColorGreen
	if passed != len(results) {
		color = formatters.ColorRed
	}

	var desc strings.Builder
	for _, r := range results {
		icon := "✅"
		if !r.Passed {
			icon = "❌"
		}
		fmt.Fprintf(&desc, "%s **%s** (`%s`)\n", icon, r.Name, r.Duration.Round(time.Millisecond))
		if r.Summary != "" {
			fmt.Fprintf(&desc, "   %s\n", r.Summary)
		}
		if r.Err != nil {
			fmt.Fprintf(&desc, "   Hata: `%v`\n", r.Err)
		}
	}

	emb := builders.NewEmbed().
		SetTitle(fmt.Sprintf("discord.go Canli Stres Test Raporu (%d/%d PASS)", passed, len(results))).
		SetDescription(desc.String()).
		SetColor(color).
		AddField("Toplam Sure", totalDur.String(), true).
		AddField("Sunucu", fmt.Sprintf("`%d`", cfg.GuildID), true).
		SetTimestampNow()

	params, err := builders.NewMessage().
		AddEmbeds(emb).
		SetAllowedMentions(builders.NewAllowedMentions().SuppressAll()).
		Build()
	if err != nil {
		return err
	}
	_, err = restClient.CreateMessage(ctx, cfg.LogChannelID, params)
	return err
}

func waitChan[T any](ctx context.Context, ch <-chan T, timeout time.Duration, label string) (T, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case v := <-ch:
		return v, nil
	case <-timer.C:
		var zero T
		return zero, fmt.Errorf("%s olayi %s icinde gelmedi", label, timeout)
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

func waitMatch[T any](ctx context.Context, ch <-chan T, timeout time.Duration, label string, match func(T) bool) (T, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case v := <-ch:
			if match(v) {
				return v, nil
			}
		case <-timer.C:
			var zero T
			return zero, fmt.Errorf("%s eslesen olayi %s icinde gelmedi", label, timeout)
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		}
	}
}
