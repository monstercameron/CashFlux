// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"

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

// planDraft says how a person wants to plan a month, apart from the amounts they typed.
type planDraft struct {
	Start string
	Max   *money.Money
	// Give are the ids of the categories without a budget that get one.
	Give []string
	// Rest is the id of the row that gets what the others leave of the income, or empty.
	Rest string
}

// proposed is a plan with what was asked for, and any field problems when the kernel refused it.
type proposed struct {
	budgets.Proposal
	of       *budgets.PlanAsk
	problems []kernel.Problem
}

// planner is the open plan of a month. The kernel works out every amount that nobody typed.
type planner struct {
	plan  *plan
	asked asked
	// base is the currency of the totals.
	base string
	// rest are the rows that can get what the others leave; none without a known income.
	rest []kit.Option
	// without are the categories no budget counts.
	without    []kit.Option
	draft      planDraft
	startDraft planDraft
	draftSig   *rx.Signal[planDraft]
	saved      *rx.Signal[bool]
	// typed are the amounts somebody typed, by row. An emptied field is nil: it stays empty, and
	// the plan goes on without it.
	typed *rx.Signal[map[string]*money.Money]
	// parts are Need/Want overrides toggled right in the plan's rows, by row ID.
	parts *rx.Signal[map[string]budgets.PlanPart]
	ask   *rx.Signal[*budgets.PlanAsk]
	// last is what the kernel proposed for the newest question that it did not refuse.
	last  atomic.Pointer[budgets.Proposal]
	shown *design.Data[proposed]
	do    *design.Command
	// opened is what the drawer has asked already to open, and newest the last question. The same one comes again
	// when something changed, and then the kernel has to answer it anew.
	opened, newest atomic.Pointer[budgets.PlanAsk]
}

// startOf is the start the address asks for.
func (p *plan) startOf() budgets.PlanStart {
	if start := budgets.PlanStart(p.rc.Query(rx.Untracked(), startKey)); start == budgets.StartUsual || start == budgets.StartSplit {
		return start
	}
	return budgets.StartNow
}

func (p *plan) planning(ctx context.Context, open record) h.Node {
	first := open.proposal
	if len(first.Rows) == 0 {
		o := widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.budgets.next.empty")}
		if p.canEdit() {
			o.Actions = []widgets.Action{{
				ID:      "plan-add-budget",
				Label:   kit.Msg("web.budgets.add"),
				Variant: kit.Primary,
				OnClick: func() { p.open(panel{verb: openVerb, id: design.OpenNew}) },
			}}
		}
		return design.EmptyState(ctx, o)
	}
	v := &planner{
		plan: p, asked: open.asked, base: first.Total.Amount.Currency, do: design.NewCommand(ctx),
		typed: rx.NewEqual(map[string]*money.Money{}, func(a, b map[string]*money.Money) bool { return reflect.DeepEqual(a, b) }),
		parts: rx.NewEqual(map[string]budgets.PlanPart{}, func(a, b map[string]budgets.PlanPart) bool { return reflect.DeepEqual(a, b) }),
	}
	v.offered(first)
	v.draft = v.startDraft
	v.draftSig = rx.NewEqual(v.draft, func(a, b planDraft) bool { return reflect.DeepEqual(a, b) })
	v.saved = rx.New(false)
	design.GuardDirty(ctx, func(t *rx.Track) bool {
		return !v.saved.Get(t) && (len(v.typed.Get(t)) > 0 || len(v.parts.Get(t)) > 0 || !reflect.DeepEqual(v.draftSig.Get(t), v.startDraft))
	})
	v.ask = rx.New(v.wanted(nil))
	v.last.Store(&first)
	v.opened.Store(v.ask.Peek())
	v.shown = design.ReadBy(ctx, v.ask.Get, v.propose)
	return design.Load(ctx, design.LoadOpts[proposed]{Data: v.shown, Lines: 8, View: v.sheet})
}

// offered takes over what there is to choose from, and what is chosen until somebody chooses.
func (v *planner) offered(from budgets.Proposal) {
	v.rest, v.without, v.startDraft = nil, nil, planDraft{Start: string(v.plan.startOf()), Give: []string{}}
	if from.Unassigned != nil {
		v.rest = restOptions(from.Rows)
	}
	for _, row := range from.Rows {
		if !row.New {
			continue
		}
		v.without = append(v.without, kit.Option{Value: row.ID, Label: kit.Lit(row.Name)})
		if row.Included {
			v.startDraft.Give = append(v.startDraft.Give, row.ID)
		}
	}
}

// choices are the fields above the amounts.
func (v *planner) choices(ctx context.Context) h.Node {
	open := v.plan.follow(ctx)
	now := func(t *rx.Track) budgets.Proposal { return open(t).proposal }
	offers := func(p budgets.Proposal) (out []budgets.ProposalRow) {
		for _, row := range p.Rows {
			out = append(out, budgets.ProposalRow{ID: row.ID, Name: row.Name, New: row.New, Included: row.Included, CanTakeRest: row.CanTakeRest})
		}
		return out
	}
	same := func(a, b budgets.Proposal) bool {
		return (a.Unassigned == nil) == (b.Unassigned == nil) && design.Same(offers(a), offers(b))
	}
	return design.Anew(ctx, now, same, func(ctx context.Context, from budgets.Proposal) h.Node {
		v.offered(from)
		return design.Worksheet(ctx, design.WorksheetOpts[planDraft]{Start: v.startDraft, Fields: v.fields, Tried: v.tried, Result: v.checkDraft})
	})
}

func (v *planner) propose(ctx context.Context, ask *budgets.PlanAsk) (proposed, error) {
	again := v.newest.Swap(ask) == ask
	if opened := v.opened.Load(); opened != nil && !again && reflect.DeepEqual(opened, ask) {
		return proposed{Proposal: *v.last.Load(), of: ask}, nil
	}
	v.opened.Store(nil)
	found, err := v.plan.area.Proposal(ctx, *ask)
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) {
		return proposed{Proposal: *v.last.Load(), of: ask, problems: invalid.Problems}, nil
	}
	if err == nil && v.ask.Peek() == ask { // an answer that comes late is no longer what the page shows
		v.last.Store(&found)
	}
	return proposed{Proposal: found, of: ask}, err
}

func (v *planner) sheet(ctx context.Context, now rx.Getter[proposed]) h.Node {
	summary := h.Div(h.P(h.Text(func(t *rx.Track) string {
		var parts []string
		for _, s := range comesToProposed(ctx, now(t)) {
			parts = append(parts, s.String(ctx))
		}
		return strings.Join(parts, " ")
	})))
	return h.Div(design.StartInForm(ctx), stack(ctx,
		func(ctx context.Context) h.Node {
			return design.RecordAnswer(ctx, func(t *rx.Track) []design.Sentence { return comesToProposed(ctx, now(t)) })
		},
		v.choices,
		func(ctx context.Context) h.Node {
			return design.AmountRows(ctx, design.AmountRowsOpts{
				Label:        kit.Msg("web.budgets.next.amounts"),
				Header:       kit.Msg("web.budgets.next.colBudget"),
				AmountHeader: kit.Msg("web.budgets.next.colAmount"),
				OnChange:     v.typedIn,
				OnTag:        v.togglePart,
				Rows:         func(t *rx.Track) []design.AmountRow { return v.rows(ctx, t, now(t)) },
				Field: func(row design.AmountRow) kit.Text {
					return kit.Msg("web.budgets.next.amountOf", design.Named("name", row.Title))
				},
			})
		},
		func(ctx context.Context) h.Node { return v.saveFooter(ctx, now, summary) }))
}

// checkDraft validates the worksheet fields (such as Max) with the kernel so field errors sit right
// at the field rather than failing the drawer load.
func (v *planner) checkDraft(ctx context.Context, draft planDraft) ([]design.Sentence, error) {
	if draft.Max == nil {
		return nil, nil
	}
	ask := budgets.PlanAsk{Day: v.asked.day, MemberID: v.asked.member, Start: budgets.PlanStart(draft.Start), Max: draft.Max}
	_, err := v.plan.area.Proposal(ctx, ask)
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return nil, nil
	}
	var mapped []kernel.Problem
	for _, prob := range invalid.Problems {
		if prob.Field == "amount" || prob.Field == "max" {
			prob.Field = "max"
			mapped = append(mapped, prob)
		}
	}
	if len(mapped) == 0 {
		return nil, nil
	}
	return nil, &kernel.InvalidError{Problems: mapped}
}

// wanted is what to ask the kernel for.
func (v *planner) wanted(typed map[string]*money.Money) *budgets.PlanAsk {
	ask := &budgets.PlanAsk{
		Day: v.asked.day, MemberID: v.asked.member, Start: budgets.PlanStart(v.draft.Start), Max: v.draft.Max,
		// Nil would let the kernel choose again.
		IncludeIDs: append([]string{}, v.draft.Give...), Kept: map[string]money.Money{}, RestID: v.draft.Rest,
	}
	if v.parts != nil {
		if parts := v.parts.Peek(); len(parts) > 0 {
			ask.Parts = maps.Clone(parts)
		}
	}
	for id, amount := range typed {
		if amount != nil && id != v.draft.Rest {
			ask.Kept[id] = *amount
		}
	}
	return ask
}

func (v *planner) togglePart(id string) {
	parts := maps.Clone(v.parts.Peek())
	cur, ok := parts[id]
	if !ok {
		for _, row := range v.last.Load().Rows {
			if row.ID == id {
				cur = row.Part
				break
			}
		}
	}
	if cur == budgets.Saving {
		return
	}
	if cur == budgets.Needs {
		parts[id] = budgets.Wants
	} else {
		parts[id] = budgets.Needs
	}
	v.saved.Set(false)
	v.parts.Set(parts)
	v.ask.Set(v.wanted(v.typed.Peek()))
}

func (v *planner) tried(draft planDraft) {
	if !reflect.DeepEqual(draft, v.draft) {
		v.draft = draft
		v.draftSig.Set(draft)
		v.saved.Set(false)
		v.ask.Set(v.wanted(v.typed.Peek()))
	}
}

func (v *planner) typedIn(id string, amount *money.Money) {
	typed := maps.Clone(v.typed.Peek())
	typed[id] = amount
	v.saved.Set(false)
	v.typed.Set(typed)
	v.ask.Set(v.wanted(typed))
}

func (v *planner) fields(m *validate.TypedForm[planDraft]) []widgets.FormField[planDraft] {
	label := func(name string) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Msg("web.budgets.next." + name)}
	}
	most := label("max")
	most.Help = kit.Msg("web.budgets.next.maxHelp")
	out := []widgets.FormField[planDraft]{
		design.ChoiceInput(m, label("start"), func(d planDraft) string { return d.Start }, func(d *planDraft, s string) { d.Start = s },
			options("next.", string(budgets.StartNow), string(budgets.StartUsual), string(budgets.StartSplit))),
		design.AmountInput(m, most, func(d planDraft) *money.Money { return d.Max }, func(d *planDraft, a *money.Money) { d.Max = a },
			func(planDraft) string { return v.base }),
	}
	if len(v.rest) > 0 {
		rest := label("rest")
		rest.Help = kit.Msg("web.budgets.next.restHelp")
		out = append(out, design.ChoiceInput(m, rest, func(d planDraft) string { return d.Rest }, func(d *planDraft, id string) { d.Rest = id }, v.rest))
	}
	if len(v.without) > 0 {
		give := label("give")
		give.Placeholder = kit.Msg("web.budgets.form.pickCategories")
		out = append(out, design.ListInput(m, give, func(d planDraft) []string { return d.Give }, func(d *planDraft, ids []string) { d.Give = ids }, v.without))
	}
	return out
}

// restOptions are the rows that can get what the others leave, and to leave it.
func restOptions(rows []budgets.ProposalRow) []kit.Option {
	out := []kit.Option{{Value: "", Label: kit.Msg("web.budgets.next.restNone")}}
	for _, row := range rows {
		if row.CanTakeRest {
			out = append(out, kit.Option{Value: row.ID, Label: kit.Lit(row.Name)})
		}
	}
	if len(out) == 1 {
		return nil
	}
	return out
}

// comesToProposed returns the plan summary sentences, or nil when the kernel refused the plan so
// an outdated "all your income" summary never stands above invalid input.
func comesToProposed(ctx context.Context, got proposed) []design.Sentence {
	if len(got.problems) > 0 {
		return nil
	}
	return comesTo(ctx, got.Proposal)
}

// comesTo says what a plan gives out, and whether that fits.
func comesTo(ctx context.Context, plan budgets.Proposal) []design.Sentence {
	say := func(key string, parts ...design.Part) design.Sentence {
		return design.Say("web.budgets.next."+key, parts...)
	}
	total := design.Figure("amount", design.AmountText(plan.Total.Amount), design.Plain)
	var out []design.Sentence
	switch free := plan.Unassigned; {
	case free == nil:
		out = append(out, say("total", total))
	case free.IsNegative():
		out = append(out, say("total", total), say("over", design.Figure("amount", design.AmountText(free.Abs()), design.Bad)))
	case free.IsZero():
		out = append(out, say("full", total))
	default:
		out = append(out, say("gives", total, design.Word("free", design.AmountText(*free))))
	}
	if plan.NoRoom {
		out = append(out, say("noFit", design.Figure("amount", design.AmountText(plan.Fixed.Amount), design.Watch)))
	}
	missing := slices.Sorted(slices.Values(slices.Concat(plan.Total.Missing, plan.Income.Missing)))
	if len(missing) > 0 {
		out = append(out, design.Say("web.budgets.answer.partial", design.Word("currencies", design.Listed(ctx, slices.Compact(missing)))))
	}
	return out
}

func (v *planner) rows(ctx context.Context, t *rx.Track, got proposed) []design.AmountRow {
	plan := got.Proposal
	typed := v.typed.Get(t)
	rowErr := make(map[string]kernel.Problem, len(got.problems))
	for _, prob := range got.problems {
		if _, seen := rowErr[prob.Field]; !seen {
			rowErr[prob.Field] = prob
		}
	}
	var out []design.AmountRow
	for _, row := range plan.Rows {
		if !row.Included {
			continue
		}
		line := design.AmountRow{ID: row.ID, Title: row.Name, Detail: detail(ctx, plan, row), Currency: row.Amount.Currency, Amount: &row.Amount}
		if row.Part == budgets.Needs || row.Part == budgets.Wants {
			line.Tag = i18n.T(ctx, "web.budgets.next.part."+string(row.Part))
			line.TagLabel = i18n.T(ctx, "web.budgets.next.part."+string(row.Part)+".switch", design.Named("name", row.Name))
		}
		if amount, own := typed[row.ID]; own && !row.TakesRest {
			line.Amount = amount
		}
		switch prob, refused := rowErr[row.ID]; {
		case refused:
			line.Note = design.Use(ctx).Problem(&kernel.InvalidError{Problems: []kernel.Problem{prob}})
			line.NoteTone = design.Bad
		case len(row.Missing) > 0:
			line.Note, line.NoteTone = i18n.T(ctx, "web.budgets.row.rate", i18n.Str("currencies", design.Listed(ctx, row.Missing))), design.Watch
		case row.TakesRest:
			line.Worked, line.Note = true, i18n.T(ctx, "web.budgets.next.takesRest")
		case row.Running:
			line.Note = i18n.T(ctx, "web.budgets.next.running")
		case row.Period != budgets.Monthly:
			line.Note = i18n.T(ctx, "web.budgets.period."+string(row.Period))
		}
		out = append(out, line)
	}
	return out
}

// detail is what helps to choose an amount: what was spent, and what the budget has now.
func detail(ctx context.Context, plan budgets.Proposal, row budgets.ProposalRow) string {
	current, month := i18n.Str("amount", design.AmountText(row.Current)), i18n.Str("month", design.ShortMonth(plan.SpentIn))
	switch {
	case row.Spent != nil && row.New:
		return i18n.T(ctx, "web.budgets.next.spent", i18n.Str("spent", design.AmountText(*row.Spent)), month)
	case row.Spent != nil:
		return i18n.T(ctx, "web.budgets.next.row", i18n.Str("spent", design.AmountText(*row.Spent)), month, current)
	case !row.New:
		return i18n.T(ctx, "web.budgets.next.current", current)
	}
	return ""
}

// saveFooter keeps the total and Cancel + Save pinned at the bottom of the drawer.
func (v *planner) saveFooter(ctx context.Context, now rx.Getter[proposed], summary h.Node) h.Node {
	hasChanges := func(plan budgets.Proposal) bool {
		return len(plan.Plan.New)+len(plan.Plan.Changes)+len(plan.Plan.Needs) > 0
	}
	cancel := design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: "cancel-plan"}, Label: kit.Msg("web.cancel"), Variant: kit.Ghost,
		OnClick: v.plan.back,
	})
	save := design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: "save-plan", Disabled: func(t *rx.Track) bool {
			got := now(t)
			return got.of != v.ask.Get(t) || len(got.problems) > 0 || !hasChanges(got.Proposal)
		}},
		Label: kit.Msg("web.budgets.next.save"), Busy: v.do.IsBusy, Variant: kit.Primary,
		OnClick: func() {
			plan := now(rx.Untracked()).Proposal
			count := changedBudgets(plan, v.parts.Peek())
			v.do.Run(design.RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return v.plan.area.SavePlan(ctx, plan.Plan) },
				Done: kit.Lit(design.Plural(ctx, "web.budgets.next.saved", count, i18n.Str("month", design.Month(plan.Month)))),
				Then: func(kernel.Receipt) { v.saved.Set(true); v.plan.back() },
			})
		},
	})
	return design.StickyFooter(ctx, summary, cancel, save)
}

// changedBudgets counts distinct budgets touched by a saved plan so toggling a row's Need/Want
// mark alongside changing its amount never reports more changed budgets than exist.
func changedBudgets(plan budgets.Proposal, toggled map[string]budgets.PlanPart) int {
	seen := make(map[string]bool, len(plan.Plan.Changes))
	for _, c := range plan.Plan.Changes {
		seen[c.ID] = true
	}
	count := len(seen) + len(plan.Plan.New)
	if len(plan.Plan.Needs) > 0 {
		extra := 0
		for _, row := range plan.Rows {
			if row.New || seen[row.ID] {
				continue
			}
			if _, ok := toggled[row.ID]; ok {
				extra++
			}
		}
		if extra == 0 && count == 0 {
			extra = len(plan.Plan.Needs)
		}
		count += extra
	}
	return count
}
