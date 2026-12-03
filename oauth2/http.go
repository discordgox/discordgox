package oauth2

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/types"
)

// DefaultStateCookieName is the default cookie name used by LoginHandler and
// CallbackHandler to bind OAuth2 CSRF state to the initiating browser.
const DefaultStateCookieName = "discordgox_oauth2_state"

// StateCookieConfig customizes the browser-bound CSRF cookie written by LoginHandler
// and verified/cleared by CallbackHandler.
//
// Avoid http.SameSiteStrictMode because browsers omit Strict cookies on top-level
// cross-site redirects returning from Discord's authorize page.
type StateCookieConfig struct {
	Name     string
	Path     string
	Domain   string
	SameSite http.SameSite
	Secure   option.Optional[bool]
}

func normalizeStateCookieConfig(cfg StateCookieConfig) StateCookieConfig {
	cfg.Name = strings.TrimSpace(cfg.Name)
	if cfg.Name == "" {
		cfg.Name = DefaultStateCookieName
	}
	cfg.Path = strings.TrimSpace(cfg.Path)
	if cfg.Path == "" {
		cfg.Path = "/"
	}
	cfg.Domain = strings.TrimSpace(cfg.Domain)
	if cfg.SameSite == 0 {
		cfg.SameSite = http.SameSiteLaxMode
	}
	return cfg
}

func stateCookieDigest(state string) string {
	sum := sha256.Sum256([]byte(state))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (c *Client) stateCookieConfig() StateCookieConfig {
	if c == nil {
		return normalizeStateCookieConfig(StateCookieConfig{})
	}
	return normalizeStateCookieConfig(c.stateCookie)
}

func (c *Client) stateCookieSecure(r *http.Request, redirectURI string) bool {
	if c != nil {
		if v, ok := c.stateCookie.Secure.Unwrap(); ok {
			return v
		}
	}
	if r != nil {
		if r.TLS != nil {
			return true
		}
		if xfp := r.Header.Get("X-Forwarded-Proto"); xfp != "" {
			first, _, _ := strings.Cut(xfp, ",")
			if strings.EqualFold(strings.TrimSpace(first), "https") {
				return true
			}
		}
	}
	if redirectURI != "" {
		if u, err := url.Parse(redirectURI); err == nil && strings.EqualFold(u.Scheme, "https") {
			return true
		}
	}
	return false
}

func (c *Client) setStateCookie(w http.ResponseWriter, r *http.Request, state, redirectURI string) {
	cfg := c.stateCookieConfig()
	ttl := DefaultStateTTL
	if c != nil && c.stateTTL > 0 {
		ttl = c.stateTTL
	}
	nowFn := time.Now
	if c != nil && c.now != nil {
		nowFn = c.now
	}
	now := nowFn()
	maxAge := max(1, int(ttl/time.Second))

	http.SetCookie(w, &http.Cookie{
		Name:     cfg.Name,
		Value:    stateCookieDigest(state),
		Path:     cfg.Path,
		Domain:   cfg.Domain,
		Expires:  now.Add(ttl),
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   c.stateCookieSecure(r, redirectURI),
		SameSite: cfg.SameSite,
	})
}

func (c *Client) clearStateCookie(w http.ResponseWriter, r *http.Request) {
	cfg := c.stateCookieConfig()
	redirectURI := ""
	if c != nil {
		redirectURI = c.redirectURI
	}
	http.SetCookie(w, &http.Cookie{
		Name:     cfg.Name,
		Value:    "",
		Path:     cfg.Path,
		Domain:   cfg.Domain,
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   c.stateCookieSecure(r, redirectURI),
		SameSite: cfg.SameSite,
	})
}

func (c *Client) verifyStateCookie(r *http.Request, state string) bool {
	if r == nil || state == "" {
		return false
	}
	cfg := c.stateCookieConfig()
	cookie, err := r.Cookie(cfg.Name)
	if err != nil || cookie == nil {
		return false
	}
	expected := stateCookieDigest(state)
	return subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(expected)) == 1
}

// CallbackResult contains the verified OAuth2 token and consumed state passed to CallbackHandlerConfig.OnSuccess.
type CallbackResult struct {
	Token     *Token
	State     string
	AuthState AuthState
}

// CallbackHandlerConfig configures Client.CallbackHandler.
type CallbackHandlerConfig struct {
	OnSuccess func(w http.ResponseWriter, r *http.Request, res CallbackResult)
	OnError   func(w http.ResponseWriter, r *http.Request, err error)
}

// LoginHandler returns an HTTP GET handler that initiates OAuth2 login (generating CSRF state
// and PKCE when enabled/public), binds state to an HttpOnly SameSite=Lax browser cookie,
// and redirects the browser to Discord's authorize endpoint.
func (c *Client) LoginHandler(params AuthURLParams) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if c == nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}

		authURL, state, _, err := c.BeginAuth(r.Context(), params)
		if err != nil {
			if c.logger != nil {
				c.logger.Warn("oauth2 login redirect failed", "err", err)
			}
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		c.setStateCookie(w, r, state, c.resolveRedirectURI(params.RedirectURI))
		http.Redirect(w, r, authURL, http.StatusFound)
	})
}

// CallbackHandler returns an HTTP GET handler that processes Discord's OAuth2 redirect,
// verifies the browser-bound CSRF state cookie, checks for provider errors, atomically consumes
// state, exchanges code (including stored PKCE code_verifier), and invokes cfg.OnSuccess or cfg.OnError.
func (c *Client) CallbackHandler(cfg CallbackHandlerConfig) http.Handler {
	reportErr := func(w http.ResponseWriter, r *http.Request, err error) {
		if cfg.OnError != nil {
			cfg.OnError(w, r, err)
			return
		}
		writeDefaultCallbackError(w, err)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if c == nil {
			reportErr(w, r, ErrMissingClientID)
			return
		}

		q := r.URL.Query()
		state := strings.TrimSpace(q.Get("state"))
		if qErr := strings.TrimSpace(q.Get("error")); qErr != "" {
			if state != "" {
				if !c.verifyStateCookie(r, state) {
					reportErr(w, r, ErrStateMismatch)
					return
				}
				c.clearStateCookie(w, r)
				if c.stateStore != nil {
					// Best-effort consume so an abandoned state cannot be replayed later.
					_, _, _ = c.stateStore.Consume(r.Context(), state)
				}
			}
			reportErr(w, r, &Error{
				HTTPStatus:  http.StatusBadRequest,
				Code:        qErr,
				Description: strings.TrimSpace(q.Get("error_description")),
			})
			return
		}

		code := strings.TrimSpace(q.Get("code"))
		if code == "" {
			reportErr(w, r, ErrMissingCode)
			return
		}
		if state == "" || !c.verifyStateCookie(r, state) {
			reportErr(w, r, ErrStateMismatch)
			return
		}
		c.clearStateCookie(w, r)

		tok, authState, err := c.CompleteAuth(r.Context(), code, state)
		if err != nil {
			if c.logger != nil {
				c.logger.Warn("oauth2 callback exchange failed", "err", err)
			}
			reportErr(w, r, err)
			return
		}

		if cfg.OnSuccess != nil {
			cfg.OnSuccess(w, r, CallbackResult{
				Token:     tok,
				State:     state,
				AuthState: authState,
			})
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
}

func writeDefaultCallbackError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrAccessDenied),
		errors.Is(err, ErrStateMismatch),
		errors.Is(err, ErrStateNotFound),
		errors.Is(err, ErrMissingCode),
		errors.Is(err, ErrInvalidGrant),
		errors.Is(err, ErrInvalidRequest):
		http.Error(w, "OAuth2 authorization failed", http.StatusBadRequest)
		return
	}
	var oauthErr *Error
	var apiErr *types.APIError
	if errors.As(err, &oauthErr) || errors.As(err, &apiErr) {
		http.Error(w, "Upstream OAuth2 provider error", http.StatusBadGateway)
		return
	}
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}
