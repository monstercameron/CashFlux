// SPDX-License-Identifier: MIT

package styles

import (
	"strings"
	"testing"
)

func TestDateFieldsStayInsideTheirForm(t *testing.T) {
	resetSheet()
	registerRulesDateFields()
	css := Build()
	for _, want := range []string{
		dateFieldSelector + "{min-width:0;max-width:100%;box-sizing:border-box;}",
		"@media (pointer: coarse){" + dateFieldSelector + "{-webkit-appearance:none;appearance:none;min-height:44px;}}",
		"input::-webkit-date-and-time-value{text-align:start;margin:0;}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("stylesheet missing %q", want)
		}
	}
}
