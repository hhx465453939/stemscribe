package polish

import (
	"context"
	"strings"
	"testing"

	"github.com/hhx465453939/stemscribe/internal/provider"
)

func TestDefaultPromptIsOwnerTemplate(t *testing.T) {
	want := []string{
		"# Role：资深转录文稿编审与润色师",
		"## Background：",
		"## Workflow:",
		"## OutputFormat:",
		"## Initialization",
		"Tokens_Out",
	}
	for _, marker := range want {
		if !strings.Contains(DefaultPromptText, marker) {
			t.Fatalf("default prompt lost %q", marker)
		}
	}
	if n := len([]rune(DefaultPromptText)); n < 2000 {
		t.Fatalf("default prompt is only %d runes; it looks truncated", n)
	}
}

func TestPromptHashChanges(t *testing.T) {
	base := PromptHash("")
	if base == "" {
		t.Fatal("empty prompt hash")
	}
	if base != PromptHash("") {
		t.Fatal("same prompt produced different hashes")
	}
	if base == PromptHash("请用更口语的风格") {
		t.Fatal("custom prompt did not change the hash")
	}
	if PromptIDFor("") != PromptID || PromptIDFor("x") != "custom" {
		t.Fatalf("prompt ids = %q / %q", PromptIDFor(""), PromptIDFor("x"))
	}
}

func TestBudgetSubtractsPrompt(t *testing.T) {
	caps := provider.Caps{ContextWindow: 100000, MaxOutputTokens: 4096}
	system := anchoredSystem("")
	want := BlockBudget(caps) - provider.EstimateTokens(system)
	if got := withPromptBudget(caps, system); got != want {
		t.Fatalf("budget = %d, want %d", got, want)
	}
	tiny := provider.Caps{ContextWindow: 1200, MaxOutputTokens: 512}
	if got := withPromptBudget(tiny, system); got < 512 {
		t.Fatalf("budget = %d, want the 512 floor", got)
	}
}

func TestCustomPromptReachesModel(t *testing.T) {
	f := &fakeChat{reply: "[00:00:00] x"}
	_, err := Polish(context.Background(), Request{
		Model:        "m",
		Client:       f,
		Caps:         provider.ConservativeDefaults(),
		Segments:     []Segment{{StartMS: 0, EndMS: 1000, Text: "x"}},
		CustomPrompt: "MARKER-XYZ 请保留术语",
	}, nil)
	if err != nil {
		t.Fatalf("Polish: %v", err)
	}
	if len(f.last) == 0 || !strings.Contains(f.last[0].Content, "MARKER-XYZ") {
		t.Fatal("custom prompt was not sent as the system message")
	}
	if !strings.Contains(f.last[0].Content, "输出硬约束") {
		t.Fatal("anchor contract was not appended to the custom prompt")
	}
}
