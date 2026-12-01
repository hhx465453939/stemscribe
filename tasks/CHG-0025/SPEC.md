# CHG-0025 · SPEC — Polish Failure Visibility & Error Classification

| 项 | 值 |
|---|---|
| status | **approved**（2026-11-30，owner 实测报障后立项） |
| prd_ref | `tasks/CHG-0025/PRD.md` |
| 影响面 | `internal/provider`（响应解析/错误分类）、`internal/polish`（空产出判定/输出预算）、`internal/runctl/polish.go`（配置缺失语义）、前端警告文案、文档 |
| 关联 ADR | ADR-004（不许静默降级）、ADR-005（LLM 抽象）、ADR-023（进度不得伪造） |
| 依赖 | CHG-0020（Polish Loop）、CHG-0021（可编辑提示词） |

## 1. 问题（实测证据）

2026-11-29 15:17 的真实 run（`dist/workdir/libraries/local-c83974bcd28f92b7/runs/20261129T071242Z.jsonl`）：

```
{"ev":"stage.start","stage":"polish"}
{"ev":"stage.warn","stage":"polish","code":"LLM_NETWORK",
 "note":"LLM_NETWORK: {\"error\":{\"code\":null,\"message\":\"WorkBuddy: WorkBuddy desktop keeps its sign-in encrypted ...\",\"type\":\"api_error\"}}"}
```

三个独立缺陷叠加，导致「润色看起来没运行 / 没有润色稿」：

1. **5xx 上游错误被归为 `LLM_NETWORK`**，`Retryable()` 为真 → 每块重试 2 次，单次 run 白等 166 秒；
   错误码把「网关上游 provider 认证失败」说成「网络故障」，误导排查方向。
2. **2xx 但正文为空时静默降级**。实测 `auto/deepseek-v4.1-flash` 返回
   `message.content=""`、`reasoning_content` 非空、`finish_reason="length"`；
   `chatOpenAI` 只读 `content`，把空字符串当成功，polish 全部块 `degraded`
   （`usage: prompt 2109 / completion 256`，产物与原文逐字相同）。
3. **全部块降级仍返回成功**：`okBlocks == 0 && firstErr == nil` 时写出 100% 原文的
   `polished.md`，用户无法区分「润色过」与「没润色」。

另：`buildPolisher` 在 `opts != nil && ModelID == ""` 时静默返回 `nil`，pipeline 只发
`stage.skip disabled by settings`，既不 warn 也不解释（违反 ADR-004）。

## 2. 设计

### 2.1 错误分类

```go
ErrUpstream    ErrKind = "LLM_UPSTREAM"      // 网关/上游 provider 报错（不可重试）
ErrEmptyOutput ErrKind = "LLM_EMPTY_OUTPUT"  // 2xx 但没有可用正文（可提额重试一次）
```

- HTTP 5xx + body 形如 `{"error":…}` → `LLM_UPSTREAM`，保留原话，**不重试**。
- HTTP 5xx + 无结构化错误 → `LLM_NETWORK`，仍可重试。
- HTTP 2xx + body 含 `error` 字段（部分网关把错误塞进 200）→ `LLM_UPSTREAM`。
- HTTP 2xx + `choices[0].message.content` 为空：
  - `finish_reason=length` 或 `reasoning_content` 非空 → `LLM_EMPTY_OUTPUT`（消息带证据）；
  - 其余空回复 → `LLM_EMPTY_OUTPUT`。
- 4xx 非法请求且非已知类别 → `LLM_BAD_FORMAT`（不可重试），不再冒充网络错误。

`Retryable()` 不含 `ErrUpstream` / `ErrEmptyOutput`；空产出由 polish 层**提额重试一次**。

### 2.2 输出预算

`outputBudget` 下限 256 → 1024；`caps.ReasoningSupport` 为真时再 ×2。
思考型模型的 reasoning 会吃掉 `max_tokens`，256 必然正文为空。

`callWithRetry`：命中 `LLM_EMPTY_OUTPUT` 时把 `MaxTokens` 翻倍（上限 4096 与
`caps.MaxOutputTokens` 的较大者），最多重试 1 次；仍空则返回错误。

### 2.3 无可用产出 = 失败

`polishAnchored` / `polishPlain` 在 `okBlocks == 0` 时一律返回 `ErrNoUsableOutput`：

- `okBlocks == 0 && firstErr != nil` → 返回 firstErr（原行为）；
- `okBlocks == 0 && firstErr == nil`（全部降级/全部空）→ 返回 `ErrNoUsableOutput`。

不写 `polished.md`，pipeline 记 `stage.warn`，下次运行重试。

### 2.4 配置缺失不再静默

`buildPolisher`：

```go
if opts == nil { return nil, "", "", nil }            // 用户没开润色
if opts.ModelID == "" { return nil, "", "", errors.New("polishing is enabled but no model is selected") }
```

`run.go` 已有的 `LLM_NOT_CONFIGURED` warn 分支因此生效。

## 3. 验收判据（能红）

| # | 判据 | 失败条件 |
|---|---|---|
| AC-01 | 2xx 且 content 空、reasoning 非空 → 返回 `LLM_EMPTY_OUTPUT`，消息含 finish_reason/reasoning 长度 | 返回空文本且无错误 |
| AC-02 | 5xx + `{"error":…}` → `LLM_UPSTREAM` 且 `Retryable()==false` | 归为 LLM_NETWORK；或重试 |
| AC-03 | 5xx + 空 body → `LLM_NETWORK` 且可重试 | 归为不可重试 |
| AC-04 | 200 + body `{"error":…}` → `LLM_UPSTREAM` | 当作成功空回复 |
| AC-05 | 空产出重试一次并提高 max_tokens；第二次有正文 → 成功，且第二次请求 MaxTokens > 第一次 | 不重试；或重试但参数不变 |
| AC-06 | 全部块降级/空 → `ErrNoUsableOutput`，不写 polished.md | 写出全原文文件并标成功 |
| AC-07 | `opts != nil && ModelID == ""` → 返回错误（run 记 LLM_NOT_CONFIGURED） | 静默 nil → stage.skip |
| AC-08 | 前端把 `LLM_UPSTREAM/LLM_EMPTY_OUTPUT/LLM_NOT_CONFIGURED` 显示为可执行中文 | 只显示裸 code |
| AC-09 | 新增单测覆盖 AC-01…07；Checkfix 全绿 | 无测试或测试失败 |
| AC-10 | CLI `run --polish` 能真正润色：provider/model 可显式给，缺省读设置页；缺模型时退出 2 并说明；`--no-polish` 强制关 | 传了 `--polish` 仍无请求；或缺模型静默跳过 |
| AC-11 | `/v1/models` 的 `context_window`/`max_output_tokens`/`reasoning` 落到 `providers.json`（`caps_source=probe`）；刷新后 1M 上下文的模型不再被写成 `131072/4096` | 刷新后 caps 仍全是保守默认 |
| AC-12 | 网关报「empty reply / whole output spent on reasoning / raise max_tokens」时归 `LLM_EMPTY_OUTPUT` 并提额重试；预算上限取端点声明值而非探测默认（reasoning 起 8192，ceiling `min(端点 max_output, 16384)`） | 归成 LLM_UPSTREAM；或 4096 封顶导致重试无效 |

## 4. 独占文件清单

```
internal/provider/{openai.go,provider_test.go}
internal/llmstore/{store.go,service.go,store_test.go}   仅端点 caps 解析与合并
internal/polish/{polish.go,polish_test.go}
internal/runctl/{polish.go,polish_test.go}
cmd/stemscribe/cli.go                   仅 run 的 polish 参数接线
frontend/app/components/NewTask.tsx     仅警告码映射
frontend/lib/i18n.ts                    仅新增 warn.* 键
docs/LLM-PROVIDERS.md                   仅错误码表
tasks/CHG-0025/**、tasks/README.md
```

不修改：`internal/engine/**`、`internal/registry/**`、`internal/pipeline/**`（契约语义由 polish 返回值承载）。

## 5. 风险与回滚

| 风险 | 缓解 |
|---|---|
| 新增错误码影响旧 UI | 未知 code 仍原样显示；新键在中英双语齐平后构建 |
| 空产出直接失败让用户少拿到文件 | 逐字稿仍在；失败信息给出可执行动作（换非推理模型/提高输出上限） |
| 提额重试放大成本 | 最多 1 次，上限 4096；仅在空产出时触发 |
| 回滚 | 删除两个新 ErrKind 常量并恢复 okBlocks 判定即可 |

## 6. 修订记录

| 日期 | 修订 | 原因 |
|---|---|---|
| 2026-11-30 | 初版 | owner E2E 实测：网关上游失败被误标为网络错误，且空产出静默写原文 |
