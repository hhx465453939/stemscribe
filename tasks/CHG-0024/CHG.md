# CHG-0024 · CHG Log

## 变更摘要

修复「9 分钟视频只转出前 60 秒」：默认关闭 whisper 上下文携带（`-mc 0`），
并在 align 后做覆盖率检查，不足 80% 发 `TRANSCRIPT_INCOMPLETE` 告警（不静默、不失败整集）。
根因由三段实测锁定：engine.log 100% + 5:00 片段正常 + 完整 `-mc 0` 覆盖到 545.8s。

## 状态流

| 时间 | 状态 | 动作 | 执行者 |
|---|---|---|---|
| 2026-11-29 | approved | owner 实测反馈，要求根治 | agent |
| 2026-11-29 | in_progress | 根因定位（-mc 幻觉循环）、参数修复、覆盖率告警、测试 | agent |
| 2026-11-29 | in_progress | 代码路径 E2E：`-mc 0`、264 段、末段 9:06；全量 Checkfix 绿；等 owner 复测后关闭 | agent |
| 2026-11-29 | closed | owner app E2E：`local-c83974bcd28f92b7` 70 段、末段 546,260ms（9:06）、status done、无 `TRANSCRIPT_INCOMPLETE`；Checkfix 全绿 | agent |

## 设计决定

1. **默认 `max_context=0`**：长讲座的覆盖优先于上下文连贯；`-1` 仍可显式选回。
2. **`0` 必须显式发送**：`Args()` 不能按“等于默认”省略 `-mc 0`，否则上游退回 `-1`。
3. **覆盖率告警是安全网**：即使未来出现别的循环，也绝不静默交付半截逐字稿。
4. **告警不失败**：逐字稿/字幕仍导出；用户看到 last/audio/coverage 自行判断。
5. **事件 Code 必须进快照**：原 `Service.execute` 丢 Code，队列 warnings 看不到任何非 `MODEL_SUBSTITUTED` 的机器码。

## 改动文件

| 文件 | 改动 |
|---|---|
| `internal/engine/params.go` | `MaxContext` 字段/spec/defaults/Args/ParamsFromMap/Validate/Snapshot |
| `internal/engine/params_test.go` | `-mc 0` / `-1` 行为测试 |
| `internal/pipeline/pipeline.go` | `wavDurationMS` + 覆盖率告警 |
| `internal/pipeline/pipeline_test.go` | WAV 时长 + 短转写告警测试 |
| `internal/runctl/service.go` | 事件快照复制 `Code` |
| `internal/runctl/queue.go` | 确认 `TRANSCRIPT_INCOMPLETE` 进入 warnings |
| `frontend/lib/params.generated.json` | 重新生成 |
| `frontend/app/components/NewTask.tsx` | 显示 `TRANSCRIPT_INCOMPLETE` 文案 |
| `frontend/lib/i18n.ts` | 中英文案 |
| `docs/{PIPELINE,GAP-ANALYSIS}.md` | 记录修复 |
| `tasks/CHG-0024/**`、`tasks/README.md` | 契约与登记 |

## 验证

- 同一 547s bundle 重跑，末段 ≥ 8:30。
- `go build/vet/lint/test -race`、前端 build、contract/i18n/contrast。
- 人为短转写触发 `TRANSCRIPT_INCOMPLETE`，run 仍 done，UI 可见。
- 已实测：代码路径 `engine.Whisper` + `Defaults()` 对 547s 音频输出 264 段、末段 546,260ms，args 含 `-mc 0`。

## 遗留

- 自动整段重跑/换参数重试不在本 CHG；先靠默认参数 + 显性告警。
- v0.1.0 release 不含该修复；修复随下一版。
