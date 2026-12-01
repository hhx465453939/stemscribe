# CHG-0025 · TRACEABILITY

## 1. 需求 ↔ AC ↔ 验证

| 需求 | AC | 验证方式 | 归属 |
|---|---|---|---|
| P0-1 | AC-01 | `go test ./internal/provider -run TestChatEmptyContent` | provider |
| P0-2 | AC-02 | `TestStatusErrorUpstream` | provider |
| P0-2 | AC-03 | `TestStatusErrorServerWithoutBody` | provider |
| P0-2 | AC-04 | `TestChatUpstreamErrorIn200` | provider |
| P0-4 | AC-05 | `TestEmptyOutputRetriesWithBiggerBudget` | polish |
| P0-3 | AC-06 | `TestAllBlocksEmptyFails` | polish |
| P0-5 | AC-07 | `TestBuildPolisherMissingModel` | runctl |
| P1-1 | AC-08 | 人工检查 zh/en 键；`pnpm --dir frontend build` | frontend |
| 全部 | AC-09 | Checkfix（go build/vet/test、pnpm lint/build） | 全仓 |

## 2. 实测证据

| 项 | 值 | 来源 |
|---|---|---|
| 真实 run 的 polish 事件 | `LLM_NETWORK` + WorkBuddy 上游错误原话 | `dist/workdir/libraries/local-c83974bcd28f92b7/runs/20261129T071242Z.jsonl` |
| 空正文证据 | `content=""`, `reasoning_content` 非空, `finish_reason="length"`, completion=256 | 对 `127.0.0.1:3425` 实测 |
| CLI 探针（修复前） | `1 blocks · 1 degraded`，usage 2109/256 | `stemscribe llm polish` |
| 推理模型复现（修复后） | `0 degraded`，completion 589，产出真实润色稿 | `llm polish -model auto/deepseek-v4.1-flash` |
| 上游余额不足（修复后） | `LLM_UPSTREAM`，6.8 s 结束（修复前 166 s 且报 LLM_NETWORK） | `llm polish -model auto/deepseek-v3.2` |
| CLI 端到端（修复后） | `→ polish ✓ polish`，`text/polished.md` + `provenance.engines.polish` | `stemscribe run --engine synthetic --polish ...` |
| **owner 实际模型**（修复前） | `opencode-go/deepseek-v4.1-flash` @256：`content=""`、`reasoning_content` 非空、`finish_reason=length` | 直连网关实测 |
| **owner 实际模型**（修复后） | 同一模型：`0 degraded`、completion 585、产出真实编审稿（标题/摘要/正文/要点） | `llm polish -model opencode-go/deepseek-v4.1-flash` |
| 归因更正 | WorkBuddy 5xx 属另一次上游错误样本；owner 模型的问题是 reasoning 吃光输出预算，非余额不足 | 2026-11-30 复核 |
| caps 解析（修复后） | `opencode-go/deepseek-v4.1-flash`：`ctx=1000000 out=384000 reasoning=true source=probe`（修复前 `131072/4096`） | `/v1/models` + `llm models -refresh` |
| 真实逐字稿自检（修复前） | `1 blocks · 25 degraded`，`completion=16384`（顶满 16k，尾部锚点被截断） | `dist/polish-selftest.ps1` |
| 真实逐字稿自检（修复后） | `1 blocks · 0 degraded`，`completion=9853`，`RESULT: OK` | `dist/polish-selftest.ps1` |

## 3. 缺口 / TBD

| 项 | 说明 |
|---|---|
| 不同网关的 2xx-error 形状 | 已覆盖 `{"error":{...}}`；其它形状按 BAD_FORMAT/空产出处理，后续实测再补 |
| 思考模型的推荐 max_tokens | 当前 1024 下限 + 一次翻倍；真实最佳值待多模型实测 |
