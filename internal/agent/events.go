package agent

import "time"

// EventType identifies categories of events emitted during agent execution.
type EventType string

const (
	EventThought    EventType = "agent.thought"
	EventToolCall   EventType = "agent.tool_call"
	EventToolResult EventType = "agent.tool_result"
	EventCompleted  EventType = "agent.completed"
	EventFailed     EventType = "agent.failed"
)

// Event represents a single observable moment during the agent's reasoning loop.
type Event struct {
	Type      EventType `json:"type"`
	Iteration int       `json:"iteration"`
	Timestamp time.Time `json:"timestamp"`

	// Populated for EventThought.
	Thought string `json:"thought,omitempty"`

	// Populated for EventToolCall.
	ToolName string `json:"tool_name,omitempty"`
	ToolArgs string `json:"tool_args,omitempty"`

	// Populated for EventToolResult.
	ToolOutput  string `json:"tool_output,omitempty"`
	ToolIsError bool   `json:"tool_is_error,omitempty"`

	// Populated for EventCompleted / EventFailed.
	FinalAnswer string `json:"final_answer,omitempty"`
	Error       string `json:"error,omitempty"`
}

// EventListener receives events emitted during agent execution. Implementations
// must be safe for concurrent use; the engine calls the listener synchronously
// within the loop, so blocking will stall the agent.
type EventListener func(Event)

