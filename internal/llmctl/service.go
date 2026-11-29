// Package llmctl runs the standalone polish workspace: one text in, one
// Markdown document and a provenance sidecar out.
//
// It is deliberately separate from runctl: polishing consumes an existing text
// file, does not touch the GPU queue, and must stay usable while a transcription
// run is in progress. Polishing the same text twice is cheap and independent.
package llmctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hhx465453939/stemscribe/internal/config"
	"github.com/hhx465453939/stemscribe/internal/fsutil"
	"github.com/hhx465453939/stemscribe/internal/llmstore"
	"github.com/hhx465453939/stemscribe/internal/polish"
	"github.com/hhx465453939/stemscribe/internal/provider"
)

// State is the lifecycle of one workspace job.
type State string

const (
	StateQueued   State = "queued"
	StateRunning  State = "running"
	StateDone     State = "done"
	StateFailed   State = "failed"
	StateCanceled State = "canceled"
)

// ErrBusy means another polish job is already running. Serial is deliberate: one
// gateway should not be hammered by a queue the user did not ask for.
var ErrBusy = errors.New("a polish job is already running")

var (
	ErrJobNotFound = errors.New("polish job not found")
	ErrNotRunning  = errors.New("polish job is not running")
)

// Request is one workspace job. Exactly one of InputPath/Text must be set.
type Request struct {
	InputPath  string `json:"input_path"`
	Text       string `json:"text"`
	Title      string `json:"title"`
	ProviderID string `json:"provider"`
	ModelID    string `json:"model"`
	PromptID   string `json:"prompt_id"`
	OutputDir  string `json:"output_dir"`
}

// Status is the observable state of a job. It carries no secrets: provider and
// model ids are safe, the key never enters this struct.
type Status struct {
	ID            string `json:"id"`
	State         State  `json:"state"`
	InputPath     string `json:"input_path,omitempty"`
	Title         string `json:"title"`
	ProviderID    string `json:"provider"`
	ProviderLabel string `json:"provider_label,omitempty"`
	ModelID       string `json:"model"`
	PromptID      string `json:"prompt_id,omitempty"`
	OutputPath    string `json:"output_path,omitempty"`
	MetaPath      string `json:"meta_path,omitempty"`
	Message       string `json:"message,omitempty"`
	Percent       int    `json:"percent"`
	Blocks        int    `json:"blocks"`
	Degraded      int    `json:"degraded"`
	Invented      int    `json:"invented"`
	ElapsedMS     int64  `json:"elapsed_ms"`
	StartedAt     string `json:"started_at"`
	EndedAt       string `json:"ended_at,omitempty"`
	Preview       string `json:"preview,omitempty"`
}

// artifactMeta is the sidecar that makes a polished file reproducible.
type artifactMeta struct {
	Schema        int            `json:"schema"`
	ProviderID    string         `json:"provider_id"`
	ProviderLabel string         `json:"provider_label"`
	ModelID       string         `json:"model_id"`
	PromptID      string         `json:"prompt_id"`
	PromptHash    string         `json:"prompt_hash"`
	Source        string         `json:"source"`
	Title         string         `json:"title"`
	Blocks        int            `json:"blocks"`
	Degraded      int            `json:"degraded"`
	Invented      int            `json:"invented"`
	Usage         provider.Usage `json:"usage"`
	ElapsedMS     int64          `json:"elapsed_ms"`
	CreatedAt     string         `json:"created_at"`
}

type job struct {
	status       Status
	parsed       parsedInput
	req          Request
	customPrompt string
}

// Service owns the job state machine.
type Service struct {
	mu      sync.Mutex
	workdir string
	llm     *llmstore.Service
	seq     int
	byID    map[string]*job
	latest  string
	cancels map[string]context.CancelFunc
	working bool
}

// New creates an empty service. workdir is where the default output folder lives.
func New(workdir string, llm *llmstore.Service) *Service {
	return &Service{
		workdir: workdir,
		llm:     llm,
		byID:    map[string]*job{},
		cancels: map[string]context.CancelFunc{},
	}
}

// Start validates, parses and launches a job. It returns immediately; progress is
// read through Get/Latest, and every percent comes from a finished block.
func (s *Service) Start(req Request) (string, error) {
	if s.llm == nil {
		return "", errors.New("LLM provider store is not available")
	}
	if strings.TrimSpace(req.InputPath) != "" && strings.TrimSpace(req.Text) != "" {
		return "", errors.New("choose either a file or pasted text, not both")
	}
	if strings.TrimSpace(req.ProviderID) == "" {
		return "", errors.New("provider is required")
	}
	if strings.TrimSpace(req.ModelID) == "" {
		return "", errors.New("model is required")
	}
	client, prov, err := s.llm.Client(req.ProviderID)
	if err != nil {
		return "", err
	}
	model, ok := s.llm.FindModel(req.ProviderID, req.ModelID)
	if !ok {
		return "", fmt.Errorf("model %q is not in provider %q; refresh the model list first", req.ModelID, req.ProviderID)
	}

	parsed, err := parseInput(req.InputPath, req.Text)
	if err != nil {
		return "", err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = parsed.Title
	}
	wd := s.workdir
	if wd == "" {
		if wd, err = config.DefaultWorkdir(); err != nil {
			return "", err
		}
	}
	customPrompt := ""
	if layout, layoutErr := config.NewLayout(wd); layoutErr == nil {
		if settings, loadErr := layout.Load(); loadErr == nil {
			customPrompt = settings.LLM.PolishPrompt
		}
	}
	outDir := strings.TrimSpace(req.OutputDir)
	if outDir == "" {
		outDir = filepath.Join(wd, "libraries", "polish")
	}
	if err = fsutil.CheckWritableDir(outDir); err != nil {
		return "", err
	}

	promptID := polish.PromptIDFor(customPrompt)

	s.mu.Lock()
	if s.working {
		s.mu.Unlock()
		return "", ErrBusy
	}
	s.seq++
	id := fmt.Sprintf("p-%d", s.seq)
	j := &job{
		status: Status{
			ID:            id,
			State:         StateQueued,
			InputPath:     parsed.Source,
			Title:         title,
			ProviderID:    prov.ID,
			ProviderLabel: prov.Label,
			ModelID:       model.ID,
			PromptID:      promptID,
			StartedAt:     time.Now().UTC().Format(time.RFC3339),
		},
		parsed:       parsed,
		req:          req,
		customPrompt: customPrompt,
	}
	j.req.OutputDir = outDir
	s.byID[id] = j
	s.latest = id
	s.working = true
	ctx, cancel := context.WithCancel(context.Background())
	s.cancels[id] = cancel
	s.mu.Unlock()

	go s.execute(ctx, j, client, model)
	return id, nil
}

func (s *Service) execute(ctx context.Context, j *job, client *provider.Client, model provider.Model) {
	defer func() {
		s.mu.Lock()
		delete(s.cancels, j.status.ID)
		s.working = false
		s.mu.Unlock()
	}()

	s.mu.Lock()
	j.status.State = StateRunning
	j.status.Percent = 0
	s.mu.Unlock()

	started := time.Now()
	req := polish.Request{
		Model:        model.ID,
		Client:       client,
		Caps:         model.Caps,
		Segments:     j.parsed.Segments,
		Text:         j.parsed.Text,
		Title:        j.status.Title,
		PromptID:     j.status.PromptID,
		CustomPrompt: j.customPrompt,
	}
	res, err := polish.Polish(ctx, req, func(done, total int) {
		s.mu.Lock()
		j.status.Blocks = total
		if total > 0 {
			p := done * 100 / total
			if p > 99 && done < total {
				p = 99
			}
			j.status.Percent = p
		}
		s.mu.Unlock()
	})
	elapsed := time.Since(started)

	s.mu.Lock()
	defer s.mu.Unlock()
	j.status.ElapsedMS = elapsed.Milliseconds()
	j.status.EndedAt = time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			j.status.State = StateCanceled
			j.status.Message = "stopped by user"
			return
		}
		j.status.State = StateFailed
		j.status.Message = err.Error()
		return
	}

	mdPath, metaPath, writeErr := writeArtifacts(j.req.OutputDir, j.status, model, res, elapsed)
	if writeErr != nil {
		j.status.State = StateFailed
		j.status.Message = writeErr.Error()
		return
	}
	j.status.OutputPath = mdPath
	j.status.MetaPath = metaPath
	j.status.Preview = preview(res.Markdown)
	j.status.Percent = 100
	j.status.Blocks = res.Blocks
	j.status.Degraded = res.Degraded
	j.status.Invented = res.Invented
	j.status.State = StateDone
}

// Cancel stops a running job. A stopped job is "canceled", not "failed".
func (s *Service) Cancel(id string) error {
	s.mu.Lock()
	j, ok := s.byID[id]
	if !ok {
		s.mu.Unlock()
		return ErrJobNotFound
	}
	if j.status.State != StateRunning && j.status.State != StateQueued {
		s.mu.Unlock()
		return ErrNotRunning
	}
	cancel := s.cancels[id]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// Get returns a snapshot by id.
func (s *Service) Get(id string) (Status, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.byID[id]
	if !ok {
		return Status{}, false
	}
	return j.status, true
}

// Latest returns the most recent job, which is what a reloaded page needs.
func (s *Service) Latest() (Status, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.byID[s.latest]
	if !ok {
		return Status{}, false
	}
	return j.status, true
}

func writeArtifacts(outDir string, st Status, model provider.Model, res polish.Result, elapsed time.Duration) (mdPath, metaPath string, err error) {
	slug := slugify(st.Title)
	base := "polished-" + slug + "-" + time.Now().UTC().Format("20060102-150405")
	mdPath, metaPath, err = freePaths(outDir, base)
	if err != nil {
		return "", "", err
	}

	md := res.Markdown
	if !strings.HasSuffix(md, "\n") {
		md += "\n"
	}
	if err = fsutil.WriteFileAtomic(mdPath, []byte(md), 0o644); err != nil {
		return "", "", fmt.Errorf("write polished markdown: %w", err)
	}

	meta := artifactMeta{
		Schema:        1,
		ProviderID:    st.ProviderID,
		ProviderLabel: st.ProviderLabel,
		ModelID:       model.ID,
		PromptID:      res.PromptID,
		PromptHash:    res.PromptHash,
		Source:        st.InputPath,
		Title:         st.Title,
		Blocks:        res.Blocks,
		Degraded:      res.Degraded,
		Invented:      res.Invented,
		Usage:         res.Usage,
		ElapsedMS:     elapsed.Milliseconds(),
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	raw, marshErr := json.MarshalIndent(meta, "", "  ")
	if marshErr != nil {
		return "", "", fmt.Errorf("marshal polish meta: %w", marshErr)
	}
	if err = fsutil.WriteFileAtomic(metaPath, append(raw, '\n'), 0o644); err != nil {
		return "", "", fmt.Errorf("write polish meta: %w", err)
	}
	return mdPath, metaPath, nil
}

// freePaths avoids overwriting a previous result when two jobs finish inside the
// same second (or when the user re-runs the same text).
func freePaths(outDir, base string) (mdPath, metaPath string, err error) {
	for i := 0; i < 100; i++ {
		suffix := ""
		if i > 0 {
			suffix = fmt.Sprintf("-%d", i+1)
		}
		mdPath = filepath.Join(outDir, base+suffix+".md")
		metaPath = filepath.Join(outDir, base+suffix+".meta.json")
		_, mdErr := os.Stat(mdPath)
		_, metaErr := os.Stat(metaPath)
		if errors.Is(mdErr, os.ErrNotExist) && errors.Is(metaErr, os.ErrNotExist) {
			return mdPath, metaPath, nil
		}
	}
	return "", "", fmt.Errorf("cannot find a free output name for %q", base)
}

// slugify keeps the title readable while removing characters Windows forbids in
// file names. The "polished-" prefix also avoids reserved names like CON.
func slugify(title string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(title) {
		switch {
		case r < 0x20:
			continue
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), " .-")
	runes := []rune(out)
	if len(runes) > 48 {
		out = string(runes[:48])
	}
	out = strings.Trim(out, " .-")
	if out == "" {
		out = "text"
	}
	return out
}

func preview(markdown string) string {
	const maxLines = 40
	const maxRunes = 4000
	lines := strings.Split(markdown, "\n")
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	out := strings.Join(lines, "\n")
	runes := []rune(out)
	if len(runes) > maxRunes {
		out = string(runes[:maxRunes]) + "\n…"
	} else if len(strings.Split(markdown, "\n")) > maxLines {
		out += "\n…"
	}
	return out
}
