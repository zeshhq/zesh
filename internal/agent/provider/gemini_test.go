package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zeshhq/zesh/internal/agent/provider"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newTestHTTPClient(fn roundTripFunc) *http.Client {
	return &http.Client{
		Transport: fn,
	}
}

func TestGeminiProvider_TextResponse(t *testing.T) {
	mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if !strings.Contains(r.URL.Path, "/models/gemini-3.8-flash:generateContent") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("key") != "test-api-key" {
			t.Errorf("unexpected key: %s", r.URL.Query().Get("key"))
		}

		body := `{
			"candidates": [
				{
					"content": {
						"role": "model",
						"parts": [
							{"text": "Hello, I am ready to inspect the repository."}
						]
					}
				}
			]
		}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})

	p := provider.NewGemini("test-api-key", "gemini-3.8-flash", provider.WithHTTPClient(mockClient))
	resp, err := p.Generate(context.Background(), provider.GenerateRequest{
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: "Hello"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resp.Content != "Hello, I am ready to inspect the repository." {
		t.Errorf("unexpected content: %q", resp.Content)
	}
	if len(resp.ToolCalls) != 0 {
		t.Errorf("expected 0 tool calls, got %d", len(resp.ToolCalls))
	}
}

func TestGeminiProvider_FunctionCallResponse(t *testing.T) {
	mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
		body := `{
			"candidates": [
				{
					"content": {
						"role": "model",
						"parts": [
							{"text": "I will read main.go"},
							{
								"functionCall": {
									"name": "file_read",
									"args": {
										"path": "main.go"
									}
								}
							}
						]
					}
				}
			]
		}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})

	p := provider.NewGemini("test-api-key", "gemini-3.8-flash", provider.WithHTTPClient(mockClient))
	resp, err := p.Generate(context.Background(), provider.GenerateRequest{
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: "Read the main file"},
		},
		Tools: []provider.ToolDefinition{
			{
				Name:        "file_read",
				Description: "Read a file",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]any{"type": "string"},
					},
					"required": []string{"path"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resp.Content != "I will read main.go" {
		t.Errorf("unexpected thought content: %q", resp.Content)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(resp.ToolCalls))
	}

	call := resp.ToolCalls[0]
	if call.Name != "file_read" {
		t.Errorf("expected tool name 'file_read', got %q", call.Name)
	}

	var parsedArgs map[string]string
	if err := json.Unmarshal(call.Args, &parsedArgs); err != nil {
		t.Fatalf("failed to unmarshal call args: %v", err)
	}
	if parsedArgs["path"] != "main.go" {
		t.Errorf("expected path 'main.go', got %q", parsedArgs["path"])
	}
}

func TestGeminiProvider_RequestBuilderWireFormat(t *testing.T) {
	var receivedBody []byte
	mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
		var err error
		receivedBody, err = io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("failed to read body: %v", err)
		}

		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewReader([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]}}]}`))),
		}, nil
	})

	p := provider.NewGemini("test-key", "gemini-3.8-flash", provider.WithHTTPClient(mockClient))
	_, err := p.Generate(context.Background(), provider.GenerateRequest{
		Messages: []provider.Message{
			{Role: provider.RoleSystem, Content: "You are an autonomous engineer."},
			{Role: provider.RoleUser, Content: "Fix the bug."},
			{
				Role:    provider.RoleAssistant,
				Content: "Checking tests.",
				ToolCalls: []provider.ToolCall{
					{Name: "bash_exec", Args: json.RawMessage(`{"command":"go test"}`)},
				},
			},
			{
				Role: provider.RoleTool,
				ToolResult: &provider.ToolResult{
					CallID:  "bash_exec",
					Content: "FAIL: TestAdd",
					IsError: true,
				},
			},
		},
		Tools: []provider.ToolDefinition{
			{
				Name:        "bash_exec",
				Description: "Run shell command",
				Parameters:  map[string]any{"type": "object"},
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(receivedBody, &payload); err != nil {
		t.Fatalf("invalid json received by server: %v", err)
	}

	// Verify system instruction was extracted
	sys, ok := payload["systemInstruction"].(map[string]any)
	if !ok {
		t.Fatalf("missing systemInstruction in wire payload: %s", string(receivedBody))
	}
	parts := sys["parts"].([]any)
	if len(parts) == 0 || !strings.Contains(parts[0].(map[string]any)["text"].(string), "autonomous engineer") {
		t.Errorf("system instruction mismatch: %+v", sys)
	}

	// Verify tools were passed
	tools, ok := payload["tools"].([]any)
	if !ok || len(tools) == 0 {
		t.Fatalf("missing tools in wire payload: %s", string(receivedBody))
	}

	// Verify contents contain user, model, and tool responses
	contents, ok := payload["contents"].([]any)
	if !ok || len(contents) != 3 {
		t.Fatalf("expected 3 contents (user, model, tool response), got %d: %s", len(contents), string(receivedBody))
	}
}

func TestGeminiProvider_HTTPErrorResponses(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		errSubstr  string
	}{
		{
			name:       "400 bad request",
			statusCode: http.StatusBadRequest,
			body:       `{"error":{"code":400,"message":"Invalid argument"}}`,
			errSubstr:  "status 400",
		},
		{
			name:       "429 rate limited",
			statusCode: http.StatusTooManyRequests,
			body:       `{"error":{"code":429,"message":"Resource exhausted"}}`,
			errSubstr:  "status 429",
		},
		{
			name:       "500 internal server error",
			statusCode: http.StatusInternalServerError,
			body:       `{"error":{"code":500,"message":"Internal error"}}`,
			errSubstr:  "status 500",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: tt.statusCode,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(tt.body)),
				}, nil
			})

			p := provider.NewGemini("test-key", "gemini-3.8-flash", provider.WithHTTPClient(mockClient))
			_, err := p.Generate(context.Background(), provider.GenerateRequest{
				Messages: []provider.Message{{Role: provider.RoleUser, Content: "Hello"}},
			})
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tt.errSubstr) {
				t.Errorf("expected error to contain %q, got %q", tt.errSubstr, err.Error())
			}
		})
	}
}

func TestGeminiProvider_ZeroCandidates(t *testing.T) {
	mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"candidates":[]}`)),
		}, nil
	})

	p := provider.NewGemini("test-key", "gemini-3.8-flash", provider.WithHTTPClient(mockClient))
	_, err := p.Generate(context.Background(), provider.GenerateRequest{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "Hello"}},
	})
	if err == nil {
		t.Fatal("expected error on 0 candidates, got nil")
	}
	if !strings.Contains(err.Error(), "zero candidates") {
		t.Errorf("expected zero candidates error, got: %v", err)
	}
}

// TestGeminiProvider_LiveIntegration executes a real live API call against Google Gemini
// if a valid API key is available in the environment. Otherwise, it is cleanly skipped.
func TestGeminiProvider_LiveIntegration(t *testing.T) {
	apiKey := os.Getenv("ZESH_AGENT_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("GEMINI_API_KEY")
	}
	if apiKey == "" {
		t.Skip("skipping live gemini integration test: neither ZESH_AGENT_API_KEY nor GEMINI_API_KEY is set")
	}

	p := provider.NewGemini(apiKey, "gemini-3.8-flash")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	resp, err := p.Generate(ctx, provider.GenerateRequest{
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: "Respond with the single word: PONG"},
		},
	})
	if err != nil {
		t.Fatalf("live gemini generate failed: %v", err)
	}

	if !strings.Contains(strings.ToUpper(resp.Content), "PONG") {
		t.Errorf("expected live response to contain PONG, got: %q", resp.Content)
	}
}
