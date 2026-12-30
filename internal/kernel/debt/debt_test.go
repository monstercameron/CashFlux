// SPDX-License-Identifier: MIT

package debt_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func on(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func ptr[T any](v T) *T { return &v }

func percent(t *testing.T, v float64) *money.Rate {
	t.Helper()
	rate, err := money.Percent(v)
	if err != nil {
		t.Fatal(err)
	}
	return &rate
}

// owes is a debt whose balance somebody confirmed today, June 20. What is due earlier in the month has its interest in it.
func owes(id string, owed int64, apr float64, minimum int64, day int) domain.Account {
	return domain.Account{ID: id, Name: "The " + id, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: usd(-owed), InterestRateAPR: &apr, MinPayment: usd(minimum), DueDayOfMonth: day, BalanceAsOf: on(2026, 6, 20)}
}

func with(account domain.Account, change func(*domain.Account)) domain.Account {
	change(&account)
	return account
}

// The two debts most tests are about: together $75.00 a month at least.
func visa() domain.Account  { return owes("visa", 1000_00, 24, 50_00, 5) }
func store() domain.Account { return owes("store", 500_00, 12, 25_00, 28) }

// overpaid is a card with $100 on it, until refund gives $120 back.
func overpaid(id string) domain.Account { return owes(id, 100_00, 5, 10_00, 1) }

func refund(t *testing.T, f *kerneltest.Fixture, accounts []domain.Account) {
	t.Helper()
	for _, a := range accounts {
		if a.OpeningBalance == usd(-100_00) {
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "refund", AccountID: a.ID, Date: on(2026, 6, 1), Amount: usd(120_00), Desc: "Refund"})
		}
	}
}

func household(t *testing.T, accounts ...domain.Account) (*kerneltest.Fixture, debt.API) {
	t.Helper()
	f := kerneltest.New(t, func(cfg *kernel.Config) { cfg.Reactions, cfg.Invariants = debt.Reactions(), debt.Invariants() })
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	do(t, f, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2, "COP": 1e-9})})
	})
	return f, debt.New(f.Kernel)
}

func do(t *testing.T, f *kerneltest.Fixture, plan func(tx *kernel.Tx) error) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan}); err != nil {
		t.Fatal(err)
	}
}

func save(t *testing.T, f *kerneltest.Fixture, value string) {
	t.Helper()
	do(t, f, func(tx *kernel.Tx) error { return kernel.SetValue(tx, kernel.Values, kernelread.DebtPlanKey, value) })
}

func page(t *testing.T, api debt.API, view debt.View) debt.Page {
	t.Helper()
	got, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func detail(t *testing.T, api debt.API, id string, view debt.View) debt.Detail {
	t.Helper()
	got, err := api.Detail(t.Context(), id, view)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// simulated is a plan worked out the plain way: one debt after the other in the given order.
type simulated struct {
	months   int
	interest int64
	left     []int64
}

// simulate pays in the order given. terms are the months in which all that is left of a debt is due.
func simulate(owed, basisPoints, minimums []int64, extra int64, terms ...int) simulated {
	return simulateFrom(0, make([]int, len(owed)), owed, basisPoints, minimums, extra, terms...)
}

// simulateFrom is simulate for debts whose first payment is some months after the first one of all. Until then they have
// no interest, and their minimum is no part of the money. The extra of the months in spent is paid already. What nobody can
// take is there a month later. Terms count from the first payment.
func simulateFrom(spent int, waits []int, owed, basisPoints, minimums []int64, extra int64, terms ...int) simulated {
	owed = slices.Clone(owed)
	budget, rest := extra, int64(0)
	for _, m := range minimums {
		budget += m
	}
	var out simulated
	for {
		pool, total := budget+rest, int64(0)
		if out.months < spent {
			pool -= extra
		}
		for i := range owed {
			if out.months < waits[i] {
				pool -= minimums[i]
				continue
			}
			interest := (owed[i]*basisPoints[i] + 60000) / 120000
			out.interest += interest
			owed[i] += interest
			pay := min(minimums[i], owed[i])
			if i < len(terms) && terms[i] == out.months-waits[i]+1 {
				pay = owed[i]
			}
			owed[i], pool = owed[i]-pay, pool-pay
		}
		pool = max(0, pool)
		for i := range owed {
			if out.months >= waits[i] {
				pay := min(pool, owed[i])
				owed[i], pool = owed[i]-pay, pool-pay
			}
			total += owed[i]
		}
		rest = pool
		out.months, out.left = out.months+1, append(out.left, total)
		if total == 0 {
			return out
		}
	}
}

func TestThePlanIsWhatItSays(t *testing.T) {
	f, api := household(t, visa(), store())
	save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":7500,"other":1}`)
	got := page(t, api, debt.View{})
	// The first payment on the visa is on July 5, and that on the store card on June 28. The extra of June went with the payment
	// on the visa of June 5.
	waits := []int{1, 0}
	want := simulateFrom(1, waits, []int64{1000_00, 500_00}, []int64{2400, 1200}, []int64{50_00, 25_00}, 75_00)
	alone := simulate([]int64{1000_00}, []int64{2400}, []int64{50_00}, 0)
	other := simulate([]int64{500_00}, []int64{1200}, []int64{25_00}, 0)

	// The visa is gone with its ninth payment, in March, and the store card with its twelfth, in May. April can pay $150.00 of the
	// $269.19 that are left of it then with their interest, and $120.38 are for May.
	if want.months != 12 || alone.months != 26 || other.months != 23 {
		t.Fatalf("the example has changed: %d, %d, %d", want.months, alone.months, other.months)
	}
	done := on(2027, 5, 28)
	if a := got.Answer; a.Case != debt.Pay || a.Count != 2 || a.Others || a.Monthly != usd(150_00) || !a.Done.Equal(done) ||
		a.Next != (debt.Next{AccountID: "visa", Name: "The visa", Amount: usd(125_00), Includes: usd(0), Day: on(2026, 7, 5)}) {
		t.Errorf("answer %+v", a)
	}
	plan := got.Plan
	if plan.Minimums != usd(75_00) || plan.Monthly != usd(150_00) || plan.Interest != usd(25_00) || plan.Edit.Extra != usd(75_00) || plan.Edit.By != debt.ByRate {
		t.Errorf("plan %+v", plan)
	}
	// By themselves the last payment is that of the visa, its 26th after today.
	saves := alone.interest + other.interest - want.interest
	handed := simulateFrom(1, waits, []int64{1000_00, 500_00}, []int64{2400, 1200}, []int64{50_00, 25_00}, 0)
	chosen := debt.Stop{Extra: usd(75_00), Effect: debt.Sooner, Done: done, By: debt.Span{Years: 1, Months: 3}, Saves: usd(saves),
		Sooner: debt.Span{Years: 1, Months: 2}, Less: usd(handed.interest - want.interest)}
	road := plan.Chosen.Road
	if !reflect.DeepEqual(road, plan.Stops[plan.At].Road) {
		t.Errorf("two roads for one plan: %+v and %+v", road, plan.Stops[plan.At].Road)
	}
	plan.Chosen.Road, plan.Stops[plan.At].Road = debt.Road{}, debt.Road{}
	if len(road.Days) != 13 || !road.Days[0].Equal(on(2026, 6, 20)) || !road.Days[12].Equal(done) || len(road.Debts) != 2 ||
		road.Debts[0].AccountID != "visa" || !road.Debts[0].Done.Equal(on(2027, 3, 5)) || !road.Debts[1].Done.Equal(done) || road.Debts[1].Name != "The store" {
		t.Errorf("road %+v", road)
	} else {
		// June has $5.00 of interest and $25.00 paid on the store card, July $20.00 and $125.00 on the visa.
		if v, s := road.Debts[0].Left, road.Debts[1].Left; road.Left[0] != usd(1500_00) || v[0] != usd(1000_00) || v[1] != usd(1000_00) || v[2] != usd(895_00) || s[0] != usd(500_00) || s[1] != usd(480_00) {
			t.Errorf("the first month leaves %v and %v", v[1], s[1])
		}
		for i, left := range want.left {
			if sum, err := road.Debts[0].Left[i+1].Add(road.Debts[1].Left[i+1]); err != nil || sum != usd(left) || road.Left[i+1] != sum {
				t.Errorf("month %d: the debts add up to %v, want %d", i+1, sum, left)
			}
		}
	}
	if !reflect.DeepEqual(plan.Chosen, chosen) || !reflect.DeepEqual(plan.Stops[plan.At], chosen) {
		t.Errorf("chosen %+v, at %d of %+v", plan.Chosen, plan.At, plan.Stops)
	}
	// The smallest debt first is compared with the same money, so without an extra in June.
	small := simulateFrom(1, []int{0, 1}, []int64{500_00, 1000_00}, []int64{1200, 2400}, []int64{25_00, 50_00}, 75_00)
	if o := plan.Orders; len(o) != 2 || o[0].By != debt.ByRate || !o[0].Chosen || o[0].Interest != usd(want.interest) || !o[0].Done.Equal(done) ||
		o[1].By != debt.ByBalance || o[1].Chosen || o[1].Interest != usd(small.interest) || small.interest <= want.interest {
		t.Errorf("orders %+v", o)
	}
	if ahead := got.Trend.Ahead; len(ahead) != want.months || !ahead[11].Day.Equal(done) {
		t.Errorf("ahead %+v", ahead)
	} else {
		for i, point := range ahead {
			if point.Amount != usd(want.left[i]) {
				t.Errorf("month %d leaves %v, want %d", i+1, point.Amount, want.left[i])
			}
		}
	}
	if minimum := got.Trend.Minimum; len(minimum) != alone.months+1 || !minimum[26].Amount.IsZero() || !minimum[26].Day.Equal(on(2028, 8, 5)) {
		t.Errorf("minimum %+v", minimum)
	}
	rows := got.Planned.Rows
	if len(rows) != 2 || rows[0].AccountID != "visa" || rows[1].AccountID != "store" || *rows[1].Owed != usd(500_00) ||
		rows[1].Next.Amount != usd(25_00) || !rows[1].Next.Day.Equal(on(2026, 6, 28)) || !rows[1].Done.Equal(done) ||
		got.Planned.Total.Amount != usd(1500_00) || !got.CanEdit || got.Trying || !got.Today.Equal(on(2026, 6, 20)) {
		t.Errorf("planned %+v", got.Planned)
	}
}

// The household of a real report: with $1,640 kept up every month the debts end, because the loans end
// and leave their payments to the card. With minimums alone the card grows for ever.
func TestKeepingUpTheTotalIsNotTheMinimumsAlone(t *testing.T) {
	loans := []domain.Account{owes("car", 14_000_00, 6, 420_00, 5), owes("student", 9_000_00, 5, 250_00, 5), owes("home", 40_000_00, 7, 750_00, 5)}
	f, api := household(t, append(loans, owes("card", 12_233_40, 24.99, 220_00, 5))...)
	save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":0}`)
	got := page(t, api, debt.View{})
	want := simulate([]int64{12_233_40, 40_000_00, 14_000_00, 9_000_00}, []int64{2499, 700, 600, 500}, []int64{220_00, 750_00, 420_00, 250_00}, 0)
	a := got.Answer
	if a.Case != debt.Minimums || a.Monthly != usd(1_640_00) || a.Count != 4 || !a.Done.Equal(on(2026, 7, 5).AddDate(0, want.months-1, 0)) {
		t.Errorf("keeping up the total takes %d months, answer %+v", want.months, a)
	}
	if a.MinimumsOnly != (debt.End{}) {
		t.Errorf("minimums only: %+v", a.MinimumsOnly)
	}
	if c := got.Concerns; len(c) != 1 || c[0].Kind != debt.Grows || c[0].Interest != usd(254_76) || c[0].Minimum != usd(220_00) {
		t.Errorf("concerns %+v", c)
	}
	if got.Plan.Chosen.Effect != debt.Ends {
		t.Errorf("chosen %+v", got.Plan.Chosen)
	}
	// What an extra of $100.00 saves is told apart from what handing on does.
	more := simulate([]int64{12_233_40, 40_000_00, 14_000_00, 9_000_00}, []int64{2499, 700, 600, 500}, []int64{220_00, 750_00, 420_00, 250_00}, 100_00)
	at := slices.IndexFunc(got.Plan.Stops, func(s debt.Stop) bool { return s.Extra == usd(100_00) })
	if stop := got.Plan.Stops[at]; stop.Effect != debt.Ends || stop.Rescues || stop.Less != usd(want.interest-more.interest) ||
		stop.Sooner.Years*12+stop.Sooner.Months != want.months-more.months || !stop.Saves.IsZero() {
		t.Errorf("$100.00 more: %+v", stop)
	}
	// A minimum above the interest ends both ways, the one that hands on sooner.
	_, api = household(t, append(loans, owes("card", 12_233_40, 24.99, 270_00, 5))...)
	if a := page(t, api, debt.View{}).Answer; a.Case != debt.Minimums || !a.MinimumsOnly.Ends || !a.MinimumsOnly.Done.After(a.Done) {
		t.Errorf("answer %+v", a)
	}
}

func TestTryingAPlan(t *testing.T) {
	f, api := household(t, visa(), store())
	save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":7500}`)
	before := f.Store.Dump()
	got := page(t, api, debt.View{Extra: "51.67", By: debt.ByBalance})
	if !got.Trying || got.Plan.Edit.Extra != usd(51_67) || got.Plan.Edit.By != debt.ByBalance || got.Planned.Rows[0].AccountID != "store" ||
		got.Planned.Rows[0].Next.Amount != usd(76_67) || got.Answer.Next.AccountID != "visa" || got.Answer.Monthly != usd(150_00) {
		t.Errorf("%+v\n%+v", got, got.Plan)
	}
	if stops := got.Plan.Stops; stops[got.Plan.At].Extra.Amount > 51_67 || got.Plan.At+1 < len(stops) && stops[got.Plan.At+1].Extra.Amount <= 51_67 {
		t.Errorf("at %d of %+v", got.Plan.At, stops)
	}
	for _, unclear := range []debt.View{{Extra: "-5"}, {Extra: "1.234"}, {Extra: "lots", By: "colour"}, {Extra: "90000000000000000"}, {Extra: "75.00", By: debt.ByRate}} {
		if got := page(t, api, unclear); got.Trying || got.Plan.Edit.Extra != usd(75_00) {
			t.Errorf("%+v: trying %v with %v", unclear, got.Trying, got.Plan.Edit.Extra)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("trying changed something")
	}
}

func TestAnswers(t *testing.T) {
	noRate := with(visa(), func(a *domain.Account) { a.InterestRateAPR = nil })
	noMinimum := with(store(), func(a *domain.Account) { a.MinPayment = money.Money{} })
	mortgage := with(owes("house", 200000_00, 6, 1500_00, 1), func(a *domain.Account) { a.Type = domain.TypeMortgage })
	out := with(visa(), func(a *domain.Account) { a.IncludeInPayoff = ptr(false) })
	hidden := with(store(), func(a *domain.Account) { a.ExcludeFromNetWorth = true })
	foreign := with(visa(), func(a *domain.Account) {
		a.Currency, a.OpeningBalance, a.MinPayment = "JPY", money.New(-90000, "JPY"), money.New(5000, "JPY")
	})
	for name, tc := range map[string]struct {
		accounts []domain.Account
		saved    string
		want     debt.Answer
	}{
		"nothing at all":     {want: debt.Answer{Case: debt.Nothing}},
		"an overpaid card":   {accounts: []domain.Account{overpaid("visa")}, want: debt.Answer{Case: debt.Nothing}},
		"no rate":            {accounts: []domain.Account{noRate, mortgage}, want: debt.Answer{Case: debt.NeedsRate, Debt: "The visa", Others: true}},
		"no minimum":         {accounts: []domain.Account{noMinimum}, want: debt.Answer{Case: debt.NeedsMinimum, Debt: "The store", Others: true}},
		"several":            {accounts: []domain.Account{noMinimum, noRate}, want: debt.Answer{Case: debt.NeedsDetails, Others: true}},
		"no exchange rate":   {accounts: []domain.Account{foreign}, want: debt.Answer{Case: debt.NeedsDetails, Others: true}},
		"outside by choice":  {accounts: []domain.Account{out, mortgage, hidden}, want: debt.Answer{Case: debt.NonePlanned, Others: true, Owed: kernel.Total{Amount: usd(201000_00)}}},
		"minimums":           {accounts: []domain.Account{visa(), store()}, want: debt.Answer{Case: debt.Minimums, Monthly: usd(75_00), Count: 2, Done: on(2028, 7, 5), MinimumsOnly: debt.End{Ends: true, Done: on(2028, 8, 5)}}},
		"one":                {accounts: []domain.Account{store(), mortgage}, want: debt.Answer{Case: debt.One, Monthly: usd(25_00), Count: 1, Others: true, Done: on(2028, 4, 28), MinimumsOnly: debt.End{Ends: true, Done: on(2028, 4, 28)}, Next: debt.Next{AccountID: "store", Name: "The store", Amount: usd(25_00), Includes: usd(0), Day: on(2026, 6, 28)}}},
		"a payment clears":   {accounts: []domain.Account{visa(), store()}, saved: `{"defaultStrategy":"snowball","defaultExtraMinor":50000}`, want: debt.Answer{Case: debt.PayOff, Monthly: usd(575_00), Count: 2, Done: on(2026, 8, 5), MinimumsOnly: debt.End{Ends: true, Done: on(2028, 8, 5)}, Next: debt.Next{AccountID: "store", Name: "The store", Amount: usd(505_00), Includes: usd(0), Day: on(2026, 6, 28)}}},
		"one that never end": {accounts: []domain.Account{owes("visa", 1000_00, 24, 20_00, 5)}, want: debt.Answer{Case: debt.Never, Debt: "The visa", Monthly: usd(20_00), Needed: usd(20_00), Count: 1}},
		"two that never end": {accounts: []domain.Account{owes("a", 1000_00, 24, 10_00, 5), owes("b", 1000_00, 12, 5_00, 0)}, saved: `{"defaultExtraMinor":500}`, want: debt.Answer{Case: debt.Never, Monthly: usd(20_00), Needed: usd(26_19), Count: 2}},
	} {
		// In "a payment clears" June has $525.00 for the $505.00 of the store card. July pays 575 + 20 of the $1,020.00 of the
		// visa, and August the $433.50 that are left of it.
		t.Run(name, func(t *testing.T) {
			f, api := household(t, tc.accounts...)
			refund(t, f, tc.accounts)
			if tc.saved != "" {
				save(t, f, tc.saved)
			}
			got := page(t, api, debt.View{})
			if !reflect.DeepEqual(got.Answer, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got.Answer, tc.want)
			}
			if (got.Plan == nil) != (tc.want.Count == 0) {
				t.Errorf("plan %+v", got.Plan)
			}
		})
	}
}

func TestADamagedBalanceIsSaid(t *testing.T) {
	f, api := household(t, visa(), store())
	f.Broken("a sum that is larger than any number", integrity.CheckBalance)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "x", AccountID: "visa", Date: on(2026, 5, 1), Amount: usd(-math.MaxInt64)})
	got := page(t, api, debt.View{})
	if got.Answer.Case != debt.Unknown || got.Answer.Debt != "The visa" || len(got.Outside.Rows) != 1 || got.Outside.Rows[0].Reason != debt.Damaged || got.Outside.Rows[0].Owed != nil {
		t.Errorf("%+v, outside %+v", got.Answer, got.Outside)
	}
}

func TestOutsideAndConcerns(t *testing.T) {
	checking := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(-40_00)}
	yen := with(owes("yen", 1, 5, 1, 3), func(a *domain.Account) {
		a.Currency, a.OpeningBalance, a.MinPayment = "JPY", money.New(-90000, "JPY"), money.New(5000, "JPY")
	})
	bare := with(owes("bare", 300_00, 0, 0, 0), func(a *domain.Account) { a.InterestRateAPR = nil })
	least := owes("least", 700_00, 5, 0, 0)
	hidden := with(owes("hidden", 900_00, 5, 10_00, 4), func(a *domain.Account) { a.ExcludeFromNetWorth = true })
	grows := owes("grows", 1000_00, 24, 20_00, 5)
	_, api := household(t, checking, yen, bare, least, hidden, grows)
	got := page(t, api, debt.View{Extra: "100"})
	want := []debt.Concern{
		{Kind: debt.Grows, AccountID: "grows", Debt: "The grows", Minimum: usd(20_00), Interest: usd(20_00)},
		{Kind: debt.NoRate, AccountID: "bare", Debt: "The bare"},
		{Kind: debt.NoMinimum, AccountID: "least", Debt: "The least"},
	}
	if !reflect.DeepEqual(got.Concerns, want) {
		t.Errorf("concerns %+v", got.Concerns)
	}
	var reasons []string
	for _, row := range got.Outside.Rows {
		reasons = append(reasons, row.AccountID+" "+string(row.Reason)+" "+row.Currency)
		if !row.Done.IsZero() || row.Next != (debt.Next{}) {
			t.Errorf("%s has a payment: %+v", row.AccountID, row)
		}
	}
	if want := []string{"hidden leftOut ", "least minimum ", "bare both ", "checking overdrawn ", "yen exchange JPY"}; !slices.Equal(reasons, want) {
		t.Errorf("outside %q", reasons)
	}
	if total := got.Outside.Total; total.Amount != usd(1040_00) || !slices.Equal(total.Missing, []string{"JPY"}) {
		t.Errorf("total %+v", total)
	}
	if d := detail(t, api, "yen", debt.View{}); d.State != debt.OutOfPlan || len(d.Concerns) != 1 || d.Concerns[0].Kind != debt.NoExchange || d.Concerns[0].Currency != "JPY" {
		t.Errorf("yen %+v", d)
	}
	if d := detail(t, api, "checking", debt.View{}); d.State != debt.OutOfPlan || d.CanPlan || d.Gone || *d.Owed != usd(40_00) {
		t.Errorf("checking %+v", d)
	}
}

func TestWhatWasPaidAlreadyCounts(t *testing.T) {
	f, api := household(t, visa(), store())
	checking := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5000_00)}
	kerneltest.Seed(t, f, kernel.Accounts, checking)
	pay := func(id, to string, amount int64) {
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: id + "-out", AccountID: "checking", Date: on(2026, 6, 18), Amount: usd(-amount), TransferAccountID: to, TransferGroupID: id},
			domain.Transaction{ID: id, AccountID: to, Date: on(2026, 6, 18), Amount: usd(amount), TransferAccountID: "checking", TransferGroupID: id})
	}
	pay("a", "visa", 30_00)
	pay("b", "store", 25_00)
	got := page(t, api, debt.View{})
	if rows := got.Planned.Rows; rows[0].Next.Amount != usd(20_00) || !rows[0].Next.Day.Equal(on(2026, 7, 5)) ||
		rows[1].Next.Amount != usd(25_00) || !rows[1].Next.Day.Equal(on(2026, 7, 28)) {
		t.Errorf("next payments %+v", rows)
	}
	if got.Answer.Case != debt.Minimums {
		t.Errorf("answer %+v", got.Answer)
	}
	// With $30 more that is what is left to pay on the visa, on top of the rest of its minimum.
	save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":3000}`)
	if got := page(t, api, debt.View{}); got.Answer.Case != debt.Pay || got.Answer.Next.Amount != usd(50_00) {
		t.Errorf("answer %+v", got.Answer)
	}
	// June 28 is paid, so the store charges two months until July 28: $5.00 on the $500.00 of June, and $4.80 on the $480.00 after it.
	if d := detail(t, api, "store", debt.View{}); d.NextInterest != usd(9_80) || !d.HasBill {
		t.Errorf("store %+v", d)
	}
}

// Two cards whose April payments were already made early on April 5 must report one month of interest
// against one month's payment in Plan.Interest (not two months, which exceeded the $235 monthly total).
func TestEarlyPaidCardsPlanInterestIsOneMonth(t *testing.T) {
	c1 := domain.Account{
		ID: "c1", Name: "Card 1", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: usd(-4_850_00), InterestRateAPR: ptr(26.99), MinPayment: usd(145_00),
		DueDayOfMonth: 10, StatementDay: 15, BalanceAsOf: on(2026, 4, 1),
	}
	c2 := domain.Account{
		ID: "c2", Name: "Card 2", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: usd(-3_040_00), InterestRateAPR: ptr(22.5), MinPayment: usd(90_00),
		DueDayOfMonth: 20, StatementDay: 25, BalanceAsOf: on(2026, 4, 1),
	}
	checking := domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
		OpeningBalance: usd(5_000_00), BalanceAsOf: on(2026, 4, 1),
	}
	f, api := household(t, c1, c2, checking)
	f.Clock.Set(time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "p1-out", AccountID: "chk", Date: on(2026, 4, 5), Amount: usd(-145_00), TransferAccountID: "c1", TransferGroupID: "p1"},
		domain.Transaction{ID: "p1", AccountID: "c1", Date: on(2026, 4, 5), Amount: usd(145_00), TransferAccountID: "chk", TransferGroupID: "p1"},
		domain.Transaction{ID: "p2-out", AccountID: "chk", Date: on(2026, 4, 5), Amount: usd(-90_00), TransferAccountID: "c2", TransferGroupID: "p2"},
		domain.Transaction{ID: "p2", AccountID: "c2", Date: on(2026, 4, 5), Amount: usd(90_00), TransferAccountID: "chk", TransferGroupID: "p2"},
	)
	got := page(t, api, debt.View{})
	// $4,705 at 26.99% = $105.82; $2,950 at 22.5% = $55.31 -> $161.13 of the next $235.00 (not ~$332).
	if got.Plan.Monthly != usd(235_00) || got.Plan.Interest != usd(105_82+55_31) {
		t.Errorf("Plan.Interest = %v of %v, want $161.13 of $235.00", got.Plan.Interest, got.Plan.Monthly)
	}
}

func TestDetail(t *testing.T) {
	loan := domain.Account{ID: "car", Name: "Car", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "EUR",
		OpeningBalance: money.New(-1000_00, "EUR"), InterestRateAPR: ptr(12.0), MinPayment: money.New(120_00, "EUR"),
		PaymentIncludes: ptr(money.New(20_00, "EUR")), DueDayOfMonth: 31}
	cleared := with(owes("clear", 0, 5, 0, 1), func(a *domain.Account) { a.ExcludeFromNetWorth = true })
	saving := domain.Account{ID: "saving", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: usd(5)}
	f, api := household(t, loan, visa(), overpaid("over"), cleared, saving, with(store(), func(a *domain.Account) { a.Archived = true }))
	refund(t, f, []domain.Account{overpaid("over")})
	d := detail(t, api, "car", debt.View{Extra: "100"})
	// €1,000 at 1% a month with €100: the visa costs more, so all of the extra goes there until it is gone.
	if d.State != debt.InPlan || !d.IsLoan || d.IsCard || !d.CanPlan || !d.CanEdit || !d.HasBill || *d.Minimum != money.New(100_00, "EUR") ||
		d.NextInterest != money.New(10_00, "EUR") || d.Next.Amount != money.New(100_00, "EUR") || !d.Next.Day.Equal(on(2026, 6, 30)) {
		t.Errorf("%+v", d)
	}
	// By itself: ten payments of €100 leave €58.03, so there are eleven, from June 30 on.
	if !d.Own.Equal(on(2027, 4, 30)) {
		t.Errorf("own end %v", d.Own)
	}
	paid, interest, left, last := int64(0), int64(0), int64(1000_00), time.Time{}
	for _, year := range d.Years {
		sum := debt.Year{Year: year.Year, Paid: money.Zero("EUR"), Interest: money.Zero("EUR")}
		for _, month := range year.Months {
			if left += month.Interest.Amount - month.Paid.Amount; left != month.Left.Amount || !month.Day.After(last) || month.Day.Year() != year.Year {
				t.Errorf("%+v does not follow", month)
			}
			last = month.Day
			sum.Paid.Amount += month.Paid.Amount
			sum.Interest.Amount += month.Interest.Amount
			sum.Left = month.Left
		}
		if sum.Paid != year.Paid || sum.Interest != year.Interest || sum.Left != year.Left {
			t.Errorf("%d: %+v, want %+v", year.Year, year, sum)
		}
		paid, interest = paid+year.Paid.Amount, interest+year.Interest.Amount
	}
	if left != 0 || paid != 1000_00+interest || d.Interest.Amount != interest || !last.Equal(d.Done) || len(d.Years) != 2 {
		t.Errorf("left %d, paid %d, interest %d, done %v; %+v", left, paid, interest, last, d)
	}
	if d := detail(t, api, "over", debt.View{}); d.State != debt.InFavor || d.Favor != usd(20_00) || !d.Owed.IsZero() || d.Reason != "" || !d.CanPlan {
		t.Errorf("overpaid %+v", d)
	}
	if d := detail(t, api, "clear", debt.View{}); d.State != debt.PaidOff || d.CanPlan || d.Minimum != nil || !d.IsCard {
		t.Errorf("cleared %+v", d)
	}
	for _, id := range []string{"saving", "store", "nobody", ""} {
		if d := detail(t, api, id, debt.View{}); !d.Gone {
			t.Errorf("%q: %+v", id, d)
		}
	}
	do(t, f, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Accounts, owes("visa", 1000_00, 2400, 10_00, 5))
	})
	if d := detail(t, api, "visa", debt.View{}); d.State != debt.Endless || d.Next.Amount != usd(10_00) || d.NextInterest != usd(10_00) || !d.Done.IsZero() || len(d.Years) != 0 {
		t.Errorf("endless %+v", d)
	}
}

func TestTheTrendStartsWithTheRecords(t *testing.T) {
	f, api := household(t, visa(), store())
	if got := page(t, api, debt.View{}).Trend; len(got.Past) != 1 || got.Past[0].Amount != usd(1500_00) || got.Way != debt.Equal || !got.Since.IsZero() {
		t.Errorf("without records %+v", got)
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "a", AccountID: "visa", Date: on(2026, 3, 10), Amount: usd(-100_00), Desc: "Shoes"},
		domain.Transaction{ID: "b", AccountID: "store", Date: on(2026, 5, 2), Amount: usd(150_00), Desc: "Refund"},
		domain.Transaction{ID: "later", AccountID: "store", Date: on(2026, 6, 25), Amount: usd(-70_00), Desc: "Lamp"})
	got := page(t, api, debt.View{}).Trend
	want := []debt.DayAmount{{Day: on(2026, 3, 31), Amount: usd(1600_00)}, {Day: on(2026, 4, 30), Amount: usd(1600_00)},
		{Day: on(2026, 5, 31), Amount: usd(1450_00)}, {Day: on(2026, 6, 20), Amount: usd(1450_00)}}
	if !reflect.DeepEqual(got.Past, want) || got.Way != debt.Less || got.Amount != usd(150_00) || !got.Since.Equal(on(2026, 3, 31)) {
		t.Errorf("%+v", got)
	}
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "c", AccountID: "visa", Date: on(2026, 6, 1), Amount: usd(-300_00), Desc: "Sofa"})
	if got := page(t, api, debt.View{}).Trend; got.Way != debt.More || got.Amount != usd(150_00) {
		t.Errorf("more %+v", got)
	}
}

func TestALongPlanShowsSixtyPoints(t *testing.T) {
	_, api := household(t, owes("long", 100000_00, 5, 600_00, 1))
	want := simulate([]int64{100000_00}, []int64{500}, []int64{600_00}, 0)
	got := page(t, api, debt.View{})
	ahead := got.Trend.Ahead
	if len(ahead) > 60 || len(ahead) < 40 || !ahead[len(ahead)-1].Amount.IsZero() || !ahead[len(ahead)-1].Day.Equal(got.Answer.Done) {
		t.Fatalf("%d points of %d months, %+v", len(ahead), want.months, ahead[len(ahead)-1])
	}
	if road := got.Plan.Chosen.Road; len(road.Days) > 60 || len(road.Days) < 40 || len(road.Debts[0].Left) != len(road.Days) || !road.Debts[0].Left[len(road.Days)-1].IsZero() {
		t.Errorf("road %+v", road)
	}
	for i := 1; i < len(ahead); i++ {
		if !ahead[i].Day.After(ahead[i-1].Day) || ahead[i].Amount.Amount >= ahead[i-1].Amount.Amount {
			t.Errorf("point %d: %+v after %+v", i, ahead[i], ahead[i-1])
		}
	}
	if len(got.Plan.Orders) != 0 || got.Plan.Chosen.Effect != debt.Same {
		t.Errorf("%+v", got.Plan)
	}
}

func TestTheExtraCanEndAPlan(t *testing.T) {
	_, api := household(t, owes("visa", 1000_00, 24, 20_00, 5), store())
	got := page(t, api, debt.View{Extra: "1"})
	if len(got.Trend.Minimum) != 0 || got.Plan.Chosen.Effect != debt.Ends || !got.Plan.Chosen.Saves.IsZero() {
		t.Errorf("%+v", got.Plan.Chosen)
	}
	if got := page(t, api, debt.View{}); got.Plan.Stops[0].Extra.Amount != 0 || got.Plan.Stops[0].Effect != debt.Ends {
		t.Errorf("handing on the minimum of the store card does it too: %+v", got.Plan.Stops[0])
	}
	_, api = household(t, owes("a", 1000_00, 24, 10_00, 5), owes("b", 1000_00, 12, 5_00, 0))
	got = page(t, api, debt.View{})
	// Plan.Interest is how much of the next $15.00 payment is interest ($10.00 + $5.00), matching
	// Detail.NextInterest, not the $30.00 raw monthly interest that exceeds the payments.
	if got.Plan.Chosen.Effect != debt.Still || !got.Plan.Chosen.Done.IsZero() || len(got.Trend.Ahead) != 0 || got.Plan.Orders[0].Ends || got.Plan.Interest != usd(15_00) ||
		got.Planned.Rows[0].Next.Amount != usd(10_00) || !got.Planned.Rows[1].Next.Day.IsZero() || !got.Planned.Rows[1].Done.IsZero() {
		t.Errorf("%+v", got)
	}
}

// Of a plan that never ends the road shows ten years: what is gone, and what grows.
func TestTheRoadOfAPlanThatNeverEnds(t *testing.T) {
	_, api := household(t, owes("big", 10000_00, 24, 20_00, 5), owes("small", 100_00, 0, 50_00, 7))
	got := page(t, api, debt.View{})
	road := got.Plan.Stops[0].Road
	if len(road.Debts) != 2 || road.Debts[0].AccountID != "small" || !road.Debts[0].Done.Equal(on(2026, 8, 7)) || !road.Debts[1].Done.IsZero() ||
		!road.Days[len(road.Days)-1].Equal(on(2036, 6, 5)) || !slices.ContainsFunc(road.Days, on(2026, 8, 7).Equal) {
		t.Fatalf("road %+v", road)
	}
	for i := 1; i < len(road.Days); i++ {
		if !road.Days[i].After(road.Days[i-1]) || road.Debts[1].Left[i].Amount <= road.Debts[1].Left[i-1].Amount {
			t.Errorf("point %d: %v, %v", i, road.Days[i], road.Debts[1].Left[i])
		}
	}
	if last := got.Plan.Stops[len(got.Plan.Stops)-1]; last.Rescues || last.Effect != debt.Still {
		t.Errorf("at most half of the minimums, and still never: %+v", last)
	}
	if chosen := page(t, api, debt.View{Extra: "400"}).Plan.Chosen; !chosen.Rescues || chosen.Sooner != (debt.Span{}) || !chosen.Less.IsZero() {
		t.Errorf("$400.00 more: %+v", chosen)
	}
	// It grows beyond any amount long before ten years are over.
	_, api = household(t, owes("wild", 9_000_000_000_000_000, 900, 1_00, 5))
	if road := page(t, api, debt.View{}).Plan.Chosen.Road; len(road.Days) < 3 || len(road.Days) > 100 {
		t.Errorf("%d days", len(road.Days))
	}
}

func TestFrame(t *testing.T) {
	loan := with(owes("loan", 3000_00, 3, 90_00, 9), func(a *domain.Account) { a.Type = domain.TypeLoan })
	f, api := household(t, visa(), store(), loan)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m", Name: "Sam"})
	save(t, f, `{"defaultStrategy":"snowball"}`)
	got, err := api.Frame(t.Context())
	want := debt.Frame{CanEdit: true, HasDebts: true, HasLoans: true, HasCards: true, Currency: "USD", Members: []debt.Member{{ID: "m", Name: "Sam"}},
		Planned: []debt.Planned{{AccountID: "store", Name: "The store", Card: true}, {AccountID: "visa", Name: "The visa", Card: true}, {AccountID: "loan", Name: "The loan"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	_, api = household(t)
	if got, err := api.Frame(t.Context()); err != nil || got.HasDebts || got.HasCards || got.HasLoans {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestSetPlan(t *testing.T) {
	f, api := household(t, visa(), store())
	save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":7500,"other":1}`)
	before := f.Store.Dump()
	edit := page(t, api, debt.View{Extra: "100", By: debt.ByBalance}).Plan.Edit
	outdated := edit
	receipt, err := api.SetPlan(t.Context(), edit)
	if err != nil || !receipt.Changed() {
		t.Fatal(receipt, err)
	}
	got := page(t, api, debt.View{})
	if got.Trying || got.Plan.Edit.Extra != usd(100_00) || got.Plan.Edit.By != debt.ByBalance {
		t.Errorf("%+v", got.Plan.Edit)
	}
	if raw := value(t, f); raw != `{"defaultExtraMinor":10000,"defaultStrategy":"snowball","extraCurrency":"USD","other":1}` {
		t.Errorf("saved %s", raw)
	}
	after := f.Store.Dump()
	if again, err := api.SetPlan(t.Context(), edit); err != nil || again.Changed() || !reflect.DeepEqual(after, f.Store.Dump()) {
		t.Errorf("the same again: %+v, %v", again, err)
	}
	outdated.Extra = usd(1_00)
	if _, err := api.SetPlan(t.Context(), outdated); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("outdated: %v", err)
	}
	for _, extra := range []money.Money{usd(-1), money.New(5, "EUR"), usd(1e16)} {
		bad := got.Plan.Edit
		bad.Extra = extra
		if _, err := api.SetPlan(t.Context(), bad); code(err) != debt.ProblemExtra {
			t.Errorf("%v: %v", extra, err)
		}
	}
	if !reflect.DeepEqual(after, f.Store.Dump()) {
		t.Error("a refused plan changed something")
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo: %v", err)
	}
	safe(t, f, func(ctx context.Context) error { _, err := api.SetPlan(ctx, edit); return err })
}

func TestAnExtraFollowsTheBaseCurrency(t *testing.T) {
	f, api := household(t, visa(), store())
	save(t, f, `{"defaultExtraMinor":5000,"extraCurrency":"EUR"}`)
	if got := page(t, api, debt.View{}).Plan.Edit.Extra; got != usd(100_00) {
		t.Errorf("€50 is %v", got)
	}
	save(t, f, `{"defaultExtraMinor":5000,"extraCurrency":"JPY"}`)
	if got := page(t, api, debt.View{}).Plan.Edit.Extra; got != usd(0) {
		t.Errorf("without an exchange rate: %v", got)
	}
}

func TestSetInPlan(t *testing.T) {
	mortgage := with(owes("house", 200000_00, 6, 1500_00, 1), func(a *domain.Account) { a.Type = domain.TypeMortgage })
	hidden := with(owes("hidden", 900_00, 5, 10_00, 4), func(a *domain.Account) { a.ExcludeFromNetWorth = true })
	saving := domain.Account{ID: "saving", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: usd(-5)}
	f, api := household(t, visa(), mortgage, hidden, saving, with(store(), func(a *domain.Account) { a.Archived = true }))
	before := f.Store.Dump()
	receipt, err := api.SetInPlan(t.Context(), "house", true)
	if err != nil || !receipt.Changed() || detail(t, api, "house", debt.View{}).State != debt.InPlan {
		t.Fatal(receipt, err)
	}
	after := f.Store.Dump()
	if again, err := api.SetInPlan(t.Context(), "house", true); err != nil || again.Changed() || !reflect.DeepEqual(after, f.Store.Dump()) {
		t.Errorf("the same again: %+v, %v", again, err)
	}
	for id, want := range map[string]string{"saving": debt.ProblemNotDebt, "store": debt.ProblemNotDebt, "hidden": debt.ProblemLeftOut} {
		if _, err := api.SetInPlan(t.Context(), id, true); code(err) != want {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := api.SetInPlan(t.Context(), "nobody", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo: %v", err)
	}
	safe(t, f, func(ctx context.Context) error { _, err := api.SetInPlan(ctx, "visa", false); return err })
	if _, err := api.SetInPlan(t.Context(), "visa", false); err != nil || detail(t, api, "visa", debt.View{}).Reason != debt.Chosen {
		t.Errorf("take out: %v", err)
	}
}

func TestCombine(t *testing.T) {
	f, api := household(t, visa(), store(), owes("other", 2000_00, 18, 60_00, 10))
	save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":2000}`)
	offer := debt.Offer{AccountIDs: []string{"store", "visa", "gone"}, Rate: percent(t, 6), Count: ptr(12), Fee: ptr(usd(30_00))}
	got, err := api.Combine(t.Context(), offer)
	if err != nil {
		t.Fatal(err)
	}
	// $1,530 at 0.5% a month in twelve payments is $131.68 a month by the usual formula: 1530 × 0.005 /
	// (1 − 1.005⁻¹²) = 131.681. With $60 that is more than the $155 of the saved plan.
	saved := simulateFrom(1, []int{1, 1, 0}, []int64{1000_00, 2000_00, 500_00}, []int64{2400, 1800, 1200}, []int64{50_00, 60_00, 25_00}, 20_00)
	next := simulate([]int64{2000_00, 1530_00}, []int64{1800, 600}, []int64{60_00, 131_68}, 0, 0, 12)
	cost := next.interest + 30_00 - saved.interest
	want := debt.Combined{Ready: true, Names: []string{"The visa", "The store"}, Cost: debt.Less, Difference: usd(-cost), Borrowed: usd(1530_00),
		Payment: usd(131_68), Now: usd(75_00), Above: usd(36_68), Time: debt.Less, Ends: true, SavedEnds: true}
	want.Done, want.By = got.Done, got.By
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	// The loan starts on July 20 and the other card on July 10.
	if lastOther := on(2026, time.Month(6+next.months), 10); got.Done.Before(lastOther) || got.Done.After(lastOther.AddDate(0, 0, 10)) {
		t.Errorf("done %v after %d months", got.Done, next.months)
	}
	if months := saved.months - next.months; got.By.Years*12+got.By.Months < months-1 || got.By.Years*12+got.By.Months > months+1 {
		t.Errorf("by %+v, want about %d months", got.By, months)
	}
	for name, part := range map[string]debt.Offer{
		"one debt": {AccountIDs: []string{"visa"}, Rate: offer.Rate, Count: offer.Count},
		"no rate":  {AccountIDs: offer.AccountIDs, Count: offer.Count},
		"no count": {AccountIDs: offer.AccountIDs, Rate: offer.Rate},
	} {
		if got, err := api.Combine(t.Context(), part); err != nil || !reflect.DeepEqual(got, debt.Combined{}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for want, bad := range map[string]debt.Offer{
		debt.ProblemRate:  {Rate: percent(t, 1000.01)},
		debt.ProblemCount: {Count: ptr(601)},
		debt.ProblemFee:   {Fee: ptr(usd(-1))},
	} {
		if _, err := api.Combine(t.Context(), bad); code(err) != want {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestADearerLoanCostsMore(t *testing.T) {
	f, api := household(t, visa(), store())
	save(t, f, `{"defaultExtraMinor":7500}`)
	got, err := api.Combine(t.Context(), debt.Offer{AccountIDs: []string{"store", "visa"}, Rate: percent(t, 36), Count: ptr(60)})
	if err != nil || got.Cost != debt.More || !got.Difference.IsPositive() || !got.Above.IsZero() || got.Time == debt.Less {
		t.Errorf("%+v, %v", got, err)
	}
	same, err := api.Combine(t.Context(), debt.Offer{AccountIDs: []string{"store", "visa"}, Rate: percent(t, 0), Count: ptr(1)})
	if err != nil || same.Payment != usd(1500_00) || same.Above != usd(1350_00) || !same.Done.Equal(on(2026, 7, 20)) {
		t.Errorf("%+v, %v", same, err)
	}
}

// The payment day was yesterday, so both ways begin next month.
func TestALoanThatChangesNothing(t *testing.T) {
	_, api := household(t, owes("a", 100_00, 0, 10_00, 19), owes("b", 100_00, 0, 10_00, 19))
	got, err := api.Combine(t.Context(), debt.Offer{AccountIDs: []string{"a", "b"}, Rate: percent(t, 0), Count: ptr(10)})
	if err != nil || got.Cost != debt.Equal || got.Time != debt.Equal || !got.Difference.IsZero() || !got.Ends || !got.SavedEnds || got.By != (debt.Span{}) {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestALoanForAPlanThatNeverEnds(t *testing.T) {
	_, api := household(t, owes("a", 1000_00, 24, 10_00, 5), owes("b", 1000_00, 12, 5_00, 0))
	got, err := api.Combine(t.Context(), debt.Offer{AccountIDs: []string{"a", "b"}, Rate: percent(t, 0), Count: ptr(20)})
	if err != nil || !got.Ends || got.SavedEnds || got.Cost != debt.Equal || got.Time != debt.Equal || !got.Difference.IsZero() || got.Payment != usd(100_00) {
		t.Errorf("%+v, %v", got, err)
	}
}

// The loan of the example in repay_test.go: $10,000 at 8% with $313.36 is paid in 36 months.
func TestEstimate(t *testing.T) {
	_, api := household(t)
	single := debt.Single{Owed: ptr(usd(10000_00)), Rate: percent(t, 8), Payment: ptr(usd(313_37))}
	got, err := api.Estimate(t.Context(), single)
	want := simulate([]int64{10000_00}, []int64{800}, []int64{313_37}, 0)
	if err != nil || !got.Ready || !got.Ends || want.months != 36 || !got.Done.Equal(on(2029, 6, 20)) || got.Interest != usd(want.interest) || got.Needed != usd(66_67) || got.Count != 36 {
		t.Errorf("%+v, %v; want %+v", got, err, want)
	}
	single.Payment = ptr(usd(66_67))
	if got, err := api.Estimate(t.Context(), single); err != nil || got.Ends || !got.Ready || got.Needed != usd(66_67) || !got.Done.IsZero() {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := api.Estimate(t.Context(), debt.Single{Owed: single.Owed}); err != nil || got.Ready {
		t.Errorf("%+v, %v", got, err)
	}
	for want, bad := range map[string]debt.Single{
		debt.ProblemOwed:    {Owed: ptr(usd(0))},
		debt.ProblemPayment: {Payment: ptr(usd(-1))},
		debt.ProblemRate:    {Rate: percent(t, -1)},
	} {
		if _, err := api.Estimate(t.Context(), bad); code(err) != want {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestLookingIsAllowed(t *testing.T) {
	f, api := household(t, visa())
	f.Identity.Become(domain.RoleViewer)
	frame, err := api.Frame(t.Context())
	if got := page(t, api, debt.View{}); err != nil || frame.CanEdit || got.CanEdit || got.Plan == nil {
		t.Errorf("%+v, %v", got, err)
	}
	if d := detail(t, api, "visa", debt.View{}); d.CanEdit || d.CanPlan {
		t.Errorf("%+v", d)
	}
}

func TestAnExtraThatOnlySavesInterest(t *testing.T) {
	_, api := household(t, visa())
	got := page(t, api, debt.View{Extra: "0.50"}).Plan.Chosen
	alone, more := simulate([]int64{1000_00}, []int64{2400}, []int64{50_00}, 0), simulate([]int64{1000_00}, []int64{2400}, []int64{50_00}, 50)
	if alone.months != more.months || got.Effect != debt.Cheaper || got.Saves != usd(alone.interest-more.interest) || !got.Done.Equal(on(2028, 8, 5)) {
		t.Errorf("%+v, %d and %d months", got, alone.months, more.months)
	}
}

// What cannot be read or added up is an error everywhere, and never a wrong figure.
func TestWhatCannotBeWorkedOutIsAnError(t *testing.T) {
	const most = 1<<63 - 1
	// Little in dollars, but its interest does not fit in pesos.
	pesos := func(id string, owed int64) domain.Account {
		return with(owes(id, 1, 5, 1, 1), func(a *domain.Account) {
			a.Currency, a.OpeningBalance, a.MinPayment = "COP", money.New(-owed, "COP"), money.New(most/2, "COP")
		})
	}
	for name, tc := range map[string]struct {
		accounts []domain.Account
		saved    string
	}{
		"minimums":         {[]domain.Account{owes("a", 100, 1, most, 1), owes("b", 100, 1, most, 1)}, `{}`},
		"balances":         {[]domain.Account{owes("a", most, 1, 5, 1), owes("b", most, 1, 5, 1)}, `{}`},
		"interest":         {[]domain.Account{owes("a", most, 900, 5, 1), owes("b", 5, 1, 5, 1)}, `{}`},
		"another currency": {[]domain.Account{pesos("a", most), pesos("b", 100)}, `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t, tc.accounts...)
			if name == "balances" || name == "interest" {
				f.Broken("balances beyond what can be added up", integrity.CheckNetWorth)
			}
			save(t, f, tc.saved)
			if got, err := api.Page(t.Context(), debt.View{}); err == nil {
				t.Errorf("page %+v", got)
			}
			if got, err := debt.NewOld(f.Kernel).OldPage(t.Context()); err == nil {
				t.Errorf("old page %+v", got)
			}
			if got, err := api.Detail(t.Context(), tc.accounts[0].ID, debt.View{}); err == nil {
				t.Errorf("detail %+v", got)
			}
			offer := debt.Offer{AccountIDs: []string{tc.accounts[0].ID, tc.accounts[1].ID}, Rate: percent(t, 5), Count: ptr(12)}
			if got, err := api.Combine(t.Context(), offer); err == nil && name != "another currency" {
				t.Errorf("combined %+v", got)
			}
		})
	}
}

// With a plan that nobody can read the pages have none, and the app names it. A command writes nothing over it.
func TestAPlanThatCannotBeReadClosesNoPage(t *testing.T) {
	f, api := household(t, visa(), store())
	save(t, f, `{"defaultExtraMinor":"a lot"}`)
	if _, err := api.Page(t.Context(), debt.View{}); err != nil {
		t.Errorf("page: %v", err)
	}
	if _, err := api.Frame(t.Context()); err != nil {
		t.Errorf("frame: %v", err)
	}
	if _, err := api.SetPlan(t.Context(), debt.PlanEdit{Extra: usd(1)}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("a plan that cannot be read was written over: %v", err)
	}
}

// value is the saved plan as it is stored.
func value(t *testing.T, f *kerneltest.Fixture) string {
	t.Helper()
	raw, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		raw, _, err := kernel.Value(r, kernel.Values, kernelread.DebtPlanKey)
		return raw, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// code is the only problem of an error, or empty.
func code(err error) string {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 {
		return ""
	}
	return invalid.Problems[0].Code
}

// safe checks that a command that would work is refused to a viewer and leaves nothing behind when the
// disk is full.
func safe(t *testing.T, f *kerneltest.Fixture, command func(context.Context) error) {
	t.Helper()
	before := f.Store.Dump()
	f.Identity.Become(domain.RoleViewer)
	if err := command(t.Context()); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
	f.Identity.Become(domain.RoleOwner)
	full := errors.New("disk full")
	f.Store.FailCommits(full)
	if err := command(t.Context()); !errors.Is(err, full) {
		t.Errorf("a full disk: %v", err)
	}
	f.Store.FailCommits(nil)
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a failed command left something behind")
	}
}

// A debt gets more than its minimum when others are gone. The numbers of the months are those of
// TestThePlanIsWhatItSays, where the first payments are on July 5 and June 28.
func TestADebtTakesOverFromOthers(t *testing.T) {
	f, api := household(t, visa(), store())
	save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":7500}`)
	rows := func(view debt.View) (visa, store *debt.Handover) {
		for _, row := range page(t, api, view).Planned.Rows {
			if row.AccountID == "visa" {
				visa = row.More
			} else {
				store = row.More
			}
		}
		return visa, store
	}
	// The visa takes the extra from the start. Its last payment, on March 5, needs less than that.
	first, second := rows(debt.View{})
	if first != nil || !reflect.DeepEqual(second, &debt.Handover{From: on(2027, 3, 28), Of: []string{"The visa"}}) {
		t.Errorf("with an extra: %+v, %+v", first, second)
	}
	// Without one the store card is gone first, on April 28. It needs $10.69 of its $25.00 then, and the visa takes over the rest.
	first, second = rows(debt.View{Extra: "0"})
	if second != nil || !reflect.DeepEqual(first, &debt.Handover{From: on(2028, 4, 5), Of: []string{"The store"}}) {
		t.Errorf("without an extra: %+v, %+v", first, second)
	}
	_, api = household(t, with(visa(), func(a *domain.Account) { a.MinPayment = usd(1_00) }), store())
	if first, second = rows(debt.View{}); first != nil || second != nil {
		t.Errorf("in a plan that never ends: %+v, %+v", first, second)
	}
}

func TestEmptyHousehold(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	api := debt.New(f.Kernel)
	if frame, err := api.Frame(t.Context()); err != nil || !frame.CanEdit || frame.HasDebts || frame.HasLoans || frame.HasCards || frame.Currency != "USD" || len(frame.Planned) != 0 || len(frame.Members) != 0 {
		t.Errorf("frame: %+v, %v", frame, err)
	}
	if got := page(t, api, debt.View{}); got.Answer.Case != debt.Nothing || got.Plan != nil || len(got.Planned.Rows) != 0 || len(got.Outside.Rows) != 0 {
		t.Errorf("page: %+v", got)
	}
	if got := detail(t, api, "any", debt.View{}); !got.Gone {
		t.Errorf("detail: %+v", got)
	}
	if got, err := api.Combine(t.Context(), debt.Offer{}); err != nil || got.Ready {
		t.Errorf("combine: %+v, %v", got, err)
	}
	if got, err := api.Estimate(t.Context(), debt.Single{}); err != nil || got.Ready {
		t.Errorf("estimate: %+v, %v", got, err)
	}
	if _, err := api.SetInPlan(t.Context(), "any", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("set in plan: %v", err)
	}
	old, err := debt.NewOld(f.Kernel).OldPage(t.Context())
	if err != nil || old.Count != 0 || old.Plan != nil {
		t.Fatalf("old page: %+v, %v", old, err)
	}
	before := f.Store.Dump()
	edit := old.Edit
	edit.Extra, edit.By = usd(50_00), debt.ByBalance
	receipt, err := api.SetPlan(t.Context(), edit)
	if err != nil || !receipt.Changed() {
		t.Fatalf("set plan: %+v, %v", receipt, err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo: %v", err)
	}
	safe(t, f, func(ctx context.Context) error { _, err := api.SetPlan(ctx, edit); return err })
}

// TestPlanInterestNeverExceedsMonthlyAndMatchesDetails pins F3: Plan.Interest is how much of the
// first month's money is interest, so it must never exceed Plan.Monthly and must agree with
// Detail.NextInterest (for growing cards, missed installment loans, paid-ahead installment loans,
// and extra payments on a growing card).
func TestPlanInterestNeverExceedsMonthlyAndMatchesDetails(t *testing.T) {
	t.Run("growing card", func(t *testing.T) {
		card := domain.Account{
			ID: "c1", Name: "High APR Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			OpeningBalance: usd(-10_000_00), InterestRateAPR: ptr(26.99), MinPayment: usd(150_00), DueDayOfMonth: 15,
		}
		f, api := household(t, card)
		f.Clock.Set(time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC))
		got := page(t, api, debt.View{})
		d := detail(t, api, "c1", debt.View{})
		if got.Plan.Interest != d.NextInterest || got.Plan.Interest != usd(150_00) || got.Plan.Monthly != usd(150_00) {
			t.Errorf("Plan.Interest=%v Monthly=%v Detail.NextInterest=%v, want $150.00 / $150.00 / $150.00",
				got.Plan.Interest, got.Plan.Monthly, d.NextInterest)
		}
		// With $200 extra, $224.92 of the next $350.00 is interest.
		gotExtra := page(t, api, debt.View{Extra: "200"})
		dExtra := detail(t, api, "c1", debt.View{Extra: "200"})
		if gotExtra.Plan.Interest != dExtra.NextInterest || gotExtra.Plan.Interest != usd(224_92) || gotExtra.Plan.Monthly != usd(350_00) {
			t.Errorf("with $200 extra: Plan.Interest=%v Monthly=%v Detail.NextInterest=%v, want $224.92 / $350.00 / $224.92",
				gotExtra.Plan.Interest, gotExtra.Plan.Monthly, dExtra.NextInterest)
		}
	})

	t.Run("missed installment loan", func(t *testing.T) {
		loan := domain.Account{
			ID: "l1", Name: "Missed Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			OpeningBalance: usd(-20_000_00), BalanceAsOf: on(2026, 1, 15), InterestRateAPR: ptr(12.0), MinPayment: usd(300_00), DueDayOfMonth: 15,
		}
		checking := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(1_000_00)}
		f, api := household(t, loan, checking)
		f.Clock.Set(time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC))
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "p0-out", AccountID: "chk", Date: on(2026, 1, 15), Amount: usd(-300_00), TransferAccountID: "l1", TransferGroupID: "g0"},
			domain.Transaction{ID: "p0", AccountID: "l1", Date: on(2026, 1, 15), Amount: usd(300_00), TransferAccountID: "chk", TransferGroupID: "g0"},
		)
		got := page(t, api, debt.View{})
		d := detail(t, api, "l1", debt.View{})
		if got.Plan.Interest != d.NextInterest || got.Plan.Interest != usd(300_00) || got.Plan.Monthly != usd(300_00) {
			t.Errorf("Plan.Interest=%v Monthly=%v Detail.NextInterest=%v, want $300.00 / $300.00 / $300.00",
				got.Plan.Interest, got.Plan.Monthly, d.NextInterest)
		}
	})

	t.Run("early-paid installment loan", func(t *testing.T) {
		loan := domain.Account{
			ID: "l1", Name: "Early Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			OpeningBalance: usd(-1_000_00), BalanceAsOf: on(2026, 12, 20), InterestRateAPR: ptr(5.0), MinPayment: usd(50_00), DueDayOfMonth: 15,
		}
		checking := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(1_000_00)}
		f, api := household(t, loan, checking)
		f.Clock.Set(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "p1-out", AccountID: "chk", Date: on(2026, 12, 28), Amount: usd(-50_00), TransferAccountID: "l1", TransferGroupID: "p1"},
			domain.Transaction{ID: "p1", AccountID: "l1", Date: on(2026, 12, 28), Amount: usd(50_00), TransferAccountID: "chk", TransferGroupID: "p1"},
		)
		got := page(t, api, debt.View{})
		// $950 left at 5% APR: 1 month is $3.96 (not 2 months $7.93).
		if got.Plan.Interest != usd(3_96) || got.Plan.Monthly != usd(50_00) {
			t.Errorf("Plan.Interest=%v Monthly=%v, want $3.96 / $50.00", got.Plan.Interest, got.Plan.Monthly)
		}
	})

	t.Run("mixed household matches sum of details", func(t *testing.T) {
		card := domain.Account{
			ID: "card", Name: "Rewards Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			OpeningBalance: usd(-13_691_35), InterestRateAPR: ptr(24.99), MinPayment: usd(220_00), DueDayOfMonth: 22,
		}
		car1 := domain.Account{
			ID: "car1", Name: "Car 1", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			OpeningBalance: usd(-26_220_00), InterestRateAPR: ptr(7.4), MinPayment: usd(620_00), DueDayOfMonth: 15,
		}
		f, api := household(t, card, car1)
		f.Clock.Set(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
		got := page(t, api, debt.View{})
		dCard := detail(t, api, "card", debt.View{})
		dCar := detail(t, api, "car1", debt.View{})
		wantSum := usd(dCard.NextInterest.Amount + dCar.NextInterest.Amount)
		if got.Plan.Interest != wantSum || got.Plan.Interest.Amount > got.Plan.Monthly.Amount {
			t.Errorf("Plan.Interest=%v Monthly=%v sum(NextInterest)=%v (card=%v car=%v)",
				got.Plan.Interest, got.Plan.Monthly, wantSum, dCard.NextInterest, dCar.NextInterest)
		}
	})
}
