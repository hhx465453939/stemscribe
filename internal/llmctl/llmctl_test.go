package llmctl

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hhx465453939/stemscribe/internal/config"
	"github.com/hhx465453939/stemscribe/internal/llmstore"
)

const srtSample = `1
00:00:03,000 --> 00:00:07,000
第一句话

2
00:00:08,500 --> 00:00:11,000
第二句话
`

func TestParseSRT(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/a.srt"
	if err := os.WriteFile(path, []byte(srtSample), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := parseInput(path, "")
	if err != nil {
		t.Fatalf("parseInput: %v", err)
	}
	if len(got.Segments) != 2 {
		t.Fatalf("segments = %d, want 2", len(got.Segments))
	}
	if got.Segments[0].StartMS != 3000 || got.Segments[1].StartMS != 8500 {
		t.Fatalf("timestamps = %d, %d", got.Segments[0].StartMS, got.Segments[1].StartMS)
	}
	if got.Segments[1].Text != "第二句话" {
		t.Fatalf("text = %q", got.Segments[1].Text)
	}
}

func TestParseVTT(t *testing.T) {
	body := "WEBVTT\n\n00:03.000 --> 00:07.000 align:start\nHello\n"
	segs, err := parseVTT(body)
	if err != nil {
		t.Fatalf("parseVTT: %v", err)
	}
	if len(segs) != 1 || segs[0].StartMS != 3000 || segs[0].EndMS != 7000 {
		t.Fatalf("vtt cue = %+v", segs)
	}
}

func TestParseTranscriptJSON(t *testing.T) {
	body := `{"segments":[{"start_ms":1000,"end_ms":2000,"text":"hello"}]}`
	segs, err := parseTranscriptJSON(body)
	if err != nil {
		t.Fatalf("parseTranscriptJSON: %v", err)
	}
	if len(segs) != 1 || segs[0].Text != "hello" {
		t.Fatalf("json segments = %+v", segs)
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		`a/b:c*d?e"f<g>h|i`: "a-b-c-d-e-f-g-h-i",
		"  会议记录  ":          "会议记录",
		"":                  "text",
	}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

// mockGateway is a perfect model: it echoes the anchored lines back unchanged.
// That is exactly what a correct polish must preserve, and it keeps the test
// focused on transport, parsing and artifact writing rather than model quality.
func mockGateway(t *testing.T, onSystem func(string)) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "mock-1"}}})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		user := ""
		for _, m := range req.Messages {
			if m.Role == "user" {
				user = m.Content
			}
			if m.Role == "system" && onSystem != nil {
				onSystem(m.Content)
			}
		}
		user = strings.TrimPrefix(user, "<transcript>\n")
		user = strings.TrimSuffix(user, "\n</transcript>")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": user}}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 10},
		})
	})
	return httptest.NewServer(mux)
}

func TestWorkspaceEndToEnd(t *testing.T) {
	srv := mockGateway(t, nil)
	defer srv.Close()

	workdir := t.TempDir()
	outDir := t.TempDir()
	st, err := llmstore.Open(workdir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Upsert(llmstore.Provider{
		ID: "gw", Label: "Mock", BaseURL: srv.URL + "/v1", Enabled: true,
	}, nil); err != nil {
		t.Fatal(err)
	}
	svc := llmstore.NewService(st)
	if _, err = svc.Refresh(t.Context(), "gw"); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if _, err = st.SetSelected("gw", []string{"mock-1"}); err != nil {
		t.Fatal(err)
	}

	jobs := New(workdir, svc)
	id, err := jobs.Start(Request{
		Text:       srtSample,
		ProviderID: "gw",
		ModelID:    "mock-1",
		OutputDir:  outDir,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	final := waitJob(t, jobs, id)

	if final.State != StateDone {
		t.Fatalf("state = %s, message = %s", final.State, final.Message)
	}
	if final.OutputPath == "" {
		t.Fatal("no output path")
	}
	md, err := os.ReadFile(final.OutputPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	for _, anchor := range []string{"[00:00:03]", "[00:00:08]"} {
		if !strings.Contains(string(md), anchor) {
			t.Fatalf("output lost anchor %s:\n%s", anchor, md)
		}
	}
	if final.Degraded != 0 {
		t.Fatalf("degraded = %d, want 0", final.Degraded)
	}

	raw, err := os.ReadFile(final.MetaPath)
	if err != nil {
		t.Fatalf("read meta: %v", err)
	}
	var meta artifactMeta
	if err = json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("parse meta: %v", err)
	}
	if meta.ProviderID != "gw" || meta.ModelID != "mock-1" || meta.PromptID == "" || meta.PromptHash == "" {
		t.Fatalf("meta missing provenance: %+v", meta)
	}
	if meta.Blocks != 1 {
		t.Fatalf("blocks = %d, want 1", meta.Blocks)
	}
}

func TestWorkspaceUsesSavedPrompt(t *testing.T) {
	var mu sync.Mutex
	seen := ""
	srv := mockGateway(t, func(system string) {
		mu.Lock()
		seen = system
		mu.Unlock()
	})
	defer srv.Close()

	workdir := t.TempDir()
	outDir := t.TempDir()
	st, err := llmstore.Open(workdir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Upsert(llmstore.Provider{
		ID: "gw", Label: "Mock", BaseURL: srv.URL + "/v1", Enabled: true,
	}, nil); err != nil {
		t.Fatal(err)
	}
	svc := llmstore.NewService(st)
	if _, err = svc.Refresh(t.Context(), "gw"); err != nil {
		t.Fatal(err)
	}
	if _, err = st.SetSelected("gw", []string{"mock-1"}); err != nil {
		t.Fatal(err)
	}

	layout, err := config.NewLayout(workdir)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := layout.Load()
	if err != nil {
		t.Fatal(err)
	}
	settings.LLM.PolishPrompt = "MARKER-LLMCTL 请保留术语"
	if err = layout.Save(settings); err != nil {
		t.Fatal(err)
	}

	jobs := New(workdir, svc)
	id, err := jobs.Start(Request{
		Text:       srtSample,
		ProviderID: "gw",
		ModelID:    "mock-1",
		OutputDir:  outDir,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	final := waitJob(t, jobs, id)
	if final.State != StateDone {
		t.Fatalf("state = %s, message = %s", final.State, final.Message)
	}
	mu.Lock()
	system := seen
	mu.Unlock()
	if !strings.Contains(system, "MARKER-LLMCTL") {
		t.Fatal("workspace did not use the saved prompt")
	}
	if !strings.Contains(system, "输出硬约束") {
		t.Fatal("anchor contract missing from the workspace request")
	}
	if final.PromptID != "custom" {
		t.Fatalf("prompt id = %q, want custom", final.PromptID)
	}
}

func waitJob(t *testing.T, jobs *Service, id string) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, ok := jobs.Get(id)
		if !ok {
			t.Fatalf("job %s disappeared", id)
		}
		if st.State == StateDone || st.State == StateFailed || st.State == StateCanceled {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	st, _ := jobs.Get(id)
	t.Fatalf("job did not settle: %+v", st)
	return st
}
