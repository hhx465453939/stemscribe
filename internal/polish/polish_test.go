package polish

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hhx465453939/stemscribe/internal/provider"
)

type fakeChat struct {
	reply string
	err   error
	calls int
	last  []provider.Message
}

func (f *fakeChat) Chat(_ context.Context, _ string, msgs []provider.Message, _ provider.Params, _ func(string)) (provider.ChatResult, error) {
	f.calls++
	f.last = msgs
	if f.err != nil {
		return provider.ChatResult{}, f.err
	}
	return provider.ChatResult{Text: f.reply}, nil
}

func segs(n int) []Segment {
	out := make([]Segment, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, Segment{StartMS: i * 5000, EndMS: i*5000 + 4000, Text: "原始句子内容"})
	}
	return out
}

func TestAnchorsPreserved(t *testing.T) {
	in := segs(3)
	var reply strings.Builder
	for _, s := range in {
		reply.WriteString("[" + provider.FormatAnchor(s.StartMS) + "] 润色后的句子\n")
	}
	f := &fakeChat{reply: reply.String()}
	res, err := Polish(context.Background(), Request{
		Model: "m", Client: f, Caps: provider.ConservativeDefaults(), Segments: in,
	}, nil)
	if err != nil {
		t.Fatalf("Polish: %v", err)
	}
	if res.Degraded != 0 {
		t.Fatalf("degraded = %d, want 0", res.Degraded)
	}
	for _, s := range in {
		if !strings.Contains(res.Markdown, "["+provider.FormatAnchor(s.StartMS)+"]") {
			t.Fatalf("missing anchor %s in output", provider.FormatAnchor(s.StartMS))
		}
	}
}

func TestLostAnchorFallsBack(t *testing.T) {
	in := segs(3)
	// The model drops the middle anchor entirely.
	reply := "[" + provider.FormatAnchor(in[0].StartMS) + "] 甲\n[" + provider.FormatAnchor(in[2].StartMS) + "] 丙\n"
	f := &fakeChat{reply: reply}
	res, err := Polish(context.Background(), Request{
		Model: "m", Client: f, Caps: provider.ConservativeDefaults(), Segments: in,
	}, nil)
	if err != nil {
		t.Fatalf("Polish: %v", err)
	}
	if res.Degraded != 1 {
		t.Fatalf("degraded = %d, want 1", res.Degraded)
	}
	mid := "[" + provider.FormatAnchor(in[1].StartMS) + "] " + in[1].Text
	if !strings.Contains(res.Markdown, mid) {
		t.Fatalf("lost anchor was not restored from the original line: %s", res.Markdown)
	}
}

func TestInventedAnchorDropped(t *testing.T) {
	in := segs(2)
	reply := "[" + provider.FormatAnchor(in[0].StartMS) + "] 甲\n[" + provider.FormatAnchor(in[1].StartMS) + "] 乙\n[00:09:59] 模型编造的\n"
	f := &fakeChat{reply: reply}
	res, err := Polish(context.Background(), Request{
		Model: "m", Client: f, Caps: provider.ConservativeDefaults(), Segments: in,
	}, nil)
	if err != nil {
		t.Fatalf("Polish: %v", err)
	}
	if res.Invented != 1 {
		t.Fatalf("invented = %d, want 1", res.Invented)
	}
	if strings.Contains(res.Markdown, "模型编造的") {
		t.Fatal("invented anchor line leaked into the document")
	}
}

func TestTotalFailureReturnsError(t *testing.T) {
	f := &fakeChat{err: &provider.Error{Kind: provider.ErrAuth, Message: "bad key", Status: 401}}
	_, err := Polish(context.Background(), Request{
		Model: "m", Client: f, Caps: provider.ConservativeDefaults(), Segments: segs(2),
	}, nil)
	if err == nil {
		t.Fatal("all blocks failed but Polish returned nil")
	}
}

func TestChunkingSplitsLongInput(t *testing.T) {
	long := strings.Repeat("很长的句子内容", 30)
	in := make([]Segment, 0, 12)
	for i := 0; i < 12; i++ {
		in = append(in, Segment{StartMS: i * 5000, EndMS: i*5000 + 4000, Text: long})
	}
	f := &fakeChat{reply: "[" + provider.FormatAnchor(0) + "] x"}
	res, err := Polish(context.Background(), Request{
		Model: "m", Client: f, Caps: provider.Caps{ContextWindow: 1200, MaxOutputTokens: 512}, Segments: in,
	}, nil)
	if err != nil {
		t.Fatalf("Polish: %v", err)
	}
	if f.calls < 2 {
		t.Fatalf("calls = %d, want at least 2 chunks", f.calls)
	}
	if res.Blocks != f.calls {
		t.Fatalf("blocks = %d, calls = %d; progress must match real requests", res.Blocks, f.calls)
	}
	if res.Degraded != 12-1 {
		t.Fatalf("degraded = %d, want %d (every dropped anchor restored)", res.Degraded, 12-1)
	}
}

func TestPlainModeHasNoAnchors(t *testing.T) {
	f := &fakeChat{reply: "第一段。\n\n第二段。"}
	res, err := Polish(context.Background(), Request{
		Model: "m", Client: f, Caps: provider.ConservativeDefaults(),
		Text: "第一段。\n\n第二段。",
	}, nil)
	if err != nil {
		t.Fatalf("Polish: %v", err)
	}
	if strings.Contains(res.Markdown, "[00:") {
		t.Fatal("plain mode invented timestamps")
	}
	if !strings.Contains(res.Markdown, "第一段") {
		t.Fatal("plain mode lost the text")
	}
}


// sequenceChat answers differently on each call so retry behaviour is provable.
type sequenceChat struct {
	replies []string
	errs    []error
	budgets []int
	calls   int
}

func (s *sequenceChat) Chat(_ context.Context, _ string, _ []provider.Message, p provider.Params, _ func(string)) (provider.ChatResult, error) {
	s.calls++
	s.budgets = append(s.budgets, p.MaxTokens)
	i := s.calls - 1
	if i < len(s.errs) && s.errs[i] != nil {
		return provider.ChatResult{}, s.errs[i]
	}
	if len(s.replies) > 0 {
		next := s.replies[0]
		s.replies = s.replies[1:]
		return provider.ChatResult{Text: next}, nil
	}
	return provider.ChatResult{}, nil
}

// CHG-0025 AC-05: a reasoning-only answer is retried once with a bigger budget.
func TestEmptyOutputRetryRaisesBudget(t *testing.T) {
	f := &sequenceChat{
		errs:    []error{&provider.Error{Kind: provider.ErrEmptyOutput, Message: "empty content, finish_reason=length"}},
		replies: []string{"[00:00:00] 润色后的第一句"},
	}
	caps := provider.Caps{ContextWindow: 131072, MaxOutputTokens: 4096}
	res, err := Polish(context.Background(), Request{
		Model: "m", Client: f, Caps: caps, Segments: segs(1),
	}, nil)
	if err != nil {
		t.Fatalf("Polish: %v", err)
	}
	if f.calls != 2 {
		t.Fatalf("calls = %d, want 2 (one empty, one raised retry)", f.calls)
	}
	if len(f.budgets) != 2 || f.budgets[1] <= f.budgets[0] {
		t.Fatalf("budgets = %v, retry must ask for more output", f.budgets)
	}
	if res.Degraded != 0 {
		t.Fatalf("degraded = %d, want 0", res.Degraded)
	}
}

// CHG-0025 AC-06: all-empty output is a failure, not a "polished" file that is
// 100% original text.
func TestAllBlocksEmptyFails(t *testing.T) {
	f := &sequenceChat{replies: []string{""}}
	res, err := Polish(context.Background(), Request{
		Model: "m", Client: f, Caps: provider.ConservativeDefaults(), Segments: segs(2),
	}, nil)
	if err == nil {
		t.Fatal("expected an error when every block produced no text")
	}
	if !errors.Is(err, ErrNoUsableOutput) {
		t.Fatalf("err = %v, want ErrNoUsableOutput", err)
	}
	if res.Markdown != "" {
		t.Fatalf("must not render a document, got %q", res.Markdown)
	}
}

// CHG-0025: plain mode has the same rule.
func TestAllBlocksEmptyFailsPlain(t *testing.T) {
	f := &sequenceChat{replies: []string{"   "}}
	_, err := Polish(context.Background(), Request{
		Model: "m", Client: f, Caps: provider.ConservativeDefaults(), Text: "第一段。",
	}, nil)
	if !errors.Is(err, ErrNoUsableOutput) {
		t.Fatalf("err = %v, want ErrNoUsableOutput", err)
	}
}

// CHG-0025: a reasoning-capable model gets a larger starting budget.
func TestOutputBudgetReasoningFloor(t *testing.T) {
	plain := outputBudget(provider.Caps{ContextWindow: 131072, MaxOutputTokens: 4096}, 10)
	reasoning := outputBudget(provider.Caps{ContextWindow: 131072, MaxOutputTokens: 4096, ReasoningSupport: true}, 10)
	if plain < minOutputTokens {
		t.Fatalf("plain budget = %d, want >= %d", plain, minOutputTokens)
	}
	if reasoning <= plain {
		t.Fatalf("reasoning budget = %d, want > %d", reasoning, plain)
	}
}

func TestBlockBudget(t *testing.T) {
	cases := []struct {
		caps provider.Caps
		want int
	}{
		{provider.Caps{ContextWindow: 10000, MaxOutputTokens: 4096}, 4000},
		{provider.Caps{ContextWindow: 1000, MaxOutputTokens: 4096}, 512},
		{provider.Caps{ContextWindow: 100000, MaxOutputTokens: 1000}, 2000},
		{provider.Caps{}, 8192},
	}
	for _, c := range cases {
		if got := BlockBudget(c.caps); got != c.want {
			t.Errorf("BlockBudget(%+v) = %d, want %d", c.caps, got, c.want)
		}
	}
}
