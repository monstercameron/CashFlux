// SPDX-License-Identifier: MIT

package design

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

func TestRecordTableRulesWrapBelowAbreastWidth(t *testing.T) {
	rendered := css.RenderGlobalCSS(recordTableRules())
	for _, want := range []string{
		"@container not (min-width: 58rem)",
		"overflow:visible",
		"overflow-x:auto",
		"position:sticky",
		"position:static",
		"white-space:normal",
		"overflow-wrap:normal",
		"word-break:normal",
	} {
		if !strings.Contains(strings.ReplaceAll(rendered, " ", ""), strings.ReplaceAll(want, " ", "")) {
			t.Errorf("recordTableRules missing %q in:\n%s", want, rendered)
		}
	}
}

func TestALongNameBreaksInATable(t *testing.T) {
	var all strings.Builder
	for _, entry := range tableCell.Sheet().StyleEntries() {
		all.WriteString(strings.ReplaceAll(entry.CSS, " ", ""))
	}
	got := all.String()
	if !strings.Contains(got, `[data-short="false"]`) || !strings.Contains(got, "overflow-wrap:anywhere") {
		t.Errorf("tableCell missing overflow-wrap:anywhere for [data-short=\"false\"]:\n%s", got)
	}
	rules := strings.ReplaceAll(css.RenderGlobalCSS(recordTableRules()), " ", "")
	want := `[data-records]:not([data-plain="true"])[data-short="false"]{min-inline-size:min(5.5rem,100%)}`
	if !strings.Contains(rules, want) {
		t.Errorf("recordTableRules missing word-width floor %q:\n%s", want, rules)
	}
}
