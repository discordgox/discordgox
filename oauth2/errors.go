package oauth2

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/discordgox/discordgox/types"
)

// Error represents an RFC 6749 OAuth2 error returned by Discord's OAuth2 endpoints
// or callback redirect query parameters.
type Error struct {
	HTTPStatus  int
	Code        string
	Description string
	Err         error
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	switch {
	case e.Code != "" && e.Description != "":
		return fmt.Sprintf("oauth2: %s: %s", e.Code, e.Description)
	case e.Code != "":
		return fmt.Sprintf("oauth2: %s", e.Code)
	case e.HTTPStatus != 0:
		return fmt.Sprintf("oauth2: HTTP %d", e.HTTPStatus)
	default:
		return "oauth2: unknown error"
	}
}

// Unwrap returns the underlying transport or API error, if any.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is enables errors.Is matching against sentinel *Error values by Code and/or HTTPStatus.
func (e *Error) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}
	t, ok := target.(*Error)
	if !ok || t == nil {
		return false
	}
	if t.Code == "" && t.HTTPStatus == 0 {
		return false
	}
	if t.Code != "" && e.Code != t.Code {
		return false
	}
	if t.HTTPStatus != 0 && e.HTTPStatus != t.HTTPStatus {
		return false
	}
	return true
}

// RFC 6749 OAuth2 protocol error sentinels matchable with errors.Is.
var (
	ErrInvalidRequest       = &Error{Code: "invalid_request"}
	ErrInvalidClient        = &Error{Code: "invalid_client"}
	ErrInvalidGrant         = &Error{Code: "invalid_grant"}
	ErrUnauthorizedClient   = &Error{Code: "unauthorized_client"}
	ErrUnsupportedGrantType = &Error{Code: "unsupported_grant_type"}
	ErrInvalidScope         = &Error{Code: "invalid_scope"}
	ErrAccessDenied         = &Error{Code: "access_denied"}
)

// Client validation, state, and store error sentinels.
var (
	ErrMissingClientID     = errors.New("oauth2: client ID is required")
	ErrMissingClientSecret = errors.New("oauth2: client secret is required")
	ErrMissingRedirectURI  = errors.New("oauth2: redirect URI is required")
	ErrMissingCode         = errors.New("oauth2: authorization code is required")
	ErrMissingRefreshToken = errors.New("oauth2: refresh token is required")
	ErrMissingAccessToken  = errors.New("oauth2: access token is required")
	ErrStateMismatch       = errors.New("oauth2: state parameter is missing or invalid")
	ErrStateNotFound       = errors.New("oauth2: state not found or expired")
	ErrTokenExpired        = errors.New("oauth2: access token is expired or invalid")
	ErrTokenNotFound       = errors.New("oauth2: token not found in store")
	ErrMissingScope        = errors.New("oauth2: missing required OAuth2 scope")
	ErrNoTokenStore        = errors.New("oauth2: token store is not configured")
)

// MissingScopeError reports that a token lacks the OAuth2 scope required by an endpoint.
type MissingScopeError struct {
	Scope types.OAuth2Scope
}

// Error implements error.
func (e *MissingScopeError) Error() string {
	return fmt.Sprintf("oauth2: missing required scope %q", e.Scope)
}

// Is allows errors.Is(err, ErrMissingScope) and matching a specific *MissingScopeError.
func (e *MissingScopeError) Is(target error) bool {
	if target == ErrMissingScope {
		return true
	}
	if other, ok := target.(*MissingScopeError); ok && other != nil {
		return other.Scope == "" || other.Scope == e.Scope
	}
	return false
}

func parseOAuthError(err error) error {
	if err == nil {
		return nil
	}
	var apiErr *types.APIError
	if !errors.As(err, &apiErr) || apiErr == nil {
		return err
	}
	msg := strings.TrimSpace(apiErr.Message)
	if !strings.HasPrefix(msg, "{") {
		return err
	}
	var payload struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if uerr := jsonv2.Unmarshal([]byte(msg), &payload); uerr != nil || payload.Error == "" {
		return err
	}
	return &Error{
		HTTPStatus:  apiErr.HTTPStatus,
		Code:        payload.Error,
		Description: payload.ErrorDescription,
		Err:         apiErr,
	}
}
