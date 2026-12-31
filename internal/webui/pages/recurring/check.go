// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The groups of the drawer that start closed.
const (
	weakGroup   = "weak"
	hiddenGroup = "hidden"
)

func riseIn(rev recurring.Review, itemID string) *recurring.PriceRise {
	if i := slices.IndexFunc(rev.Prices, func(r recurring.PriceRise) bool { return r.ItemID == itemID }); i >= 0 {
		return &rev.Prices[i]
	}
	return nil
}

// findingKey returns a deterministic key distinguishing findings that share a Signature.
func findingKey(f recurring.Found, occ int) string {
	base := fmt.Sprintf("%s:%s:%d:%s:%s", f.Signature, f.AccountID, f.Amount.Amount, f.Amount.Currency, f.Rhythm)
	if occ > 0 {
		return fmt.Sprintf("%s:%d", base, occ)
	}
	return base
}

func foundIn(rev recurring.Review, key string) *recurring.Found {
	seen := map[string]int{}
	for _, all := range [][]recurring.Found{rev.Found, rev.Weak} {
		for i := range all {
			base := findingKey(all[i], 0)
			occ := seen[base]
			seen[base] = occ + 1
			if findingKey(all[i], occ) == key {
				return &all[i]
			}
		}
	}
	for _, all := range [][]recurring.Found{rev.Found, rev.Weak} {
		if i := slices.IndexFunc(all, func(f recurring.Found) bool { return f.Signature == key }); i >= 0 {
			return &all[i]
		}
	}
	return nil
}

// check lists what the app noticed, each with what settles it.
func (p *page) check(ctx context.Context) h.Node {
	closed := rx.NewEqual(map[string]bool{}, func(_, _ map[string]bool) bool { return false })
	groups := func(t *rx.Track) []design.Group {
		rev, _ := p.review.Get(t)
		return p.noticed(ctx, p.now(t), rev, closed.Get(t))
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return len(groups(t)) == 0 }, func(ctx context.Context) h.Node {
				return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.recurring.check.none"), HeadingLevel: 3, Compact: true})
			}, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.recurring.check.title"), Groups: groups, OnFold: func(id string, folded bool) {
					now := map[string]bool{id: folded}
					for other, was := range closed.Peek() {
						if other != id {
							now[other] = was
						}
					}
					closed.Set(now)
				}})
			})
		},
		func(ctx context.Context) h.Node {
			return says(ctx, func(t *rx.Track) []design.Sentence {
				if rev, _ := p.review.Get(t); len(rev.Missing) > 0 {
					return []design.Sentence{design.Say("web.recurring.check.missing", design.Word("currencies", design.Listed(ctx, design.Together(rev.Missing))))}
				}
				return nil
			})
		},
	}})
}

func (p *page) noticed(ctx context.Context, s sheet, rev recurring.Review, closed map[string]bool) []design.Group {
	var absent, charging, prices, cards, stopped, found, weak, hidden []design.Row
	day := func(when time.Time) string { return design.Day(ctx, when, s.Today) }
	for _, due := range s.Absent {
		absent = append(absent, p.absentRow(ctx, s, due))
	}
	for _, c := range rev.Charging {
		charging = append(charging, p.still(ctx, s, c))
	}
	for _, r := range rev.Prices {
		prices = append(prices, p.priceRow(ctx, r))
	}
	for _, offer := range rev.CardOffers {
		cards = append(cards, p.cardOfferRow(ctx, s, offer))
	}
	for _, gone := range rev.Stopped {
		row := design.Row{ID: "stopped-" + gone.ItemID, Title: gone.Name, Href: p.href(panel{openVerb, gone.ItemID}),
			Detail: design.Plural(ctx, "web.recurring.check.missed", gone.Missed, i18n.Str("day", day(gone.Last)))}
		if s.CanEdit {
			row.Actions = []widgets.Action{
				{ID: "pause-" + gone.ItemID, Label: kit.Msg("web.recurring.do.pause"), Variant: kit.Outline, OnClick: func() { p.pause(ctx, gone.ItemID, gone.Name, true) }},
				{ID: "cancel-" + gone.ItemID, Label: kit.Msg("web.recurring.do.cancel"), Variant: kit.Ghost, OnClick: func() { p.cancelItem(ctx, gone.ItemID, gone.Name) }},
			}
			row.ActionLabels = []kit.Text{
				kit.Msg("web.recurring.do.pause.for", design.Named("name", gone.Name)),
				kit.Msg("web.recurring.do.cancel.for", design.Named("name", gone.Name)),
			}
		}
		stopped = append(stopped, row)
	}
	seen := map[string]int{}
	for _, f := range rev.Found {
		base := findingKey(f, 0)
		occ := seen[base]
		seen[base] = occ + 1
		found = append(found, p.finding(ctx, s, f, findingKey(f, occ)))
	}
	for _, f := range rev.Weak {
		base := findingKey(f, 0)
		occ := seen[base]
		seen[base] = occ + 1
		weak = append(weak, p.finding(ctx, s, f, findingKey(f, occ)))
	}
	for _, d := range rev.Dismissed {
		row := design.Row{ID: "hidden-" + d.Signature, Title: d.Name}
		if s.CanEdit {
			row.Actions = []widgets.Action{{ID: "again-" + d.Signature, Label: kit.Msg("web.recurring.check.again"), Variant: kit.Ghost, OnClick: func() {
				p.run(ctx, "restore:"+d.Signature, "web.recurring.check.restored", d.Name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Restore(ctx, d.Signature) })
			}}}
			row.ActionLabels = []kit.Text{kit.Msg("web.recurring.check.again.for", design.Named("name", d.Name))}
		}
		hidden = append(hidden, row)
	}
	var out []design.Group
	for _, part := range []struct {
		id   string
		rows []design.Row
	}{{"absent", absent}, {"charging", charging}, {"prices", prices}, {"cards", cards}, {"stopped", stopped}, {"found", found}, {weakGroup, weak}, {hiddenGroup, hidden}} {
		if len(part.rows) > 0 {
			out = append(out, design.Group{ID: part.id, Title: i18n.T(ctx, "web.recurring.check."+part.id), Count: len(part.rows), Rows: part.rows})
		}
	}
	return foldCheckGroups(ctx, out, closed)
}

func foldCheckGroups(ctx context.Context, out []design.Group, closed map[string]bool) []design.Group {
	onlyWeak := len(out) == 1 && out[0].ID == weakGroup
	for i := range out {
		id := out[i].ID
		if fold, set := closed[id]; set {
			out[i].Folded = fold
		} else {
			out[i].Folded = id == hiddenGroup || (id == weakGroup && !onlyWeak)
		}
		if id == weakGroup && onlyWeak {
			out[i].Note = i18n.T(ctx, "web.recurring.check.weakNote")
		}
	}
	return out
}

// absentRow asks about one payment of an income that has not come in.
func (p *page) absentRow(ctx context.Context, s sheet, due recurring.Due) design.Row {
	row := design.Row{ID: "absent-" + keyOf(due), Title: due.Name, Href: p.hrefOf(due), Facts: []design.Fact{{Text: i18n.T(ctx, "web.recurring.fact.late", i18n.Str("day", design.Day(ctx, due.Day, s.Today)))}},
		Total: &kernel.Total{Amount: due.Amount}, Signed: true}
	if s.CanEdit {
		came := p.payAction(ctx, due)
		came.Variant = kit.Outline
		row.Actions = []widgets.Action{came, {ID: "absent-no-" + keyOf(due), Label: kit.Msg("web.recurring.do.absent"), Variant: kit.Ghost, OnClick: func() { p.skip(ctx, due) }}}
		row.ActionLabels = []kit.Text{p.payActionLabel(due), kit.Msg("web.recurring.do.absent.for", design.Named("name", due.Name))}
	}
	return row
}

func (p *page) cardOfferRow(ctx context.Context, s sheet, offer recurring.CardOffer) design.Row {
	row := design.Row{
		ID: "card-" + offer.ItemID, Title: offer.Name, Href: p.href(panel{openVerb, offer.ItemID}),
		Detail: design.Plural(ctx, "web.recurring.check.cardDetail", offer.Count, design.Named("card", offer.Card)),
	}
	if s.CanEdit {
		row.Actions = []widgets.Action{
			{ID: "use-card-" + offer.ItemID, Label: kit.Msg("web.recurring.check.cardUse", design.Named("card", offer.Card)), Variant: kit.Outline, OnClick: func() { p.useCard(ctx, offer) }},
			{ID: "keep-card-" + offer.ItemID, Label: kit.Msg("web.recurring.check.cardKeep"), Variant: kit.Ghost, OnClick: func() { p.dismissCard(ctx, offer) }},
		}
		row.ActionLabels = []kit.Text{
			kit.Msg("web.recurring.check.cardUse.for", design.Named("card", offer.Card), design.Named("name", offer.Name)),
			kit.Msg("web.recurring.check.cardKeep.for", design.Named("name", offer.Name)),
		}
	}
	return row
}

// priceRow is an item that costs more than expected.
func (p *page) priceRow(ctx context.Context, r recurring.PriceRise) design.Row {
	return design.Row{
		ID: "price-" + r.ItemID, Title: r.Name, Href: p.href(panel{priceVerb, r.ItemID}),
		Detail: i18n.T(ctx, "web.recurring.check.price", i18n.Str("new", design.AmountText(r.New)), i18n.Str("old", design.AmountText(r.Old))),
	}
}

// still is a subscription that charges although somebody cancelled it.
func (p *page) still(ctx context.Context, s sheet, c recurring.StillCharging) design.Row {
	var detail string
	dayArg := i18n.Str("day", design.Day(ctx, c.CancelledOn, s.Today))
	if len(c.Total.Missing) > 0 {
		curArg := i18n.Str("currencies", design.Listed(ctx, design.Together(c.Total.Missing)))
		if c.Total.Amount.IsZero() {
			detail = design.Plural(ctx, "web.recurring.check.charged.missing", c.Count, dayArg, curArg)
		} else {
			detail = design.Plural(ctx, "web.recurring.check.charged.without", c.Count, i18n.Str("amount", design.AmountText(c.Total.Amount)), dayArg, curArg)
		}
	} else {
		detail = design.Plural(ctx, "web.recurring.check.charged", c.Count, i18n.Str("amount", design.AmountText(c.Total.Amount)), dayArg)
	}
	key := cmp.Or(c.ItemID, c.Name)
	out := design.Row{ID: "charging-" + key, Title: c.Name, Detail: detail}
	if s.CanEdit {
		out.Actions = []widgets.Action{
			{ID: "todo-" + key, Label: kit.Msg("web.recurring.check.todo"), Variant: kit.Outline, Href: todo(ctx, "web.recurring.todo.charging", c.Name)},
			{ID: "keep-" + key, Label: kit.Msg("web.recurring.do.uncancel"), Variant: kit.Ghost, OnClick: func() { p.uncancel(ctx, key, c.Name) }},
		}
		out.ActionLabels = []kit.Text{
			kit.Msg("web.recurring.check.todo.for", design.Named("name", c.Name)),
			kit.Msg("web.recurring.do.uncancel.for", design.Named("name", c.Name)),
		}
	}
	return out
}

func (p *page) finding(ctx context.Context, s sheet, f recurring.Found, key string) design.Row {
	out := design.Row{ID: "found-" + key, Title: f.Name, Href: p.href(panel{foundVerb, key}), Detail: evidence(ctx, s, f)}
	if s.CanEdit {
		out.Actions = []widgets.Action{
			{ID: "add-" + key, Label: kit.Msg("web.recurring.check.add"), Variant: kit.Outline, OnClick: func() { p.track(ctx, key, f, nil) }},
			{ID: "no-" + key, Label: kit.Msg("web.recurring.check.no"), Variant: kit.Ghost, OnClick: func() { p.dismiss(ctx, f.Signature, f.Name, nil) }},
		}
		out.ActionLabels = []kit.Text{
			kit.Msg("web.recurring.check.add.for", design.Named("name", f.Name)),
			kit.Msg("web.recurring.check.no.for", design.Named("name", f.Name)),
		}
	}
	return out
}

// weekly are the rhythms whose day is one of the week.
var weekly = []recurring.Rhythm{"weekly", "biweekly", recurring.EveryFourWeeks}

// evidence says why the app thinks that something repeats. Only what comes monthly or twice a month names its
// day of the month: over a quarter or a year the day wanders too much to say anything.
func evidence(ctx context.Context, s sheet, f recurring.Found) string {
	args := []i18n.Arg{
		i18n.Str("often", often(ctx, string(f.Rhythm), true)), i18n.Str("amount", size(f.Amount)), i18n.Str("last", design.OnDay(ctx, f.Last, s.Today)),
	}
	key := "web.recurring.seen.times"
	switch {
	case f.Changed:
		key = "web.recurring.seen.changed"
	case slices.Contains(weekly, f.Rhythm):
		wd := ((f.Day % 7) + 7) % 7
		// 2024-01-07 is a Sunday (time.Sunday == 0).
		dayName := design.DateText(time.Date(2024, time.January, 7+wd, 0, 0, 0, 0, time.UTC), design.DayInWeek)
		key, args = "web.recurring.seen.weekDay", append(args, i18n.Str("weekday", dayName))
	case f.Rhythm == twiceAMonth:
		first, second := f.MonthDays.Days()
		if key = "web.recurring.seen.twoDays"; second == recurring.LastDayOfMonth {
			key = "web.recurring.seen.dayAndLast"
		}
		args = append(args, i18n.Int("first", first), i18n.Int("second", second))
	case f.Rhythm == monthly:
		key, args = "web.recurring.seen.monthDay", append(args, i18n.Int("day", f.Day))
	}
	if f.Amount.IsPositive() {
		key += ".in"
	}
	return design.Plural(ctx, key, f.Count, args...)
}

// found shows the payments behind a finding.
func (p *page) found(ctx context.Context, signature string) h.Node {
	s := p.data.Peek()
	f := foundIn(p.review.Peek(), signature)
	if f == nil {
		return design.Gone(ctx, p.close)
	}
	back := func(kernel.Receipt) { p.open(panel{openVerb, checkID}) }
	o := design.RecordOpts{
		Answer: rx.Const([]design.Sentence{design.Say("web.recurring.seen.says", design.Word("evidence", evidence(ctx, s, *f)))}),
		Sections: []design.Section{{Title: kit.Msg("web.recurring.seen.payments"), Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.recurring.seen.payments"), Rows: rx.Const(payments(ctx, s, *f))})
		}}},
	}
	if s.CanEdit {
		o.Main = &widgets.Action{ID: "track", Label: kit.Msg("web.recurring.check.add"), OnClick: func() { p.track(ctx, signature, *f, back) }}
		o.Actions = []widgets.Action{{ID: "dismiss", Label: kit.Msg("web.recurring.check.no"), OnClick: func() { p.dismiss(ctx, f.Signature, f.Name, back) }}}
	}
	return design.Record(ctx, o)
}

func payments(ctx context.Context, s sheet, f recurring.Found) []design.Row {
	out := make([]design.Row, len(f.Charges))
	for i, charge := range f.Charges {
		out[i] = design.Row{
			ID: charge.TransactionID, Title: charge.Payee, Href: transaction(charge.TransactionID),
			Facts: []design.Fact{{Text: design.DayStarts(ctx, charge.Day, s.Today)}}, Total: &kernel.Total{Amount: charge.Amount}, Signed: true,
		}
	}
	return out
}
