package polish

import (
	"context"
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
