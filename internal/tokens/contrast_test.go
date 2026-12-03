// SPDX-License-Identifier: MIT

package tokens

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// wcagContrastRatio computes the WCAG 2.1 relative-luminance contrast ratio
// between two #rrggbb hex colors.
func wcagContrastRatio(a, b string) float64 {
	l1 := relLuminance(a)
	l2 := relLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func relLuminance(hex string) float64 {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	r, _ := strconv.ParseUint(h[0:2], 16, 8)
	g, _ := strconv.ParseUint(h[2:4], 16, 8)
	b, _ := strconv.ParseUint(h[4:6], 16, 8)
	lin := func(u uint64) float64 {
		c := float64(u) / 255.0
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func mixBlack(hex string, pctAccent float64) string {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	r, _ := strconv.ParseUint(h[0:2], 16, 8)
	g, _ := strconv.ParseUint(h[2:4], 16, 8)
	b, _ := strconv.ParseUint(h[4:6], 16, 8)
	scale := func(u uint64) uint64 { return uint64(math.Round(float64(u) * pctAccent)) }
	return "#" + hexByte(scale(r)) + hexByte(scale(g)) + hexByte(scale(b))
}

func hexByte(v uint64) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[(v>>4)&0xf], digits[v&0xf]})
}

// TestCanonicalPalettesMeetWCAGAA verifies every foreground/surface pair in
// both the Dark and Light built-in palettes clears WCAG 2.1 AA (4.5:1) for
// normal text, including primary button text (#ffffff) on the darkened accent.
func TestCanonicalPalettesMeetWCAGAA(t *testing.T) {
	type palette struct {
		name     string
		surfaces map[string]string
		ink      map[string]string
		accent   string
	}
	palettes := []palette{
		{
			name: "dark",
			surfaces: map[string]string{
				"--bg":      "#0e0e0f",
				"--bg-card": "#121214",
				"--bg-elev": "#1a1a1d",
			},
			ink: map[string]string{
				"--text":       "#f4f4f5",
				"--text-dim":   "#b6b6be",
				"--text-faint": "#9a9aa2",
				"--muted":      "#9a9aa2",
				"--accent":     "#3aa36a",
				"--up":         "#54b884",
				"--down":       "#d8716f",
				"--warn":       "#e0a93b",
				"--danger":     "#d8716f",
			},
			accent: "#3aa36a",
		},
		{
			name: "light",
			surfaces: map[string]string{
				"--bg":      "#f7f6f3",
				"--bg-card": "#ffffff",
				"--bg-elev": "#efede8",
			},
			ink: map[string]string{
				"--text":       "#1c1c1e",
				"--text-dim":   "#4e4e55",
				"--text-faint": "#5e5e66",
				"--muted":      "#56565c",
				"--accent":     "#1e7244",
				"--up":         "#157a43",
				"--down":       "#b3322f",
				"--warn":       "#8f5000",
				"--danger":     "#b3322f",
			},
			accent: "#1e7244",
		},
	}

	const minAA = 4.5
	for _, p := range palettes {
		for fgName, fgHex := range p.ink {
			for bgName, bgHex := range p.surfaces {
				ratio := wcagContrastRatio(fgHex, bgHex)
				if ratio < minAA {
					t.Errorf("%s theme: %s (%s) on %s (%s) contrast %.2f:1 < %.1f:1 WCAG AA",
						p.name, fgName, fgHex, bgName, bgHex, ratio, minAA)
				}
			}
		}
		btnTop := mixBlack(p.accent, 0.76)
		if ratio := wcagContrastRatio("#ffffff", btnTop); ratio < minAA {
			t.Errorf("%s theme: primary button #ffffff on %s contrast %.2f:1 < %.1f:1 WCAG AA",
				p.name, btnTop, ratio, minAA)
		}
	}
}
