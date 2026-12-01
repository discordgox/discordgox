package discord

import (
	"cmp"
	"container/list"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/router"
	"github.com/discordgox/discordgox/types"
)

var (
	// ErrApplicationIDUnknown is returned by Router sync methods when appID is 0 and
	// Client.ApplicationID() has not been populated by Gateway READY yet.
	ErrApplicationIDUnknown = errors.New("discord: application ID is unknown (pass appID explicitly or call after READY)")
	// ErrMissingPermissions is returned by RequirePermissionsMiddleware when the invoking
	// member lacks one or more required permissions.
	ErrMissingPermissions = errors.New("discord: missing required permissions")
	// ErrCooldownActive is returned by CooldownMiddleware when a user triggers an
	// interaction before the cooldown duration has elapsed.
	ErrCooldownActive = errors.New("discord: cooldown active")
)

// CommandBuilder is satisfied by *builders.SlashCommandBuilder and
// *builders.ContextMenuCommandBuilder so definitions can be validated and
// registered in one step on Router.
type CommandBuilder interface {
	Build() (types.ApplicationCommandData, error)
}

// InteractionContext wraps *Interaction with the dispatch context and any
// custom_id parameters captured by Router's parametric matcher.
type InteractionContext struct {
	*Interaction
	ctx    context.Context
	Params router.Params
}

// Context returns the request/dispatch context bound to this interaction.
func (c *InteractionContext) Context() context.Context {
	if c != nil && c.ctx != nil {
		return c.ctx
	}
	return context.Background()
}

// HandlerFunc handles a matched interaction route on Router.
type HandlerFunc func(*InteractionContext) error

// MiddlewareFunc wraps a Router HandlerFunc.
type MiddlewareFunc func(HandlerFunc) HandlerFunc

// RecoverMiddleware converts panics inside Router handlers into returned errors.
func RecoverMiddleware(logger *slog.Logger) MiddlewareFunc {
	return func(next HandlerFunc) HandlerFunc {
		return func(c *InteractionContext) (err error) {
			defer func() {
				if rec := recover(); rec != nil {
					if logger != nil {
						var iid Snowflake
						if c != nil && c.Interaction != nil {
							iid = c.ID()
						}
						logger.Error("interaction handler panicked", "interaction_id", iid, "panic", rec)
					}
					err = fmt.Errorf("router: panic recovered: %v", rec)
				}
			}()
			return next(c)
		}
	}
}

// RequirePermissionsMiddleware rejects interactions unless the invoking member holds
// all required permissions (falling back to StateCache guild/role computation when
// Discord's interaction member payload omits pre-computed permissions).
func RequirePermissionsMiddleware(required Permissions) MiddlewareFunc {
	return func(next HandlerFunc) HandlerFunc {
		return func(c *InteractionContext) error {
			if required == 0 {
				return next(c)
			}
			var have Permissions
			var known bool
			if c != nil && c.Interaction != nil {
				if c.Data.Member != nil {
					if p, ok := c.Data.Member.Permissions.Unwrap(); ok {
						have = p
						known = true
					}
				}
				if !known {
					if m := c.Member(); m != nil && m.Client != nil && m.Client.State != nil {
						if p, err := m.Permissions(c.Context()); err == nil {
							have = p
							known = true
						}
					}
				}
			}
			if !known {
				return fmt.Errorf("%w: %s", ErrMissingPermissions, strings.Join(required.Names(), ", "))
			}
			if missing := have.Missing(required); len(missing) > 0 {
				var names []string
				for _, bit := range missing {
					names = append(names, bit.Names()...)
				}
				return fmt.Errorf("%w: %s", ErrMissingPermissions, strings.Join(names, ", "))
			}
			return next(c)
		}
	}
}

const defaultMaxCooldownKeys = 100_000

// CooldownStore backs CooldownMiddlewareWithOptions, allowing deployments to
// replace the default bounded in-memory store with a shared backend (e.g. Redis).
type CooldownStore interface {
	Allow(ctx context.Context, key string, d time.Duration) (ok bool, retryIn time.Duration, err error)
}

type cooldownConfig struct {
	keyFn   func(*InteractionContext) string
	maxKeys int
	store   CooldownStore
	logger  *slog.Logger
}

// CooldownOption configures CooldownMiddlewareWithOptions.
type CooldownOption func(*cooldownConfig)

// WithCooldownKeyFunc overrides the rate-limit key builder for CooldownMiddlewareWithOptions.
func WithCooldownKeyFunc(fn func(*InteractionContext) string) CooldownOption {
	return func(c *cooldownConfig) {
		c.keyFn = fn
	}
}

// WithCooldownMaxKeys sets the maximum number of active keys retained by the default
// in-memory store before evicting the entries closest to expiry (defaults to 100,000).
// Non-positive values are ignored.
func WithCooldownMaxKeys(maxKeys int) CooldownOption {
	return func(c *cooldownConfig) {
		if maxKeys > 0 {
			c.maxKeys = maxKeys
		}
	}
}

// WithCooldownStore replaces the default in-memory cooldown store with a custom backend.
func WithCooldownStore(store CooldownStore) CooldownOption {
	return func(c *cooldownConfig) {
		c.store = store
	}
}

// WithCooldownLogger sets the logger used when the in-memory cooldown store evicts live entries.
func WithCooldownLogger(logger *slog.Logger) CooldownOption {
	return func(c *cooldownConfig) {
		c.logger = logger
	}
}

type cooldownEntry struct {
	key      string
	lastUsed time.Time
}

type memoryCooldownStore struct {
	mu      sync.Mutex
	maxKeys int
	logger  *slog.Logger
	entries map[string]*list.Element
	order   *list.List // newest at front, oldest at back
}

func newMemoryCooldownStore(maxKeys int, logger *slog.Logger) *memoryCooldownStore {
	if maxKeys <= 0 {
		maxKeys = defaultMaxCooldownKeys
	}
	return &memoryCooldownStore{
		maxKeys: maxKeys,
		logger:  logger,
		entries: make(map[string]*list.Element),
		order:   list.New(),
	}
}

func (s *memoryCooldownStore) Allow(ctx context.Context, key string, d time.Duration) (bool, time.Duration, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return false, 0, err
		}
	}

	s.mu.Lock()
	if s.entries == nil {
		s.entries = make(map[string]*list.Element)
		s.order = list.New()
	}
	now := time.Now()
	if elem, ok := s.entries[key]; ok {
		ent := elem.Value.(*cooldownEntry)
		if elapsed := now.Sub(ent.lastUsed); elapsed < d {
			s.mu.Unlock()
			return false, d - elapsed, nil
		}
		ent.lastUsed = now
		s.order.MoveToFront(elem)
	} else {
		elem := s.order.PushFront(&cooldownEntry{
			key:      key,
			lastUsed: now,
		})
		s.entries[key] = elem
	}

	// Entries stay ordered by lastUsed (all share duration d), so expired entries sit at Back.
	for back := s.order.Back(); back != nil; back = s.order.Back() {
		ent := back.Value.(*cooldownEntry)
		if now.Sub(ent.lastUsed) < d {
			break
		}
		s.order.Remove(back)
		delete(s.entries, ent.key)
	}

	evicted := 0
	if s.maxKeys > 0 && len(s.entries) > s.maxKeys {
		target := max(1, s.maxKeys*9/10)
		for len(s.entries) > target {
			back := s.order.Back()
			if back == nil {
				break
			}
			ent := back.Value.(*cooldownEntry)
			s.order.Remove(back)
			delete(s.entries, ent.key)
			evicted++
		}
	}
	maxKeys := s.maxKeys
	s.mu.Unlock()

	if evicted > 0 && s.logger != nil {
		s.logger.Warn("cooldown store capacity reached, evicted oldest entries", "evicted", evicted, "max_keys", maxKeys)
	}
	return true, 0, nil
}

// CooldownMiddleware rate-limits interaction execution per key over duration d.
// When keyFn is omitted or nil, the key defaults to "<type>:<command>:<customID>:<userID>".
func CooldownMiddleware(d time.Duration, keyFn ...func(*InteractionContext) string) MiddlewareFunc {
	var opts []CooldownOption
	if len(keyFn) > 0 && keyFn[0] != nil {
		opts = append(opts, WithCooldownKeyFunc(keyFn[0]))
	}
	return CooldownMiddlewareWithOptions(d, opts...)
}

// CooldownMiddlewareWithOptions rate-limits interaction execution per key over duration d
// with configurable eviction limits, logging, and pluggable CooldownStore backends.
func CooldownMiddlewareWithOptions(d time.Duration, opts ...CooldownOption) MiddlewareFunc {
	cfg := cooldownConfig{
		maxKeys: defaultMaxCooldownKeys,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	store := cfg.store
	if store == nil {
		store = newMemoryCooldownStore(cfg.maxKeys, cfg.logger)
	}

	return func(next HandlerFunc) HandlerFunc {
		return func(c *InteractionContext) error {
			if d <= 0 {
				return next(c)
			}
			var key string
			if cfg.keyFn != nil {
				key = cfg.keyFn(c)
			}
			if key == "" && c != nil && c.Interaction != nil {
				var uid Snowflake
				if u := c.User(); u != nil {
					uid = u.ID()
				}
				key = fmt.Sprintf("%d:%s:%s:%d", c.Type(), c.CommandName(), c.CustomID(), uid)
			}

			ctx := context.Background()
			if c != nil {
				ctx = c.Context()
			}
			ok, retryIn, err := store.Allow(ctx, key, d)
			if err != nil {
				return err
			}
			if !ok {
				if retryIn < 0 {
					retryIn = 0
				}
				return fmt.Errorf("%w: retry in %s", ErrCooldownActive, retryIn.Round(time.Millisecond))
			}
			return next(c)
		}
	}
}

type commandDefKey struct {
	typ  types.ApplicationCommandType
	name string
}

type subKey struct {
	command    string
	subcommand string
}

type subGroupKey struct {
	command    string
	group      string
	subcommand string
}

type autoOptKey struct {
	command string
	option  string
}

// Router dispatches Slash Commands, Subcommands, Context Menus, Autocomplete,
// parametric Components (Buttons/Selects), and Modals identically across Gateway
// and Ed25519 HTTP Webhooks.
type Router struct {
	client *Client

	mu          sync.RWMutex
	middlewares []MiddlewareFunc
	onError     func(*InteractionContext, error)

	defs     map[commandDefKey]types.ApplicationCommandData
	defOrder []commandDefKey

	slash            map[string]HandlerFunc
	subcommands      map[subKey]HandlerFunc
	subcommandGroups map[subGroupKey]HandlerFunc
	userCmds         map[string]HandlerFunc
	msgCmds          map[string]HandlerFunc

	autocomplete    map[string]HandlerFunc
	autocompleteOpt map[autoOptKey]HandlerFunc

	components *router.Matcher[HandlerFunc]
	buttons    *router.Matcher[HandlerFunc]
	selects    *router.Matcher[HandlerFunc]
	modals     *router.Matcher[HandlerFunc]
}

// NewRouter constructs a Router bound to c (without auto-attaching it to Gateway;
// prefer Client.Router() unless driving Dispatch manually).
func NewRouter(c *Client) *Router {
	return &Router{
		client:           c,
		defs:             make(map[commandDefKey]types.ApplicationCommandData),
		slash:            make(map[string]HandlerFunc),
		subcommands:      make(map[subKey]HandlerFunc),
		subcommandGroups: make(map[subGroupKey]HandlerFunc),
		userCmds:         make(map[string]HandlerFunc),
		msgCmds:          make(map[string]HandlerFunc),
		autocomplete:     make(map[string]HandlerFunc),
		autocompleteOpt:  make(map[autoOptKey]HandlerFunc),
		components:       router.NewMatcher[HandlerFunc](),
		buttons:          router.NewMatcher[HandlerFunc](),
		selects:          router.NewMatcher[HandlerFunc](),
		modals:           router.NewMatcher[HandlerFunc](),
	}
}

// Use appends global middlewares executed in registration order (outer to inner).
func (r *Router) Use(mw ...MiddlewareFunc) *Router {
	r.mu.Lock()
	for _, m := range mw {
		if m != nil {
			r.middlewares = append(r.middlewares, m)
		}
	}
	r.mu.Unlock()
	return r
}

// OnError sets an error hook called whenever a matched interaction handler returns non-nil error.
func (r *Router) OnError(fn func(*InteractionContext, error)) *Router {
	r.mu.Lock()
	r.onError = fn
	r.mu.Unlock()
	return r
}

// Slash registers a handler for top-level slash command /name (and serves as fallback
// for subcommands under /name if no more specific Subcommand/SubcommandGroup route matched).
func (r *Router) Slash(name string, h HandlerFunc) *Router {
	r.mu.Lock()
	r.slash[name] = h
	r.mu.Unlock()
	return r
}

// Subcommand registers a handler for `/command subcommand`.
func (r *Router) Subcommand(command, subcommand string, h HandlerFunc) *Router {
	r.mu.Lock()
	r.subcommands[subKey{command: command, subcommand: subcommand}] = h
	r.mu.Unlock()
	return r
}

// SubcommandGroup registers a handler for `/command group subcommand`.
func (r *Router) SubcommandGroup(command, group, subcommand string, h HandlerFunc) *Router {
	r.mu.Lock()
	r.subcommandGroups[subGroupKey{command: command, group: group, subcommand: subcommand}] = h
	r.mu.Unlock()
	return r
}

// UserCommand registers a handler for a User Context Menu command.
func (r *Router) UserCommand(name string, h HandlerFunc) *Router {
	r.mu.Lock()
	r.userCmds[name] = h
	r.mu.Unlock()
	return r
}

// MessageCommand registers a handler for a Message Context Menu command.
func (r *Router) MessageCommand(name string, h HandlerFunc) *Router {
	r.mu.Lock()
	r.msgCmds[name] = h
	r.mu.Unlock()
	return r
}

// Command validates def via def.Build(), stores the definition for SyncGlobal/SyncGuild,
// and optionally attaches h to the matching command route (if h != nil).
func (r *Router) Command(def CommandBuilder, h HandlerFunc) error {
	data, err := def.Build()
	if err != nil {
		return err
	}
	cmdType := data.Type.ValueOr(types.ApplicationCommandTypeChatInput)

	r.mu.Lock()
	r.registerDefLocked(data)
	if h != nil {
		switch cmdType {
		case types.ApplicationCommandTypeChatInput:
			r.slash[data.Name] = h
		case types.ApplicationCommandTypeUser:
			r.userCmds[data.Name] = h
		case types.ApplicationCommandTypeMessage:
			r.msgCmds[data.Name] = h
		}
	}
	r.mu.Unlock()
	return nil
}

// MustCommand invokes Command and panics if builder validation fails.
func (r *Router) MustCommand(def CommandBuilder, h HandlerFunc) *Router {
	if err := r.Command(def, h); err != nil {
		panic(err)
	}
	return r
}

// RegisterDefinitions validates and registers one or more command definitions
// for SyncGlobal / SyncGuild without overwriting existing subcommand handlers.
func (r *Router) RegisterDefinitions(defs ...CommandBuilder) error {
	built := make([]types.ApplicationCommandData, 0, len(defs))
	for _, d := range defs {
		data, err := d.Build()
		if err != nil {
			return err
		}
		built = append(built, data)
	}

	r.mu.Lock()
	for _, data := range built {
		r.registerDefLocked(data)
	}
	r.mu.Unlock()
	return nil
}

func (r *Router) registerDefLocked(data types.ApplicationCommandData) {
	key := commandDefKey{
		typ:  data.Type.ValueOr(types.ApplicationCommandTypeChatInput),
		name: data.Name,
	}
	if _, exists := r.defs[key]; !exists {
		r.defOrder = append(r.defOrder, key)
	}
	r.defs[key] = data
}

// Definitions returns a copy of all registered ApplicationCommandData definitions
// in registration order.
func (r *Router) Definitions() []types.ApplicationCommandData {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]types.ApplicationCommandData, 0, len(r.defOrder))
	for _, key := range r.defOrder {
		out = append(out, r.defs[key])
	}
	return out
}

func (r *Router) resolveAppID(appID Snowflake) (Snowflake, error) {
	if appID != 0 {
		return appID, nil
	}
	if r != nil && r.client != nil {
		if id := r.client.ApplicationID(); id != 0 {
			return id, nil
		}
	}
	return 0, ErrApplicationIDUnknown
}

func (r *Router) resolveSyncTarget(appID Snowflake) (Snowflake, *rest.Client, error) {
	resolved, err := r.resolveAppID(appID)
	if err != nil {
		return 0, nil, err
	}
	if r == nil || r.client == nil || r.client.REST == nil {
		return 0, nil, errors.New("router: REST client is unavailable")
	}
	return resolved, r.client.REST, nil
}

// SyncGlobal bulk-overwrites global application commands for appID using Definitions().
// If appID is 0, SyncGlobal falls back to r.client.ApplicationID() populated on READY.
func (r *Router) SyncGlobal(ctx context.Context, appID Snowflake, opts ...rest.RequestOption) ([]types.ApplicationCommandData, error) {
	resolved, restClient, err := r.resolveSyncTarget(appID)
	if err != nil {
		return nil, err
	}
	return restClient.BulkOverwriteGlobalCommands(ctx, resolved, r.Definitions(), opts...)
}

// SyncGuild bulk-overwrites guild-scoped application commands for (appID, guildID)
// using Definitions(). If appID is 0, SyncGuild falls back to r.client.ApplicationID().
func (r *Router) SyncGuild(ctx context.Context, appID, guildID Snowflake, opts ...rest.RequestOption) ([]types.ApplicationCommandData, error) {
	resolved, restClient, err := r.resolveSyncTarget(appID)
	if err != nil {
		return nil, err
	}
	return restClient.BulkOverwriteGuildCommands(ctx, resolved, guildID, r.Definitions(), opts...)
}

// SmartSyncGlobal fetches currently registered global commands and calls
// BulkOverwriteGlobalCommands only when Definitions() differs semantically.
// If appID is 0, SmartSyncGlobal falls back to r.client.ApplicationID() populated on READY.
func (r *Router) SmartSyncGlobal(ctx context.Context, appID Snowflake, opts ...rest.RequestOption) ([]types.ApplicationCommandData, error) {
	resolved, restClient, err := r.resolveSyncTarget(appID)
	if err != nil {
		return nil, err
	}
	defs := r.Definitions()
	existing, err := restClient.GetGlobalCommands(ctx, resolved, true, opts...)
	if err != nil {
		return nil, err
	}
	if applicationCommandsEqual(existing, defs) {
		return existing, nil
	}
	return restClient.BulkOverwriteGlobalCommands(ctx, resolved, defs, opts...)
}

// SmartSyncGuild fetches currently registered guild commands and calls
// BulkOverwriteGuildCommands only when Definitions() differs semantically.
// If appID is 0, SmartSyncGuild falls back to r.client.ApplicationID() populated on READY.
func (r *Router) SmartSyncGuild(ctx context.Context, appID, guildID Snowflake, opts ...rest.RequestOption) ([]types.ApplicationCommandData, error) {
	resolved, restClient, err := r.resolveSyncTarget(appID)
	if err != nil {
		return nil, err
	}
	defs := r.Definitions()
	existing, err := restClient.GetGuildCommands(ctx, resolved, guildID, true, opts...)
	if err != nil {
		return nil, err
	}
	if applicationCommandsEqual(existing, defs) {
		return existing, nil
	}
	return restClient.BulkOverwriteGuildCommands(ctx, resolved, guildID, defs, opts...)
}

func applicationCommandsEqual(a, b []types.ApplicationCommandData) bool {
	if len(a) != len(b) {
		return false
	}
	na := normalizeCommandList(a)
	nb := normalizeCommandList(b)
	for i := range na {
		if !normalizedCommandEqual(na[i], nb[i]) {
			return false
		}
	}
	return true
}

func normalizeCommandList(cmds []types.ApplicationCommandData) []types.ApplicationCommandData {
	out := make([]types.ApplicationCommandData, len(cmds))
	for i, c := range cmds {
		out[i] = normalizeCommand(c)
	}
	slices.SortFunc(out, func(a, b types.ApplicationCommandData) int {
		if d := cmp.Compare(a.Type.ValueOr(types.ApplicationCommandTypeChatInput), b.Type.ValueOr(types.ApplicationCommandTypeChatInput)); d != 0 {
			return d
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out
}

func normalizeCommand(c types.ApplicationCommandData) types.ApplicationCommandData {
	t := c.Type.ValueOr(types.ApplicationCommandTypeChatInput)
	out := types.ApplicationCommandData{
		Type:                     option.Some(t),
		Name:                     c.Name,
		NameLocalizations:        nonEmptyLocaleMap(c.NameLocalizations),
		Description:              c.Description,
		DescriptionLocalizations: nonEmptyLocaleMap(c.DescriptionLocalizations),
		NSFW:                     option.Some(c.NSFW.ValueOr(false)),
	}
	if p, ok := c.DefaultMemberPermissions.Get(); ok {
		out.DefaultMemberPermissions = option.Value(p)
	}
	if len(c.Options) > 0 {
		out.Options = make([]types.ApplicationCommandOptionData, len(c.Options))
		for i, o := range c.Options {
			out.Options[i] = normalizeCommandOption(o)
		}
	}
	if len(c.IntegrationTypes) > 0 {
		out.IntegrationTypes = slices.Clone(c.IntegrationTypes)
		slices.Sort(out.IntegrationTypes)
	}
	if len(c.Contexts) > 0 {
		out.Contexts = slices.Clone(c.Contexts)
		slices.Sort(out.Contexts)
	}
	return out
}

func normalizeCommandOption(o types.ApplicationCommandOptionData) types.ApplicationCommandOptionData {
	out := types.ApplicationCommandOptionData{
		Type:                     o.Type,
		Name:                     o.Name,
		NameLocalizations:        nonEmptyLocaleMap(o.NameLocalizations),
		Description:              o.Description,
		DescriptionLocalizations: nonEmptyLocaleMap(o.DescriptionLocalizations),
		Required:                 option.Some(o.Required.ValueOr(false)),
		MinValue:                 o.MinValue,
		MaxValue:                 o.MaxValue,
		MinLength:                o.MinLength,
		MaxLength:                o.MaxLength,
		Autocomplete:             option.Some(o.Autocomplete.ValueOr(false)),
	}
	if len(o.ChannelTypes) > 0 {
		out.ChannelTypes = slices.Clone(o.ChannelTypes)
		slices.Sort(out.ChannelTypes)
	}
	if len(o.Choices) > 0 {
		out.Choices = make([]types.ApplicationCommandOptionChoice, len(o.Choices))
		for i, ch := range o.Choices {
			out.Choices[i] = types.ApplicationCommandOptionChoice{
				Name:              ch.Name,
				NameLocalizations: nonEmptyLocaleMap(ch.NameLocalizations),
				Value:             normalizeChoiceValue(ch.Value),
			}
		}
	}
	if len(o.Options) > 0 {
		out.Options = make([]types.ApplicationCommandOptionData, len(o.Options))
		for i, sub := range o.Options {
			out.Options[i] = normalizeCommandOption(sub)
		}
	}
	return out
}

func nonEmptyLocaleMap(m map[types.Locale]string) map[types.Locale]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

func normalizeChoiceValue(v any) any {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int8:
		return float64(n)
	case int16:
		return float64(n)
	case int32:
		return float64(n)
	case int64:
		return float64(n)
	case uint:
		return float64(n)
	case uint8:
		return float64(n)
	case uint16:
		return float64(n)
	case uint32:
		return float64(n)
	case uint64:
		return float64(n)
	case float32:
		return float64(n)
	default:
		return v
	}
}

func normalizedCommandEqual(a, b types.ApplicationCommandData) bool {
	if a.Type != b.Type ||
		a.Name != b.Name ||
		a.Description != b.Description ||
		!maps.Equal(a.NameLocalizations, b.NameLocalizations) ||
		!maps.Equal(a.DescriptionLocalizations, b.DescriptionLocalizations) ||
		a.DefaultMemberPermissions != b.DefaultMemberPermissions ||
		a.NSFW != b.NSFW ||
		!slices.Equal(a.IntegrationTypes, b.IntegrationTypes) ||
		!slices.Equal(a.Contexts, b.Contexts) ||
		len(a.Options) != len(b.Options) {
		return false
	}
	for i := range a.Options {
		if !normalizedOptionEqual(a.Options[i], b.Options[i]) {
			return false
		}
	}
	return true
}

func normalizedOptionEqual(a, b types.ApplicationCommandOptionData) bool {
	if a.Type != b.Type ||
		a.Name != b.Name ||
		a.Description != b.Description ||
		!maps.Equal(a.NameLocalizations, b.NameLocalizations) ||
		!maps.Equal(a.DescriptionLocalizations, b.DescriptionLocalizations) ||
		a.Required != b.Required ||
		!slices.Equal(a.ChannelTypes, b.ChannelTypes) ||
		a.MinValue != b.MinValue ||
		a.MaxValue != b.MaxValue ||
		a.MinLength != b.MinLength ||
		a.MaxLength != b.MaxLength ||
		a.Autocomplete != b.Autocomplete ||
		len(a.Choices) != len(b.Choices) ||
		len(a.Options) != len(b.Options) {
		return false
	}
	for i := range a.Choices {
		ca, cb := a.Choices[i], b.Choices[i]
		if ca.Name != cb.Name || !maps.Equal(ca.NameLocalizations, cb.NameLocalizations) || ca.Value != cb.Value {
			return false
		}
	}
	for i := range a.Options {
		if !normalizedOptionEqual(a.Options[i], b.Options[i]) {
			return false
		}
	}
	return true
}

// Autocomplete registers a command-wide autocomplete handler for /command.
func (r *Router) Autocomplete(command string, h HandlerFunc) *Router {
	r.mu.Lock()
	r.autocomplete[command] = h
	r.mu.Unlock()
	return r
}

// AutocompleteOption registers a targeted autocomplete handler when focused option
// is optionName inside /command.
func (r *Router) AutocompleteOption(command, optionName string, h HandlerFunc) *Router {
	r.mu.Lock()
	r.autocompleteOpt[autoOptKey{command: command, option: optionName}] = h
	r.mu.Unlock()
	return r
}

// Component registers a parametric pattern handler matching any component type.
func (r *Router) Component(pattern string, h HandlerFunc) error {
	return r.components.Add(pattern, h)
}

// MustComponent invokes Component and panics on invalid pattern syntax.
func (r *Router) MustComponent(pattern string, h HandlerFunc) *Router {
	r.components.MustAdd(pattern, h)
	return r
}

// Button registers a parametric pattern handler matching Button interactions.
func (r *Router) Button(pattern string, h HandlerFunc) error {
	return r.buttons.Add(pattern, h)
}

// MustButton invokes Button and panics on invalid pattern syntax.
func (r *Router) MustButton(pattern string, h HandlerFunc) *Router {
	r.buttons.MustAdd(pattern, h)
	return r
}

// SelectMenu registers a parametric pattern handler matching any SelectMenu interaction.
func (r *Router) SelectMenu(pattern string, h HandlerFunc) error {
	return r.selects.Add(pattern, h)
}

// MustSelectMenu invokes SelectMenu and panics on invalid pattern syntax.
func (r *Router) MustSelectMenu(pattern string, h HandlerFunc) *Router {
	r.selects.MustAdd(pattern, h)
	return r
}

// Modal registers a parametric pattern handler matching ModalSubmit interactions.
func (r *Router) Modal(pattern string, h HandlerFunc) error {
	return r.modals.Add(pattern, h)
}

// MustModal invokes Modal and panics on invalid pattern syntax.
func (r *Router) MustModal(pattern string, h HandlerFunc) *Router {
	r.modals.MustAdd(pattern, h)
	return r
}

func isSelectComponentType(t types.ComponentType) bool {
	switch t {
	case types.ComponentTypeStringSelect,
		types.ComponentTypeUserSelect,
		types.ComponentTypeRoleSelect,
		types.ComponentTypeMentionableSelect,
		types.ComponentTypeChannelSelect:
		return true
	default:
		return false
	}
}

// Dispatch routes inter to a matching registered handler, returning (true, err) if
// matched or (false, nil) if no route matched so Collectors and AwaitComponent
// can handle ad-hoc interactions.
func (r *Router) Dispatch(ctx context.Context, inter *Interaction) (bool, error) {
	if r == nil || inter == nil || inter.Data.Data == nil {
		return false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var (
		handler HandlerFunc
		params  router.Params
		found   bool
	)

	r.mu.RLock()
	mws := slices.Clone(r.middlewares)
	onError := r.onError

	switch inter.Data.Type {
	case types.InteractionTypeApplicationCommand:
		cmdName := inter.CommandName()
		cmdType := inter.Data.Data.Type.ValueOr(types.ApplicationCommandTypeChatInput)
		switch cmdType {
		case types.ApplicationCommandTypeChatInput:
			opts := inter.Options()
			if grp, hasGrp := opts.SubcommandGroup(); hasGrp {
				if sub, hasSub := opts.Subcommand(); hasSub {
					handler, found = r.subcommandGroups[subGroupKey{
						command:    cmdName,
						group:      grp,
						subcommand: sub,
					}]
				}
			} else if sub, hasSub := opts.Subcommand(); hasSub {
				handler, found = r.subcommands[subKey{
					command:    cmdName,
					subcommand: sub,
				}]
			}
			if !found {
				handler, found = r.slash[cmdName]
			}
		case types.ApplicationCommandTypeUser:
			handler, found = r.userCmds[cmdName]
		case types.ApplicationCommandTypeMessage:
			handler, found = r.msgCmds[cmdName]
		}

	case types.InteractionTypeApplicationCommandAutocomplete:
		cmdName := inter.CommandName()
		if optName, _, _, ok := inter.Options().Focused(); ok {
			handler, found = r.autocompleteOpt[autoOptKey{command: cmdName, option: optName}]
		}
		if !found {
			handler, found = r.autocomplete[cmdName]
		}

	case types.InteractionTypeMessageComponent:
		customID := inter.CustomID()
		compType := inter.Data.Data.ComponentType.ValueOr(0)
		switch {
		case compType == types.ComponentTypeButton:
			handler, params, found = r.buttons.Match(customID)
		case isSelectComponentType(compType):
			handler, params, found = r.selects.Match(customID)
		}
		if !found {
			handler, params, found = r.components.Match(customID)
		}

	case types.InteractionTypeModalSubmit:
		handler, params, found = r.modals.Match(inter.CustomID())
	}
	r.mu.RUnlock()

	if !found || handler == nil {
		return false, nil
	}

	wrapped := handler
	for i := len(mws) - 1; i >= 0; i-- {
		wrapped = mws[i](wrapped)
	}

	ictx := &InteractionContext{
		Interaction: inter,
		ctx:         ctx,
		Params:      params,
	}

	err := wrapped(ictx)
	if err != nil && onError != nil {
		onError(ictx, err)
	}
	return true, err
}
