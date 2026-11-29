"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import {
  addProviderModel,
  formatContextWindow,
  getSettings,
  listProviders,
  refreshProvider,
  removeProvider,
  saveProvider,
  saveSettings,
  selectProviderModels,
  testProvider,
  type LlmModelView,
  type LlmProviderView,
} from "@/lib/api";
import { usePrefs } from "../components/Providers";

type Notice = { kind: "idle" | "ok" | "fail"; text: string };

interface FormState {
  id: string;
  label: string;
  kind: "openai_compat" | "anthropic";
  base_url: string;
  timeout_s: number;
  enabled: boolean;
  insecure_tls: boolean;
}

const EMPTY_FORM: FormState = {
  id: "local-gateway",
  label: "",
  kind: "openai_compat",
  base_url: "http://127.0.0.1:8080/v1",
  timeout_s: 300,
  enabled: true,
  insecure_tls: false,
};

function formOf(p: LlmProviderView): FormState {
  return {
    id: p.id,
    label: p.label,
    kind: p.kind,
    base_url: p.base_url,
    timeout_s: p.timeout_s,
    enabled: p.enabled,
    insecure_tls: p.insecure_tls,
  };
}

/** Source badge: a number the user can trust needs to say where it came from. */
function SourceTag({ source }: { source: LlmModelView["caps_source"] }) {
  const { t } = usePrefs();
  const label =
    source === "manual"
      ? t("settings.source.manual")
      : source === "registry"
        ? t("settings.source.registry")
        : t("settings.source.probe");
  return <span className={source === "manual" ? "tag tag--manual" : "tag"}>{label}</span>;
}

export default function SettingsPage() {
  const { t } = usePrefs();
  const [providers, setProviders] = useState<LlmProviderView[]>([]);
  const [activeId, setActiveId] = useState("");
  const [form, setForm] = useState<FormState>(EMPTY_FORM);
  const [apiKey, setApiKey] = useState("");
  const [search, setSearch] = useState("");
  const [manualModel, setManualModel] = useState("");
  const [notice, setNotice] = useState<Notice>({ kind: "idle", text: "" });
  const [busy, setBusy] = useState<"" | "save" | "test" | "refresh" | "delete" | "prompt">("");
  const [promptText, setPromptText] = useState("");
  const [promptDefault, setPromptDefault] = useState("");
  const [promptCustom, setPromptCustom] = useState(false);

  const active = useMemo(
    () => providers.find((p) => p.id === activeId) ?? null,
    [providers, activeId],
  );

  const adopt = useCallback((list: LlmProviderView[], prefer?: string) => {
    setProviders(list);
    const next =
      (prefer && list.some((p) => p.id === prefer) ? prefer : "") ||
      (list[0]?.id ?? "");
    setActiveId(next);
    const found = list.find((p) => p.id === next);
    setForm(found ? formOf(found) : EMPTY_FORM);
    setApiKey("");
    setSearch("");
  }, []);

  useEffect(() => {
    void listProviders().then((list) => adopt(list));
  }, [adopt]);

  // The default prompt lives in the backend (embedded file), not here: hardcoding
  // a 6 KB template in the page would drift the moment either copy changed.
  useEffect(() => {
    void getSettings().then((s) => {
      if (!s) return;
      setPromptText(s.polish_prompt_text ?? "");
      setPromptDefault(s.polish_prompt_default ?? "");
      setPromptCustom(s.polish_prompt_custom === true);
    });
  }, []);

  const patch = useCallback((next: FormState) => {
    if (next.id !== form.id) setApiKey("");
    setForm(next);
  }, [form.id]);

  const replaceProvider = useCallback((p: LlmProviderView) => {
    setProviders((prev) => prev.map((x) => (x.id === p.id ? p : x)));
  }, []);

  const startNew = useCallback(() => {
    setActiveId("");
    setForm(EMPTY_FORM);
    setApiKey("");
    setSearch("");
    setNotice({ kind: "idle", text: "" });
  }, []);

  const onSave = useCallback(async () => {
    if (busy !== "") return;
    setBusy("save");
    setNotice({ kind: "idle", text: "" });
    try {
      const res = await saveProvider({
        ...form,
        // Omit the key entirely when the field is empty: sending "" would delete
        // the stored secret on every unrelated save.
        ...(apiKey.trim() === "" ? {} : { api_key: apiKey.trim() }),
      });
      if (res.error || !res.provider) {
        setNotice({ kind: "fail", text: res.error ?? "save failed" });
        return;
      }
      const saved = res.provider;
      setProviders((prev) => {
        const exists = prev.some((p) => p.id === saved.id);
        return exists ? prev.map((p) => (p.id === saved.id ? saved : p)) : [...prev, saved];
      });
      setActiveId(saved.id);
      setForm(formOf(saved));
      setApiKey("");
      setNotice({ kind: "ok", text: t("settings.providerSaved") });
    } finally {
      setBusy("");
    }
  }, [apiKey, busy, form, t]);

  const onTest = useCallback(async () => {
    if (activeId === "" || busy !== "") return;
    setBusy("test");
    setNotice({ kind: "idle", text: t("settings.testing") });
    try {
      const res = await testProvider(activeId);
      if (res.error || !res.result) {
        setNotice({ kind: "fail", text: res.error ?? t("settings.testFail") });
        return;
      }
      const r = res.result;
      if (r.ok) {
        setNotice({
          kind: "ok",
          text: `${t("settings.testOk")} · ${r.latency_ms} ms · ${t("settings.modelsCount", {
            n: String(r.model_count),
          })}`,
        });
      } else {
        setNotice({
          kind: "fail",
          text: `${t("settings.testFail")} · ${r.error_kind ?? ""} ${r.message}`.trim(),
        });
      }
    } finally {
      setBusy("");
    }
  }, [activeId, busy, t]);

  const onRefresh = useCallback(async () => {
    if (activeId === "" || busy !== "") return;
    setBusy("refresh");
    setNotice({ kind: "idle", text: t("settings.refreshing") });
    try {
      const res = await refreshProvider(activeId);
      if (res.error || !res.provider) {
        setNotice({ kind: "fail", text: res.error ?? t("settings.testFail") });
        return;
      }
      replaceProvider(res.provider);
      setNotice({
        kind: "ok",
        text: t("settings.refreshed", { n: String(res.provider.models.length) }),
      });
    } finally {
      setBusy("");
    }
  }, [activeId, busy, replaceProvider, t]);

  const onDelete = useCallback(async () => {
    if (activeId === "" || busy !== "") return;
    if (typeof window !== "undefined" && !window.confirm(t("settings.confirmDelete"))) return;
    setBusy("delete");
    try {
      const res = await removeProvider(activeId);
      if (res.error) {
        setNotice({ kind: "fail", text: res.error });
        return;
      }
      const rest = providers.filter((p) => p.id !== activeId);
      adopt(rest);
      setNotice({ kind: "ok", text: t("settings.providerDeleted") });
    } finally {
      setBusy("");
    }
  }, [activeId, adopt, busy, providers, t]);

  const filtered = useMemo(() => {
    if (!active) return [];
    const q = search.trim().toLowerCase();
    if (q === "") return active.models;
    return active.models.filter(
      (m) =>
        m.id.toLowerCase().includes(q) || (m.display ?? "").toLowerCase().includes(q),
    );
  }, [active, search]);

  const selectedCount = active ? active.models.filter((m) => m.selected).length : 0;

  const applySelection = useCallback(
    async (ids: string[]) => {
      if (!active) return;
      const res = await selectProviderModels(active.id, ids);
      if (res.error || !res.provider) {
        setNotice({ kind: "fail", text: res.error ?? "selection failed" });
        return;
      }
      replaceProvider(res.provider);
    },
    [active, replaceProvider],
  );

  const toggleModel = useCallback(
    (m: LlmModelView) => {
      if (!active) return;
      const next = active.models
        .filter((x) => (x.id === m.id ? !m.selected : x.selected))
        .map((x) => x.id);
      void applySelection(next);
    },
    [active, applySelection],
  );

  const selectVisible = useCallback(() => {
    if (!active) return;
    const set = new Set(active.models.filter((m) => m.selected).map((m) => m.id));
    for (const m of filtered) set.add(m.id);
    void applySelection([...set]);
  }, [active, applySelection, filtered]);

  const selectAll = useCallback(() => {
    if (!active) return;
    void applySelection(active.models.map((m) => m.id));
  }, [active, applySelection]);

  const clearSelection = useCallback(() => {
    void applySelection([]);
  }, [applySelection]);

  const onAddManual = useCallback(async () => {
    if (!active || manualModel.trim() === "") return;
    const res = await addProviderModel(active.id, manualModel.trim(), manualModel.trim());
    if (res.error || !res.provider) {
      setNotice({ kind: "fail", text: res.error ?? "add failed" });
      return;
    }
    replaceProvider(res.provider);
    setManualModel("");
  }, [active, manualModel, replaceProvider]);

  const savePrompt = useCallback(async () => {
    if (busy !== "") return;
    setBusy("prompt");
    try {
      const res = await saveSettings({ polish_prompt_text: promptText });
      if (res.error) {
        setNotice({ kind: "fail", text: res.error });
        return;
      }
      const s = await getSettings();
      if (s) {
        setPromptText(s.polish_prompt_text ?? promptText);
        setPromptDefault(s.polish_prompt_default ?? promptDefault);
        setPromptCustom(s.polish_prompt_custom === true);
      }
      setNotice({ kind: "ok", text: t("settings.promptSaved") });
    } finally {
      setBusy("");
    }
  }, [busy, promptText, promptDefault, t]);

  const resetPrompt = useCallback(async () => {
    if (busy !== "") return;
    setBusy("prompt");
    try {
      const res = await saveSettings({ polish_prompt_text: "" });
      if (res.error) {
        setNotice({ kind: "fail", text: res.error });
        return;
      }
      const s = await getSettings();
      setPromptText(s?.polish_prompt_text ?? promptDefault);
      setPromptDefault(s?.polish_prompt_default ?? promptDefault);
      setPromptCustom(false);
      setNotice({ kind: "ok", text: t("settings.promptSaved") });
    } finally {
      setBusy("");
    }
  }, [busy, promptDefault, t]);

  const noticeClass = notice.kind === "fail" ? "notice notice--fail" : "notice";

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">{t("settings.title")}</h1>
          <p className="page-sub">{t("settings.subtitle")}</p>
        </div>
      </div>

      <div className="split">
        <aside className="split__aside">
          <div className="block__head">
            <h2 className="section-title">{t("settings.providers")}</h2>
            <button type="button" className="btn" onClick={startNew}>
              {t("settings.addProvider")}
            </button>
          </div>
          {providers.length === 0 ? (
            <p className="muted mono">{t("settings.noProviders")}</p>
          ) : (
            <ul className="list">
              {providers.map((p) => (
                <li key={p.id}>
                  <button
                    type="button"
                    className="list__item"
                    data-active={p.id === activeId}
                    onClick={() => {
                      setActiveId(p.id);
                      setForm(formOf(p));
                      setApiKey("");
                      setSearch("");
                      setNotice({ kind: "idle", text: "" });
                    }}
                  >
                    <span>{p.label || p.id}</span>
                    <span className="mono muted">
                      {p.models.filter((m) => m.selected).length}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </aside>

        <div className="split__main">
          <section className="block">
            <div className="block__head">
              <h2 className="section-title">
                {activeId === "" ? t("settings.newProvider") : activeId}
              </h2>
              <div className="toolbar">
                <button
                  type="button"
                  className="btn btn--primary"
                  disabled={busy !== ""}
                  onClick={() => void onSave()}
                >
                  {t("settings.save")}
                </button>
                <button
                  type="button"
                  className="btn"
                  disabled={activeId === "" || busy !== ""}
                  onClick={() => void onTest()}
                >
                  {busy === "test" ? t("settings.testing") : t("settings.test")}
                </button>
                <button
                  type="button"
                  className="btn"
                  disabled={activeId === "" || busy !== ""}
                  onClick={() => void onRefresh()}
                >
                  {busy === "refresh" ? t("settings.refreshing") : t("settings.refresh")}
                </button>
                {activeId !== "" ? (
                  <button
                    type="button"
                    className="btn btn--danger"
                    disabled={busy !== ""}
                    onClick={() => void onDelete()}
                  >
                    {t("settings.delete")}
                  </button>
                ) : null}
              </div>
            </div>

            <div className="form-grid">
              <label className="field">
                <span className="field__label">{t("settings.providerId")}</span>
                <input
                  className="input"
                  value={form.id}
                  spellCheck={false}
                  onChange={(e) => patch({ ...form, id: e.target.value })}
                />
              </label>
              <label className="field">
                <span className="field__label">{t("settings.providerLabel")}</span>
                <input
                  className="input"
                  value={form.label}
                  onChange={(e) => patch({ ...form, label: e.target.value })}
                />
              </label>
              <label className="field">
                <span className="field__label">{t("settings.kind")}</span>
                <select
                  className="input"
                  value={form.kind}
                  onChange={(e) =>
                    patch({ ...form, kind: e.target.value as FormState["kind"] })
                  }
                >
                  <option value="openai_compat">{t("settings.kind.openai")}</option>
                  <option value="anthropic">{t("settings.kind.anthropic")}</option>
                </select>
              </label>
              <label className="field">
                <span className="field__label">{t("settings.timeout")}</span>
                <input
                  className="input"
                  type="number"
                  min={1}
                  max={3600}
                  value={form.timeout_s}
                  onChange={(e) =>
                    patch({ ...form, timeout_s: Number(e.target.value) || 300 })
                  }
                />
              </label>
              <label className="field field--wide">
                <span className="field__label">{t("settings.baseUrl")}</span>
                <input
                  className="input mono"
                  value={form.base_url}
                  spellCheck={false}
                  placeholder={t("settings.baseUrlPlaceholder")}
                  onChange={(e) => patch({ ...form, base_url: e.target.value })}
                />
              </label>
              <label className="field field--wide">
                <span className="field__label">{t("settings.apiKey")}</span>
                <input
                  className="input mono"
                  type="password"
                  value={apiKey}
                  spellCheck={false}
                  placeholder={
                    active?.has_secret
                      ? t("settings.secretSaved")
                      : t("settings.apiKeyPlaceholder")
                  }
                  onChange={(e) => setApiKey(e.target.value)}
                />
              </label>
            </div>

            <div className="toolbar toolbar--wrap">
              <label className="check">
                <input
                  type="checkbox"
                  checked={form.enabled}
                  onChange={(e) => patch({ ...form, enabled: e.target.checked })}
                />
                <span>{t("settings.enabled")}</span>
              </label>
              <span className="mono muted">{t("settings.refreshHint")}</span>
              {active?.has_secret && !active.secrets_persisted ? (
                <span className="notice notice--fail">{t("settings.secretNotPersisted")}</span>
              ) : null}
            </div>

            {notice.text !== "" ? (
              <p className={noticeClass} role="status">
                {notice.text}
              </p>
            ) : null}
          </section>

          <section className="block">
            <div className="block__head">
              <h2 className="section-title">
                {t("settings.models")}
                {active ? ` · ${active.models.length}` : ""}
              </h2>
              <span className="mono muted">
                {t("settings.selectedCount", { n: String(selectedCount) })}
              </span>
            </div>

            {active ? (
              <>
                <div className="toolbar toolbar--wrap">
                  <input
                    className="input field--grow"
                    value={search}
                    spellCheck={false}
                    placeholder={t("settings.searchModels")}
                    onChange={(e) => setSearch(e.target.value)}
                  />
                  <button type="button" className="btn" onClick={selectAll}>
                    {t("settings.selectAll")}
                  </button>
                  <button type="button" className="btn" onClick={selectVisible}>
                    {t("settings.selectFiltered")}
                  </button>
                  <button type="button" className="btn" onClick={clearSelection}>
                    {t("settings.clearSelection")}
                  </button>
                </div>
                <p className="mono muted">{t("settings.selectHint")}</p>

                {active.models.length === 0 ? (
                  <p className="empty-state mono">{t("settings.noModels")}</p>
                ) : (
                  <ul className="check-list">
                    {filtered.map((m) => (
                      <li key={m.id} className="check-row">
                        <input
                          type="checkbox"
                          checked={m.selected === true}
                          aria-label={m.id}
                          onChange={() => toggleModel(m)}
                        />
                        <span className="check-row__id mono" title={m.id}>
                          {m.id}
                        </span>
                        <span className="check-row__meta mono muted">
                          {t("settings.caps", {
                            ctx: formatContextWindow(m.caps.context_window),
                            out: String(m.caps.max_output_tokens),
                          })}
                        </span>
                        <SourceTag source={m.caps_source} />
                        {m.stale ? (
                          <span className="tag tag--nc">{t("settings.stale")}</span>
                        ) : null}
                      </li>
                    ))}
                  </ul>
                )}
                {filtered.length === 0 && active.models.length > 0 ? (
                  <p className="empty-state mono">{t("settings.noModels")}</p>
                ) : null}

                <div className="toolbar toolbar--wrap" style={{ marginTop: "var(--sp-3)" }}>
                  <input
                    className="input mono field--grow"
                    value={manualModel}
                    spellCheck={false}
                    placeholder={t("settings.modelIdPlaceholder")}
                    onChange={(e) => setManualModel(e.target.value)}
                  />
                  <button
                    type="button"
                    className="btn"
                    disabled={manualModel.trim() === ""}
                    onClick={() => void onAddManual()}
                  >
                    {t("settings.addModel")}
                  </button>
                  <span className="mono muted">{t("settings.manualModel")}</span>
                </div>
              </>
            ) : (
              <p className="empty-state mono">{t("settings.noProviders")}</p>
            )}
          </section>

          <section className="block">
            <div className="block__head">
              <h2 className="section-title">{t("settings.promptTitle")}</h2>
              <span className="mono muted">
                {t("settings.promptChars", { n: String(promptText.length) })}
                {" · "}
                {promptCustom ? t("settings.promptCustom") : t("settings.promptUseDefault")}
              </span>
            </div>
            <p className="mono muted">{t("settings.promptHint")}</p>
            <textarea
              className="input mono prompt-editor"
              value={promptText}
              spellCheck={false}
              aria-label={t("settings.promptTitle")}
              onChange={(e) => setPromptText(e.target.value)}
            />
            <div className="toolbar">
              <button
                type="button"
                className="btn btn--primary"
                disabled={busy !== ""}
                onClick={() => void savePrompt()}
              >
                {busy === "prompt" ? t("settings.saving") : t("settings.save")}
              </button>
              <button
                type="button"
                className="btn"
                disabled={busy !== ""}
                onClick={() => void resetPrompt()}
              >
                {t("settings.promptReset")}
              </button>
              <span className="mono muted">{t("settings.promptAnchorNote")}</span>
            </div>
          </section>
        </div>
      </div>
    </>
  );
}
