// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// told writes a sum down, in dollars, and checks that it adds up.
func told(t *testing.T, p Purchase) string {
	t.Helper()
	out, sum := "", int64(0)
	for _, line := range p.Lines {
		out += fmt.Sprintf("%s %d ", line.Kind, line.Amount.Amount/100)
		switch line.Kind {
		case LineHave, LineLeft:
			if line.Amount.Amount != sum {
				t.Errorf("%s %v after %d", line.Kind, line.Amount, sum)
			}
		case LineMissing:
			if line.Amount.Amount != -sum {
				t.Errorf("%s %v after %d", line.Kind, line.Amount, sum)
			}
		default:
			sum += line.Amount.Amount
		}
	}
	return out
}

func TestPurchase(t *testing.T) {
	far := domain.Goal{ID: "house", Name: "House", TargetAmount: usd(200000000), CurrentAmount: usd(0), TargetDate: time.Date(2076, 1, 1, 0, 0, 0, 0, time.UTC),
		Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}
	for name, c := range map[string]struct {
		in, out, keep int64
		goals         []domain.Goal
		try           PurchaseTry
		state         PurchaseState
		by            time.Time
		stuck         Stuck
		sum           string
		sooner        *Sooner
	}{
		"no price":              {in: 3000, out: 2000, try: PurchaseTry{Price: "-4"}, state: PurchaseNoPrice},
		"now":                   {in: 3000, out: 2000, try: PurchaseTry{Price: "1500"}, state: PurchaseFits, sum: "free 4000 price -1500 left 2500 "},
		"to the cent":           {in: 3000, out: 2000, try: PurchaseTry{Price: "4000.00"}, state: PurchaseFits, sum: "free 4000 price -4000 left 0 "},
		"next month":            {in: 3000, out: 2000, try: PurchaseTry{Price: "4500"}, state: PurchaseLater, by: day(4, 1), sum: "free 4000 price -4500 missing 500 "},
		"with a reserve":        {in: 3000, out: 2000, keep: 1000, try: PurchaseTry{Price: "4500"}, state: PurchaseLater, by: day(5, 1), sum: "free 3000 price -4500 missing 1500 "},
		"less than the reserve": {in: 3000, out: 2000, keep: 5000, try: PurchaseTry{Price: "500"}, state: PurchaseLater, by: day(5, 1), sum: "free 0 keep -1000 price -500 missing 1500 "},
		"in June":               {in: 3000, out: 2000, try: PurchaseTry{Price: "6500", Month: day(6, 20)}, state: PurchaseFits, sum: "free 4000 usual 3000 have 7000 price -6500 left 500 "},
		"after June":            {in: 3000, out: 2000, try: PurchaseTry{Price: "7500", Month: day(6, 1)}, state: PurchaseLater, by: day(7, 1), sum: "free 4000 usual 3000 have 7000 price -7500 missing 500 "},
		"a month too far":       {in: 3000, out: 2000, try: PurchaseTry{Price: "1500", Month: day(3, 1)}, state: PurchaseFits, sum: "free 4000 price -1500 left 2500 "},
		"a castle":              {in: 3000, out: 2000, try: PurchaseTry{Price: "9000000"}, state: PurchaseNever, stuck: StuckLong, sum: "free 4000 price -9000000 missing 8996000 "},
		"overspending":          {in: 3000, out: 3100, try: PurchaseTry{Price: "4500"}, state: PurchaseNever, stuck: StuckOverspent, sum: "free 700 price -4500 missing 3800 "},
		"even":                  {in: 3000, out: 3000, try: PurchaseTry{Price: "4500"}, state: PurchaseNever, stuck: StuckEven, sum: "free 1000 price -4500 missing 3500 "},
		"now and not in June":   {in: 3000, out: 3100, try: PurchaseTry{Price: "600", Month: day(6, 1)}, state: PurchaseNever, stuck: StuckOverspent, sum: "free 700 usual -300 have 400 price -600 missing 200 ", sooner: &Sooner{Left: usd(10000)}},
		"neither now nor later": {in: 3000, out: 3100, try: PurchaseTry{Price: "800", Month: day(6, 1)}, state: PurchaseNever, stuck: StuckOverspent, sum: "free 700 usual -300 have 400 price -800 missing 400 "},
		"goals first":           {in: 3000, out: 2000, goals: []domain.Goal{far}, try: PurchaseTry{Price: "4500"}, state: PurchaseNever, stuck: StuckGoals},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := months(t, 100000, c.in*100, c.out*100)
			if c.keep > 0 {
				keep(t, f, c.keep*100)
			}
			kerneltest.Seed(t, f, kernel.Goals, c.goals...)
			got := must(api.Purchase(t.Context(), c.try))(t)
			sum := told(t, got)
			if got.State != c.state || !got.By.Equal(c.by) || got.Stuck != c.stuck || c.goals == nil && sum != c.sum {
				t.Errorf("got %s by %s, %q, %q", got.State, got.By, got.Stuck, sum)
			}
			if !got.Until.Equal(day(3, 31)) || len(got.Months) != 24 || !got.Months[0].Equal(day(4, 1)) || got.Pace == nil || got.Pace.Kept != usd((c.in-c.out)*100) || len(got.Pace.Months) != 3 {
				t.Errorf("%+v", got)
			}
			if !reflect.DeepEqual(got.Sooner, c.sooner) {
				t.Errorf("sooner it is %+v, want %+v", got.Sooner, c.sooner)
			}
			if (got.Pace.Goals != nil) != (c.goals != nil) {
				t.Errorf("goals ask for %v", got.Pace.Goals)
			}
		})
	}
}

// A loan that is paid by a transfer takes money that cannot be spent, and net worth does not notice.
func TestLoanPaymentsCannotBeSpent(t *testing.T) {
	f, api := usual(t, account("car", domain.TypeLoan, usd(-900000)))
	pay := row("car", day(2, 5), -30000)
	pay.TransferAccountID = "car"
	back := row("car-in", day(2, 5), 30000)
	back.AccountID, back.TransferAccountID = "car", "chk"
	kerneltest.Seed(t, f, kernel.Transactions, pay, back)
	try := PurchaseTry{Price: "6000", Month: day(6, 1)}
	got := must(api.Purchase(t.Context(), try))(t)
	if p := got.Pace; p.Kept != usd(90000) || p.Before != usd(100000) || p.Debts == nil || *p.Debts != usd(10000) {
		t.Errorf("pace %+v", got.Pace)
	}
	// Both start from the same month, and the sum shows what the debts take.
	if sum := told(t, got); sum != "free 3700 usual 3000 debts -300 have 6400 price -6000 left 400 " {
		t.Error(sum)
	}
	year := must(api.Year(t.Context(), ""))(t).Pace
	if year.Kept != usd(100000) || year.Before != got.Pace.Before || year.Debts != nil || !slices.Equal(year.Months, got.Pace.Months) || year.Months[2].Amount != usd(100000) {
		t.Errorf("pace %+v", year)
	}
}

// A voluntary loan payment that a payoff goal also asks for counts once, not in both Debts and Goals (#852).
func TestLoanPaymentWithPayoffGoalCountsOnce(t *testing.T) {
	for name, c := range map[string]struct {
		bill, interest int64
		targetDate     time.Time
		state          PurchaseState
		left           int64
		debts          *int64
		kept, goals    int64
		sum            string
	}{
		"goal without a bill": {
			targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC),
			state:      PurchaseFits, left: 200000, debts: nil, kept: 100000, goals: 50000,
			sum: "free 2000 usual 6000 goals -3000 have 5000 price -3000 left 2000 ",
		},
		"goal with a bill of 200": {
			bill: 20000, targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC),
			state: PurchaseFits, left: 200000, debts: some(int64(20000)), kept: 80000, goals: 30000,
			sum: "free 2000 usual 6000 debts -1200 goals -1800 have 5000 price -3000 left 2000 ",
		},
		"paid more than the goal asks": {
			bill: 20000, targetDate: time.Date(2028, 4, 1, 0, 0, 0, 0, time.UTC),
			state: PurchaseFits, left: 220000, debts: some(int64(40000)), kept: 60000, goals: 10000,
			sum: "free 2200 usual 6000 debts -2400 goals -600 have 5200 price -3000 left 2200 ",
		},
		"bill and booked loan interest": {
			bill: 20000, interest: 5000, targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC),
			state: PurchaseFits, left: 193000, debts: some(int64(15000)), kept: 80000, goals: 31000,
			sum: "free 1990 usual 5700 debts -900 goals -1860 have 4930 price -3000 left 1930 ",
		},
	} {
		t.Run(name, func(t *testing.T) {
			car := account("car", domain.TypeLoan, usd(-900000))
			if c.bill > 0 {
				car.DueDayOfMonth, car.MinPayment = 25, usd(c.bill)
			}
			f, api := usual(t, car)
			for m := range time.Month(3) {
				pay := row("pay-"+m.String(), day(m, 5), -50000)
				pay.TransferAccountID = "car"
				back := row("back-"+m.String(), day(m, 5), 50000)
				back.AccountID, back.TransferAccountID = "car", "chk"
				kerneltest.Seed(t, f, kernel.Transactions, pay, back)
				if c.interest > 0 {
					charge := row("int-"+m.String(), day(m, 6), -c.interest)
					charge.AccountID = "car"
					kerneltest.Seed(t, f, kernel.Transactions, charge)
				}
			}
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{
				ID: "payoff", Name: "Pay off the car", AccountID: "car",
				TargetAmount: usd(900000), CurrentAmount: usd(0),
				Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
				CreatedAt:  time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC),
				TargetDate: c.targetDate,
			})
			got := must(api.Purchase(t.Context(), PurchaseTry{Price: "3000", Month: day(9, 1)}))(t)
			sum := told(t, got)
			debtsMatch := (got.Pace.Debts == nil && c.debts == nil) || (got.Pace.Debts != nil && c.debts != nil && *got.Pace.Debts == usd(*c.debts))
			if got.State != c.state || got.Left != usd(c.left) || !debtsMatch || got.Pace.Kept != usd(c.kept) || got.Pace.Goals == nil || *got.Pace.Goals != usd(c.goals) || sum != c.sum {
				t.Errorf("got state=%s left=%v pace=%+v sum=%q", got.State, got.Left, got.Pace, sum)
			}
		})
	}
}

func TestPurchaseWithoutAUsualMonth(t *testing.T) {
	f, api := setup(t, account("chk", domain.TypeChecking, usd(100000)))
	got := must(api.Purchase(t.Context(), PurchaseTry{Price: "1500"}))(t)
	if got.State != PurchaseNotNow || got.Short != usd(50000) || !got.Ready.Equal(day(5, 1)) || got.Pace != nil {
		t.Errorf("%+v", got)
	}
	got = must(api.Purchase(t.Context(), PurchaseTry{Price: "500", Month: day(7, 1)}))(t)
	if got.State != PurchaseNoPace || got.Lines != nil || !got.Month.Equal(day(7, 1)) {
		t.Errorf("%+v", got)
	}
	kerneltest.Seed(t, f, kernel.Recurring, item("rent", -150000, day(3, 25)))
	if got = must(api.Purchase(t.Context(), PurchaseTry{}))(t); got.Overspent == nil || *got.Overspent != usd(50000) || got.Free.Amount != usd(-50000) {
		t.Errorf("%+v", got)
	}
	_, err := api.Purchase(t.Context(), PurchaseTry{Price: "92233720368547758.07"})
	refused(t, err, "price", ProblemTooLarge)
}

// A goal that waits asks for nothing until it starts again, and one that is done or put away never does.
func TestGoalsThatWaitCountFromTheirMonthOn(t *testing.T) {
	goal := func(id string, change func(*domain.Goal)) domain.Goal {
		g := domain.Goal{ID: id, Name: id, TargetAmount: usd(140000), CurrentAmount: usd(0), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}
		change(&g)
		return g
	}
	quiet := []domain.Goal{
		goal("done", func(g *domain.Goal) { g.CurrentAmount, g.TargetDate = g.TargetAmount, day(12, 31) }),
		goal("away", func(g *domain.Goal) { g.Archived, g.TargetDate = true, day(12, 31) }),
		goal("someday", func(*domain.Goal) {}),
	}
	// $1,400 from June to December are $200 a month.
	waits := goal("roof", func(g *domain.Goal) { g.PausedUntil, g.TargetDate = day(6, 1), day(12, 31) })
	abroad := goal("trip", func(g *domain.Goal) {
		g.TargetAmount, g.CurrentAmount, g.TargetDate = money.New(100000, "GBP"), money.New(0, "GBP"), day(12, 31)
	})
	for name, c := range map[string]struct {
		goals   []domain.Goal
		by      time.Time
		missing []string
	}{
		"nothing asked":  {goals: quiet, by: day(8, 1)},
		"from June on":   {goals: append(slices.Clone(quiet), waits), by: day(9, 1)},
		"without a rate": {goals: append(slices.Clone(quiet), abroad), by: day(8, 1), missing: []string{"GBP"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := usual(t)
			kerneltest.Seed(t, f, kernel.Goals, c.goals...)
			got := must(api.Purchase(t.Context(), PurchaseTry{Price: "8500"}))(t)
			if got.State != PurchaseLater || !got.By.Equal(c.by) || got.Pace.Goals != nil || !slices.Equal(got.Pace.Missing, c.missing) {
				t.Errorf("by %s, free %v, %+v", got.By, got.Free, got.Pace)
			}
		})
	}
}

// Every answer needs its records. What cannot be read is an error and never a zero.
func TestARecordThatCannotBeReadIsNoAnswer(t *testing.T) {
	all := []string{"cash", "purchase", "year", "plan"}
	for table, wanted := range map[string][]string{
		kernel.Accounts.Table():     append([]string{"retirement"}, all...),
		kernel.Transactions.Table(): append([]string{"retirement"}, all...),
		kernel.TxnLinks.Table():     append([]string{"retirement"}, all...),
		kernel.Recurring.Table():    all,
		kernel.Goals.Table():        all,
		kernel.Earmarks.Table():     {"cash", "purchase"},
		kernel.Plans.Table():        {"year"},
	} {
		t.Run(table, func(t *testing.T) {
			f, api := usual(t, pension(100))
			must(api.AddPlan(t.Context(), draft("trip", nil)))(t)
			f.Unreadable("every kind of record in turn cannot be read")
			f.Store.Write(t, table, "zz-broken", "not a record")
			fail(t, api, wanted)
		})
	}
}

// What does not fit into an amount is an error as well, and never another amount.
func TestAmountsThatDoNotFitAreNoAnswer(t *testing.T) {
	const most = math.MaxInt64
	for name, c := range map[string]struct {
		accounts []domain.Account
		due      []domain.Recurring
		goals    []domain.Goal
		wanted   []string
	}{
		"cash":       {accounts: []domain.Account{account("more", domain.TypeSavings, usd(most))}, wanted: []string{"cash", "purchase", "year"}},
		"bills":      {due: []domain.Recurring{item("one", -most, day(3, 20)), item("two", -most, day(3, 21))}, wanted: []string{"cash", "purchase"}},
		"goals":      {goals: []domain.Goal{{ID: "one", Name: "One", TargetAmount: usd(most), CurrentAmount: usd(0), TargetDate: day(3, 30)}, {ID: "two", Name: "Two", TargetAmount: usd(most), CurrentAmount: usd(0), TargetDate: day(3, 30)}}, wanted: []string{"purchase"}},
		"retirement": {accounts: []domain.Account{pension(most), account("more", domain.TypeRetirement, usd(most))}, wanted: []string{"retirement", "year"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := usual(t)
			if len(c.accounts) > 0 {
				f.Broken("the balances do not fit into one amount", integrity.CheckNetWorth)
			}
			kerneltest.Seed(t, f, kernel.Accounts, c.accounts...)
			kerneltest.Seed(t, f, kernel.Recurring, c.due...)
			kerneltest.Seed(t, f, kernel.Goals, c.goals...)
			fail(t, api, c.wanted)
		})
	}
}

// fail checks that the calls of these names return an error.
func fail(t *testing.T, api API, wanted []string) {
	t.Helper()
	calls := map[string]func(context.Context, API) error{
		"cash":       func(ctx context.Context, api API) error { return second(api.Cash(ctx, 30)) },
		"purchase":   func(ctx context.Context, api API) error { return second(api.Purchase(ctx, PurchaseTry{Price: "5"})) },
		"year":       func(ctx context.Context, api API) error { return second(api.Year(ctx, "")) },
		"plan":       func(ctx context.Context, api API) error { return second(api.Plan(ctx, "trip")) },
		"form":       func(ctx context.Context, api API) error { return second(api.PlanForm(ctx, "trip")) },
		"retirement": func(ctx context.Context, api API) error { return second(api.Retirement(ctx, nil)) },
		"edit": func(ctx context.Context, api API) error {
			return second(api.EditPlan(ctx, PlanEdit{PlanDraft: draft("trip", nil)}))
		},
	}
	for name, call := range calls {
		if err := call(t.Context(), api); err == nil && slices.Contains(wanted, name) {
			t.Errorf("%s ignored it", name)
		}
	}
}
