// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package planning

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// MadeUp answers with made-up records, so that a test can put the page into every state.
//
// 30 days of cash last, 60 go below the amount to keep, and 90 run out and leave a currency out.
func MadeUp() planning.API {
	return &example{undated: "house", plans: []planning.PlanDraft{
		{ID: "leave", Name: "A year of parental leave, with half of one salary and no savings", StartsWith: planning.StartHousehold, From: date(2027, 2, 1), To: date(2028, 1, 1),
			Monthly: usd(1_900_00), Spends: true, Once: []planning.Once{{ID: "pram", Name: "Pram, cot and car seat", Amount: usd(1_450_00), GoesOut: true, Day: date(2027, 3, 12)}}},
		{ID: "cafe", Name: "Open a café", StartsWith: planning.StartAmount, Amount: usd(18_000_00), From: date(2027, 1, 1), To: date(2028, 6, 1), Monthly: usd(1_250_00), Spends: true,
			Once: []planning.Once{{ID: "loan", Name: "Family loan", Amount: usd(2_000_00), Day: date(2027, 9, 1)}}},
		{ID: "car", Name: "Replace the car", StartsWith: planning.StartAmount, Amount: usd(6_400_00), From: date(2027, 1, 1), To: date(2027, 12, 1), Monthly: usd(450_00),
			Once: []planning.Once{{ID: "buy", Name: "Used estate car", Amount: usd(8_900_00), GoesOut: true, Day: date(2027, 5, 4)}}},
		{ID: "house", Name: "Down payment", StartsWith: planning.StartAmount, Amount: usd(1_250_000_00), From: today, To: date(2029, 11, 1), Monthly: usd(2_400_00), Growth: pointer(300), Return: pointer(400)},
	}, saved: planning.Assumptions{Year: pointer(2051), Added: usd(9_600_00), Spent: usd(52_000_00), Return: pointer(700), Inflation: pointer(300)}}
}

type example struct {
	mu      sync.Mutex
	commits *rx.Signal[uint64] // what the kernel would raise after a command
	plans   []planning.PlanDraft
	undated string
	saved   planning.Assumptions
}

var today = date(2026, 12, 22)

const (
	exampleKept  = 640_00
	exampleGoals = 300_00
	exampleWorth = 48_210_00
	exampleSpent = 4_560_00
	exampleSaved = 86_400_00
)

func date(year, month, day int) time.Time {
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

func usd(cents int64) *money.Money   { return &money.Money{Amount: cents, Currency: "USD"} }
func total(cents int64) kernel.Total { return kernel.Total{Amount: *usd(cents)} }
func pointer(n int) *int             { return &n }

func at(day time.Time, cents int64) planning.DayAmount {
	return planning.DayAmount{Day: day, Amount: *usd(cents)}
}

// typed reads an amount to try, nil when there is none.
func typed(text string) *money.Money {
	if cents, err := money.ParseMinor(text, 2); err == nil && cents > 0 {
		return usd(cents)
	}
	return nil
}

// open locks the memory for an answer and remembers whom to tell about changes.
func (e *example) open(ctx context.Context) (done func()) {
	e.mu.Lock()
	e.commits = design.Use(ctx).Commits
	return e.mu.Unlock
}

// change runs a command on the memory and lets the page read again. The receipt is empty: there is
// nothing the kernel could undo.
func (e *example) change(edit func()) (kernel.Receipt, error) {
	e.mu.Lock()
	edit()
	commits := e.commits
	e.mu.Unlock()
	if commits != nil {
		commits.Update(func(n uint64) uint64 { return n + 1 })
	}
	return kernel.Receipt{}, nil
}

func (e *example) Cash(ctx context.Context, days int) (planning.Cash, error) {
	defer e.open(ctx)()
	if days != 30 && days != 90 {
		days = 60
	}
	due := func(id, name string, day time.Time, cents int64) planning.CashMove {
		return planning.CashMove{ItemID: id, Name: name, Day: day, Overdue: day.Before(today), Amount: *usd(cents)}
	}
	moves := []planning.CashMove{
		due("power", "Electricity and gas", date(2026, 12, 15), -142_30), due("net", "Internet and phone", date(2026, 12, 28), -96_00),
		due("rent", "Rent", date(2027, 1, 1), -1_850_00), due("pay", "Paycheck", date(2027, 1, 5), 2_400_00),
		due("insurance", "Car insurance for the whole year, both cars", date(2027, 1, 12), -1_148_60),
		due("rent", "Rent", date(2027, 2, 1), -1_850_00), due("tax", "Property tax", date(2027, 2, 3), -2_480_00), due("pay", "Paycheck", date(2027, 2, 5), 2_400_00),
		due("rent", "Rent", date(2027, 3, 1), -1_850_00), {TransactionID: "trip", Name: "Flights for the family trip", Day: date(2027, 3, 2), Amount: *usd(-3_900_00)},
	}
	cents, before := int64(5_920_45), at(date(2027, 1, 5), 3_832_15)
	c := planning.Cash{Today: today, CanEdit: true, State: planning.CashLasts, To: today.AddDate(0, 0, days), Keep: usd(1_000_00), Everyday: usd(1_380_00),
		Start: total(cents), In: total(0), Out: total(0), Payday: &before}
	if days == 90 {
		c.Missing = []string{"CHF"}
	}
	moves = slices.DeleteFunc(moves, func(m planning.CashMove) bool { return m.Day.After(c.To) })
	for day, next := today, 0; !day.After(c.To); day = day.AddDate(0, 0, 1) {
		for ; next < len(moves) && !moves[next].Day.After(day); next++ {
			cents += moves[next].Amount.Amount
			c.In.Amount.Amount += max(moves[next].Amount.Amount, 0)
			c.Out.Amount.Amount += max(-moves[next].Amount.Amount, 0)
		}
		c.Days = append(c.Days, at(day, cents))
		if len(c.Days) == 1 || cents < c.Low.Amount.Amount {
			c.Low = at(day, cents)
		}
		if cents < 0 && c.State != planning.CashRunsOut {
			c.State, c.Trouble = planning.CashRunsOut, at(day, -cents)
		} else if cents < c.Keep.Amount && c.State == planning.CashLasts {
			c.State, c.Trouble = planning.CashBelowKeep, at(day, cents)
		}
	}
	c.End = *usd(cents)
	c.DueToday, c.Tonight = *usd(-142_30), c.Days[0].Amount
	c.Span, c.WithEveryday = days, usd(cents-int64(days)*46_00)
	c.Daily = &planning.Daily{State: planning.DailyFree, Amount: *usd(149_40), Day: date(2027, 1, 4), Goals: *usd(740_00)}
	if c.State != planning.CashLasts {
		c.Daily = &planning.Daily{State: planning.DailyShort, Amount: *usd(0), Day: c.Trouble.Day, Short: usd(246_00), Goals: *usd(740_00)}
	}
	c.Moves = slices.Clone(moves)
	slices.SortStableFunc(moves, func(a, b planning.CashMove) int { return cmp.Compare(b.Amount.Abs().Amount, a.Amount.Abs().Amount) })
	for _, move := range moves {
		if n := len(c.Grouped); n > 0 && move.ItemID != "" && c.Grouped[n-1].ItemID == move.ItemID {
			c.Grouped[n-1].Days = append(c.Grouped[n-1].Days, move.Day)
			continue
		}
		c.Grouped = append(c.Grouped, planning.CashGroup{ItemID: move.ItemID, TransactionID: move.TransactionID, Name: move.Name, Amount: move.Amount, Days: []time.Time{move.Day}, Overdue: move.Overdue})
	}
	for _, group := range c.Grouped[min(5, len(c.Grouped)):] {
		sum := &c.Others.Out
		if group.Amount.IsPositive() {
			sum = &c.Others.In
		}
		if *sum == nil {
			*sum = &planning.CashSum{Amount: *usd(0)}
		}
		(*sum).Count += len(group.Days)
		(*sum).Amount.Amount += group.Amount.Amount * int64(len(group.Days))
	}
	c.Grouped = c.Grouped[:min(5, len(c.Grouped))]
	for i, day := range c.Days {
		c.DaysWithEveryday = append(c.DaysWithEveryday, at(day.Day, day.Amount.Amount-int64(i)*46_00))
	}
	for i, day := range c.DaysWithEveryday {
		if i == 0 || day.Amount.Amount < c.LowWithEveryday.Amount.Amount {
			low := day
			c.LowWithEveryday = &low
		}
		if c.State != planning.CashRunsOut && c.EverydayRunsOut == nil && day.Amount.IsNegative() {
			c.EverydayRunsOut = &planning.DayAmount{Day: day.Day, Amount: *usd(-day.Amount.Amount)}
		}
	}
	return c, nil
}

func examplePace() *planning.Pace {
	return &planning.Pace{Kept: *usd(exampleKept), Before: *usd(exampleKept), Income: *usd(exampleKept + exampleSpent), Goals: usd(exampleGoals),
		Months: []planning.DayAmount{at(date(2026, 9, 30), 910_00), at(date(2026, 10, 31), 772_00), at(date(2026, 11, 30), 238_00)}}
}

func (e *example) Purchase(ctx context.Context, try planning.PurchaseTry) (planning.Purchase, error) {
	cash, _ := e.Cash(ctx, 60)
	defer e.open(ctx)()
	const free, monthly = 1_284_00, exampleKept - exampleGoals
	b := planning.Purchase{Today: today, CanEdit: true, State: planning.PurchaseNoPrice, Price: typed(try.Price), Until: date(2026, 12, 31), Free: total(free), Pace: examplePace()}
	ahead := int64(0)
	for i := 1; i <= 24; i++ {
		b.Months = append(b.Months, date(2026, 12+i, 1))
		if b.Months[i-1].Equal(try.Month) {
			ahead, b.Month = int64(i), try.Month
		}
	}
	if b.Price == nil {
		return b, nil
	}
	if ahead == 0 {
		b.Ahead = &planning.Ahead{Start: cash.Start.Amount, Days: cash.Days, Low: cash.Low, Moves: cash.Moves}
		for _, day := range cash.Days {
			b.Ahead.After = append(b.Ahead.After, at(day.Day, day.Amount.Amount-b.Price.Amount))
		}
		b.Ahead.Low.Amount.Amount -= b.Price.Amount
	}
	line := func(kind planning.LineKind, cents int64) {
		b.Lines = append(b.Lines, planning.Line{Kind: kind, Months: int(ahead), Amount: *usd(cents)})
	}
	line(planning.LineFree, free)
	if ahead > 0 {
		line(planning.LineUsual, ahead*exampleKept)
		line(planning.LineGoals, -ahead*exampleGoals)
		line(planning.LineHave, free+ahead*monthly)
	}
	line(planning.LinePrice, -b.Price.Amount)
	left, need := free+ahead*monthly-b.Price.Amount, (b.Price.Amount-free+monthly-1)/monthly
	b.Left, b.Short = *usd(max(left, 0)), *usd(max(-left, 0))
	switch {
	case left >= 0:
		b.State = planning.PurchaseFits
		line(planning.LineLeft, left)
		return b, nil
	case need > 600:
		b.State, b.Stuck = planning.PurchaseNever, planning.StuckLong
	default:
		b.State, b.By = planning.PurchaseLater, date(2026, 12+int(need), 1)
	}
	line(planning.LineMissing, -left)
	return b, nil
}

func (e *example) Year(ctx context.Context, less string) (planning.Year, error) {
	defer e.open(ctx)()
	y := planning.Year{Today: today, CanEdit: true, State: planning.YearUp, Now: total(exampleWorth), Change: *usd(12 * exampleKept), Inflation: 300, Pace: examplePace()}
	for i, dollars := range []int64{39_480, 40_015, 40_722, 39_140, 40_310, 41_905, 43_260, 44_018, 45_700, 46_610, 47_382, 47_620} {
		y.Past = append(y.Past, at(date(2026, i+1, 0), dollars*100))
	}
	y.Past = append(y.Past, at(today, exampleWorth))
	y.Usual = course(date(2027, 1, 1), 12, exampleWorth, exampleKept)
	y.End = y.Usual[11]
	end := y.End
	if try := typed(less); try != nil {
		y.Tried = &planning.Tried{Less: *try}
		if try.Amount > exampleSpent {
			y.Tried.Less, y.Tried.Most = *usd(exampleSpent), usd(exampleSpent)
		}
		y.Tried.Days = course(date(2027, 1, 1), 12, exampleWorth, exampleKept+y.Tried.Less.Amount)
		y.Tried.End, y.Tried.More = y.Tried.Days[11], *usd(12 * y.Tried.Less.Amount)
		end = y.Tried.End
	}
	y.Real = usd(end.Amount.Amount * 100 / 103)
	for _, draft := range e.plans {
		y.Plans = append(y.Plans, e.play(draft).PlanRow)
	}
	slices.SortFunc(y.Plans, func(a, b planning.PlanRow) int { return strings.Compare(a.Name, b.Name) })
	return y, nil
}

// course goes on with the same amount each month.
func course(from time.Time, months int, start, monthly int64) []planning.DayAmount {
	out := make([]planning.DayAmount, months)
	for i := range out {
		out[i] = at(date(from.Year(), int(from.Month())+i+1, 0), start+int64(i+1)*monthly)
	}
	return out
}
