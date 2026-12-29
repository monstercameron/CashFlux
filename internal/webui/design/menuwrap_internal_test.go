// SPDX-License-Identifier: MIT

package design

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// "Usar para los movimientos nuevos de todos" lost its last word on a phone of 360 px.
func TestALongEntryOfAMenuWrapsOnAPhone(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(menuSignRules()), " ", "")
	for _, rule := range []string{`[role="menu"]{inline-size:max-content}`, `[role="menu"]>[role^="menuitem"]{white-space:normal;overflow-wrap:anywhere}`} {
		if !strings.Contains(rendered, rule) {
			t.Errorf("%s is missing from %s", rule, rendered)
		}
	}
}
