# CHG-0021 · CHG Log

## 变更摘要

owner 实测 CHG-0020 全链已通，但润色效果不足；要求设置页可编辑润色提示词，
默认使用其提供的《资深转录文稿编审与润色师》模板。本 CHG 增加：
提示词 textarea（默认/自定义/恢复默认）、模板 embed、锚点硬契约、预算扣除 prompt token、
任务第 4 阶段与工作台共用同一提示词、prompt_id/hash 进产物。

## 状态流

| 时间 | 状态 | 动作 | 执行者 |
|---|---|---|---|
| 2026-11-29 | approved | owner 会话指令立项（PRD §1） | agent |
| 2026-11-29 | in_progress | 契约三件套 + 模板 embed + 后端接线 + 设置页文本框 | agent |
| 2026-11-29 | in_progress | 单测/设置 API/E2E/截图/文档/Checkfix | agent |
| 2026-11-29 | closed | 默认模板 3639 runes / 1768 tokens；mock E2E `SYSTEM_OK`+`CONTRACT_OK`，meta `prompt_id=custom`；Checkfix 全绿 | agent |

## 设计决定

1. **模板逐字 embed**：owner 的模板含反引号，不能塞进 Go raw string；用 `//go:embed default_prompt.md`，不改写。
2. **锚点契约优先于模板的 OutputFormat**：长模板要求摘要/要点，若不追加硬契约，模型会把整篇写成报告、
   丢光 `[HH:MM:SS]`，导致每块降级。因此 anchored 模式在用户模板后追加 5 条硬约束，优先级最高。
3. **默认与自定义同一条路径**：`settings.LLM.PolishPrompt` 空 = 内置默认；非空 = 自定义。
   API 同时返回生效文本与默认全文，前端不写死模板，避免两处漂移。
4. **预算必须扣 system prompt**：模板约 2–3k tokens；不扣会让小上下文端点每块都超限。
5. **只改 polish 阶段身份**：提示词进 `stageParams["polish"]`，换提示词只重跑润色，不重跑转写。

## 改动文件

| 文件 | 改动 |
|---|---|
| `internal/polish/default_prompt.md` | 新增：owner 模板原文 |
| `internal/polish/prompt.go` | 新增：embed、PromptIDFor、PromptHash、systemPrompt、两份契约 |
| `internal/polish/polish.go` | `Request.CustomPrompt`；预算扣 prompt；PromptID/Hash 用自定义 |
| `internal/polish/prompt_test.go` | 新增：模板逐字、hash、预算、system 透传 |
| `internal/config/config.go` | `LLM.PolishPrompt` |
| `internal/runctl/{polish.go,run.go}` | 读取设置、传 CustomPrompt、哈希 |
| `internal/llmctl/service.go` | 读取设置、传 CustomPrompt、PromptID |
| `internal/webapi/handler.go` | settings 三个 prompt 字段 |
| `internal/webapi/llm_test.go` | 设置往返测试 |
| `frontend/app/settings/page.tsx` | 提示词 textarea + 保存/恢复默认 |
| `frontend/lib/{api,i18n}.ts` | 类型/函数/文案 |
| `frontend/app/globals.css` | textarea 高度/滚动 |
| `docs/{LLM-PROVIDERS,UI-DESIGN,PIPELINE}.md`、`README*.md` | 同步 |
| `tasks/README.md` | 登记 CHG-0021 |

## 验证

- `go build ./...`、`go vet ./...`、`golangci-lint run ./...`（0 issue）
- `go test ./... -race`
- `pnpm --dir frontend typecheck/lint/build`
- `scripts/verify-contract.sh`、`i18n-check.sh`、`redact-scan.sh`、`secrets-scan.ps1`、`contrast.py`
- 默认模板：3639 runes / 9081 bytes / 1768 tokens（`go run` 实测）
- 设置 API 往返：默认 3639 字符 → PUT 自定义 → `custom=true` → PUT 空 → 回到默认
- mock 网关 E2E：`SYSTEM_OK` + `CONTRACT_OK`；meta `prompt_id=custom`、`prompt_hash=c895a0fd8514`、`degraded=0`
- 截图：`tmp/evidence/chg0021/settings-prompt-{light,dark}.png`，已复制到 `docs/images/app-llm-prompt-*.png`

## 遗留

- 真实润色质量需 owner 用新模板重跑同一集后主观确认；耗时/质量指标不伪造。
- 不做多模板管理/对比视图。
- commit/push 仍按授权门，待 owner 明确。
