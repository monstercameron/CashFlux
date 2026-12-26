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
