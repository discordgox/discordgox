package discord_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/discordgox/discord.go"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/collectors"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/rest"
	"github.com/discordgox/discord.go/router"
	"github.com/discordgox/discord.go/types"
)

func signDiscordHTTP(req *http.Request, priv ed25519.PrivateKey, ts string, body []byte) {
	msg := make([]byte, len(ts)+len(body))
	copy(msg, ts)
	copy(msg[len(ts):], body)
	sig := ed25519.Sign(priv, msg)
	req.Header.Set(router.HeaderTimestamp, ts)
	req.Header.Set(router.HeaderSignature, hex.EncodeToString(sig))
}

func TestRouterGatewayCommandsComponentsModalsAndAwaitCoexistence(t *testing.T) {
	t.Parallel()

	srv := newMockGatewayREST(t)

	var (
		mu             sync.Mutex
		callbackBodies []types.InteractionCallbackResponse
		globalSyncCmds []types.ApplicationCommandData
		guildSyncCmds  []types.ApplicationCommandData
	)

	srv.onREST = func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v10/interactions/") && strings.HasSuffix(r.URL.Path, "/callback"):
			var cb types.InteractionCallbackResponse
			if err := jsonv2.Unmarshal(body, &cb); err == nil {
				mu.Lock()
				callbackBodies = append(callbackBodies, cb)
				mu.Unlock()
			}
			w.WriteHeader(http.StatusNoContent)
			return true

		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/channels/3001/messages":
			w.Header().Set("Content-Type", "application/json")
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"id":         "5050",
				"channel_id": "3001",
				"content":    "pick",
				"timestamp":  time.Now().UTC().Format(time.RFC3339),
				"author":     map[string]any{"id": "1001", "username": "bot", "discriminator": "0", "bot": true},
			})
			return true

		case r.Method == http.MethodPut && r.URL.Path == "/api/v10/applications/1001/commands":
			var cmds []types.ApplicationCommandData
			if err := jsonv2.Unmarshal(body, &cmds); err == nil {
				mu.Lock()
				globalSyncCmds = cmds
				mu.Unlock()
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
			return true

		case r.Method == http.MethodPut && r.URL.Path == "/api/v10/applications/1001/guilds/7001/commands":
			var cmds []types.ApplicationCommandData
			if err := jsonv2.Unmarshal(body, &cmds); err == nil {
				mu.Lock()
				guildSyncCmds = cmds
				mu.Unlock()
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
			return true
		}
		return false
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot fake-token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	r := client.Router()

	var traceMu sync.Mutex
	var trace []string
	appendTrace := func(s string) {
		traceMu.Lock()
		trace = append(trace, s)
		traceMu.Unlock()
	}

	errCh := make(chan error, 4)
	r.Use(discord.RecoverMiddleware(slog.New(slog.DiscardHandler)), func(next discord.HandlerFunc) discord.HandlerFunc {
		return func(c *discord.InteractionContext) error {
			appendTrace("mw1")
			return next(c)
		}
	}, func(next discord.HandlerFunc) discord.HandlerFunc {
		return func(c *discord.InteractionContext) error {
			appendTrace("mw2")
			return next(c)
		}
	})
	r.OnError(func(_ *discord.InteractionContext, err error) {
		errCh <- err
	})

	pingDef := builders.NewSlashCommand("ping", "Latency check")
	adminDef := builders.NewSlashCommand("admin", "Admin tools").AddSubcommandGroup(
		builders.NewSubcommandGroup("roles", "Manage roles").AddSubcommand(
			builders.NewSubcommand("assign", "Assign a role").AddOptions(
				builders.StringOption("reason", "Audit reason").SetAutocomplete(true),
			),
		),
	)
	inspectDef := builders.NewUserContextCommand("Inspect User")

	r.MustCommand(pingDef, func(c *discord.InteractionContext) error {
		appendTrace("ping")
		_, err := c.ReplyContent(c.Context(), "pong", false)
		return err
	})
	if err := r.RegisterDefinitions(adminDef, inspectDef); err != nil {
		t.Fatalf("RegisterDefinitions: %v", err)
	}

	doneEvents := make(chan string, 8)
	r.SubcommandGroup("admin", "roles", "assign", func(c *discord.InteractionContext) error {
		appendTrace("admin.roles.assign")
		_, err := c.ReplyContent(c.Context(), "assigned", true)
		doneEvents <- "subcmd"
		return err
	})
	r.UserCommand("Inspect User", func(c *discord.InteractionContext) error {
		target, _ := c.TargetID()
		_, err := c.ReplyContent(c.Context(), "inspect:"+target.String(), true)
		doneEvents <- "usercmd"
		return err
	})
	r.AutocompleteOption("admin", "reason", func(c *discord.InteractionContext) error {
		_, _, typed, _ := c.Options().Focused()
		err := c.Autocomplete(c.Context(), types.ApplicationCommandOptionChoice{Name: "Match: " + typed, Value: typed})
		doneEvents <- "auto"
		return err
	})
	r.MustButton("ticket:close:{id}", func(c *discord.InteractionContext) error {
		tid, _ := c.Params.Snowflake("id")
		_, err := c.ReplyContent(c.Context(), "closed:"+tid.String(), false)
		doneEvents <- "button"
		return err
	})
	r.MustSelectMenu("role:pick:{guild}", func(c *discord.InteractionContext) error {
		_, err := c.ReplyContent(c.Context(), c.Params.Value("guild")+":"+strings.Join(c.Values(), ","), true)
		doneEvents <- "select"
		return err
	})
	r.MustModal("feedback:{kind}", func(c *discord.InteractionContext) error {
		msg, _ := c.ModalValue("details")
		_, err := c.ReplyContent(c.Context(), c.Params.Value("kind")+":"+msg, true)
		doneEvents <- "modal"
		return err
	})
	r.Slash("panic_cmd", func(_ *discord.InteractionContext) error {
		panic("kaput")
	})

	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	// Verify SyncGlobal & SyncGuild push definitions cleanly.
	if synced, err := r.SyncGlobal(ctx, 1001); err != nil || len(synced) != 3 {
		t.Fatalf("SyncGlobal = (%d, %v), want 3 definitions", len(synced), err)
	}
	if synced, err := r.SyncGuild(ctx, 1001, 7001); err != nil || len(synced) != 3 {
		t.Fatalf("SyncGuild = (%d, %v), want 3 definitions", len(synced), err)
	}
	mu.Lock()
	if len(globalSyncCmds) != 3 || len(guildSyncCmds) != 3 {
		t.Fatalf("synced command counts global=%d guild=%d", len(globalSyncCmds), len(guildSyncCmds))
	}
	mu.Unlock()

	// Dispatch interactions over Gateway stream.
	srv.broadcastDispatch(2, "INTERACTION_CREATE", map[string]any{
		"id": "101", "application_id": "1001", "type": 2, "token": "t1", "version": 1,
		"data": map[string]any{"name": "ping", "type": 1},
	})
	srv.broadcastDispatch(3, "INTERACTION_CREATE", map[string]any{
		"id": "102", "application_id": "1001", "type": 2, "token": "t2", "version": 1,
		"data": map[string]any{
			"name": "admin", "type": 1,
			"options": []any{map[string]any{
				"name": "roles", "type": 2,
				"options": []any{map[string]any{"name": "assign", "type": 1}},
			}},
		},
	})
	srv.broadcastDispatch(4, "INTERACTION_CREATE", map[string]any{
		"id": "103", "application_id": "1001", "type": 2, "token": "t3", "version": 1,
		"data": map[string]any{"name": "Inspect User", "type": 2, "target_id": "8888"},
	})
	srv.broadcastDispatch(5, "INTERACTION_CREATE", map[string]any{
		"id": "104", "application_id": "1001", "type": 4, "token": "t4", "version": 1,
		"data": map[string]any{
			"name":    "admin",
			"options": []any{map[string]any{"name": "reason", "type": 3, "value": "typo", "focused": true}},
		},
	})
	srv.broadcastDispatch(6, "INTERACTION_CREATE", map[string]any{
		"id": "105", "application_id": "1001", "type": 3, "token": "t5", "version": 1,
		"data": map[string]any{"custom_id": "ticket:close:777", "component_type": 2},
	})
	srv.broadcastDispatch(7, "INTERACTION_CREATE", map[string]any{
		"id": "106", "application_id": "1001", "type": 3, "token": "t6", "version": 1,
		"data": map[string]any{"custom_id": "role:pick:7001", "component_type": 3, "values": []string{"mod", "dev"}},
	})
	srv.broadcastDispatch(8, "INTERACTION_CREATE", map[string]any{
		"id": "107", "application_id": "1001", "type": 5, "token": "t7", "version": 1,
		"data": map[string]any{
			"custom_id": "feedback:bug",
			"components": []any{map[string]any{
				"type":  18,
				"label": "Details",
				"component": map[string]any{
					"type": 4, "custom_id": "details", "style": 2, "value": "crashed",
				},
			}},
		},
	})
	srv.broadcastDispatch(9, "INTERACTION_CREATE", map[string]any{
		"id": "108", "application_id": "1001", "type": 2, "token": "t8", "version": 1,
		"data": map[string]any{"name": "panic_cmd", "type": 1},
	})

	expectedDone := map[string]bool{"subcmd": false, "usercmd": false, "auto": false, "button": false, "select": false, "modal": false}
	for range len(expectedDone) {
		select {
		case tag := <-doneEvents:
			expectedDone[tag] = true
		case <-ctx.Done():
			t.Fatalf("timed out waiting for routed interactions, got %+v", expectedDone)
		}
	}

	// RecoverMiddleware must forward panic as error into OnError without crashing.
	select {
	case rerr := <-errCh:
		if rerr == nil || !strings.Contains(rerr.Error(), "panic recovered: kaput") {
			t.Fatalf("recovered error = %v", rerr)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for panic OnError")
	}

	// Verify coexistence with Message.CollectComponents for unrouted custom_ids.
	msg, err := client.Messages.SendContent(ctx, 3001, "pick")
	if err != nil {
		t.Fatalf("SendContent: %v", err)
	}
	col := msg.CollectComponents(ctx, collectors.Options[*discord.Interaction]{
		Max:     1,
		Timeout: 2 * time.Second,
	})
	srv.broadcastDispatch(10, "INTERACTION_CREATE", map[string]any{
		"id": "109", "application_id": "1001", "type": 3, "token": "t9", "version": 1,
		"message": map[string]any{"id": "5050", "channel_id": "3001"},
		"data":    map[string]any{"custom_id": "adhoc_unrouted_btn", "component_type": 2},
	})
	got, ok := col.Next(ctx)
	if !ok {
		t.Fatalf("CollectComponents failed: endReason=%q", col.EndReason())
	}
	if got.CustomID() != "adhoc_unrouted_btn" {
		t.Fatalf("CollectComponents CustomID = %q", got.CustomID())
	}
	select {
	case err := <-errCh:
		t.Fatalf("unexpected router error during coexistence: %v", err)
	default:
	}

	traceMu.Lock()
	hasPingOrder := false
	for i := 0; i+2 < len(trace); i++ {
		if trace[i] == "mw1" && trace[i+1] == "mw2" && trace[i+2] == "ping" {
			hasPingOrder = true
			break
		}
	}
	if !hasPingOrder {
		t.Fatalf("expected [mw1 mw2 ping] middleware sequence in trace, got %v", trace)
	}
	traceMu.Unlock()

	mu.Lock()
	defer mu.Unlock()
	var contents []string
	for _, cb := range callbackBodies {
		if cb.Data != nil {
			if c, ok := cb.Data.Content.Unwrap(); ok {
				contents = append(contents, c)
			}
		}
	}
	for _, want := range []string{"pong", "assigned", "inspect:8888", "closed:777", "7001:mod,dev", "bug:crashed"} {
		if !slices.Contains(contents, want) {
			t.Fatalf("missing response content %q in %v", want, contents)
		}
	}
}

func TestClientWebhookHandlerEndToEnd(t *testing.T) {
	t.Parallel()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pubHex := hex.EncodeToString(pub)

	var (
		mu             sync.Mutex
		restCalls      int
		restCallbackCB types.InteractionCallbackResponse
	)
	restSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		restCalls++
		_ = jsonv2.Unmarshal(body, &restCallbackCB)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = jsonv2.MarshalWrite(w, map[string]any{
			"resource": map[string]any{
				"message": map[string]any{
					"id":         "9501",
					"channel_id": "3001",
					"content":    "stored-via-rest",
					"timestamp":  time.Now().UTC().Format(time.RFC3339),
					"author":     map[string]any{"id": "1001", "username": "bot", "discriminator": "0", "bot": true},
				},
			},
		})
	}))
	defer restSrv.Close()

	// Empty token proves HTTP Webhook mode works without opening Gateway WS.
	client, err := discord.New("", discord.WithRESTOptions(rest.WithBaseURL(restSrv.URL+"/api")))
	if err != nil {
		t.Fatalf("discord.New: %v", err)
	}

	r := client.Router()
	r.Slash("greet", func(c *discord.InteractionContext) error {
		name := "stranger"
		if c.User() != nil {
			name = c.User().Username()
		}
		_, err := c.ReplyContent(c.Context(), "Hello, "+name+"!", false)
		return err
	})
	r.MustButton("ticket:close:{id}", func(c *discord.InteractionContext) error {
		id, _ := c.Params.Snowflake("id")
		_, err := c.Update(c.Context(), discord.ReplyOptions{
			Content: option.Some("Ticket closed: " + id.String()),
		})
		return err
	})

	withRespMsgCh := make(chan *discord.Message, 1)
	r.Slash("withresp", func(c *discord.InteractionContext) error {
		msg, err := c.Reply(c.Context(), discord.ReplyOptions{
			Content:      option.Some("stored-via-rest"),
			WithResponse: true,
		})
		if err != nil {
			return err
		}
		withRespMsgCh <- msg
		return nil
	})

	wh, err := client.WebhookHandler(pubHex)
	if err != nil {
		t.Fatalf("WebhookHandler: %v", err)
	}
	httpSrv := httptest.NewServer(wh)
	defer httpSrv.Close()

	postSigned := func(payload string, tamperSig bool) (*http.Response, []byte) {
		body := []byte(payload)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL, bytes.NewReader(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		nowTS := time.Now().Unix()
		signDiscordHTTP(req, priv, strconv.FormatInt(nowTS, 10), body)
		if tamperSig {
			req.Header.Set(router.HeaderTimestamp, strconv.FormatInt(nowTS+1, 10))
		}
		resp, err := httpSrv.Client().Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		defer resp.Body.Close()
		respBody, _ := io.ReadAll(resp.Body)
		return resp, respBody
	}

	// 1. Tampered signature -> 401.
	respBad, _ := postSigned(`{"id":"1","application_id":"2","type":1,"token":"t","version":1}`, true)
	if respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("tampered status = %d, want 401", respBad.StatusCode)
	}

	// 2. PING -> 200 {"type":1}.
	respPing, pingBody := postSigned(`{"id":"1","application_id":"2","type":1,"token":"t","version":1}`, false)
	if respPing.StatusCode != http.StatusOK || strings.TrimSpace(string(pingBody)) != `{"type":1}` {
		t.Fatalf("PING = (%d, %q)", respPing.StatusCode, string(pingBody))
	}

	// 3. Slash command -> synchronous 200 JSON without REST call.
	respGreet, greetBody := postSigned(`{"id":"2","application_id":"1001","type":2,"token":"t2","version":1,"user":{"id":"42","username":"Alice","discriminator":"0"},"data":{"name":"greet","type":1}}`, false)
	if respGreet.StatusCode != http.StatusOK {
		t.Fatalf("greet status = %d, body = %s", respGreet.StatusCode, greetBody)
	}
	var greetCB types.InteractionCallbackResponse
	if err := jsonv2.Unmarshal(greetBody, &greetCB); err != nil {
		t.Fatalf("unmarshal greet cb: %v", err)
	}
	if greetCB.Type != types.InteractionCallbackChannelMessageWithSource || greetCB.Data.Content.ValueOr("") != "Hello, Alice!" {
		t.Fatalf("greetCB = %+v", greetCB)
	}
	mu.Lock()
	if restCalls != 0 {
		t.Fatalf("expected 0 REST calls for direct webhook reply, got %d", restCalls)
	}
	mu.Unlock()

	// 4. Parametric button -> synchronous 200 UpdateMessage (type 7).
	respBtn, btnBody := postSigned(`{"id":"3","application_id":"1001","type":3,"token":"t3","version":1,"data":{"custom_id":"ticket:close:123456789012345678","component_type":2}}`, false)
	if respBtn.StatusCode != http.StatusOK {
		t.Fatalf("button status = %d", respBtn.StatusCode)
	}
	var btnCB types.InteractionCallbackResponse
	if err := jsonv2.Unmarshal(btnBody, &btnCB); err != nil {
		t.Fatalf("unmarshal button cb: %v", err)
	}
	if btnCB.Type != types.InteractionCallbackUpdateMessage || btnCB.Data.Content.ValueOr("") != "Ticket closed: 123456789012345678" {
		t.Fatalf("btnCB = %+v", btnCB)
	}

	// 5. WithResponse=true delegates via REST callback and returns 202 Accepted on webhook HTTP response.
	respWith, _ := postSigned(`{"id":"4","application_id":"1001","type":2,"token":"t4","version":1,"data":{"name":"withresp","type":1}}`, false)
	if respWith.StatusCode != http.StatusAccepted {
		t.Fatalf("withresp status = %d, want 202", respWith.StatusCode)
	}
	msg := <-withRespMsgCh
	if msg == nil || msg.ID() != 9501 || msg.Content() != "stored-via-rest" {
		t.Fatalf("withResp msg = %+v", msg)
	}
	if cached, ok := client.Messages.Cache(3001, 9501); !ok || cached.Content() != "stored-via-rest" {
		t.Fatalf("expected with_response message to be cached, got (%+v, %v)", cached, ok)
	}
	mu.Lock()
	if restCalls != 1 || restCallbackCB.Data.Content.ValueOr("") != "stored-via-rest" {
		t.Fatalf("REST fallback = calls:%d cb:%+v", restCalls, restCallbackCB)
	}
	mu.Unlock()
}
