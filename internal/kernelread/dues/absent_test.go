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
