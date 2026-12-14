package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
		if !strings.Contains(r.URL.Path, "/models/gemini-3.8-flash:streamGenerateContent") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("alt") != "sse" {
			t.Errorf("expected alt=sse, got %q", r.URL.Query().Get("alt"))
		}
		if r.URL.Query().Get("key") != "" {
			t.Errorf("expected api key omitted from query string, got %q", r.URL.Query().Get("key"))
		}
		if r.Header.Get("x-goog-api-key") != "test-api-key" {
			t.Errorf("unexpected x-goog-api-key header: %q", r.Header.Get("x-goog-api-key"))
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

func TestGeminiProvider_ThoughtSignatureRoundTripAndParallelTools(t *testing.T) {
	var requests [][]byte
	callCount := 0

	mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		requests = append(requests, bodyBytes)
		callCount++

		var respBody string
		if callCount == 1 {
			respBody = `{
				"candidates": [{
					"content": {
						"role": "model",
						"parts": [
							{"text": "internal scratchpad", "thought": true},
							{"text": "Listing repository files"},
							{
								"functionCall": {"name": "file_list", "args": {"path": "."}},
								"thoughtSignature": "sig-abc-123"
							},
							{
								"functionCall": {"name": "file_read", "args": {"path": "README.md"}}
							}
						]
					}
				}]
			}`
		} else {
			respBody = `{
				"candidates": [{
					"content": {
						"role": "model",
						"parts": [{"text": "Done inspecting."}]
					}
				}]
			}`
		}

		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(respBody)),
		}, nil
	})

	p := provider.NewGemini("test-key", "gemini-3.8-flash", provider.WithHTTPClient(mockClient))

	firstResp, err := p.Generate(context.Background(), provider.GenerateRequest{
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: "Inspect the repo"},
		},
	})
	if err != nil {
		t.Fatalf("first generate failed: %v", err)
	}

	if firstResp.Content != "Listing repository files" {
		t.Fatalf("expected non-thought text only, got %q", firstResp.Content)
	}
	if len(firstResp.ToolCalls) != 2 {
		t.Fatalf("expected 2 tool calls, got %d", len(firstResp.ToolCalls))
	}
	if firstResp.ToolCalls[0].ID == "" || firstResp.ToolCalls[0].ID == firstResp.ToolCalls[1].ID {
		t.Fatalf("expected unique call IDs, got %+v", firstResp.ToolCalls)
	}

	secondResp, err := p.Generate(context.Background(), provider.GenerateRequest{
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: "Inspect the repo"},
			{
				Role:      provider.RoleAssistant,
				Content:   firstResp.Content,
				ToolCalls: firstResp.ToolCalls,
			},
			{
				Role:       provider.RoleTool,
				ToolResult: &provider.ToolResult{CallID: firstResp.ToolCalls[0].ID, Content: "README.md"},
			},
			{
				Role:       provider.RoleTool,
				ToolResult: &provider.ToolResult{CallID: firstResp.ToolCalls[1].ID, Content: "# Zesh"},
			},
		},
	})
	if err != nil {
		t.Fatalf("second generate failed: %v", err)
	}
	if secondResp.Content != "Done inspecting." {
		t.Fatalf("unexpected second response content: %q", secondResp.Content)
	}

	var secondPayload struct {
		Contents []struct {
			Role  string `json:"role"`
			Parts []struct {
				ThoughtSignature string         `json:"thoughtSignature"`
				FunctionCall     map[string]any `json:"functionCall"`
				FunctionResponse struct {
					Name string `json:"name"`
				} `json:"functionResponse"`
			} `json:"parts"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(requests[1], &secondPayload); err != nil {
		t.Fatalf("unmarshal second payload: %v", err)
	}
	if len(secondPayload.Contents) != 3 {
		t.Fatalf("expected 3 grouped contents (user, model, grouped tool responses), got %d", len(secondPayload.Contents))
	}
	modelParts := secondPayload.Contents[1].Parts
	if len(modelParts) != 3 || modelParts[1].ThoughtSignature != "sig-abc-123" || modelParts[2].ThoughtSignature != "" {
		t.Fatalf("expected replayed thoughtSignature on first functionCall part only, got %+v", modelParts)
	}
	toolParts := secondPayload.Contents[2].Parts
	if len(toolParts) != 2 || toolParts[0].FunctionResponse.Name != "file_list" || toolParts[1].FunctionResponse.Name != "file_read" {
		t.Fatalf("expected 2 grouped functionResponse parts with original function names, got %+v", toolParts)
	}
}

func TestGeminiProvider_GenerationAndThinkingConfig(t *testing.T) {
	tests := []struct {
		name           string
		model          string
		opts           []provider.Option
		wantLevel      string
		wantBudget     *int
		wantNoThinking bool
	}{
		{
			name:      "gemini 3 sends thinkingLevel and zero temperature",
			model:     "gemini-3.8-flash",
			opts:      []provider.Option{provider.WithThinkingLevel("low")},
			wantLevel: "LOW",
		},
		{
			name:           "gemini 2.5 skips thinkingLevel",
			model:          "gemini-2.5-flash",
			opts:           []provider.Option{provider.WithThinkingLevel("low")},
			wantNoThinking: true,
		},
		{
			name:       "explicit zero thinkingBudget is serialized",
			model:      "gemini-2.5-flash",
			opts:       []provider.Option{provider.WithThinkingBudget(0)},
			wantBudget: intPtr(0),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var captured []byte
			mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
				var err error
				captured, err = io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("read body: %v", err)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]}}]}`)),
				}, nil
			})

			opts := append([]provider.Option{provider.WithHTTPClient(mockClient)}, tt.opts...)
			p := provider.NewGemini("test-key", tt.model, opts...)
			_, err := p.Generate(context.Background(), provider.GenerateRequest{
				Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			var payload map[string]any
			if err := json.Unmarshal(captured, &payload); err != nil {
				t.Fatalf("unmarshal payload: %v", err)
			}

			genCfg, ok := payload["generationConfig"].(map[string]any)
			if !ok {
				t.Fatalf("missing generationConfig in %s", string(captured))
			}
			temp, hasTemp := genCfg["temperature"]
			if !hasTemp || temp != 0.0 {
				t.Fatalf("expected temperature=0 in generationConfig, got %v (present=%v)", temp, hasTemp)
			}

			thinkingCfg, hasThinking := genCfg["thinkingConfig"].(map[string]any)
			if tt.wantNoThinking {
				if hasThinking {
					t.Fatalf("expected no thinkingConfig, got %+v", thinkingCfg)
				}
				return
			}
			if !hasThinking {
				t.Fatalf("expected thinkingConfig in %s", string(captured))
			}
			if tt.wantLevel != "" && thinkingCfg["thinkingLevel"] != tt.wantLevel {
				t.Fatalf("expected thinkingLevel %q, got %v", tt.wantLevel, thinkingCfg["thinkingLevel"])
			}
			if tt.wantBudget != nil {
				gotBudget, ok := thinkingCfg["thinkingBudget"].(float64)
				if !ok || int(gotBudget) != *tt.wantBudget {
					t.Fatalf("expected thinkingBudget %d, got %v", *tt.wantBudget, thinkingCfg["thinkingBudget"])
				}
			}
		})
	}
}

func intPtr(v int) *int { return &v }

func TestGeminiProvider_StreamingSSEResponse(t *testing.T) {
	ssePayload := strings.Join([]string{
		`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"internal thinking","thought":true}]}}]}`,
		``,
		`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"Hello, "}]}}]}`,
		``,
		`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"world!"},{"functionCall":{"name":"file_read","args":{"path":"go.mod"}},"thoughtSignature":"sig-stream-1"}]}}]}`,
		``,
		`data: {"candidates":[]}`,
		``,
	}, "\n")

	mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(ssePayload)),
		}, nil
	})

	p := provider.NewGemini("test-key", "gemini-3.8-flash", provider.WithHTTPClient(mockClient))
	resp, err := p.Generate(context.Background(), provider.GenerateRequest{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "Hello, world!" {
		t.Fatalf("expected concatenated non-thought content %q, got %q", "Hello, world!", resp.Content)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "file_read" {
		t.Fatalf("expected 1 file_read tool call, got %+v", resp.ToolCalls)
	}
}

func TestGeminiProvider_RetryTransientErrors(t *testing.T) {
	tests := []struct {
		name      string
		responses []func() (*http.Response, error)
		wantErr   bool
		wantCalls int
	}{
		{
			name: "retries 503 and succeeds",
			responses: []func() (*http.Response, error){
				func() (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusServiceUnavailable,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"error":"unavailable"}`)),
					}, nil
				},
				func() (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
						Body:       io.NopCloser(strings.NewReader("data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]}}]}\n\n")),
					}, nil
				},
			},
			wantCalls: 2,
		},
		{
			name: "retries transport error and succeeds",
			responses: []func() (*http.Response, error){
				func() (*http.Response, error) {
					return nil, errors.New("temporary timeout")
				},
				func() (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
						Body:       io.NopCloser(strings.NewReader("data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]}}]}\n\n")),
					}, nil
				},
			},
			wantCalls: 2,
		},
		{
			name: "does not retry 400",
			responses: []func() (*http.Response, error){
				func() (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusBadRequest,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"error":"bad request"}`)),
					}, nil
				},
			},
			wantErr:   true,
			wantCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
				idx := calls
				calls++
				if idx >= len(tt.responses) {
					return nil, fmt.Errorf("unexpected extra call %d", idx)
				}
				return tt.responses[idx]()
			})

			p := provider.NewGemini(
				"test-key",
				"gemini-3.8-flash",
				provider.WithHTTPClient(mockClient),
				provider.WithMaxRetries(2),
				provider.WithRetryBaseDelay(0),
			)
			resp, err := p.Generate(context.Background(), provider.GenerateRequest{
				Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
			})
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if resp.Content != "ok" {
					t.Fatalf("expected content %q, got %q", "ok", resp.Content)
				}
			}
			if calls != tt.wantCalls {
				t.Fatalf("expected %d calls, got %d", tt.wantCalls, calls)
			}
		})
	}
}

func TestGeminiProvider_ErrorRedactsAPIKey(t *testing.T) {
	secret := "AIzaSuperSecretTestKey12345"
	mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
		return nil, &url.Error{
			Op:  "Post",
			URL: "https://example.invalid/?key=" + secret,
			Err: context.DeadlineExceeded,
		}
	})

	p := provider.NewGemini(secret, "gemini-3.8-flash", provider.WithHTTPClient(mockClient))
	_, err := p.Generate(context.Background(), provider.GenerateRequest{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked api key: %s", err.Error())
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted placeholder in error: %s", err.Error())
	}
}

func TestGeminiProvider_RequestTimeout(t *testing.T) {
	mockClient := newTestHTTPClient(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})

	p := provider.NewGemini(
		"test-key",
		"gemini-3.8-flash",
		provider.WithHTTPClient(mockClient),
		provider.WithRequestTimeout(15*time.Millisecond),
	)
	_, err := p.Generate(context.Background(), provider.GenerateRequest{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
}
