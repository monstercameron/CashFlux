// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// allocView is what all tiles show. Unavailable says that the records could not be read.
type allocView struct {
	allocation.Old
	Base        string
	Unavailable bool
}

// split reports whether the amount is shown in parts.
func (v allocView) split() bool { return !v.Unavailable && !v.Unreadable && v.Amount > 0 }

func (v allocView) in(minor int64) string { return fmtMoney(money.New(minor, v.Base)) }

func lookAtAllocation(ask allocation.OldAsk, base string) allocView {
	host, err := uistate.Kernel()
	if err == nil {
		var old allocation.Old
		if old, err = host.OldAllocation.Look(context.Background(), ask); err == nil {
			return allocView{Old: old, Base: base}
		}
	}
	return allocView{Base: base, Unavailable: true}
}

// allocPlaceKey is the id of a place as the test ids of this screen have it.
func allocPlaceKey(id string) string { return strings.TrimPrefix(id, "account:") }

func allocPlaceName(kind allocation.Kind, name string) string {
	switch kind {
	case allocation.Goal:
		return uistate.T("allocate.goalPrefix", name)
	case allocation.Debt:
		return uistate.T("allocate.payDown", name)
	}
	return name
}

// allocConcern is the one thing to know before sharing out, or "".
func allocConcern(v allocView) string {
	if v.Concern == nil || !v.split() {
		return ""
	}
	args := []any{fmtMoney(v.Concern.Amount)}
	if v.Concern.Kind == allocation.ConcernKeep && v.Keep != nil {
		args = append(args, fmtMoney(*v.Keep))
	}
	return uistate.T("allocate.concern."+string(v.Concern.Kind), args...)
}

type allocMarginalProps struct{ View allocView }

// allocMarginalTile says what the amount would earn or save in a year at each place. A place without a
// rate is listed without a figure and not left away: that would be advice.
func allocMarginalTile(props allocMarginalProps) ui.Node {
	v := props.View
	if len(v.Places) == 0 {
		return Fragment()
	}
	if !v.split() {
		return allocTile("alloc-marginal", allocSection("sec-alloc-marginal", uistate.T("allocMarginal.title"), Fragment(),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "alloc-marginal-empty"), uistate.T("allocMarginal.needAmount"))))
	}
	kinds := map[string]allocation.Kind{}
	for _, p := range v.Places {
		kinds[p.ID] = p.Kind
	}
	for _, l := range v.LeftOut {
		kinds[l.ID] = l.Kind
	}
	var spread ui.Node = Fragment()
	if v.Apart != nil {
		key := "allocMarginal.spread"
		if v.Near {
			key = "allocMarginal.spreadSmall"
		}
		spread = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "alloc-marginal-spread"), uistate.T(key, fmtMoney(*v.Apart)))
	}
	rows := make([]ui.Node, 0, len(v.Yearly))
	for _, line := range v.Yearly {
		value, class := uistate.T("allocMarginal.noFigure"), "t-caption "+tw.Fold(tw.TextFaint)
		if line.Amount != nil {
			value, class = uistate.T("allocMarginal.perYear", fmtMoney(*line.Amount)), "t-body"
		}
		var takes ui.Node = Fragment()
		if line.Takes != nil {
			takes = Span(css.Class("t-caption", tw.TextFaint), uistate.T("allocMarginal.capped", fmtMoney(*line.Takes)))
		}
		rows = append(rows, Div(css.Class("alloc-marginal-row"),
			Attr("data-testid", "alloc-marginal-"+allocPlaceKey(line.PlaceID)),
			Span(css.Class("alloc-marginal-name"), allocPlaceName(kinds[line.PlaceID], line.Name)),
			Span(ClassStr(class), value),
			takes,
		))
	}
	return allocTile("alloc-marginal", allocSection("sec-alloc-marginal", uistate.T("allocMarginal.title"), Fragment(),
		Fragment(
			P(css.Class("t-caption", tw.TextDim), uistate.T("allocMarginal.sub", v.in(v.Shared))),
			spread,
			Div(css.Class("alloc-marginal-list"), rows),
			P(css.Class("t-caption", tw.TextFaint), uistate.T("allocMarginal.note")),
		)))
}

type allocWaitingProps struct {
	View allocView
	// OnTake takes a transfer off the list, because it was made or because it will not be.
	OnTake func(w allocation.Waiting, made bool)
}

// allocWaitingTile lists the transfers that were decided here and still have to be made.
func allocWaitingTile(props allocWaitingProps) ui.Node {
	if len(props.View.Waiting) == 0 {
		return Fragment()
	}
	rows := make([]ui.Node, 0, len(props.View.Waiting))
	for _, w := range props.View.Waiting {
		rows = append(rows, ui.CreateElement(allocWaitingRow, allocWaitingRowProps{W: w, CanEdit: props.View.CanEdit, OnTake: props.OnTake}))
	}
	return allocTile("alloc-waiting", allocSection("sec-waiting", uistate.T("allocate.waitTitle"), Fragment(),
		Fragment(P(css.Class("muted"), uistate.T("allocate.waitDesc")), Div(css.Class("rows"), Attr("role", "list"), rows))))
}

type allocWaitingRowProps struct {
	W       allocation.Waiting
	CanEdit bool
	OnTake  func(w allocation.Waiting, made bool)
}

func allocWaitingRow(props allocWaitingRowProps) ui.Node {
	w := props.W
	made := ui.UseEvent(Prevent(func() { props.OnTake(w, true) }))
	forget := ui.UseEvent(Prevent(func() { props.OnTake(w, false) }))
	text := uistate.T("allocate.waitTo", fmtMoney(w.Amount), w.Name)
	if w.From != "" {
		text = uistate.T("allocate.waitFrom", fmtMoney(w.Amount), w.From, w.Name)
	}
	return Div(css.Class("row"), Attr("role", "listitem"), Attr("data-testid", "alloc-waiting-"+w.AccountID),
		Span(css.Class(tw.Flex1), text),
		If(props.CanEdit, Fragment(
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "alloc-waiting-done-"+w.AccountID), OnClick(made), uistate.T("allocate.waitDone")),
			Button(css.Class("btn-link"), Type("button"), Attr("data-testid", "alloc-waiting-forget-"+w.AccountID), OnClick(forget), uistate.T("allocate.waitForget")),
		)),
	)
}

// allocPercent turns a share into percent.
func allocPercent(rate money.Rate) string {
	hundred, err := money.NewRate(100, 1)
	if err != nil {
		return ""
	}
	return rate.Mul(hundred).Decimal(1)
}
