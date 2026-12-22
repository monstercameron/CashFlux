// SPDX-License-Identifier: MIT

package debt

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
func Example() debt.API {
	return &example{today: date(2026, 12, 22), extra: 200_00, by: debt.ByRate, records: []record{
		{id: "sapphire", name: "Sapphire Card", kind: card, owed: 2_900_00, rate: 2499, minimum: 90_00, day: 5},
		{id: "everyday", name: "Everyday Card", kind: card, owed: 240_00, rate: 1999, minimum: 25_00, day: 12},
		{id: "car", name: "Car loan", kind: loan, owed: 16_200_00, rate: 740, minimum: 620_00, day: 20},
		{id: "student", name: "Student loan of the first two years at the university", kind: loan, owed: 31_150_00, rate: 550, minimum: 420_00, day: 28},
		{id: "family", name: "Family loan", kind: loan, owed: 5_600_00, minimum: 200_00},
		{id: "mortgage", name: "Mortgage", kind: loan, owed: 213_480_00, rate: 610, minimum: 1_410_00, day: 1, out: debt.Mortgage},
		{id: "checking", name: "Joint checking", owed: 64_10, out: debt.Overdrawn},
		{id: "travel", name: "Travel Card", kind: card, owed: 85_00, minimum: 25_00, out: debt.RateMissing},
		{id: "swiss", name: "Loan in Switzerland", kind: loan, owed: 4_300_00, currency: "CHF", rate: 390, minimum: 150_00, out: debt.ExchangeMissing},
		{id: "brother", name: "Loan of a relative", kind: loan, owed: 1_250_00, out: debt.LeftOut},
	}}
}

const (
	card = "card"
	loan = "loan"
)

// record is a debt. rate is in hundredths of a percent.
type record struct {
	id, name, kind, currency string
	owed, rate, minimum      int64
	day                      int
	out                      debt.Reason
}

func (r record) amount(minor int64) money.Money { return money.New(minor, cmp.Or(r.currency, "USD")) }

type example struct {
	mu      sync.Mutex
	today   time.Time
	extra   int64
	by      debt.Order
	stamp   int
	records []record
}

func date(year, month, day int) time.Time {
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

func usd(minor int64) money.Money { return money.New(minor, "USD") }

// inPlan returns the debts of the plan in an order.
func (e *example) inPlan(by debt.Order) []record {
	in := slices.DeleteFunc(slices.Clone(e.records), func(r record) bool { return r.out != "" })
	slices.SortStableFunc(in, func(a, b record) int {
		if by == debt.ByBalance {
			return cmp.Compare(a.owed, b.owed)
		}
		return cmp.Compare(b.rate, a.rate)
	})
	return in
}

// course is what paying leads to: the month each debt is gone, what the first payment on it was, and
// all interest.
type course struct {
	ends     bool
	last     int
	done     map[string]int
	paid     map[string]int64
	interest int64
	first    int64
}

// pay runs a plan. With share, what a debt no longer needs goes to the next one.
func pay(in []record, extra int64, share bool) course {
	c := course{done: map[string]int{}, paid: map[string]int64{}}
	owed := make([]int64, len(in))
	budget := extra
	for i, r := range in {
		owed[i], budget = r.owed, budget+r.minimum
	}
	for month := 1; month <= 1200 && len(c.done) < len(in); month++ {
		left := budget
		put := func(i int, most int64) {
			paid := min(most, owed[i])
			owed[i] -= paid
			left -= paid
			if month == 1 {
				c.paid[in[i].id] += paid
			}
		}
		for i, r := range in {
			added := (owed[i]*r.rate + 60_000) / 120_000
			owed[i] += added
			c.interest += added
			if month == 1 {
				c.first += added
			}
			put(i, r.minimum)
		}
		for i, r := range in {
			if share {
				put(i, left)
			}
			if _, gone := c.done[r.id]; owed[i] == 0 && !gone {
				c.done[r.id], c.last = month, month
			}
		}
	}
	c.ends = len(c.done) == len(in)
	return c
}

// month is a day in the k-th month of payments.
func (e *example) month(k int) time.Time { return date(e.today.Year(), int(e.today.Month())+k, 15) }

// stop compares an extra amount with paying each debt by itself.
func (e *example) stop(in []record, extra int64) debt.Stop {
	with, alone := pay(in, extra, true), pay(in, 0, false)
	out := debt.Stop{Extra: usd(extra), Effect: debt.Same, Saves: usd(0)}
	if !with.ends {
		out.Effect = debt.Still
		return out
	}
	out.Done = e.month(with.last)
	switch sooner := alone.last - with.last; {
	case !alone.ends:
		out.Effect = debt.Ends
		return out
	case sooner > 0:
		out.Effect, out.By = debt.Sooner, debt.Span{Years: sooner / 12, Months: sooner % 12}
	case alone.interest > with.interest:
		out.Effect = debt.Cheaper
	}
	out.Saves = usd(alone.interest - with.interest)
	return out
}

func (e *example) Frame(context.Context) (debt.Frame, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	frame := debt.Frame{CanEdit: true, HasDebts: true, HasLoans: true, HasCards: true, Currency: "USD", Members: []debt.Member{{ID: "robin", Name: "Robin"}, {ID: "kim", Name: "Kim"}}}
	for _, r := range e.inPlan(e.by) {
		frame.Planned = append(frame.Planned, debt.Planned{AccountID: r.id, Name: r.name, Card: r.kind == card})
	}
	return frame, nil
}

// wanted reads a view. What it cannot read is the saved plan.
func (e *example) wanted(view debt.View) (extra int64, by debt.Order) {
	extra, by = e.extra, e.by
	if typed, err := money.ParseMinor(view.Extra, 2); err == nil && typed >= 0 {
		extra = typed
	}
	if view.By == debt.ByRate || view.By == debt.ByBalance {
		by = view.By
	}
	return extra, by
}

func (e *example) Page(_ context.Context, view debt.View) (debt.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	extra, by := e.wanted(view)
	page := debt.Page{Today: e.today, CanEdit: true, Trying: extra != e.extra || by != e.by}
	page.Planned.Total.Amount, page.Outside.Total.Amount = usd(0), usd(0)
	in, how := e.inPlan(by), pay(e.inPlan(by), extra, true)
	for _, r := range in {
		row := e.row(r, how)
		page.Planned.Rows = append(page.Planned.Rows, row)
		page.Planned.Total.Amount.Amount += r.owed
	}
	for _, r := range e.records {
		switch r.out {
		case "":
			continue
		case debt.ExchangeMissing:
			page.Outside.Total.Missing = []string{r.currency}
			page.Concerns = append(page.Concerns, debt.Concern{Kind: debt.NoExchange, AccountID: r.id, Debt: r.name, Currency: r.currency})
		case debt.RateMissing:
			page.Concerns = append(page.Concerns, debt.Concern{Kind: debt.NoRate, AccountID: r.id, Debt: r.name})
			page.Outside.Total.Amount.Amount += r.owed
		case debt.LeftOut:
		default:
			page.Outside.Total.Amount.Amount += r.owed
		}
		page.Outside.Rows = append(page.Outside.Rows, e.row(r, how))
	}
	page.Plan = e.plan(in, extra, by)
	saved := pay(e.inPlan(e.by), e.extra, true)
	first := e.row(e.inPlan(e.by)[0], saved)
	page.Answer = debt.Answer{Case: debt.Pay, Next: first.Next, Monthly: page.Plan.Minimums, Done: e.month(saved.last), Count: len(in), Others: true}
	page.Answer.Monthly.Amount += e.extra
	return page, nil
}

func (e *example) plan(in []record, extra int64, by debt.Order) *debt.Plan {
	how := pay(in, extra, true)
	plan := &debt.Plan{Minimums: usd(0), Interest: usd(how.first), Chosen: e.stop(in, extra), Edit: debt.PlanEdit{Extra: usd(extra), By: by, Stamp: kernel.Stamp(strconv.Itoa(e.stamp))}}
	for _, r := range in {
		plan.Minimums.Amount += r.minimum
	}
	plan.Monthly = usd(plan.Minimums.Amount + extra)
	offers := []int64{0, 25_00, 50_00, 100_00, 150_00, 200_00, 250_00, 300_00, 400_00, 500_00, 750_00, e.extra}
	slices.Sort(offers)
	for i, offer := range slices.Compact(offers) {
		plan.Stops = append(plan.Stops, e.stop(in, offer))
		if offer <= extra {
			plan.At = i
		}
	}
	for _, order := range []debt.Order{debt.ByRate, debt.ByBalance} {
		would := pay(e.inPlan(order), extra, true)
		plan.Orders = append(plan.Orders, debt.OrderResult{By: order, Ends: would.ends, Done: e.month(would.last), Interest: usd(would.interest), Chosen: order == by})
	}
	return plan
}

func (e *example) row(r record, how course) debt.Row {
	owed := r.amount(r.owed)
	row := debt.Row{AccountID: r.id, Name: r.name, Owed: &owed, Reason: r.out, Currency: r.currency}
	if r.out == "" {
		row.Done, row.Next = e.month(how.done[r.id]), debt.Next{AccountID: r.id, Name: r.name, Amount: r.amount(how.paid[r.id])}
		if r.day > 0 {
			row.Next.Day = date(e.today.Year(), int(e.today.Month())+1, r.day)
		}
	}
	if rate, err := money.NewRate(r.rate, 10_000); err == nil && r.out != debt.RateMissing {
		row.Rate = &rate
	}
	return row
}

func (e *example) SetPlan(_ context.Context, edit debt.PlanEdit) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if string(edit.Stamp) != strconv.Itoa(e.stamp) {
		return kernel.Receipt{}, kernel.ErrConflict
	}
	e.extra, e.by, e.stamp = edit.Extra.Amount, edit.By, e.stamp+1
	return kernel.Receipt{}, nil
}

func (e *example) SetInPlan(_ context.Context, accountID string, in bool) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.records {
		if r := &e.records[i]; r.id == accountID {
			if r.out = debt.Chosen; in {
				r.out = ""
			}
			return kernel.Receipt{}, nil
		}
	}
	return kernel.Receipt{}, kernel.ErrNotFound
}

// The page does not ask for these yet.
func (e *example) Detail(context.Context, string, debt.View) (debt.Detail, error) {
	return debt.Detail{Gone: true}, nil
}
func (e *example) Combine(context.Context, debt.Offer) (debt.Combined, error) {
	return debt.Combined{}, nil
}
func (e *example) Estimate(context.Context, debt.Single) (debt.Estimate, error) {
	return debt.Estimate{}, nil
}
