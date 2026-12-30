// SPDX-License-Identifier: MIT

package routines_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

const day = 24 * time.Hour

func usd(amount int64) money.Money { return money.New(amount, "USD") }

// date is a day of March, when the household is first opened on the ninth.
func date(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

// household fills the window with accounts and budgets and saves them. Nothing is due.
func (w *window) household(t *testing.T) {
	t.Helper()
	for _, id := range []string{"checking", "savings"} {
		kind := domain.TypeChecking
		if id == "savings" {
			kind = domain.TypeSavings
		}
		ok(t, w.app.PutAccount(domain.Account{ID: id, Name: id, Currency: "USD", Class: domain.ClassAsset, Type: kind,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(100000)}))
	}
	for _, id := range []string{"dining", "fun"} {
		ok(t, w.app.PutCategory(domain.Category{ID: id, Name: id, Kind: domain.KindExpense}))
		ok(t, w.app.PutBudget(domain.Budget{ID: id, Name: id, CategoryID: id, Period: domain.PeriodMonthly, Limit: usd(20000),
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}))
	}
	w.pass(time.Minute)
}

func (w *window) bill(t *testing.T, id, account string, due time.Time) {
	t.Helper()
	ok(t, w.app.PutRecurring(domain.Recurring{ID: id, Label: id, Amount: usd(-4000), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: account, Autopost: true}))
}

func (w *window) workflow(t *testing.T, id string, starts workflow.Trigger, does workflow.Action) {
	t.Helper()
	ok(t, w.app.Store().PutWorkflow(workflow.Workflow{ID: id, Name: id, Enabled: true, Trigger: starts, Actions: []workflow.Action{does}}))
}

func (w *window) prefers(t *testing.T, preferences string) {
	t.Helper()
	ok(t, w.app.Store().SetSettingKV("cashflux:prefs", preferences))
}

func (w *window) count(desc string) int {
	return len(slices.DeleteFunc(w.rows(), func(row string) bool { return row != desc }))
}

// lent is what a budget gave to others in April.
func (w *window) lent(t *testing.T, id string) int64 {
	t.Helper()
	for _, budget := range w.app.Budgets() {
		if budget.ID == id {
			return -budget.PeriodBoosts["2026-04-01"]
		}
	}
	t.Fatalf("there is no budget %s", id)
	return 0
}

// duties is each work of the app: prepare makes it due after the evening on which the household is saved,
// and done counts how often it was done.
var duties = map[string]struct {
	later   time.Duration
	prepare func(*testing.T, *window)
	done    func(*testing.T, *window) int
}{
	"a due bill is booked": {day,
		func(t *testing.T, w *window) { w.bill(t, "Rent", "checking", date(10)) },
		func(_ *testing.T, w *window) int { return w.count("Rent") }},
	"a cover repeats": {30 * day,
		func(t *testing.T, w *window) {
			ok(t, w.app.PutBudget(domain.Budget{ID: "dining", Name: "dining", CategoryID: "dining", Period: domain.PeriodMonthly, Limit: usd(20000),
				OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, RecurringCover: &domain.RecurringCover{AmountMinor: 1000,
					LastAppliedPeriod: "2026-03-01", Sources: []domain.CoverShare{{BudgetID: "fun", Weight: 1}}}}))
		},
		func(t *testing.T, w *window) int { return int(w.lent(t, "fun")) / 1000 }},
	"the monthly sweep runs": {30 * day,
		func(t *testing.T, w *window) {
			w.prefers(t, `{"sweepEnabled":true,"sweepFromAccountId":"checking","sweepToAccountId":"savings","sweepBufferMinor":5000,"sweepLastPeriod":"2026-03"}`)
		},
		func(_ *testing.T, w *window) int { return w.count("Surplus sweep") / 2 }},
	"the monthly round-up runs": {30 * day,
		func(t *testing.T, w *window) {
			ok(t, w.app.PutTransaction(domain.Transaction{ID: "coffee", AccountID: "checking", Date: date(5), Desc: "Coffee", Amount: usd(-325)}))
			w.prefers(t, `{"roundUpEnabled":true,"roundUpFromAccountId":"checking","roundUpToAccountId":"savings","roundUpLastPeriod":"2026-03"}`)
		},
		func(_ *testing.T, w *window) int { return w.count("Round-up savings") / 2 }},
	"a document is about to run out": {day,
		func(t *testing.T, w *window) {
			ok(t, w.app.PutArtifact(domain.Artifact{ID: "policy", Name: "policy.pdf", Kind: artifacts.KindDocument, MIME: "application/pdf"}))
			accounts := w.app.Accounts()
			at := slices.IndexFunc(accounts, func(a domain.Account) bool { return a.ID == "checking" })
			accounts[at].DocRefs = []domain.AccountDocRef{{ArtifactID: "policy", Label: "Insurance", ExpiresAt: date(10).AddDate(0, 0, 30)}}
			ok(t, w.app.PutAccount(accounts[at]))
		},
		func(_ *testing.T, w *window) int { return len(w.app.Tasks()) }},
	"a schedule has come": {day,
		func(t *testing.T, w *window) {
			w.workflow(t, "weekly", workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: domain.CadenceWeekly, NextRun: date(10)},
				workflow.Action{Kind: workflow.ActionCreateTask, Title: "Look at the week"})
		},
		func(_ *testing.T, w *window) int { return len(w.app.Tasks()) }},
	"a workflow waits for a bill": {day,
		func(t *testing.T, w *window) {
			w.bill(t, "Rent", "checking", date(10)) // it books itself, and its next due date is a month away then
			w.workflow(t, "rent", workflow.Trigger{Kind: workflow.TriggerBillDue}, workflow.Action{Kind: workflow.ActionCreateTask, Title: "Look at the rent"})
		},
		func(_ *testing.T, w *window) int { return len(w.app.Tasks()) }},
	"a workflow leaves work to others": {day,
		func(t *testing.T, w *window) {
			ok(t, w.app.Store().PutRule(rules.Rule{ID: "coffee", Match: "Coffee", SetCategoryID: "dining"}))
			ok(t, w.app.PutTransaction(domain.Transaction{ID: "coffee", AccountID: "checking", Date: date(5), Desc: "Coffee", Amount: usd(-325)}))
			w.workflow(t, "sort", workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: domain.CadenceWeekly, NextRun: date(10)}, workflow.Action{Kind: workflow.ActionApplyRules})
		},
		func(t *testing.T, w *window) int {
			left, err := w.host.OldWorkflows.Errands(t.Context())
			ok(t, err)
			runs, err := w.host.Workflows.Runs(t.Context(), 10)
			ok(t, err)
			return len(runs.Runs) - len(left)
		}},
	"an alert is raised": {day,
		func(t *testing.T, w *window) {
			ok(t, w.app.PutTask(domain.Task{ID: "passport", Title: "Passport", Due: date(9), Status: domain.StatusOpen, Priority: domain.PriorityHigh}))
		},
		func(t *testing.T, w *window) int {
			count := 0
			bell, err := w.host.Notifications.Bell(t.Context())
			ok(t, err)
			for _, alert := range bell.NeedsYou {
				if alert.About.ID == "passport" {
					count++
				}
			}
			return count
		}},
}

// The household is opened a day or a month later and the work is done. Opened again, nothing is added, and
// nothing is written.
func TestTheHouseholdIsOpenedLater(t *testing.T) {
	for name, duty := range duties {
		t.Run(name, func(t *testing.T) {
			c := newComputer()
			first := c.window(t)
			first.household(t)
			duty.prepare(t, first)
			first.pass(time.Minute)
			if got := duty.done(t, first); got != 0 {
				t.Fatalf("it is done %d times before it is due", got)
			}
			c.close()
			c.now = c.now.Add(duty.later)
			next := c.window(t)
			c.pass(5 * time.Minute)
			if got := duty.done(t, next); got != 1 {
				t.Fatalf("it is done %d times, want once", got)
			}
			c.close()
			writes := c.disk.writes
			again := c.window(t)
			c.pass(5 * time.Minute)
			if got := duty.done(t, again); got != 1 {
				t.Errorf("opened again, it is done %d times", got)
			}
			if c.disk.writes != writes {
				t.Errorf("opened again, it writes %d times", c.disk.writes-writes)
			}
			if notes := again.notes(t); len(notes) != 0 {
				t.Errorf("it complains: %v", notes)
			}
		})
	}
}

// The app stays open, over midnight or while the computer sleeps.
func TestANewDayBegins(t *testing.T) {
	for name, duty := range duties {
		t.Run(name, func(t *testing.T) {
			c := newComputer()
			w := c.window(t)
			w.household(t)
			duty.prepare(t, w)
			w.pass(time.Minute)
			c.sleep(duty.later)
			if got := duty.done(t, w); got != 1 {
				t.Errorf("it is done %d times, want once", got)
			}
		})
	}
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.bill(t, "Rent", "checking", date(10)) // it is the tenth in UTC already
	c.pass(3*time.Hour - 2*time.Minute)
	if w.count("Rent") != 0 {
		t.Error("the day begins too early")
	}
	c.pass(4 * time.Minute)
	if w.count("Rent") != 1 {
		t.Error("nothing happens at midnight")
	}
}

// The app was closed from March to June. It moves the change of May, and says once that April was left out.
func TestItSaysWhichRoundUpsWereLeftOut(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	for i, bought := range []time.Time{date(5).AddDate(0, 1, 0), date(5).AddDate(0, 2, 0)} {
		ok(t, w.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("coffee", i), AccountID: "checking", Date: bought, Desc: "Coffee", Amount: usd(-325)}))
	}
	w.prefers(t, `{"roundUpEnabled":true,"roundUpFromAccountId":"checking","roundUpToAccountId":"savings","roundUpLastPeriod":"2026-04"}`)
	w.pass(time.Minute)
	told := func() (texts []string) {
		page, err := w.host.Notifications.Page(t.Context(), notifications.Lens{Tab: notifications.Watching})
		ok(t, err)
		for _, entry := range page.Entries {
			for _, a := range entry.Alerts {
				if a.Title.Key == "routines.leftOut" {
					texts = append(texts, a.Body.String())
				}
			}
		}
		return texts
	}
	for range 2 {
		c.sleep(92 * day / 2)
	}
	c.sleep(day)
	got := told()
	if len(got) != 1 || !strings.Contains(got[0], "payments in April 2026 was not moved") || w.count("Round-up savings") != 2 {
		t.Errorf("it says %q", got)
	}
}

// The rent is late, and its payment is entered for tomorrow. Tomorrow it pays the rent, and the app does not book
// the rent a second time when it books what is due.
func TestAPaymentForTomorrowPaysTheRentTomorrow(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	today := w.host.Kernel.Today()
	ok(t, w.app.PutRecurring(domain.Recurring{ID: "Rent", Label: "Rent", Amount: usd(-4000), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, -10), AccountID: "checking"}))
	ok(t, w.app.PutTransaction(domain.Transaction{ID: "paid", AccountID: "checking", Desc: "Rent", Payee: "Rent", Date: today.AddDate(0, 0, 1), Amount: usd(-4000)}))
	w.pass(time.Minute)
	matches := func() (n int) {
		for _, link := range w.app.TxnLinks() {
			if link.Primary() == "paid" {
				n++
			}
		}
		return n
	}
	if matches() != 0 {
		t.Fatal("it pays before its day")
	}
	c.sleep(24 * time.Hour)
	if matches() != 1 {
		t.Error("nobody looks for payments when a day begins")
	}
}

// While this window may not work, everything waits. It is done as soon as it may.
func TestItWaits(t *testing.T) {
	due := func(t *testing.T) (*computer, *window) {
		t.Helper()
		c := newComputer()
		w := c.window(t)
		w.household(t)
		w.bill(t, "Rent", "checking", date(9))
		ok(t, w.keeper.Save(t.Context())) // and nothing is looked at yet
		c.close()
		return c, c.closed(t)
	}
	for name, block := range map[string]func(*window) (free func()){
		"it is locked": func(w *window) func() {
			w.locked = true
			return func() { w.locked = false }
		},
		"somebody only looks": func(w *window) func() {
			role := domain.RoleViewer
			w.app.SetActiveRoleFunc(func() domain.MemberRole { return role })
			return func() {
				role = domain.RoleOwner
				w.own.Committed(t.Context(), kernel.Receipt{Command: "household.choose"})
			}
		},
		"the browser does not answer": func(w *window) func() {
			w.alone = errors.New("no answer")
			return func() { w.alone = nil }
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, w := due(t)
			free := block(w)
			w.open(t)
			c.pass(5 * time.Minute)
			if w.count("Rent") != 0 || len(w.notes(t)) != 0 {
				t.Fatalf("it works all the same: %v, %v", w.rows(), w.notes(t))
			}
			free()
			c.pass(2 * time.Minute)
			if w.count("Rent") != 1 {
				t.Error("it is not done afterwards")
			}
		})
	}
	t.Run("the device is full", func(t *testing.T) {
		c, w := due(t)
		w.open(t)
		c.disk.fails = errors.New("full")
		ok(t, w.app.PutTask(domain.Task{ID: "mine", Title: "Mine", Status: domain.StatusOpen, Priority: domain.PriorityLow}))
		c.pass(5 * time.Minute)
		if w.count("Rent") != 0 || w.keeper.Status().State != settings.SavingFails {
			t.Fatalf("it works all the same: %v, %+v", w.rows(), w.keeper.Status())
		}
		c.disk.fails = nil
		c.pass(5 * time.Minute)
		if w.count("Rent") != 1 || w.keeper.Status().State != settings.SavingQuiet {
			t.Errorf("it is not done afterwards: %+v", w.keeper.Status())
		}
	})
	t.Run("the household is not opened", func(t *testing.T) {
		c, w := due(t)
		w.own.Committed(t.Context(), kernel.Receipt{Command: "too early"})
		c.pass(5 * time.Minute)
		w.own.Start(w.host)
		c.pass(5 * time.Minute)
		if len(w.rows()) != 0 || c.disk.writes == 0 {
			t.Errorf("it works on nothing: %v", w.rows())
		}
	})
}

// The app closes before its own work is on the device. The next time it is done once.
func TestItStopsHalfway(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.bill(t, "Rent", "checking", date(10))
	w.pass(time.Minute)
	c.close()
	c.now = c.now.Add(day)
	w = c.window(t)
	c.disk.fails = errors.New("the power is gone")
	w.pass(2 * time.Second)
	if w.count("Rent") != 1 || len(w.raised) != 0 {
		t.Fatalf("booked %v, told %v", w.rows(), w.raised)
	}
	c.close()
	c.disk.fails = nil
	w = c.window(t)
	c.pass(5 * time.Minute)
	if w.count("Rent") != 1 {
		t.Errorf("booked %v", w.rows())
	}
}

// Two windows are open at midnight. One of them works, the other follows, and neither stops.
func TestTwoWindows(t *testing.T) {
	c := newComputer()
	first := c.window(t)
	first.household(t)
	first.bill(t, "Rent", "checking", date(10))
	first.pass(time.Minute)
	second := c.window(t)
	c.pass(4 * time.Hour)
	// The storage tells a window that another one has saved.
	for _, w := range []*window{first, second} {
		ok(t, w.keeper.Elsewhere(t.Context()))
	}
	c.pass(5 * time.Minute)
	for i, w := range []*window{first, second} {
		if w.count("Rent") != 1 || w.keeper.Status().State != settings.SavingQuiet {
			t.Errorf("window %d: %v, %+v", i, w.rows(), w.keeper.Status())
		}
	}
	// What the other window enters can be due here at once.
	first.bill(t, "Gym", "checking", date(9))
	ok(t, first.keeper.Save(t.Context()))
	ok(t, second.keeper.Elsewhere(t.Context()))
	c.pass(5 * time.Minute)
	if second.count("Gym") != 1 {
		t.Errorf("after the other window: %v", second.rows())
	}
}

// What cannot be done does not stop the rest, and is said once, with what to do about it.
func TestWhatCannotBeDone(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.bill(t, "Closed @ home", "gone", date(9))
	w.bill(t, "Rent", "checking", date(9))
	ok(t, w.app.PutBudget(domain.Budget{ID: "dining", Name: "Dining", CategoryID: "dining", Period: domain.PeriodMonthly, Limit: usd(20000),
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, RecurringCover: &domain.RecurringCover{AmountMinor: 9900000, Sources: []domain.CoverShare{{BudgetID: "fun", Weight: 1}}}}))
	ok(t, w.app.PutAccount(domain.Account{ID: "archived", Name: "Old savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Archived: true}))
	w.prefers(t, `{"sweepEnabled":true,"sweepFromAccountId":"checking","sweepToAccountId":"archived"}`)
	w.workflow(t, "Save up", workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: domain.CadenceMonthly, NextRun: date(10)},
		workflow.Action{Kind: workflow.ActionTransfer, TransferFromAccountID: "checking", TransferToAccountID: "gone", TransferAmount: 500, DedupeKey: "wf:save:{period}"})
	w.workflow(t, " ", workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: domain.CadenceMonthly, NextRun: date(10)}, // as earlier versions let it be
		workflow.Action{Kind: workflow.ActionTransfer, TransferFromAccountID: "checking", TransferToAccountID: "gone", TransferAmount: 500, DedupeKey: "wf:none:{period}"})
	c.sleep(day)
	want := []string{
		"A monthly transfer did not run | The monthly transfer did not run, because one of its accounts cannot be used. Choose another one under Workflows.",
		"A payment was not booked | “Closed @ home”, due Mar 9, 2026, could not be booked by itself. Check its account and its amount on Bills & recurring.",
		"A repeating cover was not done | The repeating cover for “Dining” could not be done. Check on Budgets whether the budgets it takes from have enough left.",
		"A workflow without a name did not run | An account in this transfer was deleted. Choose another one.",
		"“Save up” did not run | An account in this transfer was deleted. Choose another one.",
	}
	got := w.notes(t)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("it says\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if w.count("Rent") != 1 {
		t.Errorf("the rest is not done: %v", w.rows())
	}
	_, err := w.host.Notifications.DismissAll(t.Context())
	ok(t, err)
	c.sleep(day)
	c.close()
	w = c.window(t)
	c.pass(5 * time.Minute)
	if got := w.notes(t); len(got) != 0 {
		t.Errorf("it says it again: %v", got)
	}
}

// A record that nobody can read stops one work, and the person hears that something is missing.
func TestSomethingUnexpected(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.bill(t, "Rent", "checking", date(9))
	w.prefers(t, "{")
	c.sleep(day)
	if got := w.notes(t); len(got) != 1 || !strings.HasPrefix(got[0], "Some of today's work was not done | ") {
		t.Errorf("it says %v", got)
	}
	if w.count("Rent") != 1 {
		t.Errorf("the rest is not done: %v", w.rows())
	}
}

// New alerts are told once they are saved. The history is cleared up every day.
func TestAlertsAndHistory(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	ok(t, w.app.PutTask(domain.Task{ID: "passport", Title: "Passport", Due: date(9), Status: domain.StatusOpen, Priority: domain.PriorityHigh}))
	c.sleep(day)
	if len(w.raised) == 0 || len(w.raised[0].New) == 0 {
		t.Fatalf("nobody is told: %+v", w.raised)
	}
	told := len(w.raised)
	w.bill(t, "Rent", "checking", date(20))
	c.pass(5 * time.Minute)
	if len(w.raised) != told {
		t.Errorf("it is told again: %+v", w.raised[told:])
	}

	// A command makes the first entry, which is too old after thirteen months.
	_, err := w.host.Recurring.PostDue(t.Context())
	ok(t, err)
	c.sleep(20 * day)
	before := w.history(t)
	if len(before) == 0 {
		t.Fatal("booking the rent made no entry")
	}
	oldest := slices.MinFunc(before, func(a, b auditlog.Entry) int { return a.At.Compare(b.At) })
	c.sleep(400 * day)
	if slices.ContainsFunc(w.history(t), func(e auditlog.Entry) bool { return e.ID == oldest.ID }) {
		t.Error("the history is not cleared up")
	}
}

// M2(b): History is never cleared while the device has unsent changes, an open conflict, or has
// not finished its first sync (including when offline with wait=0). Once synced, it clears normally.
func TestM2TrimHistoryWaitsWhileUnsynced(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.bill(t, "Rent", "checking", date(20))
	c.pass(5 * time.Minute)
	_, err := w.host.Recurring.PostDue(t.Context())
	ok(t, err)
	c.sleep(20 * day)
	oldest := slices.MinFunc(w.history(t), func(a, b auditlog.Entry) int { return a.At.Compare(b.At) })

	// Offline / unsynced before first sync: wait=0, unsynced=true -> must NOT drop values or delete.
	w.unsynced, w.wait = true, 0
	c.sleep(100 * day)
	found := false
	for _, e := range w.history(t) {
		if e.ID == oldest.ID {
			found = true
			if e.Dropped {
				t.Fatal("TrimHistory cleared values while unsynced/offline")
			}
		}
	}
	if !found {
		t.Fatal("TrimHistory deleted entry while unsynced/offline")
	}

	// Once synced, TrimHistory runs and clears old values.
	w.unsynced, w.wait = false, 0
	w.own.Look()
	c.pass(5 * time.Minute)
	for _, e := range w.history(t) {
		if e.ID == oldest.ID && !e.Dropped {
			t.Fatal("TrimHistory did not clear old values after sync finished")
		}
	}
}

// S2: Automatic bill posting waits up to the opening-sync time limit (~5s) when sync is catching
// up, posts immediately when sync is off or offline (wait=0), and posts once the limit expires.
func TestS2BillPostingWaitsForOpeningSyncWithTimeLimit(t *testing.T) {
	t.Run("waits while opening sync is in flight and posts after limit", func(t *testing.T) {
		c := newComputer()
		w := c.window(t)
		w.household(t)
		w.bill(t, "Rent", "checking", date(10))
		w.unsynced, w.wait = true, 5*time.Second
		c.now = c.now.Add(day)
		w.own.Look()
		// Past settle (1s) but before 5s wait limit: must NOT have posted yet.
		c.pass(2 * time.Second)
		if got := w.count("Rent"); got != 0 {
			t.Fatalf("posted %d bill(s) while still within opening sync wait", got)
		}
		// Past the 5s wait limit even if sync still hasn't settled: must post.
		c.pass(6 * time.Second)
		if got := w.count("Rent"); got != 1 {
			t.Fatalf("posted %d bill(s) after wait limit expired, want 1", got)
		}
	})

	t.Run("posts immediately when offline with zero wait", func(t *testing.T) {
		c := newComputer()
		w := c.window(t)
		w.household(t)
		w.bill(t, "Rent", "checking", date(10))
		w.unsynced, w.wait = true, 0
		c.now = c.now.Add(day)
		w.own.Look()
		c.pass(2 * time.Second)
		if got := w.count("Rent"); got != 1 {
			t.Fatalf("posted %d bill(s) while offline (wait=0), want 1", got)
		}
	})
}

// spoil gives a household records from before rules that hold today: spending under a category for income, which a
// bill, a budget, a fund and a rule use too, categories that are part of each other, two names alike, two goals for
// one debt, two budgets of one category, two costs of one payment and an old card with the sign of then.
func (w *window) spoil(t *testing.T) {
	t.Helper()
	s := w.app.Store()
	for _, c := range []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}, {ID: "ring", Name: "Ring", Kind: domain.KindExpense, ParentID: "chain"},
		{ID: "chain", Name: "Chain", Kind: domain.KindExpense, ParentID: "ring"}, {ID: "twin", Name: "fun", Kind: domain.KindExpense}} {
		ok(t, s.PutCategory(c))
	}
	for _, id := range []string{"dining", "fun"} { // the category of the budgets, which have what is spent there
		ok(t, s.PutCategory(domain.Category{ID: id, Name: id, Kind: domain.KindIncome}))
	}
	w.card(t)
	ok(t, s.PutTransaction(domain.Transaction{ID: "cinema", AccountID: "card", Date: date(5), Desc: "Cinema", CategoryID: "pay", Amount: usd(1200), Source: domain.TxnSourceScanned}))
	for _, id := range []string{"spent one", "spent two"} {
		ok(t, s.PutTransaction(domain.Transaction{ID: id, AccountID: "checking", Date: date(4), Payee: "Kiosk", Desc: "Kiosk", CategoryID: "pay", Amount: usd(-100)}))
		ok(t, s.PutGoal(domain.Goal{ID: "clear " + id, Name: "Clear " + id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, AccountID: "card", TargetAmount: usd(100), CurrentAmount: usd(0)}))
	}
	ok(t, s.PutTransaction(domain.Transaction{ID: "unfiled", AccountID: "checking", Date: date(5), Payee: "Kiosk", Desc: "Kiosk", Amount: usd(-100)}))
	ok(t, s.PutGoal(domain.Goal{ID: "fund", Name: "Fund", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, IsSinkingFund: true, CategoryID: "pay", TargetAmount: usd(9000), CurrentAmount: usd(100)}))
	ok(t, s.PutRule(rules.Rule{ID: "kiosk", Match: "Kiosk", SetCategoryID: "pay"}))
	ok(t, s.PutRecurring(domain.Recurring{ID: "old bill", Label: "Old bill", Amount: usd(-700), CategoryID: "pay", Cadence: domain.CadenceMonthly, NextDue: date(10), AccountID: "checking", Autopost: true}))
}

// None of what the app does by itself is stopped for good by a rule that came later than the records. Each work is done
// once, also when the records that it changes break such a rule already, and nobody hears that something failed.
func TestOldRecordsStopNoWork(t *testing.T) {
	for name, duty := range duties {
		t.Run(name, func(t *testing.T) {
			c := newComputer()
			w := c.window(t)
			w.household(t)
			duty.prepare(t, w)
			w.spoil(t)
			if name == "a workflow leaves work to others" { // it files spending there, which income does not take
				ok(t, w.app.Store().PutCategory(domain.Category{ID: "dining", Name: "dining", Kind: domain.KindExpense}))
			}
			ok(t, w.keeper.Save(t.Context()))
			c.close()
			c.now = c.now.Add(duty.later)
			w = c.window(t)
			c.pass(5 * time.Minute)
			if got := duty.done(t, w); got != 1 {
				t.Errorf("it was done %d times", got)
			}
			for _, note := range w.notes(t) {
				if strings.Contains(note, "was not") || strings.Contains(note, "did not") {
					t.Errorf("it says %q", note)
				}
			}
			if w.count("Old bill") == 0 {
				t.Error("the bill under a category for income was not booked")
			}
			if got := w.filed(t, "cinema"); got != "" {
				t.Errorf("the card was not corrected: the cinema is under %q", got)
			}
		})
	}
}
