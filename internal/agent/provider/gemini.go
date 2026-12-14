package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	geminiBaseURL               = "https://generativelanguage.googleapis.com/v1beta"
	defaultGeminiHeaderTimeout  = 3 * time.Minute
	defaultGeminiRequestTimeout = 5 * time.Minute
	defaultRetryBaseDelay       = 1 * time.Second
)

type geminiCallMeta struct {
	name             string
	thoughtSignature string
}

// GeminiProvider implements LLMProvider using the Google Gemini REST API with
// streaming responses and native function calling support.
type GeminiProvider struct {
	apiKey         string
	model          string
	baseURL        string
	thinkingLevel  string
	thinkingBudget *int
	requestTimeout time.Duration
	maxRetries     int
	retryBaseDelay time.Duration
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
		if client != nil {
			g.client = client
		}
	}
}

// WithRequestTimeout sets the per-attempt HTTP request deadline. Zero disables the per-attempt timeout.
func WithRequestTimeout(d time.Duration) Option {
	return func(g *GeminiProvider) {
		g.requestTimeout = d
	}
}

// WithMaxRetries sets how many times transient HTTP/network failures are retried.
func WithMaxRetries(n int) Option {
	return func(g *GeminiProvider) {
		if n >= 0 {
			g.maxRetries = n
		}
	}
}

// WithRetryBaseDelay overrides the initial backoff delay between retries.
func WithRetryBaseDelay(d time.Duration) Option {
	return func(g *GeminiProvider) {
		if d >= 0 {
			g.retryBaseDelay = d
		}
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

func defaultGeminiHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: defaultGeminiHeaderTimeout,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	// Omit Client.Timeout so long-running SSE streams are bounded by ctx / requestTimeout
	// rather than aborting mid-response.
	return &http.Client{Transport: transport}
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
		apiKey:         apiKey,
		model:          model,
		baseURL:        geminiBaseURL,
		requestTimeout: defaultGeminiRequestTimeout,
		retryBaseDelay: defaultRetryBaseDelay,
		client:         defaultGeminiHTTPClient(),
		calls:          make(map[string]geminiCallMeta),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(g)
		}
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

	endpoint := fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse", strings.TrimRight(g.baseURL, "/"), g.model)

	var lastErr error
	for attempt := 0; attempt <= g.maxRetries; attempt++ {
		if attempt > 0 {
			if err := waitBackoff(ctx, g.retryBaseDelay<<(attempt-1)); err != nil {
				return nil, lastErr
			}
		}

		resp, retryable, err := g.doAttempt(ctx, endpoint, body)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			return nil, err
		}
	}

	return nil, lastErr
}

func (g *GeminiProvider) doAttempt(ctx context.Context, endpoint string, body []byte) (*GenerateResponse, bool, error) {
	attemptCtx := ctx
	var cancel context.CancelFunc
	if g.requestTimeout > 0 {
		attemptCtx, cancel = context.WithTimeout(ctx, g.requestTimeout)
		defer cancel()
	}

	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, false, g.sanitizeError("create gemini http request", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	// Send the API key in a header rather than the URL query string so *url.Error
	// never leaks credentials into logs, SSE events, or database records.
	httpReq.Header.Set("x-goog-api-key", g.apiKey)

	httpResp, err := g.client.Do(httpReq)
	if err != nil {
		return nil, ctx.Err() == nil, g.sanitizeError("gemini http call", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		respBody, readErr := io.ReadAll(io.LimitReader(httpResp.Body, 1<<20))
		if readErr != nil {
			return nil, isRetryableStatus(httpResp.StatusCode), g.sanitizeError("read gemini error response", readErr)
		}
		retryable := isRetryableStatus(httpResp.StatusCode)
		return nil, retryable, fmt.Errorf("gemini api error (status %d): %s", httpResp.StatusCode, string(respBody))
	}

	contentType := strings.ToLower(httpResp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/event-stream") {
		resp, err := g.parseSSEResponse(httpResp.Body)
		if err != nil {
			return nil, ctx.Err() == nil && !errors.Is(err, errZeroCandidates), err
		}
		return resp, false, nil
	}

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, ctx.Err() == nil, g.sanitizeError("read gemini response body", err)
	}

	trimmed := bytes.TrimSpace(respBody)
	if bytes.HasPrefix(trimmed, []byte("data:")) {
		resp, err := g.parseSSEResponse(bytes.NewReader(trimmed))
		if err != nil {
			return nil, false, err
		}
		return resp, false, nil
	}

	resp, err := g.parseResponse(respBody)
	if err != nil {
		return nil, false, err
	}
	return resp, false, nil
}

func (g *GeminiProvider) sanitizeError(prefix string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if g.apiKey != "" && strings.Contains(msg, g.apiKey) {
		msg = strings.ReplaceAll(msg, g.apiKey, "[REDACTED]")
		return fmt.Errorf("%s: %s", prefix, msg)
	}
	return fmt.Errorf("%s: %w", prefix, err)
}

func isRetryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}

func waitBackoff(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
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

var errZeroCandidates = errors.New("gemini returned zero candidates")

func (g *GeminiProvider) parseSSEResponse(r io.Reader) (*GenerateResponse, error) {
	reader := bufio.NewReader(r)
	resp := &GenerateResponse{}
	sawCandidate := false
	var dataLines []string

	flush := func() error {
		if len(dataLines) == 0 {
			return nil
		}
		payload := strings.TrimSpace(strings.Join(dataLines, "\n"))
		dataLines = nil
		if payload == "" || payload == "[DONE]" {
			return nil
		}

		var gemResp geminiResponse
		if err := json.Unmarshal([]byte(payload), &gemResp); err != nil {
			return fmt.Errorf("unmarshal gemini stream chunk: %w", err)
		}
		if g.appendCandidateParts(resp, &gemResp) {
			sawCandidate = true
		}
		return nil
	}

	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			trimmed := strings.TrimRight(line, "\r\n")
			if trimmed == "" {
				if flushErr := flush(); flushErr != nil {
					return nil, flushErr
				}
			} else if strings.HasPrefix(trimmed, "data:") {
				dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(trimmed, "data:")))
			}
		}

		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, g.sanitizeError("read gemini stream", err)
		}
	}

	if err := flush(); err != nil {
		return nil, err
	}
	if !sawCandidate {
		return nil, errZeroCandidates
	}

	return resp, nil
}

func (g *GeminiProvider) parseResponse(body []byte) (*GenerateResponse, error) {
	var gemResp geminiResponse
	if err := json.Unmarshal(body, &gemResp); err != nil {
		return nil, fmt.Errorf("unmarshal gemini response: %w", err)
	}

	resp := &GenerateResponse{}
	if !g.appendCandidateParts(resp, &gemResp) {
		return nil, errZeroCandidates
	}

	return resp, nil
}

func (g *GeminiProvider) appendCandidateParts(resp *GenerateResponse, gemResp *geminiResponse) bool {
	if len(gemResp.Candidates) == 0 {
		return false
	}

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

	return true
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

