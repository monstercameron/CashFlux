// SPDX-License-Identifier: MIT

package planning

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// It is March 18, 2026.
func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func some[T any](v T) *T { return &v }

func account(id string, kind domain.AccountType, opening money.Money) domain.Account {
	class := domain.ClassAsset
	if kind == domain.TypeCreditCard || kind == domain.TypeLoan {
		class = domain.ClassLiability
	}
	return domain.Account{ID: id, Name: "The " + id, Currency: opening.Currency, Class: class, Type: kind,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: opening}
}

func item(id string, minor int64, due time.Time) domain.Recurring {
	return domain.Recurring{ID: id, Label: "The " + id, Amount: usd(minor), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "chk"}
}

func row(id string, on time.Time, minor int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "chk", Date: on, Desc: id, Amount: usd(minor)}
}

func setup(t *testing.T, accounts ...domain.Account) (*kerneltest.Fixture, API) {
	t.Helper()
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.do", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		household.BaseCurrency, household.FXRates = "USD", currency.Quotes(map[string]float64{"EUR": 1.25})
		return kernel.PutSettings(tx, household)
	}}); err != nil {
		t.Fatal(err)
	}
	return f, New(f.Kernel)
}

func value(t *testing.T, f *kerneltest.Fixture, space kernel.Keyspace, name, text string) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.set", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, space, name, text)
	}}); err != nil {
		t.Fatal(err)
	}
}

// months books the same income and spending in December, January and February, next to opening in the
// checking account.
func months(t *testing.T, opening, in, out int64, accounts ...domain.Account) (*kerneltest.Fixture, API) {
	t.Helper()
	f, api := setup(t, append(accounts, account("chk", domain.TypeChecking, usd(opening)))...)
	for month := range time.Month(3) {
		if in > 0 {
			kerneltest.Seed(t, f, kernel.Transactions, row("in-"+month.String(), day(month, 1), in))
		}
		kerneltest.Seed(t, f, kernel.Transactions, row("out-"+month.String(), day(month, 1), -out))
	}
	return f, api
}

// usual keeps $1,000 of $3,000 a month, and has $4,000.
func usual(t *testing.T, accounts ...domain.Account) (*kerneltest.Fixture, API) {
	return months(t, 100000, 300000, 200000, accounts...)
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func refused(t *testing.T, err error, field, code string) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || !slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool { return p.Field == field && p.Code == code }) {
		t.Errorf("got %v, want %s at %q", err, code, field)
	}
}

func keep(t *testing.T, f *kerneltest.Fixture, minor int64) {
	t.Helper()
	value(t, f, kernel.Values, bills.KeepKey, fmt.Sprintf(`{"Amount":%d,"Currency":"USD"}`, minor))
}

func TestCashStates(t *testing.T) {
	for name, c := range map[string]struct {
		opening, keep int64
		items         []domain.Recurring
		state         CashState
		trouble       DayAmount
		low           DayAmount
	}{
		"nothing due": {opening: 5000, state: CashNothingDue},
		"lasts":       {opening: 5000, items: []domain.Recurring{item("rent", -5000, day(4, 1)), item("pay", 9000, day(3, 25))}, state: CashLasts, low: DayAmount{Day: day(3, 18), Amount: usd(5000)}},
		"below keep": {opening: 9000, keep: 1000, items: []domain.Recurring{item("rent", -8500, day(4, 1))}, state: CashBelowKeep,
			trouble: DayAmount{Day: day(4, 1), Amount: usd(500)}, low: DayAmount{Day: day(4, 1), Amount: usd(500)}},
		"runs out": {opening: 9000, keep: 1000, items: []domain.Recurring{item("rent", -4500, day(4, 1)), item("tv", -4100, day(4, 2)), item("gym", -1000, day(4, 3))}, state: CashRunsOut,
			trouble: DayAmount{Day: day(4, 3), Amount: usd(600)}, low: DayAmount{Day: day(4, 3), Amount: usd(-600)}},
		"overdue counts today": {opening: 1000, items: []domain.Recurring{item("rent", -4500, day(3, 10))}, state: CashRunsOut,
			trouble: DayAmount{Day: day(3, 18), Amount: usd(3500)}, low: DayAmount{Day: day(4, 10), Amount: usd(-8000)}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, account("chk", domain.TypeChecking, usd(c.opening)))
			if c.keep > 0 {
				keep(t, f, c.keep)
			}
			kerneltest.Seed(t, f, kernel.Recurring, c.items...)
			got := must(api.Cash(t.Context(), 30))(t)
			if got.State != c.state || got.Trouble != c.trouble || got.Low != c.low || got.Start.Amount != usd(c.opening) || !got.To.Equal(day(4, 17)) || !got.CanEdit {
				t.Fatalf("got %+v", got)
			}
			if (got.Keep != nil) != (c.keep > 0) {
				t.Errorf("keep %v", got.Keep)
			}
			if c.state == CashNothingDue {
				if got.Days != nil {
					t.Errorf("days %v", got.Days)
				}
				return
			}
			if sum := got.Start.Amount.Amount + got.In.Amount.Amount - got.Out.Amount.Amount; sum != got.End.Amount || len(got.Days) != 31 || got.Days[30].Amount != got.End {
				t.Errorf("%+v does not add up", got)
			}
		})
	}
}

// The lowest day of 60 may lie after the first 30.
func TestTheLowestOfSixtyDays(t *testing.T) {
	f, api := setup(t, account("chk", domain.TypeChecking, usd(900000)))
	kerneltest.Seed(t, f, kernel.Recurring, item("rent", -500000, day(4, 1)), item("pay", 200000, day(4, 20)))
	for days, want := range map[int]DayAmount{30: {day(4, 1), usd(400000)}, 60: {day(5, 1), usd(100000)}} {
		if got := must(api.Cash(t.Context(), days))(t); got.Low != want || got.State != CashLasts {
			t.Errorf("%d days: %s, %v", days, got.State, got.Low)
		}
	}
}

func TestCashHasEverythingThatIsKnown(t *testing.T) {
	rent, pay, trip := item("rent", -5000, day(3, 10)), item("pay", 9000, day(3, 25)), item("trip", -100, day(3, 30))
	trip.Amount = money.New(-100, "GBP")
	f, api := usual(t, account("eur", domain.TypeSavings, money.New(1000, "EUR")), account("gbp", domain.TypeSavings, money.New(1000, "GBP")))
	kerneltest.Seed(t, f, kernel.Recurring, rent, pay, trip)
	kerneltest.Seed(t, f, kernel.Transactions, row("gift", day(3, 21), 700))
	keep(t, f, 1000)
	got := must(api.Cash(t.Context(), 12))(t)
	if !got.To.Equal(day(5, 17)) || got.Start.Amount != usd(401250) || !slices.Equal(got.Missing, []string{"GBP"}) || !slices.Equal(got.Start.Missing, []string{"GBP"}) {
		t.Errorf("60 days with a currency left out: %+v", got)
	}
	// The first of the days is over when the rent that is late is paid.
	if got.Days[0] != (DayAmount{day(3, 18), usd(396250)}) {
		t.Errorf("today ends with %v", got.Days[0])
	}
	first, gift := got.Largest[0], got.Largest[4]
	if len(got.Largest) != 5 || first.ItemID != "pay" || first.Amount != usd(9000) || got.Largest[2].ItemID != "rent" || !got.Largest[2].Overdue || gift.Amount != usd(-5000) {
		t.Errorf("largest %+v", got.Largest)
	}
	sum := got.Start.Amount
	for i, move := range got.Moves {
		sum = usd(sum.Amount + move.Amount.Amount)
		if i > 0 && move.Day.Before(got.Moves[i-1].Day) {
			t.Errorf("move %d is %+v", i, move)
		}
	}
	if sum != got.End || !got.Moves[0].Overdue || slices.ContainsFunc(got.Largest, func(m CashMove) bool { return !slices.Contains(got.Moves, m) }) {
		t.Errorf("the moves lead to %v: %+v", sum, got.Moves)
	}
	if got.DueToday != usd(-5000) || got.Tonight != usd(396250) {
		t.Errorf("%v due today, %v tonight", got.DueToday, got.Tonight)
	}
	// $3,969.50 on the evening before, less $10, for seven days. No later day has less.
	if got.Payday == nil || *got.Payday != (DayAmount{day(3, 25), usd(396950)}) || !reflect.DeepEqual(got.Daily, &Daily{State: DailyFree, Amount: usd(56564), Day: day(3, 24), Goals: usd(0)}) {
		t.Errorf("payday %v, a day %+v", got.Payday, got.Daily)
	}
	if got.Everyday == nil || *got.Everyday != usd(200000) {
		t.Errorf("everyday %v", got.Everyday)
	}
	// $2,000 a month are $24,000 in 365 days, and $3,945.21 in 60.
	if got.Span != 60 || got.WithEveryday == nil || *got.WithEveryday != usd(got.End.Amount-394521) || got.Daily.Tight {
		t.Errorf("%d days, with everyday spending %v of %v", got.Span, got.WithEveryday, got.End)
	}
	for i, end := range got.DaysWithEveryday {
		if spent := (int64(i)*24*200000 + 365) / 730; end != (DayAmount{got.Days[i].Day, usd(got.Days[i].Amount.Amount - spent)}) {
			t.Errorf("day %d with everyday spending: %v", i, end)
		}
	}
	if len(got.DaysWithEveryday) != 61 || got.DaysWithEveryday[60].Amount != *got.WithEveryday {
		t.Errorf("%d days with everyday spending", len(got.DaysWithEveryday))
	}
	// Two paychecks, three rents with the first one late, and the gift.
	want := []CashGroup{{ItemID: "pay", Name: "The pay", Amount: usd(9000), Days: []time.Time{day(3, 25), day(4, 25)}},
		{ItemID: "rent", Name: "The rent", Amount: usd(-5000), Days: []time.Time{day(3, 10), day(4, 10), day(5, 10)}, Overdue: true},
		{TransactionID: "gift", Name: "gift", Amount: usd(700), Days: []time.Time{day(3, 21)}}}
	if !reflect.DeepEqual(got.Grouped, want) {
		t.Errorf("grouped %+v", got.Grouped)
	}
	got = must(api.Cash(t.Context(), 30))(t)
	if len(got.Largest) != 4 || got.Largest[3].TransactionID != "gift" || got.Largest[3].ItemID != "" {
		t.Errorf("largest %+v", got.Largest)
	}
	// Less than $3 a day is less than the $65.75 that spending as usual takes.
	keep(t, f, 395000)
	if got = must(api.Cash(t.Context(), 30))(t); got.Span != 30 || got.Daily.State != DailyFree || !got.Daily.Tight {
		t.Errorf("with more to keep: %+v", got.Daily)
	}
	f.Identity.Become(domain.RoleViewer)
	if got = must(api.Cash(t.Context(), 90))(t); got.CanEdit || !got.To.Equal(day(6, 16)) {
		t.Errorf("a viewer: %+v", got)
	}
}

// What can be spent until the next income leaves enough for the days after it.
func TestSpendingUntilTheNextIncome(t *testing.T) {
	pay := item("pay", 300000, day(3, 25))
	for name, c := range map[string]struct {
		opening, keep, aside int64
		items                []domain.Recurring
		want                 *Daily
	}{
		"no income": {opening: 700000, items: []domain.Recurring{item("rent", -500, day(4, 1))}},
		// $6,000 for seven days.
		"until then": {opening: 700000, keep: 100000, items: []domain.Recurring{pay}, want: &Daily{State: DailyFree, Amount: usd(85714), Day: day(3, 24)}},
		// $7,000 and $3,000 less $8,300 are $1,700, and $1,000 stay.
		"a bill after it": {opening: 700000, keep: 100000, items: []domain.Recurring{pay, item("tax", -830000, day(4, 9))}, want: &Daily{State: DailyFree, Amount: usd(10000), Day: day(4, 9)}},
		// $700 are left from the third day on.
		"a bill before it": {opening: 700000, items: []domain.Recurring{pay, item("tax", -630000, day(3, 20))}, want: &Daily{State: DailyFree, Amount: usd(10000), Day: day(3, 24)}},
		"short later":      {opening: 700000, keep: 100000, items: []domain.Recurring{pay, item("tax", -924600, day(4, 9))}, want: &Daily{State: DailyShort, Day: day(4, 9), Short: some(usd(24600))}},
		"below zero":       {opening: 700000, items: []domain.Recurring{pay, item("tax", -1030000, day(4, 9))}, want: &Daily{State: DailyShort, Day: day(4, 9), Short: some(usd(30000))}},
		"for goals":        {opening: 700000, keep: 100000, aside: 600000, items: []domain.Recurring{pay}, want: &Daily{State: DailyGoals, Day: day(3, 18), Goals: usd(600000)}},
		"beside goals":     {opening: 700000, keep: 100000, aside: 530000, items: []domain.Recurring{pay}, want: &Daily{State: DailyFree, Amount: usd(10000), Day: day(3, 24), Goals: usd(530000)}},
		"to the cent":      {opening: 100000, keep: 100000, items: []domain.Recurring{pay}, want: &Daily{State: DailyNone, Day: day(3, 18)}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, account("chk", domain.TypeChecking, usd(c.opening)))
			if c.keep > 0 {
				keep(t, f, c.keep)
			}
			if c.aside > 0 {
				kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(900000), CurrentAmount: usd(0), Scope: domain.ScopeShared,
					OwnerID: domain.GroupOwnerID, Allocations: []domain.GoalAllocation{{AccountID: "chk", Amount: usd(c.aside)}}})
			}
			kerneltest.Seed(t, f, kernel.Recurring, c.items...)
			got := must(api.Cash(t.Context(), 30))(t)
			if want := c.want; want != nil {
				for _, amount := range []*money.Money{&want.Amount, &want.Goals} {
					if amount.Currency == "" {
						*amount = usd(0)
					}
				}
			}
			if !reflect.DeepEqual(got.Daily, c.want) || (got.Payday != nil) != (c.want != nil) {
				t.Fatalf("got %+v", got.Daily)
			}
			if got.Daily == nil || got.Daily.State == DailyShort {
				return
			}
			// Whoever spends it ends no day with less than has to stay, and one cent more is too much.
			for _, more := range []int64{0, 1} {
				lowest := got.Days[0].Amount.Amount
				for i, end := range got.Days {
					lowest = min(lowest, end.Amount.Amount-(got.Daily.Amount.Amount+more)*min(int64(i+1), 7)-c.keep-c.aside)
				}
				if (lowest < 0) != (more == 1) {
					t.Errorf("%d more a day leave %d", more, lowest)
				}
			}
		})
	}
}

func TestWithoutCash(t *testing.T) {
	for name, c := range map[string]struct {
		account domain.Account
		missing []string
	}{
		"only a card":        {account("card", domain.TypeCreditCard, usd(-100)), nil},
		"no rate":            {account("gbp", domain.TypeChecking, money.New(100, "GBP")), []string{"GBP"}},
		"no rate, and a car": {account("gbp", domain.TypeSavings, money.New(100, "GBP")), []string{"GBP"}},
	} {
		_, api := setup(t, c.account)
		cash, buy := must(api.Cash(t.Context(), 30))(t), must(api.Purchase(t.Context(), PurchaseTry{Price: "5"}))(t)
		if cash.State != CashNoAccount || !slices.Equal(cash.Missing, c.missing) || cash.Days != nil {
			t.Errorf("%s: %+v", name, cash)
		}
		if buy.State != PurchaseNoAccount || !slices.Equal(buy.Missing, c.missing) || *buy.Price != usd(500) || buy.Months != nil {
			t.Errorf("%s: %+v", name, buy)
		}
	}
}
