// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

const (
	defaultLargeTxns = 1_500
	fullLargeTxns    = 50_000
	defaultLargeSeed = uint64(20261223)
	largeSpanDays    = 3_652 // 10 years: 2016-03-18 .. 2026-03-18
)

type largeHousehold struct {
	t         *testing.T
	f         *kerneltest.Fixture
	seed      uint64
	count     int
	startDay  time.Time
	today     time.Time
	transfers int
	balances  map[string]money.Money
}

func largeConfig(t *testing.T) (seed uint64, count int) {
	t.Helper()
	count, seed = defaultLargeTxns, defaultLargeSeed
	if os.Getenv("CASHFLUX_LARGE_HOUSEHOLD") != "" {
		count = fullLargeTxns
		seed = rand.Uint64()
	}
	if raw := os.Getenv("CASHFLUX_LARGE_TXNS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 100 {
			t.Fatalf("bad CASHFLUX_LARGE_TXNS=%q: %v", raw, err)
		}
		count = n
	}
	if raw := os.Getenv("CASHFLUX_LARGE_SEED"); raw != "" {
		s, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			t.Fatalf("bad CASHFLUX_LARGE_SEED=%q: %v", raw, err)
		}
		seed = s
	}
	return seed, count
}

func sameTotal(a, b kernel.Total) bool {
	return a.Amount == b.Amount && slices.Equal(a.Missing, b.Missing)
}

func timed[T any](t *testing.T, name string, fn func() (T, error)) T {
	t.Helper()
	start := time.Now()
	out, err := fn()
	elapsed := time.Since(start)
	t.Logf("timing %-30s %s", name, elapsed)
	if err != nil {
		t.Fatalf("%s failed after %s: %v", name, elapsed, err)
	}
	return out
}

func buildLargeHousehold(t *testing.T, seed uint64, count int) *largeHousehold {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions, c.Invariants = reactions(), invariants()
	})
	today := f.Today()
	startDay := today.AddDate(-10, 0, 0)
	h := &largeHousehold{
		t: t, f: f, seed: seed, count: count, startDay: startDay, today: today,
		balances: make(map[string]money.Money),
	}
	t.Logf("large household: seed=%d payments=%d span=10y (%s..%s)", seed, count, startDay.Format(time.DateOnly), today.Format(time.DateOnly))
	start := time.Now()
	h.seedReference()
	h.seedTransactions(rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)))
	t.Logf("timing %-30s %s", "seed", time.Since(start))
	return h
}

func (h *largeHousehold) seedReference() {
	t := h.t
	if _, err := h.f.Do(t.Context(), kernel.Command{Name: "test.largeRates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		known := settings.Settings{BaseCurrency: "USD"}
		if err := json.Unmarshal([]byte(`{"EUR": 1.0837, "GBP": 1.27, "CAD": 0.74}`), &known.FXRates); err != nil {
			return err
		}
		return kernel.PutSettings(tx, known)
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, h.f, kernel.Members,
		domain.Member{ID: "ana", Name: "Ana"},
		domain.Member{ID: "ben", Name: "Ben"},
	)
	kerneltest.Seed(t, h.f, kernel.Categories,
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "bonus", Name: "Bonus", Kind: domain.KindIncome},
		domain.Category{ID: "housing", Name: "Housing", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense, ParentID: "food"},
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense, ParentID: "food"},
		domain.Category{ID: "transport", Name: "Transport", Kind: domain.KindExpense},
		domain.Category{ID: "utilities", Name: "Utilities", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "health", Name: "Health", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"},
	)
	cardAPR, loanAPR := 19.99, 5.5
	accts := []domain.Account{
		{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(2_500_000, "USD"), BalanceAsOf: h.startDay},
		{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(1_000_000, "USD"), BalanceAsOf: h.startDay},
		{ID: "eur", Name: "Euro Cash", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "EUR", OwnerID: "ana", OpeningBalance: money.New(400_000, "EUR"), BalanceAsOf: h.startDay},
		{ID: "gbp", Name: "Pound Sav", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "GBP", OwnerID: "ben", OpeningBalance: money.New(300_000, "GBP"), BalanceAsOf: h.startDay},
		{ID: "jpy", Name: "Tokyo Cash", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "JPY", OwnerID: "ana", OpeningBalance: money.New(250_000, "JPY"), BalanceAsOf: h.startDay},
		{ID: "card", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(-120_000, "USD"), CreditLimit: money.New(1_500_000, "USD"), InterestRateAPR: &cardAPR, MinPayment: money.New(5_000, "USD"), DueDayOfMonth: 25, BalanceAsOf: h.startDay},
		{ID: "loan", Name: "Auto Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(-1_800_000, "USD"), InterestRateAPR: &loanAPR, MinPayment: money.New(35_000, "USD"), DueDayOfMonth: 20, BalanceAsOf: h.startDay},
		{ID: "inv", Name: "Brokerage", Type: domain.TypeInvestment, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(5_000_000, "USD"), BalanceAsOf: h.startDay},
	}
	for _, a := range accts {
		h.balances[a.ID] = a.OpeningBalance
	}
	kerneltest.Seed(t, h.f, kernel.Accounts, accts...)
	h.seedPlans()
}

func (h *largeHousehold) seedPlans() {
	t := h.t
	kerneltest.Seed(t, h.f, kernel.Budgets,
		domain.Budget{ID: "b-food", Name: "Food", OwnerID: domain.GroupOwnerID, CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(120_000, "USD")},
		domain.Budget{ID: "b-housing", Name: "Housing", OwnerID: domain.GroupOwnerID, CategoryID: "housing", Period: domain.PeriodMonthly, Limit: money.New(250_000, "USD")},
		domain.Budget{ID: "b-fun", Name: "Fun", OwnerID: "ana", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: money.New(40_000, "USD")},
		domain.Budget{ID: "b-util", Name: "Utilities", OwnerID: domain.GroupOwnerID, CategoryID: "utilities", Period: domain.PeriodMonthly, Limit: money.New(50_000, "USD")},
	)
	kerneltest.Seed(t, h.f, kernel.Goals,
		domain.Goal{ID: "g-rain", Name: "Emergency", OwnerID: domain.GroupOwnerID, TargetAmount: money.New(2_000_000, "USD"), CurrentAmount: money.New(300_000, "USD"), TargetDate: h.today.AddDate(1, 0, 0), Allocations: []domain.GoalAllocation{{AccountID: "sav", Amount: money.New(300_000, "USD")}}},
		domain.Goal{ID: "g-trip", Name: "Summer Trip", OwnerID: "ana", TargetAmount: money.New(500_000, "USD"), CurrentAmount: money.New(100_000, "USD"), TargetDate: h.today.AddDate(0, 6, 0), Allocations: []domain.GoalAllocation{{AccountID: "sav", Amount: money.New(100_000, "USD")}}},
	)
	kerneltest.Seed(t, h.f, kernel.Recurring,
		domain.Recurring{ID: "r-rent", Label: "Rent", AccountID: "chk", CategoryID: "housing", Amount: money.New(-220_000, "USD"), Cadence: domain.CadenceMonthly, NextDue: h.today.AddDate(0, 0, 10)},
		domain.Recurring{ID: "r-power", Label: "Electric", AccountID: "chk", CategoryID: "utilities", Amount: money.New(-14_500, "USD"), Cadence: domain.CadenceMonthly, NextDue: h.today.AddDate(0, 0, 6)},
		domain.Recurring{ID: "r-pay", Label: "Paycheck", AccountID: "chk", CategoryID: "salary", Amount: money.New(450_000, "USD"), Cadence: domain.CadenceBiweekly, NextDue: h.today.AddDate(0, 0, 5)},
	)
	kerneltest.Seed(t, h.f, kernel.Events,
		domain.Event{ID: "ev-2019", Name: "Lisbon 2019", Start: time.Date(2019, time.June, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2019, time.June, 14, 0, 0, 0, 0, time.UTC)},
		domain.Event{ID: "ev-2023", Name: "Kitchen 2023", Start: time.Date(2023, time.March, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2023, time.May, 31, 0, 0, 0, 0, time.UTC)},
		domain.Event{ID: "ev-2026", Name: "Spring Project", Start: h.today.AddDate(0, -1, 0), End: h.today.AddDate(0, 0, 5)},
	)
	kerneltest.Seed(t, h.f, kernel.Tasks,
		domain.Task{ID: "tsk-1", Title: "Review insurance", Status: domain.StatusOpen, Due: h.today.AddDate(0, 0, 4), MemberID: "ana"},
		domain.Task{ID: "tsk-2", Title: "File taxes", Status: domain.StatusOpen, Due: h.today.AddDate(0, 0, -2), MemberID: "ben"},
		domain.Task{ID: "tsk-3", Title: "Check statement", Status: domain.StatusDone, Due: h.today.AddDate(0, -1, 0), MemberID: ""},
	)
}

func (h *largeHousehold) addTxn(txn domain.Transaction) {
	h.t.Helper()
	bal, err := h.balances[txn.AccountID].Add(txn.Amount)
	if err != nil {
		h.t.Fatalf("track balance %s: %v", txn.AccountID, err)
	}
	h.balances[txn.AccountID] = bal
	kerneltest.Seed(h.t, h.f, kernel.Transactions, txn)
}

func (h *largeHousehold) seedTransactions(rng *rand.Rand) {
	expCats := []string{"housing", "groceries", "dining", "transport", "utilities", "fun", "health"}
	payees := []string{"Market", "Cafe", "Transit", "Power Co", "Bookshop", "Clinic", "Hardware", "Bakery", "Cinema", "Pharmacy"}
	members := []string{"", "ana", "ben"}
	spendAccts := []struct {
		id   string
		code string
	}{
		{"chk", "USD"}, {"chk", "USD"}, {"card", "USD"}, {"card", "USD"},
		{"eur", "EUR"}, {"gbp", "GBP"}, {"jpy", "JPY"},
	}

	seq := 0
	nextID := func() string {
		seq++
		return fmt.Sprintf("lt%06d", seq)
	}
	// Guarantee at least one income, one USD expense, and one unrated JPY expense in the current month
	// so monthly reports and missing-rate assertions hold for every random seed.
	h.addTxn(domain.Transaction{
		ID: nextID(), AccountID: "chk", Date: h.today.AddDate(0, 0, -5), Payee: "Employer", CategoryID: "salary",
		Amount: money.New(400_000, "USD"), Cleared: true, Source: domain.TxnSourceManual,
	})
	h.addTxn(domain.Transaction{
		ID: nextID(), AccountID: "chk", Date: h.today.AddDate(0, 0, -3), Payee: "Market", CategoryID: "groceries",
		Amount: money.New(-8_500, "USD"), Cleared: true, Source: domain.TxnSourceManual,
	})
	h.addTxn(domain.Transaction{
		ID: nextID(), AccountID: "jpy", Date: h.today.AddDate(0, 0, -2), Payee: "Tokyo Shop", CategoryID: "dining",
		MemberID: "ana", Amount: money.New(-4_200, "JPY"), Cleared: true, Source: domain.TxnSourceManual,
	})
	for seq < h.count {
		day := h.startDay.AddDate(0, 0, rng.IntN(largeSpanDays+1))
		roll := rng.IntN(100)
		switch {
		case roll < 10: // Income
			acct, code := "chk", "USD"
			if rng.IntN(5) == 0 {
				acct, code = "eur", "EUR"
			}
			cat := "salary"
			if rng.IntN(4) == 0 {
				cat = "bonus"
			}
			amt := money.New(int64(150_000+rng.IntN(300_000)), code)
			h.addTxn(domain.Transaction{
				ID: nextID(), AccountID: acct, Date: day, Payee: "Employer", CategoryID: cat,
				MemberID: members[rng.IntN(len(members))], Amount: amt, Cleared: true, Source: domain.TxnSourceManual,
			})
		case roll < 16 && seq+1 < h.count: // Balanced two-leg USD transfer
			toID := "sav"
			if rng.IntN(2) == 0 {
				toID = "card"
			}
			amt := int64(5_000 + rng.IntN(60_000))
			grp := fmt.Sprintf("tr-%06d", seq)
			h.transfers++
			h.addTxn(domain.Transaction{
				ID: nextID(), AccountID: "chk", Date: day, Payee: "Transfer",
				Amount: money.New(-amt, "USD"), TransferAccountID: toID, TransferGroupID: grp,
				Cleared: true, Source: domain.TxnSourceManual,
			})
			h.addTxn(domain.Transaction{
				ID: nextID(), AccountID: toID, Date: day, Payee: "Transfer",
				Amount: money.New(amt, "USD"), TransferAccountID: "chk", TransferGroupID: grp,
				Cleared: true, Source: domain.TxnSourceManual,
			})
		case roll < 24: // Split expense (exact sum)
			p1 := int64(500 + rng.IntN(8_000))
			p2 := int64(500 + rng.IntN(8_000))
			acct := "chk"
			if rng.IntN(2) == 0 {
				acct = "card"
			}
			h.addTxn(domain.Transaction{
				ID: nextID(), AccountID: acct, Date: day, Payee: "Department Store",
				MemberID: members[rng.IntN(len(members))], Amount: money.New(-(p1 + p2), "USD"),
				Splits: []domain.CategorySplit{
					{CategoryID: "groceries", Amount: money.New(-p1, "USD")},
					{CategoryID: "fun", Amount: money.New(-p2, "USD")},
				},
				Cleared: true, Source: domain.TxnSourceManual,
			})
		case roll < 27 && seq+1 < h.count: // Expense + linked partial/full refund
			acct := "card"
			if rng.IntN(2) == 0 {
				acct = "chk"
			}
			amt := int64(2_000 + rng.IntN(25_000))
			refAmt := int64(500 + rng.IntN(int(amt-499)))
			pID := nextID()
			h.addTxn(domain.Transaction{
				ID: pID, AccountID: acct, Date: day, Payee: payees[rng.IntN(len(payees))],
				CategoryID: expCats[rng.IntN(len(expCats))], MemberID: members[rng.IntN(len(members))],
				Amount: money.New(-amt, "USD"), Cleared: true, Source: domain.TxnSourceManual,
			})
			refDay := day.AddDate(0, 0, 1+rng.IntN(5))
			if refDay.After(h.today) {
				refDay = h.today
			}
			rID := nextID()
			h.addTxn(domain.Transaction{
				ID: rID, AccountID: acct, Date: refDay, Payee: "Refund",
				Amount: money.New(refAmt, "USD"), Cleared: true, Source: domain.TxnSourceManual,
			})
			kerneltest.Seed(h.t, h.f, kernel.TxnLinks, domain.TxnLink{
				ID: "refund-" + rID, Kind: domain.TxnLinkRefundPair, TxnIDs: []string{pID, rID}, CreatedAt: refDay,
			})
		default: // Ordinary expense across USD / EUR / GBP / JPY
			sa := spendAccts[rng.IntN(len(spendAccts))]
			amt := int64(200 + rng.IntN(18_000))
			id := nextID()
			h.addTxn(domain.Transaction{
				ID: id, AccountID: sa.id, Date: day, Payee: payees[rng.IntN(len(payees))],
				CategoryID: expCats[rng.IntN(len(expCats))], MemberID: members[rng.IntN(len(members))],
				Amount: money.New(-amt, sa.code), Cleared: true, Source: domain.TxnSourceManual,
			})
			if sa.code == "USD" && !day.Before(h.today.AddDate(0, -1, 0)) && rng.IntN(10) == 0 {
				kerneltest.Seed(h.t, h.f, kernel.TxnLinks, domain.TxnLink{
					ID: "ev-2026-" + id, Kind: domain.TxnLinkEventTxn, TxnIDs: []string{id}, EventID: "ev-2026", CreatedAt: day,
				})
			}
		}
	}
}

func (h *largeHousehold) checkAccounts() map[string]money.Money {
	t := h.t
	page := timed(t, "accounts.Page", func() (accounts.Page, error) {
		return accounts.New(h.f.Kernel).Page(t.Context(), accounts.View{})
	})
	got := map[string]money.Money{}
	for _, side := range page.Sides {
		for _, group := range side.Groups {
			for _, row := range group.Rows {
				bal := *row.Amount
				if side.Kind == accounts.YouOwe {
					bal = bal.Neg()
				}
				got[row.AccountID] = bal
			}
		}
	}
	if len(got) != len(h.balances) {
		t.Fatalf("accounts.Page returned %d accounts, want %d", len(got), len(h.balances))
	}
	for id, want := range h.balances {
		if got[id] != want {
			t.Errorf("account %s balance = %v, want %v", id, got[id], want)
		}
	}
	return got
}

func (h *largeHousehold) checkNetWorth() networth.Page {
	t := h.t
	nwAll := timed(t, "networth.Page(AllTime)", func() (networth.Page, error) {
		return networth.New(h.f.Kernel).Page(t.Context(), networth.View{Months: networth.AllTime, Adjustment: corrected})
	})
	if nwAll.Empty {
		t.Fatal("networth.Page(AllTime) is empty")
	}
	if !slices.Contains(nwAll.Net.Missing, "JPY") {
		t.Errorf("networth missing currencies = %v, want JPY included", nwAll.Net.Missing)
	}
	diff, err := nwAll.Own.Total.Amount.Sub(nwAll.Owe.Total.Amount)
	if err != nil || diff != nwAll.Net.Amount {
		t.Errorf("networth Own(%v) - Owe(%v) = %v (%v), want Net(%v)", nwAll.Own.Total.Amount, nwAll.Owe.Total.Amount, diff, err, nwAll.Net.Amount)
	}
	cur := nwAll.Start
	for _, step := range nwAll.Steps {
		if cur, err = cur.Add(step.Amount); err != nil {
			t.Fatalf("sum networth steps: %v", err)
		}
	}
	if cur != nwAll.Net.Amount {
		t.Errorf("networth Start(%v) + Steps = %v, want Net(%v)", nwAll.Start, cur, nwAll.Net.Amount)
	}
	if len(nwAll.Points) < 2 {
		t.Fatalf("networth AllTime has %d points, want >= 2", len(nwAll.Points))
	}
	for i := 1; i < len(nwAll.Points); i++ {
		if !nwAll.Points[i].Day.After(nwAll.Points[i-1].Day) {
			t.Fatalf("networth points not strictly increasing at %d: %v <= %v", i, nwAll.Points[i].Day, nwAll.Points[i-1].Day)
		}
	}
	if last := nwAll.Points[len(nwAll.Points)-1].Net; last != nwAll.Net.Amount {
		t.Errorf("networth last point = %v, want %v", last, nwAll.Net.Amount)
	}
	nw12 := timed(t, "networth.Page(12m)", func() (networth.Page, error) {
		return networth.New(h.f.Kernel).Page(t.Context(), networth.View{Months: 12, Adjustment: corrected})
	})
	if !sameTotal(nw12.Net, nwAll.Net) {
		t.Errorf("networth 12m Net(%+v) != AllTime Net(%+v)", nw12.Net, nwAll.Net)
	}
	stretch := timed(t, "networth.Between(10y)", func() (networth.Change, error) {
		return networth.New(h.f.Kernel).Between(t.Context(), networth.Stretch{
			From: nwAll.Points[0].Day, To: nwAll.Points[len(nwAll.Points)-1].Day, Adjustment: corrected,
		})
	})
	if stretch.Start != nwAll.Start || stretch.End != nwAll.Net.Amount {
		t.Errorf("networth.Between (%v -> %v) != Page (%v -> %v)", stretch.Start, stretch.End, nwAll.Start, nwAll.Net.Amount)
	}
	return nwAll
}

func checkReportPage(t *testing.T, label string, p reports.Page) {
	t.Helper()
	if p.Empty {
		t.Fatalf("%s: empty report", label)
	}
	kept, err := p.In.Amount.Sub(p.Out.Amount)
	if err != nil || kept != p.Kept {
		t.Errorf("%s: In(%v) - Out(%v) = %v (%v), want Kept(%v)", label, p.In.Amount, p.Out.Amount, kept, err, p.Kept)
	}
	sumLines := func(list reports.List) money.Money {
		sum := money.Zero(list.Total.Amount.Currency)
		for _, line := range list.Lines {
			if line.Kind == reports.NoRate {
				continue
			}
			if sum, err = sum.Add(line.Amount); err != nil {
				t.Fatalf("%s: sum list: %v", label, err)
			}
		}
		return sum
	}
	if got := sumLines(p.Went); got != p.Out.Amount {
		t.Errorf("%s: sum(Went) = %v, want Out(%v)", label, got, p.Out.Amount)
	}
	if got := sumLines(p.Came); got != p.In.Amount {
		t.Errorf("%s: sum(Came) = %v, want In(%v)", label, got, p.In.Amount)
	}
	stepIn, stepOut, stepKept := money.Zero("USD"), money.Zero("USD"), money.Zero("USD")
	for _, s := range p.Steps {
		if stepIn, err = stepIn.Add(s.In); err != nil {
			t.Fatal(err)
		}
		if stepOut, err = stepOut.Add(s.Out); err != nil {
			t.Fatal(err)
		}
		if stepKept, err = stepKept.Add(s.Kept); err != nil {
			t.Fatal(err)
		}
	}
	if stepIn != p.In.Amount || stepOut != p.Out.Amount || stepKept != p.Kept {
		t.Errorf("%s: steps (%v, %v, %v) != page (%v, %v, %v)", label, stepIn, stepOut, stepKept, p.In.Amount, p.Out.Amount, p.Kept)
	}
	if p.Parts != nil {
		var partsSum money.Money
		partsSum, err = p.Parts.Debts.Add(p.Parts.Saved)
		if err == nil {
			partsSum, err = partsSum.Add(p.Parts.Things)
		}
		if err == nil {
			partsSum, err = partsSum.Add(p.Parts.Left)
		}
		if err != nil || partsSum != p.Kept {
			t.Errorf("%s: sum(Parts) = %v (%v), want Kept(%v)", label, partsSum, err, p.Kept)
		}
	}
	if p.Flow != nil {
		for side, lines := range map[string][]reports.Line{"From": p.Flow.From, "To": p.Flow.To, "Few": p.Flow.Few} {
			sum := money.Zero(p.Flow.Through.Currency)
			for _, line := range lines {
				if sum, err = sum.Add(line.Amount); err != nil {
					t.Fatal(err)
				}
			}
			if sum != p.Flow.Through {
				t.Errorf("%s: Flow.%s sum = %v, want Through(%v)", label, side, sum, p.Flow.Through)
			}
		}
	}
}

func (h *largeHousehold) checkReports() reports.Page {
	t, api := h.t, reports.New(h.f.Kernel)
	monthView := reports.View{Time: reports.Time{Kind: reports.Month, From: h.today}}
	repMonth := timed(t, "reports.Page(Month)", func() (reports.Page, error) { return api.Page(t.Context(), monthView) })
	checkReportPage(t, "reports(Month)", repMonth)

	yearView := reports.View{Time: reports.Time{Kind: reports.Year, From: h.today}}
	repYear := timed(t, "reports.Page(Year)", func() (reports.Page, error) { return api.Page(t.Context(), yearView) })
	checkReportPage(t, "reports(Year)", repYear)

	allView := reports.View{Time: reports.Time{Kind: reports.AllDays}}
	repAll := timed(t, "reports.Page(AllDays)", func() (reports.Page, error) { return api.Page(t.Context(), allView) })
	checkReportPage(t, "reports(AllDays)", repAll)
	if !slices.Contains(repAll.Out.Missing, "JPY") {
		t.Errorf("reports(AllDays) missing = %v, want JPY included", repAll.Out.Missing)
	}

	table := timed(t, "reports.Table(AllDays)", func() (reports.Table, error) { return api.Table(t.Context(), allView) })
	if !table.Cut {
		for _, row := range table.Rows {
			sum := money.Zero(row.Total.Currency)
			for _, c := range row.Cells {
				var err error
				if sum, err = sum.Add(c); err != nil {
					t.Fatal(err)
				}
			}
			if sum != row.Total {
				t.Errorf("reports.Table row %q cells sum = %v, want %v", row.Line.Name, sum, row.Total)
			}
		}
	}
	_ = timed(t, "reports.Full(Year)", func() (reports.Full, error) { return api.Full(t.Context(), yearView) })
	_ = timed(t, "reports.Tax(2025)", func() (reports.Tax, error) { return api.Tax(t.Context(), 2025) })
	csv := timed(t, "reports.File(Year/Payments)", func() (reports.File, error) {
		return api.File(t.Context(), yearView, reports.FileRequest{Kind: reports.PaymentsFile})
	})
	if len(csv.Data) == 0 {
		t.Error("reports.File returned empty CSV")
	}
	return repMonth
}

func (h *largeHousehold) checkDashboardAndCrossPage(acctBalances map[string]money.Money, nw networth.Page, repMonth reports.Page) {
	t := h.t
	everything := widgetcfg.Config{"count": "20"}
	home := timed(t, "dashboard.Page(all tiles)", func() (dashboard.Page, error) {
		return dashboard.New(h.f.Kernel).Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{
			dashboard.TileAccounts: everything, dashboard.TileBills: everything, dashboard.TileBreakdown: everything,
			dashboard.TileBudgets: everything, dashboard.TileGoals: everything, dashboard.TileMonth: nil,
			dashboard.TileRecent: everything, dashboard.TileTasks: everything, dashboard.TileWorth: nil,
		}})
	})
	if len(home.Tiles.Failed) > 0 {
		t.Fatalf("dashboard tiles failed: %v", home.Tiles.Failed)
	}
	if !sameTotal(home.Tiles.Worth.Net, nw.Net) || !sameTotal(home.Tiles.Worth.Own, nw.Own.Total) || !sameTotal(home.Tiles.Worth.Owe, nw.Owe.Total) {
		t.Errorf("dashboard worth (%+v) != networth (%+v / %+v / %+v)", home.Tiles.Worth, nw.Net, nw.Own.Total, nw.Owe.Total)
	}
	if home.Spendable.Cash.Amount != nw.Reserve.Cash {
		t.Errorf("dashboard cash (%v) != networth reserve cash (%v)", home.Spendable.Cash.Amount, nw.Reserve.Cash)
	}
	if !sameTotal(home.Tiles.Month.Income, repMonth.In) || !sameTotal(home.Tiles.Month.Spending, repMonth.Out) {
		t.Errorf("dashboard month (%+v / %+v) != reports month (%+v / %+v)", home.Tiles.Month.Income, home.Tiles.Month.Spending, repMonth.In, repMonth.Out)
	}
	for _, row := range home.Tiles.Accounts.Rows {
		if row.Balance != acctBalances[row.ID] {
			t.Errorf("dashboard account %s balance = %v, want %v", row.ID, row.Balance, acctBalances[row.ID])
		}
	}
}

func (h *largeHousehold) checkOtherAreasAndUndo() {
	t, k := h.t, h.f.Kernel
	ctx := t.Context()

	txPage := timed(t, "transactions.Page(AllDays)", func() (transactions.Page, error) {
		return transactions.New(k).Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, Limit: 100})
	})
	if want := h.count - h.transfers; txPage.Count != want {
		t.Errorf("transactions.Page(AllDays) Count = %d, want %d", txPage.Count, want)
	}
	_ = timed(t, "budgets.Page", func() (budgets.Page, error) { return budgets.New(k).Page(ctx, budgets.View{}) })
	_ = timed(t, "goals.Page", func() (goals.Page, error) { return goals.New(k).Page(ctx, goals.View{Finished: true}) })
	_ = timed(t, "recurring.Page", func() (recurring.Page, error) {
		return recurring.New(k).Page(ctx, recurring.View{From: h.today, To: h.today.AddDate(0, 1, 0)})
	})
	evPage := timed(t, "events.Page", func() (events.Page, error) { return events.New(k).Page(ctx) })
	if len(evPage.Events) != 3 {
		t.Errorf("events.Page count = %d, want 3", len(evPage.Events))
	}
	_ = timed(t, "events.Course(ev-2026)", func() (events.Course, error) { return events.New(k).Course(ctx, "ev-2026") })
	_ = timed(t, "health.Page", func() (health.Page, error) { return health.New(k).Page(ctx) })
	_ = timed(t, "debt.Page", func() (debt.Page, error) { return debt.New(k).Page(ctx, debt.View{}) })
	_ = timed(t, "fixplan.Page", func() (fixplan.Page, error) { return fixplan.New(k).Page(ctx) })
	_ = timed(t, "planning.Cash(60)", func() (planning.Cash, error) { return planning.New(k).Cash(ctx, 60) })
	_ = timed(t, "notifications.Page", func() (notifications.Page, error) {
		return notifications.New(k).Page(ctx, notifications.Lens{})
	})
	_ = timed(t, "tasks.Page", func() (tasks.Page, error) { return tasks.New(k).Page(ctx, tasks.View{}) })
	_ = timed(t, "duplicates.Page", func() (duplicates.Page, error) {
		return duplicates.New(k).Page(ctx, duplicates.View{})
	})
	_ = timed(t, "investments.Page", func() (investments.Page, error) {
		return investments.New(k).Page(ctx, investments.View{})
	})

	// Command + Undo on the large household: balance moves by exact amount and Undo restores it.
	amt := money.New(4_250, "USD")
	receipt := timed(t, "transactions.Add", func() (kernel.Receipt, error) {
		return transactions.New(k).Add(ctx, transactions.Draft{
			ID: "lt-live-1", AccountID: "chk", Day: h.today, Payee: "Corner Shop",
			CategoryID: "groceries", Amount: &amt,
		})
	})
	wantAfter, err := h.balances["chk"].Sub(amt)
	if err != nil {
		t.Fatal(err)
	}
	h.balances["chk"] = wantAfter
	h.checkAccounts()

	_ = timed(t, "kernel.Undo(Add)", func() (kernel.Receipt, error) { return h.f.Undo(ctx, receipt) })
	wantBack, err := h.balances["chk"].Add(amt)
	if err != nil {
		t.Fatal(err)
	}
	h.balances["chk"] = wantBack
	h.checkAccounts()

	findings := timed(t, "integrity.Run", func() ([]integrity.Finding, error) {
		books, err := kernel.Query(ctx, k, func(r kernel.Reader) (integrity.Input, error) {
			return kernelread.Books(r, h.today)
		})
		if err != nil {
			return nil, err
		}
		return integrity.Run(books), nil
	})
	for _, finding := range findings {
		if finding.Severity == integrity.SevWarning {
			t.Errorf("integrity warning on large household: %v", finding)
		}
	}
}

// TestLargeHousehold checks exact balances, cross-page totals, reports, Undo, and integrity on a
// 10-year multi-currency household (default 1,500 payments in regular checks; 50,000 when
// CASHFLUX_LARGE_HOUSEHOLD=1) and logs the elapsed time of every area.
func TestLargeHousehold(t *testing.T) {
	seed, count := largeConfig(t)
	h := buildLargeHousehold(t, seed, count)
	acctBalances := h.checkAccounts()
	nw := h.checkNetWorth()
	repMonth := h.checkReports()
	h.checkDashboardAndCrossPage(acctBalances, nw, repMonth)
	h.checkOtherAreasAndUndo()
}
