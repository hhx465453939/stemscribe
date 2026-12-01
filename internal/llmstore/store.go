// Package llmstore persists LLM endpoints and their model allow-list.
//
// Two facts drive the design:
//   - The endpoint list is user configuration and must survive a restart, so it
//     lives in <workdir>/config/providers.json (ADR-005).
//   - API keys are secrets and never live in that file. They are DPAPI-encrypted
//     into <workdir>/config/secrets.bin (ADR-008), and every value returned to the
//     UI carries only HasSecret.
package llmstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/hhx465453939/stemscribe/internal/config"
	"github.com/hhx465453939/stemscribe/internal/fsutil"
	"github.com/hhx465453939/stemscribe/internal/provider"
)

// Schema is the providers.json shape version. Load rejects a future version
// rather than silently dropping fields it does not understand.
const Schema = 1

// DefaultPromptID is the built-in transcript-cleaning prompt (see internal/polish).
const DefaultPromptID = config.DefaultPolishPrompt

// Provider is one configured endpoint. It deliberately has no key field: a key
// in this struct would eventually be serialised by accident.
type Provider struct {
	ID           string            `json:"id"`
	Label        string            `json:"label"`
	Kind         provider.Kind     `json:"kind"`
	BaseURL      string            `json:"base_url"`
	TimeoutS     int               `json:"timeout_s"`
	Enabled      bool              `json:"enabled"`
	InsecureTLS  bool              `json:"insecure_tls"`
	ExtraHeaders map[string]string `json:"extra_headers,omitempty"`
	Models       []provider.Model  `json:"models"`
}

// View is the safe projection returned by the API: configuration plus a boolean
// that says whether a key exists. The key itself never leaves the process.
type View struct {
	Provider
	HasSecret bool `json:"has_secret"`
	// SecretsPersisted is false when the platform has no secret store; the key
	// still works for this process but will not survive a restart. The UI must say
	// so instead of pretending the key was saved.
	SecretsPersisted bool `json:"secrets_persisted"`
}

// File is the on-disk shape.
type File struct {
	Schema    int        `json:"schema"`
	Providers []Provider `json:"providers"`
}

// Store owns providers.json and secrets.bin.
type Store struct {
	mu       sync.Mutex
	dir      string
	file     File
	keys     map[string]string
	vaultErr error
}

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// Open loads (or initialises) the provider store under workdir.
//
// A missing file is the normal first-run state. A corrupt file is an error: a
// silently reset provider list would make the user re-enter a key they cannot see.
func Open(workdir string) (*Store, error) {
	if strings.TrimSpace(workdir) == "" {
		return nil, errors.New("workdir must not be empty")
	}
	layout, err := config.NewLayout(workdir)
	if err != nil {
		return nil, err
	}
	if err = layout.Ensure(); err != nil {
		return nil, err
	}
	s := &Store{dir: layout.Root, file: File{Schema: Schema}, keys: map[string]string{}}

	raw, err := os.ReadFile(layout.ProvidersFile())
	switch {
	case errors.Is(err, os.ErrNotExist):
		// First run: keep the empty default.
	case err != nil:
		return nil, fmt.Errorf("read providers: %w", err)
	default:
		if err = json.Unmarshal(raw, &s.file); err != nil {
			return nil, fmt.Errorf("parse providers: %w", err)
		}
		if s.file.Schema == 0 {
			s.file.Schema = Schema
		}
		if s.file.Schema != Schema {
			return nil, fmt.Errorf("providers schema %d unsupported (want %d)", s.file.Schema, Schema)
		}
	}
	// Missing keys. An unreadable secrets file must not brick the app: providers
	// stay listed, HasSecret is false, and the UI tells the user to re-enter.
	s.keys, s.vaultErr = loadSecrets(layout.SecretsFile())
	return s, nil
}

// List returns every provider in stable id order.
func (s *Store) List() []View {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]View, 0, len(s.file.Providers))
	for _, p := range s.file.Providers {
		out = append(out, s.viewLocked(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Get returns one provider.
func (s *Store) Get(id string) (View, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(id)
}

// Key returns the decrypted key for a provider (empty when none).
func (s *Store) Key(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keys[id]
}

// VaultError reports why secrets could not be read or written, if anything.
func (s *Store) VaultError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vaultErr
}

// Upsert creates or updates a provider. A nil key leaves the stored key alone;
// a non-nil empty key deletes it. That distinction is what lets the UI show
// "saved, type to replace" without re-sending the secret on every save.
func (s *Store) Upsert(p Provider, apiKey *string) (View, error) {
	p.ID = strings.TrimSpace(p.ID)
	if !idPattern.MatchString(p.ID) {
		return View{}, fmt.Errorf("provider id %q is invalid (letters, digits, . _ -, max 64)", p.ID)
	}
	p.Label = strings.TrimSpace(p.Label)
	if p.Label == "" {
		p.Label = p.ID
	}
	p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if !strings.HasPrefix(p.BaseURL, "http://") && !strings.HasPrefix(p.BaseURL, "https://") {
		return View{}, fmt.Errorf("base URL must start with http:// or https://")
	}
	if p.Kind == "" {
		p.Kind = provider.KindOpenAICompat
	}
	if p.Kind != provider.KindOpenAICompat && p.Kind != provider.KindAnthropic {
		return View{}, fmt.Errorf("unsupported provider kind %q", p.Kind)
	}
	if p.TimeoutS <= 0 {
		p.TimeoutS = 300
	}
	if p.TimeoutS > 3600 {
		return View{}, fmt.Errorf("timeout must be between 1 and 3600 seconds")
	}
	for k := range p.ExtraHeaders {
		if strings.EqualFold(k, "authorization") || strings.EqualFold(k, "x-api-key") {
			return View{}, fmt.Errorf("extra header %q cannot override the credential", k)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	before := append([]Provider(nil), s.file.Providers...)
	keysBefore := make(map[string]string, len(s.keys))
	for k, v := range s.keys {
		keysBefore[k] = v
	}

	idx := -1
	for i := range s.file.Providers {
		if s.file.Providers[i].ID == p.ID {
			idx = i
			break
		}
	}
	if idx >= 0 {
		// Never let a save wipe the discovered model list: the form does not carry
		// models, and losing the allow-list on every save would be invisible until
		// the next run could not find a model.
		p.Models = s.file.Providers[idx].Models
		s.file.Providers[idx] = p
	} else {
		p.Models = []provider.Model{}
		s.file.Providers = append(s.file.Providers, p)
	}
	if apiKey != nil {
		if *apiKey == "" {
			delete(s.keys, p.ID)
		} else {
			s.keys[p.ID] = strings.TrimSpace(*apiKey)
		}
	}
	if err := s.persistLocked(); err != nil {
		s.file.Providers = before
		s.keys = keysBefore
		return View{}, err
	}
	view, _ := s.getLocked(p.ID)
	return view, nil
}

// Delete removes a provider and its key.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := append([]Provider(nil), s.file.Providers...)
	out := s.file.Providers[:0]
	found := false
	for _, p := range s.file.Providers {
		if p.ID == id {
			found = true
			continue
		}
		out = append(out, p)
	}
	if !found {
		return fmt.Errorf("unknown provider %q", id)
	}
	s.file.Providers = out
	delete(s.keys, id)
	if err := s.persistLocked(); err != nil {
		s.file.Providers = before
		return err
	}
	return nil
}

// SetSelected replaces the allow-list. Unknown model ids are ignored rather than
// invented; an empty list is valid and means "nothing selectable".
func (s *Store) SetSelected(id string, selected []string) (View, error) {
	want := make(map[string]bool, len(selected))
	for _, m := range selected {
		want[m] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.file.Providers {
		if s.file.Providers[i].ID != id {
			continue
		}
		for j := range s.file.Providers[i].Models {
			s.file.Providers[i].Models[j].Selected = want[s.file.Providers[i].Models[j].ID]
		}
		if err := s.saveFileLocked(); err != nil {
			return View{}, err
		}
		return s.viewLocked(s.file.Providers[i]), nil
	}
	return View{}, fmt.Errorf("unknown provider %q", id)
}

// AddModel inserts a manually named model. Needed for protocols without a model
// listing (Anthropic) and for gateways that hide some models from /v1/models.
// A manually added model is selected by default: typing it is a stronger signal
// than ticking a box.
func (s *Store) AddModel(providerID, modelID, display string) (View, error) {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return View{}, fmt.Errorf("model id must not be empty")
	}
	display = strings.TrimSpace(display)
	if display == "" {
		display = modelID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.file.Providers {
		if s.file.Providers[i].ID != providerID {
			continue
		}
		for _, m := range s.file.Providers[i].Models {
			if m.ID == modelID {
				return View{}, fmt.Errorf("model %q already exists", modelID)
			}
		}
		caps := provider.ConservativeDefaults()
		s.file.Providers[i].Models = append(s.file.Providers[i].Models, provider.Model{
			ID:         modelID,
			Display:    display,
			Caps:       caps,
			CapsSource: provider.CapsManual,
			Params:     provider.DefaultParams(caps),
			Selected:   true,
		})
		if err := s.saveFileLocked(); err != nil {
			return View{}, err
		}
		return s.viewLocked(s.file.Providers[i]), nil
	}
	return View{}, fmt.Errorf("unknown provider %q", providerID)
}

// MergeModels applies the refresh rules from docs/LLM-PROVIDERS.md §5:
// existing models keep params/caps/selection, new ones get conservative
// defaults, and models the endpoint stopped listing are marked stale (never
// deleted, because that would silently lose a user's manual changes).
func MergeModels(existing []provider.Model, infos []provider.ModelInfo) []provider.Model {
	byID := make(map[string]provider.Model, len(existing))
	for _, m := range existing {
		byID[m.ID] = m
	}
	seen := make(map[string]bool, len(infos))
	out := make([]provider.Model, 0, len(infos)+len(existing))
	for _, info := range infos {
		id := strings.TrimSpace(info.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if m, ok := byID[id]; ok {
			m.Stale = false
			// Caps that came from the endpoint are the endpoint's facts and must
			// follow it. Keeping the old value is how every existing model stayed
			// at the 4096 probe default even after a refresh (CHG-0025 AC-11).
			// Manual caps are a user decision and are never overwritten.
			if m.CapsSource != provider.CapsManual && info.HasCaps() {
				m.Caps = capsFromEndpoint(info)
				if m.CapsSource == "" {
					m.CapsSource = provider.CapsProbe
				}
			}
			out = append(out, m)
			continue
		}
		caps := capsFromEndpoint(info)
		display := strings.TrimSpace(info.Display)
		if display == "" {
			display = id
		}
		out = append(out, provider.Model{
			ID:         id,
			Display:    display,
			Caps:       caps,
			CapsSource: provider.CapsProbe,
			Params:     provider.DefaultParams(caps),
		})
	}
	// Keep stale entries after the live ones, in their original order.
	for _, m := range existing {
		if seen[m.ID] {
			continue
		}
		m.Stale = true
		out = append(out, m)
	}
	return out
}

// capsFromEndpoint turns the endpoint's advertised facts into a capability
// matrix, falling back to conservative values only for what it did not send.
//
// This is the difference between "a 1M-context, 384k-output reasoning model" and
// "131k/4096": the latter made every polish retry ask for 4096 tokens, all of
// which the model spent on reasoning before producing any answer (CHG-0025).
func capsFromEndpoint(info provider.ModelInfo) provider.Caps {
	caps := provider.ConservativeDefaults()
	if info.ContextWindow > 0 {
		caps.ContextWindow = info.ContextWindow
	}
	if info.MaxOutput > 0 {
		caps.MaxOutputTokens = info.MaxOutput
	}
	caps.Vision = info.Vision
	caps.Tools = info.Tools
	caps.ReasoningSupport = info.Reasoning
	caps.Streaming = info.Streaming || caps.Streaming
	return caps
}

// ReplaceModels stores a refresh result. Exported for the service and tests.
func (s *Store) ReplaceModels(id string, models []provider.Model) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.file.Providers {
		if s.file.Providers[i].ID != id {
			continue
		}
		s.file.Providers[i].Models = models
		if err := s.saveFileLocked(); err != nil {
			return View{}, err
		}
		return s.viewLocked(s.file.Providers[i]), nil
	}
	return View{}, fmt.Errorf("unknown provider %q", id)
}

func (s *Store) viewLocked(p Provider) View {
	_, has := s.keys[p.ID]
	return View{Provider: p, HasSecret: has, SecretsPersisted: has && s.vaultErr == nil}
}

func (s *Store) getLocked(id string) (View, bool) {
	for _, p := range s.file.Providers {
		if p.ID == id {
			return s.viewLocked(p), true
		}
	}
	return View{}, false
}

// persistLocked writes secrets first, then the provider file. Writing the key
// first means a failure cannot leave a provider that claims HasSecret while the
// secret file was never updated.
func (s *Store) persistLocked() error {
	layout, err := config.NewLayout(s.dir)
	if err != nil {
		return err
	}
	if err = saveSecrets(layout.SecretsFile(), s.keys, &s.vaultErr); err != nil {
		return err
	}
	return s.saveFileLocked()
}

func (s *Store) saveFileLocked() error {
	layout, err := config.NewLayout(s.dir)
	if err != nil {
		return err
	}
	s.file.Schema = Schema
	if s.file.Providers == nil {
		s.file.Providers = []Provider{}
	}
	raw, err := json.MarshalIndent(s.file, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal providers: %w", err)
	}
	raw = append(raw, '\n')
	if err = fsutil.WriteFileAtomic(layout.ProvidersFile(), raw, 0o600); err != nil {
		return fmt.Errorf("save providers: %w", err)
	}
	return nil
}
