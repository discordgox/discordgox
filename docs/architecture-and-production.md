# Architecture and Production Readiness

This reference explains package layering, serialization compatibility, future submodule seams, and concrete limits for production deployments.

## Package Hierarchy (5-Layer DAG)

Dependencies flow strictly downward with zero circular imports:

1. **Layer 0 (Foundation)**: `snowflake`, `option`, `bitfield`, `formatters`, `collectors`, `metrics`
2. **Layer 1 (Domain Models and Rules)**: `types`, `permissions`
3. **Layer 2 (Transport, Storage, Builders)**: `rest`, `builders`, `cache`, `router`, `voice`
4. **Layer 3 (Real-Time Sharding)**: `gateway`
5. **Layer 4 (Orchestrator)**: Root `package discord`

Subpackages never import root `discord`.

## JSON v1 and JSON v2 Compatibility

Core types implement both `encoding/json/v2` (`MarshalJSONTo` / `UnmarshalJSONFrom`) and stdlib `encoding/json` v1 (`MarshalJSON` / `UnmarshalJSON`), including `snowflake.ID`, `option.Optional[T]`, `option.Nullable[T]`, `bitfield.Permissions`, `types.AnyComponent`, `types.Nonce`, and `voice.SecretKey`.

Payload structs use `omitzero` struct tags alongside:

- `option.Optional[T]`: 2-state (absent vs present, preserving zero values such as `option.Some(0)` for black embeds or `option.Some(false)`).
- `option.Nullable[T]`: 3-state for `PATCH` requests (`Undefined` omitted, `Null` marshals to `null`, `Value(v)` marshals to `v`).

## Extensibility Seams for Submodules

Core `go.mod` holds only `github.com/coder/websocket` and `github.com/klauspost/compress` under `CGO_ENABLED=0`. Optional heavy integrations belong in separate Go sub-modules using these built-in hooks:

| Planned Submodule | Existing Integration Seam |
| :--- | :--- |
| `contrib/redis` (cache & gateway) | `cache.Store[K, V]`, `cache.ScopedStore[K, V]`, `gateway.SessionStore`, `gateway.IdentifyThrottler`, `WithMaxConcurrency`, `CloseResumable` |
| `proxy` (centralized REST proxy) | `rest.WithDisableRateLimiter(true)`, `rest.WithBaseURL(...)`, `rest.WithHTTPClient(...)` |
| `brokers` (NATS/Kafka fan-out) | `RawDispatchEvent`, `Client.HandleRawDispatch`, `WithReadOnlyCache(true)`, `WithApplicationID(...)` |
| `oauth2` (user Bearer workflows) | `rest.WithAuthPrefix("Bearer")`, `rest.WithCustomAuth`, `rest.Request.FormURLEncoded`, per-auth `globalBuckets` in `rest.RateLimiter` |
| `voice/dave` (MLS E2EE) | `voice.DAVEEngine` plugged into `JoinVoiceOptions.DAVEEngine` / `voice.Config.DAVEEngine` |

### Remaining Pre-`v1.0.0` Interface Considerations

While the options and storage hooks above are already non-breaking, three concrete fields/signatures would be breaking to generalize after locking `v1.0.0`:

1. `rest.Client.Limiter()` returns concrete `*rest.RateLimiter` rather than an interface (matters if an external distributed rate limiter wants to share `Client.REST` directly instead of disabling local limiting via proxy).
2. `Client.Gateway` is concrete `*gateway.Manager` (matters if outbound `SendToGuild`/`UpdatePresence` should route transparently over an RPC interface).
3. `voice.DAVEEngine` lacks lifecycle and SSRC methods (`Close`, `AddUser`, `RemoveUser`, `AssignSsrcToCodec`) and buffer-reusing `EncryptAudio` signatures needed for stateful C/WASM `libdave` bindings.

## Production Checklist and Known Limits

Before deploying:

1. Build and test with `CGO_ENABLED=0` and the race detector (`go test -race ./...`).
2. Keep `WithSyncEvents(false)` if any handler runs `AwaitMessage` / `AwaitComponent` or performs slow REST I/O.
3. Configure `cache.WithSafeClones(cache.DefaultConfig())` and `WithSweeper` if handlers inspect or retain slices from cached entities on long-running bots.
4. Behind HTTP load balancers for Interactions Webhooks, leave `router.WithMaxTimestampSkew` and `router.WithMaxBodyBytes` enabled and verify `X-Signature-Ed25519` over TLS.
5. **Voice limitation**: Do not ship live Discord voice channel audio on the core library alone until an external `voice.DAVEEngine` implementation is wired in, because Discord rejects non-DAVE voice clients with close code `4017`.
6. **Minimum Go version**: Targets Go 1.27+ (`encoding/json/v2` stdlib availability); projects pinned to older Go toolchains cannot import it yet.
