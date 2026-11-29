// Package webapi is the HTTP control plane for runs.
//
// It exists as a plain http.Handler on purpose: the same value is mounted in the
// browser shell (loopback server) and in the native window (Wails
// AssetServer.Handler). Two shells, one implementation -- otherwise the window
// path would drift from the browser path and only one of them would be tested
// (ADR-022).
package webapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/hhx465453939/stemscribe/internal/engine"
	"github.com/hhx465453939/stemscribe/internal/llmctl"
	"github.com/hhx465453939/stemscribe/internal/llmstore"
	"github.com/hhx465453939/stemscribe/internal/polish"
	"github.com/hhx465453939/stemscribe/internal/provider"
	"github.com/hhx465453939/stemscribe/internal/runctl"
)

// RunRequest is the body of POST /api/runs.
type RunRequest struct {
	Input  string            `json:"input"`
	Title  string            `json:"title"`
	Model  string            `json:"model"`
	Params map[string]string `json:"params"`
	// Separate is opt-in and currently reports unavailability rather than failing.
	Separate bool `json:"separate"`
}

// New builds the handler. Paths under /api/ are handled here; everything else is
// delegated to fallback, so a single mux can serve both API and static assets.
func New(svc *runctl.Service, fallback http.Handler, workdir string) http.Handler {
	mux := http.NewServeMux()
	// One installer per handler: installs are serialised, because a second concurrent
	// download of the same artifact would corrupt the shared .part file.
	inst := runctl.NewInstaller()
	// The queue shares the same runner as single runs, so progress and results come
	// from one place (ADR-027).
	q := runctl.NewQueue(svc)
	// The LLM layer is optional configuration: a broken provider store must not
	// take the whole control plane down, so its routes answer 503 with the reason.
	llmStore, llmErr := llmstore.Open(workdir)
	var llm *llmstore.Service
	var llmJobs *llmctl.Service
	if llmErr == nil {
		llm = llmstore.NewService(llmStore)
		llmJobs = llmctl.New(workdir, llm)
	}
	mux.HandleFunc("/api/runs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
			return
		}
		var req RunRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
			return
		}
		if strings.TrimSpace(req.Input) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "input is required"})
			return
		}
		params, err := ParamsFromMap(req.Params)
		if err != nil {
			// Reject rather than ignore: silently dropping a knob the user set is the
			// same lie as a silent downgrade.
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		id, err := svc.Start(runctl.Options{
			Input:      req.Input,
			Title:      req.Title,
			ModelID:    req.Model,
			Engine:     "auto",
			DurationMS: 30000,
			Params:     params,
			Separate:   req.Separate,
		})
		if err != nil {
			status := http.StatusInternalServerError
			if err == runctl.ErrBusy {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"id": id})
	})

	mux.HandleFunc("/api/runs/latest", func(w http.ResponseWriter, r *http.Request) {
		st, ok := svc.Latest()
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no runs yet"})
			return
		}
		writeJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("/api/runs/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/runs/")
		if id, ok := strings.CutSuffix(rest, "/cancel"); ok {
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
				return
			}
			switch err := svc.Cancel(id); err {
			case nil:
				writeJSON(w, http.StatusAccepted, map[string]string{"state": "stopping"})
			case runctl.ErrRunNotFound:
				writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			case runctl.ErrNotRunning:
				writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			default:
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			}
			return
		}
		id := rest
		if id == "" || strings.Contains(id, "/") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad run id"})
			return
		}
		st, ok := svc.Get(id)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown run " + id})
			return
		}
		writeJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("/api/library", func(w http.ResponseWriter, r *http.Request) {
		items, err := runctl.Library(workdir)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	mux.HandleFunc("/api/models", func(w http.ResponseWriter, r *http.Request) {
		cat, err := runctl.CatalogNow(workdir)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, cat)
	})

	mux.HandleFunc("/api/models/install", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, inst.Status())
	})

	mux.HandleFunc("/api/models/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/models/")
		id, ok := strings.CutSuffix(rest, "/install")
		if !ok || id == "" || strings.Contains(id, "/") {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown path"})
			return
		}
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
			return
		}
		jobID, err := inst.Start(workdir, id)
		if err != nil {
			status := http.StatusInternalServerError
			if err == runctl.ErrInstallBusy {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"id": jobID})
	})

	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		settings, layout, err := runctl.LoadSettings(workdir)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{
				"output_dir":            settings.OutputDir,
				"model":                 settings.Stages.Whisper,
				"separator":             settings.Stages.Separator,
				"polish":                settings.Stages.Polish,
				"polish_provider":       settings.Stages.PolishProvider,
				"polish_model":          settings.Stages.PolishModel,
				"polish_prompt":         settings.Stages.PolishPrompt,
				"polish_prompt_text":    effectivePrompt(settings.LLM.PolishPrompt),
				"polish_prompt_default": polish.DefaultPromptText,
				"polish_prompt_custom":  strings.TrimSpace(settings.LLM.PolishPrompt) != "",
				"llm_output_dir":        settings.LLM.OutputDir,
				"workdir":               settings.Workdir,
			})
		case http.MethodPut:
			var body struct {
				OutputDir        *string `json:"output_dir"`
				Model            *string `json:"model"`
				Separator        *string `json:"separator"`
				Polish           *bool   `json:"polish"`
				PolishProvider   *string `json:"polish_provider"`
				PolishModel      *string `json:"polish_model"`
				PolishPrompt     *string `json:"polish_prompt"`
				PolishPromptText *string `json:"polish_prompt_text"`
				LLMOutputDir     *string `json:"llm_output_dir"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
				return
			}
			if body.OutputDir != nil {
				// Refuse a path that cannot be created or written rather than failing at
				// run time with separation already done. MkdirAll alone is not enough on
				// Windows: an existing read-only folder passes it and fails on first write.
				dir := strings.TrimSpace(*body.OutputDir)
				if mkErr := runctl.CheckOutputDir(dir); mkErr != nil {
					// CheckOutputDir's message already says what is wrong and why; adding a
					// second prefix produced "cannot use that folder: cannot use that folder".
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": mkErr.Error()})
					return
				}
				settings.OutputDir = dir
			}
			if body.Model != nil {
				settings.Stages.Whisper = *body.Model
			}
			if body.Separator != nil {
				settings.Stages.Separator = *body.Separator
			}
			if body.Polish != nil {
				settings.Stages.Polish = *body.Polish
			}
			if body.PolishProvider != nil {
				settings.Stages.PolishProvider = *body.PolishProvider
			}
			if body.PolishModel != nil {
				settings.Stages.PolishModel = *body.PolishModel
			}
			if body.PolishPrompt != nil {
				settings.Stages.PolishPrompt = *body.PolishPrompt
			}
			if body.PolishPromptText != nil {
				text := strings.TrimSpace(*body.PolishPromptText)
				// Saving the default verbatim should not mark the prompt as custom;
				// empty is the documented "use the embedded default" value.
				if text == polish.DefaultPromptText {
					text = ""
				}
				settings.LLM.PolishPrompt = text
			}
			if body.LLMOutputDir != nil {
				dir := strings.TrimSpace(*body.LLMOutputDir)
				if mkErr := runctl.CheckOutputDir(dir); mkErr != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": mkErr.Error()})
					return
				}
				settings.LLM.OutputDir = dir
			}
			if err := layout.Save(settings); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"output_dir": settings.OutputDir, "model": settings.Stages.Whisper})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or PUT"})
		}
	})

	// ---- LLM providers and the standalone polish workspace ----
	llmUnavailable := func(w http.ResponseWriter) {
		msg := "LLM provider store is unavailable"
		if llmErr != nil {
			msg += ": " + llmErr.Error()
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": msg})
	}

	mux.HandleFunc("/api/llm/providers", func(w http.ResponseWriter, r *http.Request) {
		if llm == nil {
			llmUnavailable(w)
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{"providers": llm.Store().List()})
		case http.MethodPost:
			var body struct {
				ID           string            `json:"id"`
				Label        string            `json:"label"`
				Kind         provider.Kind     `json:"kind"`
				BaseURL      string            `json:"base_url"`
				TimeoutS     int               `json:"timeout_s"`
				Enabled      *bool             `json:"enabled"`
				InsecureTLS  bool              `json:"insecure_tls"`
				ExtraHeaders map[string]string `json:"extra_headers"`
				APIKey       *string           `json:"api_key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
				return
			}
			enabled := true
			if existing, ok := llm.Store().Get(strings.TrimSpace(body.ID)); ok {
				enabled = existing.Enabled
			}
			if body.Enabled != nil {
				enabled = *body.Enabled
			}
			view, err := llm.Store().Upsert(llmstore.Provider{
				ID:           body.ID,
				Label:        body.Label,
				Kind:         body.Kind,
				BaseURL:      body.BaseURL,
				TimeoutS:     body.TimeoutS,
				Enabled:      enabled,
				InsecureTLS:  body.InsecureTLS,
				ExtraHeaders: body.ExtraHeaders,
			}, body.APIKey)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, view)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or POST"})
		}
	})

	mux.HandleFunc("/api/llm/providers/", func(w http.ResponseWriter, r *http.Request) {
		if llm == nil {
			llmUnavailable(w)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/api/llm/providers/")
		id, action := rest, ""
		if i := strings.LastIndex(rest, "/"); i >= 0 {
			id, action = rest[:i], rest[i+1:]
		}
		if id == "" || strings.Contains(id, "/") {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown provider path"})
			return
		}
		switch action {
		case "":
			if r.Method != http.MethodDelete {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use DELETE"})
				return
			}
			if err := llm.Store().Delete(id); err != nil {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "test":
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
				return
			}
			// A failed verification is a measurement, not a broken request: 200 with
			// ok=false lets the page show latency, status and the provider's own words.
			writeJSON(w, http.StatusOK, llm.Test(r.Context(), id))
		case "refresh":
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
				return
			}
			view, err := llm.Refresh(r.Context(), id)
			if err != nil {
				writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "kind": llmErrorKind(err)})
				return
			}
			writeJSON(w, http.StatusOK, view)
		case "models":
			switch r.Method {
			case http.MethodPut:
				var body struct {
					Selected []string `json:"selected"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
					return
				}
				view, err := llm.Store().SetSelected(id, body.Selected)
				if err != nil {
					writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusOK, view)
			case http.MethodPost:
				var body struct {
					ID      string `json:"id"`
					Display string `json:"display"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
					return
				}
				view, err := llm.Store().AddModel(id, body.ID, body.Display)
				if err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusCreated, view)
			default:
				writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use PUT (selection) or POST (manual model)"})
			}
		default:
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown provider action"})
		}
	})

	mux.HandleFunc("/api/llm/polish", func(w http.ResponseWriter, r *http.Request) {
		if llmJobs == nil {
			llmUnavailable(w)
			return
		}
		switch r.Method {
		case http.MethodGet:
			st, ok := llmJobs.Latest()
			if !ok {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "no polish jobs yet"})
				return
			}
			writeJSON(w, http.StatusOK, st)
		case http.MethodPost:
			var req llmctl.Request
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
				return
			}
			id, err := llmJobs.Start(req)
			if err != nil {
				status := http.StatusBadRequest
				if errors.Is(err, llmctl.ErrBusy) {
					status = http.StatusConflict
				}
				writeJSON(w, status, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusAccepted, map[string]string{"id": id})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or POST"})
		}
	})

	mux.HandleFunc("/api/llm/polish/", func(w http.ResponseWriter, r *http.Request) {
		if llmJobs == nil {
			llmUnavailable(w)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/api/llm/polish/")
		if id, ok := strings.CutSuffix(rest, "/stop"); ok {
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
				return
			}
			switch err := llmJobs.Cancel(id); err {
			case nil:
				writeJSON(w, http.StatusAccepted, map[string]string{"state": "stopping"})
			case llmctl.ErrNotRunning:
				writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			default:
				writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			}
			return
		}
		if r.Method != http.MethodGet || rest == "" {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET /api/llm/polish/{id}"})
			return
		}
		st, ok := llmJobs.Get(rest)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown polish job " + rest})
			return
		}
		writeJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("/api/queue", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, q.Snapshot())
		case http.MethodPost:
			var req struct {
				Inputs    []string `json:"inputs"`
				OutputDir string   `json:"output_dir"`
				Model     string   `json:"model"`
				// Separator overrides the configured separation model for these
				// items, chosen on the New task page (stage 1).
				Separator string            `json:"separator"`
				Stems     []string          `json:"stems"`
				Params    map[string]string `json:"params"`
				// Polish is the optional last stage. Enabling it without a model is
				// rejected at the door rather than silently skipped mid-run.
				Polish         bool   `json:"polish"`
				PolishProvider string `json:"polish_provider"`
				PolishModel    string `json:"polish_model"`
				PolishPrompt   string `json:"polish_prompt"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
				return
			}
			params, err := ParamsFromMap(req.Params)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			if err := runctl.CheckOutputDir(req.OutputDir); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			var polishOpts *runctl.PolishOptions
			if req.Polish {
				if strings.TrimSpace(req.PolishModel) == "" {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "polishing is enabled but no model is selected"})
					return
				}
				polishOpts = &runctl.PolishOptions{
					ProviderID: req.PolishProvider,
					ModelID:    req.PolishModel,
					PromptID:   req.PolishPrompt,
				}
			}
			added, rejected := q.Enqueue(req.Inputs, runctl.Options{
				ModelID:     req.Model,
				SeparatorID: req.Separator,
				ExportStems: req.Stems,
				Params:      params,
				OutputDir:   req.OutputDir,
				Polish:      polishOpts,
				Engine:      "auto",
				DurationMS:  30000,
			})
			writeJSON(w, http.StatusAccepted, map[string]any{"added": len(added), "total": q.Snapshot().Total, "rejected": rejected})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET or POST"})
		}
	})

	mux.HandleFunc("/api/queue/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/queue/")
		// POST /api/queue/{id}/stop cancels the running item; DELETE is still the
		// "remove a waiting item" verb and stays untouched.
		if id, ok := strings.CutSuffix(rest, "/stop"); ok {
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
				return
			}
			if id == "" || strings.Contains(id, "/") {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown queue item"})
				return
			}
			switch err := q.Stop(id); err {
			case nil:
				writeJSON(w, http.StatusAccepted, map[string]string{"state": "stopping"})
			case runctl.ErrQueueNotRunning:
				writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			case runctl.ErrQueueNotFound:
				writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			default:
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			}
			return
		}
		id := rest
		if r.Method != http.MethodDelete || id == "" {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use DELETE /api/queue/{id}"})
			return
		}
		switch err := q.Remove(id); err {
		case nil:
			w.WriteHeader(http.StatusNoContent)
		case runctl.ErrQueueRunning:
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		}
	})

	mux.HandleFunc("/api/capabilities", func(w http.ResponseWriter, r *http.Request) {
		// Computed, not asserted: the parameters page greys out exactly these keys, so a
		// hardcoded true/false here would decide what the user is allowed to touch.
		caps, err := runctl.CapabilitiesNow(workdir)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, caps)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			mux.ServeHTTP(w, r)
			return
		}
		if fallback != nil {
			fallback.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// effectivePrompt resolves the editable template for the settings response.
func effectivePrompt(custom string) string {
	if strings.TrimSpace(custom) == "" {
		return polish.DefaultPromptText
	}
	return custom
}

// llmErrorKind maps a provider failure to the stable code the UI shows.
func llmErrorKind(err error) string {
	var pe *provider.Error
	if errors.As(err, &pe) {
		return string(pe.Kind)
	}
	if errors.Is(err, llmstore.ErrNoModelListing) {
		return "LLM_MODEL_LIST_UNSUPPORTED"
	}
	return "LLM_UNKNOWN"
}

// ParamsFromMap converts the web keys (engine.Specs() keys) into the engine struct.
//
// Only the knobs the UI exposes today are accepted. An unknown key is an error
// rather than a no-op: a control that looks like it works and does nothing is worse
// than a control that refuses.
func ParamsFromMap(m map[string]string) (engine.WhisperParams, error) {
	p := engine.Defaults()
	for k, v := range m {
		switch k {
		case "input_language":
			p.InputLanguage = v
		case "translate":
			p.Translate = v == "true"
		case "detect_only":
			p.DetectOnly = v == "true"
		case "beam_size":
			n, err := atoi(v)
			if err != nil {
				return p, err
			}
			p.BeamSize = n
		case "threads":
			n, err := atoi(v)
			if err != nil {
				return p, err
			}
			p.Threads = n
		case "vad":
			p.VAD = v == "true"
		case "max_len":
			// Line length drives whether the output is readable as subtitles. Accepted here
			// so the UI baseline and an explicit user choice travel the same validated path.
			n, err := atoi(v)
			if err != nil {
				return p, err
			}
			p.MaxLen = n
		case "max_context":
			// 0 is the anti-loop default; -1 means "upstream engine default". Signed
			// because atoi only accepts digits.
			n, err := strconv.Atoi(v)
			if err != nil || n < -1 || n > 4096 {
				return p, &UnknownParam{Key: "max_context must be an integer in -1..4096"}
			}
			p.MaxContext = n
		case "split_on_word":
			p.SplitOnWord = v == "true"
		case "initial_prompt":
			p.InitialPrompt = v
		default:
			return p, &UnknownParam{Key: k}
		}
	}
	return p, nil
}

// UnknownParam names the offending key so the client can fix it.
type UnknownParam struct{ Key string }

func (e *UnknownParam) Error() string { return "unknown parameter: " + e.Key }

func atoi(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, &UnknownParam{Key: "empty number"}
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, &UnknownParam{Key: "not a number: " + s}
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}
