// SPDX-License-Identifier: MIT

package screenlint

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	rawTextareaRe    = regexp.MustCompile(`\bTextarea\(`)
	rawProgressBarRe = regexp.MustCompile(`Attr\("role",\s*"progressbar"\)`)
	rawEmptyCTARe    = regexp.MustCompile(`css\.Class\("empty-cta"`)
	rawLabeledFldRe  = regexp.MustCompile(`(?:Label|Fieldset)\(css\.Class\("labeled-field"`)
	rawDebtStatRe    = regexp.MustCompile(`Div\(css\.Class\("debt-stat"\)`)
)

// TestScreensUseSharedComponents enforces that screens and app shell code use
// canonical internal/ui components rather than hand-rolled one-offs for
// multi-line textareas, progress bars, empty-state CTAs, labeled fields, and
// stat tiles.
func TestScreensUseSharedComponents(t *testing.T) {
	dirs := []string{
		filepath.Join("..", "screens"),
		filepath.Join("..", "app"),
	}
	var violations []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			full := filepath.Join(dir, e.Name())
			raw, err := os.ReadFile(full)
			if err != nil {
				t.Fatalf("read %s: %v", full, err)
			}
			lines := strings.Split(string(raw), "\n")
			rel := filepath.ToSlash(filepath.Join(filepath.Base(dir), e.Name()))
			for idx, ln := range lines {
				trimmed := strings.TrimSpace(ln)
				if strings.HasPrefix(trimmed, "//") {
					continue
				}
				lineNo := idx + 1
				if rawTextareaRe.MatchString(ln) {
					violations = append(violations, formatLintViolation(rel, lineNo, "raw Textarea() — use uiw.TextAreaInput"))
				}
				if rawProgressBarRe.MatchString(ln) {
					violations = append(violations, formatLintViolation(rel, lineNo, `raw role="progressbar" — use uiw.ProgressBar or uiw.MeterBar`))
				}
				if rawEmptyCTARe.MatchString(ln) {
					violations = append(violations, formatLintViolation(rel, lineNo, `raw empty-cta div — use uiw.EmptyState`))
				}
				if rawLabeledFldRe.MatchString(ln) {
					violations = append(violations, formatLintViolation(rel, lineNo, `raw labeled-field wrapper — use uiw.FormField / uiw.FormFieldTight / uiw.FormGroup`))
				}
				if rawDebtStatRe.MatchString(ln) {
					violations = append(violations, formatLintViolation(rel, lineNo, `raw debt-stat tile — use uiw.StatTile`))
				}
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("shared component sprawl violations (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func formatLintViolation(rel string, line int, msg string) string {
	return rel + ":" + itoa(line) + ": " + msg
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
