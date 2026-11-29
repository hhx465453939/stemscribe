# CHG-0023 · CHG Log

## 变更摘要

为 CI release 增加一套与 UI-DESIGN 同源的品牌资产：暗/亮应用图标、暗/亮 1280×640 release banner、
多尺寸 ICO；两个 Windows exe 通过 `.syso` 嵌入图标；README 首屏使用 banner；release workflow 上传品牌资产。
不改产品功能。

## 状态流

| 时间 | 状态 | 动作 | 执行者 |
|---|---|---|---|
| 2026-11-29 | approved | owner 要求为 release 做项目图标与品牌图 | agent |
| 2026-11-29 | in_progress | taste 决策（瑞士平面 + 单一琥珀光源）→ SVG → PNG/ICO → syso → README/release | agent |
| 2026-11-29 | in_progress | 资产/ICO/syso 完成；`ExtractAssociatedIcon` 验证 exe 图标；README/release 已挂载；等 owner 验收后统一提交 | agent |
| 2026-11-29 | closed | owner 验收通过；v0.1.1 本地 release 包含 banner/icon/ico；CI release 配置已挂载 | agent |
| 2026-11-29 | in_progress | 等 owner 端到端验收通过后统一提交 | agent |

## 设计决定

1. **主基因瑞士平面，辅基因只取单一光源**：与现有 UI-DESIGN 同源；不引入蓝紫/渐变/玻璃拟态。
2. **图标 = S 字标 + 琥珀竖轨**：竖轨代表 stem 分离的「轨道」，也是唯一强调色；方角、flat。
3. **小尺寸单独出图**：1024 图标缩到 16px 会丢网格/边框，故 `icon-small.svg` 去装饰、加粗主体，再生成 ICO。
4. **exe 图标用 windres 生成的 `.syso`**：不改 Wails 运行逻辑；Windows 文件/任务栏直接识别。
5. **已发布的 v0.1.0 不回写**：避免改动已校验资产；品牌图随下一次 release 发布。

## 改动文件

| 文件 | 改动 |
|---|---|
| `docs/brand/*.svg`、`docs/brand/README.md` | 新增品牌源文件与规范 |
| `docs/images/brand-*.png`、`docs/images/stemscribe.ico` | 新增交付资产 |
| `README.md`、`README.zh-CN.md` | 首屏 banner + 品牌说明 |
| `.github/workflows/release.yml` | `files:` 增加品牌资产 |
| `cmd/stemscribe-gui/{app.ico,app.rc,rsrc_windows_amd64.syso}` | exe 图标 |
| `cmd/stemscribe/{app.ico,app.rc,rsrc_windows_amd64.syso}` | exe 图标 |
| `tasks/CHG-0023/**`、`tasks/README.md` | 契约与登记 |

## 验证

- 资产尺寸/色值/ICO 档位检查；16/32px 预览。
- `go build ./...`、`go vet ./...`、`golangci-lint run ./...`、`go test ./... -race`。
- 前端 `typecheck/lint/build`、contract/i18n/contrast/redact/secrets。
- release workflow 下次运行的资产列表。

## 遗留

- 本轮**不提交**：等 owner 端到端验收通过后统一 commit/push 与下一次 release。
- GitHub social preview 需手动上传（平台限制）。
