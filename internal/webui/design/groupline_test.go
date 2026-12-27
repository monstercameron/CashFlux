// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The sum of a group that folds stood 3 px below its title, on the foot of the chevron.
func TestTheSumOfAGroupStandsOnTheLineOfItsTitle(t *testing.T) {
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Accounts"), OnFold: func(string, bool) {},
			Groups: rx.Const([]design.Group{{ID: "cash", Title: "Cash and savings", Rows: []design.Row{{ID: "a", Title: "Checking"}}}})})
	})
	if got := rules(regexp.QuoteMeta("</svg></span>")+`<span[^>]*>`, ""); !strings.Contains(got, "align-self:baseline") {
		t.Errorf("the words of the title have only these rules: %q", got)
	}
}
