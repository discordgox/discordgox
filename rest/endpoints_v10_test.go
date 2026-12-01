package rest

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestParseRouteCodeNormalization(t *testing.T) {
	t.Parallel()

	inv1 := ParseRoute(http.MethodGet, "/invites/discord-devs")
	inv2 := ParseRoute(http.MethodDelete, "/invites/xyz999")
	if inv1.BucketRoute != "/invites/:code" || inv2.BucketRoute != "/invites/:code" {
		t.Fatalf("unexpected invite bucket routes: %q, %q", inv1.BucketRoute, inv2.BucketRoute)
	}
	if inv1.MajorParam != "global" {
		t.Fatalf("unexpected invite MajorParam: %q", inv1.MajorParam)
	}

	tplPublic := ParseRoute(http.MethodGet, "/guilds/templates/abc123def")
	if tplPublic.BucketRoute != "/guilds/templates/:code" || tplPublic.MajorParam != "global" {
		t.Fatalf("unexpected public template route: %+v", tplPublic)
	}

	tplGuild := ParseRoute(http.MethodPatch, "/guilds/111222333/templates/abc123def")
	if tplGuild.BucketRoute != "/guilds/:id/templates/:code" || tplGuild.MajorParam != "guilds:111222333" {
		t.Fatalf("unexpected guild template route: %+v", tplGuild)
	}
}

type nonSeekReader struct {
	r io.Reader
}

func (n nonSeekReader) Read(p []byte) (int, error) {
	return n.r.Read(p)
}

func TestStreamingMultipartRetryAndNonRewindableError(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "evidence.txt")
	if err := os.WriteFile(filePath, []byte("streaming payload body"), 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	t.Run("FileFromPath rewinds across 429 retry", func(t *testing.T) {
		var attempts atomic.Int32
		var seenBody atomic.Value

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			f, _, err := r.FormFile("files[0]")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			data, _ := io.ReadAll(f)
			_ = f.Close()
			seenBody.Store(string(data))

			n := attempts.Add(1)
			if n == 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"retry_after":0.005,"global":false}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"555","channel_id":"222","content":"ok","timestamp":"2026-01-01T00:00:00Z","type":0}`))
		}))
		defer srv.Close()

		c := New("Bot token", WithBaseURL(srv.URL+"/api"), WithRateLimitOffset(0), WithMaxRetries(2))
		msg, err := c.CreateMessage(t.Context(), 222, CreateMessageParams{
			Content: option.Some("ok"),
			Files:   []File{FileFromPath(filePath)},
		})
		if err != nil {
			t.Fatalf("CreateMessage FileFromPath across retry failed: %v", err)
		}
		if attempts.Load() != 2 || msg.ID != 555 {
			t.Fatalf("attempts=%d msg=%+v", attempts.Load(), msg)
		}
		if got, _ := seenBody.Load().(string); got != "streaming payload body" {
			t.Fatalf("re-opened file body = %q, want 'streaming payload body'", got)
		}
	})

	t.Run("non-rewindable io.Reader fails with ErrBodyNotRewindable on 502 retry", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("bad gateway"))
		}))
		defer srv.Close()

		c := New("Bot token", WithBaseURL(srv.URL+"/api"), WithRateLimitOffset(0), WithMaxRetries(2), WithRetryNonIdempotent(true))
		_, err := c.CreateMessage(t.Context(), 222, CreateMessageParams{
			Files: []File{{
				Name:   "pipe.bin",
				Stream: true,
				Reader: nonSeekReader{r: strings.NewReader("unseekable stream data")},
			}},
		})
		if !errors.Is(err, ErrBodyNotRewindable) {
			t.Fatalf("expected ErrBodyNotRewindable, got %v", err)
		}
		if attempts.Load() != 1 {
			t.Fatalf("expected exactly 1 HTTP attempt before rewind failure, got %d", attempts.Load())
		}
	})
}

func TestV10DomainEndpointsAndErrorCodes(t *testing.T) {
	t.Parallel()

	type callRecord struct {
		Method      string
		Path        string
		Query       string
		Reason      string
		ContentType string
		Body        string
	}
	var calls []callRecord
	var restMetricCount, rlMetricCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(rawBody)))
		calls = append(calls, callRecord{
			Method:      r.Method,
			Path:        r.URL.Path,
			Query:       r.URL.RawQuery,
			Reason:      r.Header.Get("X-Audit-Log-Reason"),
			ContentType: r.Header.Get("Content-Type"),
			Body:        string(rawBody),
		})
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/guilds/100/bulk-ban":
			_, _ = w.Write([]byte(`{"banned_users":["10","11"],"failed_users":["12"]}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v10/guilds/100/onboarding":
			_, _ = w.Write([]byte(`{"guild_id":"100","prompts":[],"default_channel_ids":["200"],"enabled":true,"mode":1}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/guilds/100/roles":
			_, _ = w.Write([]byte(`{"id":"300","name":"Moderator","color":0,"hoist":true,"position":1,"permissions":"8","managed":false,"mentionable":true,"flags":0}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/guilds/100/roles/member-counts":
			_, _ = w.Write([]byte(`{"300":42}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/channels/200/threads":
			_, _ = w.Write([]byte(`{"id":"400","type":11,"name":"Bug Report"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/webhooks/500/tok_wh":
			if !strings.Contains(r.URL.RawQuery, "wait=true") {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = w.Write([]byte(`{"id":"600","channel_id":"200","content":"webhook ok","timestamp":"2026-01-01T00:00:00Z","type":0}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/invites/discord-devs":
			_, _ = w.Write([]byte(`{"type":0,"code":"discord-devs","approximate_member_count":150}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/guilds/100/audit-logs":
			_, _ = w.Write([]byte(`{"audit_log_entries":[{"id":"700","action_type":22,"user_id":"1","target_id":"10"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/guilds/100/auto-moderation/rules":
			_, _ = w.Write([]byte(`{"id":"800","guild_id":"100","name":"Block Links","creator_id":"1","event_type":1,"trigger_type":1,"trigger_metadata":{"keyword_filter":["bad"]},"actions":[{"type":1}],"enabled":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/guilds/100/scheduled-events":
			_, _ = w.Write([]byte(`{"id":"900","guild_id":"100","name":"Town Hall","scheduled_start_time":"2026-07-01T18:00:00Z","privacy_level":2,"status":1,"entity_type":2,"channel_id":"201"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/stage-instances":
			_, _ = w.Write([]byte(`{"id":"950","guild_id":"100","channel_id":"202","topic":"AMA","privacy_level":2,"discoverable_disabled":false}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/guilds/100/stickers":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if r.FormValue("name") != "wave" || r.FormValue("tags") != "hi" {
				http.Error(w, "missing sticker form fields", http.StatusBadRequest)
				return
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_ = f.Close()
			_, _ = w.Write([]byte(`{"id":"1100","name":"wave","description":"friendly","tags":"hi","type":2,"format_type":1}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/guilds/100/soundboard-sounds":
			_, _ = w.Write([]byte(`{"items":[{"name":"horn","sound_id":"1200","volume":0.8,"guild_id":"100"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/applications/1/entitlements":
			_, _ = w.Write([]byte(`{"id":"1300","sku_id":"1301","application_id":"1","guild_id":"100","type":8,"deleted":false}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v10/guilds/100/bans/999":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":50013,"message":"Missing Permissions"}`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	rec := &metrics.Funcs{
		RESTRequest:   func(string, string, int, time.Duration) { restMetricCount.Add(1) },
		RESTRateLimit: func(string, bool, time.Duration) { rlMetricCount.Add(1) },
	}
	c := New("Bot test-token", WithBaseURL(srv.URL+"/api"), WithMetrics(rec), WithRateLimitOffset(0))
	ctx := t.Context()

	bulkRes, err := c.BulkGuildBan(ctx, 100, BulkGuildBanParams{
		UserIDs:              []snowflake.ID{10, 11, 12},
		DeleteMessageSeconds: option.Some(3600),
	}, WithReason("raid cleanup"))
	if err != nil || len(bulkRes.BannedUsers) != 2 || len(bulkRes.FailedUsers) != 1 {
		t.Fatalf("BulkGuildBan = (%+v, %v)", bulkRes, err)
	}

	onb, err := c.ModifyGuildOnboarding(ctx, 100, ModifyGuildOnboardingParams{
		DefaultChannelIDs: []snowflake.ID{200},
		Enabled:           true,
		Mode:              option.Some(types.OnboardingModeAdvanced),
	})
	if err != nil || !onb.Enabled || onb.Mode != types.OnboardingModeAdvanced {
		t.Fatalf("ModifyGuildOnboarding = (%+v, %v)", onb, err)
	}

	role, err := c.CreateGuildRole(ctx, 100, RoleParams{
		Name:        option.Value("Moderator"),
		Permissions: option.Value(bitfield.PermissionAdministrator),
	})
	if err != nil || role.ID != 300 {
		t.Fatalf("CreateGuildRole = (%+v, %v)", role, err)
	}

	counts, err := c.GetGuildRoleMemberCounts(ctx, 100)
	if err != nil || counts[300] != 42 {
		t.Fatalf("GetGuildRoleMemberCounts = (%+v, %v)", counts, err)
	}

	thread, err := c.StartThreadInForumOrMedia(ctx, 200, StartForumThreadParams{
		Name:        "Bug Report",
		AppliedTags: []snowflake.ID{777},
		Message:     CreateMessageParams{Content: option.Some("details")},
	})
	if err != nil || thread.ID != 400 {
		t.Fatalf("StartThreadInForumOrMedia = (%+v, %v)", thread, err)
	}

	whMsg, err := c.ExecuteWebhook(ctx, 500, "tok_wh", ExecuteWebhookParams{
		Content: option.Some("webhook ok"),
		Wait:    true,
	})
	if err != nil || whMsg.ID != 600 {
		t.Fatalf("ExecuteWebhook = (%+v, %v)", whMsg, err)
	}

	inv, err := c.GetInvite(ctx, "discord-devs", GetInviteParams{WithCounts: true})
	if err != nil || inv.ApproximateMemberCount.ValueOr(0) != 150 {
		t.Fatalf("GetInvite = (%+v, %v)", inv, err)
	}

	audit, err := c.GetGuildAuditLog(ctx, 100, GetGuildAuditLogParams{ActionType: types.AuditLogEventMemberBanAdd, Limit: 25})
	if err != nil || len(audit.AuditLogEntries) != 1 {
		t.Fatalf("GetGuildAuditLog = (%+v, %v)", audit, err)
	}

	rule, err := c.CreateAutoModRule(ctx, 100, CreateAutoModRuleParams{
		Name:        "Block Links",
		EventType:   types.AutoModEventMessageSend,
		TriggerType: types.AutoModTriggerKeyword,
		Actions:     []types.AutoModActionData{{Type: types.AutoModActionBlockMessage}},
	})
	if err != nil || rule.ID != 800 {
		t.Fatalf("CreateAutoModRule = (%+v, %v)", rule, err)
	}

	ev, err := c.CreateScheduledEvent(ctx, 100, CreateScheduledEventParams{
		ChannelID:          option.Some(snowflake.ID(201)),
		Name:               "Town Hall",
		PrivacyLevel:       types.ScheduledEventPrivacyGuildOnly,
		ScheduledStartTime: time.Date(2026, 7, 1, 18, 0, 0, 0, time.UTC),
		EntityType:         types.ScheduledEventEntityVoice,
	})
	if err != nil || ev.ID != 900 {
		t.Fatalf("CreateScheduledEvent = (%+v, %v)", ev, err)
	}

	stage, err := c.CreateStageInstance(ctx, CreateStageInstanceParams{ChannelID: 202, Topic: "AMA"})
	if err != nil || stage.ID != 950 {
		t.Fatalf("CreateStageInstance = (%+v, %v)", stage, err)
	}

	sticker, err := c.CreateGuildSticker(ctx, 100, CreateGuildStickerParams{
		Name:        "wave",
		Description: "friendly",
		Tags:        "hi",
		File:        File{Name: "wave.png", Bytes: []byte("PNGDATA")},
	})
	if err != nil || sticker.ID != 1100 {
		t.Fatalf("CreateGuildSticker = (%+v, %v)", sticker, err)
	}

	sounds, err := c.ListGuildSoundboardSounds(ctx, 100)
	if err != nil || len(sounds) != 1 || sounds[0].SoundID != 1200 {
		t.Fatalf("ListGuildSoundboardSounds = (%+v, %v)", sounds, err)
	}

	ent, err := c.CreateTestEntitlement(ctx, 1, CreateTestEntitlementParams{
		SKUID:     1301,
		OwnerID:   100,
		OwnerType: EntitlementOwnerGuild,
	})
	if err != nil || ent.ID != 1300 {
		t.Fatalf("CreateTestEntitlement = (%+v, %v)", ent, err)
	}

	// Verify Audit Log Reason escaping on first call.
	if len(calls) == 0 || calls[0].Reason != "raid%20cleanup" {
		t.Fatalf("expected X-Audit-Log-Reason 'raid%%20cleanup', got %+v", calls[0].Reason)
	}

	// Verify errors.Is with typed ErrorCode on 403 APIError response.
	err = c.RemoveGuildBan(ctx, 100, 999)
	if !errors.Is(err, types.ErrCodeMissingPermissions) || !types.IsErrorCode(err, types.ErrCodeMissingPermissions) {
		t.Fatalf("expected ErrCodeMissingPermissions via errors.Is, got %v", err)
	}
	if !errors.Is(err, &types.APIError{HTTPStatus: 403}) {
		t.Fatalf("expected HTTPStatus 403 match via errors.Is, got %v", err)
	}

	if restMetricCount.Load() != int32(len(calls)) {
		t.Fatalf("REST metrics recorded %d calls, want %d", restMetricCount.Load(), len(calls))
	}
}

func TestIterSeq2PaginatorsAndEarlyBreak(t *testing.T) {
	t.Parallel()

	var msgPages, memberPages, auditPages atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v10/channels/200/messages":
			msgPages.Add(1)
			before := r.URL.Query().Get("before")
			switch before {
			case "":
				_ = jsonv2.MarshalWrite(w, []types.MessageData{
					{ID: 300, ChannelID: 200, Content: "m3", Timestamp: time.Now()},
					{ID: 200, ChannelID: 200, Content: "m2", Timestamp: time.Now()},
				})
			case "200":
				_ = jsonv2.MarshalWrite(w, []types.MessageData{
					{ID: 100, ChannelID: 200, Content: "m1", Timestamp: time.Now()},
				})
			default:
				_ = jsonv2.MarshalWrite(w, []types.MessageData{})
			}

		case "/api/v10/guilds/100/members":
			memberPages.Add(1)
			after := r.URL.Query().Get("after")
			switch after {
			case "":
				_ = jsonv2.MarshalWrite(w, []types.MemberData{
					{User: &types.UserData{ID: 10, Username: "u10"}},
					{User: &types.UserData{ID: 20, Username: "u20"}},
				})
			case "20":
				_ = jsonv2.MarshalWrite(w, []types.MemberData{
					{User: &types.UserData{ID: 30, Username: "u30"}},
					{User: &types.UserData{ID: 40, Username: "u40"}},
				})
			default:
				_ = jsonv2.MarshalWrite(w, []types.MemberData{})
			}

		case "/api/v10/guilds/100/audit-logs":
			auditPages.Add(1)
			before := r.URL.Query().Get("before")
			if before == "" {
				_ = jsonv2.MarshalWrite(w, types.AuditLogData{
					AuditLogEntries: []types.AuditLogEntryData{
						{ID: 90, ActionType: types.AuditLogEventRoleCreate},
						{ID: 80, ActionType: types.AuditLogEventRoleDelete},
					},
				})
				return
			}
			_ = jsonv2.MarshalWrite(w, types.AuditLogData{
				AuditLogEntries: []types.AuditLogEntryData{
					{ID: 70, ActionType: types.AuditLogEventChannelCreate},
				},
			})
		}
	}))
	defer srv.Close()

	c := New("Bot token", WithBaseURL(srv.URL+"/api"))
	ctx := t.Context()

	var msgIDs []snowflake.ID
	for m, err := range c.PaginateMessages(ctx, 200, GetMessagesParams{Limit: 2}) {
		if err != nil {
			t.Fatalf("PaginateMessages error: %v", err)
		}
		msgIDs = append(msgIDs, m.ID)
	}
	if len(msgIDs) != 3 || msgIDs[0] != 300 || msgIDs[2] != 100 || msgPages.Load() != 2 {
		t.Fatalf("unexpected msg pagination: ids=%v pages=%d", msgIDs, msgPages.Load())
	}

	// Early break after 2 items must stop before fetching page 2!
	var memberIDs []snowflake.ID
	for mem, err := range c.PaginateGuildMembers(ctx, 100, ListGuildMembersParams{Limit: 2}) {
		if err != nil {
			t.Fatalf("PaginateGuildMembers error: %v", err)
		}
		memberIDs = append(memberIDs, mem.User.ID)
		if len(memberIDs) == 2 {
			break
		}
	}
	if len(memberIDs) != 2 || memberPages.Load() != 1 {
		t.Fatalf("expected early break to fetch only 1 page, got members=%v pages=%d", memberIDs, memberPages.Load())
	}

	var auditIDs []snowflake.ID
	for entry, err := range c.PaginateAuditLog(ctx, 100, GetGuildAuditLogParams{Limit: 2}) {
		if err != nil {
			t.Fatalf("PaginateAuditLog error: %v", err)
		}
		auditIDs = append(auditIDs, entry.ID)
	}
	if len(auditIDs) != 3 || auditIDs[0] != 90 || auditIDs[2] != 70 || auditPages.Load() != 2 {
		t.Fatalf("unexpected audit pagination: ids=%v pages=%d", auditIDs, auditPages.Load())
	}
}
