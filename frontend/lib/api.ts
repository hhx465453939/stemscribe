// Typed bridge to the Go backend.
//
// In the shell, window.go.main.App exposes the bindings. In a plain browser (and
// during `next build`) there is no bridge, so we fall back to demo data. The
// fallback is explicit and the UI labels it — never a silent fake.
//
// Localisation rule: this module never returns user-visible prose. It returns
// i18n keys and the components translate them (CHG-0007 AC-04).

import type { Key } from "./i18n";

export type TaskStage =
  | "queued"
  | "downloading"
  | "separating"
  | "transcribing"
  | "aligning"
  | "polishing"
  | "exporting"
  | "done"
  | "failed";

export interface TaskView {
  id: string;
  /** Present for real tasks coming from the backend. */
  title?: string;
  /** Present for demo tasks, so their text localises with the UI. */
  titleKey?: Key;
  stage: TaskStage;
  current: number;
  total: number;
  detail: string;
  errorHintKey?: Key;
  errorHint?: string;
}

export interface ModelCaps {
  context_window: number;
  max_output_tokens: number;
  vision: boolean;
  tools: boolean;
  streaming: boolean;
  reasoning_supported: boolean;
  reasoning_mode?: string;
}

export interface ModelParams {
  temperature: number;
  top_p: number;
  max_tokens: number;
  reasoning_effort?: string;
  stream: boolean;
}

export interface ProviderModel {
  id: string;
  caps: ModelCaps;
  /** Goes with the model, not with the caps object: the Go API emits it at the
   *  model level, and putting it inside `caps` made every badge read `undefined`. */
  caps_source: "registry" | "probe" | "manual";
  params: ModelParams;
}

/** One model as configured for a provider (the settings page checklist). */
export interface LlmModelView extends ProviderModel {
  display?: string;
  selected?: boolean;
  stale?: boolean;
}

/** A configured endpoint. `has_secret` is the only trace of the key. */
export interface LlmProviderView {
  id: string;
  label: string;
  kind: "openai_compat" | "anthropic";
  base_url: string;
  timeout_s: number;
  enabled: boolean;
  insecure_tls: boolean;
  extra_headers?: Record<string, string>;
  models: LlmModelView[];
  has_secret: boolean;
  secrets_persisted: boolean;
}

export interface LlmTestResult {
  ok: boolean;
  latency_ms: number;
  model_count: number;
  message: string;
  error_kind?: string;
  status?: number;
}

/** Standalone polish workspace job. */
export interface PolishStatus {
  id: string;
  state: "queued" | "running" | "done" | "failed" | "canceled";
  input_path?: string;
  title: string;
  provider: string;
  provider_label?: string;
  model: string;
  prompt_id?: string;
  output_path?: string;
  meta_path?: string;
  message?: string;
  percent: number;
  blocks: number;
  degraded: number;
  invented: number;
  elapsed_ms: number;
  started_at: string;
  ended_at?: string;
  preview?: string;
}

interface Bridge {
  ListTasks(): Promise<TaskView[]>;
  ProbeHardware(): Promise<Record<string, unknown>>;
  RefreshModels(providerId: string): Promise<string[]>;
}

declare global {
  interface Window {
    go?: { main?: { App?: Bridge } };
  }
}

export function bridge(): Bridge | null {
  if (typeof window === "undefined") return null;
  return window.go?.main?.App ?? null;
}

export const isShell = (): boolean => bridge() !== null;

export interface LibraryItemView {
  id: string;
  title: string;
  status: string;
  /** Absolute bundle directory. Used by "open folder" and by the API assertion. */
  dir: string;
  segments: number;
  duration_ms: number;
  engine: string;
  engine_version: string;
  model_id?: string;
  transcribe_backend?: string;
}

/** Real bundles only. An empty array is the truth when nothing has run yet. */
export async function listLibrary(): Promise<LibraryItemView[]> {
  try {
    const res = await fetch("/api/library", { cache: "no-store" });
    if (!res.ok) return [];
    const body = (await res.json()) as { items?: LibraryItemView[] };
    return body.items ?? [];
  } catch {
    return [];
  }
}

export interface CatalogItemView {
  id: string;
  name: string;
  kind: string;
  license: string;
  tier?: string;
  size_mb: number;
  vram_mb: number;
  installed: boolean;
  /** Registry version, or the installed audio-separator version. */
  version?: string;
  /** Absolute install directory; only present when installed. */
  path?: string;
  /** Execution device a runtime provides: "cuda12" or "cpu". */
  backend?: string;
  /** Installed, but on a device this machine should not be using (CPU on a CUDA box). */
  upgrade?: boolean;
  /** Separator architecture (mdx/vr/demucs/mdxc/roformer); empty for other kinds. */
  architecture?: string;
  /** Stems a separator model produces, in canonical order. */
  stems?: string[];
  /** Weights whose licence forbids commercial use; the row marks them. */
  non_commercial?: boolean;
  /** Separation runtime only: "cuda", "cpu" or "absent". */
  torch_backend?: string;
}

export interface CatalogView {
  installed: CatalogItemView[];
  available: CatalogItemView[];
}

/** Installed versus downloadable, as reported by the Go registry. */
export async function listCatalog(): Promise<CatalogView> {
  try {
    const res = await fetch("/api/models", { cache: "no-store" });
    if (!res.ok) return { installed: [], available: [] };
    return (await res.json()) as CatalogView;
  } catch {
    return { installed: [], available: [] };
  }
}

export interface InstallJobView {
  id: string;
  target: string;
  state: "idle" | "running" | "done" | "failed";
  percent: number;
  message: string;
}

/** Starts an install. Returns an error string instead of throwing, so the UI can show
 * the refusal verbatim (unverified entries are refused by design, not by accident). */
export async function startInstall(id: string): Promise<{ error?: string }> {
  try {
    const res = await fetch(`/api/models/${encodeURIComponent(id)}/install`, { method: "POST" });
    const body = (await res.json().catch(() => ({}))) as { id?: string; error?: string };
    if (!res.ok) return { error: body.error || `HTTP ${res.status}` };
    return {};
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

/** Current install job. Percent is only meaningful when > 0. */
export async function getInstallStatus(): Promise<InstallJobView | null> {
  try {
    const res = await fetch("/api/models/install", { cache: "no-store" });
    if (!res.ok) return null;
    return (await res.json()) as InstallJobView;
  } catch {
    return null;
  }
}

export interface QueueItemView {
  id: string;
  input: string;
  state: "waiting" | "running" | "done" | "failed" | "canceled";
  percent: number;
  segments: number;
  artifact_dir: string;
  message: string;
  /** Pipeline stage id while running (separate, transcribe, ...). */
  stage?: string;
  /** Milliseconds since the run started; 0 when not running. */
  elapsed_ms?: number;
  /** True after a stop was requested but before the process tree is gone. */
  stopping?: boolean;
  /** Machine codes the row must surface, e.g. MODEL_SUBSTITUTED. */
  warnings?: string[];
}

export interface QueueView {
  items: QueueItemView[];
  current: string;
  done: number;
  total: number;
}

/** Queues several inputs. Rejected paths come back verbatim so the UI can explain
 * why (e.g. a .txt is refused at the door rather than failing three stages later). */
export async function enqueue(
  inputs: string[],
  opts: {
    outputDir?: string;
    model?: string;
    /** Stage-1 separation model; empty keeps the configured default. */
    separator?: string;
    /** Stems to keep after separation; empty keeps everything the model produces. */
    stems?: string[];
    params?: Record<string, string>;
    /** Optional last stage. */
    polish?: boolean;
    polishProvider?: string;
    polishModel?: string;
    polishPrompt?: string;
  } = {},
): Promise<{ added?: number; rejected?: string[]; error?: string }> {
  try {
    const res = await fetch("/api/queue", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        inputs,
        output_dir: opts.outputDir ?? "",
        model: opts.model ?? "",
        separator: opts.separator ?? "",
        stems: opts.stems ?? [],
        params: opts.params ?? {},
        polish: opts.polish ?? false,
        polish_provider: opts.polishProvider ?? "",
        polish_model: opts.polishModel ?? "",
        polish_prompt: opts.polishPrompt ?? "",
      }),
    });
    const body = (await res.json().catch(() => ({}))) as {
      added?: number;
      rejected?: string[];
      error?: string;
    };
    if (!res.ok) return { error: body.error || `HTTP ${res.status}` };
    return body;
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

export async function getQueue(): Promise<QueueView | null> {
  try {
    const res = await fetch("/api/queue", { cache: "no-store" });
    if (!res.ok) return null;
    return (await res.json()) as QueueView;
  } catch {
    return null;
  }
}

export async function removeQueued(id: string): Promise<boolean> {
  try {
    const res = await fetch(`/api/queue/${encodeURIComponent(id)}`, { method: "DELETE" });
    return res.ok || res.status === 204;
  } catch {
    return false;
  }
}

/** Stops the running item. The row stays visible with state "canceled". */
export async function stopQueued(id: string): Promise<{ error?: string }> {
  try {
    const res = await fetch(`/api/queue/${encodeURIComponent(id)}/stop`, { method: "POST" });
    if (res.ok) return {};
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    return { error: body.error || `HTTP ${res.status}` };
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

export interface SettingsView {
  output_dir: string;
  model: string;
  /** UVR5 separation model. Separate from the transcription model on purpose. */
  separator?: string;
  /** Optional last stage: polish the transcript with an LLM. */
  polish?: boolean;
  polish_provider?: string;
  polish_model?: string;
  polish_prompt?: string;
  /** Effective editable prompt (custom text, or the embedded default). */
  polish_prompt_text?: string;
  /** The embedded default, so the UI can reset without hardcoding it. */
  polish_prompt_default?: string;
  polish_prompt_custom?: boolean;
  /** Default folder for the standalone polish workspace. */
  llm_output_dir?: string;
  workdir: string;
}

export async function getSettings(): Promise<SettingsView | null> {
  try {
    const res = await fetch("/api/settings", { cache: "no-store" });
    if (!res.ok) return null;
    return (await res.json()) as SettingsView;
  } catch {
    return null;
  }
}

export async function saveSettings(patch: {
  output_dir?: string;
  model?: string;
  separator?: string;
  polish?: boolean;
  polish_provider?: string;
  polish_model?: string;
  polish_prompt?: string;
  polish_prompt_text?: string;
  llm_output_dir?: string;
}): Promise<{ error?: string }> {
  try {
    const res = await fetch("/api/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(patch),
    });
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    if (!res.ok) return { error: body.error || `HTTP ${res.status}` };
    return {};
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

// ---- LLM providers (settings page) ----

export interface ProviderInput {
  id: string;
  label: string;
  kind: "openai_compat" | "anthropic";
  base_url: string;
  timeout_s: number;
  enabled: boolean;
  insecure_tls?: boolean;
  /** Omit to keep the stored key; empty string removes it. A value replaces it. */
  api_key?: string;
}

export async function listProviders(): Promise<LlmProviderView[]> {
  try {
    const res = await fetch("/api/llm/providers", { cache: "no-store" });
    if (!res.ok) return [];
    const body = (await res.json()) as { providers?: LlmProviderView[] };
    return body.providers ?? [];
  } catch {
    return [];
  }
}

export async function saveProvider(
  input: ProviderInput,
): Promise<{ provider?: LlmProviderView; error?: string }> {
  try {
    const res = await fetch("/api/llm/providers", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    });
    const body = (await res.json().catch(() => ({}))) as LlmProviderView & { error?: string };
    if (!res.ok) return { error: body.error || `HTTP ${res.status}` };
    return { provider: body };
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

export async function removeProvider(id: string): Promise<{ error?: string }> {
  try {
    const res = await fetch(`/api/llm/providers/${encodeURIComponent(id)}`, { method: "DELETE" });
    if (res.ok || res.status === 204) return {};
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    return { error: body.error || `HTTP ${res.status}` };
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

export async function testProvider(
  id: string,
): Promise<{ result?: LlmTestResult; error?: string }> {
  try {
    const res = await fetch(`/api/llm/providers/${encodeURIComponent(id)}/test`, { method: "POST" });
    const body = (await res.json().catch(() => ({}))) as LlmTestResult & { error?: string };
    if (!res.ok) return { error: body.error || `HTTP ${res.status}` };
    return { result: body };
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

export async function refreshProvider(
  id: string,
): Promise<{ provider?: LlmProviderView; error?: string; kind?: string }> {
  try {
    const res = await fetch(`/api/llm/providers/${encodeURIComponent(id)}/refresh`, {
      method: "POST",
    });
    const body = (await res.json().catch(() => ({}))) as LlmProviderView & {
      error?: string;
      kind?: string;
    };
    if (!res.ok) return { error: body.error || `HTTP ${res.status}`, kind: body.kind };
    return { provider: body };
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

export async function selectProviderModels(
  id: string,
  selected: string[],
): Promise<{ provider?: LlmProviderView; error?: string }> {
  try {
    const res = await fetch(`/api/llm/providers/${encodeURIComponent(id)}/models`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ selected }),
    });
    const body = (await res.json().catch(() => ({}))) as LlmProviderView & { error?: string };
    if (!res.ok) return { error: body.error || `HTTP ${res.status}` };
    return { provider: body };
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

export async function addProviderModel(
  id: string,
  modelId: string,
  display: string,
): Promise<{ provider?: LlmProviderView; error?: string }> {
  try {
    const res = await fetch(`/api/llm/providers/${encodeURIComponent(id)}/models`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ id: modelId, display }),
    });
    const body = (await res.json().catch(() => ({}))) as LlmProviderView & { error?: string };
    if (!res.ok) return { error: body.error || `HTTP ${res.status}` };
    return { provider: body };
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

// ---- Standalone polish workspace ----

export interface PolishRequest {
  input_path?: string;
  text?: string;
  provider: string;
  model: string;
  prompt_id?: string;
  output_dir?: string;
}

export async function startPolish(
  req: PolishRequest,
): Promise<{ id?: string; error?: string }> {
  try {
    const res = await fetch("/api/llm/polish", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(req),
    });
    const body = (await res.json().catch(() => ({}))) as { id?: string; error?: string };
    if (!res.ok) return { error: body.error || `HTTP ${res.status}` };
    return body;
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

export async function getPolishJob(id?: string): Promise<PolishStatus | null> {
  try {
    const url = id ? `/api/llm/polish/${encodeURIComponent(id)}` : "/api/llm/polish";
    const res = await fetch(url, { cache: "no-store" });
    if (!res.ok) return null;
    return (await res.json()) as PolishStatus;
  } catch {
    return null;
  }
}

export async function stopPolishJob(id: string): Promise<{ error?: string }> {
  try {
    const res = await fetch(`/api/llm/polish/${encodeURIComponent(id)}/stop`, { method: "POST" });
    if (res.ok) return {};
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    return { error: body.error || `HTTP ${res.status}` };
  } catch (e) {
    return { error: e instanceof Error ? e.message : String(e) };
  }
}

/** Interface a native shell exposes; absent in a plain browser. */
export interface ShellBridge {  PickFiles?: () => Promise<string[]>;
  PickTextFiles?: () => Promise<string[]>;
  PickFolder?: (initial?: string) => Promise<string>;
  StatFiles?: (paths: string[]) => Promise<{ path: string; size: number; error?: string }[]>;
  OpenFolder?: (path: string) => Promise<void>;
  OpenContainingFolder?: (path: string) => Promise<void>;
}

export function shell(): ShellBridge | null {
  if (typeof window === "undefined") return null;
  return (window as unknown as { go?: { main?: { App?: ShellBridge } } }).go?.main?.App ?? null;
}

/** The bits of the Wails runtime this UI uses. Absent in a browser. */
interface WailsRuntime {
  OnFileDrop?: (
    cb: (x: number, y: number, paths: string[]) => void,
    useDropTarget?: boolean,
  ) => void;
  OnFileDropOff?: () => void;
}

/**
 * Subscribes to files dropped on the window. Returns an unsubscribe function.
 *
 * `useDropTarget=false` accepts a drop anywhere in the window instead of only on an
 * element tagged via a CSS variable; for a single-window tool that is the behaviour
 * people expect (ADR-040).
 */
export function onFilesDropped(cb: (paths: string[]) => void): () => void {
  if (typeof window === "undefined") return () => {};
  const rt = (window as unknown as { runtime?: WailsRuntime }).runtime;
  if (!rt?.OnFileDrop) return () => {};
  rt.OnFileDrop((_x, _y, paths) => {
    if (Array.isArray(paths) && paths.length > 0) cb(paths);
  }, false);
  return () => rt.OnFileDropOff?.();
}

/** Formats mm:ss from milliseconds; used by the library table. */
export function formatDuration(ms: number): string {
  if (!ms || ms <= 0) return "—";
  const total = Math.round(ms / 1000);
  const m = Math.floor(total / 60);
  const s = total % 60;
  return `${m}:${String(s).padStart(2, "0")}`;
}

interface LibraryItem {
  id: string;
  title: string;
  status: string;
  segments: number;
  stages_done: number;
  stages_total: number;
  engine: string;
  engine_version: string;
}

// No fabricated fallback. When the backend is unreachable the board stays empty and
// says so; invented rows would make a broken system indistinguishable from a
// working one, which is exactly the failure this project refuses.
export async function listTasks(): Promise<TaskView[]> {
  try {
    const res = await fetch("/api/library", { cache: "no-store" });
    if (!res.ok) return [];
    const body = (await res.json()) as { items?: LibraryItem[] };
    return (body.items ?? []).map((it) => ({
      id: it.id,
      title: it.title || it.id,
      stage: (it.status === "done" ? "done" : it.status === "failed" ? "failed" : "queued") as TaskStage,
      current: it.stages_done,
      total: it.stages_total,
      detail: [it.engine, it.engine_version].filter(Boolean).join(" "),
    }));
  } catch {
    return [];
  }
}

// Empty on purpose. The LLM provider layer is configured by the user at runtime
// (settings → Provider); there is no shipped demo endpoint, and inventing one with
// a fake context window would be indistinguishable from a working provider.
export const demoModels: ProviderModel[] = [];

export function formatContextWindow(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n % 1_000_000 === 0 ? 0 : 1)}M`;
  if (n >= 1000) return `${Math.round(n / 1000)}k`;
  return String(n);
}

/** Maps a pipeline stage to its dictionary key; translation stays in the UI. */
export function stageKey(stage: TaskStage): Key {
  return `stage.${stage}` as Key;
}
