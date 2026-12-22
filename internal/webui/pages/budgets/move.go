// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"reflect"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Where the money for a budget comes from.
const (
	fromOthers = "others"
	fromNext   = "next"
	fromNobody = "new"
)

// For how long it moves.
const (
	once   = "once"
	always = "always"
)

// move is the form for moving money.
type move struct {
	Amount *money.Money
	Source string
	// From are the ids of the budgets that give.
	From []string
	For  string
}

// mover is the open form with what the kernel offers for it.
type mover struct {
	plan  *plan
	asked asked
	line  budgets.Line // empty when it is for every overspent budget

	mu sync.Mutex
	// shown is the last offer the person has read, and for which form. It is what gets saved.
	shown budgets.CoverOffer
	of    move
}

func (v *mover) every() bool { return v.asked.panel.id == everyID }

// moving is the form that brings money into a budget, or into all that are over.
func (p *plan) moving(ctx context.Context, open record) h.Node {
	v := &mover{plan: p, asked: open.asked, line: open.why.Line}
	start := move{Source: fromOthers, For: once}
	if line := v.line; !v.every() && line.By.IsPositive() && (line.Standing == budgets.OverLimit || line.Standing == budgets.ShortForBills) {
		start.Amount = &line.By
	}
	for _, source := range open.offer.Sources {
		if source.Chosen {
			start.From = append(start.From, source.ID)
		}
	}
	if len(open.offer.Sources) == 0 {
		start.Source = fromNobody
	}
	back := func() { p.open(panel{verb: openVerb, id: open.panel.id}) }
	if v.every() {
		back = p.close
	}
	return design.Editor(ctx, design.EditorOpts[move]{
		Initial: start, Close: back, SaveLabel: kit.Msg("web.budgets.row.move"), Saved: kit.Msg("web.budgets.move.done"),
		Fields: func(m *validate.TypedForm[move]) []widgets.FormField[move] {
			return v.fields(ctx, m, open.offer.Sources)
		},
		Says: v.says, SaysFirst: true, Save: v.save,
		Reload: func(ctx context.Context) (move, func(context.Context, move) (kernel.Receipt, error), error) {
			why, err := p.area.Why(ctx, open.panel.id, open.day)
			if v.every() {
				err = nil
			}
			v.mu.Lock()
			defer v.mu.Unlock()
			v.line, v.of = why.Line, move{}
			return start, v.save, err
		},
	})
}

func (v *mover) fields(ctx context.Context, m *validate.TypedForm[move], sources []budgets.Source) []widgets.FormField[move] {
	label := func(name string) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Msg("web.budgets.move." + name)}
	}
	var out []widgets.FormField[move]
	if !v.every() {
		amount := label("amount")
		amount.Required = true
		out = append(out, design.AmountInput(m, amount, func(d move) *money.Money { return d.Amount }, func(d *move, a *money.Money) { d.Amount = a },
			func(move) string { return v.line.Limit.Currency }))
	}
	where := []string{fromOthers, fromNext, fromNobody}
	switch {
	case v.line.Saving:
		where = []string{fromNobody}
	case v.every():
		where = []string{fromOthers, fromNext}
	}
	out = append(out, design.ChoiceInput(m, label("source"), func(d move) string { return d.Source }, func(d *move, s string) { d.Source = s }, options("move.", where...)))
	givers := make([]kit.Option, len(sources))
	for i, source := range sources {
		givers[i] = kit.Option{Value: source.ID, Label: kit.Msg("web.budgets.move.free", i18n.Str("budget", source.Name), i18n.Str("amount", design.AmountText(source.Free)))}
	}
	from := label("from")
	from.Hidden = func(t *rx.Track, _ func(string) string) bool {
		return m.Value(t).Source != fromOthers || len(givers) == 0
	}
	out = append(out, design.ListInput(m, from, func(d move) []string { return d.From }, func(d *move, ids []string) { d.From = ids }, givers))
	how := options("move.", once, always)
	how[0].Label = kit.Msg("web.budgets.move.once", i18n.Str("from", design.Day(ctx, v.asked.day, v.plan.kernel.Today())))
	return append(out, design.ChoiceInput(m, label("for"), func(d move) string { return d.For }, func(d *move, s string) { d.For = s }, how))
}

// offer asks the kernel where the money would come from.
func (v *mover) offer(ctx context.Context, d move) (budgets.CoverOffer, error) {
	ask := budgets.CoverAsk{Day: v.asked.day, MemberID: v.asked.member, FromIDs: d.From, FromNext: d.Source == fromNext}
	if !v.every() {
		ask.To = map[string]money.Money{v.asked.panel.id: *d.Amount}
	}
	return v.plan.area.CoverOffer(ctx, ask)
}

// ready reports that the form says enough to ask for an offer.
func (v *mover) ready(d move) bool {
	return d.Source != fromNobody && (v.every() || d.Amount != nil && d.Amount.IsPositive())
}

// says what each budget would give and keep.
func (v *mover) says(ctx context.Context, d move) ([]design.Sentence, error) {
	if !v.ready(d) {
		if d.Source == fromNobody && d.Amount != nil && d.Amount.IsPositive() {
			return []design.Sentence{design.Say("web.budgets.move.raises", design.Word("budget", v.line.Name), design.Word("amount", design.AmountText(*d.Amount)))}, nil
		}
		return nil, nil
	}
	offer, err := v.offer(ctx, d)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	v.shown, v.of = offer, d
	v.mu.Unlock()
	var out []design.Sentence
	for _, source := range offer.Sources {
		if source.Gives.IsPositive() {
			out = append(out, design.Say("web.budgets.move.gives", design.Word("budget", source.Name),
				design.Word("amount", design.AmountText(source.Gives)), design.Word("left", design.AmountText(source.After))))
		}
	}
	if d.Source == fromNext && offer.Total.Amount.IsPositive() {
		out = append(out, design.Say("web.budgets.move.borrows", design.Word("amount", design.AmountText(offer.Total.Amount))))
	}
	if offer.Short.Amount.IsPositive() {
		out = append(out, design.Say("web.budgets.move.short", design.Figure("amount", design.AmountText(offer.Short.Amount), design.Watch)))
	}
	return out, nil
}

// save does what the person has read. Without enough money nothing moves.
func (v *mover) save(ctx context.Context, d move) (kernel.Receipt, error) {
	if d.Source == fromNobody {
		raise := budgets.Raise{ID: v.line.ID, Stamp: v.line.Stamp, Day: v.asked.day, ForGood: d.For == always, Amount: money.Zero(v.line.Limit.Currency)}
		if d.Amount != nil {
			raise.Amount = *d.Amount
		}
		return v.plan.area.Raise(ctx, raise)
	}
	if !v.ready(d) {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "amount", Code: budgets.ProblemAmount}}}
	}
	v.mu.Lock()
	offer, known := v.shown, reflect.DeepEqual(v.of, d)
	v.mu.Unlock()
	if !known {
		var err error
		if offer, err = v.offer(ctx, d); err != nil {
			return kernel.Receipt{}, err
		}
	}
	if offer.Short.Amount.IsPositive() || len(offer.Moves) == 0 {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "from", Code: budgets.ProblemSource}}}
	}
	return v.plan.area.Cover(ctx, budgets.Cover{Day: v.asked.day, Moves: offer.Moves, ForGood: d.For == always})
}
