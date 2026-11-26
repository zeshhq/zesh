package agent

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/zeshhq/zesh/internal/agent/provider"
	"github.com/zeshhq/zesh/internal/agent/tool"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/sandbox"
)

// RunStatus indicates the terminal state of an agent execution.
type RunStatus string

const (
	RunStatusSucceeded             RunStatus = "succeeded"
	RunStatusFailed                RunStatus = "failed"
	RunStatusMaxIterationsExceeded RunStatus = "max_iterations_exceeded"
)

// StepRecord captures one complete think→act→observe cycle for post-run analysis.
type StepRecord struct {
	Iteration  int           `json:"iteration"`
	Thought    string        `json:"thought,omitempty"`
	ToolName   string        `json:"tool_name,omitempty"`
	ToolArgs   string        `json:"tool_args,omitempty"`
	ToolOutput string        `json:"tool_output,omitempty"`
	Duration   time.Duration `json:"duration"`
}

// RunRequest defines the inputs for a single agent execution.
type RunRequest struct {
	TaskID        string
	Objective     string
	Sandbox       sandbox.Sandbox
	EventListener EventListener
}

// RunResult contains the terminal outcome of a completed agent run.
type RunResult struct {
	Status      RunStatus     `json:"status"`
	FinalAnswer string        `json:"final_answer,omitempty"`
	Error       string        `json:"error,omitempty"`
	Iterations  int           `json:"iterations"`
	Steps       []StepRecord  `json:"steps"`
	Duration    time.Duration `json:"duration"`
}

// Engine orchestrates the ReAct reasoning loop: think → select tool → execute
// in sandbox → observe → repeat until the objective is resolved or guardrails
// terminate execution.
type Engine struct {
	provider provider.LLMProvider
	tools    *tool.Registry
	cfg      config.AgentConfig
}

// NewEngine creates an Engine with its required dependencies. The provider and
// tool registry are mandatory; passing nil for either panics immediately.
func NewEngine(p provider.LLMProvider, tools *tool.Registry, cfg config.AgentConfig) *Engine {
	if p == nil {
		panic("agent: llm provider cannot be nil")
	}
	if tools == nil {
		panic("agent: tool registry cannot be nil")
	}
	return &Engine{
		provider: p,
		tools:    tools,
		cfg:      cfg,
	}
}

// Run executes the full ReAct loop for the given objective, returning once
// the model concludes, guardrails trigger, or the context is cancelled.
func (e *Engine) Run(ctx context.Context, req RunRequest) *RunResult {
	start := time.Now()

	if req.Sandbox == nil {
		return &RunResult{
			Status:   RunStatusFailed,
			Error:    "sandbox cannot be nil",
			Duration: time.Since(start),
		}
	}

	maxIter := e.cfg.MaxIterations
	if maxIter <= 0 {
		maxIter = 25
	}

	history := []provider.Message{
		FormatSystemPrompt(e.tools),
		{Role: provider.RoleUser, Content: req.Objective},
	}
	toolDefs := FormatToolDefinitions(e.tools)

	var steps []StepRecord

	for i := 1; i <= maxIter; i++ {
		if err := ctx.Err(); err != nil {
			return &RunResult{
				Status:     RunStatusFailed,
				Error:      fmt.Sprintf("context cancelled: %s", err),
				Iterations: i - 1,
				Steps:      steps,
				Duration:   time.Since(start),
			}
		}

		iterStart := time.Now()

		slog.Debug("agent iteration",
			"task_id", req.TaskID,
			"iteration", i,
			"history_len", len(history),
		)

		resp, err := e.provider.Generate(ctx, provider.GenerateRequest{
			Messages: history,
			Tools:    toolDefs,
			Model:    e.cfg.Model,
		})
		if err != nil {
			e.emit(req.EventListener, Event{
				Type:      EventFailed,
				Iteration: i,
				Timestamp: time.Now(),
				Error:     err.Error(),
			})
			return &RunResult{
				Status:     RunStatusFailed,
				Error:      fmt.Sprintf("provider error at iteration %d: %s", i, err),
				Iterations: i,
				Steps:      steps,
				Duration:   time.Since(start),
			}
		}

		step := StepRecord{Iteration: i}

		if resp.Content != "" {
			step.Thought = resp.Content
			e.emit(req.EventListener, Event{
				Type:      EventThought,
				Iteration: i,
				Timestamp: time.Now(),
				Thought:   resp.Content,
			})
		}

		// No tool calls means the model has concluded its task.
		if len(resp.ToolCalls) == 0 {
			step.Duration = time.Since(iterStart)
			steps = append(steps, step)

			e.emit(req.EventListener, Event{
				Type:        EventCompleted,
				Iteration:   i,
				Timestamp:   time.Now(),
				FinalAnswer: resp.Content,
			})

			return &RunResult{
				Status:      RunStatusSucceeded,
				FinalAnswer: resp.Content,
				Iterations:  i,
				Steps:       steps,
				Duration:    time.Since(start),
			}
		}

		// Append the assistant message with tool calls to history.
		assistantMsg := provider.Message{
			Role:      provider.RoleAssistant,
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		}
		history = append(history, assistantMsg)

		// Execute each tool call and feed results back.
		for _, tc := range resp.ToolCalls {
			step.ToolName = tc.Name
			step.ToolArgs = string(tc.Args)

			e.emit(req.EventListener, Event{
				Type:      EventToolCall,
				Iteration: i,
				Timestamp: time.Now(),
				ToolName:  tc.Name,
				ToolArgs:  string(tc.Args),
			})

			result := e.tools.Execute(ctx, req.Sandbox, tc.Name, tc.Args)

			step.ToolOutput = result.Output

			e.emit(req.EventListener, Event{
				Type:        EventToolResult,
				Iteration:   i,
				Timestamp:   time.Now(),
				ToolName:    tc.Name,
				ToolOutput:  result.Output,
				ToolIsError: result.IsError,
			})

			history = append(history, provider.Message{
				Role: provider.RoleTool,
				ToolResult: &provider.ToolResult{
					CallID:  tc.ID,
					Content: result.Output,
					IsError: result.IsError,
				},
			})
		}

		step.Duration = time.Since(iterStart)
		steps = append(steps, step)
	}

	e.emit(req.EventListener, Event{
		Type:      EventFailed,
		Iteration: maxIter,
		Timestamp: time.Now(),
		Error:     "max iterations exceeded",
	})

	return &RunResult{
		Status:     RunStatusMaxIterationsExceeded,
		Iterations: maxIter,
		Steps:      steps,
		Duration:   time.Since(start),
	}
}

func (e *Engine) emit(listener EventListener, event Event) {
	if listener == nil {
		return
	}
	listener(event)
}
