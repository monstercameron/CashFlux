// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type allocDestRowProps struct {
	P            allocation.Place
	Rank         int    // 1-based priority position
	Amount       string // suggested amount (empty when no amount entered)
	CanEdit      bool
	OnLeaveOut   func(placeID string, out bool)
	OnViewSource func(route string) // navigate to where this destination's value lives
}

// allocDestRow renders one ranked destination as a card: a priority medallion, the name, a
// suggested amount + score, an accent score meter, the criterion breakdown chips, and a ⋯
// overflow menu holding the Exclude action. Its own component so the per-row action hook stays
// stable in the list. The #1 destination gets an accent focus treatment so the order reads at
// a glance.
func allocDestRow(props allocDestRowProps) ui.Node {
	p, key := props.P, allocPlaceKey(props.P.ID)
	excl := ui.UseEvent(Prevent(func() { props.OnLeaveOut(p.ID, true) }))
	// Where this destination's value lives: a goal → /goals, a debt (interest-bearing
	// liability) → the debt page, any other account → /accounts. The ⋯ menu links there so the
	// user can jump from "put $X here" to the record the figure comes from.
	sourceRoute, sourceLabel := "/accounts", uistate.T("allocate.viewAccount")
	switch p.Kind {
	case allocation.Goal:
		sourceRoute, sourceLabel = "/goals", uistate.T("allocate.viewGoal")
	case allocation.Debt:
		sourceRoute, sourceLabel = "/debt", uistate.T("allocate.viewDebt")
	}
	viewSource := ui.UseEvent(Prevent(func() {
		if props.OnViewSource != nil {
			props.OnViewSource(sourceRoute)
		}
	}))
	cardCls := "alloc-dest"
	if props.Rank == 1 {
		cardCls += " is-first"
	}

	// Right-side figure: the suggested amount (when an amount is entered) over the score.
	var amountNode ui.Node = Fragment()
	if props.Amount != "" {
		amountNode = Span(css.Class("alloc-dest-amount", tw.FontDisplay), props.Amount)
	}

	// Breakdown chips — the criteria that earned the score, plus any qualitative note.
	chips := []any{css.Class("alloc-dest-breakdown")}
	// C353: these are NORMALIZED SCORES on abstract axes, not rates. Printing
	// "RETURNS 27%" beside a mortgage at 4.1% APR reads as a claim about the
	// mortgage — and "RETURNS 100%" on the card reads as an absurd one. They are
	// scored out of 100 now, with no percent sign, and the Returns chip carries
	// the REAL rate beside its score so the number it was being mistaken for is
	// actually available.
	points := allocPoints(p)
	chips = append(chips,
		allocBreakdownChip(uistate.T("allocate.critReturns"), points[allocation.ByInterest], allocRealRate(p)),
		allocBreakdownChip(uistate.T("allocate.critStability"), points[allocation.BySafe], ""),
		allocBreakdownChip(uistate.T("allocate.critLiquidity"), points[allocation.ByAccess], ""),
	)
	if p.Kind == allocation.Debt {
		chips = append(chips, Span(css.Class("alloc-dest-tag"), uistate.T("allocate.paysDebtTag")))
	}
	if reached := points[allocation.ByGoal]; reached > 0 {
		// Goal progress IS a real percentage of a real target, so it keeps its
		// percent sign — the axes that lost theirs are the abstract ones (C353).
		chips = append(chips, Span(css.Class("alloc-dest-tag"), fmt.Sprintf("%s %d%%", uistate.T("allocate.goalTag"), reached)))
	}
	items := []ui.Node{
		Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
			Attr("data-testid", "alloc-source-"+key), OnClick(viewSource), sourceLabel),
	}
	if props.CanEdit {
		items = append(items, Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
			Attr("data-testid", "alloc-exclude-"+key), Title(uistate.T("allocate.excludeTitle")),
			OnClick(excl), uistate.T("allocate.exclude")))
	}

	return Div(css.Class(cardCls), Attr("data-testid", "alloc-dest-"+key), Attr("role", "listitem"),
		Div(css.Class("alloc-dest-rank", tw.FontDisplay), Attr("aria-hidden", "true"), fmt.Sprintf("%d", props.Rank)),
		Div(css.Class("alloc-dest-body"),
			Div(css.Class("alloc-dest-head"),
				Span(css.Class("alloc-dest-name"), allocPlaceName(p.Kind, p.Name)),
				Div(css.Class("alloc-dest-figs"),
					amountNode,
					Span(css.Class("alloc-dest-score", tw.TextDim),
						Attr("title", uistate.T("allocate.scoreHint")),
						uistate.T("allocate.scoreOutOf", p.Score)),
				),
			),
			uiw.MeterBar(uiw.MeterBarProps{
				Value: float64(p.Score), Tone: "bg-accent",
				Label: uistate.T("allocate.scoreMeterAria", p.Score),
			}),
			Div(chips...),
		),
		uiw.KebabMenu(uiw.KebabMenuProps{
			ID:           "alloc-menu-" + key,
			AriaLabel:    uistate.T("allocate.moreActions"),
			ToggleTestID: "alloc-menu-" + key,
			WrapClass:    "alloc-dest-menu",
			Items:        items,
		}),
	)
}

// allocPoints returns the points of a place by criterion.
func allocPoints(p allocation.Place) map[allocation.Criterion]int {
	out := make(map[allocation.Criterion]int, len(p.Lines))
	for _, line := range p.Lines {
		out[line.By] = line.Points
	}
	return out
}

// allocBreakdownChip is one criterion's contribution as a compact labelled chip.
//
// The value is a SCORE out of 100 on an abstract axis, and it is rendered
// without a percent sign for exactly that reason (C353): "RETURNS 27%" beside a
// mortgage at 4.1% APR reads as a statement about the mortgage's rate, and
// "RETURNS 100%" reads as an impossible one. `real` is the underlying finance
// figure when the axis has one ("4.1% APR"), shown beside the score so the
// number the reader was reaching for is actually there.
func allocBreakdownChip(label string, points int, real string) ui.Node {
	return Span(css.Class("alloc-dest-chip"),
		Span(css.Class("alloc-dest-chip-label", tw.TextDim), label),
		Span(css.Class("alloc-dest-chip-val"), uistate.T("allocate.scoreOutOf", points)),
		If(real != "", Span(css.Class("alloc-dest-chip-real", tw.TextFaint), real)),
	)
}

// allocRealRate renders the actual finance number behind the Returns axis: the
// expected return for an asset, or the interest a debt payment stops accruing.
// Empty when the candidate has no rate, so the chip shows a bare score rather
// than a fabricated "0.0%".
func allocRealRate(p allocation.Place) string {
	switch {
	case p.Rate == nil:
		return ""
	case p.Kind == allocation.Debt:
		return uistate.T("allocate.rateDebt", allocPercent(*p.Rate))
	}
	return uistate.T("allocate.rateAsset", allocPercent(*p.Rate))
}

type excludedChipProps struct {
	ID, Name   string
	CanEdit    bool
	OnLeaveOut func(placeID string, out bool)
}

// excludedChip is one excluded destination with a Restore action.
func excludedChip(props excludedChipProps) ui.Node {
	restore := ui.UseEvent(Prevent(func() { props.OnLeaveOut(props.ID, false) }))
	return Div(css.Class("alloc-excluded-chip"),
		Span(css.Class("alloc-excluded-name"), props.Name),
		If(props.CanEdit, Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "alloc-restore-"+allocPlaceKey(props.ID)),
			Title(uistate.T("allocate.restoreTitle")), OnClick(restore), uistate.T("allocate.restore"))),
	)
}
