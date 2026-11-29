# CHG-0020 · TRACEABILITY — 判据 → 实现 → 测试 → 证据

| AC | 实现 | 测试 / 实测 | 证据 |
|---|---|---|---|
| AC-01 | `internal/llmstore/store.go`：`Open/Upsert/Delete/List/Get`；`View.HasSecret`；密钥无 JSON 字段 | `store_test.go`：`TestProviderRoundTrip`、`TestSaveKeepsModelsAndSecret` | `go test ./internal/llmstore/`；`settings-dom.html` 只出现 `has_secret` 语义 |
| AC-02 | `internal/llmstore/secret.go`：`vault.Protect/Unprotect` → `config/secrets.bin` | `TestProviderRoundTrip` 断言 `providers.json` 与 `secrets.bin` 均无明文；非 Windows 明确 `ErrUnsupported` | `scripts/secrets-scan.ps1` 0 命中；`e2e-cli.log` 显示 `key=false` |
| AC-03 | `llmstore.Service.Test` → `provider.ListModels`；`TestResult` | `TestAuthFailureFlat`；mock 网关实测 | `e2e-cli.log`：`OK · 3 ms · 2 models`；401 单测 |
| AC-04 | `MergeModels`：保留 params/caps/source/selected；新增保守默认；消失标 `stale` | `TestMergeModelsRules`、`TestRefreshKeepsCaps` | `e2e-cli.log`：refresh 后 `[x] mock-1`、`[ ] mock-2` |
| AC-05 | 设置页搜索框（id/display，大小写不敏感，命中数在标题） | DOM dump 实测 | `settings-dom.html`；`settings-light-zh.png` |
| AC-06 | `selected` 持久化；全选/清空/只选搜索结果；下拉只列 `selected && !stale` | `TestSaveKeepsModelsAndSecret`；DOM 实测 | `settings-dom.html`；`home-dom.html` 的 provider/model 下拉 |
| AC-07 | `NewTask.tsx` 04 区块：开关 + provider + 模型；`/api/queue` 收 `polish*` | `webapi/llm_test.go`：`TestQueueRejectsPolishWithoutModel`；DOM 实测 | `home-dom.html` 含 `启用润色`、`润色模型`、`本机网关`；`home-light-zh.png` |
| AC-08 | `runctl.polishHash(provider,model,prompt,promptHash)` → `stageParams["polish"]` | `runctl/polish_test.go`：`TestPolishHash`、`TestTotalStagesCountsPolish` | `go test ./internal/runctl/` |
| AC-09 | pipeline polish 失败 → `stage.warn` + 不 MarkDone + 不返回错误 | `pipeline/polish_test.go`：`TestPolishErrorDoesNotFailRun` | `go test ./internal/pipeline/` |
| AC-10 | 按锚点合并；缺失回退原文；自造锚点丢弃 | `polish_test.go`：`TestAnchorsPreserved`、`TestLostAnchorFallsBack`、`TestInventedAnchorDropped` | `e2e-cli.log` 的 md 三个锚点齐全、`degraded 0` |
| AC-11 | `BlockBudget = context*0.4`，`provider.SplitByAnchors` | `TestChunkingSplitsLongInput`、`TestBlockBudget` | 单测：12 段长文 → ≥2 块，进度=请求数 |
| AC-12 | `/polish`：上传/拖入/粘贴、暂存、移除/清空、目录选择/打开、运行/停止、预览 | `llmctl_test.go`：`TestWorkspaceEndToEnd`；DOM/截图 | `polish-light-zh.png`、`polish-dark-zh.png` |
| AC-13 | `polished-*.md` + `.meta.json`；文件名去非法字符；重复不覆盖 | `TestWorkspaceEndToEnd`、`TestSlugify` | `tmp/evidence/chg0020` 下 `e2e-cli.log` 的 md/meta 原文 |
| AC-14 | `STAGE_KEYS.polish`；队列阶段显示；错误码进 warnings | 类型检查 + DOM 实测（未跑真实 GPU 队列，见 §4） | `home-dom.html`；`frontend/lib/api.ts` |
| AC-15 | zh `as const` + en `Record<Key,string>`；`.split/.form-grid` 900px 堆叠 | `pnpm typecheck`、`pnpm lint`、`pnpm build` | 四组合截图（明/暗 × 中/英） |
| AC-16 | 新增 `.page-head/.block/.block-label/.form-grid/.field/.toolbar/.check-*/.split/.preview/.notice`，只用 token | DOM + 截图人工核对；`scripts/contrast.py` 不降级 | `docs/UI-DESIGN.md` §16 + 截图 |
| AC-17 | `cmd/stemscribe/llm.go`：`add/list/remove/test/models/polish` | 真实 CLI 对 mock 网关全链实跑 | `e2e-cli.log`（add→test→refresh+select→polish） |
| AC-18 | README/README.zh-CN/LLM-PROVIDERS/PIPELINE/UI-DESIGN/TRACEABILITY 更新 | `scripts/verify-contract.sh` | 文档 diff + `docs/images/app-llm-*.png` |

## 链路完整性（入口/出口）

- 入口：
  - UI：`/settings`（配置/验证/刷新/搜索/勾选）、`/polish`（上传/运行）、`/`（04 润色）。
  - API：`/api/llm/providers*`、`/api/llm/polish*`、`/api/queue` 的 `polish*` 字段。
  - CLI：`stemscribe llm add|list|remove|test|models|polish`。
- 出口：
  - `config/providers.json` + DPAPI `config/secrets.bin`。
  - bundle：`text/polished.md`、`meta.json.provenance.engines.polish`。
  - 工作台：`polished-*.md` + `polished-*.meta.json`。
  - 事件：polish `stage.end` / `stage.warn`（`LLM_*`）。

## 3. 实测数据登记

| 项 | 值 | 说明 |
|---|---|---|
| mock 网关验证耗时 | 3 ms | `e2e-cli.log`，本机回环 |
| mock 网关模型数 | 2 | 同上 |
| mock 单块润色耗时 | 2 ms | 同上；不计真实模型 |
| 真实网关模型数 / 刷新耗时 / 单集润色耗时 | **TBD** | 需 owner 填入真实 URL/Key 后跑 `stemscribe llm test` / `models -refresh` 回填 |
| 分块预算 | `context_window × 0.4`（最小 512，最大 `max_output×2`） | 实现常量，非实测 |

> 未实测项一律 TBD；mock 数值只证明链路通，不代表真实网关性能。

## 4. 未覆盖 / 已知限制

1. Anthropic 无公开模型列表：`refresh` 返回明确错误，模型需手动添加。
2. 自定义提示词编辑器不在本版；内置 `clean-transcript@1`，`prompt_id/hash` 已进产物。
3. 工作台纯文本模式不产生时间戳；只有 SRT/VTT/JSON 走锚点守恒。
4. **真实 GPU 队列的 polish 阶段**未在本机跑通（缺少已安装的 whisper/separator 权重组合与真实网关）；已用 pipeline 单测 + 工作台 E2E 覆盖同一 `internal/polish` 与 `stage.warn` 路径，风险登记在此。
5. 前端无组件级单测（项目无 React 测试栈），以类型检查 + DOM dump + 截图为准。
