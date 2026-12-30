// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func (h *home) found(t *testing.T) []Finding {
	t.Helper()
	return must(h.Insights(t.Context()))(t).Findings
}

func TestNothingUnusual(t *testing.T) {
	if got := household(t).found(t); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestFindings(t *testing.T) {
	bill := func(id, name string, minor int64, due int) domain.Recurring {
		return domain.Recurring{ID: id, Label: name, Amount: usd(minor), Cadence: domain.CadenceMonthly, NextDue: day(3, due), AccountID: "chk"}
	}
	for kind, c := range map[FactKind]struct {
		seed   func(t *testing.T, f *kerneltest.Fixture)
		says   Fact
		fix    Fix
		record string
	}{
		FoundDuplicate: {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, feastAgain())
		}, Fact{Name: "Fishmonger", Amount: usd(20000), Count: 2, Day: day(3, 14)}, FixCompare, "feast"},
		FoundUnsorted: {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, pay("odd", day(3, 15), "Kiosk", "", -300), pay("odder", day(1, 15), "Stall", "gone", -200))
		}, Fact{Amount: usd(500), Count: 2, Day: day(3, 18).AddDate(-1, 0, 0), Until: day(3, 18)}, FixSort, ""},
		FoundUnpaid: {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Recurring, bill("water", "Water", -4000, 12))
		}, Fact{Name: "Water", Amount: usd(4000), Day: day(3, 12)}, FixPay, "water"},
		FoundNew: {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, pay("tv-1", day(2, 10), "Stream TV", "fun", -900), pay("tv-2", day(3, 10), "Stream TV", "fun", -950))
		}, Fact{Name: "Stream TV", Amount: usd(950), Day: day(2, 10)}, FixPayment, "tv-2"},
		FoundLarge: {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, pay("sofa", day(3, 15), "Sofa house", "fun", -150000))
		}, Fact{Name: "Sofa house", Amount: usd(150000), Day: day(3, 15)}, FixPayment, "sofa"},
		FoundDearer: {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Recurring, bill("net", "Internet", -5000, 28))
			for i := -1; i <= 2; i++ {
				on := day(2, 28).AddDate(0, -i, 0)
				kerneltest.Seed(t, f, kernel.Transactions, pay("net-"+on.Format("0601"), on, "Internet", "rent", -6000))
			}
		}, Fact{Name: "Internet", Amount: usd(6000), Than: usd(5000)}, FixBill, "net"},
		FoundShort: {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Accounts, account("small", "Small", domain.TypeChecking, usd(1000)))
			gas := bill("gas", "Gas", -2500, 27)
			gas.AccountID = "small"
			kerneltest.Seed(t, f, kernel.Recurring, gas)
		}, Fact{Name: "Small", Amount: usd(1500), Day: day(3, 27)}, FixNothing, "small"},
		FoundOverdrawn: {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Accounts, account("red", "Red", domain.TypeChecking, usd(-700)))
		}, Fact{Name: "Red", Amount: usd(700), Day: day(3, 18)}, FixNothing, "red"},
		FoundOverLimit: {func(t *testing.T, f *kerneltest.Fixture) {
			card := account("full", "Full card", domain.TypeCreditCard, usd(-52000))
			card.CreditLimit = usd(50000)
			kerneltest.Seed(t, f, kernel.Accounts, card)
		}, Fact{Name: "Full card", Amount: usd(2000), Day: day(3, 18)}, FixNothing, "full"},
		FoundFee: {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, pay("od", day(3, 3), "Overdraft fee", "fun", -3500), pay("od-2", day(3, 9), "Wire fee", "fun", -1000), pay("od-0", day(2, 27), "Overdraft fee", "fun", -3500))
		}, Fact{Name: "Everyday", Amount: usd(4500), Day: day(3, 1)}, FixNothing, "chk"},
		FoundMoved: {func(t *testing.T, f *kerneltest.Fixture) {
			move := func(id string, on int, minor int64) domain.Transaction {
				in := pay(id, day(3, on).AddDate(0, -4, 0), "Gift", "pay", minor)
				in.AccountID = "sav"
				return in
			}
			later := pay("big", day(3, 11), "Inheritance", "pay", 90000)
			later.AccountID = "sav"
			kerneltest.Seed(t, f, kernel.Transactions, move("first", 1, 1000), move("second", 40, 5000), later)
		}, Fact{Name: "Rainy day 12345678", Amount: usd(90000), Day: day(3, 1)}, FixNothing, "sav"},
		FoundOldBalance: {func(t *testing.T, f *kerneltest.Fixture) {
			old := account("old", "Old card", domain.TypeCreditCard, usd(100))
			old.BalanceAsOf = day(2, 1)
			kerneltest.Seed(t, f, kernel.Accounts, old)
		}, Fact{Name: "Old card", Day: day(2, 1)}, FixConfirm, "old"},
	} {
		t.Run(string(kind), func(t *testing.T) {
			h := household(t)
			c.seed(t, h.Fixture)
			c.says.Kind = kind
			all := h.found(t)
			at := slices.IndexFunc(all, func(f Finding) bool { return f.Says.Kind == kind })
			if at < 0 || !sameFacts([]Fact{all[at].Says}, []Fact{c.says}) || all[at].Fix != c.fix || all[at].RecordID != c.record {
				t.Fatalf("%+v, not %+v", all, c.says)
			}
			must(h.Dismiss(t.Context(), all[at].ID))(t)
			must(h.Dismiss(t.Context(), all[at].ID))(t)
			if left := h.found(t); len(left) != len(all)-1 || slices.ContainsFunc(left, func(f Finding) bool { return f.ID == all[at].ID }) {
				t.Errorf("%+v is still there", left)
			}
		})
	}
}

// Whether the change of a balance is worth a look goes by its worth in the main currency: 100 dollars are, and 10,000 yen
// for 67 dollars are not. 10 dinars have as many of their smallest unit. Without a rate the currency is named instead.
func TestABalanceIsJudgedByItsWorth(t *testing.T) {
	for name, c := range map[string]struct {
		change money.Money
		rate   float64
		moved  bool
		asks   bool
	}{
		"100 dollars":        {usd(100_00), 0, true, false},
		"99.99 dollars":      {usd(99_99), 0, false, false},
		"10,000 yen":         {money.New(10_000, "JPY"), 0.0067, false, false},
		"20,000 yen":         {money.New(20_000, "JPY"), 0.0067, true, false},
		"10 dinars":          {money.New(10_000, "KWD"), 3.25, false, false},
		"40 dinars":          {money.New(40_000, "KWD"), 3.25, true, false},
		"yen without a rate": {money.New(20_000, "JPY"), 0, false, true},
		"a usual sum of yen": {money.New(500, "JPY"), 0, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t)
			code := c.change.Currency
			if c.rate != 0 {
				h.set(t, func(s *settings.Settings) { s.FXRates[code] = currency.Quotes(map[string]float64{code: c.rate})[code] })
			}
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("far", "Far", domain.TypeSavings, money.New(0, code)))
			moves := func(id string, on time.Time, amount int64) domain.Transaction {
				in := pay(id, on, "Gift", "pay", 0)
				in.AccountID, in.Amount = "far", money.New(amount, code)
				return in
			}
			kerneltest.Seed(t, h.Fixture, kernel.Transactions, moves("first", day(3, 1).AddDate(0, -5, 0), 200), moves("usual", day(1, 9), 200), moves("now", day(3, 11), c.change.Amount))
			insights := must(h.Insights(t.Context()))(t)
			moved := slices.ContainsFunc(insights.Findings, func(f Finding) bool { return f.Says.Kind == FoundMoved && f.RecordID == "far" })
			if moved != c.moved {
				t.Errorf("worth a look: %v, want %v", moved, c.moved)
			}
			if c.asks && !slices.Contains(insights.Unchecked, code) {
				t.Errorf("the rate for %s is not asked for: %v", code, insights.Unchecked)
			}
		})
	}
}

// Three of a kind are one entry, and each of them is counted.
func TestFindingsAreGrouped(t *testing.T) {
	h := household(t)
	for _, name := range []string{"A", "B", "C"} {
		kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: name, Label: name, Amount: usd(-1000), Cadence: domain.CadenceMonthly, NextDue: day(3, 12), AccountID: "chk"})
	}
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, feastAgain())
	page := must(h.Page(t.Context(), View{}))(t)
	if page.Findings != 4 || page.First == nil || page.First.Says.Kind != FoundDuplicate {
		t.Errorf("%+v", page)
	}
	all := h.found(t)
	if len(all) != 2 || len(all[1].Each) != 3 || all[1].Says.Count != 3 || all[1].Says.Name != "" {
		t.Fatalf("%+v", all)
	}
	must(h.Dismiss(t.Context(), all[1].Each[0].ID))(t)
	if left := h.found(t); len(left) != 3 {
		t.Errorf("%+v", left)
	}
	h.Identity.Become(domain.RoleViewer)
	_, err := h.Dismiss(t.Context(), all[0].ID)
	isError(t, err, kernel.ErrForbidden)
}

// Amounts in several currencies are compared by their value, and the ones without a rate come last.
func TestFindingsAreRankedByValue(t *testing.T) {
	h := household(t)
	in := func(id, code string, minor int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, Amount: money.New(-minor, code), Cadence: domain.CadenceMonthly, NextDue: day(3, 12), AccountID: "chk"}
	}
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, in("dollars", "USD", 1000), in("euros", "EUR", 900))
	if all := h.found(t); len(all) != 2 || all[0].Says.Name != "euros" {
		t.Errorf("%+v", all)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, in("yen", "JPY", 90000))
	if all := h.found(t); len(all) != 1 || len(all[0].Each) != 3 || all[0].Each[2].Says.Name != "yen" {
		t.Errorf("%+v", all)
	}
}

// Money that is missing stands before money that will be missing, the soonest first, and both before a purchase that was
// made already, however large that was.
func TestAccountsThatLackMoneyAreTheFirstFindings(t *testing.T) {
	h := household(t)
	card := account("full", "Full card", domain.TypeCreditCard, usd(-90000))
	card.CreditLimit = usd(50000)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, card, account("red", "Red", domain.TypeChecking, usd(-700)), account("later", "Later", domain.TypeChecking, usd(1000)))
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: "roof", Label: "Roof", Amount: usd(-80000), Cadence: domain.CadenceMonthly, NextDue: day(3, 29), AccountID: "later"})
	gas := domain.Recurring{ID: "gas", Label: "Gas", Amount: usd(-2500), Cadence: domain.CadenceMonthly, NextDue: day(3, 27), AccountID: "small"}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("small", "Small", domain.TypeChecking, usd(1000)))
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, gas)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("sofa", day(3, 15), "Sofa house", "fun", -150000))
	var names []string
	for _, f := range h.found(t) {
		names = append(names, f.Says.Name)
	}
	if want := []string{"Red", "Small", "Later", "Full card", "Sofa house"}; !slices.Equal(names, want) {
		t.Errorf("found %q, want %q", names, want)
	}
}

// A late bill has to be paid today, whatever day it is, so the day of the shortage moves on with the calendar. That is no
// reason to say it again to somebody who dismissed it.
func TestADismissedShortageStaysAwayTomorrow(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("small", "Small", domain.TypeChecking, usd(1000)))
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: "gas", Label: "Gas", Amount: usd(-2500), Cadence: domain.CadenceMonthly, NextDue: day(3, 16), AccountID: "small"})
	short := func() (ids []string) {
		for _, f := range h.found(t) {
			if f.Says.Kind == FoundShort {
				ids = append(ids, f.ID)
			}
		}
		return ids
	}
	first := short()
	if len(first) != 1 {
		t.Fatalf("found %v", first)
	}
	must(h.Dismiss(t.Context(), first[0]))(t)
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 1))
	if again := short(); len(again) != 0 {
		t.Errorf("it is back a day later: %v", again)
	}
}

// Two findings with the same title have distinct IDs and can each be attached to a question (#580).
func TestFindingsWithTheSameNameHaveDistinctIDs(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring,
		domain.Recurring{ID: "ins-home", Label: "Insurance", Amount: usd(-12000), Cadence: domain.CadenceMonthly, NextDue: day(3, 5), AccountID: "chk"},
		domain.Recurring{ID: "ins-car", Label: "Insurance", Amount: usd(-9000), Cadence: domain.CadenceMonthly, NextDue: day(3, 10), AccountID: "chk"},
	)
	all := h.found(t)
	if len(all) != 2 || all[0].ID == all[1].ID {
		t.Fatalf("expected two findings with distinct IDs, got %+v", all)
	}
	for _, f := range all {
		starter := must(h.Starter(t.Context(), AboutFinding, f.ID))(t)
		if starter.Kind != StartFinding || starter.Name != "Insurance" {
			t.Errorf("%s: %+v", f.ID, starter)
		}
	}
}
