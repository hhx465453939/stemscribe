# CHG-0024 · TRACEABILITY — 长音频截断 → 参数修复 → 覆盖率告警

| AC | 实现 | 验证 | 证据 |
|---|---|---|---|
| AC-01 | `Defaults().MaxContext=0`，`Args()` 显式 `-mc 0` | 同一 547s bundle 重跑；末段/段数 | `app-e2e.log`：70 段/546,260ms；`full-547.log`：264 段/546,260ms |
| AC-02 | `params.go` spec + `Args` 特殊处理 | `TestArgsMaxContext`（0 发，-1 不发） | 单测 |
| AC-03 | `cmd/genparams` 重新生成 `params.generated.json`；参数页自动渲染 | `go test ./internal/engine/`；`pnpm build` | JSON diff |
| AC-04 | `pipeline` 覆盖率检查 + `TRANSCRIPT_INCOMPLETE` | `TestCoverageWarnsShortTranscript` | 单测 + 真实 60s 对照 |
| AC-05 | `wavDurationMS` 解析 RIFF chunks | `TestWAVDuration`（16k/44.1k/损坏） | 单测 |
| AC-06 | `Service.execute` 复制 Code；`warningCodes`；i18n | 队列 snapshot + 前端 typecheck | API/UI 证据 |
| AC-07 | 全量 Checkfix | 命令输出 | CHG.md |

## 链路完整性

- 入口：参数页 `max_context` / `Defaults()` / CLI `--max-context`（如已暴露）。
- 出口：whisper args 含 `-mc 0`；transcript 覆盖全程；不足时事件/队列/UI 告警。
- 审计：engine.log 100% + transcript 末段；`TRANSCRIPT_INCOMPLETE` note。

## 实测数据

| 项 | 值 |
|---|---|
| 问题 bundle 音频 | 547.53 s |
| 修复前 transcript | 10 段 / 末段 59,980 ms |
| `-mc 0` 手动完整跑 | 264 段 / 末段 545,800 ms |
| 修复后默认 | **264 段 / 末段 546,260 ms（9:06）**；args `[-l zh -mc 0 -ml 30 -sow -oj]` | 代码路径 E2E，`tmp/evidence/chg0024/full-547.log` |
| 覆盖率阈值 | 80%（低于则 warning） |

## 未覆盖

- 若未来仍出现非 context 型幻觉循环，需按 `TRANSCRIPT_INCOMPLETE` 告警继续排障；本 CHG 不做自动整段重跑。
- VAD 模型未默认安装；本修复不依赖 VAD。
