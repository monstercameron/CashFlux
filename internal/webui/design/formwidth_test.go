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
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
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

// On Planning the price of a purchase had a field of 1104 px. In a drawer a field takes the whole line.
func TestTheFieldsOfASheetOnAPageKeepTheWidthOfAForm(t *testing.T) {
	members := rx.Const([]design.MemberChoice{{ID: "ana", Name: "Ana"}, {ID: "ben", Name: "Ben"}})
	kept := func(onPage bool) int {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return h.Section(design.MemberFilter(ctx, router.From(ctx), members), design.Worksheet(ctx, design.WorksheetOpts[record]{OnPage: onPage, Start: savings(), Fields: recordFields}))
		})
		// The choice of a person has the same width, see the test above.
		class, _ := s.QueryAll("section div")[0].Attr("class")
		return len(s.QueryAll("." + strings.Join(strings.Fields(class), ".")))
	}
	if page, drawer := kept(true), kept(false); page < 2 || drawer != 1 {
		t.Errorf("%d fields on a page keep the width of a form, and %d in a drawer", page-1, drawer-1)
	}
}
