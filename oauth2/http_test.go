package oauth2

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestLoginAndCallbackHandlers(t *testing.T) {
	t.Parallel()

	var seenVerifier string
	var exchangeCalls atomic.Int32
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchangeCalls.Add(1)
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

	// Non-GET rejected with 405 + Allow: GET.
	postRec := httptest.NewRecorder()
	loginH.ServeHTTP(postRec, httptest.NewRequest(http.MethodPost, "/login", nil))
	if postRec.Code != http.StatusMethodNotAllowed || postRec.Header().Get("Allow") != http.MethodGet {
		t.Fatalf("POST /login = (%d, Allow=%q), want (405, GET)", postRec.Code, postRec.Header().Get("Allow"))
	}

	// GET /login redirects cleanly with state, PKCE challenge, and browser-bound CSRF cookie.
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

	stateCookie := findCookie(loginRec.Result().Cookies(), DefaultStateCookieName)
	if stateCookie == nil || !stateCookie.HttpOnly || stateCookie.SameSite != http.SameSiteLaxMode || stateCookie.Path != "/" || stateCookie.MaxAge <= 0 || !stateCookie.Secure {
		t.Fatalf("unexpected state cookie: %+v", stateCookie)
	}
	if stateCookie.Value == state {
		t.Fatal("expected state cookie to store digest rather than raw state")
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

	// Login CSRF without browser cookie is rejected with ErrStateMismatch without calling token endpoint or consuming state.
	csrfRec := httptest.NewRecorder()
	cbH.ServeHTTP(csrfRec, httptest.NewRequest(http.MethodGet, "/callback?code=code-99&state="+url.QueryEscape(state), nil))
	if csrfRec.Code != http.StatusBadRequest || !errors.Is(gotErr, ErrStateMismatch) {
		t.Fatalf("callback without cookie = (code=%d, err=%v), want 400 + ErrStateMismatch", csrfRec.Code, gotErr)
	}
	if exchangeCalls.Load() != 0 {
		t.Fatalf("expected 0 token exchanges on CSRF failure, got %d", exchangeCalls.Load())
	}

	// Victim with a different browser state cookie also gets ErrStateMismatch, and victim cookie is not cleared.
	otherLoginRec := httptest.NewRecorder()
	loginH.ServeHTTP(otherLoginRec, httptest.NewRequest(http.MethodGet, "/login", nil))
	victimCookie := findCookie(otherLoginRec.Result().Cookies(), DefaultStateCookieName)
	victimLoc, _ := url.Parse(otherLoginRec.Header().Get("Location"))
	victimState := victimLoc.Query().Get("state")
	if victimCookie == nil || victimState == "" {
		t.Fatal("missing second login cookie/state")
	}
	gotErr = nil
	mismatchReq := httptest.NewRequest(http.MethodGet, "/callback?code=code-99&state="+url.QueryEscape(state), nil)
	mismatchReq.AddCookie(victimCookie)
	mismatchRec := httptest.NewRecorder()
	cbH.ServeHTTP(mismatchRec, mismatchReq)
	if mismatchRec.Code != http.StatusBadRequest || !errors.Is(gotErr, ErrStateMismatch) {
		t.Fatalf("mismatched cookie callback = (code=%d, err=%v), want 400 + ErrStateMismatch", mismatchRec.Code, gotErr)
	}
	if cleared := findCookie(mismatchRec.Result().Cookies(), DefaultStateCookieName); cleared != nil {
		t.Fatalf("mismatched cookie callback must not clear victim cookie, got %+v", cleared)
	}
	if exchangeCalls.Load() != 0 {
		t.Fatalf("expected 0 token exchanges on mismatched cookie, got %d", exchangeCalls.Load())
	}

	// Forged ?error=access_denied without matching cookie returns ErrStateMismatch and leaves state intact.
	gotErr = nil
	forgedDenyRec := httptest.NewRecorder()
	cbH.ServeHTTP(forgedDenyRec, httptest.NewRequest(http.MethodGet, "/callback?error=access_denied&state="+url.QueryEscape(state), nil))
	if forgedDenyRec.Code != http.StatusBadRequest || !errors.Is(gotErr, ErrStateMismatch) {
		t.Fatalf("forged deny without cookie = (code=%d, err=%v), want 400 + ErrStateMismatch", forgedDenyRec.Code, gotErr)
	}

	// Valid callback with matching cookie completes exchange with stored PKCE verifier and expires cookie.
	gotErr = nil
	cbReq := httptest.NewRequest(http.MethodGet, "/callback?code=code-99&state="+url.QueryEscape(state), nil)
	cbReq.AddCookie(stateCookie)
	cbRec := httptest.NewRecorder()
	cbH.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusCreated || cbRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("valid callback status=%d cache=%q err=%v", cbRec.Code, cbRec.Header().Get("Cache-Control"), gotErr)
	}
	if gotRes.Token == nil || gotRes.Token.AccessToken != "http-acc-1" || gotRes.AuthState.Extra != "session=abc" {
		t.Fatalf("unexpected CallbackResult: %+v", gotRes)
	}
	if CodeChallengeS256(seenVerifier) != challenge {
		t.Fatalf("token endpoint received code_verifier=%q whose S256 != challenge %q", seenVerifier, challenge)
	}
	clearedCookie := findCookie(cbRec.Result().Cookies(), DefaultStateCookieName)
	if clearedCookie == nil || clearedCookie.MaxAge >= 0 || clearedCookie.Value != "" {
		t.Fatalf("expected state cookie to be cleared after callback, got %+v", clearedCookie)
	}

	// Replay with old cookie returns 400 (ErrStateNotFound).
	gotErr = nil
	replayReq := httptest.NewRequest(http.MethodGet, "/callback?code=code-99&state="+url.QueryEscape(state), nil)
	replayReq.AddCookie(stateCookie)
	replayRec := httptest.NewRecorder()
	cbH.ServeHTTP(replayRec, replayReq)
	if replayRec.Code != http.StatusBadRequest || !errors.Is(gotErr, ErrStateNotFound) {
		t.Fatalf("replay = (code=%d, err=%v), want 400 + ErrStateNotFound", replayRec.Code, gotErr)
	}

	// Provider ?error=access_denied with matching cookie clears cookie, consumes state, and reports ErrAccessDenied.
	gotErr = nil
	denyReq := httptest.NewRequest(http.MethodGet, "/callback?error=access_denied&error_description=User+cancelled&state="+url.QueryEscape(victimState), nil)
	denyReq.AddCookie(victimCookie)
	denyRec := httptest.NewRecorder()
	cbH.ServeHTTP(denyRec, denyReq)
	if denyRec.Code != http.StatusBadRequest || !errors.Is(gotErr, ErrAccessDenied) {
		t.Fatalf("deny callback = (code=%d, err=%v), want 400 + ErrAccessDenied", denyRec.Code, gotErr)
	}
	if clearedDeny := findCookie(denyRec.Result().Cookies(), DefaultStateCookieName); clearedDeny == nil || clearedDeny.MaxAge >= 0 || clearedDeny.Value != "" {
		t.Fatalf("expected state cookie to be cleared after provider deny, got %+v", clearedDeny)
	}
	if _, ok, _ := c.stateStore.Consume(context.Background(), victimState); ok {
		t.Fatal("expected abandoned victimState to have been consumed")
	}

	// Missing code & state & non-GET checks.
	defaultCB := c.CallbackHandler(CallbackHandlerConfig{})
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
	if postCBRec.Code != http.StatusMethodNotAllowed || postCBRec.Header().Get("Allow") != http.MethodGet {
		t.Fatalf("POST callback = (%d, Allow=%q), want (405, GET)", postCBRec.Code, postCBRec.Header().Get("Allow"))
	}
}

func TestStateCookieConfigAndHTTPSDetection(t *testing.T) {
	t.Parallel()

	// HTTP localhost redirect leaves Secure=false by default, while X-Forwarded-Proto: https enables Secure=true.
	httpClient, err := New(
		snowflake.ID(778),
		"secret",
		WithRedirectURI("http://localhost:8080/callback"),
		WithScopes(types.ScopeIdentify),
	)
	if err != nil {
		t.Fatal(err)
	}
	httpLogin := httpClient.LoginHandler(AuthURLParams{})

	plainRec := httptest.NewRecorder()
	httpLogin.ServeHTTP(plainRec, httptest.NewRequest(http.MethodGet, "/login", nil))
	plainCookie := findCookie(plainRec.Result().Cookies(), DefaultStateCookieName)
	if plainCookie == nil || plainCookie.Secure {
		t.Fatalf("expected Secure=false for http://localhost without proxy headers, got %+v", plainCookie)
	}

	xfpReq := httptest.NewRequest(http.MethodGet, "/login", nil)
	xfpReq.Header.Set("X-Forwarded-Proto", "https, http")
	xfpRec := httptest.NewRecorder()
	httpLogin.ServeHTTP(xfpRec, xfpReq)
	xfpCookie := findCookie(xfpRec.Result().Cookies(), DefaultStateCookieName)
	if xfpCookie == nil || !xfpCookie.Secure {
		t.Fatalf("expected Secure=true when X-Forwarded-Proto=https, got %+v", xfpCookie)
	}

	// Explicit WithStateCookie customizes Name, Path, Domain, SameSite, and Secure.
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = jsonv2.MarshalWrite(w, map[string]any{
			"access_token": "custom-acc",
			"token_type":   "Bearer",
			"expires_in":   3600,
			"scope":        "identify",
		})
	}))
	defer tokenSrv.Close()

	customClient, err := New(
		snowflake.ID(779),
		"secret",
		WithRedirectURI("http://app.example.com/auth/callback"),
		WithScopes(types.ScopeIdentify),
		WithRESTOptions(rest.WithBaseURL(tokenSrv.URL+"/api"), rest.WithDisableRateLimiter(true)),
		WithStateCookie(StateCookieConfig{
			Name:     "custom_csrf",
			Path:     "/auth",
			Domain:   "app.example.com",
			SameSite: http.SameSiteNoneMode,
			Secure:   option.Some(true),
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	customLoginRec := httptest.NewRecorder()
	customClient.LoginHandler(AuthURLParams{}).ServeHTTP(customLoginRec, httptest.NewRequest(http.MethodGet, "/login", nil))
	customCookie := findCookie(customLoginRec.Result().Cookies(), "custom_csrf")
	if customCookie == nil || customCookie.Path != "/auth" || customCookie.Domain != "app.example.com" || customCookie.SameSite != http.SameSiteNoneMode || !customCookie.Secure || !customCookie.HttpOnly {
		t.Fatalf("unexpected custom set cookie: %+v", customCookie)
	}
	loc, _ := url.Parse(customLoginRec.Header().Get("Location"))
	customState := loc.Query().Get("state")

	cbReq := httptest.NewRequest(http.MethodGet, "/auth/callback?code=c1&state="+url.QueryEscape(customState), nil)
	cbReq.AddCookie(customCookie)
	cbRec := httptest.NewRecorder()
	customClient.CallbackHandler(CallbackHandlerConfig{}).ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusOK {
		t.Fatalf("custom cookie callback status = %d, want 200", cbRec.Code)
	}
	cleared := findCookie(cbRec.Result().Cookies(), "custom_csrf")
	if cleared == nil || cleared.Path != "/auth" || cleared.Domain != "app.example.com" || cleared.SameSite != http.SameSiteNoneMode || cleared.MaxAge >= 0 || !cleared.Secure {
		t.Fatalf("unexpected custom cleared cookie: %+v", cleared)
	}

	// Secure: option.Some(false) overrides https redirect URI and X-Forwarded-Proto.
	overrideClient, err := New(
		snowflake.ID(780),
		"secret",
		WithRedirectURI("https://app.example.com/callback"),
		WithScopes(types.ScopeIdentify),
		WithStateCookie(StateCookieConfig{
			Secure: option.Some(false),
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	ovReq := httptest.NewRequest(http.MethodGet, "/login", nil)
	ovReq.Header.Set("X-Forwarded-Proto", "https")
	ovRec := httptest.NewRecorder()
	overrideClient.LoginHandler(AuthURLParams{}).ServeHTTP(ovRec, ovReq)
	ovCookie := findCookie(ovRec.Result().Cookies(), DefaultStateCookieName)
	if ovCookie == nil || ovCookie.Secure {
		t.Fatalf("expected Secure=false override, got %+v", ovCookie)
	}
}
