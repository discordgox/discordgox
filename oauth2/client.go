package oauth2

import (
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// DefaultAuthorizeURL is Discord's OAuth2 authorization endpoint URL.
const DefaultAuthorizeURL = "https://discord.com/oauth2/authorize"

// Config holds configuration fields resolved when constructing an OAuth2 Client via New.
type Config struct {
	RedirectURI  string
	Scopes       []types.OAuth2Scope
	AuthorizeURL string
	REST         *rest.Client
	RESTOptions  []rest.ClientOption
	StateStore   StateStore
	StateTTL     time.Duration
	StateCookie  StateCookieConfig
	TokenStore   TokenStore
	Logger       *slog.Logger
	Clock        func() time.Time
}

// ClientOption configures a Config when initializing an OAuth2 Client via New.
type ClientOption func(*Config) error

// WithRedirectURI sets the default OAuth2 redirect URI used for authorize URLs and code exchange.
func WithRedirectURI(uri string) ClientOption {
	return func(c *Config) error {
		c.RedirectURI = strings.TrimSpace(uri)
		return nil
	}
}

// WithScopes sets default OAuth2 scopes used when AuthURLParams omits explicit Scopes.
func WithScopes(scopes ...types.OAuth2Scope) ClientOption {
	return func(c *Config) error {
		c.Scopes = append([]types.OAuth2Scope(nil), scopes...)
		return nil
	}
}

// WithAuthorizeURL overrides DefaultAuthorizeURL (for testing or proxies).
func WithAuthorizeURL(authorizeURL string) ClientOption {
	return func(c *Config) error {
		trimmed := strings.TrimSpace(authorizeURL)
		if trimmed == "" {
			return errors.New("oauth2: authorize URL cannot be empty")
		}
		c.AuthorizeURL = trimmed
		return nil
	}
}

// WithRESTClient uses an existing rest.Client instead of constructing a default one.
func WithRESTClient(r *rest.Client) ClientOption {
	return func(c *Config) error {
		if r == nil {
			return errors.New("oauth2: REST client cannot be nil")
		}
		c.REST = r
		return nil
	}
}

// WithRESTOptions appends options passed when constructing the internal rest.Client.
func WithRESTOptions(opts ...rest.ClientOption) ClientOption {
	return func(c *Config) error {
		c.RESTOptions = append(c.RESTOptions, opts...)
		return nil
	}
}

// WithLogger attaches a structured slog.Logger to the OAuth2 Client.
func WithLogger(logger *slog.Logger) ClientOption {
	return func(c *Config) error {
		if logger != nil {
			c.Logger = logger
		}
		return nil
	}
}

// WithClock overrides time.Now (primarily for deterministic unit tests).
func WithClock(clock func() time.Time) ClientOption {
	return func(c *Config) error {
		if clock == nil {
			return errors.New("oauth2: clock function cannot be nil")
		}
		c.Clock = clock
		return nil
	}
}

// WithStateStore replaces the default bounded in-memory CSRF/PKCE state store.
func WithStateStore(store StateStore) ClientOption {
	return func(c *Config) error {
		if store == nil {
			return errors.New("oauth2: state store cannot be nil")
		}
		c.StateStore = store
		return nil
	}
}

// WithStateTTL configures how long generated OAuth2 state entries remain valid (defaults to 10m).
func WithStateTTL(ttl time.Duration) ClientOption {
	return func(c *Config) error {
		if ttl <= 0 {
			return errors.New("oauth2: state TTL must be positive")
		}
		c.StateTTL = ttl
		return nil
	}
}

// WithStateCookie customizes the browser-bound CSRF state cookie used by LoginHandler and CallbackHandler.
func WithStateCookie(cookieCfg StateCookieConfig) ClientOption {
	return func(c *Config) error {
		c.StateCookie = cookieCfg
		return nil
	}
}

// WithTokenStore configures persistent/shared token storage used by SaveToken, LoadToken, and TokenFor.
func WithTokenStore(store TokenStore) ClientOption {
	return func(c *Config) error {
		if store == nil {
			return errors.New("oauth2: token store cannot be nil")
		}
		c.TokenStore = store
		return nil
	}
}

// Client orchestrates Discord API v10 OAuth2 authorization, token grants,
// Bearer API requests, and optional HTTP handlers.
type Client struct {
	clientID     snowflake.ID
	clientSecret string
	redirectURI  string
	scopes       []types.OAuth2Scope
	authorizeURL string
	rest         *rest.Client
	stateStore   StateStore
	stateTTL     time.Duration
	stateCookie  StateCookieConfig
	tokenStore   TokenStore
	logger       *slog.Logger
	now          func() time.Time

	refreshMu sync.Mutex
	inFlight  map[string]*refreshCall
}

// New initializes a Discord OAuth2 Client for application clientID.
// clientSecret may be omitted when building public PKCE clients.
func New(clientID snowflake.ID, clientSecret string, opts ...ClientOption) (*Client, error) {
	if clientID == 0 {
		return nil, ErrMissingClientID
	}
	cfg := Config{
		AuthorizeURL: DefaultAuthorizeURL,
		StateTTL:     DefaultStateTTL,
		Logger:       slog.New(slog.DiscardHandler),
		Clock:        time.Now,
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.Clock == nil {
		cfg.Clock = time.Now
	}
	if cfg.StateTTL <= 0 {
		cfg.StateTTL = DefaultStateTTL
	}
	if cfg.StateStore == nil {
		mem := NewMemoryStateStore(DefaultMaxStateEntries)
		mem.now = cfg.Clock
		cfg.StateStore = mem
	}

	restClient := cfg.REST
	if restClient == nil {
		restOpts := append([]rest.ClientOption{rest.WithLogger(cfg.Logger)}, cfg.RESTOptions...)
		restClient = rest.New("", restOpts...)
	}

	return &Client{
		clientID:     clientID,
		clientSecret: clientSecret,
		redirectURI:  cfg.RedirectURI,
		scopes:       slices.Clone(cfg.Scopes),
		authorizeURL: cfg.AuthorizeURL,
		rest:         restClient,
		stateStore:   cfg.StateStore,
		stateTTL:     cfg.StateTTL,
		stateCookie:  normalizeStateCookieConfig(cfg.StateCookie),
		tokenStore:   cfg.TokenStore,
		logger:       cfg.Logger,
		now:          cfg.Clock,
		inFlight:     make(map[string]*refreshCall),
	}, nil
}

// ClientID returns the Discord application client ID configured on c.
func (c *Client) ClientID() snowflake.ID {
	if c == nil {
		return 0
	}
	return c.clientID
}

// RedirectURI returns the default redirect URI configured on c.
func (c *Client) RedirectURI() string {
	if c == nil {
		return ""
	}
	return c.redirectURI
}

// REST returns the underlying rest.Client used for Discord API requests.
func (c *Client) REST() *rest.Client {
	if c == nil {
		return nil
	}
	return c.rest
}
