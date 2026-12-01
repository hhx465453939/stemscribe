package runctl

import (
	"context"
	"errors"
	"fmt"

	"github.com/hhx465453939/stemscribe/internal/config"
	"github.com/hhx465453939/stemscribe/internal/llmstore"
	"github.com/hhx465453939/stemscribe/internal/pipeline"
	"github.com/hhx465453939/stemscribe/internal/polish"
	"github.com/hhx465453939/stemscribe/internal/provider"
	"github.com/hhx465453939/stemscribe/internal/store"
)

// PolishOptions selects the endpoint, model and prompt for the polish stage.
// It is a pointer on Options so "not requested" is distinguishable from
// "requested but misconfigured".
type PolishOptions struct {
	ProviderID string
	ModelID    string
	PromptID   string
}

// polishHash is the checkpoint key for the polish stage.
//
// It deliberately excludes the transcript hash: the transcript is already a
// dependency of this stage through the plan order, and including it would make a
// model switch look like a transcript change. provider/model/prompt are the three
// things that actually change the product.
func polishHash(providerID, modelID, promptID, promptHash string) string {
	return store.HashParams("polish", providerID, modelID, promptID, promptHash)
}

// polishPromptHash exposes the effective template hash to the run layer so a
// prompt edit invalidates the polish stage even when provider/model stay put.
func polishPromptHash(custom string) string { return polish.PromptHash(custom) }

// recordPolishRuntime writes the polish provenance into meta.json. It does
// nothing when polishing never produced a document (failed or disabled), so the
// absence of the entry means "not polished", never "polished with unknown model".
func recordPolishRuntime(meta *store.Meta, res *pipeline.PolishResult, label string, opts *PolishOptions) {
	if res == nil || opts == nil {
		return
	}
	if meta.Provenance.Engines == nil {
		meta.Provenance.Engines = map[string]store.EngineInfo{}
	}
	meta.Provenance.Engines["polish"] = store.EngineInfo{
		Name:       "llm",
		Version:    label,
		ModelID:    opts.ModelID,
		PromptID:   res.PromptID,
		PromptHash: res.PromptHash,
	}
}

// polisherAdapter implements pipeline.Polisher on top of internal/polish.
type polisherAdapter struct {
	client       *provider.Client
	model        string
	caps         provider.Caps
	promptID     string
	customPrompt string
}

func (p *polisherAdapter) Polish(ctx context.Context, segs []pipeline.Segment, onProgress func(done, total int)) (pipeline.PolishResult, error) {
	in := make([]polish.Segment, 0, len(segs))
	for _, s := range segs {
		in = append(in, polish.Segment{StartMS: s.StartMS, EndMS: s.EndMS, Text: s.Text})
	}
	res, err := polish.Polish(ctx, polish.Request{
		Model:        p.model,
		Client:       p.client,
		Caps:         p.caps,
		Segments:     in,
		PromptID:     p.promptID,
		CustomPrompt: p.customPrompt,
	}, onProgress)
	if err != nil {
		return pipeline.PolishResult{}, &codedPolishError{err: err, code: polishCode(err)}
	}
	return pipeline.PolishResult{
		Markdown:   res.Markdown,
		Blocks:     res.Blocks,
		Degraded:   res.Degraded,
		Invented:   res.Invented,
		PromptID:   res.PromptID,
		PromptHash: res.PromptHash,
	}, nil
}

// codedPolishError carries the provider's stable kind through the pipeline
// without making the pipeline import the provider package.
type codedPolishError struct {
	err  error
	code string
}

func (e *codedPolishError) Error() string { return e.err.Error() }
func (e *codedPolishError) Unwrap() error { return e.err }
func (e *codedPolishError) Code() string  { return e.code }

func polishCode(err error) string {
	var pe *provider.Error
	if errors.As(err, &pe) {
		return string(pe.Kind)
	}
	return "POLISH_FAILED"
}

// buildPolisher resolves the configured endpoint into a working adapter.
//
// A configuration error is not fatal for the run: the caller turns it into a
// stage.warn and continues without polish, because a missing key must not cost
// the user a finished transcript (AGENTS.md rule 4).
func buildPolisher(layout config.Layout, opts *PolishOptions, customPrompt string) (*polisherAdapter, string, string, error) {
	if opts == nil {
		// Not requested: this is the only silent path, and it is not a downgrade.
		return nil, "", "", nil
	}
	if opts.ModelID == "" {
		// Requested but unusable. Returning nil here used to skip polish with only
		// "disabled by settings", which hid the real cause (CHG-0025).
		return nil, "", "", fmt.Errorf("polishing is enabled but no model is selected")
	}
	if opts.ProviderID == "" {
		return nil, "", "", fmt.Errorf("no provider selected")
	}
	st, err := llmstore.Open(layout.Root)
	if err != nil {
		return nil, "", "", fmt.Errorf("open provider store: %w", err)
	}
	svc := llmstore.NewService(st)
	client, prov, err := svc.Client(opts.ProviderID)
	if err != nil {
		return nil, "", "", err
	}
	model, ok := svc.FindModel(opts.ProviderID, opts.ModelID)
	if !ok {
		return nil, "", "", fmt.Errorf("model %q is not in provider %q; refresh it on the settings page", opts.ModelID, opts.ProviderID)
	}
	promptID := polish.PromptIDFor(customPrompt)
	return &polisherAdapter{
		client:       client,
		model:        model.ID,
		caps:         model.Caps,
		promptID:     promptID,
		customPrompt: customPrompt,
	}, prov.Label, promptID, nil
}
