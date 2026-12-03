package oauth2

import (
	"container/list"
	"context"
	"sync"
	"time"
)

const (
	// DefaultStateTTL is the default lifetime for stored OAuth2 CSRF state entries.
	DefaultStateTTL = 10 * time.Minute
	// DefaultMaxStateEntries caps the default in-memory StateStore against state flooding.
	DefaultMaxStateEntries = 50_000
)

// AuthState stores metadata bound to an in-flight OAuth2 authorization request.
type AuthState struct {
	RedirectURI  string
	CodeVerifier string
	Extra        string
	CreatedAt    time.Time
}

// StateStore saves and atomically consumes one-time OAuth2 state entries for CSRF
// validation and PKCE code_verifier lookup.
type StateStore interface {
	Save(ctx context.Context, state string, data AuthState, ttl time.Duration) error
	Consume(ctx context.Context, state string) (AuthState, bool, error)
}

type stateEntry struct {
	state     string
	data      AuthState
	expiresAt time.Time
}

// MemoryStateStore is a concurrency-safe, TTL-expiring, bounded in-memory StateStore.
type MemoryStateStore struct {
	mu         sync.Mutex
	maxEntries int
	now        func() time.Time
	entries    map[string]*list.Element
	order      *list.List // newest at front, oldest at back
}

// NewMemoryStateStore constructs a MemoryStateStore capped at maxEntries
// (defaults to DefaultMaxStateEntries when <= 0).
func NewMemoryStateStore(maxEntries int) *MemoryStateStore {
	if maxEntries <= 0 {
		maxEntries = DefaultMaxStateEntries
	}
	return &MemoryStateStore{
		maxEntries: maxEntries,
		now:        time.Now,
		entries:    make(map[string]*list.Element),
		order:      list.New(),
	}
}

func (s *MemoryStateStore) nowFn() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Save stores data under state for ttl, pruning expired entries and evicting oldest
// entries when capacity exceeds maxEntries.
func (s *MemoryStateStore) Save(ctx context.Context, state string, data AuthState, ttl time.Duration) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if state == "" {
		return ErrStateMismatch
	}
	if ttl <= 0 {
		ttl = DefaultStateTTL
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.entries == nil {
		s.entries = make(map[string]*list.Element)
		s.order = list.New()
	}
	now := s.nowFn()
	if data.CreatedAt.IsZero() {
		data.CreatedAt = now
	}
	exp := now.Add(ttl)

	if elem, ok := s.entries[state]; ok {
		ent := elem.Value.(*stateEntry)
		ent.data = data
		ent.expiresAt = exp
		s.order.MoveToFront(elem)
	} else {
		elem := s.order.PushFront(&stateEntry{
			state:     state,
			data:      data,
			expiresAt: exp,
		})
		s.entries[state] = elem
	}

	for back := s.order.Back(); back != nil; back = s.order.Back() {
		ent := back.Value.(*stateEntry)
		if now.Before(ent.expiresAt) {
			break
		}
		s.order.Remove(back)
		delete(s.entries, ent.state)
	}

	if s.maxEntries > 0 && len(s.entries) > s.maxEntries {
		// Sweep any remaining expired entries with shorter TTLs before evicting live ones.
		for el := s.order.Back(); el != nil; {
			prev := el.Prev()
			ent := el.Value.(*stateEntry)
			if !now.Before(ent.expiresAt) {
				s.order.Remove(el)
				delete(s.entries, ent.state)
			}
			el = prev
		}
		for len(s.entries) > s.maxEntries {
			back := s.order.Back()
			if back == nil {
				break
			}
			ent := back.Value.(*stateEntry)
			s.order.Remove(back)
			delete(s.entries, ent.state)
		}
	}
	return nil
}

// Consume atomically retrieves and deletes state, returning ok == false if absent or expired.
func (s *MemoryStateStore) Consume(ctx context.Context, state string) (AuthState, bool, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return AuthState{}, false, err
		}
	}
	if state == "" {
		return AuthState{}, false, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.entries == nil {
		return AuthState{}, false, nil
	}
	elem, ok := s.entries[state]
	if !ok {
		return AuthState{}, false, nil
	}
	ent := elem.Value.(*stateEntry)
	s.order.Remove(elem)
	delete(s.entries, state)

	if !s.nowFn().Before(ent.expiresAt) {
		return AuthState{}, false, nil
	}
	return ent.data, true, nil
}
