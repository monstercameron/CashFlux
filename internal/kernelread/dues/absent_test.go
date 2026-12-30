// SPDX-License-Identifier: MIT

package dues_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

// It is March 18. Pay of $2,150.00 was due every two weeks since January 9.
func TestAbsentIsPayThatDidNotCome(t *testing.T) {
	due := func(month time.Month, d int, change ...func(*domain.Recurring)) domain.Recurring {
		out := item("pay", usd(2150_00), domain.CadenceBiweekly, day(month, d), "chk")
		for _, c := range change {
			c(&out)
		}
		return out
	}
	came := func(id string, when time.Time, minor int64) domain.Transaction {
		return spend(id, "chk", when, usd(minor))
	}
	for name, c := range map[string]struct {
		item domain.Recurring
		in   []domain.Transaction
		want []string
	}{
		"for 45 days":                  {item: due(time.January, 9), want: []string{"02-06", "02-20", "03-06"}},
		"not before its days are over": {item: due(time.March, 14)},
		"on the day after":             {item: due(time.March, 13), want: []string{"03-13"}},
		"one came":                     {item: due(time.February, 6), in: []domain.Transaction{came("a", day(time.February, 22), 2100_00)}, want: []string{"02-06", "03-06"}},
		"all came":                     {item: due(time.February, 20), in: []domain.Transaction{came("a", day(time.February, 20), 2150_00), came("b", day(time.March, 5), 2150_00)}},
		"it goes out":                  {item: due(time.March, 6, func(i *domain.Recurring) { i.Amount = usd(-10_00) })},
		"paused":                       {item: due(time.March, 6, func(i *domain.Recurring) { i.Paused = true })},
		"added after its day":          {item: due(time.February, 20, func(i *domain.Recurring) { i.CreatedAt = day(time.March, 1) }), want: []string{"03-06"}},
		"what the app booked is its own pay": {item: due(time.March, 6), in: []domain.Transaction{func() domain.Transaction {
			t := came("a", day(time.March, 6), 2150_00)
			t.Source = domain.TxnSourceRecurring
			return t
		}()}, want: []string{"03-06"}},
		"what is entered for later is not here": {item: due(time.March, 6), in: []domain.Transaction{came("a", day(time.March, 20), 2150_00)}, want: []string{"03-06"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			kerneltest.Seed(t, f, kernel.Recurring, c.item)
			kerneltest.Seed(t, f, kernel.Transactions, c.in...)
			var got []string
			for _, d := range with(t, f, dues.Book.Absent) {
				got = append(got, d.Day.Format("01-02"))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// Pay that came in is not called late in the calendar, which also offered to book it once more.
func TestPayThatCameIsSettled(t *testing.T) {
	f := home(t)
	kerneltest.Seed(t, f, kernel.Recurring, item("pay", usd(2150_00), domain.CadenceBiweekly, day(time.February, 20), "chk"))
	kerneltest.Seed(t, f, kernel.Transactions, spend("a", "chk", day(time.February, 21), usd(2100_00)))
	list := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Between(day(time.February, 20), day(time.March, 10)) })
	if len(list) != 2 || list[0].State != dues.Settled || list[0].TransactionID != "a" || *list[0].Paid != usd(2100_00) ||
		list[1].State != dues.Overdue || list[1].TransactionID != "" {
		t.Errorf("got %+v", list)
	}
}

// Paycheck entered on payday or 1-4 days early is already in today's cash balance: it must be
// Settled in Calendar and excluded from Forecast.In, Forecast.End, and Forecast.NextIncome.
func TestPaycheckOnPaydayAndEarlyNotDoubleCounted(t *testing.T) {
	for name, c := range map[string]struct {
		today, due, paid time.Time
		wantIn           int64
		wantEnd          int64
		wantNext         time.Time
	}{
		"on payday": {
			today: day(time.March, 15), due: day(time.March, 15), paid: day(time.March, 15),
			wantIn: 3000_00, wantEnd: 8500_00, wantNext: day(time.April, 15),
		},
		"1 day early (today is payday, paid yesterday)": {
			today: day(time.March, 15), due: day(time.March, 15), paid: day(time.March, 14),
			wantIn: 3000_00, wantEnd: 8500_00, wantNext: day(time.April, 15),
		},
		"1 day early (paid today for tomorrow)": {
			today: day(time.March, 14), due: day(time.March, 15), paid: day(time.March, 14),
			wantIn: 0, wantEnd: 5500_00, wantNext: time.Time{},
		},
		"4 days early": {
			today: day(time.March, 11), due: day(time.March, 15), paid: day(time.March, 11),
			wantIn: 0, wantEnd: 5500_00, wantNext: time.Time{},
		},
		"control: 5 days early (outside window)": {
			today: day(time.March, 10), due: day(time.March, 15), paid: day(time.March, 10),
			wantIn: 3000_00, wantEnd: 8500_00, wantNext: day(time.March, 15),
		},
		"control: 2 days late": {
			today: day(time.March, 17), due: day(time.March, 15), paid: day(time.March, 17),
			wantIn: 3000_00, wantEnd: 8500_00, wantNext: day(time.April, 15),
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			f.Clock.Set(c.today)
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome})
			inc := item("pay", usd(3000_00), domain.CadenceMonthly, c.due, "chk")
			inc.Label, inc.CategoryID = "Paycheck", "pay"
			dep := spend("dep1", "chk", c.paid, usd(3000_00))
			dep.Payee, dep.CategoryID = "Paycheck", "pay"
			kerneltest.Seed(t, f, kernel.Recurring, inc)
			kerneltest.Seed(t, f, kernel.Transactions, dep)

			fc := forecast(t, f, c.today.AddDate(0, 0, 31))
			// home() has chk $2,000 + sav $500 = $2,500; plus dep1 $3,000 = $5,500 start.
			if fc.Start.Amount != usd(5500_00) {
				t.Fatalf("Start = %s, want $5,500.00", fc.Start.Amount)
			}
			if fc.In.Amount != usd(c.wantIn) || fc.End != usd(c.wantEnd) || !fc.NextIncome.Equal(c.wantNext) {
				t.Errorf("Forecast: In=%s (want %s) End=%s (want %s) NextIncome=%s (want %s)",
					fc.In.Amount, usd(c.wantIn), fc.End, usd(c.wantEnd),
					fc.NextIncome.Format(time.DateOnly), c.wantNext.Format(time.DateOnly))
			}

			cal := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Between(day(time.March, 1), day(time.March, 31)) })
			if len(cal) != 1 {
				t.Fatalf("expected 1 calendar entry for March, got %+v", cal)
			}
			wantState := dues.Settled
			if name == "control: 5 days early (outside window)" {
				wantState = dues.Open
			}
			if cal[0].State != wantState {
				t.Errorf("March calendar state = %s, want %s (txn=%q)", cal[0].State, wantState, cal[0].TransactionID)
			}
			if wantState == dues.Settled && cal[0].TransactionID != "dep1" {
				t.Errorf("March calendar txn = %q, want dep1", cal[0].TransactionID)
			}
		})
	}
}

// A paycheck already entered for an upcoming payday within the matching window settles its
// scheduled occurrence so it is not double-counted in Forecasts or Calendar.
func TestFutureDatedPaycheckNotDoubleCounted(t *testing.T) {
	for name, c := range map[string]struct {
		today, due, paid time.Time
		wantIn           int64
		wantEnd          int64
		wantEvents       int
		wantCalState     dues.State
	}{
		"tomorrow's paycheck entered for tomorrow": {
			today: day(time.March, 14), due: day(time.March, 15), paid: day(time.March, 15),
			wantIn: 3000_00, wantEnd: 5500_00, wantEvents: 1, wantCalState: dues.Settled,
		},
		"paycheck entered 2 days early for day after tomorrow": {
			today: day(time.March, 14), due: day(time.March, 16), paid: day(time.March, 15),
			wantIn: 3000_00, wantEnd: 5500_00, wantEvents: 1, wantCalState: dues.Settled,
		},
		"paycheck due tomorrow entered 2 days after due": {
			today: day(time.March, 14), due: day(time.March, 15), paid: day(time.March, 17),
			wantIn: 3000_00, wantEnd: 5500_00, wantEvents: 1, wantCalState: dues.Settled,
		},
		"paycheck due today entered for tomorrow": {
			today: day(time.March, 15), due: day(time.March, 15), paid: day(time.March, 16),
			wantIn: 3000_00, wantEnd: 5500_00, wantEvents: 1, wantCalState: dues.Settled,
		},
		"future paycheck 5 days away": {
			today: day(time.March, 10), due: day(time.March, 15), paid: day(time.March, 15),
			wantIn: 3000_00, wantEnd: 5500_00, wantEvents: 1, wantCalState: dues.Settled,
		},
		"future paycheck 10 days away": {
			today: day(time.March, 10), due: day(time.March, 20), paid: day(time.March, 20),
			wantIn: 3000_00, wantEnd: 5500_00, wantEvents: 1, wantCalState: dues.Settled,
		},
		"future paycheck 10 days away entered 2 days early": {
			today: day(time.March, 10), due: day(time.March, 20), paid: day(time.March, 18),
			wantIn: 3000_00, wantEnd: 5500_00, wantEvents: 1, wantCalState: dues.Settled,
		},
		"control: future paycheck 5 days late outside window": {
			today: day(time.March, 14), due: day(time.March, 15), paid: day(time.March, 20),
			wantIn: 6000_00, wantEnd: 8500_00, wantEvents: 2, wantCalState: dues.Open,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			f.Clock.Set(c.today)
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome})
			inc := item("pay", usd(3000_00), domain.CadenceMonthly, c.due, "chk")
			inc.Label, inc.CategoryID = "Paycheck", "pay"
			dep := spend("future-dep", "chk", c.paid, usd(3000_00))
			dep.Payee, dep.CategoryID = "Paycheck", "pay"
			kerneltest.Seed(t, f, kernel.Recurring, inc)
			kerneltest.Seed(t, f, kernel.Transactions, dep)

			// home() has chk $2,000 + sav $500 = $2,500; future-dep is not in Start.
			fc := forecast(t, f, day(time.March, 31))
			if fc.Start.Amount != usd(2500_00) {
				t.Fatalf("Start = %s, want $2,500.00", fc.Start.Amount)
			}
			if fc.In.Amount != usd(c.wantIn) || fc.End != usd(c.wantEnd) || len(fc.Events) != c.wantEvents {
				t.Errorf("Forecast: In=%s (want %s) End=%s (want %s) Events=%d (want %d): %+v",
					fc.In.Amount, usd(c.wantIn), fc.End, usd(c.wantEnd), len(fc.Events), c.wantEvents, fc.Events)
			}
			if len(fc.Events) == 1 && (fc.Events[0].State != dues.Entered || fc.Events[0].TransactionID != "future-dep") {
				t.Errorf("event = %+v, want Entered future-dep", fc.Events[0])
			}

			cal := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Between(day(time.March, 1), day(time.March, 31)) })
			wantTxn := "future-dep"
			if c.wantCalState != dues.Settled {
				wantTxn = ""
			}
			if len(cal) != 1 || cal[0].State != c.wantCalState || cal[0].TransactionID != wantTxn {
				t.Errorf("March calendar = %+v, want 1 %s row with txn %q", cal, c.wantCalState, wantTxn)
			}
		})
	}
}

// A far-future deposit (beyond arrivedDays) must not overflow or break matching for nearer paydays,
// and an entered second biweekly paycheck must leave the first open while settling the second.
func TestFuturePaycheckBiweeklyAndFarFuture(t *testing.T) {
	t.Run("biweekly second paycheck entered ahead leaves first open", func(t *testing.T) {
		f := home(t)
		f.Clock.Set(day(time.March, 10))
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome})
		inc := item("pay", usd(2000_00), domain.CadenceBiweekly, day(time.March, 13), "chk")
		inc.Label, inc.CategoryID = "Paycheck", "pay"
		dep := spend("dep-27", "chk", day(time.March, 27), usd(2000_00))
		dep.Payee, dep.CategoryID = "Paycheck", "pay"
		kerneltest.Seed(t, f, kernel.Recurring, inc)
		kerneltest.Seed(t, f, kernel.Transactions, dep)

		fc := forecast(t, f, day(time.March, 31))
		if fc.In.Amount != usd(4000_00) || fc.End != usd(6500_00) || len(fc.Events) != 2 {
			t.Fatalf("Forecast: In=%s End=%s Events=%d (want $4,000/$6,500/2): %+v", fc.In.Amount, fc.End, len(fc.Events), fc.Events)
		}
		if fc.Events[0].State != dues.Open || !fc.Events[0].Day.Equal(day(time.March, 13)) {
			t.Errorf("first event = %+v, want Open Mar 13", fc.Events[0])
		}
		if fc.Events[1].State != dues.Entered || fc.Events[1].TransactionID != "dep-27" {
			t.Errorf("second event = %+v, want Entered dep-27", fc.Events[1])
		}
	})

	t.Run("far future deposit does not overflow or hide nearer paycheck", func(t *testing.T) {
		f := home(t)
		f.Clock.Set(day(time.March, 10))
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome})
		inc := item("pay", usd(3000_00), domain.CadenceMonthly, day(time.March, 20), "chk")
		inc.Label, inc.CategoryID = "Paycheck", "pay"
		near := spend("dep-near", "chk", day(time.March, 20), usd(3000_00))
		near.Payee, near.CategoryID = "Paycheck", "pay"
		far := spend("dep-far", "chk", day(time.March, 10).AddDate(0, 0, 500), usd(1_00))
		far.Payee, far.CategoryID = "Far", "pay"
		kerneltest.Seed(t, f, kernel.Recurring, inc)
		kerneltest.Seed(t, f, kernel.Transactions, near, far)

		fc := forecast(t, f, day(time.March, 31))
		if fc.In.Amount != usd(3000_00) || fc.End != usd(5500_00) || len(fc.Events) != 1 {
			t.Fatalf("Forecast: In=%s End=%s Events=%d (want $3,000/$5,500/1): %+v", fc.In.Amount, fc.End, len(fc.Events), fc.Events)
		}
	})

	t.Run("unrelated future small deposit does not swallow scheduled income", func(t *testing.T) {
		f := home(t)
		f.Clock.Set(day(time.March, 10))
		inc := item("interest", usd(6), domain.CadenceMonthly, day(time.March, 20), "chk")
		dep := spend("refund", "chk", day(time.March, 19), usd(8))
		kerneltest.Seed(t, f, kernel.Recurring, inc)
		kerneltest.Seed(t, f, kernel.Transactions, dep)

		fc := forecast(t, f, day(time.March, 31))
		if fc.In.Amount != usd(14) || len(fc.Events) != 2 {
			t.Fatalf("Forecast: In=%s Events=%d (want $0.14/2): %+v", fc.In.Amount, len(fc.Events), fc.Events)
		}
	})
}

func TestTwoPaychecksSameCategoryMatchesByPayeeFirst(t *testing.T) {
	for name, c := range map[string]struct {
		alexDue, samDue, samPaid time.Time
		wantEnd                  int64
	}{
		"two_far": {
			alexDue: day(time.March, 20), samDue: day(time.March, 20), samPaid: day(time.March, 20),
			wantEnd: 7500_00,
		},
		"near_and_far": {
			alexDue: day(time.March, 14), samDue: day(time.March, 16), samPaid: day(time.March, 16),
			wantEnd: 7500_00,
		},
		"both_near": {
			alexDue: day(time.March, 12), samDue: day(time.March, 12), samPaid: day(time.March, 12),
			wantEnd: 7500_00,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			f.Clock.Set(day(time.March, 10))
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome})
			alex := item("inc-a", usd(3000_00), domain.CadenceMonthly, c.alexDue, "chk")
			alex.Label, alex.CategoryID = "Alex Paycheck", "pay"
			sam := item("inc-b", usd(2000_00), domain.CadenceMonthly, c.samDue, "chk")
			sam.Label, sam.CategoryID = "Sam Paycheck", "pay"
			dep := spend("sam-dep", "chk", c.samPaid, usd(2000_00))
			dep.Payee, dep.CategoryID = "Sam Paycheck", "pay"
			kerneltest.Seed(t, f, kernel.Recurring, alex, sam)
			kerneltest.Seed(t, f, kernel.Transactions, dep)

			// home() has $2,500 + Alex open $3,000 + Sam entered $2,000 = In $5,000, End $7,500.
			fc := forecast(t, f, day(time.March, 31))
			if fc.In.Amount != usd(5000_00) || fc.End != usd(c.wantEnd) {
				t.Errorf("Forecast: In=%s End=%s (want $5,000.00/%s): %+v", fc.In.Amount, fc.End, usd(c.wantEnd), fc.Events)
			}
			cal := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Between(day(time.March, 1), day(time.March, 31)) })
			if len(cal) != 2 {
				t.Fatalf("expected 2 calendar rows, got %+v", cal)
			}
			for _, d := range cal {
				switch d.ItemID {
				case "inc-a":
					if d.State != dues.Open || d.TransactionID != "" {
						t.Errorf("Alex (inc-a) = state %s txn %q, want open with no txn", d.State, d.TransactionID)
					}
				case "inc-b":
					if d.State != dues.Settled || d.TransactionID != "sam-dep" {
						t.Errorf("Sam (inc-b) = state %s txn %q, want settled with sam-dep", d.State, d.TransactionID)
					}
				}
			}
		})
	}
}
