package pipeline

import (
	"context"
	"os"
	"testing"

	"github.com/hhx465453939/stemscribe/internal/provider"
	"github.com/hhx465453939/stemscribe/internal/store"
)

type fakePolisher struct {
	res   PolishResult
	err   error
	calls int
}

func (f *fakePolisher) Polish(_ context.Context, _ []Segment, _ func(done, total int)) (PolishResult, error) {
	f.calls++
	if f.err != nil {
		return PolishResult{}, f.err
	}
	return f.res, nil
}

func polishFixture(t *testing.T) (*store.Bundle, *fakeEngine) {
	t.Helper()
	b := newBundle(t)
	eng := &fakeEngine{segments: []Segment{
		{StartMS: 0, EndMS: 2000, Text: "第一段。", Confidence: 0.9},
		{StartMS: 2000, EndMS: 5000, Text: "第二段。", Confidence: 0.9},
	}}
	return b, eng
}

func TestPolishWritesMarkdown(t *testing.T) {
	b, eng := polishFixture(t)
	fp := &fakePolisher{res: PolishResult{
		Markdown: "# t — polished\n\n[00:00:00] 第一段。\n[00:00:02] 第二段。\n",
		Blocks:   1, PromptID: "clean-transcript", PromptHash: "abc123",
	}}
	var events []Event
	r := &Runner{Engine: eng, Emit: func(e Event) { events = append(events, e) }}

	res, err := r.Run(context.Background(), Request{
		Bundle: b, VideoID: "t", Separate: false, Polisher: fp,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if fp.calls != 1 {
		t.Fatalf("polisher calls = %d, want 1", fp.calls)
	}
	if res.Polish == nil || res.Polish.PromptHash != "abc123" {
		t.Fatalf("result does not carry the polish outcome: %+v", res.Polish)
	}
	path, _ := b.Path("text/polished.md")
	raw, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("polished.md missing: %v", readErr)
	}
	if string(raw) != fp.res.Markdown {
		t.Fatalf("polished.md = %q", raw)
	}
	found := false
	for _, e := range events {
		if e.Kind == "polish" {
			found = true
		}
	}
	if !found {
		t.Fatal("no polish event emitted")
	}
}

func TestPolishErrorDoesNotFailRun(t *testing.T) {
	b, eng := polishFixture(t)
	fp := &fakePolisher{err: &codedErr{code: "LLM_AUTH", err: &provider.Error{Kind: provider.ErrAuth, Message: "bad key"}}}
	var events []Event
	r := &Runner{Engine: eng, Emit: func(e Event) { events = append(events, e) }}

	res, err := r.Run(context.Background(), Request{
		Bundle: b, VideoID: "t", Separate: false, Polisher: fp,
	})
	if err != nil {
		t.Fatalf("a polish failure must not fail the run: %v", err)
	}
	for _, s := range res.Completed {
		if s == store.StagePolish {
			t.Fatal("failed polish was marked completed")
		}
	}
	if _, statErr := os.Stat(mustPath(t, b, "text/polished.md")); !os.IsNotExist(statErr) {
		t.Fatal("a failed polish must not leave a polished.md behind")
	}
	if _, statErr := os.Stat(mustPath(t, b, "text/transcript.json")); statErr != nil {
		t.Fatalf("transcript was lost: %v", statErr)
	}
	found := false
	for _, e := range events {
		if e.Kind == "stage.warn" && e.Code == "LLM_AUTH" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no stage.warn LLM_AUTH emitted: %+v", events)
	}
}

func TestPolishDisabledWithoutPolisher(t *testing.T) {
	b, eng := polishFixture(t)
	r := &Runner{Engine: eng}
	if _, err := r.Run(context.Background(), Request{Bundle: b, VideoID: "t", Separate: false}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if _, statErr := os.Stat(mustPath(t, b, "text/polished.md")); !os.IsNotExist(statErr) {
		t.Fatal("polished.md written although polishing is off")
	}
}

type codedErr struct {
	code string
	err  error
}

func (e *codedErr) Error() string { return e.err.Error() }
func (e *codedErr) Unwrap() error { return e.err }
func (e *codedErr) Code() string  { return e.code }

func mustPath(t *testing.T, b *store.Bundle, rel string) string {
	t.Helper()
	p, err := b.Path(rel)
	if err != nil {
		t.Fatalf("path %s: %v", rel, err)
	}
	return p
}
