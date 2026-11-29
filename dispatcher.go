package discord

import (
	"log/slog"
	"sync"
)

// OrderedChannelOverflow controls what Submit does when a channel worker's bounded queue is full.
type OrderedChannelOverflow uint8

const (
	// OrderedOverflowAsync falls back to dispatching the event in an asynchronous goroutine
	// with a warning log so slow listeners in one channel never stall the Gateway read loop.
	OrderedOverflowAsync OrderedChannelOverflow = iota
	// OrderedOverflowDrop drops the queued callback when the worker buffer is full and logs a warning.
	OrderedOverflowDrop
	// OrderedOverflowBlock waits until queue capacity frees up or shutdown begins (strict FIFO, may apply backpressure).
	OrderedOverflowBlock
)

type channelEventPool struct {
	mu        sync.RWMutex
	closed    bool
	queues    []chan func()
	overflow  OrderedChannelOverflow
	logger    *slog.Logger
	stopCh    chan struct{}
	wg        sync.WaitGroup
	closeOnce sync.Once
}

func newChannelEventPool(workers, queueSize int, overflow OrderedChannelOverflow, logger *slog.Logger) *channelEventPool {
	if workers <= 0 {
		return nil
	}
	if queueSize <= 0 {
		queueSize = 256
	}
	p := &channelEventPool{
		queues:   make([]chan func(), workers),
		overflow: overflow,
		logger:   logger,
		stopCh:   make(chan struct{}),
	}
	for i := range workers {
		q := make(chan func(), queueSize)
		p.queues[i] = q
		p.wg.Add(1)
		go func(ch <-chan func()) {
			defer p.wg.Done()
			for {
				select {
				case fn := <-ch:
					if fn != nil {
						fn()
					}
				case <-p.stopCh:
					// Drain already queued events so FIFO callbacks finish before exit.
					for {
						select {
						case fn := <-ch:
							if fn != nil {
								fn()
							}
						default:
							return
						}
					}
				}
			}
		}(q)
	}
	return p
}

// Submit enqueues fn to the deterministic worker owning channelID using the configured
// overflow policy (OrderedOverflowAsync by default so slow callbacks never stall Gateway).
func (p *channelEventPool) Submit(channelID Snowflake, fn func()) {
	if p == nil || fn == nil {
		return
	}
	p.mu.RLock()
	if p.closed {
		p.mu.RUnlock()
		return
	}
	idx := int(uint64(channelID) % uint64(len(p.queues)))
	switch p.overflow {
	case OrderedOverflowDrop:
		select {
		case p.queues[idx] <- fn:
		default:
			if p.logger != nil {
				p.logger.Warn("ordered channel event queue full, dropping event", "channel_id", channelID)
			}
		}
		p.mu.RUnlock()
	case OrderedOverflowBlock:
		q := p.queues[idx]
		p.mu.RUnlock()
		select {
		case q <- fn:
		case <-p.stopCh:
		}
	default: // OrderedOverflowAsync
		select {
		case p.queues[idx] <- fn:
			p.mu.RUnlock()
		default:
			if p.logger != nil {
				p.logger.Warn("ordered channel event queue full, spilling to async goroutine", "channel_id", channelID)
			}
			p.wg.Add(1)
			p.mu.RUnlock()
			go func() {
				defer p.wg.Done()
				fn()
			}()
		}
	}
}

// Close stops accepting new tasks, lets workers drain queued tasks, and waits for exit.
func (p *channelEventPool) Close() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		close(p.stopCh)
		p.mu.Unlock()
		p.wg.Wait()
	})
}

// orderedChannelKey returns the channel ID for channel-scoped events so listeners execute
// in strict FIFO Gateway order when WithOrderedChannelEvents is enabled.
// *Interaction is deliberately excluded so handlers calling AwaitComponent never deadlock
// the worker queue for the same channel.
func orderedChannelKey(ev any) (Snowflake, bool) {
	switch e := ev.(type) {
	case *MessageCreateEvent:
		return e.ChannelID(), true
	case *MessageUpdateEvent:
		if e.After != nil {
			return e.After.ChannelID(), true
		}
		if e.Before != nil {
			return e.Before.ChannelID(), true
		}
	case *MessageDeleteEvent:
		return e.ChannelID, true
	case *MessageDeleteBulkEvent:
		return e.ChannelID, true
	case *ReactionAddEvent:
		return e.ChannelID, true
	case *ReactionRemoveEvent:
		return e.ChannelID, true
	case *ReactionRemoveAllEvent:
		return e.ChannelID, true
	case *ReactionRemoveEmojiEvent:
		return e.ChannelID, true
	case *PollVoteAddEvent:
		return e.ChannelID, true
	case *PollVoteRemoveEvent:
		return e.ChannelID, true
	case *ChannelCreateEvent:
		return e.ID(), true
	case *ChannelUpdateEvent:
		if e.After != nil {
			return e.After.ID(), true
		}
	case *ChannelDeleteEvent:
		return e.ID(), true
	case *ChannelPinsUpdateEvent:
		return e.ChannelID, true
	case *TypingStartEvent:
		return e.ChannelID, true
	}
	return 0, false
}
