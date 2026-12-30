// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/montecarlo"
)

func rowIn(id, account string, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: account, Date: day(2, 2), Desc: id, Amount: amount}
}

// A currency without a rate does not stop the year. The answer names it.
func TestYearNamesWhatItLeavesOut(t *testing.T) {
	_, api := usual(t, account("gbp", domain.TypeSavings, money.New(1000, "GBP")))
	got := must(api.Year(t.Context(), ""))(t)
	if got.State != YearUp || !slices.Equal(got.Missing, []string{"GBP"}) || got.Now.Amount != usd(400000) || got.End.Amount != usd(1600000) {
		t.Errorf("%+v", got)
	}
}

// An amount to keep that nobody can read counts as not set, and the app names it on every page.
func TestAnAmountToKeepThatCannotBeReadClosesNoPage(t *testing.T) {
	f, api := usual(t)
	f.Unreadable("the amount to keep is not an amount")
	value(t, f, kernel.Values, bills.KeepKey, "nonsense")
	if _, err := api.Cash(t.Context(), 30); err != nil {
		t.Errorf("cash: %v", err)
	}
	if _, err := api.Purchase(t.Context(), PurchaseTry{Price: "5"}); err != nil {
		t.Errorf("purchase: %v", err)
	}
}

// The balance fits, and the income of the month does not.
func TestAUsualMonthThatDoesNotFitIsNoAnswer(t *testing.T) {
	f, api := usual(t)
	const half = math.MaxInt64 / 2
	for i, minor := range []int64{half, -half, half, -half, half, -half} {
		kerneltest.Seed(t, f, kernel.Transactions, row(string(rune('a'+i)), day(2, 10+i), minor))
	}
	fail(t, api, []string{"cash", "purchase", "year"})
}

// A record that cannot be read stops only the answers that need it.
func TestTheOtherAnswersGoOn(t *testing.T) {
	calls := map[string]func(context.Context, API) error{
		"cash":       func(ctx context.Context, api API) error { return second(api.Cash(ctx, 30)) },
		"purchase":   func(ctx context.Context, api API) error { return second(api.Purchase(ctx, PurchaseTry{Price: "5"})) },
		"year":       func(ctx context.Context, api API) error { return second(api.Year(ctx, "")) },
		"retirement": func(ctx context.Context, api API) error { return second(api.Retirement(ctx, nil)) },
	}
	for table, names := range map[string][]string{
		kernel.Plans.Table():     {"cash", "purchase", "retirement"},
		kernel.Goals.Table():     {"retirement"},
		kernel.Recurring.Table(): {"retirement"},
	} {
		f, api := usual(t, pension(100))
		f.Unreadable("one kind of record cannot be read")
		f.Store.Write(t, table, "zz-broken", "not a record")
		for _, name := range names {
			if err := calls[name](t.Context(), api); err != nil {
				t.Errorf("%s without %s: %v", name, table, err)
			}
		}
	}
}

// $1,100.00 and 880.00 euros at 1.25 are $2,200.00. Accounts that are put away and those for other
// savings do not count.
func TestRetirementAddsUpItsAccounts(t *testing.T) {
	away := account("away", domain.TypeRetirement, usd(900000))
	away.Archived = true
	f, api := setup(t, pension(100000), account("sipp", domain.TypeRetirement, money.New(80000, "EUR")), away, account("fund", domain.TypeInvestment, usd(800000)))
	kerneltest.Seed(t, f, kernel.Transactions, rowIn("more", "ira", usd(10000)), rowIn("mehr", "sipp", money.New(8000, "EUR")))
	try := Assumptions{Year: some(2028), Added: some(usd(10000)), Spent: some(usd(10000)), Return: some(0), Inflation: some(0)}
	got := must(api.Retirement(t.Context(), &try))(t)
	if got.Now.Amount != usd(220000) || !got.Now.Complete() || got.End != usd(240000) || got.Then.Added != usd(20000) {
		t.Errorf("now %+v, then %+v", got.Now, got.Then)
	}
	// $2,400 pay for $100 a year for 24 years; at 0% return and 0% inflation, 40 years take $4,000,
	// reached in 2044 ($2,200 + 18 * $100).
	if got.State != RetirementShort || got.LastsYears != 24 || *got.Needed != usd(400000) || got.NeededBy != NeededByHorizon || got.Reach != ReachLater || got.ReachYear != 2044 {
		t.Errorf("%s for %d years, %v needed (%s), %s %d", got.State, got.LastsYears, got.Needed, got.NeededBy, got.Reach, got.ReachYear)
	}
	if got.Simulated != montecarlo.DefaultIterations {
		t.Errorf("%d futures", got.Simulated)
	}
	if again := must(api.Retirement(t.Context(), &try))(t); *again.Futures != *got.Futures {
		t.Errorf("%d of 100 futures, and %d when asked again", *got.Futures, *again.Futures)
	}
}

// One balance that cannot be worked out leaves no sum, and not one without it.
func TestRetirementNeedsEveryBalance(t *testing.T) {
	odd := pension(100)
	odd.ID, odd.OpeningBalance = "odd", money.New(1, "EUR")
	f, api := setup(t, pension(10000000), odd)
	f.Broken("an account that starts with another currency than its own", integrity.CheckBalance)
	fail(t, api, []string{"retirement"})
}

func TestRetirementSpendingIsNotNegative(t *testing.T) {
	_, api := setup(t, pension(10000000))
	_, err := api.Retirement(t.Context(), &Assumptions{Year: some(2031), Spent: some(usd(-1))})
	refused(t, err, "spent", ProblemAmount)
}

// $200,000 and $10,000 a year for thirty years are $1,016,395.61 of today's at 7% with prices rising by
// 3%. $60,000 of today's a year last 26.3 years: -ln(1-P*d/S)/ln(1+r), with r = 1.07/1.03-1 and
// d = r/(1+r). Spending that stood still until work ends would last far longer.
func TestRetirementSpendingRisesBeforeWorkEnds(t *testing.T) {
	_, api := setup(t, pension(20000000))
	try := Assumptions{Year: some(2056), Added: some(usd(1000000)), Spent: some(usd(6000000)), Return: some(700), Inflation: some(300)}
	got := must(api.Retirement(t.Context(), &try))(t)
	if short := got.End.Amount - 101639561; max(short, -short)*2 > got.Step.Amount || got.State != RetirementShort || got.LastsYears != 26 || got.Years[30].Amount != got.End {
		t.Errorf("%v in steps of %v, %s for %d years", got.End, got.Step, got.State, got.LastsYears)
	}
	// It does not last at a steady 7%, so it does not in most futures that swing around it.
	if *got.Futures > 30 {
		t.Errorf("it lasts in %d of 100 futures", *got.Futures)
	}
	// The year that is named as enough is the first one whose savings are.
	until := func(year int) int64 {
		try.Year = &year
		return must(api.Retirement(t.Context(), &try))(t).End.Amount
	}
	if at, before := until(got.ReachYear), until(got.ReachYear-1); got.Reach != ReachLater || at < got.Needed.Amount || before >= got.Needed.Amount {
		t.Errorf("%v is there in %d, with %d then and %d a year before", got.Needed, got.ReachYear, at, before)
	}
}
