// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// adjustment is how the app before this one described a balance correction. It recognizes them in
// the data, so it is no wording of this page.
const adjustment = "Balance adjustment"

// maxChanges is how many changes are listed below net worth, and maxEvidence how many transactions
// each one names.
const (
	maxChanges  = 3
	maxEvidence = 3
)

func (p *home) changesTile(ctx context.Context) design.Tile {
	changes := func(t *rx.Track) dashboard.Changes { c, _ := p.changes.Get(t); return c }
	return design.Tile{
		Title: kit.Fn(func(t *rx.Track) string {
			today := design.Today(ctx)
			return i18n.T(ctx, "web.dashboard.changes.title", i18n.Str("day", design.Day(ctx, dayOf(changes(t).Since, today), today)))
		}),
		Link: &widgets.Action{ID: "caught-up", Label: kit.Msg("web.dashboard.changes.gotIt"), OnClick: func() {
			p.change("web.dashboard.done.caught", p.area.CaughtUp)
		}},
		Says: func(t *rx.Track) *design.Sentence { return sayWorthChange(changes(t)) },
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				list(ctx, "web.dashboard.changes.name", func(t *rx.Track) []design.Row {
					s, _ := p.data.Get(t)
					return changeRows(ctx, s, changes(t))
				}),
				line(ctx, func(t *rx.Track) *design.Sentence { return leftOut(ctx, changes(t).Missing) }))
		},
	}
}

func sayWorthChange(c dashboard.Changes) *design.Sentence {
	if len(c.Items) == 0 || c.Items[0].Kind != dashboard.ChangeWorth {
		return nil
	}
	worth, key := c.Items[0], "web.dashboard.changes.down"
	switch {
	case worth.Up:
		key = "web.dashboard.changes.up"
	case worth.Amount.IsZero():
		key = "web.dashboard.changes.same"
	}
	says := design.Say(key, design.Figure("amount", design.AmountText(worth.Amount), design.Plain))
	return &says
}

// changeRows lists what moved besides net worth, which the sentence above them says.
func changeRows(ctx context.Context, s sheet, c dashboard.Changes) []design.Row {
	var rows []design.Row
	for _, change := range c.Items {
		if change.Kind == dashboard.ChangeWorth || len(rows) == maxChanges {
			continue
		}
		rows = append(rows, changeRow(ctx, s, change))
	}
	return rows
}

func changeRow(ctx context.Context, s sheet, change dashboard.Change) design.Row {
	row := design.Row{ID: string(change.Kind), Total: total(change.Amount), Note: evidence(ctx, change)}
	switch change.Kind {
	case dashboard.ChangeAccount:
		row.Title, row.Href = i18n.T(ctx, "web.dashboard.changes.account", design.Named("account", change.Account)), s.address("/accounts?open=", change.AccountID)
		way := "web.dashboard.changes.less"
		if change.Up {
			way = "web.dashboard.changes.more"
		}
		row.Total, row.Reading = nil, i18n.T(ctx, way, i18n.Str("amount", design.AmountText(change.Amount)))
		row.Note = i18n.T(ctx, "web.dashboard.changes.why",
			i18n.Str("flow", design.AmountText(change.Flow)), i18n.Str("balances", design.AmountText(change.Balances)))
	case dashboard.ChangeCategory:
		row.Title = i18n.T(ctx, "web.dashboard.changes.category", design.Named("category", named(ctx, change.Category)))
	case dashboard.ChangeIncome:
		row.Title, row.Signed, row.Tone = i18n.T(ctx, "web.dashboard.changes.income"), true, design.Good
	case dashboard.ChangeLarge:
		row.Title = i18n.T(ctx, "web.dashboard.changes.large", design.Named("payee", change.Payee))
	case dashboard.ChangePayee:
		row.Title = i18n.T(ctx, "web.dashboard.changes.payee", design.Named("payee", change.Payee))
	}
	return row
}

// evidence names the transactions behind a change.
func evidence(ctx context.Context, change dashboard.Change) string {
	var names []string
	for _, txn := range change.Evidence[:min(maxEvidence, len(change.Evidence))] {
		names = append(names, txn.Label)
	}
	return joined(ctx, names)
}
