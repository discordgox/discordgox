package gateway

import (
	"context"
	"sync"
)

// SessionInfo stores the state required by a shard to RESUME an interrupted Gateway session.
type SessionInfo struct {
	SessionID  string
	Sequence   int64
	ResumeURL  string
	ShardID    int
	ShardCount int
}

// SessionStore persists Gateway session resume metadata across reconnects or process restarts
// (e.g. an in-memory default or an external Redis-backed store).
type SessionStore interface {
	Load(ctx context.Context, shardID int) (*SessionInfo, error)
	Save(ctx context.Context, info SessionInfo) error
	Delete(ctx context.Context, shardID int) error
}

// MemorySessionStore is a thread-safe in-memory implementation of SessionStore.
type MemorySessionStore struct {
	mu       sync.RWMutex
	sessions map[int]SessionInfo
}

// NewMemorySessionStore constructs an empty MemorySessionStore.
func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{
		sessions: make(map[int]SessionInfo),
	}
}

// Load returns the stored SessionInfo for shardID, or (nil, nil) if none exists.
func (m *MemorySessionStore) Load(_ context.Context, shardID int) (*SessionInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	info, ok := m.sessions[shardID]
	if !ok {
		return nil, nil
	}
	cp := info
	return &cp, nil
}

// Save stores info under info.ShardID in memory.
func (m *MemorySessionStore) Save(_ context.Context, info SessionInfo) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[info.ShardID] = info
	return nil
}

// Delete removes any stored SessionInfo for shardID.
func (m *MemorySessionStore) Delete(_ context.Context, shardID int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, shardID)
	return nil
}
