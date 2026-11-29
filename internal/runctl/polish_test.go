package runctl

import "testing"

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
