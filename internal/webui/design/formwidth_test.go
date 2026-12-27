// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// fromTablets is how the rules for a page with room beside its fields begin.
var fromTablets = "@media " + ds.AtMD

// On Debt and Notifications the choice of a person was 1136 px wide.
func TestTheChoiceOfAPersonKeepsTheWidthOfAForm(t *testing.T) {
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.MemberFilter(ctx, router.From(ctx), rx.Const([]design.MemberChoice{{ID: "ana", Name: "Ana"}, {ID: "ben", Name: "Ben"}}))
	})
	if got := rules(`<div[^>]*><!--.*?<select`, fromTablets); !strings.Contains(got, "max-inline-size:var(--fw-size-col-form)") {
		t.Errorf("it has only these rules: %q", got)
	}
}
