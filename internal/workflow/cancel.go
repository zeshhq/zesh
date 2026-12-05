package workflow

import (
	"context"
	"sync"

	"github.com/google/uuid"
)

// CancelRegistry tracks active in-process pipeline executions so API cancel requests
// can immediately interrupt running contexts and trigger deferred sandbox teardown.
type CancelRegistry struct {
	mu      sync.Mutex
	cancels map[uuid.UUID]context.CancelFunc
}

// NewCancelRegistry constructs an empty CancelRegistry.
func NewCancelRegistry() *CancelRegistry {
	return &CancelRegistry{
		cancels: make(map[uuid.UUID]context.CancelFunc),
	}
}

// Register binds a cancel function to an active execution ID.
func (r *CancelRegistry) Register(executionID uuid.UUID, cancel context.CancelFunc) {
	if executionID == uuid.Nil || cancel == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancels[executionID] = cancel
}

// Unregister removes the cancel function once an execution exits.
func (r *CancelRegistry) Unregister(executionID uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cancels, executionID)
}

// Cancel triggers cancellation for an active execution if one is currently running.
func (r *CancelRegistry) Cancel(executionID uuid.UUID) bool {
	r.mu.Lock()
	cancel, ok := r.cancels[executionID]
	r.mu.Unlock()
	if !ok {
		return false
	}
	cancel()
	return true
}
