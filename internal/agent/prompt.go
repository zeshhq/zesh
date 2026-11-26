package agent

import (
	"fmt"
	"strings"

	"github.com/zeshhq/zesh/internal/agent/provider"
	"github.com/zeshhq/zesh/internal/agent/tool"
)

const systemPromptTemplate = `You are Zesh, an autonomous software engineering agent. You work inside an isolated sandbox container to investigate and resolve engineering tasks.

## Rules
- You MUST use the provided tools to interact with the codebase. Do not guess file contents.
- Always start by understanding the project structure using file_list and search_code.
- Read relevant files before making edits.
- After editing, verify your changes by running tests or the appropriate build command using bash_exec.
- When you have completed the objective and verified it, provide your final answer as a plain text response without any tool calls.
- If you cannot complete the objective, explain what you tried and why it failed.
- Be precise with file edits — include enough context in old_content to make a unique match.

## Available Tools
%s`

// FormatSystemPrompt builds the system prompt with tool descriptions injected.
func FormatSystemPrompt(registry *tool.Registry) provider.Message {
	defs := registry.Definitions()

	var b strings.Builder
	for _, d := range defs {
		fmt.Fprintf(&b, "\n### %s\n%s\n", d.Name, d.Description)
	}

	return provider.Message{
		Role:    provider.RoleSystem,
		Content: fmt.Sprintf(systemPromptTemplate, b.String()),
	}
}

// FormatToolDefinitions converts the tool registry into provider-compatible definitions.
func FormatToolDefinitions(registry *tool.Registry) []provider.ToolDefinition {
	defs := registry.Definitions()
	result := make([]provider.ToolDefinition, len(defs))
	for i, d := range defs {
		result[i] = provider.ToolDefinition{
			Name:        d.Name,
			Description: d.Description,
			Parameters:  d.Parameters,
		}
	}
	return result
}

