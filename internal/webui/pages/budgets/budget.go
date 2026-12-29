// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// buttons decides which actions a budget has. While it stays the same the drawer is only updated.
type buttons struct {
	id                                 string
	stamp                              kernel.Stamp
	from, to                           time.Time
	edit, move, release                bool
	target, paused, repeats, saves, on bool
	carried, noRate                    bool
	hasPastMonth, ended                bool
	usual                              string
	usualAmount                        money.Money
}

func (p *plan) buttons(why budgets.Why, edit bool) buttons {
	line := why.Line
	on := line.Standing != budgets.Unknown
	out := buttons{
		id: line.ID, stamp: line.Stamp, from: line.From, to: line.To, edit: edit, saves: line.Saving, release: why.CanRelease,
		move:   edit && (line.Standing == budgets.OverLimit || line.Standing == budgets.ShortForBills),
		target: why.Form.Target.Kind != budgets.NoTarget, paused: !why.Form.PausedUntil.IsZero(), repeats: why.Form.StandingCover,
		on: on && !why.Ended, carried: why.Form.CarryOver && !line.CarriedIn.IsZero(),
		noRate:       line.Standing == budgets.Unknown && !line.Unusable && len(line.Missing) > 0,
		hasPastMonth: why.HasPastMonth, ended: why.Ended,
	}
	out.edit = edit && !why.Ended
	out.move = out.edit && (line.Standing == budgets.OverLimit || line.Standing == budgets.ShortForBills)
	if out.edit && why.OfferUsual && why.Usual != nil {
		out.usualAmount = *why.Usual
		out.usual = design.AmountText(*why.Usual)
	}
	return out
}

func (p *plan) setToUsual(ctx context.Context, why budgets.Why, amount money.Money) {
	draft := why.Form.Draft
	draft.Amount = amount
	draft.Day = p.asked(rx.Untracked()).day
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return p.area.Edit(ctx, budgets.Edit{Draft: draft, Stamp: why.Form.Stamp})
		},
		Done: kit.Lit(i18n.T(ctx, "web.budgets.open.setUsualDone", i18n.Str("amount", design.AmountText(amount)))),
	})
}

// budget is one budget to read: how it stands and why, where the money went, and what it is for.
func (p *plan) budget(ctx context.Context) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) budgets.Why { return open(t).why }
	phone := design.DrawerNarrow(ctx)
	section := func(key string, when func(budgets.Why) bool, body func(context.Context, rx.Getter[budgets.Why]) h.Node) design.Section {
		return design.Section{
			Title: kit.Msg("web.budgets.open." + key), When: func(t *rx.Track) bool { return when(now(t)) },
			Body: func(ctx context.Context) h.Node { return body(ctx, now) },
		}
	}
	known := func(why budgets.Why) bool { return why.Line.Standing != budgets.Unknown }
	return h.Key(func(t *rx.Track) buttons {
		page, ok := p.data.Get(t)
		edit := p.canEdit()
		if ok {
			edit = page.CanEdit
		}
		return p.buttons(now(t), edit)
	}, func(ctx context.Context, can buttons) h.Node {
		opts := design.RecordOpts{
			Answer: func(t *rx.Track) []design.Sentence { return p.story(ctx, now(t)) },
			Sections: []design.Section{
				section("now", known, func(ctx context.Context, now rx.Getter[budgets.Why]) h.Node { return p.thisPeriod(ctx, now, can.edit) }),
				{
					Title:  kit.Msg("web.budgets.open.shops"),
					Action: p.shopsAction(ctx, can, now),
					When:   func(t *rx.Track) bool { return len(now(t).Shops) > 0 },
					Body:   func(ctx context.Context) h.Node { return p.shops(ctx, now, phone) },
				},
				section("bills", func(why budgets.Why) bool { return len(why.Line.Bills) > 0 }, func(ctx context.Context, now rx.Getter[budgets.Why]) h.Node { return p.bills(ctx, now, phone) }),
				{
					Title: kit.Msg("web.budgets.open.earlier"),
					Note: func(t *rx.Track) string {
						avg := now(t).EarlierAverage
						if avg == nil {
							return ""
						}
						return i18n.T(ctx, "web.budgets.open.average", i18n.Str("amount", design.AmountText(*avg)))
					},
					When: func(t *rx.Track) bool { return len(now(t).Earlier) > 0 },
					Body: func(ctx context.Context) h.Node { return p.earlier(ctx, now, phone) },
				},
				section("about", func(budgets.Why) bool { return true }, p.about),
			},
			More: p.rarer(ctx, can),
		}
		edit := widgets.Action{ID: "edit", Label: kit.Msg("web.budgets.open.edit"), OnClick: func() { p.open(panel{verb: editVerb, id: can.id}) }}
		move := widgets.Action{ID: "move", Label: kit.Msg("web.budgets.row.move"), OnClick: func() { p.open(panel{verb: coverVerb, id: can.id}) }}
		addRate := widgets.Action{ID: "add-rate", Label: kit.Msg("web.budgets.alert.rate.add"), Href: "/settings?view=currencies"}
		switch {
		case can.edit && can.noRate:
			opts.Main, opts.Actions = &addRate, []widgets.Action{edit}
		case can.move:
			opts.Main, opts.Actions = &move, []widgets.Action{edit}
		case can.edit:
			if opts.Main = &edit; can.on {
				opts.Actions = []widgets.Action{move}
			}
		}
		if can.usual != "" {
			opts.Actions = append(opts.Actions, widgets.Action{
				ID:    "set-usual",
				Label: kit.Lit(i18n.T(ctx, "web.budgets.open.setUsual", i18n.Str("amount", can.usual))),
				OnClick: func() {
					p.setToUsual(ctx, now(rx.Untracked()), can.usualAmount)
				},
			})
		}
		return design.Record(ctx, opts)
	})
}

// story is how the budget stands and what brought it there.
func (p *plan) story(ctx context.Context, why budgets.Why) []design.Sentence {
	line := why.Line
	if line.Standing == budgets.Unknown {
		if line.Unusable {
			return []design.Sentence{design.Say("web.budgets.row.unusable")}
		}
		return []design.Sentence{design.Say("web.budgets.answer.unknown", design.Word("currencies", design.Listed(ctx, line.Missing)))}
	}
	text, tone := reading(ctx, line)
	figure := design.Figure("reading", text, tone)
	var out []design.Sentence
	switch {
	case line.Day == 0: // not running
		out = append(out, design.Say("web.budgets.open.reading", figure))
	case line.DaysLeft == 0:
		out = append(out, design.Say("web.budgets.open.last", figure))
	default:
		out = append(out, design.SayCount("web.budgets.open.days", line.DaysLeft, figure))
	}
	if line.PerDay.IsPositive() && line.DaysLeft > 0 {
		key := "web.budgets.open.perDay"
		if line.BillsDue.Amount.IsPositive() {
			key = "web.budgets.open.perDay.bills"
		}
		out = append(out, design.Say(key, design.Word("amount", design.AmountText(line.PerDay)), design.Word("day", design.Day(ctx, line.To, p.today(rx.Untracked())))))
	}
	out = append(append(out, p.cause(ctx, why)...), freed(ctx, why.Freed)...)
	if why.Ended {
		out = append(out, design.Say("web.budgets.open.ended"))
	}
	return out
}

// freed says what became of the money for bills that stopped.
func freed(ctx context.Context, bills []budgets.Bill) []design.Sentence {
	var out []design.Sentence
	for _, bill := range bills {
		key, name := "web.budgets.open.freed", bill.Name
		if bill.Amount.IsNegative() {
			key = "web.budgets.open.paidAhead"
		}
		if name == "" {
			name = i18n.T(ctx, "web.budgets.open.aBill")
		}
		out = append(out, design.Say(key, design.Word("amount", design.AmountText(bill.Amount.Abs())), design.Word("bill", name)))
	}
	return out
}

// cause says why a budget is over or will be, when the figures name a reason.
func (p *plan) cause(ctx context.Context, why budgets.Why) []design.Sentence {
	key := "web.budgets.why." + string(why.Reason)
	switch why.Reason {
	case budgets.OneShop:
		if len(why.Shops) > 0 && why.Shops[0].Name != "" {
			return []design.Sentence{design.Say(key, design.Word("shop", why.Shops[0].Name), design.Word("amount", design.AmountText(why.Shops[0].Amount)))}
		}
	case budgets.MoreOften:
		return []design.Sentence{design.SayCount(key, why.Payments, design.Word("before", design.CountText(why.PreviousPayments)))}
	case budgets.Pricier:
		return []design.Sentence{design.Say(key, design.Word("amount", design.AmountText(why.Average)), design.Word("before", design.AmountText(why.PreviousAverage)))}
	case budgets.TooFast:
		return []design.Sentence{design.Say(key, design.Word("amount", design.AmountText(why.By)), design.Word("day", design.Day(ctx, why.Line.To, p.today(rx.Untracked()))))}
	case budgets.NoSingleCause:
		return []design.Sentence{design.SayCount(key, why.Payments)}
	case budgets.SetAsideForLater:
		return []design.Sentence{design.Say(key, design.Word("amount", design.AmountText(why.Line.SetAside)))}
	case budgets.BillsPaidByTransfer:
		var names []string
		for _, bill := range why.TransferBills {
			if bill.Name != "" {
				names = append(names, bill.Name)
			}
		}
		if len(names) == 0 {
			return []design.Sentence{design.Say(key+".zero", design.Word("amount", design.AmountText(why.Line.PaidByTransfer)))}
		}
		return []design.Sentence{design.SayCount(key, len(names),
			design.Word("bills", design.Listed(ctx, names)),
			design.Word("amount", design.AmountText(why.Line.PaidByTransfer)))}
	}
	return nil
}

// fact is a line of a list of facts.
func fact(key, value string) design.FactItem {
	return design.FactItem{Term: kit.Msg("web.budgets." + key), Value: value}
}

// whyKey formats a budget explanation using value semantics so freshly allocated
// pointer fields on an unchanged re-read do not remount the facts list.
func whyKey(why budgets.Why) string {
	hasPrev := why.Line.Previous != nil
	var prev budgets.Previous
	if hasPrev {
		prev = *why.Line.Previous
	}
	why.Line.Previous = nil

	hasAvg := why.EarlierAverage != nil
	var avg money.Money
	if hasAvg {
		avg = *why.EarlierAverage
	}
	why.EarlierAverage = nil

	hasUsual := why.Usual != nil
	var usual money.Money
	if hasUsual {
		usual = *why.Usual
	}
	why.Usual = nil

	hasGoal := why.Goal != nil
	var goal budgets.Choice
	if hasGoal {
		goal = *why.Goal
	}
	why.Goal = nil

	return fmt.Sprint(why, hasPrev, prev, hasAvg, avg, hasUsual, usual, hasGoal, goal)
}

// facts draws a list of facts anew when one of them changes.
func facts(now rx.Getter[budgets.Why], of func(context.Context, budgets.Why) []design.FactItem) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Rewritten(ctx, func(t *rx.Track) string { return whyKey(now(t)) }, func(ctx context.Context) h.Node {
			return design.Facts(ctx, of(ctx, now(rx.Untracked())))
		})
	}
}

func (p *plan) thisPeriod(ctx context.Context, now rx.Getter[budgets.Why], canEdit bool) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.open.now"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				line := now(t).Line
				text, tone := reading(ctx, line)
				return []design.Row{{ID: "now", Title: progress(ctx, line), Reading: text, Detail: standingNote(ctx, line.Standing), Tone: tone, Meter: meter(ctx, line, tone)}}
			}})
		},
		facts(now, amounts),
		func(ctx context.Context) h.Node { return p.carryStartNotice(ctx, now, canEdit) },
	}})
}

type carryStartDraft struct{ Day time.Time }

// carryStartNotice tells people when no RolloverStart was recorded and lets them pick a start day.
func (p *plan) carryStartNotice(ctx context.Context, now rx.Getter[budgets.Why], canEdit bool) h.Node {
	picking := rx.New(false)
	assumed := func(t *rx.Track) bool { return now(t).Line.CarryStartAssumed }
	return h.If(assumed, func(ctx context.Context) h.Node {
		note := func(t *rx.Track) string {
			line := now(t).Line
			var label string
			if !line.CarryAssumedFrom.IsZero() && !line.CarryAssumedTo.IsZero() {
				label = p.span(ctx, line.Period, budgets.PastPeriod{From: line.CarryAssumedFrom, To: line.CarryAssumedTo})
			} else {
				label = design.DateText(line.From.AddDate(0, -1, 0), design.MonthName)
			}
			return i18n.T(ctx, "web.budgets.open.carryAssumed", i18n.Str("month", label))
		}
		items := []func(context.Context) h.Node{
			func(context.Context) h.Node { return h.P(h.Text(note)) },
		}
		if canEdit {
			items = append(items, func(ctx context.Context) h.Node {
				return h.IfElse(picking.Get, func(ctx context.Context) h.Node {
					line := now(rx.Untracked()).Line
					initial := line.CarryAssumedFrom
					if initial.IsZero() {
						initial = line.From
					}
					return design.Editor(ctx, design.EditorOpts[carryStartDraft]{
						Initial:   carryStartDraft{Day: initial},
						SaveLabel: kit.Msg("web.budgets.open.carrySave"),
						Saved:     kit.Msg("web.budgets.open.carrySaved"),
						Close:     func() { picking.Set(false) },
						Fields: func(m *validate.TypedForm[carryStartDraft]) []widgets.FormField[carryStartDraft] {
							field := widgets.Field{Name: "carryDay", Label: kit.Msg("web.budgets.open.carryDay")}
							return []widgets.FormField[carryStartDraft]{
								design.DayInput(m, field, func(d carryStartDraft) time.Time { return d.Day }, func(d *carryStartDraft, v time.Time) { d.Day = v }),
							}
						},
						Save: func(ctx context.Context, d carryStartDraft) (kernel.Receipt, error) {
							return p.area.StartCarryOver(ctx, line.ID, d.Day)
						},
					})
				}, func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common:  kit.Common{ID: "carry-start-choose", Size: kit.SizeSm},
						Label:   kit.Msg("web.budgets.open.carryChoose"),
						Variant: kit.Ghost,
						OnClick: func() { picking.Set(true) },
					})
				})
			})
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: items})
	})
}

// amounts are the parts of what a budget allows. One that is only its set amount shows just that.
func amounts(ctx context.Context, why budgets.Why) []design.FactItem {
	line := why.Line
	out := []design.FactItem{fact("open.base", design.FullAmount(line.Base))}
	if !line.CarriedIn.IsZero() {
		term := carriedTerm(ctx, line)
		out = append(out, design.FactItem{Term: kit.Lit(term), Value: design.FullAmount(line.CarriedIn.Abs())})
	}
	add := func(key string, amount money.Money) {
		if !amount.IsZero() {
			out = append(out, fact(key, design.FullAmount(amount)))
		}
	}
	add("open.raised", line.Raised)
	add("open.fromGoals", line.FromGoals)
	add("open.paidByTransfer", line.PaidByTransfer)
	add("open.forLater", line.SetAside)
	return out
}

func carriedTerm(ctx context.Context, line budgets.Line) string {
	month := design.DateText(line.From.AddDate(0, -1, 0), design.MonthName)
	switch {
	case line.CarriedIn.IsNegative() && line.Period == budgets.Monthly:
		return i18n.T(ctx, "web.budgets.open.carriedOverMonth", i18n.Str("month", month))
	case line.CarriedIn.IsNegative():
		return i18n.T(ctx, "web.budgets.open.carriedOver")
	case line.Period == budgets.Monthly:
		return i18n.T(ctx, "web.budgets.open.carriedLeftMonth", i18n.Str("month", month))
	}
	return i18n.T(ctx, "web.budgets.open.carriedLeft")
}

func (p *plan) shopsAction(ctx context.Context, can buttons, now rx.Getter[budgets.Why]) *widgets.Action {
	action := &widgets.Action{
		ID:      "all-transactions",
		Variant: kit.Ghost,
		Href:    pageOf("/transactions", "budget", can.id, "from", can.from.Format(time.DateOnly), "to", can.to.Format(time.DateOnly)),
		Label: kit.Fn(func(t *rx.Track) string {
			count := now(t).Payments
			if count == 0 {
				return i18n.T(ctx, "web.budgets.open.all.zero")
			}
			return i18n.Plural(ctx, "web.budgets.open.all", float64(count), design.Count("count", count))
		}),
	}
	// Set ArrowRight explicitly so singular and plural labels in every language (e.g. Spanish "Los N movimientos") keep their arrow.
	action.Leading = func(ctx context.Context) h.Node {
		return glyph.Glyph(ctx, glyph.Opts{Symbol: glyph.ArrowRight, Decorative: true, Inline: true, Anim: glyph.AnimSpecial, Trigger: glyph.OnHover})
	}
	return action
}

func (p *plan) shops(ctx context.Context, now rx.Getter[budgets.Why], phone rx.Getter[bool]) h.Node {
	rows := func(asTable bool) rx.Getter[[]design.Row] {
		return func(t *rx.Track) []design.Row {
			why := now(t)
			var out []design.Row
			for i, shop := range why.Shops {
				name := shop.Name
				if name == "" {
					name = i18n.T(ctx, "web.budgets.open.nameless")
				}
				factText := i18n.T(ctx, "web.budgets.open.latest", i18n.Str("day", design.Day(ctx, shop.Last, p.today(rx.Untracked()))))
				if asTable {
					factText = design.DayStarts(ctx, shop.Last, p.today(rx.Untracked()))
				}
				row := design.Row{ID: strconv.Itoa(i), Title: name, Total: &kernel.Total{Amount: shop.Amount},
					Facts: []design.Fact{{Text: factText}}}
				if shop.Name != "" {
					row.Href = pageOf("/transactions", "budget", why.Line.ID, "shop", shop.Name,
						"from", why.Line.From.Format(time.DateOnly), "to", why.Line.To.Format(time.DateOnly))
				}
				out = append(out, row)
			}
			return out
		}
	}
	return h.IfElse(phone,
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.open.shops"), Plain: true, Rows: rows(false)})
		},
		func(ctx context.Context) h.Node {
			return design.RecordTable(ctx, design.RecordTableOpts{
				Plain: true,
				Label: kit.Msg("web.budgets.open.shops"),
				Rows:  rows(true),
				Columns: []design.RecordColumn{
					{ID: "shop", Title: kit.Msg("web.budgets.col.shop"), Part: design.NamePart},
					{ID: "latest", Title: kit.Msg("web.budgets.col.latest"), Part: design.FactPart, Fact: 0, Short: true},
					{ID: "amount", Title: kit.Msg("web.budgets.col.amount"), Part: design.FigurePart},
				},
			})
		})
}

// interestIn says why a bill counts less than it asks for, or more. It is empty when it counts what it asks for.
func interestIn(ctx context.Context, bill budgets.Bill) string {
	switch {
	case bill.Interest.IsPositive():
		return i18n.T(ctx, "web.budgets.open.interest", i18n.Str("amount", design.AmountText(bill.Interest)))
	case bill.Interest.IsNegative():
		return i18n.T(ctx, "web.budgets.open.interestBack", i18n.Str("amount", design.AmountText(bill.Interest.Neg())))
	}
	return ""
}

func setAsideNote(ctx context.Context, bill budgets.Bill) string {
	return i18n.T(ctx, "web.budgets.open.setAside", i18n.Str("amount", design.AmountText(bill.Whole)))
}

func (p *plan) bills(ctx context.Context, now rx.Getter[budgets.Why], phone rx.Getter[bool]) h.Node {
	rows := func(asTable bool) rx.Getter[[]design.Row] {
		return func(t *rx.Track) []design.Row {
			var out []design.Row
			for i, bill := range now(t).Line.Bills {
				row := design.Row{ID: strconv.Itoa(i), Title: bill.Name, Href: pageOf("/recurring", design.OpenKey, bill.RecurringID), Total: &kernel.Total{Amount: bill.Amount}}
				if asTable {
					row.Facts = []design.Fact{{Text: design.DayStarts(ctx, bill.Due, p.today(rx.Untracked()))}}
					if bill.SetAside {
						row.Note = setAsideNote(ctx, bill)
					}
					if text := interestIn(ctx, bill); text != "" {
						row.Note = text
					}
				} else {
					row.Facts = []design.Fact{{Text: i18n.T(ctx, design.Passed("web.budgets.open.due", bill.Due, p.today(rx.Untracked())), i18n.Str("day", design.Day(ctx, bill.Due, p.today(rx.Untracked()))))}}
					if bill.SetAside {
						row.Facts = append(row.Facts, design.Fact{Text: setAsideNote(ctx, bill)})
					}
					if text := interestIn(ctx, bill); text != "" {
						row.Facts = append(row.Facts, design.Fact{Text: text})
					}
				}
				out = append(out, row)
			}
			return out
		}
	}
	return h.IfElse(phone,
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.open.bills"), Plain: true, Rows: rows(false)})
		},
		func(ctx context.Context) h.Node {
			return design.RecordTable(ctx, design.RecordTableOpts{
				Plain: true,
				Label: kit.Msg("web.budgets.open.bills"),
				Rows:  rows(true),
				Columns: []design.RecordColumn{
					{ID: "bill", Title: kit.Msg("web.budgets.col.bill"), Part: design.NamePart},
					{ID: "due", Title: kit.Msg("web.budgets.col.due"), Part: design.FactPart, Fact: 0, Short: true},
					{ID: "amount", Title: kit.Msg("web.budgets.col.amount"), Part: design.FigurePart},
				},
			})
		})
}

func (p *plan) earlier(ctx context.Context, now rx.Getter[budgets.Why], phone rx.Getter[bool]) h.Node {
	rows := func(asTable bool) rx.Getter[[]design.Row] {
		return func(t *rx.Track) []design.Row {
			why := now(t)
			var out []design.Row
			for i, past := range why.Earlier {
				format := design.AmountText
				if asTable {
					format = design.FullAmount
				}
				spent, limit := format(past.Spent), format(past.Limit)
				row := design.Row{
					ID:    strconv.Itoa(i),
					Title: p.span(ctx, why.Line.Period, past),
					Href:  pageOf("/transactions", "budget", why.Line.ID, "from", past.From.Format(time.DateOnly), "to", past.To.Format(time.DateOnly)),
				}
				if asTable {
					row.Facts = []design.Fact{{Text: spent}, {Text: limit}}
				} else {
					row.Detail = i18n.T(ctx, "web.budgets.row.of.monthly", i18n.Str("spent", spent), i18n.Str("limit", limit))
				}
				key, amount := "left", past.Left
				switch {
				case why.Line.Saving && amount.IsPositive():
					key = "short"
				case why.Line.Saving:
					key = "reached"
				case amount.IsZero():
					key = "used"
				case amount.IsNegative():
					key, amount, row.Tone = "over", amount.Abs(), design.Bad
				}
				row.Reading = i18n.T(ctx, "web.budgets.row."+key, i18n.Str("amount", format(amount)))
				out = append(out, row)
			}
			return out
		}
	}
	return h.IfElse(phone,
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.open.earlier"), Plain: true, Rows: rows(false)})
		},
		func(ctx context.Context) h.Node {
			return design.RecordTable(ctx, design.RecordTableOpts{
				Plain: true,
				Label: kit.Msg("web.budgets.open.earlier"),
				Rows:  rows(true),
				Columns: []design.RecordColumn{
					{ID: "period", Title: kit.Msg("web.budgets.col.period"), Part: design.NamePart},
					{ID: "spent", Title: kit.Msg("web.budgets.col.spent"), Part: design.FactPart, Fact: 0, Numeric: true},
					{ID: "limit", Title: kit.Msg("web.budgets.col.limit"), Part: design.FactPart, Fact: 1, Numeric: true},
					{ID: "left", Title: kit.Msg("web.budgets.col.left"), Part: design.FigurePart},
				},
			})
		})
}

// span names the days of a period: a month by its name, others from their first to their last day.
func (p *plan) span(ctx context.Context, period budgets.Period, past budgets.PastPeriod) string {
	if period == budgets.Monthly {
		return design.Month(past.From)
	}
	today := p.today(rx.Untracked())
	return i18n.T(ctx, "web.budgets.open.span", i18n.Str("from", design.DayStarts(ctx, past.From, today)), i18n.Str("to", design.DayAlone(ctx, past.To, today)))
}
