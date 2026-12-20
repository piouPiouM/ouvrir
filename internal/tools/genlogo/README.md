# `genlogo`: the `ouvrir` logo generator

A development-only Go command (`internal/tools/genlogo`) for generating high-resolution, transparent horizontal WebP or SVG lockups from the `ouvrir` square vector icon (`assets/ouvrir-logo.svg`).

## Overview

The script dynamically composes the square SVG mark alongside the `ouvrir` wordmark (**JetBrains Mono**) and subtitle (**Space Grotesk**), automatically calculating the canvas width based on text length and rasterizing the result with a transparent background, then compressing it to WebP. With an `.svg` output, it skips the rasterization and embeds the fonts, reduced to the characters used, so the logo looks the same everywhere web fonts are supported.

---

## Prerequisites

1. **Go** (`1.20+` recommended)
2. **An SVG Rasterizer** (WebP output only) installed in your `PATH`. The script automatically detects and uses the best available renderer in the following priority order:
   - **`resvg`** *(Recommended for sharpest font & letter-spacing fidelity)*
   - **`rsvg-convert`** (`librsvg`)
   - **`inkscape`**
   - **`magick`** (ImageMagick)
3. **[`cwebp`](https://developers.google.com/speed/webp/docs/cwebp)**: compresses the rendered image to near-lossless WebP (WebP output only).
4. **[`pyftsubset`](https://fonttools.readthedocs.io/en/latest/subset/)**: embeds the fonts (SVG output only). Install it with `uv tool install 'fonttools[woff]'` or `pipx install 'fonttools[woff]'`.

### Installing a Rasterizer and `cwebp`

**Any OS ([mise](https://mise.jdx.dev)), rasterizer only:**
```bash
mise use -g resvg
```

**macOS (Homebrew):**
```bash
brew install webp resvg
# or
brew install webp librsvg
```

**Linux (Debian / Ubuntu):**
```bash
sudo apt update && sudo apt install webp librsvg2-bin
```

**Linux (Arch):**
```bash
sudo pacman -S libwebp-utils resvg
```

---

## Usage

From the repository root, `make logo` writes `assets/ouvrir-logo-light.webp` and
`assets/ouvrir-logo-dark.webp`. For other outputs, run the command with your parameters:

```bash
go run ./internal/tools/genlogo \
  -svg assets/ouvrir-logo.svg \
  -title "ouvrir" \
  -subtitle "CLI FILE DISPATCHER • CHOOSE OR OPEN WITH ANY APP" \
  -size 512 \
  -out ouvrir-logo.webp
```

### CLI Flags

| Flag | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `-svg` | `string` | *(Required)* | Path to the input square SVG icon file. |
| `-title` | `string` | `"ouvrir"` | Main brand wordmark text. |
| `-subtitle` | `string` | `"CLI FILE DISPATCHER • CHOOSE OR OPEN WITH ANY APP"` | Secondary tagline rendered below the title (automatically uppercased). |
| `-size` | `int` | `256` | Output height in pixels. Width scales proportionally to fit the text. |
| `-out` | `string` | `"logo.webp"` | Destination file path. An `.svg` extension writes an SVG and requires `-fonts`; any other writes a WebP. |
| `-dark-mode` | `bool` | `false` | Renders light typography (`#F8FAFC` / `#94A3B8`) suitable for dark backgrounds. |
| `-fonts` | `string` | `""` | Directory of extra font files added to the system fonts, such as `internal/tools/genlogo/fonts`. |

---

## Examples

### 1. Standard Light-Mode Banner (GitHub README / Docs)
```bash
go run ./internal/tools/genlogo \
  -svg assets/ouvrir-logo.svg \
  -size 400 \
  -out assets/ouvrir-light.webp
```

### 2. Dark-Mode Banner
```bash
go run ./internal/tools/genlogo \
  -svg assets/ouvrir-logo.svg \
  -size 400 \
  -dark-mode \
  -out assets/ouvrir-dark.webp
```

### 3. Custom Subtitle & High-DPI Export
```bash
go run ./internal/tools/genlogo \
  -svg assets/ouvrir-logo.svg \
  -title "ouvrir" \
  -subtitle "OPEN FILES IN ANY APPLICATION FROM YOUR TERMINAL" \
  -size 1024 \
  -out assets/ouvrir-banner@2x.webp
```

### 4. SVG with Embedded Fonts
```bash
make fonts
go run ./internal/tools/genlogo \
  -svg assets/ouvrir-logo.svg \
  -fonts internal/tools/genlogo/fonts \
  -size 400 \
  -out assets/ouvrir-light.svg
```

Browsers render the embedded fonts. Tools that ignore `@font-face`, such as `resvg` and Inkscape, need the fonts installed.

### 5. Building a Reusable Binary
If you plan to run the generator frequently, compile it once:
```bash
go build -o bin/genlogo ./internal/tools/genlogo
bin/genlogo -svg assets/ouvrir-logo.svg -size 512 -out logo.webp
```

---

## Typography Notes

The lockup uses **JetBrains Mono** (ExtraBold/800) and **Space Grotesk** (Bold/700). They need not be installed:
`fetch-fonts.sh` (or `make fonts`) downloads them into the git-ignored `internal/tools/genlogo/fonts/`, and
`-fonts` hands that directory to the renderer (`--use-fonts-dir` for `resvg`, a fontconfig file for the others).
`make logo` does both. Without `-fonts`, the system fonts are used, falling back to `Fira Code`,
`DejaVu Sans Mono`, and sans-serif, and the subtitle may overflow the estimated width.
