// SPDX-License-Identifier: MIT

package smoothing

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func on(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func whole(m money.Money) (int64, error) { return money.Abs(m.Amount) }

// house is one bill with what was paid for it, without an app around it.
type house struct {
	bill    domain.Recurring
	today   time.Time
	paid    map[time.Time]payment
	skipped map[time.Time]bool
}

type payment struct {
	on     time.Time
	amount int64
}

func newHouse(today, due time.Time, minor int64, every domain.RecurringCadence) *house {
	h := &house{today: today, paid: map[time.Time]payment{}, skipped: map[time.Time]bool{}}
	h.change(func(b *domain.Recurring) {
		*b = domain.Recurring{ID: "b", Amount: money.New(-minor, "USD"), Cadence: every, NextDue: due, CategoryID: "home", SmoothIntoBudgets: true, CreatedAt: today}
	})
	return h
}

func (h *house) became(due time.Time) (domain.Dealing, error) {
	if _, ok := h.paid[due]; ok {
		return domain.DuePaid, nil
	}
	if h.skipped[due] {
		return domain.DueSkipped, nil
	}
	return domain.DueOpen, nil
}

func (h *house) change(change func(*domain.Recurring)) {
	before := h.bill
	after := before
	change(&after)
	for state, _ := h.became(after.NextDue); state != domain.DueOpen; state, _ = h.became(after.NextDue) {
		after = after.Advance()
	}
	kept, err := after.KeepHistory(before, h.today, h.became)
	if err != nil {
		panic(err)
	}
	h.bill = kept
}

func (h *house) pay(due, day time.Time, minor int64) {
	h.paid[due] = payment{day, minor}
	h.change(func(*domain.Recurring) {})
}

// net is what a time counts for the bill in all, as a pencil adds it up: put aside, less freed, and of each payment what it
// was more or less than the bill had asked.
func (h *house) net(t *testing.T, start, end time.Time, counts func(domain.Recurring) bool) int64 {
	t.Helper()
	f, err := FundOf(h.bill, end, whole)
	if err != nil {
		t.Fatal(err)
	}
	a, err := f.In(start, end, counts)
	if err != nil {
		t.Fatal(err)
	}
	sum := a.Amount - a.Freed
	for due, p := range h.paid {
		if p.on.Before(start) || !p.on.Before(end) {
			continue
		}
		asked, _, err := f.Asked(due)
		if err != nil {
			t.Fatal(err)
		}
		if counts == nil || counts(h.bill.ForHistoryOn(p.on)) {
			sum += p.amount - asked
		}
	}
	return sum
}

func (h *house) wantMonths(t *testing.T, year int, want ...int64) {
	t.Helper()
	for i, w := range want {
		if got := h.net(t, on(year, time.Month(i+1), 1), on(year, time.Month(i+2), 1), nil); got != w {
			t.Errorf("month %d counts %d, want %d", i+1, got, w)
		}
	}
}

// The histories of the report, worked out by hand.
func TestLivesOfABillByHand(t *testing.T) {
	yearly := domain.CadenceYearly
	stop := func(b *domain.Recurring) { b.Paused = true }
	price := func(minor int64) func(*domain.Recurring) {
		return func(b *domain.Recurring) { b.Amount.Amount = -minor }
	}
	due := func(day time.Time) func(*domain.Recurring) {
		return func(b *domain.Recurring) { b.NextDue, b.DueDay = day, 0 }
	}
	for _, c := range []struct {
		name  string
		due   time.Time
		live  func(h *house)
		month []int64
	}{
		{"stopped before the first due day", on(2026, 6, 20), func(h *house) {
			h.today = on(2026, 3, 10)
			h.change(stop)
		}, []int64{10000, 10000, -20000, 0, 0, 0}},
		{"paid early, then stopped", on(2026, 4, 2), func(h *house) {
			h.today = on(2026, 3, 30)
			h.pay(on(2026, 4, 2), h.today, 60000)
			h.today = on(2026, 4, 1)
			h.change(stop)
		}, []int64{15000, 15000, 15000, 15000, 0}},
		{"paid late and dearer, then stopped", on(2026, 2, 28), func(h *house) {
			h.today = on(2026, 3, 2)
			h.pay(on(2026, 2, 28), h.today, 64000)
			h.today = on(2026, 4, 10)
			h.change(stop)
		}, []int64{30000, 30000, 9000, -5000, 0}},
		{"another price on the way", on(2026, 6, 20), func(h *house) {
			h.today = on(2026, 4, 10)
			h.change(price(90000))
			h.today = on(2026, 6, 20)
			h.pay(h.today, h.today, 90000)
		}, []int64{10000, 10000, 10000, 20000, 20000, 20000, 7500}},
		{"a cheaper payment entered in May", on(2026, 2, 28), func(h *house) {
			h.today = on(2026, 5, 9)
			h.pay(on(2026, 2, 28), on(2026, 2, 28), 50000)
		}, []int64{30000, 20000, 5000, 5000, 5000}},
		{"paid and stopped in the same month", on(2026, 2, 10), func(h *house) {
			h.today = on(2026, 2, 10)
			h.pay(h.today, h.today, 60000)
			h.today = on(2026, 2, 20)
			h.change(stop)
		}, []int64{30000, 30000, 0}},
		{"moved to a later day before it came", on(2026, 2, 28), func(h *house) {
			h.today = on(2026, 2, 5)
			h.change(due(on(2026, 4, 20)))
		}, []int64{30000, 10000, 10000, 10000, 5000}},
		{"stopped and taken up again on the same day", on(2026, 6, 20), func(h *house) {
			h.today = on(2026, 3, 10)
			h.change(stop)
			h.change(func(b *domain.Recurring) { b.Paused = false })
		}, []int64{10000, 10000, 10000, 10000}},
		{"skipped", on(2026, 2, 28), func(h *house) {
			h.today = on(2026, 2, 27)
			h.skipped[on(2026, 2, 28)] = true
			h.change(func(*domain.Recurring) {})
		}, []int64{30000, 2308, 2308, 2308}},
		{"removed while a due day waited since a pause", on(2026, 2, 28), func(h *house) {
			h.today = on(2026, 3, 5)
			h.change(stop)
			h.today = on(2026, 5, 5)
			h.change(func(b *domain.Recurring) { b.RemovedOn = h.today })
		}, []int64{30000, 30000, 0, 0, -60000}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHouse(on(2026, 1, 2), c.due, 60000, yearly)
			c.live(h)
			h.wantMonths(t, 2026, c.month...)
		})
	}
	h := newHouse(on(2026, 1, 2), on(2027, 1, 20), 65000, yearly)
	h.wantMonths(t, 2026, 5000, 5000, 5000, 5000, 5000, 5000, 5000, 5000, 5000, 5000, 5000, 5000)
	if got := h.net(t, on(2027, 1, 1), on(2027, 2, 1), nil); got != 5000 {
		t.Errorf("the thirteenth part is %d", got)
	}
}

// A bill from before there was a history has the same part in every month, and by its days in a week.
func TestABillWithoutAHistoryIsSteady(t *testing.T) {
	bill := domain.Recurring{ID: "b", Amount: money.New(-100001, "USD"), Cadence: domain.CadenceYearly, NextDue: on(2026, 5, 9), SmoothIntoBudgets: true,
		PastAmounts: []domain.PastAmount{{Until: on(2025, 3, 17), Amount: money.New(-50000, "USD")}}}
	f, err := FundOf(bill, on(2026, 12, 31), whole)
	if err != nil {
		t.Fatal(err)
	}
	for day := on(2024, 1, 1); day.Before(on(2026, 12, 1)); day = day.AddDate(0, 1, 0) {
		amount := bill.Amount.Abs()
		if day.Before(on(2025, 3, 1)) {
			amount.Amount = 50000
		}
		want, err := SetAside(amount, bill.Cadence, day, day.AddDate(0, 1, 0))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := f.In(day, day.AddDate(0, 1, 0), nil); err != nil || got.Amount != want.Amount || got.Freed != 0 {
			t.Errorf("%s: %+v, %v, want %d", day.Format(time.DateOnly), got, err, want.Amount)
		}
	}
	if before, _ := f.In(on(2025, 3, 10), on(2025, 3, 17), nil); before.Amount != 941 { // 7/31 of $41.67
		t.Errorf("a week before the new price has %d", before.Amount)
	}
}

func TestAFundThatCannotBeCounted(t *testing.T) {
	bill := domain.Recurring{ID: "b", Amount: money.New(-60000, "XXX"), Cadence: domain.CadenceYearly, NextDue: on(2026, 5, 9), SmoothIntoBudgets: true, FirstDue: on(2026, 5, 9)}
	unknown := errors.New("no rate")
	if _, err := FundOf(bill, on(2026, 12, 31), func(money.Money) (int64, error) { return 0, unknown }); !errors.Is(err, unknown) {
		t.Errorf("a missing rate says %v", err)
	}
	bill.Amount.Amount = math.MaxInt64
	bill.History = []domain.BillVersion{{Until: on(2026, 2, 1), Amount: money.New(-1, "USD"), Cadence: domain.CadenceYearly, First: on(2026, 1, 9), Spread: true, Through: on(2026, 1, 9), LetGo: []time.Time{on(2026, 1, 9)}}}
	bill.Amount.Currency = "USD"
	if f, err := FundOf(bill, on(2026, 12, 31), whole); err == nil {
		if a, err := f.In(on(2026, 1, 1), on(2027, 1, 1), nil); err == nil && a.Amount < 0 {
			t.Errorf("an amount that cannot be held wrapped to %d", a.Amount)
		}
	}
}

// Whatever happens to a bill: days that are over count what they did, except for an entry that is dated on them, and
// when it is removed all days together count exactly what was paid.
func TestTheLawOfABill(t *testing.T) {
	first, lives := uint64(0), uint64(150)
	if text := os.Getenv("CASHFLUX_FUND_SEEDS"); text != "" { // first-count
		if _, err := fmt.Sscanf(text, "%d-%d", &first, &lives); err != nil {
			t.Fatal(err)
		}
	}
	for seed := first; seed < first+lives; seed++ {
		r := rand.New(rand.NewPCG(seed, 7))
		every := []domain.RecurringCadence{domain.CadenceYearly, domain.CadenceTwiceAYear, domain.CadenceQuarterly}[r.IntN(3)]
		begin := on(2026, time.Month(1+r.IntN(12)), 1+r.IntN(28))
		h := newHouse(begin, begin.AddDate(0, 0, r.IntN(500)), int64(1+r.IntN(100000)), every)
		log := fmt.Sprintf("seed %d: %s %d due %s added %s", seed, every, -h.bill.Amount.Amount, h.bill.NextDue.Format(time.DateOnly), begin.Format(time.DateOnly))
		seen := func() []int64 {
			var out []int64
			for day := begin.AddDate(0, 0, -40); day.Before(h.today); day = day.AddDate(0, 0, 7) {
				end := day.AddDate(0, 0, 7)
				if end.After(h.today) {
					end = h.today
				}
				out = append(out, h.net(t, day, end, nil))
			}
			return out
		}
		for range 8 {
			h.today = h.today.AddDate(0, 0, r.IntN(70))
			before := seen()
			what := h.random(r)
			log += "\n" + h.today.Format(time.DateOnly) + " " + what
			after := seen()
			for i := range before {
				if before[i] != after[i] {
					t.Fatalf("%s\nweek %d of %s went from %d to %d\n%+v", log, i, begin.AddDate(0, 0, 7*i-40).Format(time.DateOnly), before[i], after[i], h.bill)
				}
			}
		}
		h.change(func(b *domain.Recurring) { b.RemovedOn = h.today })
		paid := int64(0)
		for _, p := range h.paid {
			paid += p.amount
		}
		from, to := begin.AddDate(-1, 0, 0), h.today.AddDate(2, 0, 0)
		if got := h.net(t, from, to, nil); got != paid {
			t.Fatalf("%s\nremoved %s: counted %d of %d paid\n%+v", log, h.today.Format(time.DateOnly), got, paid, h.bill)
		}
		if home, away := h.net(t, from, to, inHome), h.net(t, from, to, func(b domain.Recurring) bool { return !inHome(b) }); home+away != paid {
			t.Fatalf("%s\nthe categories count %d and %d of %d", log, home, away, paid)
		}
	}
}

func inHome(b domain.Recurring) bool { return b.CategoryID == "home" }

func (h *house) random(r *rand.Rand) string {
	switch r.IntN(9) {
	case 0:
		minor := int64(1 + r.IntN(100000))
		h.change(func(b *domain.Recurring) { b.Amount.Amount = -minor })
		return fmt.Sprint("price ", minor)
	case 1:
		h.change(func(b *domain.Recurring) { b.Paused = !b.Paused })
		return fmt.Sprint("paused ", h.bill.Paused)
	case 2:
		h.change(func(b *domain.Recurring) { b.SmoothIntoBudgets = !b.SmoothIntoBudgets })
		return fmt.Sprint("spread ", h.bill.SmoothIntoBudgets)
	case 3:
		due := h.today.AddDate(0, 0, r.IntN(400)-30)
		h.change(func(b *domain.Recurring) { b.NextDue, b.DueDay = due, 0 })
		return "due " + due.Format(time.DateOnly)
	case 4:
		every := []domain.RecurringCadence{domain.CadenceYearly, domain.CadenceTwiceAYear, domain.CadenceQuarterly, domain.CadenceMonthly}[r.IntN(4)]
		h.change(func(b *domain.Recurring) { b.Cadence = every })
		return "every " + string(every)
	case 5:
		h.change(func(b *domain.Recurring) {
			b.CategoryID = map[string]string{"home": "car", "car": "home"}[b.CategoryID]
		})
		return "category " + h.bill.CategoryID
	case 6:
		if h.bill.Paused {
			return "nothing"
		}
		due := h.bill.NextDue
		h.skipped[due] = true
		h.change(func(*domain.Recurring) {})
		return "skipped " + due.Format(time.DateOnly)
	default:
		due := h.bill.NextDue
		if r.IntN(4) == 0 {
			due = h.bill.DueAfter(due)
		}
		if _, done := h.paid[due]; done || h.bill.Paused || h.skipped[due] {
			return "nothing"
		}
		minor := -h.bill.Amount.Amount
		if r.IntN(2) == 0 {
			minor = int64(1 + r.IntN(100000))
		}
		h.pay(due, h.today, minor)
		return fmt.Sprint("paid ", minor, " for ", due.Format(time.DateOnly))
	}
}
