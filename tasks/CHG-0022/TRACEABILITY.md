# CHG-0022 · TRACEABILITY — 脱敏 → 历史重写 → 发布

| AC | 实现 | 验证 | 证据 |
|---|---|---|---|
| AC-01 | 当前树逐文件替换真实路径/用户名；`verify-lines.py` 去硬编码 | `rg -F` 五类串 0 命中；`redact-scan.sh` 0 | `CHG-0022/verification.log` |
| AC-02 | `git filter-repo --replace-text replacements.txt` 重写 85 个 commit | `git log --all -S'<串>'` 全空 | `git rev-list --all --count` + 搜索日志 |
| AC-03 | `--path docs/images --invert-paths` 删历史截图；恢复 9 张新图 | `git log --all -- docs/images/app-library.png` 为空；`git ls-files docs/images` 仅新图 | `git ls-tree` 输出 |
| AC-04 | `scripts/verify-lines.py` 新增 `--dir`/`STEMSCRIBE_MEDIA_DIR` | 缺参退出 2；带参正常 | 命令输出 |
| AC-05 | `config_test.go` 用 `t.TempDir()` | `go test ./internal/config/` | 单测 |
| AC-06 | `gh release delete --cleanup-tag`；`git push --force`；新 release | `main 41e7ce1`；tags `runtime-v1.9.5`（974b544）+ `v0.1.0`（41e7ce1）；旧 draft 消失；`v0.1.0` Latest | `gh release list` / `git ls-remote --tags` |
| AC-07 | 版本 `0.1.0`；CI 构建两 exe + zip + SHA256SUMS | `stemscribe-cli.exe version` = 0.1.0；4 个资产 digest 与 SHA256SUMS 全部匹配；SHA256SUMS 自身 `03accf99…` | `SHA256SUMS.txt` + `release-assets.json` |
| AC-08 | 全量 Checkfix + 扫描 | `go build/vet/lint/test -race`、`pnpm build`、contract/i18n/redact/secrets/contrast | 汇总日志 |

## 链路完整性

- 入口：工作树文本 → `replacements.txt` → `git filter-repo` → 重写后的 commit。
- 出口：远端 `main`、tag `v0.1.0`、release `v0.1.0`（exe + SHA256SUMS）。
- 审计：`redact-scan`/`secrets-scan`/`git log -S` 三重确认。

## 实测数据

| 项 | 值 |
|---|---|
| 重写前 commit 数 | 85 |
| 重写后 commit 数 | 86（filter-repo 修剪 1 个仅图片 commit，恢复截图 +1） |
| 历史命中 | 8 类串全部 0（`git log --all -S`） |
| 当前树命中 | 0（`rg -F`） |
| 当前截图 | 9 张（`app-main-*` 3 + `app-llm-*` 6） |
| 强推 | `main: 4e3c94d → 32dbde4`；`runtime-v1.9.5: f21bc4d → 974b544` |
| 旧 release | draft `v0.1.0-rc1` 已消失；`runtime-v1.9.5` 保留（registry 安装 URL 依赖） |
| 发布版本 | `0.1.0` |

## 未覆盖

- GitHub 服务端不可达对象由平台 GC；强推/删 tag 后不再可通过 refs 访问，但物理清除需平台支持。
- 旧截图删除后，历史 CHG 的截图证据链接改为文字说明；不影响 AC 结论。
