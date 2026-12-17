package sse

import (
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const (
	defaultSubscriberBuffer = 64
	maxHistoryPerExecution  = 250
	maxTrackedExecutions    = 64
)

// Event represents a real-time execution event distributed to SSE subscribers.
type Event struct {
	ID          string    `json:"id,omitempty"`
	ExecutionID uuid.UUID `json:"execution_id"`
	Type        string    `json:"type"`
	StepID      string    `json:"step_id,omitempty"`
	Status      string    `json:"status,omitempty"`
	Timestamp   time.Time `json:"timestamp"`
	Data        any       `json:"data,omitempty"`
}

type subscriber struct {
	id     uint64
	ch     chan Event
	closed bool
}

// Broker provides thread-safe, non-blocking in-memory pub/sub for execution events
// along with a bounded replay buffer so late-joining clients do not miss agent activity.
type Broker struct {
	mu           sync.RWMutex
	subs         map[uuid.UUID]map[uint64]*subscriber
	history      map[uuid.UUID][]Event
	historyOrder []uuid.UUID
	nextID       uint64
	seq          atomic.Uint64
	closed       bool
}

// NewBroker creates a ready-to-use SSE event broker.
func NewBroker() *Broker {
	return &Broker{
		subs:    make(map[uuid.UUID]map[uint64]*subscriber),
		history: make(map[uuid.UUID][]Event),
	}
}

// Subscribe registers a listener for events matching executionID and returns a
// receive-only channel along with an idempotent cleanup function.
func (b *Broker) Subscribe(executionID uuid.UUID) (<-chan Event, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed || executionID == uuid.Nil {
		ch := make(chan Event)
		close(ch)
		return ch, func() {}
	}

	b.nextID++
	sub := &subscriber{
		id: b.nextID,
		ch: make(chan Event, defaultSubscriberBuffer),
	}

	execSubs, ok := b.subs[executionID]
	if !ok {
		execSubs = make(map[uint64]*subscriber)
		b.subs[executionID] = execSubs
	}
	execSubs[sub.id] = sub

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()

			if execSubs, exists := b.subs[executionID]; exists {
				if s, found := execSubs[sub.id]; found {
					delete(execSubs, sub.id)
					if !s.closed {
						s.closed = true
						close(s.ch)
					}
				}
				if len(execSubs) == 0 {
					delete(b.subs, executionID)
				}
			}
		})
	}

	return sub.ch, unsubscribe
}

// Publish broadcasts an event to all active subscribers for event.ExecutionID.
// Slow subscribers with full buffers drop the event rather than blocking callers.
func (b *Broker) Publish(event Event) {
	if event.ExecutionID == uuid.Nil {
		return
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	if event.ID == "" {
		event.ID = strconv.FormatUint(b.seq.Add(1), 10)
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}

	if _, exists := b.history[event.ExecutionID]; !exists {
		if len(b.historyOrder) >= maxTrackedExecutions {
			evict := b.historyOrder[0]
			b.historyOrder = b.historyOrder[1:]
			delete(b.history, evict)
		}
		b.historyOrder = append(b.historyOrder, event.ExecutionID)
	}
	buf := append(b.history[event.ExecutionID], event)
	if len(buf) > maxHistoryPerExecution {
		buf = buf[len(buf)-maxHistoryPerExecution:]
	}
	b.history[event.ExecutionID] = buf

	execSubs := b.subs[event.ExecutionID]
	for _, sub := range execSubs {
		if sub.closed {
			continue
		}
		select {
		case sub.ch <- event:
		default:
			slog.Debug("sse subscriber buffer full, dropping event",
				"execution_id", event.ExecutionID,
				"subscriber_id", sub.id,
				"event_type", event.Type,
			)
		}
	}
}

// History returns a snapshot of buffered events for an execution in emission order.
func (b *Broker) History(executionID uuid.UUID) []Event {
	b.mu.RLock()
	defer b.mu.RUnlock()

	buf := b.history[executionID]
	if len(buf) == 0 {
		return nil
	}
	out := make([]Event, len(buf))
	copy(out, buf)
	return out
}

// SubscriberCount returns the number of active subscribers for an execution.
func (b *Broker) SubscriberCount(executionID uuid.UUID) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs[executionID])
}

// Close terminates all active subscriptions and prevents future deliveries.
func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}
	b.closed = true

	for execID, execSubs := range b.subs {
		for subID, sub := range execSubs {
			if !sub.closed {
				sub.closed = true
				close(sub.ch)
			}
			delete(execSubs, subID)
		}
		delete(b.subs, execID)
	}
}
