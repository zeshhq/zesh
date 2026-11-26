package tool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zeshhq/zesh/internal/sandbox"
)

// Result carries the output of a tool execution back into the agent loop.
type Result struct {
	Output  string `json:"output"`
	IsError bool   `json:"is_error,omitempty"`
}

// Tool describes a single capability the agent can invoke inside a sandbox.
type Tool interface {
	Name() string
	Description() string
	Parameters() map[string]any
	Execute(ctx context.Context, sb sandbox.Sandbox, args json.RawMessage) (*Result, error)
}

// Registry holds all registered tools and dispatches execution by name.
type Registry struct {
	tools map[string]Tool
}

// NewRegistry creates a registry pre-loaded with the standard tool set.
func NewRegistry() *Registry {
	r := &Registry{tools: make(map[string]Tool)}
	r.Register(&BashExec{})
	r.Register(&FileRead{})
	r.Register(&FileEdit{})
	r.Register(&FileList{})
	r.Register(&SearchCode{})
	return r
}

// Register adds a tool to the registry, panicking on duplicate names.
func (r *Registry) Register(t Tool) {
	if _, exists := r.tools[t.Name()]; exists {
		panic(fmt.Sprintf("tool: duplicate registration for %q", t.Name()))
	}
	r.tools[t.Name()] = t
}

// Execute dispatches a tool call by name, returning an error Result if
// the tool panics or the name is unrecognized.
func (r *Registry) Execute(ctx context.Context, sb sandbox.Sandbox, name string, args json.RawMessage) *Result {
	t, ok := r.tools[name]
	if !ok {
		return &Result{
			Output:  fmt.Sprintf("unknown tool %q", name),
			IsError: true,
		}
	}

	result, err := t.Execute(ctx, sb, args)
	if err != nil {
		return &Result{
			Output:  fmt.Sprintf("tool %q error: %s", name, err),
			IsError: true,
		}
	}

	return result
}

// Definitions returns the ToolDefinition list for all registered tools,
// formatted for inclusion in LLM provider requests.
func (r *Registry) Definitions() []ToolDef {
	defs := make([]ToolDef, 0, len(r.tools))
	for _, t := range r.tools {
		defs = append(defs, ToolDef{
			Name:        t.Name(),
			Description: t.Description(),
			Parameters:  t.Parameters(),
		})
	}
	return defs
}

// ToolDef is a serializable tool definition for the provider layer.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

