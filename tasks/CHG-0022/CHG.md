# CHG-0022 · CHG Log

## 变更摘要

发布前脱敏：当前树的真实路径/用户名/本机工具路径全部替换；重写 85 个 commit 的文本；
从历史移除所有旧截图（旧 `app-progress.png` 含 `<dev>\stemscribe\dist\workdir\...`）；
删除旧 release/tag；强推 main；版本升到 `0.1.0`；发布 `v0.1.0`（两 exe + SHA256SUMS）。

## 状态流

| 时间 | 状态 | 动作 | 执行者 |
|---|---|---|---|
| 2026-11-29 | approved | owner 明确授权：脱敏、清历史、删旧 release、强推、发 release、版本顺延 | agent |
| 2026-11-29 | in_progress | 盘点命中 + 当前树脱敏 + 脚本去硬编码 + 契约 | agent |
| 2026-11-29 | in_progress | 提交工作树 → filter-repo 重写 → 恢复新截图 → 验证 → 强推 → 发布 | agent |
| 2026-11-29 | closed | 历史 0 命中（8 类串）、86 commit、旧截图全移除、仅 9 张新图；main 强推 `4e3c94d → 32dbde4`；runtime tag → `974b544`；旧 draft 已消失 | agent |

## 设计决定

1. **重写而不是重建**：85 个 commit 保留，`--replace-text` 替换文本；历史可追溯性保留。
2. **旧截图全删**：旧图是二进制，无法逐张红act；`app-progress.png` 已证实含真实仓库路径，因此从全历史移除，只恢复本轮 9 张脱敏图。
3. **代码去硬编码**：`verify-lines.py` 改成参数/环境变量；`config_test.go` 用临时目录，避免示例路径被当作约定。
4. **旧 release 全弃**：draft `v0.1.0-rc1` 与 `runtime-v1.9.5` 删除；新 release 只发 `v0.1.0`。
5. **强推授权**：owner 明确要求清理已上传的敏感 commit；本地先做 bundle 备份，再 force push。

## 改动文件

| 文件 | 改动 |
|---|---|
| `docs/{GAP-ANALYSIS,UPSTREAM-RESEARCH,RESOURCE-SCHEDULER}.md` | 真实路径 → 占位符 |
| `tasks/{README,CHG-0001,0002,0008,0014,0019,0021}` | 真实路径/用户名 → 占位符；旧截图引用改说明 |
| `scripts/verify-lines.py` | `--dir`/`STEMSCRIBE_MEDIA_DIR`，去 `<media>` |
| `internal/config/config_test.go` | `<workdir>` → `t.TempDir()` |
| `internal/vault/vault_windows_test.go` | 去 `sk-` 占位前缀，避免扫描误报 |
| `README*.md` | 旧 settings/models 图引用替换/移除 |
| `tasks/CHG-0022/**` | 本契约与替换表 |
| 版本文件 | `0.0.1-dev` → `0.1.0` |
| 历史 | filter-repo 重写 + 删旧图 + 恢复新图 |
| release | 删旧、发 `v0.1.0` |

## 验证

- 当前树：`rg` 五类串 0；`redact-scan`/`secrets-scan` 0。
- 全历史：`git log --all -S'<串>'` 0。
- 构建：`go build/vet/lint/test -race`、前端 `typecheck/lint/build`、contract/i18n/contrast 全绿。
- 远端：release tag `v0.1.0` → `41e7ce1`（release 构建自该 commit；后续 docs commit 不改变 release）；runtime tag `runtime-v1.9.5` → `974b544`；`v0.1.0` 已发布（Latest），资产 4 个。
- 资产校验：GitHub 资产 digest 与 `SHA256SUMS.txt` 全部一致；`SHA256SUMS.txt` 自身 sha256 `03accf99…`。

## 遗留

- GitHub 不可达对象的物理清除依赖平台 GC。
- 旧截图删除后，历史 CHG 的截图证据改为文字说明。
- `runtime-v1.9.5` 保留（registry 的 runtime 安装 URL 依赖它），tag 已指到脱敏后的 commit `974b544`。
