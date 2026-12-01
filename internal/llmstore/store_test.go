package llmstore

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hhx465453939/stemscribe/internal/provider"
	"github.com/hhx465453939/stemscribe/internal/vault"
)

func strPtr(s string) *string { return &s }

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return st, dir
}

func TestProviderRoundTrip(t *testing.T) {
	st, dir := newStore(t)
	const secret = "k1"
	if _, err := st.Upsert(Provider{
		ID: "gw", Label: "Gateway", BaseURL: "http://127.0.0.1:8080/v1", TimeoutS: 30, Enabled: true,
	}, strPtr(secret)); err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "config", "providers.json"))
	if err != nil {
		t.Fatalf("read providers.json: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatal("providers.json contains the API key in plaintext")
	}

	v, ok := st.Get("gw")
	if !ok || !v.HasSecret {
		t.Fatalf("HasSecret = %v, want true", v.HasSecret)
	}

	if vault.Available() {
		secretPath := filepath.Join(dir, "config", "secrets.bin")
		sealed, readErr := os.ReadFile(secretPath)
		if readErr != nil {
			t.Fatalf("read secrets.bin: %v", readErr)
		}
		if strings.Contains(string(sealed), secret) {
			t.Fatal("secrets.bin contains the API key in plaintext")
		}
		reopened, openErr := Open(dir)
		if openErr != nil {
			t.Fatalf("reopen: %v", openErr)
		}
		if got := reopened.Key("gw"); got != secret {
			t.Fatalf("key after reopen = %q, want the stored key", got)
		}
	}
}

func TestSaveKeepsModelsAndSecret(t *testing.T) {
	st, _ := newStore(t)
	if _, err := st.Upsert(Provider{ID: "gw", BaseURL: "http://x/v1", Enabled: true}, strPtr("k2")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ReplaceModels("gw", MergeModels(nil, []provider.ModelInfo{{ID: "a"}, {ID: "b"}})); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetSelected("gw", []string{"b"}); err != nil {
		t.Fatal(err)
	}
	// Saving the form again must not wipe models or the key.
	v, err := st.Upsert(Provider{ID: "gw", Label: "renamed", BaseURL: "http://x/v1", Enabled: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !v.HasSecret {
		t.Fatal("HasSecret became false after a key-less save")
	}
	if len(v.Models) != 2 {
		t.Fatalf("models = %d, want 2", len(v.Models))
	}
	selected := 0
	for _, m := range v.Models {
		if m.Selected {
			selected++
		}
	}
	if selected != 1 {
		t.Fatalf("selected = %d, want 1", selected)
	}
}

func TestMergeModelsRules(t *testing.T) {
	manual := provider.Caps{ContextWindow: 200000, MaxOutputTokens: 8192}
	existing := []provider.Model{
		{ID: "keep", Caps: manual, CapsSource: provider.CapsManual, Selected: true,
			Params: provider.Params{Temperature: 0.7, MaxTokens: 4096}},
		{ID: "gone", Selected: true},
	}
	got := MergeModels(existing, []provider.ModelInfo{
		{ID: "keep"},
		{ID: "new", Display: "New Model", ContextWindow: 1000000, MaxOutput: 384000, Reasoning: true},
		{ID: "new"},
	})

	if len(got) != 3 {
		t.Fatalf("len = %d, want 3 (deduped live + stale)", len(got))
	}
	if got[0].ID != "keep" || got[0].CapsSource != provider.CapsManual || !got[0].Selected {
		t.Fatalf("existing model lost manual caps or selection: %+v", got[0])
	}
	if got[0].Params.Temperature != 0.7 {
		t.Fatalf("existing params lost: %+v", got[0].Params)
	}
	if got[1].ID != "new" || got[1].Selected || got[1].CapsSource != provider.CapsProbe {
		t.Fatalf("new model should be probe-sourced and unselected: %+v", got[1])
	}
	if got[1].Caps.ContextWindow != 1000000 || got[1].Caps.MaxOutputTokens != 384000 || !got[1].Caps.ReasoningSupport {
		t.Fatalf("endpoint caps were dropped: %+v", got[1].Caps)
	}
	if got[1].Display != "New Model" {
		t.Fatalf("endpoint display name lost: %+v", got[1])
	}
	if got[2].ID != "gone" || !got[2].Stale {
		t.Fatalf("missing model should be marked stale, not deleted: %+v", got[2])
	}
	if !got[2].Selected {
		t.Fatal("stale model should keep its selection so re-adding it restores the allow-list")
	}
}


// CHG-0025 AC-11: a refresh must correct probe-sourced caps, not keep stale ones.
func TestMergeModelsRefreshesProbeCaps(t *testing.T) {
	existing := []provider.Model{{
		ID: "opencode-go/ds", Caps: provider.Caps{ContextWindow: 131072, MaxOutputTokens: 4096},
		CapsSource: provider.CapsProbe, Selected: true,
	}}
	got := MergeModels(existing, []provider.ModelInfo{{
		ID: "opencode-go/ds", ContextWindow: 1000000, MaxOutput: 384000, Reasoning: true,
	}})
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].Caps.ContextWindow != 1000000 || got[0].Caps.MaxOutputTokens != 384000 || !got[0].Caps.ReasoningSupport {
		t.Fatalf("probe caps not refreshed: %+v", got[0].Caps)
	}
	if got[0].CapsSource != provider.CapsProbe || !got[0].Selected {
		t.Fatalf("refresh must keep source/selection: %+v", got[0])
	}
}

// Manual caps are a user decision: refresh must not overwrite them.
func TestMergeModelsKeepsManualCaps(t *testing.T) {
	existing := []provider.Model{{
		ID: "m", Caps: provider.Caps{ContextWindow: 200000}, CapsSource: provider.CapsManual,
	}}
	got := MergeModels(existing, []provider.ModelInfo{{ID: "m", ContextWindow: 1000000, MaxOutput: 384000}})
	if got[0].Caps.ContextWindow != 200000 {
		t.Fatalf("manual caps overwritten: %+v", got[0].Caps)
	}
}

// A listing with only ids must not clobber capability facts.
func TestMergeModelsBareIDKeepsCaps(t *testing.T) {
	existing := []provider.Model{{
		ID: "m", Caps: provider.Caps{ContextWindow: 262144}, CapsSource: provider.CapsProbe,
	}}
	got := MergeModels(existing, []provider.ModelInfo{{ID: "m"}})
	if got[0].Caps.ContextWindow != 262144 {
		t.Fatalf("bare id overwrote caps: %+v", got[0].Caps)
	}
}

func TestRefreshKeepsCaps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"id": "alpha"}, {"id": "beta"}},
		})
	}))
	defer srv.Close()

	st, _ := newStore(t)
	if _, err := st.Upsert(Provider{ID: "gw", BaseURL: srv.URL + "/v1", Enabled: true}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ReplaceModels("gw", []provider.Model{{
		ID: "alpha", Caps: provider.Caps{ContextWindow: 999999}, CapsSource: provider.CapsManual,
		Selected: true, Params: provider.Params{Temperature: 0.9},
	}}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(st)
	v, err := svc.Refresh(context.Background(), "gw")
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if len(v.Models) != 2 {
		t.Fatalf("models = %d, want 2", len(v.Models))
	}
	alpha := v.Models[0]
	if alpha.Caps.ContextWindow != 999999 || alpha.CapsSource != provider.CapsManual || !alpha.Selected {
		t.Fatalf("refresh clobbered manual caps/selection: %+v", alpha)
	}
	if alpha.Params.Temperature != 0.9 {
		t.Fatalf("refresh clobbered params: %+v", alpha.Params)
	}
}

func TestAuthFailureFlat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
	}))
	defer srv.Close()

	st, _ := newStore(t)
	if _, err := st.Upsert(Provider{ID: "gw", BaseURL: srv.URL + "/v1", Enabled: true}, strPtr("bad")); err != nil {
		t.Fatal(err)
	}
	res := NewService(st).Test(context.Background(), "gw")
	if res.OK {
		t.Fatal("Test reported OK for a 401")
	}
	if res.ErrorKind != string(provider.ErrAuth) {
		t.Fatalf("ErrorKind = %q, want %q", res.ErrorKind, provider.ErrAuth)
	}
	if res.Status != http.StatusUnauthorized {
		t.Fatalf("Status = %d, want 401", res.Status)
	}
}

func TestAddModelManual(t *testing.T) {
	st, _ := newStore(t)
	if _, err := st.Upsert(Provider{ID: "gw", BaseURL: "http://x/v1", Enabled: true}, nil); err != nil {
		t.Fatal(err)
	}
	v, err := st.AddModel("gw", "manual-1", "Manual One")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Models) != 1 || !v.Models[0].Selected || v.Models[0].CapsSource != provider.CapsManual {
		t.Fatalf("manual model = %+v", v.Models)
	}
	if _, err = st.AddModel("gw", "manual-1", ""); err == nil {
		t.Fatal("duplicate manual model should be refused")
	}
}
