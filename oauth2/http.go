package oauth2

import (
	"errors"
	"net/http"
	"strings"

	"github.com/discordgox/discordgox/types"
)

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
// and PKCE when enabled/public) and redirects the browser to Discord's authorize endpoint.
func (c *Client) LoginHandler(params AuthURLParams) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet {
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if c == nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}

		authURL, _, _, err := c.BeginAuth(r.Context(), params)
		if err != nil {
			if c.logger != nil {
				c.logger.Warn("oauth2 login redirect failed", "err", err)
			}
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, authURL, http.StatusFound)
	})
}

// CallbackHandler returns an HTTP GET handler that processes Discord's OAuth2 redirect,
// checks for provider errors, atomically validates/consumes CSRF state, exchanges code
// (including stored PKCE code_verifier), and invokes cfg.OnSuccess or cfg.OnError.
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
			if state != "" && c.stateStore != nil {
				// Best-effort consume so an abandoned state cannot be replayed later.
				_, _, _ = c.stateStore.Consume(r.Context(), state)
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
		if state == "" {
			reportErr(w, r, ErrStateMismatch)
			return
		}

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
