package llmstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hhx465453939/stemscribe/internal/provider"
)

// ErrNoModelListing is returned for protocols that have no model list endpoint.
// It is not a failure of the endpoint: Anthropic simply does not offer one.
var ErrNoModelListing = errors.New("this protocol has no model listing endpoint; add models manually")

// Service turns stored configuration into provider clients and answers the
// questions the settings page asks: is this endpoint alive, and what models does
// it have.
type Service struct {
	store *Store
}

// NewService wraps a store.
func NewService(store *Store) *Service { return &Service{store: store} }

// Store exposes the underlying store (handlers need List/Get for views).
func (s *Service) Store() *Store { return s.store }

// Client builds a client for a provider, injecting the decrypted key.
func (s *Service) Client(id string) (*provider.Client, Provider, error) {
	v, ok := s.store.Get(id)
	if !ok {
		return nil, Provider{}, fmt.Errorf("unknown provider %q", id)
	}
	if !v.Enabled {
		return nil, Provider{}, fmt.Errorf("provider %q is disabled", id)
	}
	c, err := provider.New(provider.Config{
		ID:           v.ID,
		Label:        v.Label,
		Kind:         v.Kind,
		BaseURL:      v.BaseURL,
		APIKey:       s.store.Key(id),
		Timeout:      time.Duration(v.TimeoutS) * time.Second,
		MaxRetries:   2,
		ExtraHeaders: v.ExtraHeaders,
		InsecureTLS:  v.InsecureTLS,
	})
	if err != nil {
		return nil, Provider{}, err
	}
	return c, v.Provider, nil
}

// TestResult is the verdict shown next to the "verify connection" button.
//
// It never claims more than it measured: for Anthropic there is no listing, so
// OK is false with an explicit reason rather than a green tick that means nothing.
type TestResult struct {
	OK         bool   `json:"ok"`
	LatencyMS  int64  `json:"latency_ms"`
	ModelCount int    `json:"model_count"`
	Message    string `json:"message"`
	ErrorKind  string `json:"error_kind,omitempty"`
	Status     int    `json:"status,omitempty"`
}

// Test verifies reachability and credentials by fetching the model list.
func (s *Service) Test(ctx context.Context, id string) TestResult {
	client, p, err := s.Client(id)
	if err != nil {
		return TestResult{Message: err.Error(), ErrorKind: "LLM_CONFIG"}
	}
	if p.Kind == provider.KindAnthropic {
		// Say what is true: the protocol has no list endpoint, so reachability
		// cannot be proven here. The workspace's first polish is the real test.
		return TestResult{ErrorKind: "LLM_MODEL_LIST_UNSUPPORTED", Message: ErrNoModelListing.Error()}
	}
	// Cap the probe: a hanging endpoint must not freeze the settings page for the
	// configured 300 s timeout.
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	start := time.Now()
	ids, err := client.ListModels(probeCtx)
	lat := time.Since(start).Milliseconds()
	if err != nil {
		kind, status := classify(err)
		return TestResult{LatencyMS: lat, ErrorKind: kind, Status: status, Message: err.Error()}
	}
	msg := fmt.Sprintf("%d 个模型", len(ids))
	if len(ids) == 0 {
		msg = "端点可达，但没有返回模型（可能刚启动或尚未加载模型）"
	}
	return TestResult{OK: true, LatencyMS: lat, ModelCount: len(ids), Message: msg}
}

// Refresh pulls the endpoint's model list and merges it with what is stored.
func (s *Service) Refresh(ctx context.Context, id string) (View, error) {
	client, p, err := s.Client(id)
	if err != nil {
		return View{}, err
	}
	if p.Kind == provider.KindAnthropic {
		return View{}, ErrNoModelListing
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	infos, err := client.ListModelsDetailed(ctx)
	if err != nil {
		return View{}, err
	}
	return s.store.ReplaceModels(id, MergeModels(p.Models, infos))
}

// Selectable returns the models a run may use: selected and not stale.
func (s *Service) Selectable(id string) []provider.Model {
	v, ok := s.store.Get(id)
	if !ok {
		return nil
	}
	out := make([]provider.Model, 0, len(v.Models))
	for _, m := range v.Models {
		if m.Selected && !m.Stale {
			out = append(out, m)
		}
	}
	return out
}

// FindModel returns a model entry from a provider.
func (s *Service) FindModel(providerID, modelID string) (provider.Model, bool) {
	v, ok := s.store.Get(providerID)
	if !ok {
		return provider.Model{}, false
	}
	for _, m := range v.Models {
		if m.ID == modelID {
			return m, true
		}
	}
	return provider.Model{}, false
}

// classify extracts the stable error kind for the UI.
func classify(err error) (string, int) {
	var pe *provider.Error
	if errors.As(err, &pe) {
		return string(pe.Kind), pe.Status
	}
	return string(provider.ErrNetwork), 0
}
