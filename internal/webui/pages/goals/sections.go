// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// stands says how far a goal is, and in a second sentence what comes of it.
func (p *page) stands(ctx context.Context, g goals.Goal) []design.Sentence {
	day := func(name string, day time.Time) design.Part { return design.Word(name, design.Day(ctx, day, g.Today)) }
	parts := []design.Part{
		design.Word("goal", g.Name), design.Figure("amount", textOf(g.Have), design.Plain), amountPart("target", g.Target), amountPart("monthly", g.Monthly),
		amountPart("left", g.Left), amountPart("over", g.Over), amountPart("later", g.Later), amountPart("used", g.Used), design.Word("month", monthOf(g.Finish)), day("day", g.Day), day("until", g.PausedUntil), day("finished", g.FinishedOn),
	}
	say := func(key string) design.Sentence { return design.Say("web.goals.open."+key, parts...) }
	var out []design.Sentence
	switch {
	case g.Standing == goals.Unknown:
		return []design.Sentence{design.Say("web.goals.row.rate", design.Word("currencies", strings.Join(g.Missing, i18n.T(ctx, "web.goals.sep"))))}
	case g.Pays != nil:
		out = append(out, say("paid"))
	case g.Measure == goals.Money:
		out = append(out, say("has"))
	case g.Measure == goals.Once:
	default:
		out = append(out, design.Sentence{Key: "web.goals.open." + string(g.Measure), Count: g.Count, Plural: true, Parts: append(parts, count("done", g.Done))})
	}
	switch key := next(g); {
	case key == "track" && g.Later != nil:
		out = append(out, say("track."+usedOr(g)))
	case key != "" && g.Later != nil:
		out = append(out, say(key), say(usedOr(g)))
	case key != "":
		out = append(out, say(key))
	case g.Later != nil:
		out = append(out, say(usedOr(g)))
	}
	out = append(out, byBills(g.Row)...)
	if g.Form.Growth != nil && g.Pays == nil && !g.Finish.IsZero() {
		out = append(out, design.Say("web.goals.open.growth", design.Word("percent", design.Percent(*g.Form.Growth))))
		out = append(out, flat(g.Flat)...)
	}
	if g.Bill != nil {
		out = append(out, design.Say("web.goals.open.bill", design.Word("bill", g.Bill.Name)))
	}
	return out
}

// usedOr picks the reason why the later months ask for another amount: money was spent, or came back.
func usedOr(g goals.Goal) string {
	if g.Used != nil && g.Used.IsNegative() {
		return "back"
	}
	return "spent"
}

// flat says what a month takes without the growth that was hoped for, when that is more.
func flat(amount *money.Money) []design.Sentence {
	if amount == nil {
		return nil
	}
	return []design.Sentence{design.Say("web.goals.open.flat", amountPart("flat", amount))}
}

// next picks the sentence about what comes of a goal. A goal that is late or behind has its concern
// for that.
func next(g goals.Goal) string {
	switch g.Standing {
	case goals.Finished:
		if g.FinishedOn.IsZero() {
			return "finishedOnce"
		}
		return "finished"
	case goals.Reached:
		switch {
		case g.Pays != nil:
			return ""
		case g.Over != nil:
			return "over"
		case g.Measure != goals.Money:
			return "done"
		}
		return "reached"
	case goals.Paused:
		switch {
		case g.Monthly == nil:
			return "pausedOnly"
		case g.Pays != nil:
			return "pausedDebt" // interest and payments of the pause can change it
		}
		return "paused"
	case goals.Late, goals.Behind:
		return ""
	}
	switch {
	case g.Measure == goals.Once && g.Day.IsZero():
		return "notDone"
	case g.Measure != goals.Money && g.Day.IsZero():
		return ""
	case g.Measure != goals.Money:
		return "by"
	case billsAlone(g.Row):
		return "" // byBills says it
	case g.Monthly == nil:
		return "noPlan"
	case g.Standing == goals.OnTrack:
		return "track"
	case g.Finish.IsZero():
		return ""
	}
	return "finish"
}

func monthOf(day time.Time) string {
	if day.IsZero() {
		return ""
	}
	return design.Month(day)
}

func (p *page) sections(ctx context.Context, now rx.Getter[goals.Goal]) []design.Section {
	titled := func(title kit.Text, when func(goals.Goal) bool, body func(context.Context) h.Node) design.Section {
		return design.Section{Title: title, When: func(t *rx.Track) bool { return when(now(t)) }, Body: body}
	}
	section := func(key string, when func(goals.Goal) bool, body func(context.Context) h.Node) design.Section {
		return titled(kit.Msg("web.goals."+key), when, body)
	}
	id := now(rx.Untracked()).ID
	return []design.Section{
		section("photo", func(g goals.Goal) bool { return g.PhotoID != "" && p.read != nil }, func(ctx context.Context) h.Node { return p.photo(ctx, now) }),
		section("asks.title", func(g goals.Goal) bool { return g.CanEdit && g.Asks != nil }, func(ctx context.Context) h.Node { return p.question(ctx, now) }),
		titled(wording(ctx, now, "web.goals.past"), func(g goals.Goal) bool { return len(g.Past) > 1 }, func(ctx context.Context) h.Node { return trend(ctx, now) }),
		section("debt", func(g goals.Goal) bool { return g.Pays != nil }, func(ctx context.Context) h.Node { return owed(ctx, now) }),
		section("where", func(g goals.Goal) bool { return len(g.Places) > 0 && g.Pays == nil }, func(ctx context.Context) h.Node { return p.where(ctx, now) }),
		section("try", func(g goals.Goal) bool {
			return g.CanEdit && g.Bill == nil && g.Left != nil && g.Standing != goals.Paused && g.Standing != goals.Finished
		}, func(ctx context.Context) h.Node { return p.trying(ctx, now) }),
		section("steps", func(g goals.Goal) bool { return len(g.Steps) > 0 || g.OpenSteps > 0 }, func(ctx context.Context) h.Node { return steps(ctx, now, id) }),
		titled(wording(ctx, now, "web.goals.log"), func(g goals.Goal) bool { return len(g.Entries) > 0 }, func(ctx context.Context) h.Node { return p.log(ctx, now) }),
		section("details", func(g goals.Goal) bool { return len(detailsOf(ctx, g)) > 0 }, func(ctx context.Context) h.Node { return details(ctx, now) }),
	}
}

// trend draws how the goal grew and how it goes on, titled with where that leads.
func trend(ctx context.Context, now rx.Getter[goals.Goal]) h.Node {
	points := func(pick func(goals.Goal) []goals.DayAmount) rx.Getter[[]design.DayAmount] {
		return func(t *rx.Track) []design.DayAmount {
			from := pick(now(t))
			out := make([]design.DayAmount, len(from))
			for i, point := range from {
				out[i] = design.DayAmount(point)
			}
			return out
		}
	}
	return design.Trend(ctx, design.TrendOpts{
		Title: kit.Fn(func(t *rx.Track) string {
			g := now(t)
			if g.Finish.IsZero() || len(g.Ahead) == 0 {
				return i18n.T(ctx, "web.goals.past.months")
			}
			return i18n.T(ctx, "web.goals.past.finish", with("month", monthOf(g.Finish)))
		}),
		Name: wording(ctx, now, "web.goals.past.name"), OtherName: kit.Msg("web.goals.past.plan"),
		Past:     points(func(g goals.Goal) []goals.DayAmount { return g.Past }),
		Expected: points(func(g goals.Goal) []goals.DayAmount { return g.Ahead }),
		Other:    points(func(g goals.Goal) []goals.DayAmount { return g.Needed }),
	})
}

// where lists the places the money is in.
func (p *page) where(ctx context.Context, now rx.Getter[goals.Goal]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.goals.where"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		g := now(t)
		out := make([]design.Row, len(g.Places))
		for i, place := range g.Places {
			out[i] = design.Row{ID: place.AccountID, Title: place.Account, Href: linkTo("/accounts", design.OpenKey, place.AccountID), Total: &kernel.Total{Amount: place.Amount}}
			if place.AccountID != "" {
				continue
			}
			out[i].ID, out[i].Title, out[i].Href = loose, i18n.T(ctx, "web.goals.place.loose"), ""
			if g.CanEdit && g.Standing != goals.Finished {
				out[i].Actions = []widgets.Action{{ID: "locate", Label: kit.Msg("web.goals.locate"), Variant: kit.Ghost, OnClick: func() { p.show(panel{verb: locateVerb, id: g.ID}) }}}
				out[i].ActionLabels = []kit.Text{kit.Msg("web.goals.locate.label", with("goal", g.Name))}
			}
		}
		return out
	}})
}

// steps lists the to-dos a goal is measured by, or leads to those that only belong to it.
func steps(ctx context.Context, now rx.Getter[goals.Goal], id string) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(now(t).Steps) > 0 }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.goals.steps"), Plain: true, Rows: func(t *rx.Track) []design.Row {
					g := now(t)
					out := make([]design.Row, len(g.Steps))
					for i, step := range g.Steps {
						out[i] = design.Row{ID: step.TaskID, Title: step.Title, Href: "/todo?" + url.Values{"goal": {id}, design.OpenKey: {step.TaskID}}.Encode()}
						if step.Done {
							out[i].Reading, out[i].Tone = i18n.T(ctx, "web.goals.row.isDone"), design.Good
						}
					}
					return out
				}})
			})
		},
		func(ctx context.Context) h.Node {
			return kit.Link(ctx, kit.LinkOpts{Href: linkTo("/todo", "goal", id), Label: kit.Fn(func(t *rx.Track) string {
				n := now(t).OpenSteps
				if n == 0 {
					return i18n.T(ctx, "web.goals.steps.all")
				}
				return i18n.Plural(ctx, "web.goals.steps.open", float64(n), design.Count("count", n))
			})})
		},
	}})
}

// log is what was set aside or paid and what left the goal, latest first.
func (p *page) log(ctx context.Context, now rx.Getter[goals.Goal]) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{Summary: kit.Msg("web.goals.log.show"), Quiet: true, Body: func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: wording(ctx, now, "web.goals.log"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			g := now(t)
			out := make([]design.Row, len(g.Entries))
			for i, entry := range g.Entries {
				out[i] = p.entry(ctx, g, entry)
			}
			return out
		}})
	}})
}

func (p *page) entry(ctx context.Context, g goals.Goal, entry goals.Entry) design.Row {
	account := entry.Account
	if account == "" {
		account = i18n.T(ctx, "web.goals.place.loose")
	}
	out := design.Row{
		ID: entry.ID, Title: i18n.T(ctx, "web.goals.log."+string(entry.Kind), with("payee", entry.Payee)), Total: &kernel.Total{Amount: entry.Amount}, Signed: true,
		Detail: i18n.T(ctx, "web.goals.log.entry", with("day", design.Day(ctx, entry.Day, g.Today)), with("account", account)),
	}
	if g.Pays != nil {
		// The account is the debt in every entry, so the row says who was paid instead.
		out.Detail = strings.Join(slices.DeleteFunc([]string{design.DayAlone(ctx, entry.Day, g.Today), entry.Payee}, func(s string) bool { return s == "" }), i18n.T(ctx, "web.goals.sep"))
		if entry.Kind == goals.EntryBefore {
			out.Title = i18n.T(ctx, "web.goals.log.began")
		}
	}
	if entry.CanTakeBack && g.CanEdit && g.Standing != goals.Finished {
		out.Actions = []widgets.Action{{ID: "back", Label: kit.Msg("web.goals.log.takeBack"), Variant: kit.Ghost, OnClick: func() {
			p.run(func(ctx context.Context) (kernel.Receipt, error) { return p.area.TakeBack(ctx, g.ID, entry.ID) },
				kit.Msg("web.goals.log.backDone", with("amount", design.AmountText(entry.Amount))))
		}}}
		out.ActionLabels = []kit.Text{kit.Msg("web.goals.log.takeBack.label", with("amount", design.AmountText(entry.Amount)))}
	}
	return out
}

func details(ctx context.Context, now rx.Getter[goals.Goal]) h.Node {
	return design.Rewritten(ctx, func(t *rx.Track) string {
		g := now(t)
		return string(g.Form.Stamp) + g.Owner + g.Account + g.Category + g.Today.Format(time.DateOnly)
	}, func(ctx context.Context) h.Node {
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: detailsOf(ctx, now(rx.Untracked())), Inline: true})
	})
}

// detailsOf is what was filled in about a goal and has no better place in the drawer.
func detailsOf(ctx context.Context, g goals.Goal) []widgets.Description {
	var out []widgets.Description
	add := func(key, value string) {
		if value != "" {
			out = append(out, widgets.Description{Term: kit.Msg("web.goals.form." + key), Value: kit.Lit(value)})
		}
	}
	add("owner", g.Owner)
	add("gets", textOf(g.Form.Monthly))
	if g.Pays == nil { // the debt has a part of its own
		add("account", g.Account)
	}
	add("category", g.Category)
	if g.Form.Growth != nil && g.Pays == nil {
		add("growth", design.Percent(*g.Form.Growth))
	}
	names := make([]string, len(g.Budgets))
	for i, budget := range g.Budgets {
		names[i] = budget.Name
	}
	add("budgets", strings.Join(names, i18n.T(ctx, "web.goals.sep")))
	if g.Months > 0 {
		add("months", i18n.Plural(ctx, "web.goals.log.months", float64(g.Months), design.Count("done", g.MonthsMet), design.Count("count", g.Months)))
	}
	add("note", g.Form.Note)
	return out
}
