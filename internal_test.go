package discord

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/collectors"
	"github.com/discordgox/discordgox/gateway"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/types"
)

func TestTask1PanicRecoveryPoolSyncOrderedAndRouter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// 1. Synchronous dispatch panic recovery
	var syncPanics atomic.Int32
	cSync, err := New("Bot tok",
		WithSyncEvents(true),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		WithPanicHandler(func(ev any, rec any, stack []byte) {
			if len(stack) == 0 {
				t.Error("expected non-empty stack trace")
			}
			syncPanics.Add(1)
		}),
	)
	if err != nil {
		t.Fatalf("New sync client: %v", err)
	}
	defer func() { _ = cSync.Close(ctx) }()
	cSync.OnMessageCreate(func(*MessageCreateEvent) {
		panic("sync boom")
	})
	cSync.handleGatewayDispatch(ctx, 0, "MESSAGE_CREATE", jsontext.Value(`{"id":"1","channel_id":"2","content":"hi"}`))
	if syncPanics.Load() != 1 {
		t.Fatalf("syncPanics = %d, want 1", syncPanics.Load())
	}

	// 2. Async goroutine dispatch panic recovery
	asyncDone := make(chan any, 1)
	cAsync, err := New("Bot tok",
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		WithPanicHandler(func(_ any, rec any, _ []byte) {
			asyncDone <- rec
		}),
	)
	if err != nil {
		t.Fatalf("New async client: %v", err)
	}
	defer func() { _ = cAsync.Close(ctx) }()
	cAsync.OnMessageCreate(func(*MessageCreateEvent) {
		panic("async boom")
	})
	cAsync.handleGatewayDispatch(ctx, 0, "MESSAGE_CREATE", jsontext.Value(`{"id":"2","channel_id":"3","content":"hi"}`))
	select {
	case rec := <-asyncDone:
		if rec != "async boom" {
			t.Fatalf("unexpected async panic value: %v", rec)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async panic handler")
	}

	// 3. Ordered channel worker pool panic recovery
	ordDone := make(chan any, 1)
	cOrd, err := New("Bot tok",
		WithOrderedChannelEvents(2),
		WithOrderedChannelQueueSize(4),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		WithPanicHandler(func(_ any, rec any, _ []byte) {
			ordDone <- rec
		}),
	)
	if err != nil {
		t.Fatalf("New ordered client: %v", err)
	}
	defer func() { _ = cOrd.Close(ctx) }()
	cOrd.OnMessageCreate(func(*MessageCreateEvent) {
		panic("ordered boom")
	})
	cOrd.handleGatewayDispatch(ctx, 0, "MESSAGE_CREATE", jsontext.Value(`{"id":"3","channel_id":"4","content":"hi"}`))
	select {
	case rec := <-ordDone:
		if rec != "ordered boom" {
			t.Fatalf("unexpected ordered panic value: %v", rec)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ordered panic handler")
	}

	// 4. Default RecoverMiddleware on Router catches handler panics without crashing
	r := cSync.Router()
	var onErrCalled atomic.Bool
	r.OnError(func(_ *InteractionContext, err error) {
		if strings.Contains(err.Error(), "panic recovered") {
			onErrCalled.Store(true)
		}
	})
	r.Slash("panic_cmd", func(*InteractionContext) error {
		panic("slash explosion")
	})
	handled, err := r.Dispatch(ctx, &Interaction{
		Client: cSync,
		Data: types.InteractionData{
			ID:   10,
			Type: types.InteractionTypeApplicationCommand,
			Data: &types.InteractionPayloadData{Name: "panic_cmd"},
		},
	})
	if !handled || err == nil || !strings.Contains(err.Error(), "panic recovered") || !onErrCalled.Load() {
		t.Fatalf("RecoverMiddleware failed: handled=%v err=%v onErrCalled=%v", handled, err, onErrCalled.Load())
	}
}

func TestTask2OrderedOverflowModesAndLimiterSweeper(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// 1. OrderedOverflowDrop drops when worker queue is saturated without blocking
	dropPool := newChannelEventPool(1, 1, OrderedOverflowDrop, logger)
	started := make(chan struct{})
	gate := make(chan struct{})
	var ran atomic.Int32
	dropPool.Submit(42, func() {
		close(started)
		<-gate
		ran.Add(1)
	})
	<-started
	dropPool.Submit(42, func() { ran.Add(1) }) // fills queue (len=1)
	dropPool.Submit(42, func() { ran.Add(1) }) // must drop immediately
	close(gate)
	dropPool.Close()
	if ran.Load() != 2 {
		t.Fatalf("OrderedOverflowDrop ran=%d, want 2 (1 executing + 1 queued)", ran.Load())
	}

	// 2. OrderedOverflowBlock blocks until worker drains and executes all in FIFO order
	blockPool := newChannelEventPool(1, 1, OrderedOverflowBlock, logger)
	bStarted := make(chan struct{})
	bGate := make(chan struct{})
	var mu sync.Mutex
	var order []int
	blockPool.Submit(7, func() {
		close(bStarted)
		<-bGate
		mu.Lock()
		order = append(order, 1)
		mu.Unlock()
	})
	<-bStarted
	blockPool.Submit(7, func() {
		mu.Lock()
		order = append(order, 2)
		mu.Unlock()
	})
	submitted := make(chan struct{})
	go func() {
		blockPool.Submit(7, func() {
			mu.Lock()
			order = append(order, 3)
			mu.Unlock()
		})
		close(submitted)
	}()
	time.Sleep(15 * time.Millisecond)
	close(bGate)
	<-submitted
	blockPool.Close()
	if len(order) != 3 || order[0] != 1 || order[1] != 2 || order[2] != 3 {
		t.Fatalf("OrderedOverflowBlock FIFO order mismatch: %v", order)
	}

	// 3. OrderedOverflowAsync fallback does not block and runs all tasks
	asyncPool := newChannelEventPool(1, 1, OrderedOverflowAsync, logger)
	aStarted := make(chan struct{})
	aGate := make(chan struct{})
	var aRan atomic.Int32
	asyncPool.Submit(99, func() {
		close(aStarted)
		<-aGate
		aRan.Add(1)
	})
	<-aStarted
	asyncPool.Submit(99, func() { aRan.Add(1) })
	asyncDone := make(chan struct{})
	asyncPool.Submit(99, func() {
		aRan.Add(1)
		close(asyncDone)
	})
	<-asyncDone // overflow task ran async even while aGate is still open
	close(aGate)
	asyncPool.Close()
	if aRan.Load() != 3 {
		t.Fatalf("OrderedOverflowAsync ran=%d, want 3", aRan.Load())
	}
}

func TestConnectReadyApplicationIDAndSweeperLifecycle(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()

		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":60000}}`))
		_, _, err = conn.Read(ctx) // Op 2 Identify
		if err != nil {
			return
		}
		readyFrame := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"100","username":"testbot"},"guilds":[],"session_id":"sess1","resume_gateway_url":"` + "ws" + strings.TrimPrefix(r.Host, "") + `","application":{"id":"888888"}}}`
		// Build a valid resume URL matching the test server host:
		readyFrame = fmt.Sprintf(`{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"100","username":"testbot"},"guilds":[],"session_id":"sess1","resume_gateway_url":"ws://%s","application":{"id":"888888"}}}`, r.Host)
		_ = conn.Write(ctx, websocket.MessageText, []byte(readyFrame))
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")

	c, err := New("Bot tok",
		WithIntents(bitfield.IntentGuilds),
		WithShardCount(1),
		WithShardIDs(0),
		WithCompression(gateway.CompressionNone),
		WithDisableCompression(true),
		WithSessionStore(gateway.NewMemorySessionStore()),
		WithGatewayURL(wsURL),
		WithIdentifyWindow(10*time.Millisecond),
		WithDialOptions(&websocket.DialOptions{}),
		WithCacheConfig(cache.DefaultConfig()),
		WithSweeper(cache.SweeperConfig{Interval: time.Minute, MessageLifetime: time.Hour}),
		WithPartials(PartialsAll),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		WithOrderedChannelOverflow(OrderedOverflowDrop),
		WithPresence(builders.NewPresence().SetStatus(types.PresenceStatusOnline).SetAFK(false).Build()),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.ApplicationID() != 0 {
		t.Fatalf("ApplicationID before READY = %d, want 0", c.ApplicationID())
	}

	readyCh := make(chan Snowflake, 1)
	c.OnReady(func(ev *ReadyEvent) {
		readyCh <- ev.ApplicationID
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect error: %v", err)
	}

	select {
	case appID := <-readyCh:
		if appID != 888888 || c.ApplicationID() != 888888 {
			t.Fatalf("ApplicationID mismatch: ev=%d client=%d", appID, c.ApplicationID())
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for READY")
	}

	if su, ok := c.SelfUser(); !ok || su.ID() != 100 {
		t.Fatalf("SelfUser = (%+v, %v)", su, ok)
	}
	_ = c.Ping()
	if err := c.Close(context.Background()); err != nil {
		t.Fatalf("Close error: %v", err)
	}
}

func TestTask2GuildCreateFullHydrationAndSafeClones(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	c, err := New("Bot tok",
		WithSyncEvents(true),
		WithCacheConfig(cache.WithSafeClones(cache.DefaultConfig())),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = c.Close(ctx) }()

	guildJSON := `{
		"id":"100","name":"Hydrated","owner_id":"2",
		"roles":[{"id":"10","name":"@everyone","permissions":"0"}],
		"channels":[{"id":"20","type":2,"name":"voice"}],
		"members":[{"user":{"id":"2","username":"alice"},"roles":["10"],"joined_at":"2026-01-01T00:00:00Z"}],
		"presences":[{"user":{"id":"2"},"guild_id":"100","status":"online","activities":[{"name":"Chess","type":0,"buttons":["Spectate"]}]}],
		"stage_instances":[{"id":"30","guild_id":"100","channel_id":"20","topic":"Live Q&A","privacy_level":2}],
		"guild_scheduled_events":[{"id":"40","guild_id":"100","name":"Launch","scheduled_start_time":"2026-06-01T00:00:00Z","privacy_level":2,"status":1,"entity_type":3}],
		"soundboard_sounds":[{"sound_id":"50","guild_id":"100","name":"Chime","volume":1}]
	}`
	c.handleGatewayDispatch(ctx, 0, "GUILD_CREATE", jsontext.Value(guildJSON))

	g, ok := c.Guilds.Cache(100)
	if !ok {
		t.Fatal("expected guild 100 cached")
	}
	m, ok := g.Members().Cache(2)
	if !ok {
		t.Fatal("expected member 2 cached")
	}
	if p, ok := m.Presence(); !ok || p.Status != types.PresenceStatusOnline || len(p.Activities) != 1 {
		t.Fatalf("Member.Presence() = (%+v, %v)", p, ok)
	} else {
		p.Activities[0].Buttons[0] = "MUTATED"
		p2, _ := m.Presence()
		if p2.Activities[0].Buttons[0] != "Spectate" {
			t.Fatal("SafeClones failed to isolate Presence mutation")
		}
	}
	if evs, err := g.ScheduledEvents().CacheAll(ctx); err != nil || len(evs) != 1 || evs[0].Name != "Launch" {
		t.Fatalf("ScheduledEvents.CacheAll = (%+v, %v)", evs, err)
	}
	if sbs, err := g.Soundboard().CacheAll(ctx); err != nil || len(sbs) != 1 || sbs[0].Name != "Chime" {
		t.Fatalf("Soundboard.CacheAll = (%+v, %v)", sbs, err)
	}
	if st, ok, err := c.State.StageInstances.Get(ctx, 20); err != nil || !ok || st.Topic != "Live Q&A" {
		t.Fatalf("StageInstances.Get = (%+v, %v, %v)", st, ok, err)
	}
}

func TestTask3SmartSyncMiddlewaresAndRequestOptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	var (
		mu          sync.Mutex
		putCount    atomic.Int32
		failNextGet atomic.Bool
		lastHeaders http.Header
		recorded    []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastHeaders = r.Header.Clone()
		recorded = append(recorded, r.Method+" "+r.URL.Path)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/commands"):
			if r.Method == http.MethodGet {
				if failNextGet.Load() {
					http.Error(w, `{"message":"err"}`, http.StatusInternalServerError)
					return
				}
				// Reordered command slice, server-assigned IDs, and JSON int number decoded later as float64
				_, _ = w.Write([]byte(`[
					{"id":"2","application_id":"55555","version":"9","name":"mod","description":"Mod","type":1,"default_member_permissions":"8192","nsfw":false},
					{"id":"1","application_id":"55555","version":"9","name":"ping","description":"Ping","type":1,"options":[{"type":4,"name":"count","description":"n","required":false,"choices":[{"name":"One","value":1}]}]}
				]`))
				return
			}
			if r.Method == http.MethodPut {
				putCount.Add(1)
				_, _ = w.Write([]byte(`[{"id":"1","name":"ping"}]`))
				return
			}
		case strings.HasSuffix(p, "/guilds/100/channels"):
			_, _ = w.Write([]byte(`[{"id":"200","guild_id":"100","name":"general"}]`))
			return
		case strings.HasSuffix(p, "/typing"):
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Method == http.MethodPut && strings.Contains(p, "/reactions/"):
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Method == http.MethodDelete && strings.Contains(p, "/reactions/"):
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Method == http.MethodDelete && strings.Contains(p, "/messages/@original"):
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Method == http.MethodPost && strings.Contains(p, "/interactions/") && strings.HasSuffix(p, "/callback"):
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			_, _ = w.Write([]byte(`{"id":"200","channel_id":"200","guild_id":"100","name":"ok","username":"alice","author":{"id":"300","username":"alice"}}`))
		}
	}))
	defer srv.Close()

	c, err := New("Bot tok",
		WithSyncEvents(true),
		WithRESTOptions(rest.WithBaseURL(srv.URL)),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = c.Close(ctx) }()

	r := c.Router()
	_ = r.Command(builders.NewSlashCommand("ping", "Ping").AddOptions(
		builders.IntegerOption("count", "n").AddChoice("One", 1),
	), func(*InteractionContext) error { return nil })
	_ = r.Command(builders.NewSlashCommand("mod", "Mod").SetDefaultMemberPermissions(bitfield.PermissionManageMessages), func(*InteractionContext) error { return nil })

	// Before READY, appID=0 fails cleanly
	if _, err := r.SyncGlobal(ctx, 0); !errors.Is(err, ErrApplicationIDUnknown) {
		t.Fatalf("SyncGlobal before READY err = %v, want ErrApplicationIDUnknown", err)
	}
	if _, err := r.SmartSyncGlobal(ctx, 0); !errors.Is(err, ErrApplicationIDUnknown) {
		t.Fatalf("SmartSyncGlobal before READY err = %v, want ErrApplicationIDUnknown", err)
	}

	// Simulate READY with Application ID
	c.handleGatewayDispatch(ctx, 0, "READY", jsontext.Value(`{"v":10,"user":{"id":"1","username":"bot"},"guilds":[],"session_id":"s","resume_gateway_url":"wss://r","application":{"id":"55555"}}`))
	if c.ApplicationID() != 55555 {
		t.Fatalf("ApplicationID = %d, want 55555", c.ApplicationID())
	}

	// SmartSync matches semantically -> skips PUT
	if _, err := r.SmartSyncGlobal(ctx, 0); err != nil || putCount.Load() != 0 {
		t.Fatalf("SmartSyncGlobal unchanged: err=%v putCount=%d", err, putCount.Load())
	}
	if _, err := r.SmartSyncGuild(ctx, 0, 100); err != nil || putCount.Load() != 0 {
		t.Fatalf("SmartSyncGuild unchanged: err=%v putCount=%d", err, putCount.Load())
	}

	// On GET failure, SmartSync returns error immediately WITHOUT calling PUT
	failNextGet.Store(true)
	if _, err := r.SmartSyncGlobal(ctx, 0); err == nil || putCount.Load() != 0 {
		t.Fatalf("expected SmartSyncGlobal GET failure without PUT, got err=%v puts=%d", err, putCount.Load())
	}
	if _, err := r.SmartSyncGuild(ctx, 0, 100); err == nil || putCount.Load() != 0 {
		t.Fatalf("expected SmartSyncGuild GET failure without PUT, got err=%v puts=%d", err, putCount.Load())
	}
	failNextGet.Store(false)

	// Diff triggers PUT
	r.MustCommand(builders.NewSlashCommand("extra", "Extra"), func(*InteractionContext) error { return nil })
	if _, err := r.SmartSyncGlobal(ctx, 0); err != nil || putCount.Load() != 1 {
		t.Fatalf("SmartSyncGlobal diff: err=%v putCount=%d", err, putCount.Load())
	}
	if _, err := r.SmartSyncGuild(ctx, 0, 100); err != nil || putCount.Load() != 2 {
		t.Fatalf("SmartSyncGuild diff: err=%v putCount=%d", err, putCount.Load())
	}

	// RequirePermissionsMiddleware: member permissions, admin, cache fallback, DM reject
	c.handleGatewayDispatch(ctx, 0, "GUILD_CREATE", jsontext.Value(`{
		"id":"100","name":"G","owner_id":"2",
		"roles":[{"id":"10","name":"@everyone","permissions":"0"},{"id":"11","name":"Mod","permissions":"8192"}],
		"members":[{"user":{"id":"300","username":"moduser"},"roles":["11"]}]
	}`))
	mr := NewRouter(c)
	mr.Use(RequirePermissionsMiddleware(bitfield.PermissionManageMessages))
	mr.Slash("clean", func(*InteractionContext) error { return nil })

	// Direct Member.Permissions
	if ok, err := mr.Dispatch(ctx, &Interaction{Client: c, Data: types.InteractionData{
		ID: 1, Type: types.InteractionTypeApplicationCommand,
		Member: &types.MemberData{Permissions: option.Some(bitfield.PermissionManageMessages), User: &types.UserData{ID: 300}},
		Data:   &types.InteractionPayloadData{Name: "clean"},
	}}); !ok || err != nil {
		t.Fatalf("RequirePermissions direct allow failed: ok=%v err=%v", ok, err)
	}
	// Cache fallback when Member.Permissions is omitted
	if ok, err := mr.Dispatch(ctx, &Interaction{Client: c, Data: types.InteractionData{
		ID: 2, Type: types.InteractionTypeApplicationCommand,
		GuildID: option.Some(Snowflake(100)),
		Member:  &types.MemberData{Roles: []Snowflake{11}, User: &types.UserData{ID: 300}},
		Data:    &types.InteractionPayloadData{Name: "clean"},
	}}); !ok || err != nil {
		t.Fatalf("RequirePermissions cache fallback failed: ok=%v err=%v", ok, err)
	}
	// Missing permission rejected
	if _, err := mr.Dispatch(ctx, &Interaction{Client: c, Data: types.InteractionData{
		ID: 3, Type: types.InteractionTypeApplicationCommand,
		Member: &types.MemberData{Permissions: option.Some(bitfield.PermissionSendMessages), User: &types.UserData{ID: 301}},
		Data:   &types.InteractionPayloadData{Name: "clean"},
	}}); !errors.Is(err, ErrMissingPermissions) {
		t.Fatalf("expected ErrMissingPermissions, got %v", err)
	}
	// DM without Member rejected
	if _, err := mr.Dispatch(ctx, &Interaction{Client: c, Data: types.InteractionData{
		ID: 4, Type: types.InteractionTypeApplicationCommand, User: &types.UserData{ID: 301},
		Data: &types.InteractionPayloadData{Name: "clean"},
	}}); !errors.Is(err, ErrMissingPermissions) {
		t.Fatalf("expected ErrMissingPermissions for DM, got %v", err)
	}

	// Unknown/future permission bit rejected when missing, allowed when held
	const futurePerm = bitfield.Permissions(1 << 53)
	ur := NewRouter(c)
	ur.Use(RequirePermissionsMiddleware(futurePerm))
	ur.Slash("future", func(*InteractionContext) error { return nil })
	if _, err := ur.Dispatch(ctx, &Interaction{Client: c, Data: types.InteractionData{
		ID: 40, Type: types.InteractionTypeApplicationCommand,
		Member: &types.MemberData{Permissions: option.Some(bitfield.PermissionSendMessages), User: &types.UserData{ID: 301}},
		Data:   &types.InteractionPayloadData{Name: "future"},
	}}); !errors.Is(err, ErrMissingPermissions) || !strings.Contains(err.Error(), "0x20000000000000") {
		t.Fatalf("expected ErrMissingPermissions with 0x20000000000000 for unknown bit, got %v", err)
	}
	if ok, err := ur.Dispatch(ctx, &Interaction{Client: c, Data: types.InteractionData{
		ID: 41, Type: types.InteractionTypeApplicationCommand,
		Member: &types.MemberData{Permissions: option.Some(futurePerm), User: &types.UserData{ID: 301}},
		Data:   &types.InteractionPayloadData{Name: "future"},
	}}); !ok || err != nil {
		t.Fatalf("expected unknown bit allow when present, ok=%v err=%v", ok, err)
	}

	// CooldownMiddleware + lazy pruning (>1024 entries)
	cdRouter := NewRouter(c)
	cdRouter.Use(CooldownMiddleware(50 * time.Millisecond))
	cdRouter.Slash("cd", func(*InteractionContext) error { return nil })
	cdInter := &Interaction{Client: c, Data: types.InteractionData{
		ID: 5, Type: types.InteractionTypeApplicationCommand, User: &types.UserData{ID: 400},
		Data: &types.InteractionPayloadData{Name: "cd"},
	}}
	if _, err := cdRouter.Dispatch(ctx, cdInter); err != nil {
		t.Fatalf("first cooldown call failed: %v", err)
	}
	if _, err := cdRouter.Dispatch(ctx, cdInter); !errors.Is(err, ErrCooldownActive) {
		t.Fatalf("second rapid call = %v, want ErrCooldownActive", err)
	}
	time.Sleep(60 * time.Millisecond)
	if _, err := cdRouter.Dispatch(ctx, cdInter); err != nil {
		t.Fatalf("call after cooldown expiry failed: %v", err)
	}
	for i := range 1030 {
		if _, err := cdRouter.Dispatch(ctx, &Interaction{Client: c, Data: types.InteractionData{
			ID: 6, Type: types.InteractionTypeApplicationCommand, User: &types.UserData{ID: Snowflake(5000 + i)},
			Data: &types.InteractionPayloadData{Name: "cd"},
		}}); err != nil {
			t.Fatalf("pruning batch i=%d err=%v", i, err)
		}
	}

	// Custom Cooldown keyFn
	customRouter := NewRouter(c)
	customRouter.Use(CooldownMiddleware(40*time.Millisecond, func(ic *InteractionContext) string {
		gid, _ := ic.GuildID()
		return fmt.Sprintf("g:%d", gid)
	}))
	customRouter.Slash("gcd", func(*InteractionContext) error { return nil })
	if _, err := customRouter.Dispatch(ctx, &Interaction{Client: c, Data: types.InteractionData{
		ID: 7, Type: types.InteractionTypeApplicationCommand, GuildID: option.Some(Snowflake(99)),
		User: &types.UserData{ID: 1}, Data: &types.InteractionPayloadData{Name: "gcd"},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := customRouter.Dispatch(ctx, &Interaction{Client: c, Data: types.InteractionData{
		ID: 8, Type: types.InteractionTypeApplicationCommand, GuildID: option.Some(Snowflake(99)),
		User: &types.UserData{ID: 2}, Data: &types.InteractionPayloadData{Name: "gcd"},
	}}); !errors.Is(err, ErrCooldownActive) {
		t.Fatalf("custom keyFn guild cooldown expected ErrCooldownActive, got %v", err)
	}

	// Verify RequestOption propagation across Managers & Structures
	reqOpts := []rest.RequestOption{rest.WithReason("trace-reason"), rest.WithHeader("X-Trace", "yes")}
	checkHeaders := func(op string) {
		t.Helper()
		mu.Lock()
		h := lastHeaders
		mu.Unlock()
		if h.Get("X-Trace") != "yes" || h.Get("X-Audit-Log-Reason") == "" {
			t.Fatalf("%s did not propagate RequestOptions: headers=%v", op, h)
		}
	}
	g, _ := c.Guilds.Fetch(ctx, 100, reqOpts...)
	checkHeaders("Guilds.Fetch")
	_, _ = c.Guilds.FetchWithCounts(ctx, 100, true, reqOpts...)
	checkHeaders("Guilds.FetchWithCounts")
	_, _ = g.Fetch(ctx, reqOpts...)
	checkHeaders("Guild.Fetch")

	ch, _ := c.Channels.Fetch(ctx, 200, reqOpts...)
	checkHeaders("Channels.Fetch")
	_, _ = c.Channels.FetchGuildChannels(ctx, 100, reqOpts...)
	checkHeaders("Channels.FetchGuildChannels")
	_, _ = ch.Fetch(ctx, reqOpts...)
	checkHeaders("Channel.Fetch")
	_, _ = ch.Edit(ctx, rest.ModifyChannelParams{Name: option.Some("ch2")}, reqOpts...)
	checkHeaders("Channel.Edit")
	_, _ = ch.SendContent(ctx, "hi", reqOpts...)
	checkHeaders("Channel.SendContent")
	_, _ = ch.SendBuilder(ctx, builders.NewMessage().SetContent("b"), reqOpts...)
	checkHeaders("Channel.SendBuilder")
	_ = ch.TriggerTyping(ctx, reqOpts...)
	checkHeaders("Channel.TriggerTyping")
	_, _ = ch.Delete(ctx, reqOpts...)
	checkHeaders("Channel.Delete")

	u, _ := c.Users.Fetch(ctx, 300, reqOpts...)
	checkHeaders("Users.Fetch")
	_, _ = u.Fetch(ctx, reqOpts...)
	checkHeaders("User.Fetch")
	_, _ = u.CreateDM(ctx, reqOpts...)
	checkHeaders("User.CreateDM")
	_, _ = u.Send(ctx, rest.CreateMessageParams{Content: option.Some("dm")}, reqOpts...)
	checkHeaders("User.Send")
	_, _ = u.SendBuilder(ctx, builders.NewMessage().SetContent("dmb"), reqOpts...)
	checkHeaders("User.SendBuilder")

	msg, _ := c.Messages.Fetch(ctx, 200, 400, reqOpts...)
	checkHeaders("Messages.Fetch")
	_, _ = c.Messages.FetchMany(ctx, 200, rest.GetMessagesParams{Limit: 5}, reqOpts...)
	checkHeaders("Messages.FetchMany")
	_, _ = msg.Fetch(ctx, reqOpts...)
	checkHeaders("Message.Fetch")
	_, _ = msg.ReplyContent(ctx, "rep", reqOpts...)
	checkHeaders("Message.ReplyContent")
	_, _ = msg.ReplyBuilder(ctx, builders.NewMessage().SetContent("repb"), reqOpts...)
	checkHeaders("Message.ReplyBuilder")
	_, _ = msg.EditContent(ctx, "ed", reqOpts...)
	checkHeaders("Message.EditContent")
	_, _ = msg.EditBuilder(ctx, builders.NewMessage().SetContent("edb"), reqOpts...)
	checkHeaders("Message.EditBuilder")
	_ = msg.React(ctx, "👍", reqOpts...)
	checkHeaders("Message.React")
	_ = msg.Unreact(ctx, "👍", reqOpts...)
	checkHeaders("Message.Unreact")
	_, _ = msg.EndPoll(ctx, reqOpts...)
	checkHeaders("Message.EndPoll")
}

func TestRootEventsInteractionsAndSnowflakeHelpers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// ParseSnowflake / MustParseSnowflake
	if id, err := ParseSnowflake("123456789012345678"); err != nil || id != 123456789012345678 {
		t.Fatalf("ParseSnowflake valid = (%d, %v)", id, err)
	}
	if _, err := ParseSnowflake("bad"); err == nil {
		t.Fatal("ParseSnowflake invalid expected error")
	}
	if id := MustParseSnowflake("123456789012345678"); id != 123456789012345678 {
		t.Fatalf("MustParseSnowflake = %d", id)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodDelete || strings.HasSuffix(r.URL.Path, "/callback") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"id":"999","channel_id":"200","content":"ok","author":{"id":"1","username":"bot"}}`))
	}))
	defer srv.Close()

	c, err := New("Bot tok",
		WithSyncEvents(true),
		WithPartials(PartialsAll),
		WithRESTOptions(rest.WithBaseURL(srv.URL)),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = c.Close(ctx) }()

	// Once fires once
	var onceCount atomic.Int32
	Once(c, func(*ResumedEvent) { onceCount.Add(1) })
	c.handleGatewayDispatch(ctx, 0, "RESUMED", jsontext.Value(`{}`))
	c.handleGatewayDispatch(ctx, 0, "RESUMED", jsontext.Value(`{}`))
	if onceCount.Load() != 1 {
		t.Fatalf("Once count = %d, want 1", onceCount.Load())
	}

	// Register and emit full dispatch matrix
	var hits atomic.Int32
	inc := func() { hits.Add(1) }
	c.OnRawDispatch(func(*RawDispatchEvent) { inc() })
	c.OnGuildUpdate(func(*GuildUpdateEvent) { inc() })
	c.OnGuildDelete(func(*GuildDeleteEvent) { inc() })
	c.OnChannelCreate(func(*ChannelCreateEvent) { inc() })
	c.OnChannelUpdate(func(*ChannelUpdateEvent) { inc() })
	c.OnChannelDelete(func(*ChannelDeleteEvent) { inc() })
	c.OnMemberAdd(func(*MemberAddEvent) { inc() })
	c.OnMemberUpdate(func(*MemberUpdateEvent) { inc() })
	c.OnMemberRemove(func(*MemberRemoveEvent) { inc() })
	c.OnMessageDeleteBulk(func(*MessageDeleteBulkEvent) { inc() })
	c.OnReactionRemove(func(*ReactionRemoveEvent) { inc() })
	c.OnVoiceStateUpdate(func(*VoiceStateUpdateEvent) { inc() })
	c.OnVoiceServerUpdate(func(*VoiceServerUpdateEvent) { inc() })
	c.OnGuildEmojisUpdate(func(*GuildEmojisUpdateEvent) { inc() })
	c.OnGuildIntegrationsUpdate(func(*GuildIntegrationsUpdateEvent) { inc() })
	c.OnIntegrationCreate(func(*IntegrationCreateEvent) { inc() })
	c.OnIntegrationUpdate(func(*IntegrationUpdateEvent) { inc() })
	c.OnIntegrationDelete(func(*IntegrationDeleteEvent) { inc() })
	c.OnGuildMembersChunk(func(*GuildMembersChunkEvent) { inc() })
	c.OnThreadMemberUpdate(func(*ThreadMemberUpdateEvent) { inc() })
	c.OnThreadMembersUpdate(func(*ThreadMembersUpdateEvent) { inc() })
	c.OnInviteDelete(func(*InviteDeleteEvent) { inc() })
	c.OnReactionRemoveAll(func(*ReactionRemoveAllEvent) { inc() })
	c.OnReactionRemoveEmoji(func(*ReactionRemoveEmojiEvent) { inc() })
	c.OnPollVoteRemove(func(*PollVoteRemoveEvent) { inc() })
	c.OnAutoModRuleUpdate(func(*AutoModRuleUpdateEvent) { inc() })
	c.OnAutoModRuleDelete(func(*AutoModRuleDeleteEvent) { inc() })
	c.OnScheduledEventUserAdd(func(*ScheduledEventUserAddEvent) { inc() })
	c.OnScheduledEventUserRemove(func(*ScheduledEventUserRemoveEvent) { inc() })
	c.OnSoundboardSoundUpdate(func(*SoundboardSoundUpdateEvent) { inc() })
	c.OnSoundboardSoundDelete(func(*SoundboardSoundDeleteEvent) { inc() })
	c.OnSoundboardSoundsUpdate(func(*SoundboardSoundsUpdateEvent) { inc() })
	c.OnEntitlementUpdate(func(*EntitlementUpdateEvent) { inc() })
	c.OnEntitlementDelete(func(*EntitlementDeleteEvent) { inc() })
	c.OnSubscriptionUpdate(func(*SubscriptionUpdateEvent) { inc() })
	c.OnSubscriptionDelete(func(*SubscriptionDeleteEvent) { inc() })

	dispatches := []struct{ t, d string }{
		{"GUILD_CREATE", `{"id":"10","name":"G","owner_id":"2"}`},
		{"GUILD_UPDATE", `{"id":"10","name":"G2","owner_id":"2"}`},
		{"CHANNEL_CREATE", `{"id":"20","guild_id":"10","type":0,"name":"c"}`},
		{"CHANNEL_UPDATE", `{"id":"20","guild_id":"10","type":0,"name":"c2"}`},
		{"CHANNEL_DELETE", `{"id":"20","guild_id":"10","type":0,"name":"c2"}`},
		{"GUILD_MEMBER_ADD", `{"guild_id":"10","user":{"id":"2","username":"u"}}`},
		{"GUILD_MEMBER_UPDATE", `{"guild_id":"10","user":{"id":"2","username":"u"},"nick":"n"}`},
		{"GUILD_MEMBER_REMOVE", `{"guild_id":"10","user":{"id":"2","username":"u"}}`},
		{"MESSAGE_DELETE_BULK", `{"ids":["1"],"channel_id":"20"}`},
		{"MESSAGE_REACTION_REMOVE", `{"user_id":"2","channel_id":"20","message_id":"1","emoji":{"name":"👍"}}`},
		{"VOICE_STATE_UPDATE", `{"guild_id":"10","user_id":"2","channel_id":"20","session_id":"vs"}`},
		{"VOICE_SERVER_UPDATE", `{"token":"t","guild_id":"10","endpoint":"e"}`},
		{"GUILD_EMOJIS_UPDATE", `{"guild_id":"10","emojis":[]}`},
		{"GUILD_INTEGRATIONS_UPDATE", `{"guild_id":"10"}`},
		{"INTEGRATION_CREATE", `{"id":"1","guild_id":"10","type":"discord","name":"i"}`},
		{"INTEGRATION_UPDATE", `{"id":"1","guild_id":"10","type":"discord","name":"i2"}`},
		{"INTEGRATION_DELETE", `{"id":"1","guild_id":"10"}`},
		{"GUILD_MEMBERS_CHUNK", `{"guild_id":"10","members":[],"chunk_index":0,"chunk_count":1}`},
		{"THREAD_MEMBER_UPDATE", `{"id":"20","user_id":"2","guild_id":"10"}`},
		{"THREAD_MEMBERS_UPDATE", `{"id":"20","guild_id":"10","member_count":1}`},
		{"INVITE_DELETE", `{"channel_id":"20","code":"abc"}`},
		{"MESSAGE_REACTION_REMOVE_ALL", `{"channel_id":"20","message_id":"1"}`},
		{"MESSAGE_REACTION_REMOVE_EMOJI", `{"channel_id":"20","message_id":"1","emoji":{"name":"👍"}}`},
		{"MESSAGE_POLL_VOTE_REMOVE", `{"user_id":"2","channel_id":"20","message_id":"1","answer_id":1}`},
		{"AUTO_MODERATION_RULE_UPDATE", `{"id":"1","guild_id":"10","name":"r"}`},
		{"AUTO_MODERATION_RULE_DELETE", `{"id":"1","guild_id":"10","name":"r"}`},
		{"GUILD_SCHEDULED_EVENT_USER_ADD", `{"guild_scheduled_event_id":"1","user_id":"2","guild_id":"10"}`},
		{"GUILD_SCHEDULED_EVENT_USER_REMOVE", `{"guild_scheduled_event_id":"1","user_id":"2","guild_id":"10"}`},
		{"GUILD_SOUNDBOARD_SOUND_UPDATE", `{"sound_id":"1","guild_id":"10","name":"s","volume":1}`},
		{"GUILD_SOUNDBOARD_SOUND_DELETE", `{"sound_id":"1","guild_id":"10"}`},
		{"GUILD_SOUNDBOARD_SOUNDS_UPDATE", `{"guild_id":"10","soundboard_sounds":[]}`},
		{"ENTITLEMENT_UPDATE", `{"id":"1","sku_id":"2","application_id":"3","type":8}`},
		{"ENTITLEMENT_DELETE", `{"id":"1","sku_id":"2","application_id":"3","type":8}`},
		{"SUBSCRIPTION_UPDATE", `{"id":"1","user_id":"2","sku_ids":["3"],"status":0}`},
		{"SUBSCRIPTION_DELETE", `{"id":"1","user_id":"2","sku_ids":["3"],"status":0}`},
		{"GUILD_DELETE", `{"id":"10"}`},
	}
	for _, dp := range dispatches {
		c.handleGatewayDispatch(ctx, 0, dp.t, jsontext.Value(dp.d))
	}
	if hits.Load() < 60 {
		t.Fatalf("expected >= 60 event hits (raw + typed), got %d", hits.Load())
	}

	// Interaction helpers & REST callbacks
	var iData types.InteractionData
	if err := jsonv2.Unmarshal([]byte(`{
		"id":"500","application_id":"999","type":2,"token":"tok","version":1,"guild_id":"10","channel_id":"200",
		"message":{"id":"888","channel_id":"200","content":"parent"},
		"data":{"name":"cmd","options":[{"name":"s","type":3,"value":"val"}]}
	}`), &iData); err != nil {
		t.Fatal(err)
	}
	inter := &Interaction{Client: c, Data: iData}
	if inter.Type() != types.InteractionTypeApplicationCommand || inter.ChannelID() != 200 || inter.Message() == nil {
		t.Fatalf("unexpected Interaction getters: type=%v ch=%d msg=%v", inter.Type(), inter.ChannelID(), inter.Message())
	}
	if gid, ok := inter.GuildID(); !ok || gid != 10 {
		t.Fatalf("Interaction.GuildID = (%d, %v)", gid, ok)
	}
	if !inter.Options().Has("s") {
		t.Fatal("OptionResolver.Has(s) should be true")
	}
	if _, ok := inter.Options().Get("s"); !ok {
		t.Fatal("OptionResolver.Get(s) should be true")
	}
	if err := inter.Autocomplete(ctx, types.ApplicationCommandOptionChoice{Name: "A", Value: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := inter.EditReplyContent(ctx, "edited"); err != nil {
		t.Fatal(err)
	}
	if _, err := inter.EditReplyBuilder(ctx, builders.NewMessage().SetContent("eb")); err != nil {
		t.Fatal(err)
	}
	if _, err := inter.FollowUpBuilder(ctx, builders.NewMessage().SetContent("fb"), true); err != nil {
		t.Fatal(err)
	}
	if err := inter.DeleteReply(ctx); err != nil {
		t.Fatal(err)
	}

	// ShowModal on fresh interaction
	modalInter := &Interaction{Client: c, Data: types.InteractionData{ID: 501, ApplicationID: 999, Type: types.InteractionTypeApplicationCommand, Token: "tok"}}
	modal := builders.NewModal("m1", "Form").AddLabel(builders.NewLabel("Field", builders.NewTextInput("f1", types.TextInputStyleShort)))
	if err := modalInter.ShowModal(ctx, modal); err != nil {
		t.Fatal(err)
	}

	// ModalValues extraction
	var modalSubmit types.InteractionData
	_ = jsonv2.Unmarshal([]byte(`{"id":"502","application_id":"999","type":5,"token":"tok","data":{"custom_id":"m1","components":[{"type":18,"label":"Pick","component":{"type":3,"custom_id":"sel","values":["a","b"]}}]}}`), &modalSubmit)
	msInter := &Interaction{Client: c, Data: modalSubmit}
	if vals, ok := msInter.ModalValues("sel"); !ok || len(vals) != 2 {
		t.Fatalf("ModalValues = (%v, %v)", vals, ok)
	}
	_ = bytes.NewReader(nil)
}

func TestRootStructuresSubManagersRouterAndInteractionsCoverage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case r.Method == http.MethodGet && (strings.HasSuffix(p, "/messages") ||
			strings.HasSuffix(p, "/members") ||
			strings.HasSuffix(p, "/members/search") ||
			strings.HasSuffix(p, "/thread-members") ||
			strings.HasSuffix(p, "/webhooks") ||
			strings.HasSuffix(p, "/invites")):
			_, _ = w.Write([]byte(`[{"id":"1","channel_id":"200","user":{"id":"300","username":"alice"},"author":{"id":"300","username":"alice"},"content":"m"}]`))
		case strings.Contains(p, "/threads/archived/"):
			_, _ = w.Write([]byte(`{"threads":[{"id":"250","type":11,"name":"arch"}]}`))
		case strings.Contains(p, "/interactions/") && strings.HasSuffix(p, "/callback"):
			if r.URL.Query().Get("with_response") == "true" {
				_, _ = w.Write([]byte(`{"resource":{"message":{"id":"888","channel_id":"200","content":"cb"}}}`))
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		case r.Method == http.MethodDelete ||
			strings.HasSuffix(p, "/bulk-delete") ||
			strings.Contains(p, "/permissions/") ||
			strings.Contains(p, "/pins/") ||
			strings.Contains(p, "/bans/"):
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte(`{"id":"200","channel_id":"200","guild_id":"100","name":"ok","username":"alice","user":{"id":"300","username":"alice"},"author":{"id":"300","username":"alice"}}`))
		}
	}))
	defer srv.Close()

	c, err := New("Bot tok",
		WithSyncEvents(true),
		WithRESTOptions(rest.WithBaseURL(srv.URL)),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = c.Close(ctx) }()

	// Seed cache entities for CacheAll and structure helpers.
	c.handleGatewayDispatch(ctx, 0, "GUILD_CREATE", jsontext.Value(`{
		"id":"100","name":"Guild100","owner_id":"300","icon":"ic","banner":"bn","splash":"sp",
		"roles":[{"id":"10","name":"@everyone","permissions":"0"}],
		"channels":[{"id":"200","guild_id":"100","type":0,"name":"general","topic":"hi","permission_overwrites":[{"id":"10","type":0}]}],
		"threads":[{"id":"250","guild_id":"100","parent_id":"200","type":11,"name":"th"}],
		"members":[{"user":{"id":"300","username":"alice","bot":true,"avatar":"av","banner":"ub"},"roles":["10"],"joined_at":"2026-01-01T00:00:00Z"}]
	}`))
	c.handleGatewayDispatch(ctx, 0, "MESSAGE_CREATE", jsontext.Value(`{
		"id":"400","channel_id":"200","guild_id":"100","content":"hello",
		"author":{"id":"300","username":"alice"},
		"member":{"roles":["10"],"user":{"id":"300","username":"alice"}},
		"timestamp":"2026-01-01T00:00:00Z"
	}`))

	// Managers CacheAll & Messages.Delete
	if gs, err := c.Guilds.CacheAll(ctx); err != nil || len(gs) != 1 {
		t.Fatalf("Guilds.CacheAll = (%d, %v)", len(gs), err)
	}
	if chs, err := c.Channels.CacheAll(ctx); err != nil || len(chs) < 1 {
		t.Fatalf("Channels.CacheAll = (%d, %v)", len(chs), err)
	}
	if us, err := c.Users.CacheAll(ctx); err != nil || len(us) != 1 {
		t.Fatalf("Users.CacheAll = (%d, %v)", len(us), err)
	}

	g, _ := c.Guilds.Cache(100)
	ch, _ := c.Channels.Cache(200)
	m, _ := g.Members().Cache(300)
	u := m.User()
	msg, _ := c.Messages.Cache(200, 400)

	// Structures getters & CDN helpers
	if u.DisplayName() == "" || !u.Bot() || u.Mention() == "" || u.IsPartial() || u.AvatarURL(nil) == "" || u.BannerURL(nil) == "" {
		t.Fatal("User helper assertions failed")
	}
	if g.OwnerID() != 300 || g.IsPartial() || g.IconURL(nil) == "" || g.BannerURL(nil) == "" || g.SplashURL(nil) == "" {
		t.Fatal("Guild helper assertions failed")
	}
	if m.IsPartial() || m.Mention() == "" || m.AvatarURL(nil) == "" {
		t.Fatal("Member helper assertions failed")
	}
	if ch.Type() != types.ChannelTypeGuildText || ch.Topic() != "hi" || ch.Mention() == "" || ch.IsDM() || ch.IsPartial() {
		t.Fatal("Channel helper assertions failed")
	}
	if cg, err := ch.Guild(ctx); err != nil || cg.ID() != 100 {
		t.Fatalf("Channel.Guild = (%+v, %v)", cg, err)
	}
	if msg.URL() == "" || msg.Author() == nil || msg.Member() == nil {
		t.Fatal("Message getters failed")
	}
	if mc, err := msg.Channel(ctx); err != nil || mc.ID() != 200 {
		t.Fatalf("Message.Channel = (%+v, %v)", mc, err)
	}
	if mg, err := msg.Guild(ctx); err != nil || mg.ID() != 100 {
		t.Fatalf("Message.Guild = (%+v, %v)", mg, err)
	}

	// Structures & submanagers REST operations
	_, _ = ch.StartThread(ctx, rest.StartThreadParams{Name: "t1"})
	_, _ = ch.StartForumThread(ctx, rest.StartForumThreadParams{Name: "t2", Message: rest.CreateMessageParams{Content: option.Some("p")}})
	_ = m.Kick(ctx)
	_ = m.Ban(ctx, rest.CreateGuildBanParams{})
	_ = msg.Unpin(ctx)

	_, _ = ch.Messages().CacheAll(ctx)
	_, _ = ch.Messages().Fetch(ctx, 400)
	_, _ = ch.Messages().FetchMany(ctx, rest.GetMessagesParams{Limit: 5})
	_, _ = ch.Messages().SendBuilder(ctx, builders.NewMessage().SetContent("s"))
	_, _ = ch.Messages().Edit(ctx, 400, rest.EditMessageParams{Content: option.Value("e")})
	_, _ = ch.Messages().EditBuilder(ctx, 400, builders.NewMessage().SetContent("eb"))
	_ = ch.Messages().BulkDelete(ctx, []Snowflake{snowflakeIDRecent(), snowflakeIDRecent() + 1})

	_, _ = ch.Threads().CacheAll(ctx)
	_, _ = ch.Threads().Create(ctx, rest.StartThreadParams{Name: "ct"})
	_, _ = ch.Threads().CreateFromMessage(ctx, 400, rest.StartThreadParams{Name: "ctm"})
	_, _ = ch.Threads().CreateForum(ctx, rest.StartForumThreadParams{Name: "ctf", Message: rest.CreateMessageParams{Content: option.Some("p")}})
	_, _ = ch.Threads().FetchPublicArchived(ctx, rest.ListArchivedThreadsParams{Limit: 5})
	_, _ = ch.Threads().FetchPrivateArchived(ctx, rest.ListArchivedThreadsParams{Limit: 5})
	_, _ = ch.Threads().FetchJoinedPrivateArchived(ctx, 0, 5)
	_, _ = ch.Threads().ListMembers(ctx, rest.ListThreadMembersParams{Limit: 5})

	_, _ = ch.Overwrites().Cache(ctx)
	_ = ch.Overwrites().Delete(ctx, 10)
	_ = ch.Pins().Add(ctx, 400)
	_ = ch.Pins().Remove(ctx, 400)
	_, _ = ch.Webhooks().FetchAll(ctx)
	_, _ = ch.Webhooks().Create(ctx, rest.CreateWebhookParams{Name: "wh"})
	_, _ = ch.Invites().FetchAll(ctx)
	_, _ = ch.Invites().Create(ctx, rest.CreateChannelInviteParams{})

	_, _ = g.Members().CacheAll(ctx)
	_, _ = g.Members().Fetch(ctx, 300)
	_, _ = g.Members().List(ctx, rest.ListGuildMembersParams{Limit: 5})
	_, _ = g.Members().Search(ctx, rest.SearchGuildMembersParams{Query: "al"})
	_, _ = g.Members().Edit(ctx, 300, rest.ModifyGuildMemberParams{Nick: option.Value("al")})

	// Collectors on Channel & Message (while message 400 and guild 100 are still cached)
	msgCol := ch.CollectMessages(ctx, collectors.Options[*MessageCreateEvent]{Max: 1, Timeout: time.Second})
	reactCol := msg.CollectReactions(ctx, collectors.Options[*ReactionAddEvent]{Max: 1, Timeout: time.Second})
	compCol := ch.CollectComponents(ctx, collectors.Options[*Interaction]{Max: 1, Timeout: time.Second})
	c.handleGatewayDispatch(ctx, 0, "MESSAGE_CREATE", jsontext.Value(`{"id":"401","channel_id":"200","content":"col"}`))
	c.handleGatewayDispatch(ctx, 0, "MESSAGE_REACTION_ADD", jsontext.Value(`{"user_id":"300","channel_id":"200","message_id":"400","emoji":{"name":"👍"}}`))
	c.handleGatewayDispatch(ctx, 0, "INTERACTION_CREATE", jsontext.Value(`{"id":"501","application_id":"1","type":3,"channel_id":"200","token":"t","data":{"custom_id":"btn"}}`))
	if _, ok := <-msgCol.Events(); !ok {
		t.Fatal("Channel.CollectMessages closed unexpectedly")
	}
	if _, ok := <-reactCol.Events(); !ok {
		t.Fatal("Message.CollectReactions closed unexpectedly")
	}
	if _, ok := <-compCol.Events(); !ok {
		t.Fatal("Channel.CollectComponents closed unexpectedly")
	}

	_ = ch.Messages().Delete(ctx, 400)
	_ = msg.Delete(ctx)
	_ = g.Leave(ctx)

	awaitDone := make(chan (*MessageCreateEvent), 1)
	go func() {
		ev, _ := ch.AwaitMessage(ctx, collectors.Options[*MessageCreateEvent]{Timeout: time.Second})
		awaitDone <- ev
	}()
	time.Sleep(10 * time.Millisecond)
	c.handleGatewayDispatch(ctx, 0, "MESSAGE_CREATE", jsontext.Value(`{"id":"402","channel_id":"200","content":"aw"}`))
	if ev := <-awaitDone; ev == nil || ev.Message.Content() != "aw" {
		t.Fatalf("Channel.AwaitMessage = %+v", ev)
	}

	// Interactions deferred & builder replies
	i1 := &Interaction{Client: c, Data: types.InteractionData{ID: 601, ApplicationID: 1, Type: types.InteractionTypeApplicationCommand, Token: "t1"}}
	if err := i1.DeferReply(ctx, true); err != nil || !i1.IsDeferred() {
		t.Fatalf("DeferReply = (%v, deferred=%v)", err, i1.IsDeferred())
	}
	i2 := &Interaction{Client: c, Data: types.InteractionData{ID: 602, ApplicationID: 1, Type: types.InteractionTypeApplicationCommand, Token: "t2"}}
	if _, err := i2.ReplyBuilder(ctx, builders.NewMessage().SetContent("rb"), true, true); err != nil {
		t.Fatalf("ReplyBuilder: %v", err)
	}
	i3 := &Interaction{Client: c, Data: types.InteractionData{ID: 603, ApplicationID: 1, Type: types.InteractionTypeMessageComponent, Token: "t3"}}
	if err := i3.DeferUpdate(ctx); err != nil || !i3.IsDeferred() {
		t.Fatalf("DeferUpdate: %v", err)
	}
	i4 := &Interaction{Client: c, Data: types.InteractionData{ID: 604, ApplicationID: 1, Type: types.InteractionTypeMessageComponent, Token: "t4"}}
	if _, err := i4.UpdateBuilder(ctx, builders.NewMessage().SetContent("ub"), true); err != nil {
		t.Fatalf("UpdateBuilder: %v", err)
	}

	// Router Subcommand / MessageCommand / Autocomplete / Component / Button / SelectMenu / Modal
	rr := NewRouter(c)
	var routed atomic.Int32
	rr.Subcommand("cfg", "set", func(*InteractionContext) error { routed.Add(1); return nil })
	rr.MessageCommand("Quote", func(*InteractionContext) error { routed.Add(1); return nil })
	rr.Autocomplete("cfg", func(*InteractionContext) error { routed.Add(1); return nil })
	_ = rr.Component("raw/:id", func(*InteractionContext) error { routed.Add(1); return nil })
	rr.MustComponent("mraw/:id", func(*InteractionContext) error { routed.Add(1); return nil })
	_ = rr.Button("btn/:id", func(*InteractionContext) error { routed.Add(1); return nil })
	_ = rr.SelectMenu("sel/:id", func(*InteractionContext) error { routed.Add(1); return nil })
	_ = rr.Modal("mod/:id", func(*InteractionContext) error { routed.Add(1); return nil })

	routerPayloads := []types.InteractionData{
		{ID: 1, Type: types.InteractionTypeApplicationCommand, Data: &types.InteractionPayloadData{Name: "cfg", Options: []types.InteractionOptionValue{{Name: "set", Type: types.OptionTypeSubcommand}}}},
		{ID: 2, Type: types.InteractionTypeApplicationCommand, Data: &types.InteractionPayloadData{Name: "Quote", Type: option.Some(types.ApplicationCommandTypeMessage)}},
		{ID: 3, Type: types.InteractionTypeApplicationCommandAutocomplete, Data: &types.InteractionPayloadData{Name: "cfg"}},
		{ID: 4, Type: types.InteractionTypeMessageComponent, Data: &types.InteractionPayloadData{CustomID: "btn/1", ComponentType: option.Some(types.ComponentTypeButton)}},
		{ID: 5, Type: types.InteractionTypeMessageComponent, Data: &types.InteractionPayloadData{CustomID: "sel/1", ComponentType: option.Some(types.ComponentTypeStringSelect)}},
		{ID: 6, Type: types.InteractionTypeModalSubmit, Data: &types.InteractionPayloadData{CustomID: "mod/1"}},
	}
	for _, p := range routerPayloads {
		if ok, err := rr.Dispatch(ctx, &Interaction{Client: c, Data: p}); !ok || err != nil {
			t.Fatalf("Router Dispatch(%+v) = (%v, %v)", p.Data, ok, err)
		}
	}
	if routed.Load() != 6 {
		t.Fatalf("router routed count = %d, want 6", routed.Load())
	}
}

func snowflakeIDRecent() Snowflake {
	return Snowflake(uint64(time.Now().Add(-time.Hour).UnixMilli()-1420070400000) << 22)
}

func TestPhase2ExtHardeningAndHooks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// 1. RecoverMiddleware handles nil *InteractionContext cleanly.
	mw := RecoverMiddleware(slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := mw(func(*InteractionContext) error { panic("nil ctx boom") })(nil); err == nil {
		t.Fatal("expected error from recovered panic")
	}

	// 2. Standalone Router.SyncGlobal reports missing REST client cleanly.
	if _, err := NewRouter(nil).SyncGlobal(ctx, 123); err == nil {
		t.Fatal("expected error from NewRouter(nil).SyncGlobal")
	}

	// 3. WithApplicationID, WithReadOnlyCache, HandleRawDispatch, and thread parent permissions.
	c, err := New("Bot tok",
		WithApplicationID(9001),
		WithReadOnlyCache(true),
		WithSyncEvents(true),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = c.Close(ctx) }()
	if c.ApplicationID() != 9001 {
		t.Fatalf("ApplicationID() = %d, want 9001", c.ApplicationID())
	}

	var gotEvent atomic.Bool
	c.OnMessageCreate(func(*MessageCreateEvent) { gotEvent.Store(true) })
	c.HandleRawDispatch(ctx, 0, "MESSAGE_CREATE", jsontext.Value(`{"id":"77","channel_id":"88","content":"ro"}`))
	if !gotEvent.Load() {
		t.Fatal("HandleRawDispatch did not invoke event handler")
	}
	if _, ok := c.Messages.Cache(88, 77); ok {
		t.Fatal("WithReadOnlyCache(true) mutated StateCache on HandleRawDispatch")
	}

	const guildID, parentID, threadID, userID = Snowflake(10), Snowflake(20), Snowflake(30), Snowflake(40)
	_ = c.State.Guilds.Set(ctx, guildID, types.GuildData{
		ID: guildID,
		Roles: []types.RoleData{
			{ID: guildID, Permissions: bitfield.PermissionViewChannel | bitfield.PermissionSendMessages},
		},
	})
	_ = c.State.Channels.Set(ctx, parentID, types.ChannelData{
		ID:      parentID,
		GuildID: option.Some(guildID),
		PermissionOverwrites: []types.PermissionOverwriteData{
			{ID: guildID, Type: types.OverwriteTypeRole, Deny: bitfield.PermissionSendMessages},
		},
	})
	thread := c.wrapChannel(types.ChannelData{
		ID:       threadID,
		Type:     types.ChannelTypePublicThread,
		GuildID:  option.Some(guildID),
		ParentID: option.Value(parentID),
	}, false)
	member := c.wrapMember(types.MemberData{GuildID: guildID, User: &types.UserData{ID: userID}}, false)
	perms, err := thread.PermissionsForMember(ctx, member)
	if err != nil {
		t.Fatalf("PermissionsForMember(thread): %v", err)
	}
	if perms.HasRaw(bitfield.PermissionSendMessages) {
		t.Fatalf("thread should inherit parent SendMessages deny, got %v", perms)
	}

	// Thread with SendMessages denied but SendMessagesInThreads allowed keeps EmbedLinks/AttachFiles.
	_ = c.State.Guilds.Set(ctx, guildID, types.GuildData{
		ID: guildID,
		Roles: []types.RoleData{
			{
				ID: guildID,
				Permissions: bitfield.PermissionViewChannel |
					bitfield.PermissionSendMessagesInThreads |
					bitfield.PermissionEmbedLinks |
					bitfield.PermissionAttachFiles,
			},
		},
	})
	threadPerms, err := thread.PermissionsForMember(ctx, member)
	if err != nil {
		t.Fatalf("PermissionsForMember(thread with SendMessagesInThreads): %v", err)
	}
	if !threadPerms.HasRaw(bitfield.PermissionEmbedLinks | bitfield.PermissionAttachFiles) {
		t.Fatalf("thread should preserve EmbedLinks and AttachFiles when SendMessagesInThreads is allowed, got %v", threadPerms.Names())
	}

	// 4. Client.Start returns cleanly when Close() is called externally.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":60000}}`))
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"s1","resume_gateway_url":"ws://` + r.Host + `"}}`
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(ready))
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	cStart, err := New("Bot tok",
		WithIntents(bitfield.IntentGuilds),
		WithShardCount(1),
		WithDisableCompression(true),
		WithGatewayURL("ws"+strings.TrimPrefix(srv.URL, "http")),
		WithInitialJitterFunc(func(time.Duration) time.Duration { return time.Hour }),
	)
	if err != nil {
		t.Fatalf("New cStart: %v", err)
	}
	startDone := make(chan error, 1)
	go func() { startDone <- cStart.Start(ctx) }()
	cStart.OnReady(func(*ReadyEvent) {
		go func() { _ = cStart.Close(context.Background()) }()
	})
	select {
	case err := <-startDone:
		if err != nil {
			t.Fatalf("Start after external Close = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Client.Start did not return after external Close")
	}
}

func TestFollowUpBuilderDoesNotMutateMessageBuilder(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"700","channel_id":"200","content":"ok","timestamp":"2026-01-01T00:00:00Z"}`))
	}))
	defer srv.Close()

	c, err := New("Bot tok", WithRESTOptions(rest.WithBaseURL(srv.URL+"/api")))
	if err != nil {
		t.Fatal(err)
	}
	inter := &Interaction{
		Client: c,
		Data:   types.InteractionData{ID: 1, ApplicationID: 999, Token: "tok"},
	}

	mb := builders.NewMessage().SetContent("reusable followup")
	if _, err := inter.FollowUpBuilder(t.Context(), mb, true); err != nil {
		t.Fatalf("FollowUpBuilder(true): %v", err)
	}
	params, err := mb.Build()
	if err != nil {
		t.Fatalf("Build after FollowUpBuilder(true): %v", err)
	}
	if params.Flags.ValueOr(0).Has(bitfield.MessageFlagEphemeral) {
		t.Fatalf("FollowUpBuilder(true) mutated caller MessageBuilder flags: %v", params.Flags)
	}
	if len(bodies) != 1 || !strings.Contains(bodies[0], fmt.Sprintf(`"flags":%d`, bitfield.MessageFlagEphemeral)) {
		t.Fatalf("expected ephemeral flag in followup payload, got %v", bodies)
	}
}

func TestFetchWithCountsAndGuildEditNormalizeCachedGuild(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/guilds/500":
			_, _ = w.Write([]byte(`{
				"id":"500","name":"Fetched","owner_id":"1",
				"roles":[{"id":"501","name":"Mod"}],
				"emojis":[{"id":"502","name":"gem"}]
			}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v10/guilds/500":
			_, _ = w.Write([]byte(`{
				"id":"500","name":"Edited","owner_id":"1",
				"roles":[{"id":"503","name":"Admin"}],
				"emojis":[{"id":"504","name":"spark"}]
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := New("Bot tok", WithRESTOptions(rest.WithBaseURL(srv.URL+"/api")))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()

	g, err := c.Guilds.FetchWithCounts(ctx, 500, true)
	if err != nil {
		t.Fatalf("FetchWithCounts: %v", err)
	}
	if len(g.Data.Roles) != 1 || len(g.Data.Emojis) != 1 {
		t.Fatalf("FetchWithCounts snapshot lost Roles/Emojis: %+v", g.Data)
	}
	cachedGuild, ok, _ := c.State.Guilds.Get(ctx, 500)
	if !ok || cachedGuild.Roles != nil || cachedGuild.Emojis != nil {
		t.Fatalf("FetchWithCounts did not normalize State.Guilds: ok=%v roles=%v emojis=%v", ok, cachedGuild.Roles, cachedGuild.Emojis)
	}
	if _, ok, _ := c.State.Roles.Get(ctx, cache.CompositeKey{ScopeID: 500, EntityID: 501}); !ok {
		t.Fatal("expected role 501 cached after FetchWithCounts")
	}
	if _, ok, _ := c.State.Emojis.Get(ctx, cache.CompositeKey{ScopeID: 500, EntityID: 502}); !ok {
		t.Fatal("expected emoji 502 cached after FetchWithCounts")
	}

	edited, err := g.Edit(ctx, rest.ModifyGuildParams{Name: option.Some("Edited")})
	if err != nil {
		t.Fatalf("Guild.Edit: %v", err)
	}
	if edited.Data.Name != "Edited" || len(edited.Data.Roles) != 1 {
		t.Fatalf("Guild.Edit snapshot mismatch: %+v", edited.Data)
	}
	cachedEdited, ok, _ := c.State.Guilds.Get(ctx, 500)
	if !ok || cachedEdited.Name != "Edited" || cachedEdited.Roles != nil || cachedEdited.Emojis != nil {
		t.Fatalf("Guild.Edit did not normalize State.Guilds: ok=%v %+v", ok, cachedEdited)
	}
	if _, ok, _ := c.State.Roles.Get(ctx, cache.CompositeKey{ScopeID: 500, EntityID: 503}); !ok {
		t.Fatal("expected role 503 cached after Guild.Edit")
	}
	if _, ok, _ := c.State.Emojis.Get(ctx, cache.CompositeKey{ScopeID: 500, EntityID: 504}); !ok {
		t.Fatal("expected emoji 504 cached after Guild.Edit")
	}
}

func TestChannelGuildAndMessageLookupPropagateCtx(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c, err := New("Bot tok", WithRESTOptions(rest.WithBaseURL(srv.URL+"/api")))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	_ = c.State.Guilds.Set(ctx, 10, types.GuildData{ID: 10, Name: "CachedGuild"})
	_ = c.State.Channels.Set(ctx, 20, types.ChannelData{ID: 20, GuildID: option.Some(Snowflake(10)), Name: option.Value("general")})

	ch := c.wrapChannel(types.ChannelData{ID: 20, GuildID: option.Some(Snowflake(10))}, false)
	msg := c.wrapMessage(types.MessageData{ID: 30, ChannelID: 20, GuildID: option.Some(Snowflake(10))}, false)

	canceled, cancel := context.WithCancel(ctx)
	cancel()

	if _, err := ch.Guild(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Channel.Guild(canceled) = %v, want context.Canceled", err)
	}
	if _, err := msg.Channel(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Message.Channel(canceled) = %v, want context.Canceled", err)
	}
	if _, err := msg.Guild(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Message.Guild(canceled) = %v, want context.Canceled", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("canceled ctx lookups hit REST %d times, want 0", hits.Load())
	}

	g, err := ch.Guild(ctx)
	if err != nil || g.Data.Name != "CachedGuild" {
		t.Fatalf("Channel.Guild(ctx) = (%+v, %v)", g, err)
	}
	mc, err := msg.Channel(ctx)
	if err != nil || mc.Data.Name.ValueOr("") != "general" {
		t.Fatalf("Message.Channel(ctx) = (%+v, %v)", mc, err)
	}
	mg, err := msg.Guild(ctx)
	if err != nil || mg.Data.Name != "CachedGuild" {
		t.Fatalf("Message.Guild(ctx) = (%+v, %v)", mg, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("cached lookups hit REST %d times, want 0", hits.Load())
	}
}
