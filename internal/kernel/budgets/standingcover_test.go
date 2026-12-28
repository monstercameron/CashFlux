// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// coveredHousehold is household with a cover that repeats, from fun to dining.
func coveredHousehold(t *testing.T, cover domain.RecurringCover) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f, api := household(t)
	cover.Sources = []domain.CoverShare{{BudgetID: "fun-budget", Weight: 1}}
	setCover(t, f, "dining-budget", cover)
	return f, api
}

// setCover gives a budget a cover with a command, so that the history knows of it. It refuses to undo a
// change to a record that is not as the change before it left it.
func setCover(t *testing.T, f *kerneltest.Fixture, id string, cover domain.RecurringCover) {
	t.Helper()
	b := stored(t, f, id)
	b.RecurringCover = &cover
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.cover", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Budgets, b)
	}}); err != nil {
		t.Fatal(err)
	}
}

// open does the covers that are due, as the app does when it starts.
func open(t *testing.T, api budgets.API) kernel.Receipt {
	t.Helper()
	receipt, err := api.ApplyStandingCovers(t.Context())
	if err != nil || len(receipt.Notices) != 0 {
		t.Fatalf("got %+v, %v", receipt.Notices, err)
	}
	return receipt
}

func reverse(t *testing.T, f *kerneltest.Fixture, entryID string) {
	t.Helper()
	agree := func(*kernel.Tx, kernel.Reversal) error { return nil }
	if _, err := f.Reverse(t.Context(), entryID, agree); err != nil {
		t.Fatal(err)
	}
}

// What somebody undid is not done again by itself in that period: neither after the message nor after
// the history, neither for an amount nor for a formula, which settles the month before (#779).
func TestAnUndoneStandingCoverStaysUndone(t *testing.T) {
	undo := map[string]func(*testing.T, *kerneltest.Fixture, kernel.Receipt){
		"message": func(t *testing.T, f *kerneltest.Fixture, done kernel.Receipt) {
			if _, err := f.Undo(t.Context(), done); err != nil {
				t.Fatal(err)
			}
		},
		"history": func(t *testing.T, f *kerneltest.Fixture, done kernel.Receipt) { reverse(t, f, done.EntryID) },
	}
	for name, cover := range map[string]domain.RecurringCover{"amount": {AmountMinor: 5000}, "formula": {AmountFormula: "50"}} {
		for way, undo := range undo {
			t.Run(name+" "+way, func(t *testing.T) {
				f, api := coveredHousehold(t, cover)
				before := kerneltest.All(t, f, kernel.Budgets)
				done := open(t, api)
				if !done.Changed() {
					t.Fatal("the cover was not done")
				}
				undo(t, f, done)
				for _, day := range []int{19, 20, 31} {
					f.Clock.Set(time.Date(2026, time.March, day, 23, 0, 0, 0, time.UTC))
					if open(t, api).Changed() {
						t.Fatalf("done again on March %d", day)
					}
				}
				if after := kerneltest.All(t, f, kernel.Budgets); !reflect.DeepEqual(after, before) {
					t.Errorf("the budgets are %+v, want %+v", after, before)
				}

				// By hand it still works, and the next month has its cover.
				move := budgets.Move{ToID: "dining-budget", Stamp: stamps(t, api)["dining-budget"], From: map[string]money.Money{"fun-budget": usd(1000)}}
				if _, err := api.Cover(t.Context(), budgets.Cover{Moves: []budgets.Move{move}}); err != nil {
					t.Fatal(err)
				}
				f.Clock.Set(time.Date(2026, time.April, 1, 0, 30, 0, 0, time.UTC))
				if !open(t, api).Changed() {
					t.Error("April has no cover")
				}
				if open(t, api).Changed() {
					t.Error("April has two covers")
				}
			})
		}
	}
}

// Putting a cover back and taking it back again leaves it as somebody last wanted it.
func TestAStandingCoverThatWasPutBack(t *testing.T) {
	f, api := coveredHousehold(t, domain.RecurringCover{AmountMinor: 5000})
	before := limits(t, f, time.March)
	done := open(t, api)
	with := limits(t, f, time.March)
	for _, want := range []map[string]int64{before, with, before} {
		reverse(t, f, done.EntryID)
		if open(t, api).Changed() {
			t.Error("the cover was done again")
		}
		check(t, limits(t, f, time.March), want)
	}
}

// A budget that only gave money has a cover of its own, which has nothing to do with the undone one.
func TestAnUndoneStandingCoverStopsNoOther(t *testing.T) {
	f, api := coveredHousehold(t, domain.RecurringCover{AmountMinor: 5000})
	done := open(t, api)
	reverse(t, f, done.EntryID)
	setCover(t, f, "fun-budget", domain.RecurringCover{AmountMinor: 2000, Sources: []domain.CoverShare{{BudgetID: "groceries-budget", Weight: 1}}})
	if !open(t, api).Changed() {
		t.Error("the other cover was not done")
	}
	check(t, limits(t, f, time.March), map[string]int64{"groceries-budget": 38000, "dining-budget": 20000, "fun-budget": 12000})
}

// The cover of March was taken back, and the budget changes to weeks within March. The week it changes
// in belongs to that March, as it does for a cover that stands. The next week has its cover.
func TestAnUndoneStandingCoverSurvivesAChangeOfPeriod(t *testing.T) {
	f, api := household(t)
	f.Clock.Set(time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC)) // before the first entry of March
	savePrefs(t, f, `{"weekStart":"monday"}`)
	setCover(t, f, "dining-budget", domain.RecurringCover{AmountMinor: 5000, Sources: []domain.CoverShare{{BudgetID: "fun-budget", Weight: 1}}})
	reverse(t, f, open(t, api).EntryID)
	f.Clock.Set(time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC))
	setPeriod(t, api, "dining-budget", budgets.Weekly)
	for _, day := range []int{18, 22} {
		f.Clock.Set(time.Date(2026, time.March, day, 12, 0, 0, 0, time.UTC))
		if open(t, api).Changed() {
			t.Errorf("March %d: the cover was done again", day)
		}
	}
	f.Clock.Set(time.Date(2026, time.March, 23, 12, 0, 0, 0, time.UTC))
	if !open(t, api).Changed() {
		t.Error("the next week has no cover")
	}
}

// A clock that was years ahead when somebody undid a cover does not stop it until then.
func TestAnUndoneStandingCoverWithAWrongClock(t *testing.T) {
	f, api := coveredHousehold(t, domain.RecurringCover{AmountMinor: 5000})
	f.Clock.Set(time.Date(2030, time.March, 2, 12, 0, 0, 0, time.UTC))
	reverse(t, f, open(t, api).EntryID)
	f.Clock.Set(kerneltest.Now)
	if !open(t, api).Changed() {
		t.Error("the cover waits for a day that the clock once showed by mistake")
	}
}

// The history is read when a cover is due. One that cannot be read stops the covers and says so.
func TestStandingCoversWithAHistoryThatCannotBeRead(t *testing.T) {
	f, api := coveredHousehold(t, domain.RecurringCover{AmountMinor: 5000})
	f.Store.Write(t, kernel.History.Table(), "broken", `{"At":5}`)
	f.Unreadable("a damaged entry of the history")
	receipt, err := api.ApplyStandingCovers(t.Context())
	if err != nil || receipt.Changed() || len(receipt.Notices) != 1 || receipt.Notices[0].Code != budgets.NoticeStandingCover {
		t.Errorf("got %+v, %v", receipt, err)
	}
}

// Standing covers must evaluate source room with household Accounts so an outgoing transfer
// to a savings account that happens to share a bill label does not steal bill-match priority
// from the real expense and double-deduct the bill.
func TestStandingCoverPassesAccountsToIgnoreSavingsTransfers(t *testing.T) {
	f, api := coveredHousehold(t, domain.RecurringCover{AmountMinor: 3000})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk-sc", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "sav-sc", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-club", Label: "Club fee", Amount: usd(-6000), Cadence: domain.CadenceMonthly, NextDue: date(time.March, 10), AccountID: "chk-sc", CategoryID: "fun"},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-club-exp", AccountID: "chk-sc", CategoryID: "fun", Date: date(time.March, 10), Desc: "Card charge", Amount: usd(-6000)},
		domain.Transaction{ID: "tx-club-sav-out", AccountID: "chk-sc", TransferAccountID: "sav-sc", Date: date(time.March, 12), Desc: "Club fee", Amount: usd(-6000)},
		domain.Transaction{ID: "tx-club-sav-in", AccountID: "sav-sc", TransferAccountID: "chk-sc", Date: date(time.March, 12), Desc: "Club fee", Amount: usd(6000)},
	)
	billsPaid(t, f)
	// On the Budgets page, fun-budget has $100 limit - $60 expense = $40 free (the savings transfer is not a loan payment).
	p := page(t, api, budgets.View{})
	if fun := line(t, p, "fun-budget"); fun.Free.Amount != 4000 {
		t.Fatalf("page fun-budget Free = %v, want $40", fun.Free)
	}
	// Standing cover for $30 from fun-budget must succeed, matching the page.
	if !open(t, api).Changed() {
		t.Fatal("standing cover failed despite $40 free on the page")
	}
	check(t, limits(t, f, time.March), map[string]int64{"groceries-budget": 40000, "dining-budget": 23000, "fun-budget": 7000})
}

// The club of $60 due on March 10 was paid in February, so nothing of it is open in March and all of the budget
// for fun can be moved. A cover that repeats asks Bills for that as the page does.
func TestAStandingCoverKnowsWhatBillsHasOpen(t *testing.T) {
	f, api := coveredHousehold(t, domain.RecurringCover{AmountMinor: 9000})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk-sc", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared})
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "club", Label: "Club fee", Amount: usd(-6000), Cadence: domain.CadenceMonthly, NextDue: date(time.March, 10), AccountID: "chk-sc", CategoryID: "fun"})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "paid", AccountID: "chk-sc", CategoryID: "fun", Date: date(time.February, 20), Desc: "Club fee", Amount: usd(-6000)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("club", date(time.March, 10), "paid", kerneltest.Now))
	if fun := line(t, page(t, api, budgets.View{}), "fun-budget"); fun.Free.Amount != 10000 {
		t.Fatalf("the page has %v free for fun, want $100", fun.Free)
	}
	if !open(t, api).Changed() {
		t.Error("the cover was not done")
	}
	check(t, limits(t, f, time.March), map[string]int64{"groceries-budget": 40000, "dining-budget": 29000, "fun-budget": 1000})
}

// weeksFromMonday saves another first day of the week, and moves the budgets with it as every command that does so.
func weeksFromMonday(t *testing.T, f *kerneltest.Fixture) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.weeks", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		was, err := kernelread.Preferences(tx)
		if err != nil {
			return err
		}
		next := was
		next.WeekStart = "monday"
		if err := kernelread.MoveBudgets(tx, was, next); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.SettingValues, kernelread.PreferencesKey, `{"weekStart":"monday"}`)
	}}); err != nil {
		t.Fatal(err)
	}
}

// Somebody took back the cover of this week, and then the weeks begin on another day. The week that runs now is still the
// one of that cover, and the next one has its cover. One that was done is not done again either.
func TestAStandingCoverIsDoneOnceWithOtherWeeks(t *testing.T) {
	for _, undone := range []bool{true, false} {
		f, api := household(t)
		savePrefs(t, f, `{"weekStart":"sunday"}`)
		f.Clock.Set(time.Date(2026, time.April, 19, 12, 0, 0, 0, time.UTC)) // a Sunday: the week from Monday on does not have it
		setPeriod(t, api, "dining-budget", budgets.Weekly)
		setCover(t, f, "dining-budget", domain.RecurringCover{AmountMinor: 1000, Sources: []domain.CoverShare{{BudgetID: "fun-budget", Weight: 1}}})
		done := open(t, api)
		if !done.Changed() {
			t.Fatal("the cover was not done")
		}
		if undone {
			reverse(t, f, done.EntryID)
		}
		f.Clock.Set(time.Date(2026, time.April, 22, 12, 0, 0, 0, time.UTC))
		weeksFromMonday(t, f)
		for _, day := range []int{22, 26} {
			f.Clock.Set(time.Date(2026, time.April, day, 12, 0, 0, 0, time.UTC))
			if open(t, api).Changed() {
				t.Errorf("undone %v, April %d: the cover was done again", undone, day)
			}
		}
		f.Clock.Set(time.Date(2026, time.April, 27, 12, 0, 0, 0, time.UTC))
		if !open(t, api).Changed() {
			t.Errorf("undone %v: the next week has no cover", undone)
		}
	}
}

// After the new weeks the budget also gets another rhythm in the same period, or two. The cover of the week from Sunday
// on, which somebody did or took back, is that of the period that runs then, and the next period has its own.
func TestAStandingCoverIsDoneOnceWithOtherWeeksAndAnotherRhythm(t *testing.T) {
	for _, rhythms := range [][]budgets.Period{{budgets.EveryTwoWeeks}, {budgets.TwiceAMonth}, {budgets.Monthly}, {budgets.EveryTwoWeeks, budgets.Weekly}, {budgets.Monthly, budgets.Weekly}} {
		// Two weeks from Monday on can begin with the first of these Sundays or with the second.
		for i, sunday := range []time.Time{date(time.April, 19), date(time.April, 26), date(time.April, 19), date(time.April, 26)} {
			undone := i < 2
			f, api := household(t)
			savePrefs(t, f, `{"weekStart":"sunday"}`)
			f.Clock.Set(sunday.Add(12 * time.Hour)) // the week from Monday on does not have it
			setPeriod(t, api, "dining-budget", budgets.Weekly)
			setCover(t, f, "dining-budget", domain.RecurringCover{AmountMinor: 1000, Sources: []domain.CoverShare{{BudgetID: "fun-budget", Weight: 1}}})
			done := open(t, api)
			if !done.Changed() {
				t.Fatal("the cover was not done")
			}
			if undone {
				reverse(t, f, done.EntryID)
			}
			f.Clock.Set(sunday.AddDate(0, 0, 2).Add(12 * time.Hour))
			weeksFromMonday(t, f)
			for _, rhythm := range rhythms {
				setPeriod(t, api, "dining-budget", rhythm)
			}
			last := line(t, page(t, api, budgets.View{}), "dining-budget").To
			for _, day := range []time.Time{sunday.AddDate(0, 0, 2), last} {
				f.Clock.Set(day.Add(12 * time.Hour))
				if open(t, api).Changed() {
					t.Errorf("%v from %s, undone %v, %s: the cover was done again", rhythms, sunday.Format(time.DateOnly), undone, day.Format(time.DateOnly))
				}
			}
			f.Clock.Set(last.AddDate(0, 0, 1).Add(12 * time.Hour))
			if !open(t, api).Changed() {
				t.Errorf("%v from %s, undone %v: the period after %s has no cover", rhythms, sunday.Format(time.DateOnly), undone, last.Format(time.DateOnly))
			}
		}
	}
}
