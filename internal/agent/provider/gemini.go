package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const geminiBaseURL = "https://generativelanguage.googleapis.com/v1beta"

type geminiCallMeta struct {
	name             string
	thoughtSignature string
}

// GeminiProvider implements LLMProvider using the Google Gemini REST API with
// native function calling support.
type GeminiProvider struct {
	apiKey         string
	model          string
	baseURL        string
	thinkingLevel  string
	thinkingBudget *int
	client         *http.Client
	nextCallID     atomic.Uint64
	mu             sync.RWMutex
	calls          map[string]geminiCallMeta
}

// Option allows configuring optional parameters for GeminiProvider.
type Option func(*GeminiProvider)

// WithBaseURL overrides the base URL (primarily used in tests with httptest.Server).
func WithBaseURL(url string) Option {
	return func(g *GeminiProvider) {
		g.baseURL = url
	}
}

// WithHTTPClient overrides the default HTTP client.
func WithHTTPClient(client *http.Client) Option {
	return func(g *GeminiProvider) {
		g.client = client
	}
}

// WithThinkingLevel configures Gemini 3+ reasoning depth (e.g. "minimal", "low", "medium", "high").
func WithThinkingLevel(level string) Option {
	return func(g *GeminiProvider) {
		g.thinkingLevel = strings.TrimSpace(level)
	}
}

// WithThinkingBudget configures Gemini 2.5 token-based thinking budget (e.g. 0 to disable, -1 for dynamic).
func WithThinkingBudget(budget int) Option {
	return func(g *GeminiProvider) {
		b := budget
		g.thinkingBudget = &b
	}
}

// NewGemini creates a provider targeting the specified Gemini model.
// apiKey must be a valid Gemini API key; model is e.g. "gemini-3.8-flash".
func NewGemini(apiKey, model string, opts ...Option) *GeminiProvider {
	if apiKey == "" {
		panic("provider: gemini api key cannot be empty")
	}
	if model == "" {
		model = "gemini-3.8-flash"
	}
	g := &GeminiProvider{
		apiKey:  apiKey,
		model:   model,
		baseURL: geminiBaseURL,
		client:  &http.Client{Timeout: 120 * time.Second},
		calls:   make(map[string]geminiCallMeta),
	}
	for _, opt := range opts {
		opt(g)
	}
	return g
}

func (g *GeminiProvider) Name() string { return "gemini" }

func (g *GeminiProvider) Generate(ctx context.Context, req GenerateRequest) (*GenerateResponse, error) {
	gemReq := g.buildRequest(req)

	body, err := json.Marshal(gemReq)
	if err != nil {
		return nil, fmt.Errorf("marshal gemini request: %w", err)
	}

	url := fmt.Sprintf("%s/models/%s:generateContent?key=%s", g.baseURL, g.model, g.apiKey)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create gemini http request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := g.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gemini http call: %w", err)
	}
	defer httpResp.Body.Close()

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, fmt.Errorf("read gemini response body: %w", err)
	}

	if httpResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gemini api error (status %d): %s", httpResp.StatusCode, string(respBody))
	}

	return g.parseResponse(respBody)
}

// --- Gemini API request/response wire types ---

type geminiRequest struct {
	Contents         []geminiContent        `json:"contents"`
	Tools            []geminiTool           `json:"tools,omitempty"`
	SystemInstruct   *geminiContent         `json:"systemInstruction,omitempty"`
	GenerationConfig *geminiGenerationConfig `json:"generationConfig,omitempty"`
}

type geminiGenerationConfig struct {
	Temperature    *float64              `json:"temperature,omitempty"`
	ThinkingConfig *geminiThinkingConfig `json:"thinkingConfig,omitempty"`
}

type geminiThinkingConfig struct {
	ThinkingLevel  string `json:"thinkingLevel,omitempty"`
	ThinkingBudget *int   `json:"thinkingBudget,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text             string                  `json:"text,omitempty"`
	Thought          bool                    `json:"thought,omitempty"`
	ThoughtSignature string                  `json:"thoughtSignature,omitempty"`
	FunctionCall     *geminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *geminiFunctionResponse `json:"functionResponse,omitempty"`
}

type geminiFunctionCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type geminiFunctionResponse struct {
	Name     string          `json:"name"`
	Response json.RawMessage `json:"response"`
}

type geminiTool struct {
	FunctionDeclarations []geminiFunctionDecl `json:"functionDeclarations"`
}

type geminiFunctionDecl struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type geminiResponse struct {
	Candidates []geminiCandidate `json:"candidates"`
}

type geminiCandidate struct {
	Content geminiContent `json:"content"`
}

func (g *GeminiProvider) buildRequest(req GenerateRequest) geminiRequest {
	temp := 0.0
	genCfg := &geminiGenerationConfig{
		Temperature: &temp,
	}
	if thinkingCfg := g.buildThinkingConfig(); thinkingCfg != nil {
		genCfg.ThinkingConfig = thinkingCfg
	}

	gemReq := geminiRequest{
		GenerationConfig: genCfg,
	}

	for _, msg := range req.Messages {
		switch msg.Role {
		case RoleSystem:
			gemReq.SystemInstruct = &geminiContent{
				Role:  "user",
				Parts: []geminiPart{{Text: msg.Content}},
			}

		case RoleUser:
			gemReq.Contents = append(gemReq.Contents, geminiContent{
				Role:  "user",
				Parts: []geminiPart{{Text: msg.Content}},
			})

		case RoleAssistant:
			content := geminiContent{Role: "model"}
			if msg.Content != "" {
				content.Parts = append(content.Parts, geminiPart{Text: msg.Content})
			}
			for _, tc := range msg.ToolCalls {
				content.Parts = append(content.Parts, geminiPart{
					FunctionCall: &geminiFunctionCall{
						Name: tc.Name,
						Args: tc.Args,
					},
					ThoughtSignature: g.thoughtSignature(tc.ID),
				})
			}
			gemReq.Contents = append(gemReq.Contents, content)

		case RoleTool:
			if msg.ToolResult != nil {
				respJSON, _ := json.Marshal(map[string]string{"result": msg.ToolResult.Content})
				part := geminiPart{
					FunctionResponse: &geminiFunctionResponse{
						Name:     g.functionName(msg.ToolResult.CallID),
						Response: respJSON,
					},
				}
				// Group consecutive tool responses into a single user turn for parallel function calls.
				if n := len(gemReq.Contents); n > 0 &&
					gemReq.Contents[n-1].Role == "user" &&
					len(gemReq.Contents[n-1].Parts) > 0 &&
					gemReq.Contents[n-1].Parts[0].FunctionResponse != nil {
					gemReq.Contents[n-1].Parts = append(gemReq.Contents[n-1].Parts, part)
				} else {
					gemReq.Contents = append(gemReq.Contents, geminiContent{
						Role:  "user",
						Parts: []geminiPart{part},
					})
				}
			}
		}
	}

	if len(req.Tools) > 0 {
		var decls []geminiFunctionDecl
		for _, t := range req.Tools {
			decls = append(decls, geminiFunctionDecl{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			})
		}
		gemReq.Tools = []geminiTool{{FunctionDeclarations: decls}}
	}

	return gemReq
}

func (g *GeminiProvider) parseResponse(body []byte) (*GenerateResponse, error) {
	var gemResp geminiResponse
	if err := json.Unmarshal(body, &gemResp); err != nil {
		return nil, fmt.Errorf("unmarshal gemini response: %w", err)
	}

	if len(gemResp.Candidates) == 0 {
		return nil, fmt.Errorf("gemini returned zero candidates")
	}

	resp := &GenerateResponse{}
	candidate := gemResp.Candidates[0]

	for _, part := range candidate.Content.Parts {
		if part.Text != "" && !part.Thought {
			resp.Content += part.Text
		}
		if part.FunctionCall != nil {
			callID := fmt.Sprintf("%s#%d", part.FunctionCall.Name, g.nextCallID.Add(1))
			g.rememberCall(callID, part.FunctionCall.Name, part.ThoughtSignature)
			resp.ToolCalls = append(resp.ToolCalls, ToolCall{
				ID:   callID,
				Name: part.FunctionCall.Name,
				Args: part.FunctionCall.Args,
			})
		}
	}

	return resp, nil
}

func (g *GeminiProvider) rememberCall(callID, name, sig string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls[callID] = geminiCallMeta{
		name:             name,
		thoughtSignature: sig,
	}
}

func (g *GeminiProvider) thoughtSignature(callID string) string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.calls[callID].thoughtSignature
}

func (g *GeminiProvider) functionName(callID string) string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if meta, ok := g.calls[callID]; ok && meta.name != "" {
		return meta.name
	}
	return callID
}

func (g *GeminiProvider) buildThinkingConfig() *geminiThinkingConfig {
	if g.thinkingBudget != nil {
		budget := *g.thinkingBudget
		return &geminiThinkingConfig{ThinkingBudget: &budget}
	}
	if g.thinkingLevel != "" && supportsThinkingLevel(g.model) {
		return &geminiThinkingConfig{ThinkingLevel: strings.ToUpper(g.thinkingLevel)}
	}
	return nil
}

func supportsThinkingLevel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return !strings.HasPrefix(m, "gemini-1.") && !strings.HasPrefix(m, "gemini-2.")
}

