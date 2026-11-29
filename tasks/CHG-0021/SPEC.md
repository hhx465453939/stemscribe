# CHG-0021 · SPEC — 可编辑润色提示词 + 默认编审模板

| 项 | 值 |
|---|---|
| status | **closed**（2026-11-29；AC-01…10 已按 TRACEABILITY 验证） |
| prd_ref | `tasks/CHG-0021/PRD.md` |
| 影响面 | 设置页、`/api/settings`、config、polish 核心、runctl、llmctl、产物 meta |
| 关联 ADR | ADR-005（LLM 抽象）、ADR-004（不许静默降级）、ADR-030（参数唯一来源） |
| 依赖 | CHG-0020（Provider/工作台/polish 阶段已闭环） |

## 1. 数据流

```
设置页「润色提示词」文本框
  ├─ GET  /api/settings → polish_prompt_text（生效值）/ polish_prompt_default / polish_prompt_custom
  └─ PUT  /api/settings { polish_prompt_text }
        → settings.LLM.PolishPrompt（空 = 用内置默认）
              │
   ┌──────────┴───────────┐
   ▼                      ▼
runctl.buildPolisher     llmctl.Start
   │                      │
   ▼                      ▼
polish.Request.CustomPrompt
   ├─ anchored：默认/自定义正文 + 硬锚点契约
   └─ plain：默认/自定义正文（无锚点契约）
        │
        ▼
产物：polished.md / text/polished.md + meta.prompt_id/prompt_hash
```

## 2. 关键设计

### 2.1 默认模板的存放

- `internal/polish/default_prompt.md`：owner 提供的完整模板，**逐字**保存。
- `internal/polish/prompt.go`：
  ```go
  //go:embed default_prompt.md
  var embeddedDefault string
  var DefaultPromptText = strings.TrimSpace(embeddedDefault)
  ```
- 不在 Go 里重排/删节模板；模板含 Markdown 反引号，必须用 embed 而不是 raw string。

### 2.2 生效提示词

```go
func PromptIDFor(custom string) string   // custom 非空 → "custom"，否则 "clean-transcript"
func PromptHash(custom string) string    // sha256(正文 + 锚点契约 + 纯文本契约) 前 12 位
func systemPrompt(custom, contract string) string
```

- anchored 模式追加 `anchorContract`（优先级最高）：
  1. `<transcript>` 每行以 `[HH:MM:SS]` 开头；输出正文每行也必须以对应锚点开头。
  2. 不得新增/合并/删除/改写锚点。
  3. 可在首个锚点前放标题/摘要、末尾放要点/待确认；这些区块不得含时间戳。
  4. 不确定保留原文并标 `[?]`。
  5. 只输出编辑结果，不解释过程。
- plain 模式追加 `plainContract`：不增事实、不改观点、不确定标 `[?]`、只输出结果。
- 锚点合并/降级逻辑沿用 CHG-0020：按锚点匹配，缺失回退原文并计 `degraded`，自造锚点丢弃计 `invented`。

### 2.3 预算

```go
budget := BlockBudget(caps) - EstimateTokens(systemPrompt)
if budget < 512 { budget = 512 }
```
长模板（约 2–3k tokens）不再把请求顶出上下文；分块仍按 `context*0.4` 上限。

### 2.4 存储与 API

- `config.LLMPrefs.PolishPrompt string`（自定义正文；空 = 默认）。
- `GET /api/settings` 新增：
  - `polish_prompt_text`：生效文本（自定义或默认）
  - `polish_prompt_default`：内置默认全文
  - `polish_prompt_custom`：是否自定义
- `PUT /api/settings` 接受 `polish_prompt_text`；空白视为恢复默认。
- 设置页不把默认模板写死在前端，全部来自 API，避免两处漂移。

### 2.5 工作流与工作台

- `runctl`：`buildPolisher(layout, opts, customPrompt)`；`promptID = PromptIDFor(custom)`；
  `stageParams["polish"] = polishHash(provider, model, promptID, PromptHash(custom))`。
- `llmctl.Start`：读取 `settings.LLM.PolishPrompt`；任务 `PromptID` 用 `PromptIDFor`；
  产物 meta 写 `prompt_id/prompt_hash`。
- 失败隔离不变：polish 失败只 `stage.warn`，逐字稿/字幕照常。

### 2.6 界面

- 设置页新增区块「润色提示词」：多行等宽 textarea（约 16 行，可滚动），
  右上角显示字符数；按钮「保存」「恢复默认」；说明锚点契约。
- 保存调用 `saveSettings({ polish_prompt_text })`；恢复默认发送空串并回填默认文本。
- 与现有 Provider/模型区并列，不新开页面。

## 3. 验收判据（能红）

| # | 判据 | 失败条件 |
|---|---|---|
| AC-01 | 设置页有「润色提示词」文本框，预填生效文本；保存后重启仍在 | 没有文本框；保存后丢失 |
| AC-02 | 「恢复默认」回到内置模板，`polish_prompt_custom=false` | 恢复后仍是自定义；或默认丢失 |
| AC-03 | 默认模板逐字等于 owner 提供内容（首行 `# Role：资深转录文稿编审与润色师`，含 `## Initialization`） | 被改写/删节/替换成旧短文 |
| AC-04 | 同一提示词同时用于任务第 4 阶段与工作台 | 两个入口用的不是同一份 |
| AC-05 | 锚点输入：输出正文每行保留锚点；丢锚点回退原文并计 degraded；自造锚点丢弃 | 丢锚点仍标成功；或整篇变报告 |
| AC-06 | 提示词正文/版本进入 polish 哈希与 meta；换提示词只重跑 polish | 换提示词后 resume 跳过；meta 无 hash |
| AC-07 | 请求预算扣除 system prompt token，不超上下文 | 长模板导致上下文超限 |
| AC-08 | 纯文本模式用同一提示词，但无锚点契约，允许标题/摘要/要点 | 纯文本被强制加时间戳 |
| AC-09 | zh/en 文案齐平；双主题可读；900px 不横向溢出 | 缺键仍能构建；textarea 撑破布局 |
| AC-10 | 单测/设置 API/E2E 覆盖；Checkfix 全绿 | 只有 UI，没有后端证据 |

## 4. 独占文件清单

```
internal/polish/{prompt.go,default_prompt.md,polish.go,prompt_test.go}
internal/config/config.go                仅新增 LLM.PolishPrompt
internal/runctl/{polish.go,run.go}        仅 custom prompt 接线/哈希
internal/llmctl/service.go                仅读取设置并传 CustomPrompt
internal/webapi/handler.go                仅 settings 三个字段
internal/webapi/llm_test.go               仅设置往返测试
frontend/app/settings/page.tsx            仅新增提示词区块
frontend/lib/{api,i18n}.ts                类型/函数/文案
frontend/app/globals.css                  仅 textarea 高度
docs/{LLM-PROVIDERS,UI-DESIGN,PIPELINE}.md、README*.md
tasks/CHG-0021/**、tasks/README.md
```

不修改：`internal/registry/**`、`internal/resource/**`、`internal/downloader/**`、`internal/engine/**`。

## 5. 风险与回滚

| 风险 | 缓解 |
|---|---|
| 长模板吃掉上下文 | 预算扣 prompt token，最小 512；超小上下文如实失败 |
| 模板要求“写报告”导致丢锚点 | 锚点契约优先；丢失块回退原文并计数，不静默 |
| 自定义提示词注入 | 模板属于本地配置；转写文本仍作为 user 数据块，system 不含用户内容 |
| 旧 bundle 的 polish hash 变化 | 换提示词本来就应该重跑润色；只影响 polish 阶段 |
| 回滚 | 清空设置里的 `polish_prompt` 即回默认；删除字段也不破坏旧文件 |

## 6. 修订记录

| 日期 | 修订 | 原因 |
|---|---|---|
| 2026-11-29 | 初版 | owner 实测后要求可编辑提示词并指定默认模板 |
