package webapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQueueRejectsPolishWithoutModel(t *testing.T) {
	h, _ := newHandler(t)
	body := bytes.NewBufferString(`{"inputs":["a.mp4"],"polish":true}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/queue", body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST queue = %d want 400 (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "no model") {
		t.Fatalf("refusal does not explain the missing model: %s", rec.Body.String())
	}
}

func TestLLMProvidersEmpty(t *testing.T) {
	h, _ := newHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/llm/providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET providers = %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"providers":[]`) {
		t.Fatalf("empty store should return an empty list, not null: %s", rec.Body.String())
	}
}

func TestLLMProviderNeedsHTTPURL(t *testing.T) {
	h, _ := newHandler(t)
	body := bytes.NewBufferString(`{"id":"gw","base_url":"localhost:8080/v1"}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/llm/providers", body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST provider = %d want 400 (%s)", rec.Code, rec.Body.String())
	}
}

func TestPolishUnknownJob(t *testing.T) {
	h, _ := newHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/llm/polish/p-999", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET unknown job = %d want 404 (%s)", rec.Code, rec.Body.String())
	}
}

func TestSettingsPromptRoundTrip(t *testing.T) {
	h, _ := newHandler(t)
	get := func() (text, def string, custom bool) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET settings = %d (%s)", rec.Code, rec.Body.String())
		}
		var body struct {
			Text   string `json:"polish_prompt_text"`
			Def    string `json:"polish_prompt_default"`
			Custom bool   `json:"polish_prompt_custom"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("parse settings: %v", err)
		}
		return body.Text, body.Def, body.Custom
	}

	text, def, custom := get()
	if text == "" || def == "" || custom {
		t.Fatalf("default state = text %q, custom %v", text, custom)
	}
	if text != def {
		t.Fatal("empty custom prompt should report the embedded default as effective")
	}

	put := func(value string) {
		body := bytes.NewBufferString(`{"polish_prompt_text":` + quote(value) + `}`)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/settings", body))
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT settings = %d (%s)", rec.Code, rec.Body.String())
		}
	}

	put("MARKER 自定义提示词")
	text, _, custom = get()
	if text != "MARKER 自定义提示词" || !custom {
		t.Fatalf("custom state = text %q, custom %v", text, custom)
	}

	put("")
	text, def, custom = get()
	if custom || text != def {
		t.Fatalf("reset state = text %q, custom %v", text, custom)
	}
}
