// SPDX-License-Identifier: MIT

package apphost

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// pressed is a household of two people on March 18, 2026, in which cash is short, bills are late and payments on
// debts are missed about as often as not. GBP has no exchange rate.
func pressed(t *testing.T, seed uint64) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = reactions(), invariants() })
	roll := rand.New(rand.NewPCG(seed, 814))
	today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	day := func(from, to int) time.Time { return today.AddDate(0, 0, from+roll.IntN(to-from+1)) }
	owner := func() string { return []string{"ann", "ben", domain.GroupOwnerID}[roll.IntN(3)] }
	in := func(minor int64, code string) money.Money { return money.New(minor, code) }

	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1})})
	var cash []domain.Account
	for i := range roll.IntN(4) {
		code := []string{"USD", "USD", "USD", "EUR", "GBP"}[roll.IntN(5)]
		cash = append(cash, domain.Account{ID: fmt.Sprint("cash", i), Name: fmt.Sprint("Cash ", i), OwnerID: owner(), Class: domain.ClassAsset, Archived: roll.IntN(8) == 0,
			Type: []domain.AccountType{domain.TypeChecking, domain.TypeSavings}[roll.IntN(2)], Currency: code, OpeningBalance: in(roll.Int64N(3000_00)-900_00, code)})
	}
	kerneltest.Seed(t, f, kernel.Accounts, cash...)
	// Debts are paid from an account that is no cash, so that cash is what the lines above say.
	debts := 0
	if roll.IntN(5) > 0 {
		debts = roll.IntN(4)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "fund", Name: "Fund", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: in(90_000_00, "USD")})
	}
	from := func() string {
		if len(cash) == 0 || roll.IntN(3) == 0 {
			return ""
		}
		return cash[roll.IntN(len(cash))].ID
	}
	for i := range roll.IntN(4) {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: fmt.Sprint("bill", i), Label: fmt.Sprint("Bill ", i), Amount: in(-1-roll.Int64N(700_00), "USD"),
			Cadence: domain.CadenceMonthly, NextDue: day(-40, 20), AccountID: from(), Autopay: roll.IntN(4) == 0})
	}
	for i := range debts {
		id, apr, opened := fmt.Sprint("debt", i), 6.5, today.AddDate(0, -5, 0)
		owed := domain.Account{ID: id, Name: fmt.Sprint("Debt ", i), OwnerID: owner(), Class: domain.ClassLiability, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
			Type:           []domain.AccountType{domain.TypeCreditCard, domain.TypeLoan, domain.TypeMortgage, domain.TypePersonalLoan}[roll.IntN(4)],
			OpeningBalance: in(-9000_00-roll.Int64N(9000_00), "USD"), InterestRateAPR: &apr, MinPayment: in(100_00+roll.Int64N(200_00), "USD"), DueDayOfMonth: 1 + roll.IntN(28),
			BalanceAsOf: opened, Archived: roll.IntN(9) == 0}
		if roll.IntN(3) == 0 {
			owed.BalanceAsOf = day(-30, 0) // confirmed not long ago
		}
		kerneltest.Seed(t, f, kernel.Accounts, owed)
		if roll.IntN(3) == 0 {
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "pays-" + id, Label: "Payment " + id, Amount: in(-owed.MinPayment.Amount, "USD"), Cadence: domain.CadenceMonthly,
				NextDue: day(-40, 20), AccountID: from(), PaysAccountID: id})
		}
		pay := func(n int, on time.Time, amount int64) {
			group := fmt.Sprint(id, "-paid", n)
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: group, AccountID: id, TransferAccountID: "fund", TransferGroupID: group, Date: on, Desc: "Payment", Amount: in(amount, "USD")},
				domain.Transaction{ID: group + "-out", AccountID: "fund", TransferAccountID: id, TransferGroupID: group, Date: on, Desc: "Payment", Amount: in(-amount, "USD")})
		}
		least := owed.MinPayment.Amount
		if roll.IntN(3) == 0 { // now and then, whole payments and parts, some of them entered for a later day
			for n := range roll.IntN(4) {
				pay(n, day(-100, 6), []int64{least, least, 1 + roll.Int64N(least)}[roll.IntN(3)])
			}
			continue
		}
		due := time.Date(2026, time.March, owed.DueDayOfMonth, 0, 0, 0, 0, time.UTC)
		if !due.Before(today) {
			due = due.AddDate(0, -1, 0)
		}
		for n := range 3 { // each month on its day, until the last time
			pay(n, due.AddDate(0, -1-n, 0), least)
		}
		switch roll.IntN(5) {
		case 0:
			pay(3, due, least)
		case 1:
			pay(3, due, 1+roll.Int64N(least-1))
		case 2:
			pay(3, day(1, 6), least)
		}
	}
	for _, category := range []string{"food", "fun"} {
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: category, Name: category, Kind: domain.KindExpense})
		if roll.IntN(5) > 0 {
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: category, Name: category, CategoryID: category, OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: in(50_00+roll.Int64N(500_00), "USD")})
		}
	}
	if len(cash) > 0 {
		at := cash[0]
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "meal", AccountID: at.ID, Date: day(-17, 0), CategoryID: "food", Desc: "Meal", Amount: in(-1-roll.Int64N(300_00), at.Currency)})
		if roll.IntN(4) > 0 {
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: owner(), TargetAmount: in(9_000_00, at.Currency), CurrentAmount: in(0, at.Currency),
				Allocations: []domain.GoalAllocation{{AccountID: at.ID, Amount: in(1+roll.Int64N(2500_00), at.Currency)}}})
		}
	}
	return f
}

// claims pairs the states in which Home has nothing to spend with what Budgets says that the money is needed for.
var claims = map[dashboard.SpendState]budgets.Claim{
	dashboard.Short: budgets.ClaimBills, dashboard.AsideShort: budgets.ClaimAside, dashboard.GoalsShort: budgets.ClaimGoals,
	dashboard.KeepShort: budgets.ClaimKeep, dashboard.Spent: budgets.ClaimAll,
}

// budgetsKnow compares what Budgets says about the accounts with what Home says.
func budgetsKnow(t *testing.T, about string, home dashboard.Spendable, says *budgets.CashShort) {
	t.Helper()
	claim, short := claims[home.State]
	if short != (says != nil) {
		t.Errorf("%s: Home is %q by %v, Budgets says %+v", about, home.State, home.Lacking, says)
		return
	}
	if short && (says.For != claim || says.By.Amount != home.Lacking || !says.Until.Equal(home.Until) || says.By.Complete() != home.Left.Complete()) {
		t.Errorf("%s: Home is %q by %v until %v, Budgets says %+v", about, home.State, home.Lacking, home.Until, says)
	}
}

// Budgets said that $483.13 was left to spend and lasts, and Home that the household was $2,265.80 short.
// Budgets knows of every shortage that Home names, with the same amount and day, and of no other.
func TestBudgetsAndHomeAgreeOnWhatIsShort(t *testing.T) {
	seen := map[dashboard.SpendState]int{}
	for seed := range uint64(250) {
		f := pressed(t, seed)
		for _, member := range []string{"", "ann", "ben"} {
			about := fmt.Sprintf("household %d for %q", seed, member)
			home, err := dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{MemberID: member})
			if err != nil {
				t.Fatal(about, err)
			}
			page, err := budgets.New(f.Kernel).Page(t.Context(), budgets.View{MemberID: member})
			if err != nil {
				t.Fatal(about, err)
			}
			spend := home.Spendable
			seen[spend.State]++
			budgetsKnow(t, about, spend, page.Short)
		}
	}
	for _, state := range []dashboard.SpendState{dashboard.Fine, dashboard.Short, dashboard.AsideShort, dashboard.Unknown} {
		if seen[state] < 20 {
			t.Errorf("only %d households are %s: this tests too little", seen[state], state)
		}
	}
}

// Worked out by hand: $97.20 less $1,820 overdrawn and $543 of late bills is $2,265.80 below zero, while the
// plan of $600 has $480 left. A month that is over or still to come says nothing about today's cash.
func TestThePlanHasMoneyLeftAndTheAccountsDoNot(t *testing.T) {
	f := kerneltest.New(t)
	day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	usd := func(amount int64) money.Money { return money.New(amount, "USD") }
	account := func(id string, balance int64) domain.Account {
		return domain.Account{ID: id, Name: id, Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: usd(balance)}
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("joint", -1_700_00), account("cash", 97_20))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(600_00)})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "meal", AccountID: "joint", Date: day(3, 2), CategoryID: "food", Desc: "Meal", Amount: usd(-120_00)})
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-83_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 3), AccountID: "joint"},
		domain.Recurring{ID: "car", Label: "Car insurance", Amount: usd(-460_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 10), AccountID: "joint"})
	at := func(view budgets.View) budgets.Page {
		page, err := budgets.New(f.Kernel).Page(t.Context(), view)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	page := at(budgets.View{})
	if page.Whole == nil || page.Whole.Left.Amount != usd(480_00) || page.Short == nil || page.Short.By.Amount != usd(2_265_80) || !page.Short.Until.Equal(day(3, 31)) || page.Short.For != budgets.ClaimBills {
		t.Errorf("the plan has %+v left, the accounts are short by %+v", page.Whole, page.Short)
	}
	for _, month := range []time.Month{time.February, time.April} {
		if other := at(budgets.View{From: day(month, 1), To: day(month, 28)}); other.Short != nil {
			t.Errorf("%v says %+v about the cash of today", month, other.Short)
		}
	}
}

// late is one late payment as a page names it.
type late struct {
	bill, day string
	amount    money.Money
}

func lateOn(bill string, day time.Time, amount money.Money) late {
	return late{bill: bill, day: day.Format(time.DateOnly), amount: amount.Abs()}
}

// lateOnBills are the late payments that Bills lists.
func lateOnBills(t *testing.T, f *kerneltest.Fixture) map[late]recurring.Due {
	t.Helper()
	return inState(t, f, recurring.Overdue)
}

// inState are the payments in a state that Bills lists.
func inState(t *testing.T, f *kerneltest.Fixture, state recurring.DueState) map[late]recurring.Due {
	t.Helper()
	page, err := recurring.New(f.Kernel).Page(t.Context(), recurring.View{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[late]recurring.Due{}
	for _, stretch := range page.Ahead {
		for _, due := range stretch.Dues {
			if due.State == state {
				out[lateOn(due.BillID, due.Day, due.Amount)] = due
			}
		}
	}
	return out
}

// Fix my finances began with insurance deductibles while an account was $1,820 overdrawn and three bills were late.
// It names every overdrawn account and every late bill that Home and Bills name, and the steps stay in their order.
func TestFixMyFinancesKnowsWhatIsUrgent(t *testing.T) {
	overdrafts, lates := 0, 0
	for seed := range uint64(250) {
		f := pressed(t, seed)
		about := fmt.Sprintf("household %d", seed)
		plan, err := fixplan.New(f.Kernel).Page(t.Context())
		if err != nil {
			t.Fatal(about, err)
		}
		if plan.Empty {
			continue // Without an account the page only asks for one.
		}
		home, err := dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(about, err)
		}
		var below []string
		homeLate, planLate, total := map[late]bool{}, map[late]bool{}, int64(0)
		for _, need := range home.Needs {
			switch need.Kind {
			case dashboard.NeedOverdrawn:
				below = append(below, fmt.Sprint(need.RecordID, need.Amount))
			case dashboard.NeedBillLate:
				homeLate[lateOn(need.RecordID, need.Day, need.Amount)] = true
			}
		}
		var said []string
		for _, o := range plan.Overdrawn {
			said = append(said, fmt.Sprint(o.AccountID, o.By))
		}
		if !slices.Equal(said, below) {
			t.Errorf("%s: Home has %v overdrawn, the plan %v", about, below, said)
		}
		for _, l := range plan.Late {
			planLate[lateOn(l.BillID, l.Day, l.Amount)] = true
			total += l.Amount.Amount
		}
		bills := lateOnBills(t, f)
		if !maps.Equal(planLate, homeLate) || len(planLate) != len(bills) || len(planLate) != len(plan.Late) {
			t.Errorf("%s: Home has %v late, Bills %v and the plan %v", about, homeLate, bills, planLate)
		}
		for l := range planLate {
			if _, there := bills[l]; !there {
				t.Errorf("%s: %v is not late on Bills", about, l)
			}
		}
		if len(plan.Late) > 0 && plan.LateTotal.Amount.Amount != total { // all of them are in dollars
			t.Errorf("%s: %v come to %v", about, plan.Late, plan.LateTotal)
		}
		overdrafts, lates = overdrafts+len(below), lates+len(planLate)
	}
	if overdrafts < 50 || lates < 100 {
		t.Errorf("%d overdrawn accounts and %d late bills: this tests too little", overdrafts, lates)
	}
}

// The drawer of a loan said "$320 by Dec 5" on December 28, and neither Debt nor Loans said that it is late. Both,
// and the drawer, name the payments on a debt that Bills calls late, with the same day and amount, and no others.
func TestDebtAndLoansKnowWhatIsLate(t *testing.T) {
	compared, passed := 0, 0
	for seed := range uint64(300) {
		f := pressed(t, seed)
		about := fmt.Sprintf("household %d", seed)
		want := map[string]map[late]bool{} // by debt
		for l, due := range lateOnBills(t, f) {
			debtID := cmp.Or(due.DebtID, strings.TrimPrefix(due.ItemID, "pays-"))
			if !strings.HasPrefix(debtID, "debt") {
				continue // It pays no debt.
			}
			if want[debtID] == nil {
				want[debtID] = map[late]bool{}
			}
			want[debtID][l] = true
		}
		check := func(where, id string, got []kernelread.Late) {
			t.Helper()
			set := map[late]bool{}
			for _, l := range got {
				set[lateOn(l.BillID, l.Day, l.Amount)] = true
			}
			if !maps.Equal(set, want[id]) || len(set) != len(got) {
				t.Errorf("%s: %s of %s says %v is late, Bills %v", about, where, id, got, want[id])
			}
		}
		owing, err := debt.New(f.Kernel).Page(t.Context(), debt.View{})
		if err != nil {
			t.Fatal(about, err)
		}
		seen, all := map[string]bool{}, 0
		for _, row := range slices.Concat(owing.Planned.Rows, owing.Outside.Rows) {
			seen[row.AccountID] = true
			check("Debt", row.AccountID, row.Late)
			detail, err := debt.New(f.Kernel).Detail(t.Context(), row.AccountID, debt.View{})
			if err != nil {
				t.Fatal(about, err)
			}
			check("the drawer", row.AccountID, detail.Late)
			if len(row.Late) == 0 && !row.Next.Day.IsZero() && row.Next.Day.Before(owing.Today) {
				passed++ // It can still be booked, or a part of it came in.
			}
			compared, all = compared+len(row.Late), all+len(row.Late)
		}
		if len(owing.Late) != all {
			t.Errorf("%s: Debt names %d late payments and its rows %d", about, len(owing.Late), all)
		}
		for id := range want {
			if !seen[id] {
				t.Errorf("%s: %s has a late bill and is not on Debt", about, id)
			}
		}
		list, err := loans.New(f.Kernel).Page(t.Context(), loans.View{})
		if err != nil {
			t.Fatal(about, err)
		}
		all = 0
		for _, row := range slices.Concat(list.Loans, list.PaidOff) {
			check("Loans", row.AccountID, row.Late)
			all += len(row.Late)
			one, err := loans.New(f.Kernel).Page(t.Context(), loans.View{AccountID: row.AccountID})
			if err != nil {
				t.Fatal(about, err)
			}
			check("the page of one loan", row.AccountID, one.Late)
		}
		if len(list.Late) != all {
			t.Errorf("%s: Loans names %d late payments and its rows %d", about, len(list.Late), all)
		}
	}
	if compared < 50 || passed < 10 {
		t.Errorf("%d late payments and %d that passed and are not late: this tests too little", compared, passed)
	}
}
