package provider

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Message is one chat turn.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatResult is a completed (possibly streamed) completion.
type ChatResult struct {
	Text       string
	Usage      Usage
	Streamed   bool
	Duration   time.Duration
	StatusCode int
}

// Usage reports token accounting when the endpoint provides it.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// ErrKind classifies failures so the pipeline can decide whether polishing is
// recoverable (PIPELINE.md §6: polish must never fail the whole episode).
type ErrKind string

const (
	ErrAuth     ErrKind = "LLM_AUTH"
	ErrNotFound ErrKind = "LLM_NOT_FOUND"
	ErrRateLim  ErrKind = "LLM_RATE_LIMIT"
	ErrTimeout  ErrKind = "LLM_TIMEOUT"
	ErrNetwork  ErrKind = "LLM_NETWORK"
	ErrFormat   ErrKind = "LLM_BAD_FORMAT"
	ErrContext  ErrKind = "LLM_CONTEXT_EXCEEDED"
	ErrRefused  ErrKind = "LLM_REFUSED"
	// ErrUpstream means the gateway reported a failure of the provider behind
	// it (bad upstream credentials, model unavailable there). Retrying the same
	// request cannot help, and calling it a network failure sends the user to
	// debug the wrong layer (CHG-0025).
	ErrUpstream ErrKind = "LLM_UPSTREAM"
	// ErrEmptyOutput means the endpoint answered 2xx but produced no answer
	// text: reasoning-only replies and finish_reason=length both land here.
	// The polish layer retries once with a larger output budget.
	ErrEmptyOutput ErrKind = "LLM_EMPTY_OUTPUT"
)

// Error carries a stable kind plus the provider's own message.
type Error struct {
	Kind    ErrKind
	Message string
	Status  int
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Kind, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Kind, e.Message)
}

func (e *Error) Unwrap() error { return e.Err }

// Retryable reports whether an automatic retry is worthwhile.
func (e *Error) Retryable() bool {
	switch e.Kind {
	case ErrRateLim, ErrTimeout, ErrNetwork:
		return true
	default:
		return false
	}
}

// Client talks to one endpoint.
type Client struct {
	cfg  Config
	http *http.Client
}

// New validates the configuration and builds a client.
func New(cfg Config) (*Client, error) {
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("base_url is required")
	}
	if !strings.HasPrefix(cfg.BaseURL, "http://") && !strings.HasPrefix(cfg.BaseURL, "https://") {
		return nil, fmt.Errorf("base_url must be http(s), got %q", cfg.BaseURL)
	}
	if cfg.Kind == "" {
		cfg.Kind = KindOpenAICompat
	}
	if cfg.Kind != KindOpenAICompat && cfg.Kind != KindAnthropic {
		return nil, fmt.Errorf("unsupported provider kind %q", cfg.Kind)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.InsecureTLS {
		// Explicitly opted in by the user; the UI must show a red warning.
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402
	}

	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: timeout, Transport: transport},
	}, nil
}

// ID returns the configured provider id.
func (c *Client) ID() string { return c.cfg.ID }

func (c *Client) url(path string) string {
	base := strings.TrimRight(c.cfg.BaseURL, "/")
	// Accept both ".../v1" and ".../v1/" style base URLs.
	return base + "/" + strings.TrimLeft(path, "/")
}

func (c *Client) applyHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKey != "" {
		if c.cfg.Kind == KindAnthropic {
			req.Header.Set("x-api-key", c.cfg.APIKey)
			req.Header.Set("anthropic-version", "2023-06-01")
		} else {
			req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
		}
	}
	for k, v := range c.cfg.ExtraHeaders {
		// Never let an extra header shadow the credential we just set.
		if strings.EqualFold(k, "authorization") || strings.EqualFold(k, "x-api-key") {
			continue
		}
		req.Header.Set(k, v)
	}
}

// ListModels refreshes the model list. This is the "刷新" button.
func (c *Client) ListModels(ctx context.Context) ([]string, error) {
	if c.cfg.Kind == KindAnthropic {
		// The Messages API has no public model listing; return nothing so the UI
		// falls back to manual entry instead of pretending it knows.
		return nil, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("models"), nil)
	if err != nil {
		return nil, &Error{Kind: ErrNetwork, Message: "build request", Err: err}
	}
	c.applyHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, wrapTransportError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, &Error{Kind: ErrNetwork, Message: "read body", Err: err}
	}
	if err = statusError(resp.StatusCode, body); err != nil {
		return nil, err
	}

	// Accept both OpenAI's {"data":[{"id":...}]} and bare arrays / {"models":[...]}.
	var envelope struct {
		Data   []struct{ ID string `json:"id"` } `json:"data"`
		Models []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	}
	if err = json.Unmarshal(body, &envelope); err == nil {
		// An empty list is a valid answer (a freshly started endpoint has no
		// models loaded yet). Returning an error here made the UI claim the
		// endpoint was broken — a real bug caught by TestExtraHeadersCannotShadowAuth.
		ids := make([]string, 0, len(envelope.Data)+len(envelope.Models))
		for _, m := range envelope.Data {
			if m.ID != "" {
				ids = append(ids, m.ID)
			}
		}
		for _, m := range envelope.Models {
			id := m.ID
			if id == "" {
				id = m.Name
			}
			if id != "" {
				ids = append(ids, id)
			}
		}
		return dedupe(ids), nil
	}

	var bare []struct{ ID string `json:"id"` }
	if err = json.Unmarshal(body, &bare); err == nil && len(bare) > 0 {
		ids := make([]string, 0, len(bare))
		for _, m := range bare {
			if m.ID != "" {
				ids = append(ids, m.ID)
			}
		}
		if len(ids) > 0 {
			return dedupe(ids), nil
		}
	}

	return nil, &Error{Kind: ErrFormat, Message: "could not parse model list", Status: resp.StatusCode}
}

// ModelInfo is one model as the endpoint describes it.
//
// Gateways publish capability facts in /v1/models. Dropping them is how a model
// with a 1M context and 384k output budget was stored as 131k/4096, after which
// reasoning ate the whole output budget and the answer came back empty (CHG-0025).
type ModelInfo struct {
	ID            string
	Display       string
	ContextWindow int
	MaxOutput     int
	Vision        bool
	Tools         bool
	Reasoning     bool
	Streaming     bool
}

// HasCaps reports whether the endpoint actually described this model, as opposed
// to only listing its id. A bare id must not overwrite existing capability facts.
func (m ModelInfo) HasCaps() bool {
	return m.ContextWindow > 0 || m.MaxOutput > 0 || m.Reasoning || m.Vision || m.Tools
}

// ListModelsDetailed is ListModels plus the capability facts the endpoint
// advertises. Fields the endpoint omits stay zero so the store can fall back to
// conservative values for those alone instead of for the whole model.
func (c *Client) ListModelsDetailed(ctx context.Context) ([]ModelInfo, error) {
	if c.cfg.Kind == KindAnthropic {
		// No public listing: the UI falls back to manual entry.
		return nil, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("models"), nil)
	if err != nil {
		return nil, &Error{Kind: ErrNetwork, Message: "build request", Err: err}
	}
	c.applyHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, wrapTransportError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, &Error{Kind: ErrNetwork, Message: "read body", Err: err}
	}
	if err = statusError(resp.StatusCode, body); err != nil {
		return nil, err
	}

	type rawModel struct {
		ID              string   "json:\"id\""
		Name            string   "json:\"name\""
		DisplayName     string   "json:\"display_name\""
		ContextWindow   int      "json:\"context_window\""
		ContextLength   int      "json:\"context_length\""
		MaxInput        int      "json:\"max_input_tokens\""
		MaxOutput       int      "json:\"max_output_tokens\""
		MaxCompletion   int      "json:\"max_completion_tokens\""
		Reasoning       bool     "json:\"reasoning\""
		ToolCall        bool     "json:\"tool_call\""
		Modalities      struct {
			Input []string "json:\"input\""
		} "json:\"modalities\""
		SupportedParams []string "json:\"supported_parameters\""
	}

	var envelope struct {
		Data   []rawModel "json:\"data\""
		Models []rawModel "json:\"models\""
	}
	if err = json.Unmarshal(body, &envelope); err != nil || (len(envelope.Data) == 0 && len(envelope.Models) == 0) {
		var bare []rawModel
		if bareErr := json.Unmarshal(body, &bare); bareErr != nil {
			return nil, &Error{Kind: ErrFormat, Message: "could not parse model list", Status: resp.StatusCode}
		}
		envelope.Data = bare
	}

	all := make([]rawModel, 0, len(envelope.Data)+len(envelope.Models))
	all = append(all, envelope.Data...)
	all = append(all, envelope.Models...)

	out := make([]ModelInfo, 0, len(all))
	seen := make(map[string]struct{}, len(all))
	for _, m := range all {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			id = strings.TrimSpace(m.Name)
		}
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, ModelInfo{
			ID:            id,
			Display:       firstNonEmpty(m.DisplayName, m.Name, id),
			ContextWindow: firstPositive(m.ContextWindow, m.ContextLength, m.MaxInput),
			MaxOutput:     firstPositive(m.MaxOutput, m.MaxCompletion),
			Vision:        containsString(m.Modalities.Input, "image"),
			Tools:         m.ToolCall || containsString(m.SupportedParams, "tools"),
			Reasoning:     m.Reasoning,
			Streaming:     true,
		})
	}
	return out, nil
}

func firstPositive(values ...int) int {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trim := strings.TrimSpace(v); trim != "" {
			return trim
		}
	}
	return ""
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if strings.EqualFold(s, want) {
			return true
		}
	}
	return false
}

func dedupe(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := in[:0]
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// Chat sends a completion request and returns the accumulated text.
// When p.Stream is true it consumes SSE and reports deltas through onDelta.
func (c *Client) Chat(ctx context.Context, model string, msgs []Message, p Params, onDelta func(string)) (ChatResult, error) {
	if model == "" {
		return ChatResult{}, fmt.Errorf("model is required")
	}
	started := time.Now()

	if c.cfg.Kind == KindAnthropic {
		return c.chatAnthropic(ctx, model, msgs, p, onDelta, started)
	}
	return c.chatOpenAI(ctx, model, msgs, p, onDelta, started)
}

type openAIRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature,omitempty"`
	TopP        float64   `json:"top_p,omitempty"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Stop        []string  `json:"stop,omitempty"`
	Stream      bool      `json:"stream,omitempty"`
	Seed        *int      `json:"seed,omitempty"`
}

func (c *Client) chatOpenAI(ctx context.Context, model string, msgs []Message, p Params, onDelta func(string), started time.Time) (ChatResult, error) {
	payload := openAIRequest{
		Model:       model,
		Messages:    msgs,
		Temperature: p.Temperature,
		TopP:        p.TopP,
		MaxTokens:   p.MaxTokens,
		Stop:        p.Stop,
		Stream:      p.Stream,
		Seed:        p.Seed,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ChatResult{}, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("chat/completions"), bytes.NewReader(raw))
	if err != nil {
		return ChatResult{}, &Error{Kind: ErrNetwork, Message: "build request", Err: err}
	}
	c.applyHeaders(req)
	if p.Stream {
		req.Header.Set("Accept", "text/event-stream")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return ChatResult{}, wrapTransportError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return ChatResult{}, statusError(resp.StatusCode, body)
	}

	if !p.Stream {
		var out struct {
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"message"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage Usage `json:"usage"`
			Error *struct {
				Message string `json:"message"`
				Type    string `json:"type"`
			} `json:"error"`
		}
		body, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return ChatResult{}, &Error{Kind: ErrNetwork, Message: "read body", Err: readErr}
		}
		if err = json.Unmarshal(body, &out); err != nil {
			return ChatResult{}, &Error{Kind: ErrFormat, Message: "parse completion", Err: err}
		}
		// Gateways in front of several providers sometimes answer 200 with an
		// error object and no choices. Treating that as an empty success was how
		// a "polished" file ended up 100% original text (CHG-0025).
		if len(out.Choices) == 0 {
			if out.Error != nil && out.Error.Message != "" {
				return ChatResult{}, &Error{Kind: ErrUpstream, Message: out.Error.Message, Status: resp.StatusCode}
			}
			return ChatResult{}, &Error{Kind: ErrFormat, Message: "response has no choices", Status: resp.StatusCode}
		}
		choice := out.Choices[0]
		text := choice.Message.Content
		if strings.TrimSpace(text) == "" {
			return ChatResult{}, emptyOutputError(choice.FinishReason, choice.Message.ReasoningContent, resp.StatusCode)
		}
		if onDelta != nil {
			onDelta(text)
		}
		return ChatResult{Text: text, Usage: out.Usage, Duration: time.Since(started), StatusCode: resp.StatusCode}, nil
	}

	return parseSSE(resp.Body, onDelta, started, resp.StatusCode)
}

// parseSSE consumes server-sent events, tolerating junk lines rather than
// aborting a long polish run on one malformed frame.
func parseSSE(r io.Reader, onDelta func(string), started time.Time, status int) (ChatResult, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)

	var b strings.Builder
	var usage Usage
	var badLines int

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var frame struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage Usage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &frame); err != nil {
			badLines++
			if badLines > 10 {
				return ChatResult{}, &Error{Kind: ErrFormat, Message: "too many malformed SSE frames"}
			}
			continue
		}
		if frame.Usage.CompletionTokens > 0 {
			usage = frame.Usage
		}
		if len(frame.Choices) > 0 {
			chunk := frame.Choices[0].Delta.Content
			if chunk != "" {
				b.WriteString(chunk)
				if onDelta != nil {
					onDelta(chunk)
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return ChatResult{}, wrapTransportError(err)
	}

	text := b.String()
	if strings.TrimSpace(text) == "" {
		return ChatResult{}, emptyOutputError("", "", status)
	}
	return ChatResult{Text: text, Usage: usage, Streamed: true, Duration: time.Since(started), StatusCode: status}, nil
}

type anthropicRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	System      string    `json:"system,omitempty"`
	MaxTokens   int       `json:"max_tokens"`
	Temperature float64   `json:"temperature,omitempty"`
	TopP        float64   `json:"top_p,omitempty"`
	Stop        []string  `json:"stop_sequences,omitempty"`
}

func (c *Client) chatAnthropic(ctx context.Context, model string, msgs []Message, p Params, onDelta func(string), started time.Time) (ChatResult, error) {
	var system []string
	systemMsgs := make([]Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Role == "system" {
			system = append(system, m.Content)
			continue
		}
		systemMsgs = append(systemMsgs, m)
	}

	maxTok := p.MaxTokens
	if maxTok <= 0 {
		maxTok = 4096
	}
	payload := anthropicRequest{
		Model:       model,
		Messages:    systemMsgs,
		System:      strings.Join(system, "\n\n"),
		MaxTokens:   maxTok,
		Temperature: p.Temperature,
		TopP:        p.TopP,
		Stop:        p.Stop,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ChatResult{}, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("messages"), bytes.NewReader(raw))
	if err != nil {
		return ChatResult{}, &Error{Kind: ErrNetwork, Message: "build request", Err: err}
	}
	c.applyHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return ChatResult{}, wrapTransportError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ChatResult{}, &Error{Kind: ErrNetwork, Message: "read body", Err: err}
	}
	if err = statusError(resp.StatusCode, body); err != nil {
		return ChatResult{}, err
	}

	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err = json.Unmarshal(body, &out); err != nil {
		return ChatResult{}, &Error{Kind: ErrFormat, Message: "parse message", Err: err}
	}
	var b strings.Builder
	for _, block := range out.Content {
		if block.Type == "text" {
			b.WriteString(block.Text)
		}
	}
	text := b.String()
	if strings.TrimSpace(text) == "" {
		return ChatResult{}, emptyOutputError("", "", resp.StatusCode)
	}
	if onDelta != nil {
		onDelta(text)
	}
	return ChatResult{
		Text:       text,
		Usage:      Usage{PromptTokens: out.Usage.InputTokens, CompletionTokens: out.Usage.OutputTokens},
		Duration:   time.Since(started),
		StatusCode: resp.StatusCode,
	}, nil
}

func statusError(status int, body []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 400 {
		snippet = snippet[:400]
	}

	var kind ErrKind
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		kind = ErrAuth
	case status == http.StatusNotFound:
		kind = ErrNotFound
	case status == http.StatusTooManyRequests:
		kind = ErrRateLim
	case status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout:
		kind = ErrTimeout
	case status == http.StatusBadRequest && looksLikeContextOverflow(snippet):
		kind = ErrContext
	case looksLikeReasoningExhausted(snippet):
		// Gateways wrap "the model spent its whole budget on reasoning" as an
		// api_error. It is recoverable by raising the output budget, so it must
		// not be treated as an upstream outage (CHG-0025 AC-12).
		kind = ErrEmptyOutput
	case status == http.StatusPaymentRequired:
		// 402 is the upstream provider's billing state, not a malformed request.
		kind = ErrUpstream
	case status >= 500 && looksLikeProviderError(snippet):
		// The gateway is up; the provider it proxies is not. Retrying the same
		// model on the same gateway only burns time (166 s in the reported run).
		kind = ErrUpstream
	case status >= 400 && looksLikeUpstreamError(snippet):
		// Gateways forward provider-side refusals (quota, allowance, upstream
		// sign-in) as 4xx with their own code in the body.
		kind = ErrUpstream
	case status >= 500:
		kind = ErrNetwork
	case status >= 400:
		// Other client errors are request problems, not transport problems;
		// retrying them cannot help either.
		kind = ErrFormat
	default:
		kind = ErrNetwork
	}
	return &Error{Kind: kind, Message: snippet, Status: status}
}

// emptyOutputError reports a 2xx response that carried no answer text. The
// reasoning token count is included because it is the difference between "the
// endpoint is broken" and "this thinking model spent its whole budget thinking".
func emptyOutputError(finishReason, reasoning string, status int) *Error {
	detail := "empty content"
	if finishReason != "" {
		detail += ", finish_reason=" + finishReason
	}
	if n := len([]rune(reasoning)); n > 0 {
		detail += fmt.Sprintf(", reasoning_content=%d chars", n)
	}
	return &Error{
		Kind:    ErrEmptyOutput,
		Message: detail + "; the model produced no answer text (use a non-reasoning model or raise max_tokens)",
		Status:  status,
	}
}

// looksLikeProviderError separates "the provider behind the gateway failed" from
// "the network is down". Gateways put a structured error in the body; a bare 502
// with an HTML page stays a network failure.
func looksLikeProviderError(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "\"error\"") ||
		strings.Contains(l, "api_error") ||
		strings.Contains(l, "upstream")
}

// looksLikeUpstreamError spots provider-side refusals forwarded as 4xx. It is
// stricter than the 5xx check: a plain validation error must stay a request
// error, while "insufficient balance" and "upstream" are not the caller's fault.
func looksLikeUpstreamError(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "api_error") ||
		strings.Contains(l, "upstream") ||
		strings.Contains(l, "insufficient") ||
		strings.Contains(l, "quota") ||
		strings.Contains(l, "balance") ||
		strings.Contains(l, "allowance")
}

func looksLikeReasoningExhausted(s string) bool {
	l := strings.ToLower(s)
	if strings.Contains(l, "spent on reasoning") || strings.Contains(l, "answered nothing") {
		return true
	}
	return strings.Contains(l, "reasoning") && strings.Contains(l, "max_tokens")
}

func looksLikeContextOverflow(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "context length") ||
		strings.Contains(l, "context window") ||
		strings.Contains(l, "too many tokens") ||
		strings.Contains(l, "maximum context")
}

func wrapTransportError(err error) error {
	if err == nil {
		return nil
	}
	if errorsIsDeadline(err) {
		return &Error{Kind: ErrTimeout, Message: "request timed out", Err: err}
	}
	return &Error{Kind: ErrNetwork, Message: "transport failure", Err: err}
}

func errorsIsDeadline(err error) bool {
	type timeout interface{ Timeout() bool }
	if t, ok := err.(timeout); ok && t.Timeout() {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "deadline exceeded")
}
