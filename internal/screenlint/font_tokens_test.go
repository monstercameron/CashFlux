// SPDX-License-Identifier: MIT

package screenlint

import (
	"regexp"
	"strings"
	"testing"
)

var (
	screenLegacyFontRe = regexp.MustCompile(`--(?:type-\d+|fs-(?:meta|body|section|title|figure)|heading-size|heading-weight)\b`)
	screenRawCSSFontRe = regexp.MustCompile(`(?i)\b(?:font-size|font-family|font-weight)\s*:\s*([^;"\'\}\r\n]+)`)
	screenRawMapFontRe = regexp.MustCompile(`"(font-size|fontSize|font-family|fontFamily|font-weight|fontWeight)"\s*:\s*"([^"]+)"`)
	screenRawCallRe    = regexp.MustCompile(`css\.Raw\(\s*"(font-size|font-family|font-weight)"\s*,\s*"([^"]+)"\s*\)`)
	screenRawSizeFnRe  = regexp.MustCompile(`css\.FontSize\(\s*css\.(?:Px|Rem)\(`)
)

func isCanonicalFontDecl(prop, val string) bool {
	v := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(val), "!important"))
	if v == "inherit" || v == "100%" {
		return true
	}
	switch strings.ToLower(prop) {
	case "font-size", "fontsize":
		return v == "var(--font-size-xs)" || v == "var(--font-size-sm)" ||
			v == "var(--font-size-md)" || v == "var(--font-size-lg)" ||
			v == "var(--font-size-xl)" || v == "var(--font-size-2xl)" ||
			v == "var(--font-size-hero)"
	case "font-family", "fontfamily":
		return v == "var(--font-sans)" || v == "var(--font-serif)" || v == "var(--font-mono)"
	case "font-weight", "fontweight":
		return v == "var(--font-weight-regular)" || v == "var(--font-weight-medium)" || v == "var(--font-weight-semibold)"
	}
	return false
}

// TestScreensUseCanonicalFontTokens forbids raw font-size, font-family, and
// font-weight literals and legacy --type-*/--fs-* tokens across screens, app,
// and ui so typography never sprawls outside internal/styles/tokens_font.go.
func TestScreensUseCanonicalFontTokens(t *testing.T) {
	files := readInternal(t)
	for rel, source := range files {
		if strings.HasSuffix(rel, "_test.go") {
			continue
		}
		if !(strings.HasPrefix(rel, "screens/") || strings.HasPrefix(rel, "app/") || strings.HasPrefix(rel, "ui/")) {
			continue
		}
		if rel == "ui/tw/tw.go" || rel == "screens/theme_editor.go" {
			continue
		}
		lines := strings.Split(source, "\n")
		for idx, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			lineNo := idx + 1
			if m := screenLegacyFontRe.FindString(line); m != "" {
				t.Errorf("%s:%d: legacy font token %q is forbidden; use canonical --font-* or tw.Font* tokens", rel, lineNo, m)
			}
			if screenRawSizeFnRe.MatchString(line) {
				t.Errorf("%s:%d: raw css.FontSize(css.Px/Rem(...)) is forbidden; use tw.FontXS..tw.FontHero", rel, lineNo)
			}
			for _, m := range screenRawMapFontRe.FindAllStringSubmatch(line, -1) {
				if !isCanonicalFontDecl(m[1], m[2]) {
					t.Errorf("%s:%d: non-canonical %s %q; use canonical --font-* or tw.Font* tokens", rel, lineNo, m[1], m[2])
				}
			}
			for _, m := range screenRawCallRe.FindAllStringSubmatch(line, -1) {
				if !isCanonicalFontDecl(m[1], m[2]) {
					t.Errorf("%s:%d: non-canonical css.Raw(%q, %q); use canonical --font-* or tw.Font* tokens", rel, lineNo, m[1], m[2])
				}
			}
			// Check inline style="..." or embedded CSS rules (ignore Go map keys which were checked above).
			if !strings.Contains(line, `"font-size":`) && !strings.Contains(line, `"font-family":`) && !strings.Contains(line, `"font-weight":`) {
				for _, m := range screenRawCSSFontRe.FindAllStringSubmatch(line, -1) {
					prop := strings.ToLower(strings.TrimSpace(strings.SplitN(m[0], ":", 2)[0]))
					if !isCanonicalFontDecl(prop, m[1]) {
						t.Errorf("%s:%d: non-canonical inline %s %q; use canonical --font-* tokens", rel, lineNo, prop, strings.TrimSpace(m[1]))
					}
				}
			}
		}
	}
}
