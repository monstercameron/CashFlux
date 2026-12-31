// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// evidence shows every budget: those to spend from as bars that fill up, and below them those that
// save up and those without figures. The order is the kernel's.
func (p *plan) evidence(_ context.Context, page rx.Getter[budgets.Page]) h.Node {
	none := func(t *rx.Track) bool { return len(page(t).Budgets) == 0 }
	return h.IfElse(none, func(ctx context.Context) h.Node { return p.empty(ctx, page) }, func(ctx context.Context) h.Node {
		spending := func(t *rx.Track) bool { return len(bars(ctx, page(t))) > 0 }
		others := func(t *rx.Track) bool { return len(p.others(ctx, page(t))) > 0 }
		return stack(ctx,
			func(context.Context) h.Node {
				return h.If(spending, func(ctx context.Context) h.Node { return p.picture(ctx, page) })
			},
			func(context.Context) h.Node {
				return h.If(others, func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.list"), Groups: func(t *rx.Track) []design.Group { return p.others(ctx, page(t)) }})
				})
			})
	})
}

// empty is the page of somebody who has no budgets, or of a member who has none.
func (p *plan) empty(ctx context.Context, now rx.Getter[budgets.Page]) h.Node {
	return h.Key(func(t *rx.Track) bool { return now(t).CanEdit }, func(ctx context.Context, canEdit bool) h.Node {
		page := now(rx.Untracked())
		if !page.StartsOn.IsZero() {
			startsOn, today, from := page.StartsOn, page.Today, page.From
			layout := design.DayFull
			if startsOn.Year() == today.Year() {
				layout = design.DayShort
			}
			return h.Key(design.Tongue(ctx), func(ctx context.Context, _ string) h.Node {
				day := i18n.Str("day", design.DaySaid(startsOn, layout))
				month := i18n.Str("month", design.Month(startsOn))
				actions := []widgets.Action{{
					ID:      "open-starts-month",
					Label:   kit.Msg("web.budgets.empty.openMonth", month),
					Variant: kit.Primary,
					Href:    p.elsewhere("month", startsOn.Format("2006-01")),
				}}
				if canEdit {
					actions = append(actions, widgets.Action{
						ID:      "start-budgets-now",
						Label:   kit.Msg("web.budgets.empty.startNow"),
						Variant: kit.Outline,
						Busy:    p.do.IsBusy,
						OnClick: func() {
							p.do.Run(design.RunOpts{
								Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.StartNow(ctx, from) },
								Done: kit.Msg("web.budgets.empty.started"),
							})
						},
					})
				}
				return design.EmptyState(ctx, widgets.EmptyOpts{
					HeadingLevel: 2,
					Title:        kit.Msg("web.budgets.empty.startsTitle", day),
					Text:         kit.Msg("web.budgets.empty.startsText", month),
					Actions:      actions,
				})
			})
		}
		member := p.view(rx.Untracked()).MemberID
		for _, choice := range page.Members {
			if choice.ID == member {
				return design.EmptyState(ctx, widgets.EmptyOpts{
					HeadingLevel: 2, Title: kit.Msg("web.budgets.empty.member", design.Named("name", choice.Name)),
					Actions: []widgets.Action{{ID: "everyone", Label: kit.Msg("web.budgets.everyone"), Variant: kit.Secondary, OnClick: func() { p.rc.SetQuery(design.MemberKey, "") }}},
				})
			}
		}
		o := widgets.EmptyOpts{HeadingLevel: 2, Title: kit.Msg("web.budgets.empty.title"), Text: kit.Msg("web.budgets.empty.text")}
		if canEdit {
			o.Actions = []widgets.Action{{ID: "add-first", Label: kit.Msg("web.budgets.add"), Variant: kit.Primary, OnClick: func() { p.open(panel{verb: openVerb, id: design.OpenNew}) }}}
		} else {
			o.Title, o.Text = kit.Msg("web.budgets.empty.viewer"), kit.Text{}
		}
		return design.EmptyState(ctx, o)
	})
}

// picture draws the budgets to spend from, all on one scale. A press opens one.
func (p *plan) picture(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID: "budgets", Picture: design.PacePicture(func(t *rx.Track) []design.PaceBar { return bars(ctx, page(t)) }),
		Title: kit.Fn(func(t *rx.Track) string {
			now, look := page(t), 0
			for _, line := range now.Budgets {
				if line.Group() == budgets.NeedsLook {
					look++
				}
			}
			switch {
			case look > 0:
				return design.Plural(ctx, "web.budgets.picture.look", look)
			case now.Phase != budgets.Current:
				return i18n.T(ctx, "web.budgets.picture."+string(now.Phase))
			}
			return i18n.T(ctx, "web.budgets.picture.fine")
		}),
		Note: func(t *rx.Track) []design.Sentence {
			now := page(t)
			out := []design.Sentence{design.Say("web.budgets.picture.scale")}
			if now.Phase == budgets.Current {
				out = append(out, design.Say("web.budgets.picture.dashes"))
			}
			for _, b := range bars(ctx, now) {
				if b.Base.IsPositive() && b.Limit.Amount > b.Base.Amount {
					out = append(out, design.Say("web.budgets.picture.cushion"))
					break
				}
			}
			return out
		},
		Choose: func(id string) { p.open(panel{verb: openVerb, id: id}) }, ChooseLabel: kit.Msg("web.budgets.picture.open"),
	})
}

// bars are the budgets to spend from. The first bar is all of them together, unless there is only one.
func bars(ctx context.Context, page budgets.Page) []design.PaceBar {
	var out []design.PaceBar
	for _, line := range page.Budgets {
		if group := line.Group(); group == budgets.NeedsLook || group == budgets.InOrder {
			says, tone := rowReading(ctx, line)
			out = append(out, design.PaceBar{
				ID: line.ID, Name: line.Name, Sign: signOf(line), Says: says, Tone: tone,
				Note: note(ctx, line, page.Today), Spent: line.Gone(), Limit: line.Limit,
				Base: barBase(line), Elapsed: line.Elapsed,
			})
		}
	}
	if whole := page.Whole; whole != nil && len(out) > 1 {
		out = slices.Insert(out, 0, wholeBar(ctx, *whole, page))
	}
	return out
}

func barBase(line budgets.Line) money.Money {
	if (line.CarriedIn.IsPositive() || line.PoolCovered.IsPositive()) &&
		line.Base.IsPositive() &&
		line.Limit.Amount > line.Base.Amount &&
		line.Base.Currency == line.Limit.Currency {
		return line.Base
	}
	return money.Money{}
}

func wholeBase(whole budgets.Whole, page budgets.Page) money.Money {
	if !page.Planned.Complete() || !page.Planned.Amount.IsPositive() ||
		whole.Limit.Amount.Amount <= page.Planned.Amount.Amount ||
		page.Planned.Amount.Currency != whole.Limit.Amount.Currency {
		return money.Money{}
	}
	for _, line := range page.Budgets {
		if g := line.Group(); g == budgets.NeedsLook || g == budgets.InOrder {
			if line.CarriedIn.IsPositive() || line.PoolCovered.IsPositive() {
				return page.Planned.Amount
			}
		}
	}
	return money.Money{}
}

// wholeID is the bar of all budgets together, which opens nothing.
const wholeID = "all-budgets"

func wholeBar(ctx context.Context, whole budgets.Whole, page budgets.Page) design.PaceBar {
	line := budgets.Line{Standing: whole.Standing, By: whole.By, Left: whole.Left.Amount, Limit: whole.Limit.Amount, PaidByTransfer: whole.PaidByTransfer}
	says, tone := rowReading(ctx, line)
	var notes []string
	if status := standingNote(ctx, whole.Standing); status != "" {
		notes = append(notes, status)
	}
	if paid := paidNote(ctx, whole.PaidByTransfer); paid != "" {
		notes = append(notes, paid)
	}
	return design.PaceBar{ID: wholeID, Whole: true, Name: i18n.T(ctx, "web.budgets.whole.name"), Says: says, Tone: tone,
		Note: strings.Join(notes, "\n"), Spent: whole.Gone(), Limit: whole.Limit.Amount,
		Base: wholeBase(whole, page), Elapsed: whole.Elapsed}
}

// standingNote explains an amber warning bar in words so colour never speaks alone.
func standingNote(ctx context.Context, standing budgets.Standing) string {
	switch standing {
	case budgets.NearlyUsed:
		return i18n.T(ctx, "web.budgets.row.near")
	case budgets.HeadingOver:
		return i18n.T(ctx, "web.budgets.row.pace")
	}
	return ""
}

// signOf is the glyph before the name of a budget. One that counts tags has the tag, so that the names
// line up.
func signOf(line budgets.Line) string { return sign(line.Icon) }

// sign is the glyph of a category, or the one for all that have none, so that the names line up.
func sign(icon string) string { return cmp.Or(icon, "other") }

// note is what the figures of a bar leave open, one short thought per line: how often the budget
// starts again, whose spending it counts, and why it allows what it allows.
func note(ctx context.Context, line budgets.Line, today time.Time) string {
	var out []string
	if status := standingNote(ctx, line.Standing); status != "" {
		out = append(out, status)
	}
	if line.Period != budgets.Monthly {
		out = append(out, i18n.T(ctx, "web.budgets.every."+string(line.Period)))
	}
	if line.OnlyOwner {
		out = append(out, i18n.T(ctx, "web.budgets.limit.owner", design.Named("name", line.OwnerName)))
	}
	if paid := paidNote(ctx, line.PaidByTransfer); paid != "" {
		out = append(out, paid)
	}
	if line.SetAside.IsPositive() {
		out = append(out, i18n.T(ctx, "web.budgets.row.setAside", i18n.Str("amount", design.FullAmount(line.SetAside))))
	}
	if !line.Saving && !line.TrackingOnly {
		switch {
		case line.Limit.Amount < 0:
			out = append(out, i18n.T(ctx, "web.budgets.row.overAtStart"))
		case line.Limit.Amount == 0 && line.CarriedIn.IsNegative():
			out = append(out, i18n.T(ctx, "web.budgets.row.usedAtStart"))
		}
		if line.RolloverMode == budgets.RolloverPool {
			out = append(out, i18n.T(ctx, "web.budgets.row.toPool"))
		}
	}
	if why := allows(ctx, line, today); why != "" {
		out = append(out, why)
	}
	return strings.Join(out, "\n")
}

// paidNote is how much of what is gone was paid by transfer, or nothing.
func paidNote(ctx context.Context, paid money.Money) string {
	if !paid.IsPositive() {
		return ""
	}
	return i18n.T(ctx, "web.budgets.row.paidByTransfer", i18n.Str("amount", design.FullAmount(paid)))
}

// allows says why a budget allows another amount than was set: "$450.00, less $244.80 over in November".
// It includes the year only when it differs from today's year.
func allows(ctx context.Context, line budgets.Line, today time.Time) string {
	var changes []string
	prev := line.From.AddDate(0, -1, 0) // only monthly budgets name it
	month := design.Month(prev)
	if prev.Year() == today.Year() {
		month = design.DateText(prev, design.MonthName)
	}
	before := i18n.Str("month", month)
	add := func(key string, amount money.Money) {
		switch {
		case amount.IsPositive():
			key += "More"
		case amount.IsNegative():
			key += "Less"
		default:
			return
		}
		changes = append(changes, i18n.T(ctx, "web.budgets.limit."+key, i18n.Str("amount", design.FullAmount(amount.Abs())), before))
	}
	carried := "carried"
	if line.Period == budgets.Monthly {
		carried = "month"
	}
	add(carried, line.CarriedIn)
	if line.PoolCovered.IsPositive() {
		changes = append(changes, i18n.T(ctx, "web.budgets.limit.poolMore", i18n.Str("amount", design.FullAmount(line.PoolCovered))))
	}
	otherRaised := line.Raised
	if line.PoolCovered.IsPositive() && line.Raised.Currency == line.PoolCovered.Currency {
		otherRaised = money.New(line.Raised.Amount-line.PoolCovered.Amount, line.Raised.Currency)
	}
	add("raised", otherRaised)
	base := i18n.Str("base", design.FullAmount(line.Base))
	switch len(changes) {
	case 0:
		return ""
	case 1:
		return i18n.T(ctx, "web.budgets.limit.one", base, i18n.Str("first", changes[0]))
	case 2:
		return i18n.T(ctx, "web.budgets.limit.two", base, i18n.Str("first", changes[0]), i18n.Str("second", changes[1]))
	}
	return i18n.T(ctx, "web.budgets.limit.three", base, i18n.Str("first", changes[0]), i18n.Str("second", changes[1]), i18n.Str("third", changes[2]))
}

func (p *plan) others(ctx context.Context, page budgets.Page) []design.Group {
	in := map[budgets.Group][]design.Row{}
	for _, line := range page.Budgets {
		in[line.Group()] = append(in[line.Group()], budgetRow(ctx, line))
	}
	group := func(id budgets.Group) design.Group {
		return design.Group{ID: string(id), Title: i18n.T(ctx, "web.budgets.group."+string(id)), Rows: in[id]}
	}
	return groups(group(budgets.SavingUp), group(budgets.NoFigures))
}

func budgetRow(ctx context.Context, line budgets.Line) design.Row {
	row := design.Row{ID: line.ID, Title: line.Name, Sign: signOf(line), Href: panel{verb: openVerb, id: line.ID}.href()}
	if line.Standing == budgets.Unknown {
		if line.Unusable {
			row.Detail = i18n.T(ctx, "web.budgets.row.unusable")
			return row
		}
		row.Detail = i18n.T(ctx, "web.budgets.row.rate", i18n.Str("currencies", design.Listed(ctx, line.Missing)))
		return row
	}
	row.Detail = progress(ctx, line)
	row.Reading, row.Tone = rowReading(ctx, line)
	row.Meter = meter(ctx, line, row.Tone)
	return row
}

// progress is how much of the amount is used: "$638.00 of $600.00".
func progress(ctx context.Context, line budgets.Line) string {
	return i18n.T(ctx, "web.budgets.row.of."+string(line.Period),
		i18n.Str("spent", design.FullAmount(line.Gone())), i18n.Str("limit", design.FullAmount(line.Limit)))
}

func meter(ctx context.Context, line budgets.Line, tone design.Tone) *design.Meter {
	out := &design.Meter{Percent: line.Percent, Tone: tone, Limit: !line.Saving}
	if line.Elapsed > 0 && line.DaysLeft > 0 {
		out.Marker, out.MarkerText = line.Elapsed, i18n.T(ctx, "web.budgets.row.marker", i18n.Int("day", line.Day), i18n.Int("days", line.Days))
	}
	return out
}

// reading is how a budget stands in a sentence, such as "$38 over".
func reading(ctx context.Context, line budgets.Line) (string, design.Tone) {
	return readingWith(ctx, line, design.AmountText)
}

// rowReading is how a budget stands in a list or bar, with cents so amounts align and match.
func rowReading(ctx context.Context, line budgets.Line) (string, design.Tone) {
	return readingWith(ctx, line, design.FullAmount)
}

func readingWith(ctx context.Context, line budgets.Line, format func(money.Money) string) (string, design.Tone) {
	left := line.LeftAfterTransfer()
	key, amount, tone := "left", left, design.Plain
	switch line.Standing {
	case budgets.OverLimit:
		key, amount, tone = "over", line.By, design.Bad
	case budgets.ShortForBills:
		key, amount, tone = "billsShort", line.By, design.Watch
	case budgets.HeadingOver, budgets.NearlyUsed:
		tone = design.Watch
	case budgets.UsedUp:
		key = "used"
	case budgets.ForBills:
		key = "bills"
		if line.BillsDue.Amount.IsPositive() {
			amount = line.BillsDue.Amount
		}
	case budgets.Ended:
		if key = "ended"; left.IsZero() {
			key = "used"
		}
	case budgets.Planned:
		key, amount = "planned", line.Limit
	case budgets.StillSaving:
		key, amount = "toGo", line.By
	case budgets.Reached:
		key, tone = "reached", design.Good
	case budgets.FellShort:
		key, amount, tone = "short", line.By, design.Watch
	case budgets.Unknown:
		return i18n.T(ctx, "web.budgets.group.unknown"), design.Plain
	}
	return i18n.T(ctx, "web.budgets.row."+key, i18n.Str("amount", format(amount))), tone
}
