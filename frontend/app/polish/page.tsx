"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { usePrefs } from "../components/Providers";
import {
  getPolishJob,
  getSettings,
  listProviders,
  onFilesDropped,
  saveSettings,
  shell,
  startPolish,
  stopPolishJob,
  type LlmProviderView,
  type PolishStatus,
} from "@/lib/api";
import {
  addStaged,
  baseName,
  clearStaged,
  formatSize,
  removeStaged,
  type StagedFile,
} from "@/lib/staging";

const POLL_MS = 400;

interface RunResult {
  name: string;
  output?: string;
  error?: string;
}

export default function PolishPage() {
  const { t } = usePrefs();
  const [providers, setProviders] = useState<LlmProviderView[]>([]);
  const [provider, setProvider] = useState("");
  const [model, setModel] = useState("");
  const [outputDir, setOutputDir] = useState("");
  const [staged, setStaged] = useState<StagedFile[]>([]);
  const [pasted, setPasted] = useState("");
  const [job, setJob] = useState<PolishStatus | null>(null);
  const [results, setResults] = useState<RunResult[]>([]);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const jobId = useRef("");
  const cancelled = useRef(false);

  const providersWithModels = useMemo(
    () => providers.filter((p) => p.models.some((m) => m.selected && !m.stale)),
    [providers],
  );
  const models = useMemo(
    () =>
      providers
        .find((p) => p.id === provider)
        ?.models.filter((m) => m.selected && !m.stale) ?? [],
    [providers, provider],
  );

  const adoptProvider = useCallback((list: LlmProviderView[], preferred: string) => {
    setProviders(list);
    const chosen =
      list.find((p) => p.id === preferred) ??
      list.find((p) => p.models.some((m) => m.selected && !m.stale));
    setProvider(chosen?.id ?? "");
    const first =
      chosen?.models.find((m) => m.selected && !m.stale)?.id ?? "";
    setModel(first);
  }, []);

  useEffect(() => {
    void Promise.all([listProviders(), getSettings()]).then(([list, settings]) => {
      adoptProvider(list, settings?.polish_provider ?? "");
      if (settings?.llm_output_dir) setOutputDir(settings.llm_output_dir);
    });
    void getPolishJob().then((st) => {
      if (st) setJob(st);
    });
    return () => {
      cancelled.current = true;
    };
  }, [adoptProvider]);

  const statPaths = useCallback(async (paths: string[]): Promise<StagedFile[]> => {
    const bridge = shell();
    if (bridge?.StatFiles) {
      const metas = await bridge.StatFiles(paths);
      return metas.filter((m) => !m.error).map((m) => ({ path: m.path, size: m.size }));
    }
    return paths.map((p) => ({ path: p, size: -1 }));
  }, []);

  const addPaths = useCallback(
    async (paths: string[]) => {
      if (paths.length === 0) return;
      const files = await statPaths(paths);
      setStaged((prev) => addStaged(prev, files));
      setError("");
      setNotice("");
    },
    [statPaths],
  );

  useEffect(() => onFilesDropped((paths) => void addPaths(paths)), [addPaths]);

  const pick = useCallback(async () => {
    const bridge = shell();
    if (!bridge?.PickTextFiles) {
      setNotice(t("task.pickHint"));
      return;
    }
    const files = await bridge.PickTextFiles();
    if (files && files.length > 0) await addPaths(files);
  }, [addPaths, t]);

  const chooseOutput = useCallback(async () => {
    const bridge = shell();
    if (!bridge?.PickFolder) {
      setNotice(t("task.pickHint"));
      return;
    }
    const dir = await bridge.PickFolder(outputDir);
    if (!dir) return;
    const res = await saveSettings({ llm_output_dir: dir });
    if (res.error) {
      setError(res.error);
      return;
    }
    setOutputDir(dir);
    setNotice(t("task.saved"));
  }, [outputDir, t]);

  const reveal = useCallback(
    async (path: string, containing: boolean) => {
      if (path === "") return;
      const bridge = shell();
      if (containing && bridge?.OpenContainingFolder) {
        await bridge.OpenContainingFolder(path);
        return;
      }
      if (!containing && bridge?.OpenFolder) {
        await bridge.OpenFolder(path);
        return;
      }
      void navigator.clipboard?.writeText(path);
      setNotice(path);
    },
    [],
  );

  const poll = useCallback(async (id: string): Promise<PolishStatus | null> => {
    for (;;) {
      if (cancelled.current) return null;
      await new Promise((r) => setTimeout(r, POLL_MS));
      const st = await getPolishJob(id);
      if (!st) return null;
      setJob(st);
      if (st.state === "done" || st.state === "failed" || st.state === "canceled") return st;
    }
  }, []);

  const runAll = useCallback(async () => {
    if (running) return;
    if (provider === "" || model === "") {
      setError(t("polish.noModel"));
      return;
    }
    const tasks: { name: string; req: { input_path?: string; text?: string } }[] = staged.map((f) => ({
      name: baseName(f.path),
      req: { input_path: f.path },
    }));
    if (pasted.trim() !== "") {
      tasks.push({ name: t("polish.pasteTitle"), req: { text: pasted } });
    }
    if (tasks.length === 0) {
      setError(t("polish.emptyInput"));
      return;
    }
    setError("");
    setNotice("");
    setResults([]);
    setRunning(true);
    cancelled.current = false;
    try {
      for (const task of tasks) {
        if (cancelled.current) break;
        const started = await startPolish({
          ...task.req,
          provider,
          model,
          output_dir: outputDir,
        });
        if (started.error || !started.id) {
          setResults((prev) => [...prev, { name: task.name, error: started.error }]);
          continue;
        }
        jobId.current = started.id;
        const final = await poll(started.id);
        if (!final) break;
        setResults((prev) => [
          ...prev,
          {
            name: task.name,
            output: final.output_path,
            error: final.state === "failed" ? final.message : undefined,
          },
        ]);
        if (final.state === "done") {
          // A finished file leaves the staging list; a failed one stays visible
          // with the endpoint's own message instead of disappearing silently.
          if (task.req.input_path) {
            setStaged((prev) => removeStaged(prev, task.req.input_path as string));
          } else {
            setPasted("");
          }
        }
      }
    } finally {
      setRunning(false);
      jobId.current = "";
    }
  }, [model, outputDir, pasted, poll, provider, running, staged, t]);

  const stop = useCallback(async () => {
    cancelled.current = true;
    if (jobId.current !== "") {
      const res = await stopPolishJob(jobId.current);
      if (res.error) setError(res.error);
    }
  }, []);

  const canRun = (staged.length > 0 || pasted.trim() !== "") && provider !== "" && model !== "";

  return (
    <>
      <div className="page-head">
        <div>
          <h1 className="page-title">{t("polish.title")}</h1>
          <p className="page-sub">{t("polish.subtitle")}</p>
        </div>
        <Link href="/settings" className="btn">
          {t("task.polishGoSettings")}
        </Link>
      </div>

      <p className="mono muted">{t("polish.externalNote")}</p>

      <div className="split">
        <section className="split__aside">
          <div className="block__head">
            <h2 className="section-title">{t("polish.input")}</h2>
            <button type="button" className="btn" onClick={() => void pick()}>
              {t("polish.upload")}
            </button>
          </div>

          <div className="row row--between">
            <span className="mono muted">
              {t("polish.staged")}
              {staged.length > 0 ? ` · ${staged.length}` : ""}
            </span>
            {staged.length > 0 ? (
              <button type="button" className="btn" onClick={() => setStaged(clearStaged())}>
                {t("polish.clear")}
              </button>
            ) : null}
          </div>

          {staged.length === 0 ? (
            <p className="empty-state mono">{t("polish.emptyInput")}</p>
          ) : (
            <ul className="list">
              {staged.map((f) => (
                <li key={f.path} className="list__item list__item--static">
                  <span className="check-row__id mono" title={f.path}>
                    {baseName(f.path)}
                  </span>
                  <span className="mono muted">{formatSize(f.size)}</span>
                  <button
                    type="button"
                    className="btn"
                    onClick={() => setStaged((prev) => removeStaged(prev, f.path))}
                  >
                    {t("polish.remove")}
                  </button>
                </li>
              ))}
            </ul>
          )}

          <label className="field">
            <span className="field__label">{t("polish.paste")}</span>
            <textarea
              className="input mono"
              rows={8}
              value={pasted}
              spellCheck={false}
              placeholder={t("polish.pastePlaceholder")}
              onChange={(e) => setPasted(e.target.value)}
            />
          </label>
        </section>

        <div className="split__main">
          <section className="block">
            <div className="block__head">
              <h2 className="section-title">{t("polish.output")}</h2>
              <div className="toolbar">
                <button
                  type="button"
                  className="btn btn--primary"
                  disabled={!canRun || running}
                  onClick={() => void runAll()}
                >
                  {running ? t("polish.running") : t("polish.run")}
                </button>
                <button
                  type="button"
                  className="btn"
                  disabled={!running}
                  onClick={() => void stop()}
                >
                  {t("polish.stop")}
                </button>
              </div>
            </div>

            <div className="form-grid">
              <label className="field">
                <span className="field__label">{t("polish.provider")}</span>
                <select
                  className="input"
                  value={provider}
                  onChange={(e) => {
                    const id = e.target.value;
                    setProvider(id);
                    const first =
                      providers.find((p) => p.id === id)?.models.find((m) => m.selected && !m.stale)?.id ?? "";
                    setModel(first);
                  }}
                >
                  {providersWithModels.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.label || p.id}
                    </option>
                  ))}
                  {provider !== "" && !providersWithModels.some((p) => p.id === provider) ? (
                    <option value={provider}>{provider}</option>
                  ) : null}
                </select>
              </label>
              <label className="field">
                <span className="field__label">{t("polish.model")}</span>
                <select className="input" value={model} onChange={(e) => setModel(e.target.value)}>
                  {models.map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.id}
                    </option>
                  ))}
                  {model !== "" && !models.some((m) => m.id === model) ? (
                    <option value={model}>{model}</option>
                  ) : null}
                </select>
              </label>
              <label className="field field--wide">
                <span className="field__label">{t("polish.outputDir")}</span>
                <div className="row">
                  <input
                    className="input mono field--grow"
                    value={outputDir}
                    spellCheck={false}
                    placeholder="D:\\polish"
                    onChange={(e) => setOutputDir(e.target.value)}
                  />
                  <button type="button" className="btn" onClick={() => void chooseOutput()}>
                    {t("polish.outputPick")}
                  </button>
                  <button
                    type="button"
                    className="btn"
                    onClick={() => void reveal(outputDir, false)}
                  >
                    {t("polish.outputOpen")}
                  </button>
                </div>
              </label>
            </div>

            {models.length === 0 ? (
              <p className="notice notice--fail">
                {t("polish.noModel")} · <Link href="/settings">{t("task.polishGoSettings")}</Link>
              </p>
            ) : null}
            {error !== "" ? (
              <p className="notice notice--fail" role="alert">
                {error}
              </p>
            ) : null}
            {notice !== "" ? <p className="notice mono">{notice}</p> : null}
          </section>

          <section className="block">
            <div className="block__head">
              <h2 className="section-title">{t("polish.preview")}</h2>
              {job ? (
                <span className="mono muted">
                  {job.state === "running"
                    ? `${t("polish.running")} · ${job.percent}%`
                    : job.state === "done"
                      ? t("polish.done")
                      : job.state === "failed"
                        ? t("polish.failed")
                        : job.state === "canceled"
                          ? t("polish.canceled")
                          : t("polish.queued")}
                  {job.blocks > 0 ? ` · ${t("polish.blocks", { n: String(job.blocks) })}` : ""}
                  {job.degraded > 0 ? ` · ${t("polish.degraded", { n: String(job.degraded) })}` : ""}
                </span>
              ) : null}
            </div>

            {job?.message && job.state !== "done" ? (
              <p className="notice notice--fail">{job.message}</p>
            ) : null}

            {job?.preview ? (
              <pre className="preview mono">{job.preview}</pre>
            ) : (
              <p className="empty-state mono">{t("polish.empty")}</p>
            )}

            {job?.output_path ? (
              <div className="toolbar toolbar--wrap">
                <span className="mono muted">{job.output_path}</span>
                <button
                  type="button"
                  className="btn"
                  onClick={() => void reveal(job.output_path ?? "", true)}
                >
                  {t("polish.openOutput")}
                </button>
                {job.input_path && job.input_path !== "pasted" ? (
                  <button
                    type="button"
                    className="btn"
                    onClick={() => void reveal(job.input_path ?? "", true)}
                  >
                    {t("polish.openUpload")}
                  </button>
                ) : null}
              </div>
            ) : null}

            {results.length > 0 ? (
              <ul className="list" style={{ marginTop: "var(--sp-3)" }}>
                {results.map((r, i) => (
                  <li key={`${r.name}-${i}`} className="list__item list__item--static">
                    <span className="mono">{r.name}</span>
                    <span className="mono muted" title={r.output ?? r.error}>
                      {r.error ? r.error : r.output}
                    </span>
                  </li>
                ))}
              </ul>
            ) : null}
          </section>
        </div>
      </div>
    </>
  );
}
