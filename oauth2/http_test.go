package oauth2

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestLoginAndCallbackHandlers(t *testing.T) {
	t.Parallel()

	var seenVerifier string
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		vals, _ := url.ParseQuery(string(body))
		seenVerifier = vals.Get("code_verifier")
		w.Header().Set("Content-Type", "application/json")
		_ = jsonv2.MarshalWrite(w, map[string]any{
			"access_token":  "http-acc-1",
			"token_type":    "Bearer",
			"expires_in":    3600,
			"refresh_token": "http-ref-1",
			"scope":         "identify",
		})
	}))
	defer tokenSrv.Close()

	c, err := New(
		snowflake.ID(777),
		"client-secret",
		WithRedirectURI("https://app.example.com/callback"),
		WithScopes(types.ScopeIdentify),
		WithRESTOptions(rest.WithBaseURL(tokenSrv.URL+"/api"), rest.WithDisableRateLimiter(true)),
	)
	if err != nil {
		t.Fatal(err)
	}

	loginH := c.LoginHandler(AuthURLParams{
		UsePKCE: true,
		Extra:   "session=abc",
	})

	// Non-GET rejected with 405.
	postRec := httptest.NewRecorder()
	loginH.ServeHTTP(postRec, httptest.NewRequest(http.MethodPost, "/login", nil))
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /login status = %d, want 405", postRec.Code)
	}

	// GET /login redirects cleanly with state and PKCE challenge.
	loginRec := httptest.NewRecorder()
	loginH.ServeHTTP(loginRec, httptest.NewRequest(http.MethodGet, "/login", nil))
	if loginRec.Code != http.StatusFound || loginRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /login = (%d, Cache-Control=%q)", loginRec.Code, loginRec.Header().Get("Cache-Control"))
	}
	loc, err := url.Parse(loginRec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("invalid Location header: %v", err)
	}
	state := loc.Query().Get("state")
	challenge := loc.Query().Get("code_challenge")
	if state == "" || challenge == "" {
		t.Fatalf("missing state or code_challenge in Location %q", loc.String())
	}

	var gotRes CallbackResult
	var gotErr error
	cbH := c.CallbackHandler(CallbackHandlerConfig{
		OnSuccess: func(w http.ResponseWriter, r *http.Request, res CallbackResult) {
			gotRes = res
			w.WriteHeader(http.StatusCreated)
		},
		OnError: func(w http.ResponseWriter, r *http.Request, err error) {
			gotErr = err
			http.Error(w, "err", http.StatusBadRequest)
		},
	})

	// Valid callback completes exchange with stored PKCE verifier.
	cbRec := httptest.NewRecorder()
	cbH.ServeHTTP(cbRec, httptest.NewRequest(http.MethodGet, "/callback?code=code-99&state="+url.QueryEscape(state), nil))
	if cbRec.Code != http.StatusCreated || cbRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("valid callback status=%d cache=%q err=%v", cbRec.Code, cbRec.Header().Get("Cache-Control"), gotErr)
	}
	if gotRes.Token == nil || gotRes.Token.AccessToken != "http-acc-1" || gotRes.AuthState.Extra != "session=abc" {
		t.Fatalf("unexpected CallbackResult: %+v", gotRes)
	}
	if CodeChallengeS256(seenVerifier) != challenge {
		t.Fatalf("token endpoint received code_verifier=%q whose S256 != challenge %q", seenVerifier, challenge)
	}

	// Replay with default error handler returns 400.
	defaultCB := c.CallbackHandler(CallbackHandlerConfig{})
	replayRec := httptest.NewRecorder()
	defaultCB.ServeHTTP(replayRec, httptest.NewRequest(http.MethodGet, "/callback?code=code-99&state="+url.QueryEscape(state), nil))
	if replayRec.Code != http.StatusBadRequest {
		t.Fatalf("replay status = %d, want 400", replayRec.Code)
	}

	// Provider ?error=access_denied parses ErrAccessDenied and consumes state.
	_, denyState, _, err := c.BeginAuth(context.Background(), AuthURLParams{})
	if err != nil {
		t.Fatal(err)
	}
	gotErr = nil
	denyRec := httptest.NewRecorder()
	cbH.ServeHTTP(denyRec, httptest.NewRequest(http.MethodGet, "/callback?error=access_denied&error_description=User+cancelled&state="+url.QueryEscape(denyState), nil))
	if denyRec.Code != http.StatusBadRequest || !errors.Is(gotErr, ErrAccessDenied) {
		t.Fatalf("deny callback = (code=%d, err=%v), want 400 + ErrAccessDenied", denyRec.Code, gotErr)
	}
	if _, ok, _ := c.stateStore.Consume(context.Background(), denyState); ok {
		t.Fatal("expected abandoned denyState to have been consumed")
	}

	// Missing code & state & non-GET checks.
	missingCodeRec := httptest.NewRecorder()
	defaultCB.ServeHTTP(missingCodeRec, httptest.NewRequest(http.MethodGet, "/callback?state=abc", nil))
	if missingCodeRec.Code != http.StatusBadRequest {
		t.Fatalf("missing code status = %d, want 400", missingCodeRec.Code)
	}
	missingStateRec := httptest.NewRecorder()
	defaultCB.ServeHTTP(missingStateRec, httptest.NewRequest(http.MethodGet, "/callback?code=abc", nil))
	if missingStateRec.Code != http.StatusBadRequest {
		t.Fatalf("missing state status = %d, want 400", missingStateRec.Code)
	}
	postCBRec := httptest.NewRecorder()
	defaultCB.ServeHTTP(postCBRec, httptest.NewRequest(http.MethodPost, "/callback", nil))
	if postCBRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST callback status = %d, want 405", postCBRec.Code)
	}
}
