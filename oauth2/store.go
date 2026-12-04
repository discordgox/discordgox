package oauth2

import (
	"container/list"
	"context"
	"sync"
	"time"
)

// DefaultMaxTokenEntries caps MemoryTokenStore by default when <= 0 is passed.
const DefaultMaxTokenEntries = 100_000

// TokenStore persists user OAuth2 tokens keyed by a caller-chosen identifier
// (for example session ID or Discord user ID).
type TokenStore interface {
	Get(ctx context.Context, key string) (Token, bool, error)
	Set(ctx context.Context, key string, tok Token) error
	Delete(ctx context.Context, key string) error
}

type tokenStoreEntry struct {
	key string
	tok Token
}

// MemoryTokenStore is a bounded, concurrency-safe LRU TokenStore that isolates
// stored values via Token.Clone on both read and write.
type MemoryTokenStore struct {
	mu         sync.Mutex
	maxEntries int
	entries    map[string]*list.Element
	order      *list.List // most recently accessed at front, oldest at back
}

// NewMemoryTokenStore constructs a MemoryTokenStore capped at maxEntries
// (defaults to DefaultMaxTokenEntries when <= 0).
func NewMemoryTokenStore(maxEntries int) *MemoryTokenStore {
	if maxEntries <= 0 {
		maxEntries = DefaultMaxTokenEntries
	}
	return &MemoryTokenStore{
		maxEntries: maxEntries,
		entries:    make(map[string]*list.Element),
		order:      list.New(),
	}
}

// Get retrieves and clones the Token stored under key.
func (s *MemoryTokenStore) Get(ctx context.Context, key string) (Token, bool, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return Token{}, false, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		return Token{}, false, nil
	}
	elem, ok := s.entries[key]
	if !ok {
		return Token{}, false, nil
	}
	s.order.MoveToFront(elem)
	ent := elem.Value.(*tokenStoreEntry)
	return ent.tok.Clone(), true, nil
}

// Set stores a cloned copy of tok under key, evicting the oldest entries if over capacity.
func (s *MemoryTokenStore) Set(ctx context.Context, key string, tok Token) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	cloned := tok.Clone()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]*list.Element)
		s.order = list.New()
	}
	if elem, ok := s.entries[key]; ok {
		ent := elem.Value.(*tokenStoreEntry)
		ent.tok = cloned
		s.order.MoveToFront(elem)
	} else {
		elem := s.order.PushFront(&tokenStoreEntry{
			key: key,
			tok: cloned,
		})
		s.entries[key] = elem
	}

	for s.maxEntries > 0 && len(s.entries) > s.maxEntries {
		back := s.order.Back()
		if back == nil {
			break
		}
		ent := back.Value.(*tokenStoreEntry)
		s.order.Remove(back)
		delete(s.entries, ent.key)
	}
	return nil
}

// Delete removes key from the store.
func (s *MemoryTokenStore) Delete(ctx context.Context, key string) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if elem, ok := s.entries[key]; ok {
		s.order.Remove(elem)
		delete(s.entries, key)
	}
	return nil
}

// Len returns the number of tokens currently held in the store.
func (s *MemoryTokenStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

// SweepExpired removes expired tokens that cannot be refreshed (empty RefreshToken),
// returning the count removed.
func (s *MemoryTokenStore) SweepExpired(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for el := s.order.Back(); el != nil; {
		prev := el.Prev()
		ent := el.Value.(*tokenStoreEntry)
		if ent.tok.ExpiredAt(now) && !ent.tok.CanRefresh() {
			s.order.Remove(el)
			delete(s.entries, ent.key)
			removed++
		}
		el = prev
	}
	return removed
}

type refreshCall struct {
	done chan struct{}
	tok  Token
	err  error
}

// SaveToken persists tok under key in the configured TokenStore.
func (c *Client) SaveToken(ctx context.Context, key string, tok Token) error {
	if c == nil || c.clientID == 0 {
		return ErrMissingClientID
	}
	if c.tokenStore == nil {
		return ErrNoTokenStore
	}
	return c.tokenStore.Set(ctx, key, tok)
}

// LoadToken retrieves the token stored under key from the configured TokenStore.
func (c *Client) LoadToken(ctx context.Context, key string) (Token, bool, error) {
	if c == nil || c.clientID == 0 {
		return Token{}, false, ErrMissingClientID
	}
	if c.tokenStore == nil {
		return Token{}, false, ErrNoTokenStore
	}
	return c.tokenStore.Get(ctx, key)
}

// DeleteToken deletes key from the configured TokenStore.
func (c *Client) DeleteToken(ctx context.Context, key string) error {
	if c == nil || c.clientID == 0 {
		return ErrMissingClientID
	}
	if c.tokenStore == nil {
		return ErrNoTokenStore
	}
	return c.tokenStore.Delete(ctx, key)
}

// TokenFor loads the token under key from TokenStore, returning it immediately if still
// valid within skew. Expired refreshable tokens are refreshed once per key via
// single-flight deduplication and persisted back into TokenStore.
func (c *Client) TokenFor(ctx context.Context, key string, skew ...time.Duration) (Token, error) {
	if c == nil || c.clientID == 0 {
		return Token{}, ErrMissingClientID
	}
	if c.tokenStore == nil {
		return Token{}, ErrNoTokenStore
	}
	if key == "" {
		return Token{}, ErrTokenNotFound
	}
	if ctx == nil {
		ctx = context.Background()
	}

	tok, ok, err := c.tokenStore.Get(ctx, key)
	if err != nil {
		return Token{}, err
	}
	if !ok {
		return Token{}, ErrTokenNotFound
	}
	if tok.ValidAt(c.now(), skew...) {
		return tok, nil
	}
	if !tok.CanRefresh() {
		return Token{}, ErrTokenExpired
	}

	c.refreshMu.Lock()
	if call, active := c.inFlight[key]; active {
		c.refreshMu.Unlock()
		select {
		case <-call.done:
			if call.err != nil {
				return Token{}, call.err
			}
			return call.tok.Clone(), nil
		case <-ctx.Done():
			return Token{}, ctx.Err()
		}
	}

	call := &refreshCall{done: make(chan struct{})}
	if c.inFlight == nil {
		c.inFlight = make(map[string]*refreshCall)
	}
	c.inFlight[key] = call
	c.refreshMu.Unlock()

	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	go func() {
		defer cancel()
		defer func() {
			c.refreshMu.Lock()
			delete(c.inFlight, key)
			c.refreshMu.Unlock()
			close(call.done)
		}()

		// Double-check whether the token was deleted, replaced, or already refreshed.
		latest, exists, gerr := c.tokenStore.Get(refreshCtx, key)
		if gerr != nil {
			call.err = gerr
			return
		}
		if !exists {
			call.err = ErrTokenNotFound
			return
		}
		if latest.ValidAt(c.now(), skew...) {
			call.tok = latest.Clone()
			return
		}
		if !latest.CanRefresh() {
			call.err = ErrTokenExpired
			return
		}
		tok = latest

		refreshed, rerr := c.RefreshToken(refreshCtx, tok.RefreshToken)
		if rerr != nil {
			call.err = rerr
			return
		}

		// Re-verify before persisting so a token deleted or replaced while the
		// refresh HTTP call was in flight is not resurrected or clobbered.
		current, stillExists, cerr := c.tokenStore.Get(refreshCtx, key)
		if cerr != nil {
			call.err = cerr
			return
		}
		if !stillExists {
			call.err = ErrTokenNotFound
			return
		}
		if current.ValidAt(c.now(), skew...) {
			call.tok = current.Clone()
			return
		}
		if !current.CanRefresh() || current.RefreshToken != tok.RefreshToken {
			call.err = ErrTokenExpired
			return
		}

		if serr := c.tokenStore.Set(refreshCtx, key, *refreshed); serr != nil {
			call.err = serr
			return
		}
		call.tok = refreshed.Clone()
	}()

	select {
	case <-call.done:
		if call.err != nil {
			return Token{}, call.err
		}
		return call.tok.Clone(), nil
	case <-ctx.Done():
		return Token{}, ctx.Err()
	}
}
