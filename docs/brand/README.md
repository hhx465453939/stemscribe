# Stemscribe brand assets

Taste decision: **Swiss International Style (mood 09 / code-gene 01) + a single amber
light**. The mark is an S monogram with one amber vertical track; flat, square, no
gradient, no shadow, no second accent.

## Files

| File | Size | Use |
|---|---|---|
| `icon-dark.svg` / `icon-light.svg` | 1024×1024 source | master artwork |
| `icon-small.svg` | 256×256 source | small-size simplification (no grid/border) |
| `banner-dark.svg` / `banner-light.svg` | 1280×640 source | release / social preview |
| `../images/brand-icon-dark.png` / `-light.png` | 1024×1024 | README, release assets |
| `../images/brand-banner-dark.png` / `-light.png` | 1280×640 | README hero, release assets |
| `../images/stemscribe.ico` | 16/24/32/48/64/128/256 | Windows exe icon |

The Windows binaries embed the ICO through `cmd/stemscribe{,-gui}/rsrc_windows_amd64.syso`
(compiled by `windres` from `app.rc` + `app.ico`).

## Palette

| Token | Dark | Light |
|---|---|---|
| field | `#0a0b0d` | `#f7f7f5` |
| ink | `#e9e6e0` | `#14161a` |
| secondary | `#9aa0a6` | `#4a4f57` |
| mute | `#7d848c` | `#6b7076` |
| accent | `#c9a227` | `#8a5f0e` |

One accent only. The amber track is the single light source; do not add a second
colour, glow, gradient, or outline style.

## Clear space and minimum sizes

- Clear space around the mark: at least **half the width of the S** on every side.
- Icon minimum: **16 px** (the ICO uses native 16/24/32 frames; 48+ use the vector).
- Banner minimum width: **640 px**; below that, use the icon + wordmark lockup only.
- Do not stretch, rotate, add shadows, or place the mark on a busy photo.

## Regenerate

```bash
# PNGs (Chrome headless, exact viewport)
chrome --headless=new --hide-scrollbars --window-size=1024,1024 \
  --screenshot=docs/images/brand-icon-dark.png docs/brand/icon-dark.svg
chrome --headless=new --hide-scrollbars --window-size=1280,640 \
  --screenshot=docs/images/brand-banner-dark.png docs/brand/banner-dark.svg

# ICO (Pillow; 16/24/32 native, 48+ from the 256 master)
python - <<'PY'
from PIL import Image
# see CHG-0023 for the per-size frame writer
PY

# exe resource (w64devkit windres)
cd cmd/stemscribe-gui && windres -i app.rc -O coff -o rsrc_windows_amd64.syso
```

GitHub repository social preview is a repository setting (GitHub has no API for it):
upload `docs/images/brand-banner-dark.png` there manually.

## Don't

- No blue/purple gradients, glassmorphism, 3D shadows, emoji icons, or pill buttons.
- No second typeface inside the mark; no serif.
- Do not use the banner as a dense information graphic — it is a brand field, not a dashboard.
