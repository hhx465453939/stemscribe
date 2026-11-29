# CHG-0023 · TRACEABILITY — 品牌资产 → 构建 → release

| AC | 实现 | 验证 | 证据 |
|---|---|---|---|
| AC-01 | `docs/brand/icon-{dark,light}.svg` + Chrome 渲染 `brand-icon-*.png` | 目视 + PIL 尺寸/像素抽样；16px 预览 | `docs/images/brand-icon-*.png` |
| AC-02 | `docs/brand/banner-{dark,light}.svg` + 1280×640 PNG | 目视缩略图；色值抽样（仅 4 色 + 透明度） | `docs/images/brand-banner-*.png` |
| AC-03 | `icon-small.svg` → 256 PNG → PIL ICO | `PIL.Image.open(ico).n_frames`/sizes；16/32 目视 | `docs/images/stemscribe.ico` |
| AC-04 | `windres app.rc -O coff -o rsrc_windows_amd64.syso`（两个 cmd） | `go build ./cmd/stemscribe ./cmd/stemscribe-gui`；PE 资源存在 | `cmd/*/rsrc_windows_amd64.syso` |
| AC-05 | README 首屏 banner + `docs/brand/README.md` | 链接存在、渲染不溢出 | README diff |
| AC-06 | release.yml `files:` 增加品牌资产 | `gh release view` 下次 release 含 4 项品牌资产 | workflow diff + release |
| AC-07 | 新增文件仅色值/文字/二进制图 | `redact-scan`/`secrets-scan` 0 | 脚本输出 |
| AC-08 | 全量 Checkfix | `go build/vet/lint/test -race`、前端 build、contract/i18n/contrast | 汇总日志 |

## 链路完整性

- 入口：SVG 源 → Chrome 渲染 PNG → PIL ICO → windres syso → go build。
- 出口：README 首屏、docs/images 资产、CI release 附带 4 项品牌资产、exe 图标。
- 审计：新增资产不含本机路径/密钥；尺寸/色值可复核。

## 实测数据

| 项 | 值 |
|---|---|
| 图标 | 1024×1024，暗/亮 |
| Banner | 1280×640，暗/亮 |
| ICO | 16/24/32/48/64/128/256（16/24/32 原生，48+ 矢量） |
| exe 图标 | `ExtractAssociatedIcon(Stemscribe.exe)` → 32×32，S + 琥珀轨 |
| README | 首屏 `brand-banner-dark.png`（中英） |
| 下一 release | **v0.1.1 本地 release**（dist/release-v0.1.1，含品牌资产）；GitHub tag/CI 未推送 |

## 未覆盖

- GitHub 仓库 social preview 需要在仓库设置里手动上传（GitHub 不支持 API 设置 social preview）；本次提供 1280×640 资产。
- v0.1.0 已发布资产不回写；品牌资产随下一次 release 发布。
