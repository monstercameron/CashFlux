// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// atFirst is how many rows a list shows before "more". The kernel puts the largest and the latest first.
const atFirst = 10

// held lists what the accounts hold, by account or from the largest gain to the largest loss. A wide
// list has how many, the price and its day in columns.
func (p *page) held(ctx context.Context, data rx.Getter[sheet], wide bool) h.Node {
	title := kit.Msg("web.investments.held")
	folded := rx.NewEqual(map[string]bool{}, maps.Equal[map[string]bool, map[string]bool])
	sum := func(t *rx.Track) *kernel.Total { total := data(t).Total; return &total }
	groups := func(t *rx.Track) []design.Group {
		s, shut := data(t), folded.Get(t)
		if p.is(byKey, byGain)(t) {
			return []design.Group{{ID: byGain, Title: i18n.T(ctx, "web.investments.byGain"), Rows: gainRows(ctx, s.Page, wide)}}
		}
		out := make([]design.Group, len(s.Accounts))
		for i, account := range s.Accounts {
			out[i] = accountGroup(ctx, account, s.Today, wide)
			out[i].Folded = shut[account.ID]
		}
		return out
	}
	list := design.Rows(ctx, design.RowsOpts{
		Limit: atFirst, Abreast: wide,
		Label: title, Title: title, Total: sum, Groups: groups,
		OnFold: func(id string, shut bool) {
			next := maps.Clone(folded.Peek())
			next[id] = shut
			folded.Set(next)
		},
	})
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(data(t).ByGain) > 1 }, func(ctx context.Context) h.Node {
				return p.segmented(ctx, byKey, "web.investments.by", way{label: kit.Msg("web.investments.by.account")}, way{word: byGain, label: kit.Msg("web.investments.by.gain")})
			})
		},
		func(ctx context.Context) h.Node {
			return note(func(t *rx.Track) string {
				if s := data(t); !s.CanEdit && undated(s.Page) { // the link at the top says it to the others
					return i18n.T(ctx, "web.investments.undated")
				}
				return ""
			})
		},
		func(context.Context) h.Node { return list },
	}})
}

// accountGroup is an account with its holdings, and at the end what they do not explain. Together
// the rows are the balance.
func accountGroup(ctx context.Context, a investments.Account, today time.Time, wide bool) design.Group {
	out := design.Group{ID: a.ID, Title: a.Name, Total: total(a.Balance)}
	switch {
	case !a.Counted:
		out.Note = i18n.T(ctx, "web.investments.leftOut")
	case a.InBase != nil:
		out.Note = i18n.T(ctx, "web.investments.about", i18n.Str("amount", whole(*a.InBase)))
	}
	for _, row := range a.Rows {
		out.Rows = append(out.Rows, heldRow(ctx, row, today, wide))
	}
	if a.Cash != nil && !a.Cash.IsZero() {
		cashRow := design.Row{
			ID:    "cash-" + a.ID,
			Title: i18n.T(ctx, "web.investments.cash"),
			Total: &kernel.Total{Amount: *a.Cash, Missing: a.CashMissing},
		}
		if a.CashNoValue > 0 {
			cashRow.Note = design.Plural(ctx, "web.investments.cash.unpriced", a.CashNoValue)
		}
		out.Rows = append(out.Rows, cashRow)
	}
	return out
}

func gainRows(ctx context.Context, p investments.Page, wide bool) []design.Row {
	rows := make([]design.Row, len(p.ByGain))
	for i, row := range p.ByGain {
		rows[i] = heldRow(ctx, row, p.Today, wide)
		switch several := len(p.Accounts) > 1; {
		case several && !wide:
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: row.Account})
		case several && rows[i].Detail != "":
			rows[i].Detail = i18n.T(ctx, "web.investments.expires.in", design.Named("account", row.Account), i18n.Str("day", design.Day(ctx, row.Expires, p.Today)))
		case several:
			rows[i].Detail = row.Account
		}
	}
	return rows
}

func heldRow(ctx context.Context, r investments.Row, today time.Time, wide bool) design.Row {
	out := design.Row{ID: r.ID, Title: r.Name, Href: openAddress(r.ID)}
	if wide {
		out.Facts = inColumns(ctx, r, today)
		if !r.Expires.IsZero() && !r.Expired && !r.Unclear && !r.Wrong {
			out.Detail = i18n.T(ctx, "web.investments.expires", i18n.Str("day", design.Day(ctx, r.Expires, today)))
		}
	} else {
		out.Facts = countAndPrice(ctx, r, today)
	}
	if r.Value != nil {
		out.Total = total(*r.Value)
	}
	out.Note, out.NoteTone = gained(ctx, r)
	return out
}

// inColumns are how many there are, what one costs, and since when. Every row has all three, so that
// they stand under each other.
func inColumns(ctx context.Context, r investments.Row, today time.Time) []design.Fact {
	cost, since := design.Fact{}, design.Fact{}
	day := func(key string, day time.Time) string {
		return i18n.T(ctx, key, i18n.Str("day", design.Day(ctx, day, today)))
	}
	switch {
	case r.Wrong:
		return []design.Fact{{}, {}, {}}
	case r.Unclear:
	case r.Expired:
		since = design.Fact{Text: day("web.investments.expired", r.Expires), Tone: design.Watch}
	case r.Price == nil:
		cost = design.Fact{Text: i18n.T(ctx, "web.investments.price.none"), Tone: design.Watch}
	default:
		cost.Text = i18n.T(ctx, "web.investments.at.price", i18n.Str("price", price(*r.Price)))
		switch {
		case r.Priced.IsZero(): // said once, in the link at the top
		case r.Old:
			since.Text = day("web.investments.price.old.day", r.Priced)
		default:
			since.Text = day("web.investments.price.day", r.Priced)
		}
	}
	return []design.Fact{{Text: howMany(ctx, r.Shares, r.Unit)}, cost, since}
}

// countAndPrice says the same in a narrow list, and when an option ends. That a price is old is said
// quietly here, and once above the page.
func countAndPrice(ctx context.Context, r investments.Row, today time.Time) []design.Fact {
	count := howMany(ctx, r.Shares, r.Unit)
	switch {
	case r.Wrong:
		return nil
	case r.Unclear:
		return []design.Fact{{Text: count}}
	case r.Expired:
		return []design.Fact{{Text: count}, {Text: i18n.T(ctx, "web.investments.expired", i18n.Str("day", design.Day(ctx, r.Expires, today))), Tone: design.Watch}}
	case r.Price == nil:
		return []design.Fact{{Text: count}, {Text: i18n.T(ctx, "web.investments.price.none"), Tone: design.Watch}}
	}
	cost := price(*r.Price)
	if !r.Priced.IsZero() { // what has no date is said once, above the list
		cost = priced(ctx, r.Price, r.Priced, today)
	}
	out := []design.Fact{{Text: i18n.T(ctx, "web.investments.at", i18n.Str("shares", count), i18n.Str("price", cost))}}
	if r.Old && !r.Priced.IsZero() {
		out = append(out, design.Fact{Text: i18n.T(ctx, "web.investments.price.old")})
	}
	if !r.Expires.IsZero() {
		out = append(out, design.Fact{Text: i18n.T(ctx, "web.investments.expires", i18n.Str("day", design.Day(ctx, r.Expires, today)))})
	}
	return out
}

// undated reports that a price has no date.
func undated(p investments.Page) bool {
	return slices.ContainsFunc(p.Accounts, func(a investments.Account) bool {
		return slices.ContainsFunc(a.Rows, func(r investments.Row) bool { return r.Price != nil && r.Priced.IsZero() })
	})
}

// gained says what a holding gained since it was bought. A gain nobody can know is no gain of zero.
func gained(ctx context.Context, r investments.Row) (string, design.Tone) {
	key, tone := "web.investments.gain.none", design.Plain
	switch {
	case r.Wrong:
		return i18n.T(ctx, "web.investments.wrong.row"), design.Bad
	case r.Unclear:
		return i18n.T(ctx, "web.investments.unclear.row"), design.Watch
	case r.Cost == nil:
		return i18n.T(ctx, "web.investments.gain.noCost"), design.Plain
	case r.Cost.IsZero():
		return i18n.T(ctx, "web.investments.gain.free"), design.Plain
	case r.Gain == nil:
		return "", design.Plain
	case r.Gain.IsPositive():
		key, tone = "web.investments.gain.up", design.Good
	case r.Gain.IsNegative():
		key, tone = "web.investments.gain.down", design.Bad
	}
	args := []i18n.Arg{i18n.Str("amount", exact(*r.Gain))}
	if r.Percent == nil {
		return i18n.T(ctx, key+".amount", args...), tone
	}
	return i18n.T(ctx, key, append(args, i18n.Str("percent", percent(*r.Percent)))...), tone
}
