# CHG-0025 · 状态流转

| 时间 | 状态 | 证据 / 说明 |
|---|---|---|
| 2026-11-30 | approved | owner 报障；真实 run log 定位到三个缺陷（见 SPEC §1） |
| 2026-11-30 | in_progress | 修 provider 解析/分类、polish 空产出、runctl 配置缺失语义 |
| 2026-11-30 | approved（扩契约） | 实测发现 CLI `run` 丢弃 polish 参数与 402 误归 BAD_FORMAT；补 AC-10 与 cli.go 独占 |
| 2026-11-30 | closed | AC-01…10 证据：`go test ./... -race` 绿；`pnpm lint && build` 绿；真实网关复现三条（推理模型提额成功 / 402 → LLM_UPSTREAM 6.8s / CLI `run --polish` 产出 polished.md + provenance） |
| 2026-12-01 | reopened → closed | owner 界面复现 `LLM_UPSTREAM`：`/v1/models` 的 `context_window=1000000 / max_output_tokens=384000 / reasoning=true` 未被解析，存量模型 caps 全为 `131072/4096`；且 ceiling 16k 被 reasoning 顶满截断。补 AC-11/12，刷新 caps、ceiling 64k、reasoning 块 8000；`dist/polish-selftest.ps1` 真实逐字稿 `0 degraded / RESULT: OK` |
