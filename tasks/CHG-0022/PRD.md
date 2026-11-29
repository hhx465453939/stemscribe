# CHG-0022 · PRD — 发布前脱敏、历史清理与重建 v0.1.0

## 1. 问题（owner 原话，2026-11-29）

> 还需要你再提交 push 前核查一下，文档，task，代码，存在敏感用户信息，硬编码路径之类的，脱敏掉，
> 远程仓库，如果有已经上传的，务必清理到，旧的 release 都可以不要了，把包含敏感信息的版本 commit 清理掉，
> 然后用这一版脱敏内容 commit push 上去，发 release，弄干净，版本号顺延即可。

### 1.1 实测命中（不是推测）

当前工作树与历史里存在：

| 类别 | 例子 | 位置 |
|---|---|---|
| 本机仓库路径 | `<dev>\stemscribe\dist\workdir\...` | `app-progress.png`（历史截图） |
| 本机媒体路径 | `<media>\战锤40k...`、`...\紫微斗数...` | `docs/GAP-ANALYSIS.md`、`tasks/CHG-0014/0019/0021` |
| 本机工具路径 | `<UVR_DIR>`、`<WHISPER_DESKTOP_DIR>`、`<CONDA_DIR>` | `docs/UPSTREAM-RESEARCH.md`、`RESOURCE-SCHEDULER.md`、`tasks/CHG-0001/0008` |
| 用户目录 | `C:\Users\<实际用户名>\AGENTS.md` | `tasks/README.md` |
| 硬编码素材根 | `<media>/*40k*` | `scripts/verify-lines.py` |
| 测试硬编码目录 | `<workdir>` | `internal/config/config_test.go` |

历史分布：85 个 commit；`<media>` 出现在 2 个 commit，`C:\Users` 3 个，`<dev>` 2 个；旧截图多次提交，无法只靠文本替换清理。

## 2. 用户与目标

| 角色 | 期望 |
|---|---|
| owner | 远程仓库不再含本机路径/用户名；历史 commit 也清掉；旧 release 可弃 |
| 新用户 | clone 下来能直接构建，文档不依赖任何本机盘符 |
| 审计者 | 脱敏可复核：`redact-scan` / `secrets-scan` / `git log -S` 全 0 |

## 3. 需求

### P0

1. **当前树脱敏**：文档/task/代码/测试中的真实路径、用户名、本机工具路径替换为稳定占位符；不破坏可读性。
2. **代码去硬编码**：`scripts/verify-lines.py` 改为命令行参数或环境变量指定素材目录，缺参时明确报错；`config_test.go` 用临时目录，不假设 `D:\`。
3. **历史重写**：对全部 85 个 commit 做文本替换；**从历史移除所有旧截图**（旧图含真实仓库路径，无法逐张安全审计），只保留本轮生成的脱敏截图。
4. **当前截图**：保留 `app-main-*`、`app-llm-*`（本轮实拍，路径为 `D:\transcripts`/`D:\polish` 等示例值）。
5. **远程清理**：删除旧 release（`v0.1.0-rc1` draft、`runtime-v1.9.5`）及对应 tag；强制推送重写后的 `main`。
6. **版本顺延**：应用版本从 `0.0.1-dev` 升为 `0.1.0`；构建 `Stemscribe.exe`、`stemscribe-cli.exe`、`SHA256SUMS.txt`；发布 `v0.1.0` release。
7. **可复核**：`bash scripts/redact-scan.sh`、`scripts/secrets-scan.ps1`、`git log --all -S<敏感串>` 均 0 命中。

### 非目标

- 不改产品功能/行为；不改模型/协议/界面语义。
- 不保留旧 release 资产；不保证旧 commit hash 不变（历史重写必然变）。
- 不清理 GitHub 服务端不可达对象的 GC（强推后由平台回收；如需立即物理清除需平台支持）。

## 4. 验收

见 `SPEC.md` AC-01…AC-08 与 `TRACEABILITY.md`。
