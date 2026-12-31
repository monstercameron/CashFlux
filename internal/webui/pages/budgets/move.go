// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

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
	// live reflects the latest offer to the source rows and the submit button.
	live      *rx.Signal[budgets.CoverOffer]
	liveDraft *rx.Signal[move]
	badAmount *rx.Signal[bool]
}

func (v *mover) every() bool { return v.asked.panel.id == everyID }

// proactive reports that the user opened Move money on a budget that is not overspent or short for bills,
// so no arbitrary donor budget is auto-selected against their explicit choice.
func (v *mover) proactive() bool {
	return !v.every() && v.line.Standing != budgets.OverLimit && v.line.Standing != budgets.ShortForBills
}

// moving is the form that brings money into a budget, or into all that are over.
func (p *plan) moving(ctx context.Context, open record) h.Node {
	v := &mover{
		plan: p, asked: open.asked, line: open.why.Line,
		shown: open.offer, live: rx.NewEqual(open.offer, func(a, b budgets.CoverOffer) bool { return reflect.DeepEqual(a, b) }),
		badAmount: rx.New(false),
	}
	start := move{Source: fromOthers, For: once}
	if line := v.line; !v.every() && line.By.IsPositive() && (line.Standing == budgets.OverLimit || line.Standing == budgets.ShortForBills) {
		start.Amount = &line.By
	}
	if v.proactive() {
		start.From = []string{}
	} else {
		for _, source := range open.offer.Sources {
			if source.Chosen {
				start.From = append(start.From, source.ID)
			}
		}
	}
	if !v.every() && (len(open.offer.Sources) == 0 || !hasFreeSource(open.offer.Sources)) {
		start.Source = fromNobody
	}
	v.of = start
	v.liveDraft = rx.NewEqual(start, func(a, b move) bool { return reflect.DeepEqual(a, b) })
	back := design.LeaveForm(ctx, p.backTo(open.panel.id))
	if v.every() {
		back = p.back
	}
	return design.Editor(ctx, design.EditorOpts[move]{
		Answer:    func(t *rx.Track) []design.Sentence { return v.opening(ctx, t) },
		Initial:   start,
		Suggested: true,
		Close:     back,
		SaveLabel: kit.Fn(func(t *rx.Track) string { return v.buttonLabel(ctx, t) }),
		Saved:     kit.Msg("web.budgets.move.done"),
		Fields: func(m *validate.TypedForm[move]) []widgets.FormField[move] {
			return v.fields(ctx, m, open.offer)
		},
		Says: v.says, SaysFirst: true, Save: v.save,
		Reload: func(ctx context.Context) (move, func(context.Context, move) (kernel.Receipt, error), error) {
			if v.every() {
				v.mu.Lock()
				v.of = move{}
				v.mu.Unlock()
				return start, v.save, nil
			}
			why, err := p.area.Why(ctx, open.panel.id, open.day)
			v.mu.Lock()
			defer v.mu.Unlock()
			v.line, v.of = why.Line, move{}
			return start, v.save, err
		},
	})
}

func hasFreeSource(sources []budgets.Source) bool {
	for _, s := range sources {
		if s.Free.IsPositive() {
			return true
		}
	}
	return false
}

// periodDay returns the first day of the period affected by the move, or the zero time if unknown.
func (v *mover) periodDay() time.Time {
	if !v.every() && !v.line.From.IsZero() {
		return v.line.From
	}
	if v.every() && v.plan != nil && v.plan.data != nil {
		if start := v.plan.data.Peek().From; !start.IsZero() {
			return start
		}
	}
	return v.asked.day
}

func (v *mover) monthName() string {
	if day := v.periodDay(); !day.IsZero() {
		return design.Month(day)
	}
	return ""
}

func (v *mover) appliesSentence(d move) (design.Sentence, bool) {
	month := v.monthName()
	if month == "" {
		return design.Sentence{}, false
	}
	key := "web.budgets.move.appliesMonth"
	if d.For == always && d.Source != fromNext {
		key = "web.budgets.move.appliesAlways"
	}
	return design.Say(key, design.Word("month", month)), true
}

func (v *mover) sourceOptions(where []string, offer budgets.CoverOffer) []kit.Option {
	noSpare := !hasFreeSource(offer.Sources)
	out := make([]kit.Option, len(where))
	for i, value := range where {
		opt := kit.Option{Value: value, Label: kit.Msg("web.budgets.move." + value)}
		switch value {
		case fromOthers:
			if noSpare {
				if month := v.monthName(); month != "" {
					opt.Description = kit.Msg("web.budgets.move.othersNoneMonth", i18n.Str("month", month))
				} else {
					opt.Description = kit.Msg("web.budgets.move.othersNone")
				}
				if !v.every() {
					opt.Disabled = true
				}
			}
		case fromNobody:
			opt.Description = kit.Msg("web.budgets.move.newHelp")
		}
		out[i] = opt
	}
	return out
}

// opening says at the top of the drawer what is missing.
func (v *mover) opening(ctx context.Context, t *rx.Track) []design.Sentence {
	if !v.every() {
		line := v.line
		switch line.Standing {
		case budgets.OverLimit:
			return []design.Sentence{design.Say("web.budgets.move.lead.over",
				design.Word("budget", line.Name),
				design.Figure("amount", design.AmountText(line.By), design.Bad))}
		case budgets.ShortForBills:
			return []design.Sentence{design.Say("web.budgets.move.lead.bills",
				design.Word("budget", line.Name),
				design.Figure("amount", design.AmountText(line.By), design.Watch))}
		}
		return []design.Sentence{design.Say("web.budgets.move.lead.other", design.Word("budget", line.Name))}
	}
	page, _ := v.plan.data.Get(t)
	var names []string
	for _, line := range page.Budgets {
		if line.Standing == budgets.OverLimit {
			names = append(names, line.Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	lead := design.SayCount("web.budgets.move.lead.count", len(names))
	var missing []string
	for _, concern := range page.Concerns {
		if concern.Kind == budgets.SeveralOver {
			lead = design.SayCount("web.budgets.alert.many", concern.Count, design.Figure("amount", design.AmountText(concern.Amount), design.Bad))
			missing = concern.Missing
		}
	}
	out := []design.Sentence{lead, design.Say("web.budgets.move.lead.names", design.Word("budgets", design.Listed(ctx, names)))}
	if len(missing) > 0 {
		out = append(out, design.Say("web.budgets.answer.partial", design.Word("currencies", design.Listed(ctx, missing))))
	}
	return out
}

func (v *mover) buttonLabel(ctx context.Context, t *rx.Track) string {
	if !v.every() && v.badAmount.Get(t) {
		return i18n.T(ctx, "web.budgets.row.move")
	}
	d := v.liveDraft.Get(t)
	offer := v.live.Get(t)
	if d.Source == fromNobody && d.Amount != nil && d.Amount.IsPositive() {
		return i18n.T(ctx, "web.budgets.move.saveNew", i18n.Str("amount", design.AmountText(*d.Amount)))
	}
	if offer.Total.Amount.IsPositive() {
		return i18n.T(ctx, "web.budgets.move.save", i18n.Str("amount", design.AmountText(offer.Total.Amount)))
	}
	return i18n.T(ctx, "web.budgets.row.move")
}

func (v *mover) fields(ctx context.Context, m *validate.TypedForm[move], offer budgets.CoverOffer) []widgets.FormField[move] {
	label := func(name string) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Msg("web.budgets.move." + name)}
	}
	var out []widgets.FormField[move]
	if !v.every() {
		amount := label("amount")
		amount.Required = true
		field := design.AmountInput(m, amount, func(d move) *money.Money { return d.Amount }, func(d *move, a *money.Money) { d.Amount = a },
			func(move) string { return v.line.Limit.Currency })
		origValidate, origRender := field.Field.Validate, field.Field.Render
		check := func(text string) {
			bad := origValidate != nil && !origValidate(text, nil).Zero()
			if v.badAmount.Peek() != bad {
				v.badAmount.Set(bad)
			}
		}
		field.Field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
			rx.WatchSync(ctx, func(t *rx.Track) { check(b.Value.Get(t)) })
			return origRender(ctx, b)
		}
		out = append(out, field)
	}
	where := []string{fromOthers, fromNext, fromNobody}
	switch {
	case v.line.Saving:
		where = []string{fromNobody}
	case v.every():
		where = []string{fromOthers, fromNext}
	}
	if !offer.NextGives {
		where = slices.DeleteFunc(where, func(from string) bool { return from == fromNext })
	}
	out = append(out, design.ChoiceInput(m, label("source"), func(d move) string { return d.Source }, func(d *move, s string) { d.Source = s }, v.sourceOptions(where, offer)))
	if len(offer.Sources) > 0 {
		out = append(out, v.sourceField(ctx, m, offer.Sources))
	}
	how := options("move.", once, always)
	how[0].Label = kit.Msg("web.budgets.move.once", i18n.Str("from", design.Day(ctx, v.periodDay(), v.plan.today(rx.Untracked()))))
	howLong := label("for")
	howLong.Hidden = func(t *rx.Track, _ func(string) string) bool { return m.Value(t).Source == fromNext } // Only once can the next period give.
	return append(out, design.ChoiceInput(m, howLong, func(d move) string { return d.For }, func(d *move, s string) { d.For = s }, how))
}

func (v *mover) sourceField(_ context.Context, m *validate.TypedForm[move], sources []budgets.Source) widgets.FormField[move] {
	typed := validate.RegisterFieldEqual(m, "from", rx.NewLens(
		func(d move) []string { return d.From },
		func(d *move, ids []string) { d.From = ids },
	), slices.Equal[[]string])
	field := widgets.Field{
		Name: "from", Label: kit.Msg("web.budgets.move.from"), Span: -1,
		Hidden: func(t *rx.Track, _ func(string) string) bool {
			return m.Value(t).Source != fromOthers
		},
		Render: func(ctx context.Context, b widgets.FieldBinding) h.Node {
			return v.sourceList(ctx, b, m, sources)
		},
	}
	return widgets.FormField[move]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(func(text string) ([]string, error) {
		if text == "" {
			return nil, nil
		}
		return strings.Split(text, ","), nil
	}, func(ids []string) string { return strings.Join(ids, ",") }))}
}

func (v *mover) sourceList(ctx context.Context, b widgets.FieldBinding, m *validate.TypedForm[move], sources []budgets.Source) h.Node {
	var items []h.Item
	for _, s := range sources {
		items = append(items, v.sourceRow(ctx, m, s))
	}
	hitsMin := func(t *rx.Track) bool {
		return slices.ContainsFunc(v.live.Get(t).Sources, budgets.Source.KeepsLast)
	}
	items = append(items, h.If(hitsMin, func(ctx context.Context) h.Node {
		return design.QuietNote(ctx, kit.Msg("web.budgets.move.minNote"))
	}))
	return design.CheckList(ctx, b.Label, items...)
}

// givers are the budgets that the money comes from: those that somebody ticked, or else those that the offer chose.
func givers(d move, offer budgets.CoverOffer) []string {
	if d.From != nil {
		return d.From
	}
	var out []string
	for _, s := range offer.Sources {
		if s.Chosen {
			out = append(out, s.ID)
		}
	}
	return out
}

func (v *mover) sourceRow(ctx context.Context, m *validate.TypedForm[move], first budgets.Source) h.Node {
	checked := rx.New(slices.Contains(m.Peek().From, first.ID))
	rx.WatchSync(ctx, func(t *rx.Track) { checked.Set(slices.Contains(givers(m.Value(t), v.live.Get(t)), first.ID)) })
	canGive := first.Free.IsPositive()
	info := func(t *rx.Track) budgets.Source {
		for _, s := range v.live.Get(t).Sources {
			if s.ID == first.ID {
				return s
			}
		}
		out := first
		out.Gives, out.After = money.Zero(first.Free.Currency), first.Free
		return out
	}
	text := func(t *rx.Track) string {
		s := info(t)
		d := v.liveDraft.Get(t)
		entering := v.every() || d.Amount != nil && d.Amount.IsPositive()
		switch {
		case !canGive && s.Kept.IsPositive():
			return i18n.T(ctx, "web.budgets.move.keptBills", i18n.Str("amount", design.AmountText(s.Kept)))
		case !canGive:
			return i18n.T(ctx, "web.budgets.move.nothingFree")
		case entering && checked.Get(t) && s.Gives.IsPositive():
			return i18n.T(ctx, "web.budgets.move.rowGives",
				i18n.Str("gives", design.AmountText(s.Gives)),
				i18n.Str("left", design.AmountText(s.After)))
		}
		return i18n.T(ctx, "web.budgets.move.rowFree", i18n.Str("amount", design.AmountText(s.Free)))
	}
	active := func(t *rx.Track) bool {
		d := v.liveDraft.Get(t)
		return (v.every() || d.Amount != nil && d.Amount.IsPositive()) && checked.Get(t) && info(t).Gives.IsPositive()
	}
	box := kit.Checkbox(ctx, kit.CheckboxOpts{
		Common:  kit.Common{ID: "from-" + first.ID, Size: kit.SizeSm, Disabled: func(*rx.Track) bool { return !canGive }},
		Label:   kit.Lit(first.Name),
		Checked: checked,
		OnChange: func(on bool) {
			if !canGive {
				return
			}
			cur := m.Peek()
			next := slices.DeleteFunc(slices.Clone(givers(cur, v.live.Peek())), func(id string) bool { return id == first.ID })
			if on {
				next = append(next, first.ID)
			}
			cur.From = next
			m.Store().Set(cur)
		},
	})
	return design.CheckRow(ctx, box, text, active)
}

// offer asks the kernel where the money would come from.
func (v *mover) offer(ctx context.Context, d move) (budgets.CoverOffer, error) {
	fromIDs := d.From
	if v.proactive() && fromIDs == nil {
		fromIDs = []string{}
	}
	ask := budgets.CoverAsk{Day: v.asked.day, MemberID: v.asked.member, FromIDs: fromIDs, FromNext: d.Source == fromNext}
	if !v.every() {
		ask.To = map[string]money.Money{v.asked.panel.id: *d.Amount}
	}
	return v.plan.area.CoverOffer(ctx, ask)
}

// ready reports that the form says enough to ask for an offer.
func (v *mover) ready(d move) bool {
	return d.Source != fromNobody && (v.every() || d.Amount != nil && d.Amount.IsPositive())
}

// offered notes what the person reads from now on, and for which form.
func (v *mover) offered(offer budgets.CoverOffer, of move) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.shown, v.of = offer, of
}

// show brings an offer to the source rows and the button.
func (v *mover) show(d move, offer budgets.CoverOffer) {
	v.liveDraft.Set(d)
	v.live.Set(offer)
}

// says summarizes whether the move covers what is needed or how much is still missing.
func (v *mover) says(ctx context.Context, d move) ([]design.Sentence, error) {
	if !v.ready(d) {
		design.WhenHeard(ctx, func() { v.show(d, budgets.CoverOffer{}) })
		if d.Source == fromNobody && d.Amount != nil && d.Amount.IsPositive() {
			out := []design.Sentence{design.Say("web.budgets.move.raises", design.Word("budget", v.line.Name), design.Word("amount", design.AmountText(*d.Amount)))}
			if s, ok := v.appliesSentence(d); ok {
				out = append(out, s)
			}
			return out, nil
		}
		return nil, nil
	}
	offer, err := v.offer(ctx, d)
	if err != nil {
		design.WhenHeard(ctx, func() {
			v.offered(budgets.CoverOffer{}, move{})
			v.show(d, budgets.CoverOffer{})
		})
		return nil, err
	}
	design.WhenHeard(ctx, func() {
		v.offered(offer, d)
		v.show(d, offer)
	})
	missing := slices.Concat(offer.Total.Missing, offer.Short.Missing, offer.Lacking.Missing)
	slices.Sort(missing)
	missing = slices.Compact(missing)
	var out []design.Sentence
	switch {
	case d.Source == fromNext && offer.Total.Amount.IsPositive() && offer.Lacking.Amount.IsPositive():
		out = append(out, design.Say("web.budgets.move.borrowsShort",
			design.Word("amount", design.AmountText(offer.Total.Amount)),
			design.Figure("short", design.AmountText(offer.Lacking.Amount), design.Watch)))
	case d.Source == fromNext && offer.Total.Amount.IsPositive():
		out = append(out, design.Say("web.budgets.move.borrows", design.Word("amount", design.AmountText(offer.Total.Amount))))
	case offer.Lacking.Amount.IsPositive() && offer.Total.Amount.IsPositive():
		out = append(out, design.Say("web.budgets.move.partial",
			design.Word("moved", design.AmountText(offer.Total.Amount)),
			design.Figure("amount", design.AmountText(offer.Lacking.Amount), design.Watch)))
	case offer.Short.Amount.IsPositive():
		out = append(out, design.Say("web.budgets.move.short", design.Figure("amount", design.AmountText(offer.Short.Amount), design.Watch)))
	case offer.Total.Amount.IsPositive() && len(missing) == 0:
		out = append(out, design.Say("web.budgets.move.covered", design.Word("amount", design.AmountText(offer.Total.Amount))))
	}
	if d.Source == fromOthers {
		for _, s := range offer.Sources {
			if s.Gives.IsPositive() {
				out = append(out, design.Say("web.budgets.move.gives",
					design.Word("budget", s.Name),
					design.Word("amount", design.AmountText(s.Gives)),
					design.Word("left", design.AmountText(s.After))))
			}
		}
	}
	if len(out) > 0 {
		if s, ok := v.appliesSentence(d); ok {
			out = append(out, s)
		}
	}
	if len(missing) > 0 {
		out = append(out, design.Say("web.budgets.answer.partial", design.Word("currencies", design.Listed(ctx, missing))))
	}
	return out, nil
}

// save moves what the button says. Without any available money nothing moves.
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
			return kernel.Receipt{}, sourceFieldError(err)
		}
	}
	if len(offer.Moves) == 0 {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "from", Code: budgets.ProblemSource}}}
	}
	receipt, err := v.plan.area.Cover(ctx, budgets.Cover{Day: v.asked.day, Moves: offer.Moves, ForGood: d.For == always && d.Source != fromNext})
	return receipt, sourceFieldError(err)
}

// sourceFieldError attaches ProblemFromNext to the "source" control so widgets.Form clears it as
// soon as the user switches Source away from Next month.
func sourceFieldError(err error) error {
	invalid, ok := err.(*kernel.InvalidError)
	if !ok {
		return err
	}
	changed := false
	problems := slices.Clone(invalid.Problems)
	for i := range problems {
		if problems[i].Code == budgets.ProblemFromNext && problems[i].Field == "" {
			problems[i].Field = "source"
			changed = true
		}
	}
	if !changed {
		return err
	}
	return &kernel.InvalidError{Problems: problems}
}
