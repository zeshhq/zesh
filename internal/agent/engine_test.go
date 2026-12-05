package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/zeshhq/zesh/internal/agent"
	"github.com/zeshhq/zesh/internal/agent/provider"
	"github.com/zeshhq/zesh/internal/agent/tool"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/sandbox"
)

func defaultAgentConfig() config.AgentConfig {
	return config.AgentConfig{
		Provider:      "mock",
		Model:         "test-model",
		MaxIterations: 10,
		Timeout:       5 * time.Minute,
	}
}

func TestEngine_BugFixScenario(t *testing.T) {
	sb := sandbox.NewMockSandbox("test")
	if err := sb.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Seed the sandbox with a broken Go file.
	_ = sb.WriteFile(context.Background(), "math.go", []byte(
		"package math\n\nfunc Add(a, b int) int {\n\treturn a - b\n}\n",
	))
	_ = sb.WriteFile(context.Background(), "math_test.go", []byte(
		"package math\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"expected 5\")\n\t}\n}\n",
	))

	// Wire up custom exec to simulate test pass/fail.
	callCount := 0
	sb.SetOnExec(func(ctx context.Context, cmd []string, opts sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		joined := strings.Join(cmd, " ")

		// file_list calls
		if strings.Contains(joined, "find") {
			return &sandbox.ExecResult{
				ExitCode: 0,
				Stdout:   ".\n./math.go\n./math_test.go\n",
			}, nil
		}

		// grep calls
		if strings.Contains(joined, "grep") {
			return &sandbox.ExecResult{
				ExitCode: 0,
				Stdout:   "math.go:4:\treturn a - b\n",
			}, nil
		}

		// test execution
		if strings.Contains(joined, "go test") {
			callCount++
			if callCount == 1 {
				return &sandbox.ExecResult{
					ExitCode: 1,
					Stdout:   "--- FAIL: TestAdd\n\texpected 5\nFAIL\n",
				}, nil
			}
			return &sandbox.ExecResult{
				ExitCode: 0,
				Stdout:   "ok  \tmath\t0.001s\n",
			}, nil
		}

		return &sandbox.ExecResult{ExitCode: 0}, nil
	})

	steps := []provider.MockStep{
		// Turn 1: Agent lists files.
		{
			Content: "Let me start by understanding the project structure.",
			ToolCalls: []provider.ToolCall{{
				ID: "call_1", Name: "file_list",
				Args: json.RawMessage(`{}`),
			}},
		},
		// Turn 2: Agent reads source.
		{
			Content: "I see math.go and math_test.go. Let me read the source.",
			ToolCalls: []provider.ToolCall{{
				ID: "call_2", Name: "file_read",
				Args: json.RawMessage(`{"path":"math.go"}`),
			}},
		},
		// Turn 3: Agent runs tests, sees failure.
		{
			Content: "The Add function uses subtraction instead of addition. Let me verify by running tests.",
			ToolCalls: []provider.ToolCall{{
				ID: "call_3", Name: "bash_exec",
				Args: json.RawMessage(`{"command":"go test ./..."}`),
			}},
		},
		// Turn 4: Agent fixes the bug.
		{
			Content: "Tests fail as expected. Fixing the operator.",
			ToolCalls: []provider.ToolCall{{
				ID: "call_4", Name: "file_edit",
				Args: json.RawMessage(`{"path":"math.go","old_content":"return a - b","new_content":"return a + b"}`),
			}},
		},
		// Turn 5: Agent re-runs tests.
		{
			Content: "Fix applied, verifying.",
			ToolCalls: []provider.ToolCall{{
				ID: "call_5", Name: "bash_exec",
				Args: json.RawMessage(`{"command":"go test ./..."}`),
			}},
		},
		// Turn 6: Agent concludes (no tool calls).
		{Content: "Fixed the bug in math.go: changed `return a - b` to `return a + b`. All tests pass."},
	}

	mock := provider.NewMock(steps)
	reg := tool.NewRegistry()
	engine := agent.NewEngine(mock, reg, defaultAgentConfig())

	var events []agent.Event
	listener := func(e agent.Event) {
		events = append(events, e)
	}

	result := engine.Run(context.Background(), agent.RunRequest{
		TaskID:        "test-task-1",
		Objective:     "Fix the failing test in math_test.go",
		Sandbox:       sb,
		EventListener: listener,
	})

	if result.Status != agent.RunStatusSucceeded {
		t.Fatalf("expected Succeeded, got %s (error: %s)", result.Status, result.Error)
	}
	if result.Iterations != 6 {
		t.Errorf("expected 6 iterations, got %d", result.Iterations)
	}
	if !strings.Contains(result.FinalAnswer, "Fixed the bug") {
		t.Errorf("expected final answer mentioning fix, got: %s", result.FinalAnswer)
	}
	if len(result.Steps) != 6 {
		t.Errorf("expected 6 steps, got %d", len(result.Steps))
	}

	// Verify file was actually edited in sandbox.
	data, err := sb.ReadFile(context.Background(), "math.go")
	if err != nil {
		t.Fatalf("read math.go: %v", err)
	}
	if !strings.Contains(string(data), "return a + b") {
		t.Errorf("expected edited file to contain 'return a + b', got: %s", string(data))
	}

	// Verify events were emitted correctly.
	var thoughtCount, toolCallCount, toolResultCount, completedCount int
	for _, e := range events {
		switch e.Type {
		case agent.EventThought:
			thoughtCount++
		case agent.EventToolCall:
			toolCallCount++
		case agent.EventToolResult:
			toolResultCount++
		case agent.EventCompleted:
			completedCount++
		}
	}
	if thoughtCount < 5 {
		t.Errorf("expected at least 5 thought events, got %d", thoughtCount)
	}
	if toolCallCount != 5 {
		t.Errorf("expected 5 tool_call events, got %d", toolCallCount)
	}
	if toolResultCount != 5 {
		t.Errorf("expected 5 tool_result events, got %d", toolResultCount)
	}
	if completedCount != 1 {
		t.Errorf("expected 1 completed event, got %d", completedCount)
	}
}

func TestEngine_MaxIterationsExceeded(t *testing.T) {
	sb := sandbox.NewMockSandbox("test")
	_ = sb.Start(context.Background())

	sb.SetOnExec(func(ctx context.Context, cmd []string, opts sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		return &sandbox.ExecResult{ExitCode: 0, Stdout: "output\n"}, nil
	})

	// Create an infinite loop: the mock always returns a tool call, never a final answer.
	infiniteStep := provider.MockStep{
		Content: "Still working...",
		ToolCalls: []provider.ToolCall{{
			ID: "loop", Name: "bash_exec",
			Args: json.RawMessage(`{"command":"echo loop"}`),
		}},
	}
	steps := make([]provider.MockStep, 5)
	for i := range steps {
		steps[i] = infiniteStep
	}

	mock := provider.NewMock(steps)
	cfg := defaultAgentConfig()
	cfg.MaxIterations = 3

	engine := agent.NewEngine(mock, tool.NewRegistry(), cfg)

	result := engine.Run(context.Background(), agent.RunRequest{
		TaskID:    "test-loop",
		Objective: "do something forever",
		Sandbox:   sb,
	})

	if result.Status != agent.RunStatusMaxIterationsExceeded {
		t.Errorf("expected MaxIterationsExceeded, got %s", result.Status)
	}
	if result.Iterations != 3 {
		t.Errorf("expected 3 iterations, got %d", result.Iterations)
	}
}

func TestEngine_ContextCancellation(t *testing.T) {
	sb := sandbox.NewMockSandbox("test")
	_ = sb.Start(context.Background())

	mock := provider.NewMock([]provider.MockStep{
		{Content: "final answer"},
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately.

	engine := agent.NewEngine(mock, tool.NewRegistry(), defaultAgentConfig())

	result := engine.Run(ctx, agent.RunRequest{
		TaskID:    "test-cancel",
		Objective: "should be cancelled",
		Sandbox:   sb,
	})

	if result.Status != agent.RunStatusFailed {
		t.Errorf("expected Failed, got %s", result.Status)
	}
	if !strings.Contains(result.Error, "context cancelled") {
		t.Errorf("expected context cancelled error, got: %s", result.Error)
	}
}

func TestEngine_NilSandbox(t *testing.T) {
	mock := provider.NewMock(nil)
	engine := agent.NewEngine(mock, tool.NewRegistry(), defaultAgentConfig())

	result := engine.Run(context.Background(), agent.RunRequest{
		TaskID:    "test-nil-sandbox",
		Objective: "test",
		Sandbox:   nil,
	})

	if result.Status != agent.RunStatusFailed {
		t.Errorf("expected Failed, got %s", result.Status)
	}
}

func TestEngine_ProviderError(t *testing.T) {
	sb := sandbox.NewMockSandbox("test")
	_ = sb.Start(context.Background())

	// Empty mock exhausts immediately, producing an error.
	mock := provider.NewMock(nil)
	engine := agent.NewEngine(mock, tool.NewRegistry(), defaultAgentConfig())

	result := engine.Run(context.Background(), agent.RunRequest{
		TaskID:    "test-provider-error",
		Objective: "test",
		Sandbox:   sb,
	})

	if result.Status != agent.RunStatusFailed {
		t.Errorf("expected Failed, got %s", result.Status)
	}
	if !strings.Contains(result.Error, "provider error") {
		t.Errorf("expected provider error, got: %s", result.Error)
	}
}

func TestEngine_ToolErrorRecovery(t *testing.T) {
	sb := sandbox.NewMockSandbox("test")
	_ = sb.Start(context.Background())

	steps := []provider.MockStep{
		// Turn 1: Agent tries to read a file that doesn't exist.
		{
			Content: "Let me read the file.",
			ToolCalls: []provider.ToolCall{{
				ID: "call_1", Name: "file_read",
				Args: json.RawMessage(`{"path":"nonexistent.go"}`),
			}},
		},
		// Turn 2: Agent recovers, concludes.
		{Content: "The file doesn't exist, so there's nothing to fix."},
	}

	mock := provider.NewMock(steps)
	engine := agent.NewEngine(mock, tool.NewRegistry(), defaultAgentConfig())

	result := engine.Run(context.Background(), agent.RunRequest{
		TaskID:    "test-recovery",
		Objective: "read a missing file",
		Sandbox:   sb,
	})

	if result.Status != agent.RunStatusSucceeded {
		t.Fatalf("expected Succeeded, got %s (error: %s)", result.Status, result.Error)
	}

	// Verify the model received the error observation and could self-correct.
	calls := mock.Calls()
	if len(calls) != 2 {
		t.Fatalf("expected 2 provider calls, got %d", len(calls))
	}

	lastCall := calls[1]
	foundToolError := false
	for _, msg := range lastCall.Messages {
		if msg.ToolResult != nil && msg.ToolResult.IsError {
			foundToolError = true
		}
	}
	if !foundToolError {
		t.Error("expected tool error to be fed back to the model for recovery")
	}
}

func TestEngine_EventListenerNil(t *testing.T) {
	sb := sandbox.NewMockSandbox("test")
	_ = sb.Start(context.Background())

	mock := provider.NewMock([]provider.MockStep{
		{Content: "done"},
	})
	engine := agent.NewEngine(mock, tool.NewRegistry(), defaultAgentConfig())

	// Should not panic with nil listener.
	result := engine.Run(context.Background(), agent.RunRequest{
		TaskID:        "test-nil-listener",
		Objective:     "test",
		Sandbox:       sb,
		EventListener: nil,
	})

	if result.Status != agent.RunStatusSucceeded {
		t.Errorf("expected Succeeded, got %s", result.Status)
	}
}

func TestEngine_RecordsStepTimingsAndToolCalls(t *testing.T) {
	sb := sandbox.NewMockSandbox("test")
	_ = sb.Start(context.Background())

	mock := provider.NewMock([]provider.MockStep{
		{
			Content: "Inspecting and reading.",
			ToolCalls: []provider.ToolCall{
				{ID: "c1", Name: "file_list", Args: json.RawMessage(`{}`)},
				{ID: "c2", Name: "file_read", Args: json.RawMessage(`{"path":"missing.txt"}`)},
			},
		},
		{Content: "Finished."},
	})

	engine := agent.NewEngine(mock, tool.NewRegistry(), defaultAgentConfig())
	result := engine.Run(context.Background(), agent.RunRequest{
		TaskID:    "test-timings",
		Objective: "inspect",
		Sandbox:   sb,
	})

	if result.Status != agent.RunStatusSucceeded {
		t.Fatalf("expected succeeded, got %s", result.Status)
	}
	if len(result.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(result.Steps))
	}

	step1 := result.Steps[0]
	if len(step1.ToolCalls) != 2 {
		t.Fatalf("expected 2 tool calls recorded on step 1, got %d", len(step1.ToolCalls))
	}
	if step1.ToolCalls[0].Name != "file_list" || step1.ToolCalls[1].Name != "file_read" {
		t.Fatalf("unexpected tool call names: %+v", step1.ToolCalls)
	}
	if !step1.ToolCalls[1].IsError {
		t.Errorf("expected second tool call to record IsError=true")
	}
	if step1.Duration < step1.LLMDuration+step1.ToolDuration {
		t.Errorf("expected total step duration >= llm + tool duration, got total=%v llm=%v tool=%v",
			step1.Duration, step1.LLMDuration, step1.ToolDuration)
	}
}

