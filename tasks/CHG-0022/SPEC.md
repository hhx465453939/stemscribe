# CHG-0022 · SPEC — 发布前脱敏与历史清理

| 项 | 值 |
|---|---|
| status | **approved**（owner 2026-11-29 明确授权：脱敏、清历史、删旧 release、强推、发 release、版本顺延） |
| prd_ref | `tasks/CHG-0022/PRD.md` |
| 影响面 | 工作树文档/任务/脚本/测试、git 全历史、远端 main/tags/releases、版本号与发布资产 |
| 关联 ADR | ADR-008（密钥）、发布卫生 |
| 依赖 | CHG-0020/0021（功能已完成） |

## 1. 脱敏映射（当前树 + 全历史）

| 命中 | 替换为 |
|---|---|
| `<dev>` / `<dev>` | `<dev>` |
| `<media>` / `<media>` | `<media>` |
| `<UVR_DIR>` | `<UVR_DIR>` |
| `<WHISPER_DESKTOP_DIR>` | `<WHISPER_DESKTOP_DIR>` |
| `<CONDA_DIR>` | `<CONDA_DIR>` |
| `<software>` | `<software>` |
| `C:\Users\<实际用户名>` / `C:/Users/<实际用户名>` | `C:\Users\<user>` / `C:/Users/<user>` |
| `<workdir>`（仅测试/历史） | `<workdir>` |

保留：`127.0.0.1`、`D:\transcripts`、`D:\polish` 等**示例占位值**（不含真实用户/机器信息）；GitHub 仓库 URL 中的公开账号保留。

## 2. 当前树改动

1. `docs/GAP-ANALYSIS.md`、`docs/UPSTREAM-RESEARCH.md`、`docs/RESOURCE-SCHEDULER.md`：真实素材/工具路径 → 占位符。
2. `tasks/README.md`、`tasks/CHG-0001/0002/0008/0014/0019/0021`：真实路径/用户名 → 占位符；历史证据里的旧截图引用改为「截图已按脱敏政策移除」。
3. `scripts/verify-lines.py`：删除 `<media>/*40k*` 硬编码；新增 `--dir` / `STEMSCRIBE_MEDIA_DIR`，缺参时打印用法并退出 2。
4. `internal/config/config_test.go`：`Defaults("D:\\Stemscribe")` → `Defaults(t.TempDir())`。
5. `internal/vault/vault_windows_test.go`：`sk-test-placeholder...` → 不含 `sk-` 前缀的占位串，避免扫描误报。
6. 版本：`0.0.1-dev` → `0.1.0`（`cmd/stemscribe/main.go`、`cmd/stemscribe-gui/main_gui.go`、`scripts/build.ps1` 默认值；`frontend/package.json` 同步）。
7. 只保留 9 张本轮脱敏截图（`app-main-*`、`app-llm-*`）；README 旧 settings/models 图引用改为新图或移除。

## 3. 历史重写

1. 先提交当前树（CHG-0020/0021/0022 全部改动），保证工作树干净。
2. 备份当前 9 张新截图。
3. 安装 `git-filter-repo`（pip user）。
4. 执行：

```bash
git filter-repo --force \
  --replace-text tasks/CHG-0022/replacements.txt \
  --path docs/images --invert-paths
```

- `--replace-text`：所有文本 blob 的路径/用户名替换。
- `--path docs/images --invert-paths`：**删除历史所有截图**（旧图含真实仓库路径，无法逐张安全审计）。
- 重写后恢复 9 张新截图，提交 `docs: restore sanitised screenshots`。
- 复查 `git log --all -S'<敏感串>'` 0 命中；`git rev-list --all --count` 仍为 86（原 85 + 本轮）。

## 4. 远端与发布

1. 删除旧 release 与 tag：
   - `gh release delete v0.1.0-rc1 --yes --cleanup-tag`
   - `gh release delete runtime-v1.9.5 --yes --cleanup-tag`
   - `git push origin :refs/tags/runtime-v1.9.5`（如仍存在）
2. `git push --force origin main`（owner 明确授权强推）。
3. 版本 `0.1.0`；重新构建 `dist/Stemscribe.exe`、`dist/stemscribe-cli.exe`；生成 `SHA256SUMS.txt`；可选 `Stemscribe-v0.1.0-portable.zip`。
4. `git tag v0.1.0 && git push origin v0.1.0`。
5. `gh release create v0.1.0 <assets> --title "Stemscribe v0.1.0" --notes-file ...`。
6. 验证：`gh release list` 只剩 v0.1.0；`git ls-remote --tags` 只有 v0.1.0；`git log origin/main -1` 是脱敏后的提交。

## 5. 验收判据（能红）

| # | 判据 | 失败条件 |
|---|---|---|
| AC-01 | 当前树对 `<media>`、`<dev>`、`<software>`、`C:\Users\<实际用户名>`、`<media>` 0 命中 | 任一命中 |
| AC-02 | 全部历史对上述串 + 实际用户名 0 命中（`git log --all -S`） | 旧 commit 仍可检索到 |
| AC-03 | 历史与当前只保留 9 张新截图；旧 `app-library/progress/queue/...` 不存在 | 旧图仍在任一 commit |
| AC-04 | `verify-lines.py` 无硬编码素材路径；缺 `--dir` 时退出 2 并打印用法 | 仍写死 `<media>` |
| AC-05 | `config_test.go` 不依赖 `<workdir>` | 仍硬编码 |
| AC-06 | 旧 release/tag 删除；远端 main 强推成功；新 release `v0.1.0` 存在且资产齐全 | 旧 release/tag 仍在；release 缺资产 |
| AC-07 | 二进制 `version = 0.1.0`；`SHA256SUMS.txt` 与资产一致 | 版本仍是 0.0.1-dev；校验失败 |
| AC-08 | `redact-scan`/`secrets-scan` 0；`go build/vet/lint/test -race`、前端 build、contract/i18n/contrast 全绿 | 任一红 |

## 6. 风险与回滚

| 风险 | 缓解 |
|---|---|
| 强推覆盖远端历史 | owner 已明确授权；本地保留一份 bundle 备份（`tmp/pre-rewrite.bundle`，不入库） |
| 历史重写误改代码语义 | `replace-text` 只替换路径字面量；构建/测试全绿；逐项复核 diff |
| 旧截图删除导致历史证据断链 | 在相关 task 中注明「截图已按脱敏政策移除」；保留新截图 |
| filter-repo 删除 origin | 重写后重新 `git remote add origin` |
| GitHub 旧对象仍可短期访问 | 强推 + 删 tag/release；平台 GC 后消失；如需立即物理清除需平台支持 |

## 7. 修订记录

| 日期 | 修订 | 原因 |
|---|---|---|
| 2026-11-29 | 初版 | owner 发布前脱敏与清历史指令 |
