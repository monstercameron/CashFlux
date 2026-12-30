// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"net/url"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// waiting lists the transfers people still have to make, while there are any.
func (p *page) waiting(_ context.Context, now rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(now(t).Waiting) > 0 }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.allocate.wait"), Title: kit.Msg("web.allocate.wait"), Rows: func(t *rx.Track) []design.Row {
			s := now(t)
			rows := make([]design.Row, len(s.Waiting))
			for i, w := range s.Waiting {
				rows[i] = p.waitingRow(ctx, s, w)
			}
			return rows
		}})
	})
}

func (p *page) waitingRow(ctx context.Context, s sheet, w allocation.Waiting) design.Row {
	since := day(ctx, "day", s, w.Since)
	row := design.Row{ID: w.ID, Title: w.Name, Total: &kernel.Total{Amount: w.Amount}, Detail: i18n.T(ctx, "web.allocate.wait.since", since)}
	form := url.Values{design.OpenKey: {"transfer"}, "to": {w.AccountID}, amountKey: {written(w.Amount)}, "extra": {"1"}}
	if w.FromAccountID != "" {
		row.Detail = i18n.T(ctx, "web.allocate.wait.from", design.Named("account", w.From), since)
		form.Set(accountKey, w.FromAccountID)
	}
	if w.Arrives.Currency != w.Amount.Currency {
		row.Note = i18n.T(ctx, "web.allocate.effect.arrives", amount("amount", w.Arrives))
	}
	if !s.CanEdit {
		return row
	}
	place := design.Named("place", w.Name)
	row.Actions = []widgets.Action{{ID: "enter", Label: kit.Msg("web.allocate.wait.enter"), Variant: kit.Ghost, Href: "/accounts?" + form.Encode()}}
	row.ActionLabels = []kit.Text{kit.Msg("web.allocate.wait.enter.label", place)}
	if slices.ContainsFunc(s.listed(), func(p allocation.Place) bool { return p.Name == w.Name }) {
		row.MenuLabel = kit.Msg("web.allocate.wait.more", place)
	}
	row.Menu = []widgets.MenuEntry{
		{ID: "done", Label: kit.Msg("web.allocate.wait.done"), OnSelect: func() {
			p.run(kit.Msg("web.allocate.wait.doneSaid", place), nil, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Transferred(ctx, w.ID, w.Stamp) })
		}},
		{ID: "drop", Label: kit.Msg("web.allocate.wait.drop"), OnSelect: func() {
			p.run(kit.Msg("web.allocate.wait.dropped", place), nil, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Forget(ctx, w.ID, w.Stamp) })
		}},
	}
	return row
}

// leftOut is the folded list of places that get nothing. It starts open when nothing else is left.
func (p *page) leftOut(_ context.Context, now rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(now(t).LeftOut) > 0 }, func(ctx context.Context) h.Node {
		return kit.Disclosure(ctx, kit.DisclosureOpts{
			Common: kit.Common{ID: "left-out"}, Quiet: true, Mount: design.MountFolded(ctx), Open: now(rx.Untracked()).Opening.Case == allocation.CaseLeftOut,
			Summary: kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.allocate.out", design.Count("count", len(now(t).LeftOut)))
			}),
			Body: func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.allocate.out.label"), Plain: true, Rows: func(t *rx.Track) []design.Row {
					s := now(t)
					rows := make([]design.Row, len(s.LeftOut))
					for i, left := range s.LeftOut {
						rows[i] = p.leftOutRow(ctx, s, left)
					}
					return rows
				}})
			},
		})
	})
}

func (p *page) leftOutRow(ctx context.Context, s sheet, left allocation.LeftOut) design.Row {
	row := design.Row{ID: left.ID, Title: left.Name}
	var action widgets.Action
	var actionLabel kit.Text
	place := design.Named("place", left.Name)
	switch left.Why {
	case allocation.Chosen:
		row.Detail = i18n.T(ctx, "web.allocate.out.chosen")
		action = widgets.Action{ID: "back", Label: kit.Msg("web.allocate.out.back"), OnClick: func() {
			p.run(kit.Msg("web.allocate.out.backDone", place), nil, func(ctx context.Context) (kernel.Receipt, error) {
				return p.area.LeaveOut(ctx, left.ID, false)
			})
		}}
		actionLabel = kit.Msg("web.allocate.out.back.label", place)
	case allocation.NoRate:
		row.Detail = i18n.T(ctx, "web.allocate.out.noRate", i18n.Str("currency", left.Currency))
		action = widgets.Action{ID: "rate", Label: kit.Msg("web.allocate.out.addRate"), Href: "/settings?view=currencies"}
		actionLabel = kit.Msg("web.allocate.out.addRate.label", i18n.Str("currency", left.Currency))
	case allocation.NoInterest:
		row.Detail = i18n.T(ctx, "web.allocate.out.noInterest")
		action = widgets.Action{ID: "interest", Label: kit.Msg("web.allocate.out.addInterest"), Href: "/accounts?edit=" + url.QueryEscape(left.RecordID)}
		actionLabel = kit.Msg("web.allocate.out.addInterest.label", place)
	case allocation.InterestFree:
		row.Detail = i18n.T(ctx, "web.allocate.out.free")
	case allocation.MaybeDebt:
		row.Detail = i18n.T(ctx, "web.allocate.out.maybeDebt", design.Named("debt", left.Debt))
	case allocation.Locked:
		row.Detail = i18n.T(ctx, "web.allocate.out.locked", day(ctx, "day", s, left.Until))
	}
	if s.CanEdit && action.ID != "" {
		action.Variant = kit.Ghost
		row.Actions = []widgets.Action{action}
		row.ActionLabels = []kit.Text{actionLabel}
	}
	return row
}
