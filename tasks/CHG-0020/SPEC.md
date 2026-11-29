# CHG-0020 · SPEC — LLM 润色闭环

| 项 | 值 |
|---|---|
| status | **closed**（2026-11-29；AC-01…18 按 TRACEABILITY 验证，真实网关数值 TBD） |
| prd_ref | `tasks/CHG-0020/PRD.md` |
| 影响面 | 后端新增 `internal/{llmstore,polish,llmctl}`；pipeline/runctl/webapi/config 接线；前端设置页重做 + 新增润色工作台 + 新建任务阶段 4；CLI 新增 `llm` 子命令；README/docs |
| 关联 ADR | ADR-004（不许静默降级）、ADR-005（LLM provider 抽象）、ADR-008（DPAPI 密钥）、ADR-022（单一 handler）、ADR-023（进度不得伪造）、ADR-030（参数唯一来源） |
| 依赖 | CHG-0010（运行控制）、CHG-0015/0019（pipeline 与阶段选择）、CHG-0008（参数快照） |

## 1. 架构与数据流

```
┌──────────────── 前端 ────────────────────────────────────────────────┐
│ /settings  端点 CRUD · 验证连接 · 刷新 · 搜索 · 勾选模型              │
│ /polish    文本上传/粘贴 · 暂存 · 运行润色 · 输出目录 · 预览/打开      │
│ /          新建任务 · 阶段 4「LLM 润色（可选）」                      │
└───────────────┬──────────────────────────────────────────────────────┘
                │ fetch /api/llm/*
┌───────────────▼──────────────────────────────────────────────────────┐
│ webapi（唯一 handler，桌面窗口与 loopback 共用）                       │
│  /api/llm/providers            GET/POST                              │
│  /api/llm/providers/{id}       DELETE                                │
│  /api/llm/providers/{id}/test  POST                                  │
│  /api/llm/providers/{id}/refresh POST                                │
│  /api/llm/providers/{id}/models  PUT  （勾选集）                      │
│  /api/llm/polish               GET(latest)/POST(start)               │
│  /api/llm/polish/{id}          GET · /stop POST                      │
└───────┬───────────────────────────────┬──────────────────────────────┘
        │                               │
┌───────▼──────────┐            ┌───────▼──────────┐
│ llmstore         │            │ llmctl           │
│ - providers.json │            │ - 串行润色任务    │
│ - secrets.bin    │◄───────────│ - 进度/取消/结果  │
│ - 刷新/合并/勾选 │            └───────┬──────────┘
└───────┬──────────┘                    │
        │ provider.Client               │ polish.Client
┌───────▼───────────────────────────────▼──────────────────────────────┐
│ provider（已有）ListModels / Chat / 分块 / 锚点 / 错误分类            │
└──────────────────────────────────────────────────────────────────────┘

runctl.Options.Polish ──► pipeline.Request.Polisher ──► StagePolish
                                                        └─ text/polished.md
```

## 2. 关键设计

### 2.1 Provider 持久化与密钥

- `config/providers.json`（非密钥，schema 1）：
  ```jsonc
  { "schema": 1, "providers": [ { "id","label","kind","base_url","timeout_s",
      "enabled","insecure_tls","extra_headers",
      "models":[{"id","display","caps","caps_source","params","selected","stale"}] } ] }
  ```
- `config/secrets.bin`：`{"providers":{"<id>":"<key>"}}` 的 JSON 经 DPAPI 加密；只写当前用户可解。
- 读失败（非 Windows / DPAPI 损坏）→ 返回错误并在 UI 显示「本机密钥库不可用」，**不回退明文**。
- 所有对外结构体使用 `has_secret bool`，密钥永不序列化。

### 2.2 刷新与合并（ADR-005 三层能力）

```
existing = 按 id 建索引
for id in endpoint_models:
    if existing: keep params/caps/caps_source/selected/display, stale=false
    else:        caps=ConservativeDefaults(), caps_source="probe", params=DefaultParams(caps), selected=false
for id in existing but not in endpoint: stale=true（不删除）
```
- 刷新只改模型列表，不改 provider 字段；provider 字段必须显式 `POST` 保存。
- 刷新失败（401/超时）不修改磁盘上的列表，返回错误分类。

### 2.3 勾选模型 = 工作流白名单

- `selected` 按模型持久化；`GET /api/llm/providers` 原样返回。
- 新建任务与工作台的模型下拉只列 `selected && !stale`；若当前配置的模型不在其中，保留一个标注
  「未勾选/已下架」的选项并禁止开始，而不是静默换成别的模型（ADR-004）。
- 提供 `全选 / 清空 / 只选搜索结果` 三个批量动作，避免几十个模型逐个点。

### 2.4 润色阶段（pipeline）

- `pipeline.Polisher` 接口（pipeline 不知道 provider 细节）：
  ```go
  type Polisher interface {
      Polish(ctx context.Context, segs []Segment, onProgress func(done, total int)) (string, error)
  }
  ```
- `Request.Polisher == nil` → polish 阶段 `disabled by settings`，行为与今天一致。
- 成功：写 `text/polished.md`，`MarkDoneWith` 指纹，事件 `stage.end ok`。
- 失败：事件 `stage.warn code=<LLM_*>`，**不 MarkDone、不 return error**，后续 export 照常；
  下次运行会重试 polish。`Result.Completed` 不含 polish。
- 每块校验锚点；缺失锚点的块用原文替换并在产物头部记 `degraded_blocks`。

### 2.5 润色哈希（resume 粒度）

```
polishHash = HashParams("polish", providerID, modelID, promptID, promptHash)
```
- 进 `stageParams["polish"]`：换模型/换 provider/换提示词只让 polish 重跑。
- 关闭润色时 `disabled[polish]=true`，不参与 Plan 分母。

### 2.6 独立润色工作台（llmctl）

- 输入二选一：`input_path`（.txt/.md/.srt/.vtt）或 `text`（粘贴）。
- 解析：
  - `.srt` / `.vtt` / `text/transcript.json` → 带锚点段落，走锚点守恒；
  - 其他纯文本 → 按空行/句末切块，无锚点要求，输出纯 Markdown。
- 串行（同一时刻一个润色任务，避免同一网关被本机并发打爆），状态机与 `runctl.Service` 同构：
  `queued → running → done|failed|canceled`，`percent = done/total` 来自真实块进度（ADR-023）。
- 输出：
  - `polished-<slug>-<UTC timestamp>.md`
  - `polished-<slug>-<UTC timestamp>.meta.json`
    `{ schema, provider_id, provider_label, model_id, prompt_id, prompt_hash, source, blocks, degraded, usage, elapsed_ms, created_at }`
- 输出目录为空 → `<workdir>/libraries/polish/`；非空先 `CheckOutputDir` 再跑。
- 取消：context 传播到 HTTP 请求；已写产物保留（半成品标 `canceled`，不冒充完成）。

### 2.7 提示词

内置 `clean-transcript@1`（常量 + sha256 前缀），硬约束写入模板正文：
只做语言层规整、保留锚点、无法确定标 `[?]`、语言与输入一致。
`prompt_id` / `prompt_hash` 进产物 meta 与日志；本 CHG 不做在线编辑器。

### 2.8 错误隔离矩阵

| 码 | 整集行为 | 工作台行为 |
|---|---|---|
| `LLM_AUTH` / `LLM_NOT_FOUND` / `LLM_REFUSED` | warn + 跳过 polish | failed + 原话 |
| `LLM_RATE_LIMIT` / `LLM_TIMEOUT` / `LLM_NETWORK` | 块级重试 2 次；仍失败则 warn + 跳过 | 块级重试后 failed |
| `LLM_CONTEXT_EXCEEDED` | 自动分块（预算 = context*0.4） | 同左 |
| `LLM_BAD_FORMAT` | 该块降级原文，继续 | 该块降级，任务继续 |

## 3. 验收判据（能红）

| # | 判据 | 失败条件 |
|---|---|---|
| AC-01 | 可新增/修改/删除 provider；重启进程后配置仍在；`GET` 响应无明文 key，只有 `has_secret` | 配置丢失；响应出现 `sk-…` 或 key 字段 |
| AC-02 | 密钥以 DPAPI 密文落 `config/secrets.bin`；仓库与日志无明文 | 明文出现在任何文件/日志 |
| AC-03 | 「验证连接」返回可达、耗时、模型数、错误分类；错误原话可见 | 伪造成功；或只有「失败」两个字 |
| AC-04 | 「刷新模型」兼容三种响应形状；已存在模型保留 params/caps/selected；消失的标 stale 不删除 | 刷新后勾选/手改丢失；模型被删 |
| AC-05 | 搜索按 id/display 过滤，大小写不敏感，显示命中数；无命中给空态 | 输入后列表不变；或空列表无提示 |
| AC-06 | 勾选持久化；全选/清空/只选搜索结果可用；未勾选模型不出现在新建任务/工作台下拉 | 下拉出现未勾选模型；勾选重启丢失 |
| AC-07 | 新建任务页有润色开关 + provider/model；开启后队列进度出现 polish 阶段 | 页面无润色选项；或开了不跑 |
| AC-08 | 换润色模型后 resume 只重跑 polish，不重跑 separate/transcribe/align | 日志显示 separate/transcribe 重跑 |
| AC-09 | 润色失败（401/超时）时 run 仍 `done`，`transcript.*` 与资料库条目存在，事件有 `LLM_*` | 整集 failed；或产物缺失 |
| AC-10 | 带锚点输入：输出锚点集合等于输入；丢锚点的块降级为原文并计入 degraded | 锚点丢失仍标成功；或输出无时间戳 |
| AC-11 | 超上下文输入自动分块；每块预算 ≤ context*0.4；单块超限不截断 | 发送超限请求；或按字符腰斩锚点 |
| AC-12 | 工作台：上传/拖入/粘贴 → 暂存 → 移除/清空 → 选目录 → 运行/停止 → 预览 → 打开上传/输出目录 | 任一动作缺失或点了没反应 |
| AC-13 | 产物 `polished-*.md` + `.meta.json` 字段齐全；文件名无非法字符；重复运行不覆盖 | 只有 md；或 meta 缺 provider/model/prompt |
| AC-14 | 队列/进度将 polish 显示为「润色中」；失败显示错误码；完成后可打开产物目录 | 显示为未知阶段；失败无原因 |
| AC-15 | zh/en 文案齐平（类型检查强制）；双主题截图可读；窄屏 900px 不横向溢出 | 缺键仍能构建；文字溢出 |
| AC-16 | 页头/区块编号/表单栅格/按钮层级统一；无裸色值与裸圆角；对比度不降级 | 新组件写死颜色；层级混乱 |
| AC-17 | `stemscribe llm test/models/polish` 能对真实端点验证并输出可读结果 | 命令不存在或没有真实 HTTP 调用 |
| AC-18 | README（中英）/LLM-PROVIDERS/PIPELINE/UI-DESIGN/TRACEABILITY 与实现一致；截图入库 | 文档仍写「未实现」；截图缺失 |

## 4. 独占文件清单（多 agent 并行边界）

本 CHG 独占：

```
internal/llmstore/**            新增
internal/polish/**              新增
internal/llmctl/**              新增
internal/provider/**            仅新增 Ping/Dialect 辅助（不改已有语义）
internal/pipeline/pipeline.go   仅 polish 阶段接线
internal/runctl/{run.go,service.go,queue.go,helpers.go,polish.go,capabilities.go}  仅 polish 选项/哈希/进度/可用性
internal/fsutil/dir.go          新增（可写目录校验，runctl 与 llmctl 共用）
internal/config/config.go       仅新增 polish 偏好字段
internal/store/bundle.go        仅 EngineInfo 增 PromptID/PromptHash
internal/webapi/handler.go      仅新增 /api/llm/* 路由
cmd/stemscribe/{cli.go,main.go} 仅新增 llm 子命令
cmd/stemscribe-gui/main_gui.go  仅新增 PickTextFiles / OpenContainingFolder
cmd/genparams/main.go           仅清 lint 债务（staticcheck，无行为变化）
internal/engine/proc_windows_test.go、internal/runctl/separator_install_test.go  仅清 lint 债务（errcheck，无行为变化）
frontend/**                     全量（本 CHG 内重做设置页、新增 /polish、改 NewTask）
tasks/CHG-0020/**、tasks/README.md
docs/{LLM-PROVIDERS,PIPELINE,UI-DESIGN}.md、README*.md、docs/images/**
```

不修改：`internal/registry/**`、`internal/resource/**`、`internal/downloader/**`；`internal/engine/**` 仅 test 的 lint 债务清理（无行为变化）。

## 5. 风险与回滚

| 风险 | 缓解 |
|---|---|
| 真实网关模型数很多，页面一次渲染卡顿 | 搜索/勾选在客户端；列表用轻量行，不加展开面板；1000 行内可接受 |
| 密钥库损坏导致配置打不开 | 读密钥失败时 provider 仍可列出（`has_secret=false`），UI 明确提示重填，不阻塞其他功能 |
| 润色长文导致整集变慢 | 关闭开关即完全回到旧链路；开启时失败不阻塞；块级预算与重试上限固定 |
| 旧 settings 缺字段 | 新字段零值走默认，不 bump schema，不拒绝旧文件 |
| 前端大改引入布局回归 | 只改 CSS 与页面结构，保留语义 token；双主题 × 中英截图 + 900px 窄屏检查 |
| 回滚 | 关闭润色开关即可停用整条润色链；`/api/llm/*` 为新增路由，删除不影响既有 API |

## 6. 交付顺序（同一 CHG 内）

1. 契约（本文件 + PRD + TRACEABILITY + CHG.md）与 tasks/README 登记。
2. `internal/llmstore` + 单测（合并规则、密钥、刷新、勾选）。
3. `internal/polish` + 单测（锚点、分块、降级、错误分类）。
4. `internal/llmctl` + 单测（解析、产物、取消、串行）。
5. pipeline/runctl/config/webapi 接线 + 单测（polish 非致命、哈希、进度）。
6. CLI `llm` 子命令（供 owner 用真实网关自测）。
7. 前端：设置页重做 → 润色工作台 → 新建任务阶段 4 → 全站排版。
8. E2E（mock 网关全链 + 真实 UI 截图），Checkfix 全绿。
9. 文档与 README、全局规范落盘。

## 7. 修订记录

| 日期 | 修订 | 原因 |
|---|---|---|
| 2026-11-27 | 初版 | owner 会话指令；明确「一个 CHG 内完整交付，不许拆分」 |
