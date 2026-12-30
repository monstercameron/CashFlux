// SPDX-License-Identifier: MIT

package workflows

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/sweep"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txncontext"
	"github.com/monstercameron/CashFlux/internal/wfpreset"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// area answers API. It shares its commands with service, which answers for the old screen.
type area struct{ s service }

var _ API = area{}

// BookDue books the bills and income that are due and book themselves, and returns how many. That is the work of
// another area, done in the step that saves the run, so that all of a run is one change.
type BookDue func(tx *kernel.Tx) (int, error)

// New returns the workflows of a household.
func New(k *kernel.Kernel, book BookDue) API { return area{service{k, book}} }

// mostRunsOfOne is how many runs a page of one workflow lists.
const mostRunsOfOne = 5

// mostTried is how many of the latest transactions are looked through for one to try a workflow on.
const mostTried = 500

func (a area) canEdit() bool { return a.s.k.Allows(kernel.EditRecords) }

// look answers a query with the workflows and their runs at hand.
func look[T any](ctx context.Context, a area, read func(view) (T, error)) (T, error) {
	return kernel.Query(Quietly(ctx), a.s.k, func(r kernel.Reader) (T, error) {
		v, err := readView(r, a.s.k.Now(), a.s.k.Today())
		v.book = a.s.book
		if err != nil {
			var none T
			return none, err
		}
		return read(v)
	})
}

func (a area) Page(ctx context.Context) (Page, error) {
	page, err := look(ctx, a, func(v view) (Page, error) {
		page := Page{Today: v.today}
		known, err := readNames(v.r, v.now)
		if err != nil {
			return page, err
		}
		flows := slices.SortedStableFunc(slices.Values(v.flows), func(a, b workflow.Workflow) int {
			if (a.Name == "") != (b.Name == "") {
				return strings.Compare(b.Name, a.Name)
			}
			return cmp.Or(byName(a.Name, b.Name), strings.Compare(a.ID, b.ID))
		})
		for _, w := range flows {
			row := v.row(w, known)
			if row.Damaged {
				page.Damaged = append(page.Damaged, row)
				continue
			}
			if !w.Enabled {
				page.Off = append(page.Off, row)
				continue
			}
			page.On = append(page.On, row)
			if !row.NextDay.IsZero() && (page.Next == nil || row.NextDay.Before(page.Next.NextDay)) {
				page.Next = &row
			}
			failure, err := v.failure(w, known)
			if err != nil {
				return page, err
			}
			if failure != nil {
				page.Failed = append(page.Failed, *failure)
			}
		}
		slices.SortStableFunc(page.Failed, func(a, b Failure) int {
			if a.Day.IsZero() != b.Day.IsZero() {
				return a.Day.Compare(b.Day)
			}
			return b.Day.Compare(a.Day)
		})
		return page, nil
	})
	page.CanEdit = a.canEdit()
	return page, err
}

func (a area) Workflow(ctx context.Context, id string) (Details, error) {
	out, err := look(ctx, a, func(v view) (Details, error) {
		w, ok := v.flow(id)
		if !ok {
			return Details{}, fmt.Errorf("workflow %q: %w", id, kernel.ErrNotFound)
		}
		out, err := v.details(w)
		if err != nil {
			return out, err
		}
		for _, run := range v.runs {
			if run.WorkflowID != w.ID || len(out.Last) == mostRunsOfOne {
				continue
			}
			shown, err := v.run(run, false)
			if err != nil {
				return out, err
			}
			out.Last = append(out.Last, shown)
		}
		return out, nil
	})
	out.CanEdit = a.canEdit()
	return out, err
}

// details returns a workflow without its runs.
func (v view) details(w workflow.Workflow) (Details, error) {
	if w.Damaged() {
		return Details{Row: v.row(w, names{}), Today: v.today}, nil
	}
	d, err := readDesk(v.r, v.now, v.today)
	if err != nil {
		return Details{}, err
	}
	out := Details{Row: v.row(w, d.known), Today: v.today, Draft: d.draft(w), Currency: v.home.base}
	if w.ID != RoundUpID && w.ID != SpareMoneyID {
		if stamp, err := kernel.StampOf(v.r, kernel.Workflows, w.ID); err == nil {
			out.Stamp = stamp
		}
	}
	out.Names = v.names(out.Draft.Actions...)
	if out.Draft.Only != nil {
		figure := d.words.figures[out.Draft.Only.Name]
		out.CompareAs = &figure
	}
	out.OnlyOutgoing = outgoingAlternative(out.Draft)
	if w.ID == RoundUpID {
		if out.LeftOut, err = leftOut(v.r, w.Actions[0].Step, v.today); err != nil {
			return out, err
		}
	}
	out.Now, err = v.try(w, d.known)
	return out, err
}

// outgoingAlternative returns txn_amount < -X when a saved workflow flags new transactions for
// review using txn_abs > X, so the page can offer counting spending only without altering saved data.
func outgoingAlternative(d Draft) *Clause {
	if d.Start.Kind != StartTxnAdded || d.Only == nil || d.Only.Name != "txn_abs" || d.Only.Is != More || d.Only.Amount == nil || d.Only.Amount.Amount <= 0 {
		return nil
	}
	if !slices.ContainsFunc(d.Actions, func(a Action) bool { return a.Kind == ActionFlagReview }) {
		return nil
	}
	neg := d.Only.Amount.Neg()
	return &Clause{Name: "txn_amount", Is: Less, Amount: &neg}
}

func (a area) Runs(ctx context.Context, limit int) (Runs, error) {
	return look(ctx, a, func(v view) (Runs, error) {
		out := Runs{Today: v.today}
		for _, run := range v.runs {
			if !did(run) && !troubled(run) {
				continue
			}
			if len(out.Runs) >= limit {
				out.More = true
				break
			}
			shown, err := v.run(run, false)
			if err != nil {
				return out, err
			}
			out.Runs = append(out.Runs, shown)
		}
		return out, nil
	})
}

func (a area) Form(ctx context.Context, seed Seed) (Form, error) {
	form, err := look(ctx, a, func(v view) (Form, error) {
		var out Form
		p, err := kernelread.Preferences(v.r)
		if err != nil {
			return out, err
		}
		if !hasRoundUp(p) {
			out.Ready = append(out.Ready, RoundUpID)
		}
		for _, ready := range wfpreset.All() {
			out.Ready = append(out.Ready, ready.ID)
		}
		d, err := readDesk(v.r, v.now, v.today)
		if err != nil {
			return out, err
		}
		switch {
		case seed.WorkflowID == SpareMoneyID:
			return out, refused("id", ProblemElsewhere)
		case seed.WorkflowID != "":
			w, ok := v.flow(seed.WorkflowID)
			if !ok {
				return out, fmt.Errorf("workflow %q: %w", seed.WorkflowID, kernel.ErrNotFound)
			}
			if err := readable(w); err != nil {
				return out, err
			}
			out.Draft = d.draft(w)
			if w.ID == RoundUpID {
				out.Stamp, err = stampRoundUp(p)
			} else {
				out.Stamp, err = kernel.StampOf(v.r, kernel.Workflows, w.ID)
			}
		default:
			out.Draft, err = v.start(d, seed, out.Ready)
		}
		if err != nil {
			return out, err
		}
		named := ""
		if out.Draft.Only != nil {
			named = out.Draft.Only.Name
		}
		out.Figures = d.words.list(named)
		return out, v.choices(&out)
	})
	form.CanEdit = a.canEdit()
	return form, err
}

// start returns a new workflow.
func (v view) start(d desk, seed Seed, ready []string) (Draft, error) {
	switch {
	case seed.CopyID != "":
		w, ok := v.flow(seed.CopyID)
		if !ok || isMonthly(w.ID) || w.Damaged() {
			return Draft{}, fmt.Errorf("copy workflow %q: %w", seed.CopyID, kernel.ErrNotFound)
		}
		out := d.draft(w)
		out.ID, out.On = kernel.NewID(), false
		return out, nil
	case seed.ReadyID == "":
		return Draft{ID: kernel.NewID(), On: true, Start: Start{Kind: workflow.TriggerManual}}, nil
	case !slices.Contains(ready, seed.ReadyID):
		return Draft{}, refused("ready", ProblemReady)
	case seed.ReadyID == RoundUpID:
		return newRoundUp(v.today), nil
	}
	found, _ := wfpreset.Find(seed.ReadyID)
	return d.draft(found.Instantiate(kernel.NewID(), "")), nil
}

// choices fills in what the fields can choose from. An account that takes no money any more is only
// there while the draft still names it.
func (v view) choices(form *Form) error {
	form.Currency = v.home.base
	named := map[string]bool{}
	for _, a := range form.Draft.Actions {
		named[a.FromAccountID], named[a.ToAccountID] = true, true
	}
	for id, account := range v.home.accounts {
		if transfer.CanReceive(account) || named[id] {
			form.Accounts = append(form.Accounts, Choice{ID: id, Name: account.Name, Currency: account.Currency})
		}
	}
	for id, category := range v.home.categories {
		form.Categories = append(form.Categories, Choice{ID: id, Name: category.Name})
	}
	for _, list := range [][]Choice{form.Accounts, form.Categories} {
		slices.SortFunc(list, func(a, b Choice) int { return cmp.Or(byName(a.Name, b.Name), strings.Compare(a.ID, b.ID)) })
	}
	seen := map[string]bool{}
	if err := kernel.Each(v.r, kernel.Transactions, func(txn domain.Transaction) error {
		for _, tag := range domain.PersonTags(txn.Tags) {
			if tag = strings.TrimSpace(tag); tag != "" && !seen[tag] {
				seen[tag] = true
				form.Tags = append(form.Tags, tag)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	slices.SortFunc(form.Tags, func(a, b string) int { return cmp.Or(byName(a, b), strings.Compare(a, b)) })
	return nil
}

func (a area) Try(ctx context.Context, draft Draft) (Run, error) {
	return look(ctx, a, func(v view) (Run, error) {
		failed := func(problems []kernel.Problem) Run {
			return Run{WorkflowID: draft.ID, Name: strings.TrimSpace(draft.Name), Day: v.today, Failed: true,
				Reason: problems[0].Code, Args: texts(problems[0].Args)}
		}
		d, err := readDesk(v.r, v.now, v.today)
		if err != nil {
			return Run{}, err
		}
		var w workflow.Workflow
		var problems kernel.Problems
		if draft.ID == RoundUpID {
			p, err := kernelread.Preferences(v.r)
			if err != nil {
				return Run{}, err
			}
			_, problems = d.roundUp(draft, p)
		} else {
			before, _ := v.flow(draft.ID)
			if w, problems = d.record(draft, before); before.Damaged() {
				problems = kernel.Problems{}
				problems.Add("id", ProblemDamaged)
			}
		}
		if found := listed(problems); len(found) > 0 {
			return failed(found), nil
		}
		if draft.ID == RoundUpID {
			action := draft.Actions[0].record()
			action.Step = int64(draft.Actions[0].Step) * sweep.Unit(v.home.accounts[action.TransferFromAccountID].Currency, v.home.rates.TwoDecimals)
			w = monthlyWorkflow(RoundUpID, draft.Name, true, v.today, action)
		}
		run, err := v.try(w, d.known)
		run.Name = strings.TrimSpace(draft.Name)
		return run, err
	})
}

// try says what a workflow would do now: it rehearses the run.
func (v view) try(w workflow.Workflow, known names) (Run, error) {
	at := occasion{event: w.Trigger.Kind}
	if w.Trigger.Kind == workflow.TriggerTxnAdded {
		txn, err := v.example(w)
		if err != nil && !isBroken(err) {
			return Run{}, err
		}
		if err == nil && txn == nil {
			none := begin(w, at, v.now)
			none.Problem = ProblemNoTransactions
			out, err := v.run(none, true)
			out.Failed = false // Nothing is wrong with it.
			return out, err
		}
		if txn != nil {
			at.transaction, at.causes = txn, []string{txn.ID}
		}
	}
	run, err := rehearse(v.r, v.now, v.book, w, at)
	if isBroken(err) {
		run.Problem, run.ProblemArgs = known.reason(v.home, w)
		err = nil
	}
	if unrated, ok := err.(unratedError); ok {
		run = begin(w, at, v.now)
		run.Problem, run.ProblemArgs, err = ProblemNotCompared, []string{unrated.currency}, nil
	}
	if kernel.IsUnreadable(err) {
		run = begin(w, at, v.now)
		run.Problem, err = kernel.ProblemUnreadable, nil
	}
	if err != nil {
		return Run{}, err
	}
	return v.run(run, true)
}

// rehearse returns the run that a workflow would have on an occasion.
func rehearse(r kernel.Reader, now time.Time, book BookDue, w workflow.Workflow, at occasion) (run workflow.Run, err error) {
	err = kernel.Rehearse(r, now, func(tx *kernel.Tx) error {
		run, err = newEngine(tx, book).perform(w, at)
		return err
	})
	return run, err
}

// example returns the latest transaction that a workflow would start for. When there is none, it is the latest one that a
// run could not judge either, because its currency has no exchange rate, or nil.
func (v view) example(w workflow.Workflow) (*domain.Transaction, error) {
	all, err := kernel.List(v.r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	newest := make([]*domain.Transaction, 0, len(all))
	for i := range all {
		if !all[i].IsTransfer() && !all[i].OnlyCorrects() {
			newest = append(newest, &all[i])
		}
	}
	slices.SortStableFunc(newest, func(a, b *domain.Transaction) int { return b.Date.Compare(a.Date) })
	if len(newest) == 0 {
		return nil, nil
	}
	w = v.home.asTyped(w)
	facts := facts{r: v.r, now: v.now}
	data, err := facts.data(w)
	if err != nil {
		return nil, err
	}
	var unjudged *domain.Transaction
	for _, t := range newest[:min(len(newest), mostTried)] {
		about := txncontext.New(*t, *data)
		matched, err := workflow.Eval(w.Condition, about)
		if err != nil {
			err = whyBroken(w, t, about, err)
			if _, unrated := err.(unratedError); unrated {
				unjudged = cmp.Or(unjudged, t)
				continue
			}
			return nil, err
		}
		if matched {
			return t, nil
		}
	}
	return unjudged, nil
}

func (a area) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return a.s.do(ctx, "add", kernel.EditRecords, func(tx *kernel.Tx) error {
		switch draft.ID {
		case RoundUpID:
			return addRoundUp(tx, draft)
		case SpareMoneyID:
			return refused("id", ProblemElsewhere)
		}
		d, err := readDesk(tx, tx.Now(), tx.Today())
		if err != nil {
			return err
		}
		w, problems := d.record(draft, workflow.Workflow{})
		if err := problems.Err(); err != nil {
			return err
		}
		w = workflow.Begun(w, workflow.Workflow{}, tx.Today())
		// A schedule moves on when it runs, so a second submit is told apart by everything else.
		return kernel.Create(tx, kernel.Workflows, w, func(w *workflow.Workflow) {
			*w = d.home.asTyped(*w)
			w.Trigger = workflow.Trigger{Kind: w.Trigger.Kind}
		})
	})
}

func (a area) Edit(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return a.s.do(ctx, "edit", kernel.EditRecords, func(tx *kernel.Tx) error {
		switch edit.ID {
		case RoundUpID:
			return editRoundUp(tx, edit)
		case SpareMoneyID:
			return refused("id", ProblemElsewhere)
		}
		before, err := kernel.RequireStamp(tx, kernel.Workflows, edit.ID, edit.Stamp)
		if err := cmp.Or(readable(before), err); err != nil {
			return err
		}
		d, err := readDesk(tx, tx.Now(), tx.Today())
		if err != nil {
			return err
		}
		w, problems := d.record(edit.Draft, before)
		if err := problems.Err(); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Workflows, workflow.Begun(w, before, tx.Today()))
	})
}

func (a area) SetOn(ctx context.Context, id string, on bool) (kernel.Receipt, error) {
	name := "disable"
	if on {
		name = "enable"
	}
	return a.s.do(ctx, name, kernel.EditRecords, func(tx *kernel.Tx) error {
		if isMonthly(id) {
			return setMonthlyOn(tx, id, on)
		}
		w, err := kernel.Require(tx, kernel.Workflows, id)
		if err := cmp.Or(err, readable(w)); err != nil || w.Enabled == on {
			return err
		}
		before := w
		w.Enabled = on
		if w = workflow.Begun(w, before, tx.Today()); on {
			w.Trigger = fromToday(w.Trigger, tx.Today())
			d, err := readDesk(tx, tx.Now(), tx.Today())
			if err != nil {
				return err
			}
			only, _ := d.words.split(d.home.calls.Shown(w.Condition))
			problems := inDraft(d.home.problems(w, d.known), only != nil)
			if err := problems.Err(); err != nil {
				return err
			}
		}
		return kernel.Put(tx, kernel.Workflows, w)
	})
}

func (a area) Remove(ctx context.Context, id string) (kernel.Receipt, error) {
	return a.s.do(ctx, "remove", kernel.EditRecords, func(tx *kernel.Tx) error {
		switch id {
		case RoundUpID:
			return removeRoundUp(tx)
		case SpareMoneyID:
			return refused("id", ProblemElsewhere)
		}
		_, err := kernel.Require(tx, kernel.Workflows, id)
		if err == nil {
			_, err = kernel.Delete(tx, kernel.Workflows, id)
		}
		return err
	})
}

func (a area) Run(ctx context.Context, workflowID, pressID string) (Ran, error) {
	var out Ran
	receipt, err := a.s.do(ctx, "run", kernel.EditRecords, func(tx *kernel.Tx) error {
		w, err := readFlow(tx, workflowID, tx.Today())
		if err := cmp.Or(err, readable(w)); err != nil {
			return err
		}
		switch {
		case strings.TrimSpace(pressID) == "":
			return refused("press", ProblemID)
		case !w.Enabled:
			return refused("id", ProblemOff)
		case w.Trigger.Kind == workflow.TriggerTxnAdded:
			return refused("start.kind", ProblemNeedsTransaction)
		}
		e := newEngine(tx, a.s.book)
		at := occasion{event: workflow.TriggerManual, runID: pressID}
		run, err := e.run(w, at)
		if isBroken(err) {
			run, err = e.refuse(w, at)
		}
		if err != nil {
			return err
		}
		v, err := readView(tx, tx.Now(), tx.Today())
		if err != nil {
			return err
		}
		out.Run, err = v.run(run, false)
		return err
	})
	if err != nil {
		return Ran{}, err
	}
	out.Receipt = receipt
	return out, nil
}

func (a area) RunDue(ctx context.Context) (Due, error) {
	var out Due
	receipt, err := a.s.runDue(ctx, func(tx *kernel.Tx, e *engine) error {
		out.Runs = nil
		runs := slices.Concat(e.runs, e.refused)
		if len(runs) == 0 {
			return nil
		}
		v, err := readView(tx, tx.Now(), tx.Today())
		if err != nil {
			return err
		}
		for _, run := range runs {
			shown, err := v.run(run, false)
			if err != nil {
				return err
			}
			out.Runs = append(out.Runs, shown)
		}
		return nil
	})
	if !receipt.Changed() {
		out.Runs = nil
	}
	out.Receipt = receipt
	return out, err
}
