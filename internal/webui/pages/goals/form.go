// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// goalForm is the form for a goal, with what there is to choose from.
type goalForm struct {
	goals.Choices
	adds bool
	// risky says that the growth of the draft is a hope for too short a time.
	risky *rx.Signal[bool]
}

// adding is the form for a new goal. Afterwards the goal opens, for setting aside what is there
// already.
func (p *page) adding(ctx context.Context, open record) h.Node {
	f := goalForm{open.choices, true, rx.New(false)}
	start := goals.Draft{ID: kernel.NewID(), Measure: goals.Money, Currency: f.Currency, OwnerID: goals.Shared, Rhythm: goals.Weekly}
	if slices.ContainsFunc(f.Members, func(m goals.Choice) bool { return m.ID == open.panel.member }) {
		start.OwnerID = open.panel.member
	}
	f.name(ctx, &start, open.panel.title)
	if minor, err := money.ParseMinor(open.panel.amount, currency.Decimals(f.Currency)); err == nil && minor > 0 {
		amount := money.New(minor, f.Currency)
		start.Target = &amount
	}
	if day, err := time.Parse("2006-01", open.panel.by); err == nil {
		start.Day = time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	} else if day, err := time.Parse(time.DateOnly, open.panel.by); err == nil {
		start.Day = day
	}
	return design.Editor(ctx, design.EditorOpts[goals.Draft]{
		Initial: start, Fields: f.fields(ctx), Says: p.costs(f),
		Save:      func(ctx context.Context, d goals.Draft) (kernel.Receipt, error) { return p.area.Add(ctx, filledIn(d)) },
		SaveLabel: kit.Msg("web.goals.form.save"), Saved: kit.Msg("web.goals.form.added"),
		Close: func() { p.openGoal(start.ID) }, GiveUp: p.close,
	})
}

// editing is the form for a goal that exists. It leads back to the goal.
func (p *page) editing(ctx context.Context, open record) h.Node {
	f := goalForm{Choices: open.choices, risky: rx.New(false)}
	saveOn := func(stamp kernel.Stamp) func(context.Context, goals.Draft) (kernel.Receipt, error) {
		return func(ctx context.Context, d goals.Draft) (kernel.Receipt, error) {
			return p.area.Edit(ctx, goals.Edit{Draft: filledIn(d), Stamp: stamp})
		}
	}
	return design.Editor(ctx, design.EditorOpts[goals.Draft]{
		Initial: open.goal.Form.Draft, Fields: f.fields(ctx), Says: p.costs(f), Save: saveOn(open.goal.Form.Stamp),
		Reload: func(ctx context.Context) (goals.Draft, func(context.Context, goals.Draft) (kernel.Receipt, error), error) {
			newest, err := p.area.Goal(ctx, open.goal.ID)
			return newest.Form.Draft, saveOn(newest.Form.Stamp), err
		},
		SaveLabel: kit.Msg("web.goals.form.save"), Saved: kit.Msg("web.goals.form.saved"), Close: p.done(open.panel),
	})
}

// filledIn is the goal the form describes, without what its measure has no use for.
func filledIn(d goals.Draft) goals.Draft {
	if d.Measure != goals.Money {
		d.Target, d.Monthly, d.AccountID, d.Growth, d.CategoryID = nil, nil, "", nil, ""
	}
	if d.Measure != goals.Checks {
		d.Count, d.Rhythm = nil, ""
	}
	return d
}

// costs says what the goal takes each month, and what people need for an emergency fund.
func (p *page) costs(f goalForm) func(context.Context, goals.Draft) ([]design.Sentence, error) {
	return func(ctx context.Context, d goals.Draft) ([]design.Sentence, error) {
		o, err := p.area.Outcome(ctx, goals.OutcomeAsk{Draft: &d})
		if err != nil {
			return nil, err
		}
		design.WhenHeard(ctx, func() { f.risky.Set(o.GrowthRisky) })
		var out []design.Sentence
		if o.Basics != nil {
			out = append(out, design.Say("web.goals.form.basics", amountPart("amount", &o.Basics.Month), amountPart("three", &o.Basics.Three), amountPart("six", &o.Basics.Six)))
		}
		if o.Monthly != nil {
			out = append(out, design.Say("web.goals.form.month", design.Figure("amount", textOf(o.Monthly), design.Plain)))
			out = append(out, flat(o.Flat)...)
		}
		out = append(out, outcome(o)...)
		for _, category := range f.Categories {
			if category.ID == d.CategoryID && d.Measure == goals.Money {
				out = append(out, design.Say("web.goals.form.spends", design.Word("category", category.Name)))
			}
		}
		return out, nil
	}
}

func (f goalForm) fields(ctx context.Context) func(*validate.TypedForm[goals.Draft]) []widgets.FormField[goals.Draft] {
	return func(m *validate.TypedForm[goals.Draft]) []widgets.FormField[goals.Draft] {
		return append([]widgets.FormField[goals.Draft]{
			f.nameField(ctx, m),
			design.AmountInput(m, widgets.Field{Name: "target", Label: kit.Msg("web.goals.form.target"), Required: true, Hidden: unless(m, goals.Money)},
				func(d goals.Draft) *money.Money { return d.Target }, func(d *goals.Draft, v *money.Money) { d.Target = v }, currencyOf),
			design.DayInput(m, widgets.Field{Name: "day", Label: kit.Msg("web.goals.form.day"), Help: kit.Msg("web.goals.form.dayHelp")},
				func(d goals.Draft) time.Time { return d.Day }, func(d *goals.Draft, v time.Time) { d.Day = v }),
		}, design.Fold(kit.Msg("web.goals.form.more"), f.rare(ctx, m)...)...)
	}
}

// unless hides a field that belongs to another way of measuring.
func unless(m *validate.TypedForm[goals.Draft], measure goals.Measure) func(*rx.Track, func(string) string) bool {
	return func(t *rx.Track, _ func(string) string) bool { return m.Value(t).Measure != measure }
}

func currencyOf(d goals.Draft) string { return d.Currency }

// nameField offers ideas for a new goal. One that is there already is only renamed.
func (f goalForm) nameField(ctx context.Context, m *validate.TypedForm[goals.Draft]) widgets.FormField[goals.Draft] {
	field := widgets.Field{Name: "name", Label: kit.Msg("web.goals.form.name"), Required: true}
	get := func(d goals.Draft) string { return d.Name }
	if !f.adds {
		return design.TextInput(m, field, get, func(d *goals.Draft, v string) { d.Name = v })
	}
	field.Placeholder = kit.Msg("web.goals.form.namePick")
	return design.PickInput(m, field, get, func(d *goals.Draft, v string) { f.name(ctx, d, v) }, func(ctx context.Context, _ goals.Draft) ([]kit.Option, error) {
		out := make([]kit.Option, len(f.Ideas))
		for i, idea := range f.Ideas {
			name := ideaName(ctx, idea.Kind)
			out[i] = kit.Option{Value: name, Label: kit.Lit(name)}
		}
		return out, nil
	}, design.Free)
}

func ideaName(ctx context.Context, kind goals.IdeaKind) string {
	return i18n.T(ctx, "web.goals.idea."+string(kind))
}

// name names a goal. The name of an idea brings its day and category along, unless the person has
// chosen their own.
func (f goalForm) name(ctx context.Context, d *goals.Draft, name string) {
	var before, now goals.Idea
	for _, idea := range f.Ideas {
		if idea.Kind == d.Idea {
			before = idea
		}
		if strings.EqualFold(strings.TrimSpace(name), ideaName(ctx, idea.Kind)) {
			now = idea
		}
	}
	d.Name, d.Idea = name, now.Kind
	if d.Day.Equal(before.Day) {
		d.Day = now.Day
	}
	if d.CategoryID == before.CategoryID {
		d.CategoryID = now.CategoryID
	}
}
