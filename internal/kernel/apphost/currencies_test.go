// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// threeCurrencies are the household's own, one with a rate, and one without. A dollar is about as much as a
// euro and a franc, so amounts may be the same.
var threeCurrencies = []string{"USD", "EUR", "CHF"}

// openThreeCurrencies opens a household that has everything in each of the three currencies: accounts and debts,
// money moved between every two of them, bills that pay a debt in another currency, budgets and goals with
// money from all of them. With onlyMoved the francs are only moved to accounts in the other two currencies, and
// nothing is bought with them: then everything about a budget in dollars or euros can be known.
func openThreeCurrencies(t *testing.T, now func() time.Time, onlyMoved bool) *Host {
	t.Helper()
	apr := 7.5
	var list []domain.Account
	kinds := []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCreditCard, domain.TypeLoan, domain.TypeInvestment, domain.TypeRetirement}
	for _, code := range threeCurrencies {
		for _, kind := range kinds {
			a := domain.Account{ID: fmt.Sprint(kind, " ", code), Name: fmt.Sprint(kind, " ", code), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Class: domain.ClassAsset, Type: kind, Currency: code, OpeningBalance: money.New(20_000_00, code), BalanceAsOf: now()}
			switch kind {
			case domain.TypeSavings:
				a.MonthlySavings = money.New(300_00, code)
			case domain.TypeCreditCard, domain.TypeLoan:
				a.Class, a.OpeningBalance, a.InterestRateAPR = domain.ClassLiability, money.New(-9_000_00, code), &apr
				a.MinPayment, a.DueDayOfMonth, a.CreditLimit = money.New(250_00, code), 20, money.New(15_000_00, code)
			}
			list = append(list, a)
		}
	}
	id := func(kind domain.AccountType, code string) string { return fmt.Sprint(kind, " ", code) }
	var entries []domain.Transaction
	for month := time.October; month <= time.December+3; month++ {
		on := func(day int) time.Time { return utcOn(2025, month, day) }
		for i, code := range threeCurrencies {
			alone, category := onlyMoved && code == "CHF", "saving"
			if alone {
				category = ""
			}
			entry := func(name, category string, kind domain.AccountType, day int, amount int64) {
				if alone {
					return
				}
				entries = append(entries, domain.Transaction{ID: fmt.Sprint(name, code, month), AccountID: id(kind, code), CategoryID: category, Desc: name, Payee: name, Date: on(day), Amount: money.New(amount, code)})
			}
			entry("pay", "salary", domain.TypeChecking, 1, 4_000_00)
			entry("food", "food", domain.TypeChecking, 5, -300_00)
			entry("shoes", "fun", domain.TypeCreditCard, 6, -80_00)
			entry("streaming", "fun", domain.TypeChecking, 9, -15_00)
			for j, other := range threeCurrencies {
				for _, kind := range []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCreditCard, domain.TypeLoan} {
					if code == other && (alone || kind == domain.TypeChecking) {
						continue
					}
					name, day := fmt.Sprint(code, " to ", kind, " ", other, " ", month), 2+3*i+j
					from, to := id(domain.TypeChecking, code), id(kind, other)
					entries = append(entries,
						domain.Transaction{ID: name + " out", AccountID: from, TransferAccountID: to, TransferGroupID: name, CategoryID: category, Date: on(day), Amount: money.New(-50_00, code)},
						domain.Transaction{ID: name + " in", AccountID: to, TransferAccountID: from, TransferGroupID: name, Date: on(day), Amount: money.New(50_00, other)})
				}
			}
		}
	}
	h, _, _ := openLoanApp(t, now, list, entries, map[string]float64{"EUR": 1.10})
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.currencies", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		var failed error
		put := func(err error) {
			if failed == nil {
				failed = err
			}
		}
		for _, name := range []string{"salary", "food", "fun", "saving", "debts"} {
			kind := domain.KindExpense
			if name == "salary" {
				kind = domain.KindIncome
			}
			put(kernel.Put(tx, kernel.Categories, domain.Category{ID: name, Name: name, Kind: kind}))
		}
		for i, code := range threeCurrencies {
			next := threeCurrencies[(i+1)%3]
			var given []domain.GoalContribution
			var places []domain.GoalAllocation
			for _, other := range threeCurrencies {
				given = append(given, domain.GoalContribution{ID: code + other, AccountID: id(domain.TypeSavings, code), At: utcOn(2026, 3, 5), Amount: money.New(10_00, other)})
				places = append(places, domain.GoalAllocation{AccountID: id(domain.TypeSavings, other), Amount: money.New(40_00, other)})
			}
			goal := domain.Goal{ID: "trip " + code, Name: "Trip " + code, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, TargetAmount: money.New(5_000_00, code), CurrentAmount: money.Zero(code),
				MonthlyContribution: money.New(100_00, code), AccountID: id(domain.TypeSavings, code), CreatedAt: utcOn(2026, 1, 1), TargetDate: utcOn(2026, 12, 31), Contributions: given, Allocations: places}
			put(kernel.Put(tx, kernel.Goals, goal))
			put(kernel.Put(tx, kernel.Goals, domain.Goal{ID: "no debt " + code, Name: "No debt " + code, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, TargetAmount: money.New(9_000_00, next), CurrentAmount: money.Zero(next),
				AccountID: id(domain.TypeLoan, code), CreatedAt: utcOn(2026, 1, 1), TargetDate: utcOn(2027, 12, 31)}))
			for _, category := range []string{"food", "fun", "debts", "saving"} {
				b := domain.Budget{ID: category + " " + code, Name: category + " " + code, CategoryID: category, Period: domain.PeriodMonthly, Limit: money.New(900_00, code), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
					EffectiveFrom: utcOn(2025, 11, 1), RolloverStart: utcOn(2025, 11, 1), Rollover: category == "fun"}
				if category == "saving" {
					b.Direction, b.LinkedGoalID = domain.DirectionSave, "trip "+next
				}
				if category == "food" {
					b.Period = domain.PeriodWeekly
				}
				put(kernel.Put(tx, kernel.Budgets, b))
			}
			bill := func(name string, amount int64, cadence domain.RecurringCadence, pays string) {
				added := utcOn(2025, 10, 1)
				if pays != "" {
					added = utcOn(2026, 3, 1) // one that was there for longer would have its due dates marked
				}
				put(kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: name + " " + code, Label: name + " " + code, Amount: money.New(-amount, code), Cadence: cadence, NextDue: utcOn(2026, 3, 20), AccountID: id(domain.TypeChecking, code),
					CategoryID: "debts", PaysAccountID: pays, SmoothIntoBudgets: cadence == domain.CadenceYearly, CreatedAt: added}))
			}
			bill("Loan", 250_00, domain.CadenceMonthly, id(domain.TypeLoan, next))
			bill("Card", 50_00, domain.CadenceMonthly, id(domain.TypeCreditCard, next))
			bill("Insurance", 1_200_00, domain.CadenceYearly, "")
			bill("Phone", 40_00, domain.CadenceMonthly, "")
		}
		return failed
	}}); err != nil {
		t.Fatal(err)
	}
	return h
}

// TestEveryPageOpensWithThreeCurrencies opens every page, and every drawer and question that has figures, for a
// household with everything in three currencies, one of them without an exchange rate. What cannot be added up is
// left out and named. No page may refuse to open because of it.
func TestEveryPageOpensWithThreeCurrencies(t *testing.T) {
	t.Parallel()
	for name, onlyMoved := range map[string]bool{"everything": false, "francs are only moved": true} {
		t.Run(name, func(t *testing.T) { everyPageOpens(t, onlyMoved) })
	}
}

func everyPageOpens(t *testing.T, onlyMoved bool) {
	at := utcOn(2026, 3, 15).Add(12 * time.Hour)
	h := openThreeCurrencies(t, func() time.Time { return at }, onlyMoved)
	ctx, asked := t.Context(), 0
	fails := func(what string, err error) {
		t.Helper()
		asked++
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	// Every area with a Page, also those that will come.
	host := reflect.ValueOf(h).Elem()
	for i := range host.NumField() {
		area, name := host.Field(i), host.Type().Field(i).Name
		if area.Kind() != reflect.Interface || area.IsNil() || name == "Pages" {
			continue
		}
		page := area.MethodByName("Page")
		if !page.IsValid() {
			continue
		}
		in := []reflect.Value{reflect.ValueOf(ctx)}
		for j := 1; j < page.Type().NumIn(); j++ {
			in = append(in, reflect.Zero(page.Type().In(j)))
		}
		out := page.Call(in)
		err, _ := out[len(out)-1].Interface().(error)
		fails(name, err)
	}
	month := func(m time.Month) (time.Time, time.Time) { return utcOn(2026, m, 1), utcOn(2026, m+1, 0) }
	for _, member := range []string{"", domain.GroupOwnerID} {
		for _, m := range []time.Month{2, 3, 4} {
			from, to := month(m)
			when := fmt.Sprintf("%s of %q", from.Format("January"), member)
			_, err := h.Budgets.Page(ctx, budgets.View{From: from, To: to, MemberID: member})
			fails("Budgets, "+when, err)
			_, err = h.Budgets.Closing(ctx, from, member)
			fails("Budgets, finishing "+when, err)
			for _, start := range []budgets.PlanStart{budgets.StartNow, budgets.StartUsual, budgets.StartSplit} {
				_, err = h.Budgets.Proposal(ctx, budgets.PlanAsk{Day: from, Start: start})
				fails(fmt.Sprint("Budgets, plan from ", start, " for ", when), err)
			}
			_, err = h.Budgets.CoverOffer(ctx, budgets.CoverAsk{Day: from})
			fails("Budgets, covering "+when, err)
			_, err = h.Reports.Page(ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: from, To: to}})
			fails("Reports, "+when, err)
		}
		_, err := h.Budgets.Year(ctx, 2026, member)
		fails("Budgets, the year", err)
		_, err = h.Budgets.Leftover(ctx, member)
		fails("Budgets, what is left over", err)
		_, err = h.Allocation.Sources(ctx, member)
		fails("Allocate, accounts", err)
	}
	for _, code := range threeCurrencies {
		for _, category := range []string{"food", "fun", "debts", "saving"} {
			for _, day := range []time.Time{utcOn(2026, 2, 1), at} {
				_, err := h.Budgets.Why(ctx, category+" "+code, day)
				fails("Budgets, "+category+" "+code, err)
				_, err = h.Budgets.Form(ctx, category+" "+code, day)
				fails("Budgets, form of "+category+" "+code, err)
			}
		}
		for _, name := range []string{"trip ", "no debt "} {
			_, err := h.Goals.Goal(ctx, name+code)
			fails("Goals, "+name+code, err)
			_, err = h.Goals.Outcome(ctx, goals.OutcomeAsk{GoalID: name + code})
			fails("Goals, a change of "+name+code, err)
			_, err = h.Goals.Trial(ctx, name+code)
			fails("Goals, trying "+name+code, err)
			_, err = h.Allocation.Trial(ctx, allocation.Ask{}, name+code)
			fails("Allocate, "+name+code, err)
		}
		for _, name := range []string{"Loan ", "Card ", "Insurance ", "Phone "} {
			_, err := h.Recurring.Item(ctx, name+code)
			fails("Bills, "+name+code, err)
			_, err = h.Recurring.Form(ctx, name+code)
			fails("Bills, form of "+name+code, err)
		}
		loan := fmt.Sprint(domain.TypeLoan, " ", code)
		_, err := h.Loans.Page(ctx, loans.View{AccountID: loan})
		fails("Loans, "+loan, err)
		_, err = h.Debt.Detail(ctx, loan, debt.View{})
		fails("Debt, "+loan, err)
		_, err = h.Accounts.Details(ctx, loan, 1)
		fails("Accounts, "+loan, err)
		for _, kind := range []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCreditCard} {
			account := fmt.Sprint(kind, " ", code)
			_, err := h.Accounts.Details(ctx, account, 1)
			fails("Accounts, "+account, err)
			for _, to := range threeCurrencies {
				_, err = h.Accounts.TransferForm(ctx, fmt.Sprint(domain.TypeChecking, " ", code), fmt.Sprint(domain.TypeLoan, " ", to))
				fails("Accounts, transfer from "+code+" to "+to, err)
				if kind == domain.TypeChecking {
					continue // that is the account that it comes from
				}
				_, err = h.Accounts.PreviewTransfer(ctx, accounts.Transfer{FromAccountID: fmt.Sprint(domain.TypeChecking, " ", code), ToAccountID: account, Amount: money.New(10_00, code), Day: at})
				fails("Accounts, preview of a transfer to "+account, err)
			}
		}
	}
	for what, ask := range map[string]func(context.Context) error{
		"Budgets, forms":   func(ctx context.Context) error { _, err := h.Budgets.Forms(ctx, at); return err },
		"Budgets, choices": func(ctx context.Context) error { _, err := h.Budgets.Choices(ctx); return err },
		"Budgets, rules":   func(ctx context.Context) error { _, err := h.Budgets.Rules(ctx); return err },
		"Goals, proposal": func(ctx context.Context) error {
			_, err := h.Goals.Proposal(ctx, goals.ProposalAsk{ID: "p"})
			return err
		},
		"Goals, choices":   func(ctx context.Context) error { _, err := h.Goals.Choices(ctx); return err },
		"Goals, round-ups": func(ctx context.Context) error { _, err := h.Goals.RoundUps(ctx); return err },
		"Allocate":         func(ctx context.Context) error { _, err := h.Allocation.Plan(ctx, allocation.Ask{}); return err },
		"Allocate, rules":  func(ctx context.Context) error { _, err := h.Allocation.Rules(ctx); return err },
		"Planning, cash":   func(ctx context.Context) error { _, err := h.Planning.Cash(ctx, 60); return err },
		"Planning, purchase": func(ctx context.Context) error {
			_, err := h.Planning.Purchase(ctx, planning.PurchaseTry{Price: "2000"})
			return err
		},
		"Planning, year":       func(ctx context.Context) error { _, err := h.Planning.Year(ctx, "100"); return err },
		"Planning, retirement": func(ctx context.Context) error { _, err := h.Planning.Retirement(ctx, nil); return err },
		"Bills, review":        func(ctx context.Context) error { _, err := h.Recurring.Review(ctx); return err },
		"Bills, later":         func(ctx context.Context) error { _, err := h.Recurring.Later(ctx); return err },
		"Transactions, review": func(ctx context.Context) error { _, err := h.Transactions.Review(ctx, transactions.View{}); return err },
		"Transactions, calendar": func(ctx context.Context) error {
			_, err := h.Transactions.Calendar(ctx, transactions.View{})
			return err
		},
		"Net worth, a choice":       func(ctx context.Context) error { _, err := h.NetWorth.Choice(ctx); return err },
		"Notifications, wins":       func(ctx context.Context) error { _, err := h.Notifications.Wins(ctx); return err },
		"Notifications, bell":       func(ctx context.Context) error { _, err := h.Notifications.Bell(ctx); return err },
		"To-do, suggestions":        func(ctx context.Context) error { _, err := h.Tasks.Suggestions(ctx); return err },
		"Assistant, insights":       func(ctx context.Context) error { _, err := h.Assistant.Insights(ctx); return err },
		"Assistant, can we spend":   func(ctx context.Context) error { _, err := h.Assistant.Answer(ctx, "what can we spend"); return err },
		"Assistant, are we on plan": func(ctx context.Context) error { _, err := h.Assistant.Answer(ctx, "how are our budgets"); return err },
		"Studio, figures":           func(ctx context.Context) error { _, err := h.Studio.Figures(ctx, ""); return err },
		"Reports, tax":              func(ctx context.Context) error { _, err := h.Reports.Tax(ctx, 2026); return err },
		"Accounts, checks":          func(ctx context.Context) error { _, err := h.Accounts.Checks(ctx); return err },
		"Accounts, sweeps":          func(ctx context.Context) error { _, err := h.Accounts.Sweeps(ctx); return err },
	} {
		fails(what, ask(ctx))
	}
	if asked < 200 {
		t.Errorf("only %d questions were asked", asked)
	}

	page, err := h.Budgets.Page(ctx, budgets.View{From: utcOn(2026, 3, 1), To: utcOn(2026, 3, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if missing := slices.Contains(page.Spent.Missing, "CHF"); missing == onlyMoved {
		t.Errorf("Budgets say %v is missing from what was spent", page.Spent.Missing)
	}
	known := 0
	for _, line := range page.Budgets {
		francs := strings.HasSuffix(line.ID, "CHF")
		switch unknown := line.State == budgets.Unavailable; {
		case !unknown && francs, unknown && !francs && onlyMoved:
			t.Errorf("%s has figures: %v, it misses %v", line.ID, !unknown, line.Missing)
		case unknown && !slices.Contains(line.Missing, "CHF"):
			t.Errorf("%s has no figures and does not say that francs are missing: %v", line.ID, line.Missing)
		case !unknown:
			known++
		}
		// It has the dollar and the euro bills. What went to the euro loan pays the dollar one: 50 dollars, 50 euros,
		// and 50 francs of which 50 euros arrived. What went to the franc loan pays the euro one: 50 dollars and
		// 50 euros. The euro bill is all that is known of what the franc card asks for, and more than that went to it. The euro
		// card asks for 250 euros itself, beside the bill of 50 dollars, and got less than that, so nothing paid the bill.
		if want := money.New(50_00+2*55_00+50_00+55_00+55_00, "USD"); onlyMoved && line.ID == "debts USD" && line.PaidByTransfer != want {
			t.Errorf("the dollar budget for debts has %v of paid bills, want %v", line.PaidByTransfer, want)
		}
	}
	if known == 0 {
		t.Error("no budget has figures")
	}
	year, err := h.Budgets.Year(ctx, 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range year.Budgets {
		if out := slices.Contains(year.LeftOut, line.Name); out != (len(line.Missing) > 0) || onlyMoved && out != strings.HasSuffix(line.ID, "CHF") {
			t.Errorf("the year leaves out %s: %v, it misses %v", line.ID, out, line.Missing)
		}
	}
}

// TestSavingArrivesInSeveralCurrencies opens Budgets for a savings account that gets money in two currencies, and
// for one whose goal has an entry in a currency without an exchange rate.
func TestSavingArrivesInSeveralCurrencies(t *testing.T) {
	t.Run("from accounts in two currencies", func(t *testing.T) {
		now := utcOn(2026, 3, 15).Add(12 * time.Hour)
		h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
			{ID: "chk-usd", Name: "Checking USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OpeningBalance: money.New(5000_00, "USD")},
			{ID: "chk-eur", Name: "Checking EUR", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "EUR", OpeningBalance: money.New(5000_00, "EUR")},
			{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeSavings,
				Currency: "USD", OpeningBalance: money.New(1000_00, "USD")},
		}, nil, map[string]float64{"EUR": 1.10})
		if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for _, err := range []error{
				kernel.Put(tx, kernel.Categories, domain.Category{ID: "savecat", Name: "Savings", Kind: domain.KindExpense}),
				kernel.Put(tx, kernel.Goals, domain.Goal{ID: "g1", Name: "Trip", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
					TargetAmount: money.New(5000_00, "USD"), MonthlyContribution: money.New(500_00, "USD"), AccountID: "sav", CreatedAt: utcOn(2026, 1, 1)}),
				kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "b-save", Name: "Save Trip", CategoryID: "savecat", Direction: domain.DirectionSave,
					LinkedGoalID: "g1", Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD"), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: utcOn(2026, 1, 1)}),
				kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t1-out", AccountID: "chk-usd", TransferAccountID: "sav", TransferGroupID: "g1", CategoryID: "savecat", Date: utcOn(2026, 3, 5), Amount: money.New(-100_00, "USD")}),
				kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t1-in", AccountID: "sav", TransferAccountID: "chk-usd", TransferGroupID: "g1", Date: utcOn(2026, 3, 5), Amount: money.New(100_00, "USD")}),
				kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t2-out", AccountID: "chk-eur", TransferAccountID: "sav", TransferGroupID: "g2", CategoryID: "savecat", Date: utcOn(2026, 3, 6), Amount: money.New(-50_00, "EUR")}),
				kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t2-in", AccountID: "sav", TransferAccountID: "chk-eur", TransferGroupID: "g2", Date: utcOn(2026, 3, 6), Amount: money.New(55_00, "USD")}),
			} {
				if err != nil {
					return err
				}
			}
			return nil
		}}); err != nil {
			t.Fatal(err)
		}
		page, err := h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, 3, 1), To: utcOn(2026, 3, 31)})
		if err != nil {
			t.Fatal(err)
		}
		// 100 dollars, and 50 euros that arrived as 55 dollars.
		if want := money.New(155_00, "USD"); page.Waiting.Amount != want || !page.Waiting.Complete() {
			t.Errorf("arrived and not set aside yet: %+v, want %v", page.Waiting, want)
		}
	})

	t.Run("a goal has an entry without an exchange rate", func(t *testing.T) {
		now := utcOn(2026, 3, 15).Add(12 * time.Hour)
		h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
			{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OpeningBalance: money.New(5000_00, "USD")},
			{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeSavings,
				Currency: "USD", OpeningBalance: money.New(1000_00, "USD"), MonthlySavings: money.New(300_00, "USD")},
		}, nil, nil)
		if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for _, err := range []error{
				kernel.Put(tx, kernel.Goals, domain.Goal{ID: "g1", Name: "Trip", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
					TargetAmount: money.New(5000_00, "USD"), MonthlyContribution: money.New(500_00, "USD"), AccountID: "sav", CreatedAt: utcOn(2026, 1, 1),
					Contributions: []domain.GoalContribution{{ID: "c1", AccountID: "sav", At: utcOn(2026, 3, 5), Amount: money.New(100_00, "CHF")}}}),
				kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t1-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Date: utcOn(2026, 3, 5), Amount: money.New(-300_00, "USD")}),
				kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t1-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Date: utcOn(2026, 3, 5), Amount: money.New(300_00, "USD")}),
			} {
				if err != nil {
					return err
				}
			}
			return nil
		}}); err != nil {
			t.Fatal(err)
		}
		page, err := h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, 3, 1), To: utcOn(2026, 3, 31)})
		if err != nil {
			t.Fatal(err)
		}
		if !page.Waiting.Amount.IsZero() || !slices.Equal(page.Waiting.Missing, []string{"CHF"}) {
			t.Errorf("arrived and not set aside yet: %+v, want nothing but that francs are missing", page.Waiting)
		}
	})
}
