package provider

import (
	"context"
	"errors"
	"sync"
)

// MockStep defines a scripted response for the mock provider. Each step
// represents exactly one model turn in a deterministic replay sequence.
type MockStep struct {
	Content   string
	ToolCalls []ToolCall
}

// MockProvider replays a fixed sequence of MockStep responses, enabling
// offline, deterministic integration tests without LLM API access.
type MockProvider struct {
	mu    sync.Mutex
	steps []MockStep
	index int
	calls []GenerateRequest
}

// NewMock creates a MockProvider that replays the given steps in order.
func NewMock(steps []MockStep) *MockProvider {
	return &MockProvider{steps: steps}
}

func (m *MockProvider) Name() string { return "mock" }

func (m *MockProvider) Generate(ctx context.Context, req GenerateRequest) (*GenerateResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.calls = append(m.calls, req)

	if m.index >= len(m.steps) {
		return nil, errors.New("mock provider: no more scripted steps remaining")
	}

	step := m.steps[m.index]
	m.index++

	return &GenerateResponse{
		Content:   step.Content,
		ToolCalls: step.ToolCalls,
	}, nil
}

// Calls returns every GenerateRequest received by the mock provider, in order.
func (m *MockProvider) Calls() []GenerateRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]GenerateRequest, len(m.calls))
	copy(result, m.calls)
	return result
}

// Remaining returns how many scripted steps have not yet been consumed.
func (m *MockProvider) Remaining() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.steps) - m.index
}

