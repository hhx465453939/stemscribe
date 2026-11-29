# CHG-0020 · CHG Log

## 变更摘要

owner 要求把 LLM 润色做成完整闭环：Provider 填写 → 验证连接 → 刷新模型 → 搜索 → 勾选 →
新建任务最后一步可选润色 → 独立润色工作台（上传/暂存/运行/输出目录/打开结果）→
全站排版优化 + 截图 + README 更新。**全部在一个 CHG 内交付，不允许拆分或半成品。**

## 状态流

| 时间 | 状态 | 动作 | 执行者 |
|---|---|---|---|
| 2026-11-27 | in_progress | owner 会话指令直接立项（原话见 PRD §1）；契约三件套 + 本日志建立 | agent |
| 2026-11-27 | in_progress | `internal/llmstore`：provider 持久化、DPAPI 密钥、刷新合并、勾选 | agent |
| 2026-11-27 | in_progress | `internal/polish`：内置提示词、锚点守恒、分块、降级、错误分类 | agent |
| 2026-11-27 | in_progress | `internal/llmctl`：串行润色工作台（进度/取消/产物/meta） | agent |
| 2026-11-27 | in_progress | pipeline/runctl/config/webapi 接线：polish 阶段非致命、阶段哈希、进度 | agent |
| 2026-11-27 | in_progress | CLI `llm test|models|polish` | agent |
| 2026-11-27 | in_progress | 前端：设置页重做、`/polish` 工作台、新建任务阶段 4、全站排版 | agent |
| 2026-11-27 | in_progress | E2E + Checkfix + 双主题/中英截图 + 文档 | agent |
| 2026-11-29 | in_progress | `internal/{llmstore,polish,llmctl}` + pipeline/runctl/config/webapi 接线 + CLI 完成；mock 网关全链 E2E 通过 | agent |
| 2026-11-29 | in_progress | 前端设置页/润色工作台/新建任务第 4 阶段完成；DOM 实测修正来源徽标与阶段顺序，截图入库 | agent |
| 2026-11-29 | closed | Checkfix 全绿（build / vet / golangci-lint 0 issue / race tests / frontend lint+build / contract / i18n / redact / secrets / contrast）；真实网关数值 TBD | agent |

## 设计决定

1. **勾选集就是工作流白名单**：provider 刷新可能返回几十个模型，工作流下拉不能全列；
   用户勾选哪些，哪些才进下拉。未勾选/已下架的当前配置保留占位并禁止开始，不静默替换。
2. **润色是增值层，不是阶段依赖**：`StagePolish` 失败只发 `stage.warn`、不 MarkDone、
   不返回错误；下次运行自动重试。这条直接落地 `AGENTS.md` 铁律 4。
3. **锚点守恒优先于「润色得好」**：丢锚点的块回退原文并计数，产物顶部写明 degraded 数；
   模型再聪明也不能让逐字稿失去时间溯源。
4. **provider/model/prompt 进 polish 哈希**：换模型只重跑润色，不重跑分离与转写。
5. **工作台与工作流共用一套 provider 配置与勾选集**，但工作台是独立任务服务（llmctl），
   不占用 GPU 队列，也不触碰 bundle。
6. **密钥不回显**：API 只给 `has_secret`；页面用「已保存，输入可替换」表达。
7. **前端重排只改结构与 token**：不新增色相/圆角/阴影；延续瑞士网格 + 单一光源。

## 改动文件

| 文件 | 改动 |
|---|---|
| `internal/llmstore/**` | 新增：provider 配置、DPAPI 密钥、刷新合并、勾选、连接测试 |
| `internal/polish/**` | 新增：提示词、分块、锚点校验、降级、Markdown 产物 |
| `internal/llmctl/**` | 新增：润色工作台任务服务（解析/运行/进度/取消/产物 meta） |
| `internal/provider/provider.go` | 新增 `Result`/错误辅助（不改变既有语义） |
| `internal/pipeline/pipeline.go` | `Polisher` 接口；polish 阶段接线；失败非致命 |
| `internal/runctl/{run,service,queue}.go` | `Options.Polish*`；polish 哈希；`TotalStages` 计入 polish；meta engines.polish |
| `internal/store/bundle.go` | `EngineInfo.PromptID/PromptHash` |
| `internal/config/config.go` | `StagePrefs.PolishProvider/PolishModel/PolishPrompt`；`LLMPrefs.OutputDir` |
| `internal/webapi/handler.go` | 新增 `/api/llm/*`；`/api/queue` 接收 polish 字段；`/api/settings` 读写 polish 偏好 |
| `cmd/stemscribe/{cli,main}.go` | `llm` 子命令 |
| `cmd/stemscribe-gui/main_gui.go` | `PickTextFiles`、`OpenContainingFolder` |
| `frontend/app/settings/page.tsx` | 重做：端点列表 + 详情 + 验证/刷新/搜索/勾选 |
| `frontend/app/polish/page.tsx` | 新增润色工作台 |
| `frontend/app/components/NewTask.tsx` | 新增阶段 4（润色开关/provider/model） |
| `frontend/app/components/Sidebar.tsx` | 新增「润色工作台」入口 |
| `frontend/app/globals.css` | 新增布局/表单/列表/状态组件；窄屏规则 |
| `frontend/lib/{api,i18n}.ts` | LLM 类型与 API；全部新文案 zh/en |
| `docs/{LLM-PROVIDERS,PIPELINE,UI-DESIGN}.md`、`README*.md` | 同步实现与截图 |
| `internal/fsutil/dir.go` | 新增：可写目录校验（runctl 与 llmctl 共用） |
| `internal/llmstore/store_test.go` | 新增：持久化/密钥/合并/刷新/手动模型 |
| `internal/polish/polish_test.go` | 新增：锚点守恒/降级/分块/全失败 |
| `internal/llmctl/llmctl_test.go` | 新增：SRT/VTT/JSON 解析 + mock 网关端到端 |
| `internal/pipeline/polish_test.go` | 新增：polish 成功/失败非致命/关闭 |
| `internal/runctl/polish_test.go` | 新增：阶段哈希与分母 |
| `internal/webapi/llm_test.go` | 新增：队列润色校验、空 provider、URL 校验、未知任务 |
| `docs/images/app-llm-*.png`、`app-main-*.png` | 截图证据/首页更新 |
| `cmd/genparams/main.go`、`internal/engine/proc_windows_test.go`、`internal/runctl/separator_install_test.go`、`cmd/stemscribe/cli.go` | 仅清理**改动前就存在**的 lint 债务（errcheck/staticcheck/unused），无行为变化 |

## 验证

### 自动化

```
go build ./...                          OK
go vet ./...                            OK
golangci-lint run ./...                 0 issues
go test ./... -race                    all packages ok
pnpm --dir frontend lint               No ESLint warnings or errors
pnpm --dir frontend build              ok (out/ 生成 9 个静态页，含 /polish)
bash scripts/verify-contract.sh        contract check passed
bash scripts/i18n-check.sh             parity ok / no hardcoded CJK
bash scripts/redact-scan.sh            passed (0 hits)
powershell scripts/secrets-scan.ps1    passed (0 hits)
python scripts/contrast.py             all pairs >= 4.5:1
```

### 真实链路（mock OpenAI 网关）

`tmp/evidence/chg0020/e2e-cli.log`：

```
llm add    → key=false / 不落明文
llm test   → OK · 3 ms · 2 models
llm models → refreshed 2; [x] mock-1, [ ] mock-2
llm polish → done · 1 block · 0 degraded · 2 ms
产物       → polished-sample-*.md（3 个锚点齐全）
             polished-sample-*.meta.json（provider/model/prompt_hash/usage/degraded）
```

### 界面（真实 shell + Chrome headless）

- `tmp/evidence/chg0020/settings-dom.html`：来源徽标实测 `内置库 / 手动覆盖 / 探测` 各就位。
- `tmp/evidence/chg0020/home-dom.html`：区块顺序 `01 → 02 → 03 → 04`；`启用润色 / 本机网关 / 润色模型 / qwen2.5-14b-instruct` 均在 DOM 中。
- 截图：`settings-{light,dark}-zh`、`settings-light-en`、`polish-{light,dark}-zh`、`home-light-zh`、`home-dark-zh`、`home-dark-en`；已复制到 `docs/images/`。

### 未覆盖

真实网关模型数/刷新耗时/单集润色耗时需 owner 填 URL/Key 后回填 `TRACEABILITY.md` §3；本机未跑真实 GPU 队列的 polish 阶段（见 TRACEABILITY §4）。

## 遗留

- 真实网关的实测耗时/模型数需 owner 填入 URL/Key 后回填 `TRACEABILITY.md` §3（本会话无明文密钥）。
- 自定义提示词编辑、Anthropic 模型列表、多 provider 故障转移不在本 CHG 范围。
- commit 与 push 分开：本轮完成开发与本地验证，push 待 owner 明确授权。
