// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	storedrules "github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
)

// AddSampleHistory gives the sample household four weeks of changes by its two adults, for the
// preview. Some records are first set back to how they could have been; then the commands of the
// kernel bring them to where the sample has them, each on a day of its own past. So the history is
// what the kernel writes, and the household ends as it was, with three events more: what the
// nursery costs so far, a weekend away, and a wedding that nothing has been paid for. It must never meet anybody's own
// household.
func AddSampleHistory(ctx context.Context, app *appstate.App) error {
	return addSampleHistory(ctx, app, app.ClockNow())
}

func addSampleHistory(ctx context.Context, app *appstate.App, now time.Time) error {
	s := &sampleStory{db: app.Store(), real: now}
	k, err := kernel.New(kernel.Config{Storage: storage{app.Store()}, Clock: s, Identity: s, Log: app.Log(), Reactions: reactions(), Invariants: invariants()})
	if err != nil {
		return err
	}
	if err := s.setBack(); err != nil {
		return fmt.Errorf("apphost: set the sample back: %w", err)
	}
	for _, step := range newSampleWork(s, k).steps() {
		// The clock only moves forward, and no two entries have the same time: their order rules undo.
		if !step.at.After(s.now) || step.at.After(s.real) {
			return fmt.Errorf("apphost: %s in the history of the sample is out of order", step.name)
		}
		s.now, s.who = step.at, step.who
		if err := step.do(ctx); err != nil {
			return fmt.Errorf("apphost: %s in the history of the sample: %w", step.name, err)
		}
	}
	return nil
}

const (
	sampleMarcus = "m-marcus"
	samplePriya  = "m-priya"
)

// sampleStory is the clock and the member of the commands of the history.
type sampleStory struct {
	db        *store.SQLiteStore
	real, now time.Time
	who       string
	// kept are the records that setBack took away and a command brings back.
	rule storedrules.Rule
	task domain.Task
}

func (s *sampleStory) Now() time.Time { return s.now }

func (s *sampleStory) Actor() kernel.Actor {
	return kernel.Actor{MemberID: s.who, Role: domain.RoleOwner}
}

// on is a time of day some days ago.
func (s *sampleStory) on(daysAgo, hour, minute int) time.Time {
	y, m, d := s.real.Date()
	return time.Date(y, m, d-daysAgo, hour, minute, 0, 0, s.real.Location()) // moment: when somebody did something
}

// found returns a record of the sample. Without it the household is not the sample.
func found[T any](get func(string) (T, bool, error), id string) (T, error) {
	value, there, err := get(id)
	if err == nil && !there {
		err = fmt.Errorf("%w: %s", kernel.ErrNotFound, id)
	}
	return value, err
}

// earlier stores a record as it was before the history changed it.
func earlier[T any](get func(string) (T, bool, error), put func(T) error, id string, was func(*T)) error {
	value, err := found(get, id)
	if err != nil {
		return err
	}
	was(&value)
	return put(value)
}

const (
	sampleVisit  = "tx-ob-2026-06"
	sampleDouble = "tx-example-double"

	sampleNursery  = "example-nursery"
	sampleWeekend  = "example-weekend"
	sampleRegistry = "tx-babyreg-2026-06"
	sampleGetaway  = "tx-2026-06-getaway"
)

// setBack happens past the kernel, and all of it before the first command: the kernel does not undo
// what something else has written over.
func (s *sampleStory) setBack() error {
	db := s.db
	task := func(id string, was func(*domain.Task)) func() error {
		return func() error { return earlier(db.GetTask, db.PutTask, id, was) }
	}
	open := func(t *domain.Task) { t.Status = domain.StatusOpen }
	bill := func(id string, amount int64) func() error {
		return func() error {
			return earlier(db.GetRecurring, db.PutRecurring, id, func(r *domain.Recurring) { r.Amount = money.New(amount, r.Amount.Currency) })
		}
	}
	filed := func(id, category string) func() error {
		return func() error {
			return earlier(db.GetTransaction, db.PutTransaction, id, func(t *domain.Transaction) { t.CategoryID = category })
		}
	}
	for _, do := range []func() error{
		task("task-h-faucet", func(t *domain.Task) { t.MemberID = sampleMarcus }),
		task("task-h-hvac", func(t *domain.Task) { t.Due = t.Due.AddDate(0, 0, -14) }),
		task("task-h-pediatrician", func(t *domain.Task) { t.Priority = domain.PriorityMedium }),
		task("task-h-curtains", open), task("task-groceries-unitprice", open), task("task-done-refi", open), task("task-transport-done", open),
		bill("rec-gym", -45_00), bill("rec-insurance", -432_00), bill("rec-subs", -35_00),
		filed("tx-nursery-2026-05", "cat-shopping"), filed("tx-ultrasound-2026-05", "cat-health"), filed("tx-ob-2026-04", "cat-health"),
		func() error {
			return earlier(db.GetGoal, db.PutGoal, "goal-emergency", func(g *domain.Goal) { g.TargetDate = g.TargetDate.AddDate(0, -5, 0) })
		},
		func() error {
			return earlier(db.GetCategory, db.PutCategory, "cat-vices", func(c *domain.Category) { c.Name = "Little treats" })
		},
		func() error {
			return earlier(db.GetBudget, db.PutBudget, "bud-vices", func(b *domain.Budget) { b.Name = "Little treats" })
		},
		func() error {
			return earlier(db.GetRule, func(r storedrules.Rule) error { _, err := db.DeleteRule(r.ID); return err }, "rule-instacart", func(r *storedrules.Rule) { s.rule = *r })
		},
		func() error {
			return earlier(db.GetTask, func(t domain.Task) error { _, err := db.DeleteTask(t.ID); return err }, "task-h-plants", func(t *domain.Task) { s.task = *t })
		},
		s.furnish,
	} {
		if err := do(); err != nil {
			return err
		}
	}
	return nil
}

// furnish stores the event the household has been paying for since before the history. It goes past the
// kernel, whose command would give it everything that was spent since its first day.
func (s *sampleStory) furnish() error {
	first, err := found(s.db.GetTransaction, "tx-nursery-2026-05")
	if err != nil {
		return err
	}
	if err := s.db.PutEvent(domain.Event{ID: sampleNursery, Name: "Nursery", Start: first.Date, Note: "Paint first, then the furniture", Planned: planned(4000_00), CreatedAt: first.Date}); err != nil {
		return err
	}
	for _, id := range []string{first.ID, "tx-receipt-hardware-2026-06", "tx-card-nursery", "tx-goalfunded-crib"} {
		if err := s.db.PutTxnLink(domain.EventLink(sampleNursery, id, first.Date)); err != nil {
			return err
		}
	}
	return nil
}

// planned is what an event was to cost. The sample household counts in dollars.
func planned(cents int64) *money.Money { return new(money.New(cents, "USD")) }

type sampleStep struct {
	name string
	at   time.Time
	who  string
	do   func(context.Context) error
}

// just is a step of one command.
func just[R any](do func(context.Context) (R, error)) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := do(ctx)
		return err
	}
}

// changed is a step that reads something and saves it changed.
func changed[T, R any](read func(context.Context) (T, error), save func(context.Context, T) (R, error)) func(context.Context) error {
	return func(ctx context.Context) error {
		now, err := read(ctx)
		if err != nil {
			return err
		}
		_, err = save(ctx, now)
		return err
	}
}

// onRecord reads a record for changed.
func onRecord[T any](get func(string) (T, bool, error), id string) func(context.Context) (T, error) {
	return func(context.Context) (T, error) { return found(get, id) }
}

// sampleWork is what the two adults do, with the areas they do it in.
type sampleWork struct {
	*sampleStory
	todo       tasks.API
	ledger     transactions.API
	bills      recurring.API
	plan       budgets.API
	outings    events.API
	categories categories.API
	goals      goals.API
	rules      rules.API
	history    activity.API
	imports    documents.API
}

func newSampleWork(s *sampleStory, k *kernel.Kernel) *sampleWork {
	return &sampleWork{sampleStory: s, todo: tasks.New(k), ledger: transactions.New(k), bills: recurring.New(k), plan: budgets.New(k), outings: events.New(k),
		categories: categories.New(k), goals: goals.New(k), rules: rules.New(k), history: activity.New(k), imports: documents.New(k)}
}

func (w *sampleWork) steps() []sampleStep {
	return slices.Concat(w.firstWeek(), w.secondWeek(), w.thirdWeek(), w.lastWeek())
}

func (w *sampleWork) firstWeek() []sampleStep {
	return []sampleStep{
		{"assign", w.on(27, 8, 40), samplePriya, just(func(ctx context.Context) (tasks.Outcome, error) {
			return w.todo.Assign(ctx, samplePriya, "task-h-faucet")
		})},
		{"rule", w.on(26, 19, 5), samplePriya, just(func(ctx context.Context) (kernel.Receipt, error) {
			return w.rules.Add(ctx, rules.Draft{ID: w.rule.ID, Text: w.rule.Match, Category: w.rule.SetCategoryID})
		})},
		{"gym", w.on(24, 12, 30), sampleMarcus, w.raised("rec-gym", -50_00)},
		{"insurance", w.on(24, 12, 34), sampleMarcus, w.raised("rec-insurance", -460_00)},
		{"nursery", w.on(22, 21, 10), samplePriya, w.filed("cat-baby", "tx-nursery-2026-05")},
		{"doctors", w.on(22, 21, 12), samplePriya, w.filed("cat-baby", "tx-ultrasound-2026-05", "tx-ob-2026-04")},
	}
}

func (w *sampleWork) secondWeek() []sampleStep {
	return []sampleStep{
		{"goal", w.on(20, 9, 15), sampleMarcus, changed(onRecord(w.db.GetGoal, "goal-emergency"), func(ctx context.Context, goal domain.Goal) (kernel.Receipt, error) {
			return w.goals.SetDay(ctx, goal.ID, goal.TargetDate.AddDate(0, 5, 0))
		})},
		{"curtains", w.on(19, 17, 45), samplePriya, w.done("task-h-curtains")},
		{"refinancing", w.on(17, 13, 0), sampleMarcus, w.done("task-done-refi")},
		{"category", w.on(16, 18, 20), samplePriya, changed(func(ctx context.Context) (categories.Form, error) {
			return w.categories.Form(ctx, "cat-vices", "")
		}, func(ctx context.Context, form categories.Form) (kernel.Receipt, error) {
			form.Draft.ID, form.Draft.Name = "cat-vices", "Everyday extras"
			return w.categories.Edit(ctx, form.Draft)
		})},
		{"budget", w.on(16, 18, 22), samplePriya, changed(w.budget("bud-vices"), func(ctx context.Context, form budgets.Form) (kernel.Receipt, error) {
			form.Name = "Everyday extras"
			return w.plan.Edit(ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
		})},
	}
}

func (w *sampleWork) thirdWeek() []sampleStep {
	return []sampleStep{
		{"later", w.on(13, 10, 0), samplePriya, changed(onRecord(w.db.GetTask, "task-h-hvac"), func(ctx context.Context, task domain.Task) (tasks.Outcome, error) {
			return w.todo.RescheduleTo(ctx, task.Due.AddDate(0, 0, 14), task.ID)
		})},
		{"weekend", w.on(13, 21, 0), sampleMarcus, changed(onRecord(w.db.GetTransaction, sampleGetaway), func(ctx context.Context, stay domain.Transaction) (events.Tagged, error) {
			return w.outings.Add(ctx, events.Draft{ID: sampleWeekend, Name: "Weekend away", FirstDay: stay.Date.AddDate(0, 0, -1), LastDay: stay.Date.AddDate(0, 0, 1), Planned: planned(600_00)})
		})},
		{"music is not the weekend", w.on(13, 21, 2), sampleMarcus, w.notTheWeekend("tx-2026-06-spotify")},
		{"nor is the membership", w.on(13, 21, 3), sampleMarcus, w.notTheWeekend("tx-2026-06-prime")},
		// The visit is in the books already. Somebody enters it a second time, and somebody notices.
		{"visit", w.on(12, 16, 20), samplePriya, changed(onRecord(w.db.GetTransaction, sampleVisit), func(ctx context.Context, t domain.Transaction) (kernel.Receipt, error) {
			amount := t.Amount.Neg()
			return w.ledger.Add(ctx, transactions.Draft{ID: sampleDouble, Amount: &amount, Payee: t.Payee, CategoryID: t.CategoryID, AccountID: t.AccountID,
				Day: t.Date, Note: t.Note, Tags: t.Tags, MemberIDs: t.Owners(), Cleared: t.Cleared, Custom: t.Custom})
		})},
		{"twice", w.on(11, 7, 50), sampleMarcus, changed(w.payments(sampleDouble), func(ctx context.Context, twice []transactions.Ref) (kernel.Receipt, error) {
			return w.ledger.Remove(ctx, twice)
		})},
		{"registry", w.on(10, 12, 10), samplePriya, just(func(ctx context.Context) (kernel.Receipt, error) {
			return w.outings.SetTagged(ctx, sampleNursery, sampleRegistry, true)
		})},
		{"streaming", w.on(9, 20, 30), sampleMarcus, w.raised("rec-subs", -38_00)},
		{"raise", w.on(8, 18, 0), sampleMarcus, changed(w.budget("bud-dining"), func(ctx context.Context, form budgets.Form) (kernel.Receipt, error) {
			return w.plan.Raise(ctx, budgets.Raise{ID: form.ID, Stamp: form.Stamp, Day: w.now, Amount: money.New(60_00, form.Amount.Currency)})
		})},
		{"no raise", w.on(8, 21, 15), samplePriya, changed(w.newest(activity.Ref{Kind: activity.Budget, ID: "bud-dining"}), func(ctx context.Context, raise activity.Plan) (kernel.Receipt, error) {
			return w.history.Undo(ctx, raise.Change.ID, raise.Stamp)
		})},
	}
}

func (w *sampleWork) lastWeek() []sampleStep {
	today := dateutil.CalendarDayUTC(w.real)
	return []sampleStep{
		{"import", w.on(6, 19, 40), samplePriya, w.importStatement},
		{"unit prices", w.on(5, 11, 25), samplePriya, w.done("task-groceries-unitprice")},
		{"gas", w.on(5, 18, 5), sampleMarcus, w.done("task-transport-done")},
		{"urgent", w.on(3, 9, 30), samplePriya, just(func(ctx context.Context) (tasks.Outcome, error) {
			return w.todo.Prioritize(ctx, tasks.High, "task-h-pediatrician")
		})},
		// Nothing has been paid for it yet, and it says so.
		{"wedding", w.on(2, 20, 50), sampleMarcus, just(func(ctx context.Context) (events.Tagged, error) {
			return w.outings.Add(ctx, events.Draft{ID: "example-wedding", Name: "Wedding", FirstDay: today.AddDate(0, 3, 0), LastDay: today.AddDate(0, 3, 1), Planned: planned(12000_00)})
		})},
		{"plants", w.on(1, 15, 10), samplePriya, just(func(ctx context.Context) (kernel.Receipt, error) {
			return w.todo.Add(ctx, tasks.Draft{ID: w.task.ID, Fields: tasks.Fields{Title: w.task.Title, Priority: tasks.Low, MemberID: w.task.MemberID}})
		})},
	}
}

func (w *sampleWork) done(ids ...string) func(context.Context) error {
	return just(func(ctx context.Context) (tasks.Outcome, error) { return w.todo.Complete(ctx, ids...) })
}

func (w *sampleWork) raised(id string, to int64) func(context.Context) error {
	return changed(func(ctx context.Context) (recurring.Form, error) { return w.bills.Form(ctx, id) }, func(ctx context.Context, form recurring.Form) (kernel.Receipt, error) {
		form.Amount = money.New(to, form.Amount.Currency)
		return w.bills.Edit(ctx, form)
	})
}

func (w *sampleWork) filed(category string, ids ...string) func(context.Context) error {
	return changed(w.payments(ids...), func(ctx context.Context, payments []transactions.Ref) (kernel.Receipt, error) {
		return w.ledger.Categorize(ctx, transactions.Categorized{Transactions: payments, CategoryID: category})
	})
}

func (w *sampleWork) payments(ids ...string) func(context.Context) ([]transactions.Ref, error) {
	return func(ctx context.Context) ([]transactions.Ref, error) { return w.ledger.Refs(ctx, ids) }
}

func (w *sampleWork) budget(id string) func(context.Context) (budgets.Form, error) {
	return func(ctx context.Context) (budgets.Form, error) { return w.plan.Form(ctx, id, w.now) }
}

// notTheWeekend takes a payment out of the weekend that only happens to be of the same days. Some
// come once a year, and are not there in every month.
func (w *sampleWork) notTheWeekend(id string) func(context.Context) error {
	return func(ctx context.Context) error {
		if _, there, err := w.db.GetTransaction(id); err != nil || !there {
			return err
		}
		_, err := w.outings.SetTagged(ctx, sampleWeekend, id, false)
		return err
	}
}

// newest is the last change of a record, ready to be undone.
func (w *sampleWork) newest(record activity.Ref) func(context.Context) (activity.Plan, error) {
	return func(ctx context.Context) (activity.Plan, error) {
		page, err := w.history.Page(ctx, activity.View{Record: record})
		if err != nil || len(page.Days) == 0 {
			return activity.Plan{}, cmp.Or(err, kernel.ErrNotFound)
		}
		return w.history.Plan(ctx, page.Days[0].Changes[0].ID)
	}
}

// importStatement brings in a file of the bank with what the ledger has already, so that nothing is
// booked twice.
func (w *sampleWork) importStatement(ctx context.Context) error {
	const account, id = "acct-checking", "import-example"
	all, err := w.db.ListTransactions()
	if err != nil {
		return err
	}
	today := dateutil.CalendarDayUTC(w.now)
	rows := [][]string{{"Date", "Description", "Amount"}}
	for _, t := range all {
		if t.AccountID == account && !t.IsTransfer() && t.Cleared && !t.Date.After(today.AddDate(0, 0, -5)) && !t.Date.Before(today.AddDate(0, 0, -40)) {
			rows = append(rows, []string{t.Date.Format(time.DateOnly), t.Desc, t.Amount.Format(2)})
		}
	}
	var file bytes.Buffer
	if err := csv.NewWriter(&file).WriteAll(rows); err != nil {
		return err
	}
	if _, err := w.imports.Read(ctx, id, documents.File{Name: "joint-checking.csv", AccountID: account, Data: file.Bytes()}); err != nil {
		return err
	}
	return changed(func(ctx context.Context) (documents.Review, error) { return w.imports.Review(ctx, id) }, func(ctx context.Context, review documents.Review) (kernel.Receipt, error) {
		return w.imports.Add(ctx, id, review.Stamp)
	})(ctx)
}
