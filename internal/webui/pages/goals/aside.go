// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// asideDraft is the form for setting money aside for one goal.
type asideDraft struct {
	Amount *money.Money
	Place  string
	Move   bool
	From   string
	Day    time.Time
}

// moves reports that the money is still in another account.
func (d asideDraft) moves() bool { return d.Move && d.Place != outside }

func initialAsideDraft(g goals.Goal, place string) asideDraft {
	start := asideDraft{Place: outside, Day: g.Today}
	if len(g.Holders) > 0 {
		start.Place = g.Holders[0].AccountID
	}
	if place != "" {
		start.Place = place
	}
	start.Amount = holderOf(g.Holders, start.Place).Month
	return start
}

func asideAsk(id string, g goals.Goal, d asideDraft) goals.SetAside {
	out := goals.SetAside{ID: id, GoalID: g.ID, AccountID: accountOf(d.Place), Amount: d.Amount, Day: d.Day}
	if d.moves() {
		out.FromID = d.From
	}
	return out
}

func asideSentences(sides []goals.AccountAfter) []design.Sentence {
	if len(sides) == 0 {
		return nil
	}
	out := make([]design.Sentence, len(sides))
	for i, side := range sides {
		out[i] = design.Say("web.goals.aside.after", design.Word("account", side.Name),
			design.Word("before", design.AmountText(side.Before)), design.Word("after", design.AmountText(side.After)))
	}
	return out
}

// settingAside is the form for one goal. It starts with what the goal still needs this month.
func (p *page) settingAside(ctx context.Context, open record) h.Node {
	g := open.goal
	start := initialAsideDraft(g, open.panel.place)
	reached, id := rx.New(false), kernel.NewID()
	ask := func(d asideDraft) goals.SetAside { return asideAsk(id, g, d) }
	return design.Editor(ctx, design.EditorOpts[asideDraft]{
		Initial: start, Close: p.done(ctx, open.panel), SaveLabel: kit.Msg("web.goals.aside.save"),
		Saved: kit.Fn(func(t *rx.Track) string {
			if reached.Get(t) {
				return i18n.T(ctx, "web.goals.aside.reached", with("goal", g.Name))
			}
			return i18n.T(ctx, "web.goals.aside.done", with("goal", g.Name))
		}),
		Save: func(ctx context.Context, d asideDraft) (kernel.Receipt, error) {
			out, err := p.area.SetAside(ctx, ask(d))
			reached.Set(out.Reached)
			return out.Receipt, err
		},
		Fields:      func(m *validate.TypedForm[asideDraft]) []widgets.FormField[asideDraft] { return asideFields(ctx, m, g) },
		InitialSays: asideSentences(open.asidePreview),
		Says: func(ctx context.Context, d asideDraft) ([]design.Sentence, error) {
			sides, err := p.area.PreviewSetAside(ctx, ask(d))
			return asideSentences(sides), err
		},
	})
}

func asideFields(ctx context.Context, m *validate.TypedForm[asideDraft], g goals.Goal) []widgets.FormField[asideDraft] {
	at := func(d asideDraft) string { return currencyIn(g, accountOf(d.Place)) }
	missing := kit.Fn(func(t *rx.Track) string {
		left := holderOf(g.Holders, m.Value(t).Place).Left
		if left == nil {
			return ""
		}
		return i18n.T(ctx, "web.goals.aside.left", with("amount", textOf(left)))
	})
	places := append(holderOptions(ctx, g.Holders), kit.Option{Value: outside, Label: kit.Msg("web.goals.place.outside")})
	stays := func(t *rx.Track, _ func(string) string) bool { return !m.Value(t).moves() }
	return []widgets.FormField[asideDraft]{
		design.AmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.goals.aside.amount"), Help: missing, Required: true},
			func(d asideDraft) *money.Money { return d.Amount }, func(d *asideDraft, v *money.Money) { d.Amount = v }, at),
		design.ChosenInput(m, widgets.Field{Name: "account", Label: kit.Msg("web.goals.aside.where")},
			func(d asideDraft) string { return d.Place }, func(d *asideDraft, v string) { d.Place = v }, places),
		design.SwitchInput(m, widgets.Field{Name: "move", Label: kit.Msg("web.goals.aside.move"), Hidden: func(t *rx.Track, _ func(string) string) bool {
			return len(g.Holders) < 2 || m.Value(t).Place == outside
		}}, func(d asideDraft) bool { return d.Move }, func(d *asideDraft, v bool) { d.Move = v }),
		design.ChoiceInput(m, widgets.Field{Name: "from", Label: kit.Msg("web.goals.aside.from"), Required: true, Hidden: stays},
			func(d asideDraft) string { return d.From }, func(d *asideDraft, v string) { d.From = v }, holderOptions(ctx, g.Holders)),
		design.DayInput(m, widgets.Field{Name: "day", Label: kit.Msg("web.goals.aside.day"), Required: true},
			func(d asideDraft) time.Time { return d.Day }, func(d *asideDraft, v time.Time) { d.Day = v }),
	}
}

// part is an amount of a goal in one place.
type part struct {
	Amount *money.Money
	Place  string
}

// takingOut frees money of a goal. It starts with all of it.
func (p *page) takingOut(ctx context.Context, open record) h.Node {
	g, id := open.goal, kernel.NewID()
	options, has := make([]kit.Option, len(g.Places)), map[string]money.Money{}
	for i, place := range g.Places {
		options[i] = kit.Option{Value: place.AccountID, Label: kit.Msg("web.goals.take.option", with("account", place.Account), with("amount", design.AmountText(place.Amount)))}
		if place.AccountID == "" {
			options[i] = kit.Option{Value: outside, Label: kit.Msg("web.goals.take.loose", with("amount", design.AmountText(place.Amount)))}
		}
		has[options[i].Value] = place.Amount
	}
	if len(options) == 0 {
		return p.goal(ctx)
	}
	start := part{Place: options[0].Value}
	if _, there := has[open.panel.place]; there {
		start.Place = open.panel.place
	}
	all := has[start.Place]
	start.Amount = &all
	return design.Editor(ctx, design.EditorOpts[part]{
		Initial: start, Close: p.done(ctx, open.panel), SaveLabel: kit.Msg("web.goals.take"), Saved: kit.Msg("web.goals.take.done", with("goal", g.Name)),
		Save: func(ctx context.Context, d part) (kernel.Receipt, error) {
			return p.area.TakeOut(ctx, goals.TakeOut{ID: id, GoalID: g.ID, AccountID: accountOf(d.Place), Amount: d.Amount})
		},
		Fields: func(m *validate.TypedForm[part]) []widgets.FormField[part] {
			return []widgets.FormField[part]{
				partAmount(m, func(d part) string { return has[d.Place].Currency }),
				design.ChosenInput(m, widgets.Field{Name: "account", Label: kit.Msg("web.goals.take.from")},
					func(d part) string { return d.Place }, func(d *part, v string) { d.Place = v }, options),
			}
		},
	})
}

func partAmount(m *validate.TypedForm[part], currencyOf func(part) string) widgets.FormField[part] {
	return design.AccountAmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.goals.aside.amount"), Required: true},
		func(d part) *money.Money { return d.Amount }, func(d *part, v *money.Money) { d.Amount = v }, currencyOf)
}

// locating says in which account money is that was only written down.
func (p *page) locating(ctx context.Context, open record) h.Node {
	g, id := open.goal, kernel.NewID()
	if g.Loose == nil || len(g.Holders) == 0 {
		return p.goal(ctx)
	}
	return stacked(ctx, said(ctx, kit.Msg("web.goals.locate.text")), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[part]{
			Initial: part{Amount: g.Loose, Place: g.Holders[0].AccountID}, Close: p.done(ctx, open.panel),
			SaveLabel: kit.Msg("web.goals.locate.save"), Saved: kit.Msg("web.goals.locate.done"),
			Save: func(ctx context.Context, d part) (kernel.Receipt, error) {
				return p.area.Locate(ctx, goals.Locate{ID: id, GoalID: g.ID, AccountID: d.Place, Amount: d.Amount})
			},
			Fields: func(m *validate.TypedForm[part]) []widgets.FormField[part] {
				return []widgets.FormField[part]{
					partAmount(m, func(part) string { return g.Form.Currency }),
					design.ChosenInput(m, widgets.Field{Name: "account", Label: kit.Msg("web.goals.locate.where")},
						func(d part) string { return d.Place }, func(d *part, v string) { d.Place = v }, holderOptions(ctx, g.Holders)),
				}
			},
		})
	})
}
