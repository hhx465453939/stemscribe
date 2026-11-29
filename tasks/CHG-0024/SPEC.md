# CHG-0024 · SPEC — 长音频转写不被上下文幻觉循环截断

| 项 | 值 |
|---|---|
| status | **closed**（2026-11-29；app E2E 70 段/末段 9:06；代码路径 264 段；Checkfix 绿） |
| prd_ref | `tasks/CHG-0024/PRD.md` |
| 影响面 | whisper 参数默认值、参数页生成表、pipeline 覆盖率告警、runctl/queue 事件、前端 warnings |
| 关联 ADR | ADR-023（进度/结果不得伪造）、ADR-004（不许静默降级）、ADR-016（参数唯一真相源） |
| 依赖 | CHG-0002/0014（转写与对齐）、CHG-0015（真实链路） |

## 1. 根因（实测）

```
audio/vocals16k.wav        547.53 s，全程 RMS 非静音
engine.log                 progress 100%，20 个 30s 编码窗，41.45 s
text/transcript.json       10 段，末段 59,980 ms
5:00 的 60s 片段单独转写   full/vocals/instrumental 均正常出中文
完整 547s + -mc 0          264 段，末段 545,800 ms
```

默认 `-mc -1`（携带上下文）在 ~60s 处进入重复幻觉循环；`pipeline.AlignRepair`
把重复循环整段折叠，只剩前 60s，**且没有告警**。

## 2. 修复设计

### 2.1 默认关闭上下文携带

- `WhisperParams` 新增 `MaxContext int`（`-mc`）。
- `Specs()` 新增参数：`Key:"max_context"`, `Flag:"-mc"`, `Def:0`, `Min:-1`, `Max:65536`。
  - `0` = 关闭携带（本项目默认，抗长音频循环）。
  - `-1` = 上游默认（高级用户可显式选回）。
- `Defaults()` 返回 `MaxContext: 0`。
- `Args()` **对 `max_context` 特殊处理**：`>=0` 时显式追加 `-mc N`（0 也要发，不能因为“等于默认”被省略）；`-1` 不追加。
- `ParamsFromMap`、`Validate`、`Snapshot` 同步。
- `frontend/lib/params.generated.json` 由 `go run ./cmd/genparams` 重新生成；参数页自动出现该项。

### 2.2 覆盖率告警（防静默半成品）

- pipeline 新增 `wavDurationMS(path)`：解析 PCM WAV 的 RIFF `fmt `/`data` chunk，返回时长；非 PCM/损坏返回 0。
- `Runner.Run` 在阶段循环结束后（覆盖 resume-skip 的情况）读取 transcript，比较最后 `EndMS` 与音频时长：
  - 音频时长 > 0 且 `last < duration*80/100` → `emit(Event{Kind:"stage.warn", Stage:"align", Code:"TRANSCRIPT_INCOMPLETE", Note:"last=...ms audio=...ms coverage=...%"})`。
  - **不返回错误**，不 MarkDone 额外阶段；run 仍可完成/导出。
- `runctl.Service.execute` 的事件快照补上 `Code: ev.Code`（此前只复制 Kind/Note，队列拿不到 code）。
- `queue.warningCodes` 保留该 code；前端 `NewTask` 的 warnings 映射新增 `TRANSCRIPT_INCOMPLETE` 的中英文文案（显示覆盖率原话）。

### 2.3 不在本 CHG

- 不改模型/分离；不引入 VAD 依赖。
- 不自动重跑整段（先保证默认参数正确 + 显性告警；若未来仍出现，再按告警排障）。

## 3. 验收判据（能红）

| # | 判据 | 失败条件 |
|---|---|---|
| AC-01 | 完整 547s 音频（同一 bundle）重跑后 transcript 末段 ≥ 8:30，段数 > 100 | 仍止于 ~60s |
| AC-02 | 默认参数包含显式 `-mc 0`；`-mc -1` 时不发 | 默认仍发 `-mc -1`/不发 |
| AC-03 | 参数页出现 `max_context`，默认 0；`params.generated.json` 与 `Specs()` 一致 | 页面缺项/生成表漂移 |
| AC-04 | 短转写（last < 80% duration）发 `TRANSCRIPT_INCOMPLETE`，note 含 last/audio/coverage；run 仍 done | 静默成功；或整集 failed |
| AC-05 | `wavDurationMS` 对 16k/44.1k PCM 正确；损坏文件返回 0 | 时长错/panic |
| AC-06 | 队列 warnings 能拿到 `TRANSCRIPT_INCOMPLETE`，界面中英显示 | 只有日志，UI 无提示 |
| AC-07 | `go build/vet/lint/test -race`、前端 build、contract/i18n/contrast 全绿 | 任一红 |

## 4. 独占文件清单

```
internal/engine/{params.go,params_test.go}
internal/pipeline/{pipeline.go,pipeline_test.go,coverage_test.go}
internal/webapi/{handler.go,params_test.go}
internal/runctl/{service.go,queue.go}
frontend/lib/params.generated.json
frontend/lib/params.i18n.ts
frontend/app/components/NewTask.tsx
frontend/lib/i18n.ts
docs/{PIPELINE,GAP-ANALYSIS}.md
tasks/CHG-0024/**、tasks/README.md
```

不修改：模型权重、registry、分离算法、UI 设计 token。

## 5. 风险与回滚

| 风险 | 缓解 |
|---|---|
| `-mc 0` 降低长文上下文连贯性 | 逐字稿优先覆盖；高级用户可改回 `-1`；告警仍保留 |
| 80% 阈值对“尾部长静音”误报 | 只 warning 不失败；文案给 last/audio/coverage，可判断 |
| 覆盖率解析失败 | 返回 0 时不告警，不阻塞 |
| 参数表新增项导致生成 JSON 漂移 | `cmd/genparams` 重新生成；`params_test` 守门 |
| 已发布 v0.1.0 不含修复 | 修复随下一版 release；本轮先让 owner 本地验收 |

## 6. 修订记录

| 日期 | 修订 | 原因 |
|---|---|---|
| 2026-11-29 | 初版 | owner 实测 9 分钟只出 60 秒，根因定位为 `-mc -1` 幻觉循环 + 静默折叠 |
