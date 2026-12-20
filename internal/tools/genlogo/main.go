// Command genlogo composes the square ouvrir icon with its wordmark into a
// horizontal WebP or SVG lockup with a transparent background.
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

type svgRoot struct {
	XMLName xml.Name   `xml:"svg"`
	ViewBox string     `xml:"viewBox,attr"`
	Attrs   []xml.Attr `xml:",any,attr"`
	Inner   string     `xml:",innerxml"`
}

// namespaces returns the prefix declarations of the root, which Inner needs to stay
// valid once moved into another document.
func (r svgRoot) namespaces() string {
	var decls strings.Builder
	for _, attr := range r.Attrs {
		if attr.Name.Space == "xmlns" {
			fmt.Fprintf(&decls, ` xmlns:%s="%s"`, attr.Name.Local, html.EscapeString(attr.Value))
		}
	}
	return decls.String()
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	svgPath := flag.String("svg", "", "Path to the square icon SVG file (required)")
	title := flag.String("title", "ouvrir", "Main brand title")
	subtitle := flag.String("subtitle", "Your CLI File Dispatcher", "Subtitle text")
	height := flag.Int("size", 256, "Output height in pixels (width scales proportionally)")
	output := flag.String("out", "logo.webp", "Output file path: an .svg extension writes an SVG with embedded fonts (requires -fonts), any other a WebP")
	darkText := flag.Bool("dark-mode", false, "Use light text for dark backgrounds")
	fontsDir := flag.String("fonts", "", "Directory of extra font files, as fetch-fonts.sh downloads them (default: system fonts only)")
	flag.Parse()

	if *svgPath == "" {
		flag.Usage()
		return errors.New("-svg flag is required")
	}
	if *height <= 0 {
		return fmt.Errorf("-size must be positive, got %d", *height)
	}
	if sameFile(*svgPath, *output) {
		return fmt.Errorf("-out %s would overwrite the -svg icon", *output)
	}

	rawSVG, err := os.ReadFile(*svgPath)
	if err != nil {
		return fmt.Errorf("reading SVG: %w", err)
	}

	var parsed svgRoot
	if err := xml.Unmarshal(rawSVG, &parsed); err != nil {
		return fmt.Errorf("parsing SVG: %w", err)
	}

	vb := parsed.ViewBox
	if vb == "" {
		vb = "0 0 400 400"
	}

	isSVG := strings.EqualFold(filepath.Ext(*output), ".svg")
	upperSubtitle := strings.ToUpper(*subtitle)
	var fontFaces string
	if isSVG {
		if fontFaces, err = embedFonts(*fontsDir, *title, upperSubtitle); err != nil {
			return fmt.Errorf("embedding fonts: %w", err)
		}
	}

	// Base coordinate system: 180 units tall
	const baseH = 180.0
	const iconSize = 152.0
	const iconPad = 14.0
	const textStartX = iconPad + iconSize + 36.0

	// Estimate text width to dynamically size the horizontal viewBox
	titleWidth := float64(len([]rune(*title))) * 39.5
	subWidth := float64(len([]rune(*subtitle))) * 7.8
	maxTextW := titleWidth
	if subWidth > maxTextW {
		maxTextW = subWidth
	}
	if maxTextW < 200 {
		maxTextW = 200
	}

	totalW := int(textStartX + maxTextW + 32.0)
	totalH := int(baseH)
	outW := int(float64(*height) * (float64(totalW) / baseH))

	titleColor := "#0B0F19"
	subColor := "#64748B"
	if *darkText {
		titleColor = "#F8FAFC"
		subColor = "#94A3B8"
	}

	// Prefix IDs in inner SVG to prevent collisions if embedded
	// and rewrite every url(#id) and href="#id" reference to match.
	reID := regexp.MustCompile(`id="([^"]+)"`)
	innerSVG := reID.ReplaceAllString(parsed.Inner, `id="icon_$1"`)
	reRef := regexp.MustCompile(`(url\(\s*['"]?#|href="#)`)
	innerSVG = reRef.ReplaceAllString(innerSVG, `${1}icon_`)

	composedSVG := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d">
  <defs>
    <style>%s
      .brand-title {
        font-family: "JetBrains Mono", "Fira Code", "DejaVu Sans Mono", monospace;
        font-weight: 800;
        font-size: 68px;
        fill: %s;
        letter-spacing: -2.5px;
      }
      .brand-sub {
        font-family: "Space Grotesk", "Fira Code", "DejaVu Sans", sans-serif;
        font-weight: 700;
        font-size: 11px;
        fill: %s;
        letter-spacing: 2.2px;
      }
    </style>
  </defs>

  <!-- Embedded Square Icon -->
  <svg x="%.0f" y="%.0f" width="%.0f" height="%.0f" viewBox="%s"%s>
    %s
  </svg>

  <!-- Typography Lockup: the title x goes past the side bearing of its first glyph at 68px, so its round edge looks aligned with the subtitle; y centers both lines on the icon -->

  <g transform="translate(%.0f, 102.88)">
    <text x="-5.97" class="brand-title">%s</text>
    <text y="28" class="brand-sub">%s</text>
  </g>
</svg>`,
		totalW, totalH, outW, *height,
		fontFaces, titleColor, subColor,
		iconPad, iconPad, iconSize, iconSize, vb, parsed.namespaces(), innerSVG,
		textStartX, html.EscapeString(*title), html.EscapeString(upperSubtitle),
	)

	if isSVG {
		if err := os.WriteFile(*output, []byte(composedSVG), 0o644); err != nil { //nolint:gosec // A public asset, not a secret.
			return fmt.Errorf("writing SVG: %w", err)
		}
		fmt.Printf("Generated %s (%dx%d px, transparent background)\n", *output, outW, *height)
		return nil
	}

	tmpFile, err := os.CreateTemp("", "ouvrir-lockup-*.svg")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	defer func() { _ = os.Remove(tmpFile.Name()) }()

	if _, err := tmpFile.WriteString(composedSVG); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("writing temp SVG: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("closing temp SVG: %w", err)
	}

	absOut, err := filepath.Abs(*output)
	if err != nil {
		return fmt.Errorf("resolving output path: %w", err)
	}
	tmpPNG := tmpFile.Name() + ".png"
	defer func() { _ = os.Remove(tmpPNG) }()
	if err := renderPNG(tmpFile.Name(), tmpPNG, *fontsDir, *height); err != nil {
		return fmt.Errorf("rendering: %w", err)
	}
	if err := encodeWebP(tmpPNG, absOut); err != nil {
		return fmt.Errorf("encoding: %w", err)
	}

	fmt.Printf("Generated %s (%dx%d px, transparent background)\n", *output, outW, *height)
	return nil
}

// sameFile reports whether both paths lead to one existing file, links included.
func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// encodeWebP compresses pngFile into webpFile with cwebp. Near-lossless keeps the text
// edges sharp for about 20% less than lossless.
func encodeWebP(pngFile, webpFile string) error {
	out, err := exec.Command("cwebp", "-quiet", "-near_lossless", "60", "-z", "9", "-metadata", "none", pngFile, "-o", webpFile).CombinedOutput()
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("cwebp not found in PATH (install webp or libwebp-tools)")
	}
	if err != nil {
		return fmt.Errorf("cwebp: %w (%s)", err, out)
	}
	return nil
}

// embedFonts returns the @font-face rules of the lockup fonts, each reduced to the
// characters it renders: an SVG shown as an image cannot load external fonts.
func embedFonts(fontsDir, title, subtitle string) (string, error) {
	if fontsDir == "" {
		return "", errors.New("-fonts flag is required for SVG output")
	}
	titleFace, err := fontFace(filepath.Join(fontsDir, "JetBrainsMono-ExtraBold.ttf"), "JetBrains Mono", 800, title)
	if err != nil {
		return "", err
	}
	subtitleFace, err := fontFace(filepath.Join(fontsDir, "SpaceGrotesk-Bold.ttf"), "Space Grotesk", 700, subtitle)
	if err != nil {
		return "", err
	}
	return titleFace + subtitleFace, nil
}

// fontFace subsets fontFile to the characters of text with pyftsubset and returns it
// as a @font-face rule holding the WOFF2 data. It fails on a character the font lacks,
// which viewers would draw in a font of their own, or refuse if it is a control one.
func fontFace(fontFile, family string, weight int, text string) (string, error) {
	if _, err := os.Stat(fontFile); err != nil {
		return "", fmt.Errorf("font not available, run fetch-fonts.sh: %w", err)
	}
	tmpDir, err := os.MkdirTemp("", "genlogo-subset-*")
	if err != nil {
		return "", fmt.Errorf("creating temp directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	subset := filepath.Join(tmpDir, "subset.woff2")
	out, err := exec.Command("pyftsubset", fontFile, "--text="+text, "--flavor=woff2", "--no-hinting", "--no-ignore-missing-unicodes", "--output-file="+subset).CombinedOutput()
	if errors.Is(err, exec.ErrNotFound) {
		return "", errors.New("pyftsubset not found in PATH (install fonttools[woff])")
	}
	if err != nil {
		return "", fmt.Errorf("pyftsubset: %w (%s)", err, out)
	}
	data, err := os.ReadFile(subset)
	if err != nil {
		return "", fmt.Errorf("reading font subset: %w", err)
	}
	return fmt.Sprintf(`
      @font-face {
        font-family: "%s";
        font-weight: %d;
        src: url("data:font/woff2;base64,%s") format("woff2");
      }`, family, weight, base64.StdEncoding.EncodeToString(data)), nil
}

// fontconfigFile writes a fontconfig configuration adding fontsDir to the system fonts,
// for the renderers that find fonts through fontconfig. The caller removes the file.
func fontconfigFile(fontsDir string) (string, error) {
	f, err := os.CreateTemp("", "genlogo-fonts-*.conf")
	if err != nil {
		return "", fmt.Errorf("creating fontconfig file: %w", err)
	}
	conf := fmt.Sprintf(`<?xml version="1.0"?>
<!DOCTYPE fontconfig SYSTEM "urn:fontconfig:fonts.dtd">
<fontconfig>
  <include ignore_missing="yes">/etc/fonts/fonts.conf</include>
  <dir>%s</dir>
</fontconfig>
`, html.EscapeString(fontsDir))
	if _, err := f.WriteString(conf); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("writing fontconfig file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("closing fontconfig file: %w", err)
	}
	return f.Name(), nil
}

// renderPNG tries resvg, rsvg-convert, inkscape, or ImageMagick in order of rendering fidelity.
// A non-empty fontsDir adds its fonts to the system ones.
func renderPNG(svgFile, pngFile, fontsDir string, height int) error {
	type renderer struct {
		bin  string
		args []string
	}

	env := os.Environ()
	var resvgFonts []string
	if fontsDir != "" {
		absFonts, err := filepath.Abs(fontsDir)
		if err != nil {
			return fmt.Errorf("resolving fonts directory: %w", err)
		}
		if info, err := os.Stat(absFonts); err != nil || !info.IsDir() {
			return fmt.Errorf("fonts directory %s not found: run fetch-fonts.sh", absFonts)
		}
		confFile, err := fontconfigFile(absFonts)
		if err != nil {
			return err
		}
		defer func() { _ = os.Remove(confFile) }()
		env = append(env, "FONTCONFIG_FILE="+confFile)
		resvgFonts = []string{"--use-fonts-dir", absFonts}
	}

	candidates := []renderer{
		{"resvg", append(resvgFonts, "-h", fmt.Sprint(height), svgFile, pngFile)},
		{"rsvg-convert", []string{"-f", "png", "-h", fmt.Sprint(height), "-o", pngFile, svgFile}},
		{"inkscape", []string{svgFile, "--export-type=png", "--export-background-opacity=0", fmt.Sprintf("--export-height=%d", height), "-o", pngFile}},
		{"magick", []string{"-background", "none", "-density", "300", svgFile, "-resize", fmt.Sprintf("x%d", height), pngFile}},
	}

	var stderr bytes.Buffer
	for _, c := range candidates {
		if _, err := exec.LookPath(c.bin); err == nil {
			cmd := exec.Command(c.bin, c.args...)
			cmd.Env = env
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("%s: %w (%s)", c.bin, err, stderr.String())
			}
			return nil
		}
	}

	return fmt.Errorf("no SVG renderer found in PATH (install resvg, librsvg/rsvg-convert, inkscape, or imagemagick)")
}
