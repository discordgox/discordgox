# OAuth2

Package `oauth2` (`github.com/discordgox/discordgox/oauth2`) implements Discord API v10 OAuth2 using Go stdlib crypto and `net/http` (`CGO_ENABLED=0`, zero extra dependencies).

## Quick Start (`net/http`)

Mount `LoginHandler` and `CallbackHandler` on an `http.ServeMux` to handle CSRF `state`, optional PKCE (`S256`), and authorization code exchange:

```go
client, err := oauth2.New(
	clientID,
	clientSecret, // pass "" for public PKCE clients
	oauth2.WithRedirectURI("https://example.com/callback"),
	oauth2.WithScopes(types.ScopeIdentify, types.ScopeGuilds),
	oauth2.WithTokenStore(oauth2.NewMemoryTokenStore(10_000)),
)
if err != nil {
	log.Fatal(err)
}

mux := http.NewServeMux()
mux.Handle("GET /login", client.LoginHandler(oauth2.AuthURLParams{
	UsePKCE: true,
}))
mux.Handle("GET /callback", client.CallbackHandler(oauth2.CallbackHandlerConfig{
	OnSuccess: func(w http.ResponseWriter, r *http.Request, res oauth2.CallbackResult) {
		uc := client.ForToken(*res.Token)
		user, err := uc.Me(r.Context())
		if err != nil {
			http.Error(w, "profile lookup failed", http.StatusBadGateway)
			return
		}
		_ = client.SaveToken(r.Context(), user.ID.String(), *res.Token)
		fmt.Fprintf(w, "Welcome, %s", user.Username)
	},
}))
```

`LoginHandler` sets `Cache-Control: no-store`, invokes `BeginAuth`, writes a short-lived `HttpOnly; SameSite=Lax` cookie binding a SHA-256 digest of `state` to the browser (customizable with `WithStateCookie(StateCookieConfig)`), and issues a `302 Found` redirect. `CallbackHandler` verifies the cookie in constant time before consuming the one-time state entry, clears the cookie, exchanges the code with any stored PKCE verifier, and invokes `OnSuccess` or `OnError`.

## Authorize URLs, PKCE S256, and `StateStore`

- `AuthURL(params AuthURLParams)` builds a Discord authorize URL without writing to `StateStore`. It supports `Prompt`, bot `Permissions`, `GuildID`, `DisableGuildSelect`, `IntegrationType`, and explicit PKCE fields.
- `BeginAuth(ctx, params AuthURLParams)` generates a 256-bit `state` (when `params.State` is empty) and an RFC 7636 `S256` `PKCE` pair (when `UsePKCE` is true or `clientSecret` is empty), then persists `AuthState{RedirectURI, CodeVerifier, Extra, CreatedAt}` with `WithStateTTL` (default `10m`). Callers using `BeginAuth`/`CompleteAuth` directly outside `LoginHandler`/`CallbackHandler` must bind `state` to the user agent session themselves to prevent Login CSRF.
- By default, `Client` uses `NewMemoryStateStore(DefaultMaxStateEntries)` (`50_000` entries, concurrency-safe LRU with TTL expiry and atomic `Consume`). For multi-instance deployments, pass a shared backend (such as Redis) via `WithStateStore`.

## Token Grants, Refresh, and Revocation

| Method | Purpose |
| :--- | :--- |
| `ExchangeCode` / `ExchangeCodeWithParams` | Exchange an authorization `code` (plus optional `RedirectURI` override and PKCE `CodeVerifier`) |
| `CompleteAuth(ctx, code, state)` | Atomically consume `state` from `StateStore` and exchange `code` with the stored `RedirectURI` and `CodeVerifier` |
| `RefreshToken(ctx, refreshToken)` | Refresh an access token and rotate the stored `RefreshToken` when Discord returns a new one |
| `EnsureFreshToken(ctx, tok, skew...)` | Return `tok` unchanged when valid within `skew` (defaults to `DefaultExpirySkew` = `30s`; pass `0` for exact expiry), otherwise call `RefreshToken` |
| `ClientCredentials(ctx, scopes)` | Obtain an application-owned token via HTTP Basic Auth |
| `RevokeToken(ctx, token, hint)` | Revoke a token on Discord's revocation endpoint (`TokenTypeHintAccess` or `TokenTypeHintRefresh`) |

## `TokenStore` and Single-Flight `TokenFor`

Implement `TokenStore` (`Get`, `Set`, `Delete`) for database or cache persistence, or use `NewMemoryTokenStore(maxEntries)` (`DefaultMaxTokenEntries` = `100_000`):

- `SaveToken`, `LoadToken`, and `DeleteToken` delegate to the configured `TokenStore`.
- `TokenFor(ctx, key, skew...)` returns the stored token immediately if `ValidAt(now, skew...)` passes. When a refresh is needed, concurrent callers on the same `key` share a single in-flight `RefreshToken` call and persist the updated token before waking waiters.
- `MemoryTokenStore.SweepExpired(now)` evicts expired entries only when `!tok.CanRefresh()`, leaving refreshable sessions intact for `TokenFor`.

## Bearer Endpoints and `UserClient`

Call `client.ForToken(tok)` to construct a thread-safe `UserClient` that checks local token expiry (`ErrTokenExpired`) and scopes (`*MissingScopeError`) before hitting Discord, or call direct methods on `*Client` when passing raw access tokens:

| `*UserClient` method | `*Client` direct helper | Endpoint / notes |
| :--- | :--- | :--- |
| `Authorization` | `GetCurrentAuthorization` | `GET /oauth2/@me` |
| `Me` | `GetCurrentUser` | `GET /users/@me` (requires `ScopeIdentify`) |
| `Guilds` | `GetCurrentUserGuilds` | `GET /users/@me/guilds` (requires `ScopeGuilds`) |
| `GuildMember` | `GetCurrentUserGuildMember` | `GET /users/@me/guilds/{guild.id}/member` (requires `ScopeGuildsMembersRead`) |
| `Connections` | `GetCurrentUserConnections` | `GET /users/@me/connections` (requires `ScopeConnections`) |
| `RoleConnection` | `GetRoleConnection` | `GET /users/@me/applications/{app.id}/role-connection` (`ScopeRoleConnectionsWrite`) |
| `UpdateRoleConnection` | `UpdateRoleConnection` | `PUT /users/@me/applications/{app.id}/role-connection` (`ScopeRoleConnectionsWrite`) |
| `JoinGuild` | `AddGuildMember` | `PUT /guilds/{guild.id}/members/{user.id}` (`ScopeGuildsJoin`; authorizes with `"Bot <botToken>"` and sends the Bearer token in `AddGuildMemberParams.AccessToken`) |

`UserClient` also exposes `Token()`, `Refresh(ctx)`, and `EnsureFresh(ctx, skew...)`, which update its held token atomically.

## Error Handling

Discord token endpoints and OAuth2 redirect errors return `*oauth2.Error` with HTTP status, RFC 6749 `Code`, `Description`, and wrapped `Err` (`*types.APIError` for REST failures). Match protocol failures with `errors.Is`:

- `ErrInvalidRequest`, `ErrInvalidClient`, `ErrInvalidGrant`, `ErrUnauthorizedClient`, `ErrUnsupportedGrantType`, `ErrInvalidScope`, `ErrAccessDenied`
- Local validation and store errors: `ErrMissingClientID`, `ErrMissingClientSecret`, `ErrMissingRedirectURI`, `ErrMissingCode`, `ErrMissingRefreshToken`, `ErrMissingAccessToken`, `ErrStateMismatch`, `ErrStateNotFound`, `ErrTokenExpired`, `ErrTokenNotFound`, `ErrMissingScope` (matched by `*MissingScopeError.Is`), `ErrNoTokenStore`
