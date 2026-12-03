// SPDX-License-Identifier: MIT

package screenlint

import (
	"regexp"
	"strings"
	"testing"
)

var (
	screenLegacyRadiusRe = regexp.MustCompile(`--radius-(?:xs|xl)\b`)
	screenRawSpaceUnitRe = regexp.MustCompile(`(?i)(?:^|[\s,(])-?\d*\.?\d+(?:px|rem|em)\b`)
	screenMapLayoutRe    = regexp.MustCompile(`"(gap|row-gap|column-gap|rowGap|columnGap|padding|padding-top|padding-right|padding-bottom|padding-left|padding-inline|padding-block|paddingTop|paddingRight|paddingBottom|paddingLeft|margin|margin-top|margin-right|margin-bottom|margin-left|margin-inline|margin-block|marginTop|marginRight|marginBottom|marginLeft|border-radius|borderRadius)"\s*:\s*"([^"]+)"`)
	screenRawCSSLayoutRe = regexp.MustCompile(`css\.Raw\(\s*"(gap|row-gap|column-gap|padding|padding-top|padding-right|padding-bottom|padding-left|margin|margin-top|margin-right|margin-bottom|margin-left|border-radius)"\s*,\s*"([^"]+)"\s*\)`)
)

func isCanonicalScreenLayout(prop, val string) bool {
	v := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(val), "!important"))
	if v == "" || v == "0" || v == "auto" || v == "inherit" || v == "initial" || v == "unset" || v == "none" {
		return true
	}
	if strings.Contains(strings.ToLower(prop), "radius") {
		if screenLegacyRadiusRe.MatchString(v) || strings.Contains(v, "%") || screenRawSpaceUnitRe.MatchString(v) {
			return false
		}
		return true
	}
	if (strings.Contains(v, "env(") || strings.Contains(v, "var(--")) &&
		(strings.Contains(v, "calc(") || strings.Contains(v, "max(") || strings.Contains(v, "min(") || strings.Contains(v, "clamp(")) {
		return true
	}
	return !screenRawSpaceUnitRe.MatchString(v)
}

// TestScreensUseCanonicalLayoutTokens forbids raw px/rem/em spacing and radius
// literals across screens, app, and ui so layout stays on the 4px --space-* and
// --radius-* grid defined in internal/styles/tokens_layout.go.
func TestScreensUseCanonicalLayoutTokens(t *testing.T) {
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
			if m := screenLegacyRadiusRe.FindString(line); m != "" {
				t.Errorf("%s:%d: legacy radius token %q is forbidden; use --radius-sm/md/lg/pill", rel, lineNo, m)
			}
			for _, m := range screenMapLayoutRe.FindAllStringSubmatch(line, -1) {
				if !isCanonicalScreenLayout(m[1], m[2]) {
					t.Errorf("%s:%d: non-canonical %s %q; use canonical --space-* / --radius-* tokens", rel, lineNo, m[1], m[2])
				}
			}
			for _, m := range screenRawCSSLayoutRe.FindAllStringSubmatch(line, -1) {
				if !isCanonicalScreenLayout(m[1], m[2]) {
					t.Errorf("%s:%d: non-canonical css.Raw(%q, %q); use canonical --space-* / --radius-* tokens", rel, lineNo, m[1], m[2])
				}
			}
		}
	}
}
