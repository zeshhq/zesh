package provider_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/zeshhq/zesh/internal/agent/provider"
)

func TestMockProvider_ReplaySequence(t *testing.T) {
	steps := []provider.MockStep{
		{
			Content: "Let me check the files.",
			ToolCalls: []provider.ToolCall{
				{ID: "call_1", Name: "file_list", Args: json.RawMessage(`{}`)},
			},
		},
		{
			Content: "Found the source, reading it.",
			ToolCalls: []provider.ToolCall{
				{ID: "call_2", Name: "file_read", Args: json.RawMessage(`{"path":"main.go"}`)},
			},
		},
		{Content: "The issue is resolved. Tests pass."},
	}

	mock := provider.NewMock(steps)
	ctx := context.Background()

	if mock.Name() != "mock" {
		t.Errorf("expected name 'mock', got %q", mock.Name())
	}

	resp1, err := mock.Generate(ctx, provider.GenerateRequest{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "Fix the bug"}},
	})
	if err != nil {
		t.Fatalf("step 1 error: %v", err)
	}
	if resp1.Content != "Let me check the files." {
		t.Errorf("step 1 content: %q", resp1.Content)
	}
	if len(resp1.ToolCalls) != 1 || resp1.ToolCalls[0].Name != "file_list" {
		t.Errorf("step 1 tool calls: %+v", resp1.ToolCalls)
	}

	resp2, err := mock.Generate(ctx, provider.GenerateRequest{})
	if err != nil {
		t.Fatalf("step 2 error: %v", err)
	}
	if len(resp2.ToolCalls) != 1 || resp2.ToolCalls[0].Name != "file_read" {
		t.Errorf("step 2 tool calls: %+v", resp2.ToolCalls)
	}

	resp3, err := mock.Generate(ctx, provider.GenerateRequest{})
	if err != nil {
		t.Fatalf("step 3 error: %v", err)
	}
	if len(resp3.ToolCalls) != 0 {
		t.Errorf("step 3 should have no tool calls, got: %+v", resp3.ToolCalls)
	}
	if resp3.Content != "The issue is resolved. Tests pass." {
		t.Errorf("step 3 content: %q", resp3.Content)
	}
}

func TestMockProvider_ExhaustedSteps(t *testing.T) {
	mock := provider.NewMock([]provider.MockStep{
		{Content: "one"},
	})

	_, err := mock.Generate(context.Background(), provider.GenerateRequest{})
	if err != nil {
		t.Fatalf("step 1 error: %v", err)
	}

	_, err = mock.Generate(context.Background(), provider.GenerateRequest{})
	if err == nil {
		t.Error("expected error when steps exhausted")
	}
}

func TestMockProvider_CallsTracking(t *testing.T) {
	mock := provider.NewMock([]provider.MockStep{
		{Content: "response"},
	})

	req := provider.GenerateRequest{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "test"}},
	}
	_, _ = mock.Generate(context.Background(), req)

	calls := mock.Calls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if len(calls[0].Messages) != 1 || calls[0].Messages[0].Content != "test" {
		t.Errorf("call content mismatch: %+v", calls[0])
	}
}

func TestMockProvider_Remaining(t *testing.T) {
	mock := provider.NewMock([]provider.MockStep{
		{Content: "one"},
		{Content: "two"},
	})

	if mock.Remaining() != 2 {
		t.Errorf("expected 2 remaining, got %d", mock.Remaining())
	}

	_, _ = mock.Generate(context.Background(), provider.GenerateRequest{})
	if mock.Remaining() != 1 {
		t.Errorf("expected 1 remaining, got %d", mock.Remaining())
	}
}

