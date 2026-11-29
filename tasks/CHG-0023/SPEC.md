# CHG-0023 · SPEC — 品牌图标与 release 品牌图

| 项 | 值 |
|---|---|
| status | **closed**（2026-11-29；图标/ICO/syso/README/release 完成；本地 v0.1.1 release 包含） |
| prd_ref | `tasks/CHG-0023/PRD.md` |
| 影响面 | `docs/brand/**`、`docs/images/brand-*`、`README*.md`、`.github/workflows/release.yml`、两个 cmd 的 Windows 图标资源 |
| 关联 ADR | ADR-001（Windows 客户端）、UI-DESIGN §2/§3/§10 |
| 依赖 | CHG-0022（已发布 v0.1.0；本轮资产在下次 release 生效） |

## 1. 审美与参数（taste 决策落地）

| 基因位 | 参数 |
|---|---|
| 色彩 | 暗场 `#0a0b0d` / 面 `#14171b` / 骨白 `#e9e6e0` / 琥珀 `#c9a227`；亮版纸白 `#f7f7f5` / 墨 `#14161a` / 琥珀 `#8a5f0e` |
| 光线 | flat；无阴影/渐变/发光。唯一强调 = 一条琥珀竖轨 |
| 形 | 方角（图标方形，2px 微圆角只用于 UI，不用于 icon）；1px 发丝网格；硬边 |
| 字 | 无衬线一家（Arial Black / Arial / Segoe UI）；元数据用等宽（Cascadia/Consolas） |
| 构图 | 12 列网格；左对齐；留白 32px 起；一处焦点 |

**主基因**：瑞士平面（mood 09 / code-gene 01）。**辅基因**：只取「单一光源」，不混第二种笔触。

## 2. 资产清单

```
docs/brand/
  icon-dark.svg       1024×1024  暗色图标源
  icon-light.svg      1024×1024  亮色图标源
  icon-small.svg      256×256    小尺寸简化源（去网格/边框）
  banner-dark.svg     1280×640   暗色 release 品牌图源
  banner-light.svg    1280×640   亮色 release 品牌图源
  README.md           用法/留白/色值/再生成命令

docs/images/
  brand-icon-dark.png   1024×1024
  brand-icon-light.png  1024×1024
  brand-banner-dark.png 1280×640
  brand-banner-light.png 1280×640
  stemscribe.ico        16/24/32/48/64/128/256

cmd/stemscribe-gui/app.ico + app.rc + rsrc_windows_amd64.syso
cmd/stemscribe/app.ico     + app.rc + rsrc_windows_amd64.syso
```

- 图标：暗场方形；S 字标（骨白）+ 琥珀竖轨（x≈18%，代表 stem 分离的「轨」）+ 12% 透明度发丝边框/网格；小尺寸变体去掉网格、加粗 S/竖轨。
- Banner：暗场；12 列发丝线；左侧 S 字标 + `STEMSCRIBE` + `LOCAL-FIRST TRANSCRIPTION` + `video → audio → text → polish`；右侧单色波形（一根琥珀竖条）；底部 `NOTHING LEAVES THIS MACHINE`。
- 亮版同构，纸白底、墨字、深琥珀。

## 3. 生成方式（可复现）

1. SVG 手写；Chrome headless 按精确 viewport 截图：
   `chrome --headless=new --window-size=1024,1024 --screenshot=... file:///.../icon.html`
2. `PIL` 从 256 小图生成多尺寸 ICO（16–256，LANCZOS）。
3. Windows 图标资源：`windres`（w64devkit 自带）编译 `app.rc` → `rsrc_windows_amd64.syso`；
   两个 cmd 各一份；`go build` 自动链接。
4. 所有源文件入库；PNG/ICO 是可交付资产，SVG/RC 是再生成依据。

## 4. 集成

| 位置 | 改动 |
|---|---|
| `README.md` / `README.zh-CN.md` | 首屏 banner（暗）+ 现有截图保留；品牌资产说明 |
| `.github/workflows/release.yml` | `files:` 增加 `docs/images/brand-banner-*.png`、`brand-icon-*.png`、`stemscribe.ico` |
| `cmd/stemscribe-gui` / `cmd/stemscribe` | `app.ico` + `app.rc` + `rsrc_windows_amd64.syso`，exe 文件/任务栏图标 |
| `docs/brand/README.md` | 色值、留白、最小尺寸、再生成命令、禁止事项 |
| `cmd/stemscribe{,-gui}/main.go`、`scripts/build.ps1`、`frontend/package.json` | 版本顺延到 `0.1.1`（本地 release） |

## 5. 验收判据（能红）

| # | 判据 | 失败条件 |
|---|---|---|
| AC-01 | 暗/亮图标 1024×1024，方角，S+琥珀竖轨，无渐变/阴影/发光 | 出现蓝紫/渐变/阴影；16px 不可辨 |
| AC-02 | 暗/亮 banner 1280×640，12 列网格，唯一琥珀焦点，缩略图可读 | 多强调色；文字溢出/被裁 |
| AC-03 | `stemscribe.ico` 含 16/24/32/48/64/128/256 七档；16/32 仍可辨 | 缺档；小尺寸糊成一团 |
| AC-04 | 两个 exe 通过 `.syso` 获得图标；`go build` 成功 | 无 syso；构建失败；图标未嵌入 |
| AC-05 | README 中英首屏使用暗色 banner；`docs/brand/README.md` 列清资产/留白/再生成 | README 未用；文档缺失 |
| AC-06 | release workflow 上传 brand banner/icon/ico | 下次 release 仍只有 exe/zip |
| AC-07 | 新文件无密钥/本机路径；`redact-scan`/`secrets-scan` 0 | 任一命中 |
| AC-08 | `go build/vet/lint/test`、前端 build、contract/i18n/contrast 全绿 | 任一红 |

## 6. 风险与回滚

| 风险 | 缓解 |
|---|---|
| Chrome 截图带白边/尺寸不准 | HTML wrapper `margin:0;overflow:hidden`；PIL 校验尺寸；必要时裁切 |
| Arial Black 在别的机器缺失 | PNG/ICO 为最终资产；SVG 文档标注 font-family fallback |
| `.syso` 影响非 Windows 构建 | 文件名 `*_windows_amd64.syso`，按 GOOS/GOARCH 过滤 |
| release 已发布 v0.1.0 | 本轮资产在**下一次** release 生效；v0.1.0 资产不回写（避免破坏已发布校验） |
| 视觉与 UI 脱节 | 复用 UI-DESIGN token；不新增色相，只用既有 4 色 |

## 7. 修订记录

| 日期 | 修订 | 原因 |
|---|---|---|
| 2026-11-29 | 初版 | owner 要求为 CI release 做图标/品牌图 |
| 2026-11-29 | v0.1.1 | 品牌资产与 exe 图标完成；版本顺延到 0.1.1，随本地 release 交付 |
