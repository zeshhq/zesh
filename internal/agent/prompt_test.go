package agent_test

import (
	"strings"
	"testing"

	"github.com/zeshhq/zesh/internal/agent"
	"github.com/zeshhq/zesh/internal/agent/provider"
	"github.com/zeshhq/zesh/internal/agent/tool"
)

func TestFormatSystemPrompt_ContainsRulesAndTools(t *testing.T) {
	reg := tool.NewRegistry()
	msg := agent.FormatSystemPrompt(reg)

	if msg.Role != provider.RoleSystem {
		t.Errorf("expected role system, got %s", msg.Role)
	}

	requiredSubstrings := []string{
		"You are Zesh",
		"file_read",
		"file_edit",
		"bash_exec",
		"file_list",
		"search_code",
	}

	for _, sub := range requiredSubstrings {
		if !strings.Contains(msg.Content, sub) {
			t.Errorf("expected system prompt to contain %q, but did not find it", sub)
		}
	}
}

func TestFormatToolDefinitions_MapsAllTools(t *testing.T) {
	reg := tool.NewRegistry()
	defs := agent.FormatToolDefinitions(reg)

	if len(defs) != 5 {
		t.Fatalf("expected 5 tool definitions, got %d", len(defs))
	}

	found := make(map[string]bool)
	for _, d := range defs {
		found[d.Name] = true
		if d.Description == "" {
			t.Errorf("tool %s has empty description", d.Name)
		}
		if d.Parameters == nil {
			t.Errorf("tool %s has nil parameters", d.Name)
		}
	}

	for _, name := range []string{"bash_exec", "file_read", "file_edit", "file_list", "search_code"} {
		if !found[name] {
			t.Errorf("missing tool definition for %s", name)
		}
	}
}

