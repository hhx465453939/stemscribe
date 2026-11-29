# CHG-0021 · TRACEABILITY — 判据 → 实现 → 测试 → 证据

| AC | 实现 | 测试 / 实测 | 证据 |
|---|---|---|---|
| AC-01 | `frontend/app/settings/page.tsx` 提示词区块；`getSettings` 预填 `polish_prompt_text`；`saveSettings({polish_prompt_text})` | `TestSettingsPromptRoundTrip`；截图 | `settings-prompt-light/dark.png` |
| AC-02 | 「恢复默认」发送空串；后端把空视为默认；`polish_prompt_custom` 回 false | `TestSettingsPromptRoundTrip` | 同上 |
| AC-03 | `internal/polish/default_prompt.md` + `//go:embed`；`DefaultPromptText` | `TestDefaultPromptIsOwnerTemplate`（首行/关键节/长度） | 3639 runes，含 `## Initialization` |
| AC-04 | `runctl.buildPolisher(..., settings.LLM.PolishPrompt)`；`llmctl.Start` 读同一设置 | `TestWorkspaceUsesSavedPrompt`；CLI E2E | `e2e-prompt.log`：`SYSTEM_OK`/`CONTRACT_OK` |
| AC-05 | `anchorContract` 追加到 anchored system；`mergeChunk` 沿用锚点校验 | `TestAnchorsPreserved`、`TestLostAnchorFallsBack`、`TestInventedAnchorDropped` | 单测 + E2E `degraded=0` |
| AC-06 | `PromptIDFor/PromptHash`；`polishHash(...)`；meta 写 prompt_id/hash | `TestPromptHashChanges`、`TestPolishHash`、E2E meta | meta：`prompt_id=custom`、`prompt_hash=c895a0fd8514` |
| AC-07 | `polishAnchored/Plain` 从 `BlockBudget` 扣 `EstimateTokens(system)`，最小 512 | `TestBudgetSubtractsPrompt` | 1768 tokens 已扣 |
| AC-08 | plain 模式只追加 plain 契约；不加锚点 | `TestPlainModeHasNoAnchors` | 单测 |
| AC-09 | zh/en 齐平；`.prompt-editor` 限高滚动；900px 堆叠 | `pnpm typecheck/lint/build`；i18n-check；截图 | `app-llm-prompt-*.png` |
| AC-10 | 单测 + 设置 API + mock E2E + Checkfix | 见 CHG.md 验证段 | `tmp/evidence/chg0021/` |

## 链路完整性（入口/出口）

- 入口：设置页 textarea → `PUT /api/settings` → `settings.LLM.PolishPrompt`；
  任务第 4 阶段与 `/polish` 工作台都读同一字段。
- 出口：`prompt_id`（`custom`/`clean-transcript`）、`prompt_hash` 进 polish 阶段哈希与
  `meta.json` / `polished-*.meta.json`；产物文本与降级计数照旧。
- 失败隔离：提示词再长/再怪，polish 失败仍只 `stage.warn`，不影响逐字稿。

## 实测数据登记

| 项 | 值 | 说明 |
|---|---|---|
| 默认模板长度 | **3639 runes / 9081 bytes** | `internal/polish/default_prompt.md` 实测 |
| 默认模板估算 tokens | **1768** | `provider.EstimateTokens` 实测 |
| mock 网关 | 自定义提示词 + 锚点契约均到达；`degraded=0` | `tmp/evidence/chg0021/e2e-prompt.log` |
| 真实润色效果 | **TBD** | 需 owner 用新模板重跑那集紫微斗数后主观确认 |

## 未覆盖 / 已知限制

1. 提示词只支持“默认 + 当前自定义”一套，不做多模板切换。
2. 模板里的 OutputFormat 要求摘要/要点，锚点模式只保证**锚点正文**；非锚点区块由模型自行输出，客户端不校验其事实性。
3. 真实效果需 owner 用新模板重跑同一集后回填；本轮不伪造质量指标。
