// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestImportPolishUsesTokensNotHex(t *testing.T) {
	raw, err := os.ReadFile("rules_importpolish.go")
	if err != nil {
		t.Fatalf("read rules_importpolish.go: %v", err)
	}
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	if matches := hexRe.FindAllString(string(raw), -1); len(matches) > 0 {
		t.Fatalf("rules_importpolish.go must use CSS theme tokens, found hex literals: %v", matches)
	}

	registerImportPolish()
	css := Build()
	for _, selector := range []string{
		".import-panel-hidden-form",
		".import-status-bar:empty",
		".import-stepper",
		".import-step.is-active",
		".import-form-header",
		".pdf-dropzone",
		".pdf-dropzone.is-dragover",
		".pdf-dropzone.has-file",
		".pdf-choose-btn",
		".pdf-savedoc-card",
		".pdf-key-banner",
		".pdf-run-btn",
		".pdf-run-spinner",
		".import-disclosure-box",
	} {
		if !strings.Contains(css, selector) {
			t.Errorf("Build() missing expected import polish selector %q", selector)
		}
	}
}
