package runctl

import (
	"strings"
	"testing"

	"github.com/hhx465453939/stemscribe/internal/config"
)

func TestPolishHash(t *testing.T) {
	base := polishHash("gw", "m1", "clean-transcript", "h1")
	if base == "" {
		t.Fatal("empty hash")
	}
	if base == polishHash("gw2", "m1", "clean-transcript", "h1") {
		t.Fatal("provider change did not change the hash")
	}
	if base == polishHash("gw", "m2", "clean-transcript", "h1") {
		t.Fatal("model change did not change the hash")
	}
	if base == polishHash("gw", "m1", "other", "h1") {
		t.Fatal("prompt id change did not change the hash")
	}
	if base == polishHash("gw", "m1", "clean-transcript", "h2") {
		t.Fatal("prompt version change did not change the hash")
	}
	if base != polishHash("gw", "m1", "clean-transcript", "h1") {
		t.Fatal("same inputs produced different hashes")
	}
}


// CHG-0025 AC-07: "requested but no model" must not look like "not requested".
func TestBuildPolisherMissingModel(t *testing.T) {
	p, _, _, err := buildPolisher(config.Layout{}, &PolishOptions{ProviderID: "gw"}, "")
	if err == nil {
		t.Fatal("expected an error when polishing is requested without a model")
	}
	if p != nil {
		t.Fatal("a half-configured polisher must not be returned")
	}
	if !strings.Contains(err.Error(), "no model") {
		t.Fatalf("error = %q, want it to name the missing model", err)
	}
}

// Not requested is still a silent no-op: the user did not ask for polish.
func TestBuildPolisherNotRequested(t *testing.T) {
	p, label, prompt, err := buildPolisher(config.Layout{}, nil, "")
	if err != nil || p != nil || label != "" || prompt != "" {
		t.Fatalf("nil options: p=%v label=%q prompt=%q err=%v", p, label, prompt, err)
	}
}

func TestTotalStagesCountsPolish(t *testing.T) {
	cases := []struct {
		separate, polish bool
		want             int
	}{
		{true, false, 8},
		{true, true, 9},
		{false, false, 7},
		{false, true, 8},
	}
	for _, c := range cases {
		if got := TotalStages(c.separate, c.polish); got != c.want {
			t.Errorf("TotalStages(%v,%v) = %d, want %d", c.separate, c.polish, got, c.want)
		}
	}
}
