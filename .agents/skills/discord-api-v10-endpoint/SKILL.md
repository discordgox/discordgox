---
name: discord-api-v10-endpoint
description: >-
  Use this skill when adding or updating Discord API v10 data models in `types/`,
  route normalizers in `rest/routes.go`, REST endpoint methods in `rest/endpoints_*.go`,
  `iter.Seq2` paginators in `rest/paginator.go`, or value-type entity sub-managers.
---

# Discord API v10 Endpoint & Model Workflow

Follow this checklist whenever adding or updating Discord REST API v10 models, endpoints, paginators, or sub-managers.

## 1. Cross-Check API Specification & Reference Implementations

1. Check how the payload and query/header parameters are modeled in:
   - `_refs/disgo/discord/` and `_refs/disgo/rest/` (Go v10 reference)
   - `_refs/discord.js/packages/discord.js/` (Developer ergonomics & manager signatures)
   - `_refs/arikawa/v3/api/` and `_refs/arikawa/v3/discord/`
2. Identify whether each field in request/response structs is:
   - Required value -> concrete Go type (`snowflake.ID`, `string`, `int`, `bool`)
   - Optional (omitted when unset) -> `option.Optional[T]` with `json:"field,omitzero"`
   - Tri-state nullable in `PATCH` / response (`undefined` vs `null` vs value) -> `option.Nullable[T]` with `json:"field,omitzero"`

## 2. Add or Update Data Models (`types/`)

1. Place models in the appropriate domain file inside `types/`:
   - `user.go`, `guild.go`, `channel.go`, `message.go`, `component.go`, `interaction.go`, `gateway.go`
   - `audit_log.go`, `automod.go`, `scheduled_event.go`, `invite_webhook.go`, `emoji_sticker_soundboard.go`, `stage_onboarding_template.go`, `monetization.go`, `presence_activity.go`
2. Ensure all bitfields and permissions use `bitfield.Permissions` or typed bitfield wrappers, and all Discord IDs use `snowflake.ID`.
3. If a model contains polymorphic JSON unions (like components), implement both `MarshalJSONTo`/`UnmarshalJSONFrom` (v2) and `MarshalJSON`/`UnmarshalJSON` (v1).

## 3. Register Normalized Route (`rest/routes.go`)

1. Add a `Route<Domain><Action>(...) Route` helper in `rest/routes.go` calling `ParseRoute(method, path)`.
2. Verify `ParseRoute` normalizes any non-numeric dynamic path segment into a placeholder (`:code` for invites and guild templates, `:reaction` for emoji reactions, `:token` for webhook/interaction tokens, `:id` for numeric snowflakes) so rate-limit bucket maps remain bounded.
3. Verify `MajorParam` is set appropriately (`channels:<id>`, `guilds:<id>`, `webhooks:<id>:<token>`, or `global`).

## 4. Implement REST Client Method (`rest/endpoints_*.go`)

1. Group endpoints by domain file (`endpoints.go`, `endpoints_guilds.go`, `endpoints_members_bans.go`, `endpoints_roles.go`, `endpoints_channels_threads.go`, `endpoints_reactions_polls.go`, `endpoints_webhooks_invites.go`, `endpoints_moderation_events.go`, `endpoints_expressions_apps_monetization.go`).
2. Follow the standard method signature:
   ```go
   func (c *Client) MethodName(ctx context.Context, /* IDs & params */, opts ...RequestOption) (*types.ReturnType, error)
   ```
3. For endpoints that support `X-Audit-Log-Reason`, callers pass `rest.WithReason("...")` via `opts ...RequestOption` (already handled by `Client.Do`).
4. For multipart endpoints (file attachments, sticker uploads), accept `[]File` (supporting both in-memory `Bytes` and rewind-safe streaming `FileFromPath` / `GetBody`).
5. For list endpoints supporting cursor pagination (`before`, `after`, `limit`), add an `iter.Seq2[T, error]` helper in `rest/paginator.go`.

## 5. Verification

1. Add an `httptest.NewServer` unit test verifying:
   - HTTP method, URL path, query string, and normalized `Route.BucketRoute`
   - Request JSON body (`omitzero` omission of unset fields, preservation of `null` and `0`/`false`)
   - `X-Audit-Log-Reason` header URL-escaping when `rest.WithReason` is supplied
   - Response decoding into `types.*`
2. Run:
   ```bash
   CGO_ENABLED=0 go vet ./types/... ./rest/...
   go test -count=1 -race ./types/... ./rest/...
   ```
