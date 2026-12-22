// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// A selector that Werks does not take stops the whole app at its start.
func TestTheStylesOfTheDocumentAreTaken(t *testing.T) {
	if len(design.GlobalCSS(design.Theme())) == 0 {
		t.Error("the document has no styles")
	}
}
