// Package polish turns a transcript into a cleaned-up Markdown document through
// an LLM, without ever losing the timestamps that make the transcript traceable.
//
// Two rules shape the whole package:
//   - Anchors are the product. A block whose anchors cannot be recovered is
//     replaced by its original text and counted as degraded, never silently
//     "cleaned" into something that no longer maps to the video (ADR-005).
//   - Polishing is a value-add. Callers get a partial result with a degraded count
//     whenever at least one block succeeded; only a total failure returns an error.
package polish

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hhx465453939/stemscribe/internal/provider"
)

// PromptID is the built-in template identifier recorded in artifact metadata.
const PromptID = "clean-transcript"

// PromptVersion is bumped whenever the template text changes; the hash below
// changes with it, so artifacts from different prompt versions are distinguishable.
const PromptVersion = 1

// DefaultTemperature is deliberately low: this task must not invent facts.
const DefaultTemperature = 0.3

// Segment is one transcript line with its time range.
type Segment struct {
	StartMS int    `json:"start_ms"`
	EndMS   int    `json:"end_ms"`
	Text    string `json:"text"`
}

// Chatter is the part of provider.Client this package needs. An interface keeps
// the tests offline and makes the retry logic verifiable without a server.
type Chatter interface {
	Chat(ctx context.Context, model string, msgs []provider.Message, p provider.Params, onDelta func(string)) (provider.ChatResult, error)
}

// Request is one polishing job.
type Request struct {
	Model  string
	Client Chatter
	Caps   provider.Caps
	// Segments enables anchored mode: every output line must carry one of the
	// input anchors. Text enables plain mode: paragraphs, no timestamps.
	Segments []Segment
	Text     string
	Title    string
	// PromptID overrides the built-in template id; empty uses PromptID.
	PromptID string
	// CustomPrompt is the user-editable template. Empty means "use DefaultPromptText".
	CustomPrompt string
}

// Result reports what was produced and what had to be degraded.
type Result struct {
	Markdown   string
	Blocks     int
	Degraded   int
	Invented   int
	Usage      provider.Usage
	PromptID   string
	PromptHash string
	Elapsed    time.Duration
}

// ErrEmptyInput is returned when there is nothing to polish.
var ErrEmptyInput = errors.New("nothing to polish: the input has no text")

// ErrNoUsableOutput is returned when every block failed to produce usable text.
// Writing a "polished" file that is 100% original text would be a silent lie
// (ADR-004), and the run layer needs a real error to record a warning (CHG-0025).
var ErrNoUsableOutput = errors.New("polish produced no usable output")

// sleep is replaceable in tests so retry backoff does not slow the suite.
var sleep = time.Sleep

// Polish runs the whole job. onProgress is called after every block with the
// number of finished blocks and the total, so a UI bar follows real work.
func Polish(ctx context.Context, req Request, onProgress func(done, total int)) (Result, error) {
	res := Result{PromptID: PromptIDFor(req.CustomPrompt), PromptHash: PromptHash(req.CustomPrompt)}
	if req.Client == nil {
		return res, errors.New("polish: chat client is nil")
	}
	if req.Model == "" {
		return res, errors.New("polish: model is required")
	}
	if len(req.Segments) == 0 && strings.TrimSpace(req.Text) == "" {
		return res, ErrEmptyInput
	}

	if len(req.Segments) > 0 {
		return polishAnchored(ctx, req, res, onProgress)
	}
	return polishPlain(ctx, req, res, onProgress)
}

// BlockBudget is the token budget per request.
//
// 40% of the context window leaves room for an output that is as long as its
// input; sending 75% is how long transcripts get truncated mid-sentence.
func BlockBudget(caps provider.Caps) int {
	ctxTokens := caps.ContextWindow
	if ctxTokens <= 0 {
		ctxTokens = provider.ConservativeDefaults().ContextWindow
	}
	budget := int(float64(ctxTokens) * 0.4)
	if budget < 512 {
		budget = 512
	}
	// Never ask for more output than the endpoint says it can produce. When the
	// endpoint did not advertise a limit, use the conservative default rather than
	// letting a zero disable the clamp.
	maxOut := caps.MaxOutputTokens
	if maxOut <= 0 {
		maxOut = provider.ConservativeDefaults().MaxOutputTokens
	}
	if budget > maxOut*2 {
		budget = maxOut * 2
	}
	// A reasoning model spends the output budget on thinking before the answer;
	// an oversized block then loses its tail anchors to truncation (CHG-0025).
	if caps.ReasoningSupport && budget > reasoningBlockBudget {
		budget = reasoningBlockBudget
	}
	return budget
}

func polishAnchored(ctx context.Context, req Request, res Result, onProgress func(done, total int)) (Result, error) {
	started := time.Now()
	system := anchoredSystem(req.CustomPrompt)
	budget := withPromptBudget(req.Caps, system)
	providerSegs := make([]provider.Segment, 0, len(req.Segments))
	for _, s := range req.Segments {
		providerSegs = append(providerSegs, provider.Segment{StartMS: s.StartMS, EndMS: s.EndMS, Text: s.Text})
	}
	chunks, err := provider.SplitByAnchors(providerSegs, budget)
	if err != nil {
		return res, err
	}
	res.Blocks = len(chunks)
	total := len(chunks)
	var out strings.Builder
	var firstErr error
	// replaced counts transcript lines that actually came back polished. A block
	// that lost every anchor still yields usable text for the others, so the
	// failure test is "nothing was replaced", not "no block was perfect".
	replaced := 0

	for i, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		body := provider.RenderSegments(chunk.Segments)
		text, usage, err := callWithRetry(ctx, req, system, body, chunk.Tokens)
		res.Usage.PromptTokens += usage.PromptTokens
		res.Usage.CompletionTokens += usage.CompletionTokens
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			// This block keeps its original lines. The caller still gets a usable
			// document instead of losing the whole episode to one bad chunk.
			out.WriteString(body)
			if !strings.HasSuffix(body, "\n") {
				out.WriteString("\n")
			}
			res.Degraded += len(chunk.Segments)
		} else {
			lines, degraded, invented, kept := mergeChunk(chunk.Segments, text)
			res.Degraded += degraded
			res.Invented += invented
			replaced += kept
			out.WriteString(strings.Join(lines, "\n"))
			out.WriteString("\n")
		}
		if onProgress != nil {
			onProgress(i+1, total)
		}
	}

	// A total failure is a real error: writing a "polished" file that is 100%
	// original text would be a silent lie. The caller records LLM_* and retries next run.
	if replaced == 0 {
		if firstErr != nil {
			return res, firstErr
		}
		return res, fmt.Errorf("%w: %d block(s), no line came back polished", ErrNoUsableOutput, res.Blocks)
	}
	res.Markdown = renderAnchoredMarkdown(req.Title, res, out.String())
	res.Elapsed = time.Since(started)
	return res, nil
}

func polishPlain(ctx context.Context, req Request, res Result, onProgress func(done, total int)) (Result, error) {
	started := time.Now()
	system := plainSystem(req.CustomPrompt)
	budget := withPromptBudget(req.Caps, system)
	blocks := splitPlain(req.Text, budget)
	res.Blocks = len(blocks)
	total := len(blocks)
	var out strings.Builder
	var firstErr error
	replaced := 0

	for i, block := range blocks {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		text, usage, err := callWithRetry(ctx, req, system, block, provider.EstimateTokens(block))
		res.Usage.PromptTokens += usage.PromptTokens
		res.Usage.CompletionTokens += usage.CompletionTokens
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			out.WriteString(block)
			out.WriteString("\n\n")
			res.Degraded++
		} else {
			cleaned := strings.TrimSpace(text)
			if cleaned == "" {
				cleaned = block
				res.Degraded++
			} else {
				replaced++
			}
			out.WriteString(cleaned)
			out.WriteString("\n\n")
		}
		if onProgress != nil {
			onProgress(i+1, total)
		}
	}
	if replaced == 0 {
		if firstErr != nil {
			return res, firstErr
		}
		return res, fmt.Errorf("%w: %d block(s), all empty", ErrNoUsableOutput, res.Blocks)
	}
	res.Markdown = renderPlainMarkdown(req.Title, res, strings.TrimSpace(out.String()))
	res.Elapsed = time.Since(started)
	return res, nil
}

// mergeChunk keeps exactly the input anchors, in input order.
//
// Output lines are matched by anchor rather than by position: models happily
// reorder or merge lines, and positional matching would attach the wrong text to
// a timestamp. A missing anchor keeps the original line and counts as degraded;
// an anchor the model invented is dropped and counted as invented.
func mergeChunk(input []provider.Segment, output string) (lines []string, degraded, invented, kept int) {
	byAnchor := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		if anchor, text, ok := parseAnchoredLine(line); ok {
			byAnchor[anchor] = text
		}
	}
	known := make(map[string]bool, len(input))
	for _, seg := range input {
		known[seg.Anchor()] = true
	}
	lines = make([]string, 0, len(input))
	for _, seg := range input {
		anchor := seg.Anchor()
		text, ok := byAnchor[anchor]
		if !ok || strings.TrimSpace(text) == "" {
			lines = append(lines, "["+anchor+"] "+strings.TrimSpace(seg.Text))
			degraded++
			continue
		}
		lines = append(lines, "["+anchor+"] "+text)
		kept++
	}
	for anchor := range byAnchor {
		if !known[anchor] {
			invented++
		}
	}
	return lines, degraded, invented, kept
}

// parseAnchoredLine accepts "[HH:MM:SS] text" and "- [HH:MM:SS] text" (models
// like to add bullets). Anything else is ignored instead of being guessed at.
func parseAnchoredLine(line string) (anchor, text string, ok bool) {
	s := strings.TrimSpace(line)
	if i := strings.Index(s, "["); i >= 0 && i < 4 {
		s = s[i:]
	}
	if len(s) < 11 || s[0] != '[' || s[9] != ']' {
		return "", "", false
	}
	candidate := s[1:9]
	if !isClock(candidate) {
		return "", "", false
	}
	return candidate, strings.TrimSpace(s[10:]), true
}

func isClock(s string) bool {
	if len(s) != 8 || s[2] != ':' || s[5] != ':' {
		return false
	}
	for i, r := range s {
		if i == 2 || i == 5 {
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// callWithRetry retries only the errors the provider itself calls retryable,
// plus one extra attempt for a malformed answer.
func callWithRetry(ctx context.Context, req Request, system, body string, blockTokens int) (string, provider.Usage, error) {
	msgs := []provider.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: "<transcript>\n" + body + "\n</transcript>"},
	}
	p := provider.Params{
		Temperature: DefaultTemperature,
		TopP:        0.9,
		MaxTokens:   outputBudget(req.Caps, blockTokens),
		Stream:      false,
	}
	var lastErr error
	attempts := 2
	formatRetry := false
	emptyRetried := false
	for attempt := 0; attempt < attempts+1; attempt++ {
		if err := ctx.Err(); err != nil {
			return "", provider.Usage{}, err
		}
		chat, err := req.Client.Chat(ctx, req.Model, msgs, p, nil)
		if err == nil {
			return chat.Text, chat.Usage, nil
		}
		lastErr = err
		var pe *provider.Error
		if errors.As(err, &pe) {
			if pe.Kind == provider.ErrFormat && !formatRetry {
				formatRetry = true
				msgs[0].Content = system + "\n\nIMPORTANT: return only the transcript lines, no prose."
				continue
			}
			if pe.Kind == provider.ErrEmptyOutput && !emptyRetried {
				// Reasoning-only answers mean the output budget was consumed before
				// any answer text existed. Retrying the identical request would spend
				// the same budget again, so raise it once instead.
				emptyRetried = true
				p.MaxTokens = raiseOutputBudget(p.MaxTokens, req.Caps)
				continue
			}
			if pe.Retryable() && attempt < attempts-1 {
				sleep(backoff(attempt))
				continue
			}
		}
		break
	}
	return "", provider.Usage{}, lastErr
}

// Output budget constants.
//
// 256 was enough for an answer and not for the reasoning some models emit first;
// the gateway reported at 4096 that "the whole output spent on reasoning". The
// declared max_output_tokens (384k on a 1M-context model) is not a sensible
// per-block budget either, so cap what we ask for (CHG-0025).
const (
	minOutputTokens  = 1024
	// A 25-segment block at 16k was still cut off mid-answer: the model spent
	// most of it on reasoning and the tail anchors never arrived. The endpoint
	// declared 384k, so 64k is well inside the real limit (CHG-0025).
	reasoningFloor   = 32768
	maxOutputCeiling = 65536
	// Oversized blocks are the other half of the same failure: keep a reasoning
	// model's input small enough that its answer fits after the thinking.
	reasoningBlockBudget = 8000
)

// endpointCeiling is the largest output budget worth sending.
//
// A missing limit, the conservative probe default, or an absurdly large declared
// limit all resolve to maxOutputCeiling. Treating the probe default (4096) as a
// hard cap made every retry ask for 4096 again, so the retry could never work.
func endpointCeiling(caps provider.Caps) int {
	declared := caps.MaxOutputTokens
	conservative := provider.ConservativeDefaults().MaxOutputTokens
	if declared <= 0 || declared == conservative || declared > maxOutputCeiling {
		return maxOutputCeiling
	}
	if declared < minOutputTokens {
		return minOutputTokens
	}
	return declared
}

func outputBudget(caps provider.Caps, blockTokens int) int {
	want := blockTokens * 2
	if want < minOutputTokens {
		want = minOutputTokens
	}
	if caps.ReasoningSupport {
		if want < reasoningFloor {
			want = reasoningFloor
		}
		want *= 2
	}
	if limit := endpointCeiling(caps); want > limit {
		want = limit
	}
	return want
}

// raiseOutputBudget doubles the budget for the one retry after an empty answer.
// It deliberately ignores caps.MaxOutputTokens: the whole point is that the model
// spent the declared budget on reasoning and needs more room for the answer.
func raiseOutputBudget(cur int, _ provider.Caps) int {
	next := cur * 2
	if next < reasoningFloor {
		next = reasoningFloor
	}
	if next > maxOutputCeiling {
		next = maxOutputCeiling
	}
	return next
}

func backoff(attempt int) time.Duration {
	return time.Duration(200*(1<<attempt)) * time.Millisecond
}

// splitPlain groups paragraphs until the token budget is reached. A single
// oversized paragraph is sent alone: truncating it would lose content.
func splitPlain(text string, budget int) []string {
	paras := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n")
	var blocks []string
	var cur strings.Builder
	curTokens := 0
	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		tokens := provider.EstimateTokens(p)
		if curTokens > 0 && curTokens+tokens > budget {
			blocks = append(blocks, cur.String())
			cur.Reset()
			curTokens = 0
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(p)
		curTokens += tokens
	}
	if cur.Len() > 0 {
		blocks = append(blocks, cur.String())
	}
	if len(blocks) == 0 {
		blocks = []string{strings.TrimSpace(text)}
	}
	return blocks
}

func renderAnchoredMarkdown(title string, res Result, body string) string {
	var b strings.Builder
	b.WriteString("# " + documentTitle(title) + " — polished\n\n")
	b.WriteString(headerNote(res, true))
	b.WriteString("\n")
	b.WriteString(strings.TrimRight(body, "\n"))
	b.WriteString("\n")
	return b.String()
}

func renderPlainMarkdown(title string, res Result, body string) string {
	var b strings.Builder
	b.WriteString("# " + documentTitle(title) + " — polished\n\n")
	b.WriteString(headerNote(res, false))
	b.WriteString("\n")
	b.WriteString(body)
	b.WriteString("\n")
	return b.String()
}

func headerNote(res Result, anchored bool) string {
	mode := "plain text"
	if anchored {
		mode = "anchored transcript"
	}
	line := fmt.Sprintf("> prompt %s@%s · blocks %d · degraded %d · mode %s\n",
		res.PromptID, res.PromptHash, res.Blocks, res.Degraded, mode)
	if res.Invented > 0 {
		line += fmt.Sprintf("> dropped %d invented anchor line(s)\n", res.Invented)
	}
	return line
}

func documentTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "transcript"
	}
	return title
}
