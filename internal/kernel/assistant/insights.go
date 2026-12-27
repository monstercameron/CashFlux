// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/flagverdict"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/spendpattern"
)

const (
	keyVerdicts = "cashflux:flag-verdicts"

	// usualMonths is how many whole months make the usual amount of a category.
	usualMonths = 3
	// leastUsual is the usual amount below which a change is noise, in the smallest unit, and a change
	// counts from the half of the usual amount on.
	leastUsual = 10_00
	// mostPurchases is how many payments can explain a difference.
	mostPurchases = 3
	// paydayDays is how many days after an income belong to it.
	paydayDays = 3
)

// ask reads the household's records and answers a question from them.
func ask[T any](ctx context.Context, s service, answer func(*books) (T, error)) (T, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		b, err := readBooks(r, s.k.Now())
		if err != nil {
			var none T
			return none, err
		}
		return answer(b)
	})
}

func (s service) do(ctx context.Context, name string, needs kernel.Access, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "assistant." + name, Needs: needs, Plan: plan})
}

func (s service) Insights(ctx context.Context) (Insights, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Insights, error) {
		b, empty, err := readInsightsBooks(r, s.k.Now())
		if err != nil {
			return Insights{}, err
		}
		out := Insights{Today: b.Today, Empty: empty, CanEdit: s.k.Allows(kernel.EditRecords)}
		if out.Month, err = b.month(); err != nil {
			return out, err
		}
		found, err := b.findings()
		if err != nil {
			return out, err
		}
		out.Findings, out.Unchecked = found.list, found.unchecked
		if out.Shifts, err = b.shifts(); err != nil {
			return out, err
		}
		out.Habits, err = b.habits()
		return out, err
	})
}

// byRoot returns what was spent by main category.
func (b *books) byRoot(days lookback.Period) ([]lookback.Row, error) {
	roots := categorytree.Roots(b.categories)
	return b.spent.Rows(days, lookback.Out, lookback.ByCategory(func(id string) string { return roots[id] }))
}

// perRoot is byRoot as a map, with only what has an exchange rate.
func (b *books) perRoot(days lookback.Period) (map[string]money.Money, []string, error) {
	rows, err := b.byRoot(days)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]money.Money{}
	for _, row := range rows {
		if row.NoRate == "" {
			out[row.Key] = row.Amount
		}
	}
	return out, lookback.Currencies(rows), nil
}

// sofar is this month up to today, and whether that is all of it.
func (b *books) sofar() (days lookback.Period, whole bool) {
	month := lookback.Month(b.Today)
	return month.Until(b.Today), month.To.Equal(b.Today)
}

func (b *books) month() (Month, error) {
	days, whole := b.sofar()
	earlier := days.MonthsBack(1, whole)
	out := Month{Before: earlier.To, Difference: money.Zero(b.Rates.Base)}
	spent, _, err := b.spentOn("", days)
	if err != nil {
		return out, err
	}
	out.Spent = spent
	before, n, err := b.spentOn("", earlier)
	if err != nil {
		return out, err
	}
	out.BeforeMissing = before.Missing
	if n == 0 || !before.Complete() || !spent.Complete() {
		return out, err
	}
	if out.Compared, out.Difference, err = compare(before.Amount, spent.Amount); err != nil {
		return out, err
	}
	now, err := b.byRoot(days)
	if err != nil {
		return out, err
	}
	was, err := b.byRoot(earlier)
	if err != nil {
		return out, err
	}
	changes, err := lookback.Changes(now, was)
	if err != nil {
		return out, err
	}
	var most int64
	for _, change := range changes {
		way, by, err := compare(change.Before, change.Amount)
		if err != nil {
			return out, err
		}
		if name := b.names[change.Key]; name != "" && by.Amount > most {
			most, out.Mover, out.MoverCompared = by.Amount, name, way
		}
	}
	return out, nil
}

func (b *books) verdicts() (flagverdict.Memory, error) {
	raw, _, err := kernel.Value(b.r, kernel.SettingValues, keyVerdicts)
	return flagverdict.Load(raw), err
}

// judged says from which month on the amounts of a category are the usual ones, zero for always, and
// which months count for nothing.
func (b *books) judged(memory flagverdict.Memory, category domain.Category) (from time.Time, skip map[time.Time]bool) {
	skip = map[time.Time]bool{}
	for _, record := range memory.Records {
		// Earlier versions wrote down the name; only match by name when Subject is not a known category ID.
		_, knownID := b.names[record.Subject]
		if record.Subject != category.ID && (knownID || record.Subject != category.Name) {
			continue
		}
		month := dateutil.MonthStart(dateutil.RecordedDay(record.At, b.now))
		switch record.Verdict {
		case flagverdict.OneTime:
			skip[month] = true
		case flagverdict.Expected, flagverdict.NewNormal:
			if month.After(from) {
				from = month
			}
		}
	}
	return from, skip
}

// shifts compares this month with the same days of the whole months before, by main category.
func (b *books) shifts() ([]Shift, error) {
	days, whole := b.sofar()
	first, any := b.first()
	memory, err := b.verdicts()
	if err != nil || !any {
		return nil, err
	}
	now, missing, err := b.perRoot(days)
	if err != nil {
		return nil, err
	}
	past := map[time.Time]map[string]money.Money{}
	for i := 1; i <= usualMonths; i++ {
		earlier := days.MonthsBack(i, whole)
		if dateutil.MonthStart(first).After(earlier.From) || first.Day() > 1 && dateutil.MonthStart(first).Equal(earlier.From) {
			continue // the household did not write down all of that month
		}
		var pastMissing []string
		if past[earlier.From], pastMissing, err = b.perRoot(earlier); err != nil {
			return nil, err
		}
		missing = append(missing, pastMissing...)
	}
	slices.Sort(missing)
	missing = slices.Compact(missing)
	if len(past) < usualMonths {
		return nil, nil
	}
	var out []Shift
	for _, category := range b.categories {
		from, skip := b.judged(memory, category)
		if skip[days.From] || from.Equal(days.From) {
			continue
		}
		var sum, n int64
		for month, spent := range past {
			if month.Before(from) || skip[month] {
				continue
			}
			if sum, err = money.Add(sum, spent[category.ID].Amount); err != nil {
				return nil, err
			}
			n++
		}
		if n == 0 {
			continue
		}
		shift, ok, err := b.shift(category, now[category.ID].Amount, sum, n, days)
		if err != nil {
			return nil, err
		}
		if ok {
			shift.Spent.Missing = missing
			out = append(out, shift)
		}
	}
	slices.SortFunc(out, func(x, y Shift) int {
		return cmp.Or(cmp.Compare(y.Difference.Amount, x.Difference.Amount), cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
	return out, nil
}

// shift says how far a category is from its usual amount, which is sum over n months. It is false when
// that is less than half of it.
func (b *books) shift(category domain.Category, now, sum, n int64, days lookback.Period) (Shift, bool, error) {
	usual, err := money.MulDiv(sum, 1, n, money.RoundHalfEven)
	if err != nil {
		return Shift{}, false, err
	}
	way, by, err := compare(money.New(usual, b.Rates.Base), money.New(now, b.Rates.Base))
	if err != nil || usual < leastUsual || by.Amount < usual/2+usual%2 {
		return Shift{}, false, err
	}
	out := Shift{ID: verdictKey(category.ID, days.From), CategoryID: category.ID, Name: category.Name, Compared: way, Difference: by,
		Usual: money.New(usual, b.Rates.Base), Spent: kernel.Total{Amount: money.New(now, b.Rates.Base)}, From: days.From, To: days.To}
	if way == More {
		out.Purchases, err = b.purchases(category.ID, by, days)
	}
	return out, true, err
}

func verdictKey(categoryID string, month time.Time) string {
	return categoryID + "|" + month.Format("2006-01")
}

// purchases is the smallest number of payments of a category that make up more than half of an amount,
// 0 when that takes more than three.
func (b *books) purchases(categoryID string, of money.Money, days lookback.Period) (int, error) {
	inside := categorytree.Descendants(b.categories, categoryID)
	inside[categoryID] = true
	book, err := b.spent.Of(lookback.Asked{From: days.From, To: days.To, Line: inCategories(inside)})
	if err != nil {
		return 0, err
	}
	rows, err := book.Rows(days, lookback.Out, lookback.ByTransaction())
	if err != nil {
		return 0, err
	}
	var sum int64
	for i, row := range rows[:min(len(rows), mostPurchases)] {
		if row.NoRate != "" {
			break
		}
		if sum, err = money.Add(sum, row.Amount.Amount); err != nil {
			return 0, err
		}
		if sum > of.Amount/2 {
			return i + 1, nil
		}
	}
	return 0, nil
}

// habits says what held in each of the last three whole months.
func (b *books) habits() ([]Fact, error) {
	month := dateutil.MonthStart(b.Today)
	days := lookback.Period{From: dateutil.AddMonths(month, -usualMonths), To: month.AddDate(0, 0, -1)}
	first, any := b.first()
	if !any || first.After(days.From.AddDate(0, 0, paydayDays)) {
		return nil, nil
	}
	rows, err := b.spent.Rows(days, lookback.Out, lookback.Whole(func(t domain.Transaction, _ counted.Line) string {
		return dateutil.CalendarDayUTC(t.Date).Format(time.DateOnly)
	}))
	if err != nil {
		return nil, err
	}
	spent := map[string]int64{}
	for _, row := range rows {
		if row.NoRate == "" {
			spent[row.Key] = row.Amount.Amount
		}
	}
	var each []spendpattern.Day
	for day := days.From; !day.After(days.To); day = day.AddDate(0, 0, 1) {
		each = append(each, spendpattern.Day{Date: day, Minor: spent[day.Format(time.DateOnly)]})
	}
	var paydays []time.Time
	for _, entry := range b.spent.Entries(lookback.Period{From: days.From.AddDate(0, 0, -paydayDays), To: days.To}, lookback.In) {
		paydays = append(paydays, dateutil.CalendarDayUTC(entry.Transaction.Date))
	}
	var out []Fact
	for _, habit := range []struct {
		kind   FactKind
		inside func(time.Time) bool
	}{{HabitWeekend, spendpattern.IsWeekend}, {HabitPayday, spendpattern.WithinDaysAfter(paydays, paydayDays)}} {
		inside, outside := spendpattern.SplitBy(each, habit.inside)
		f := spendpattern.Compare(inside, outside, spendpattern.MonthKey)
		if f.Holds() && f.Periods == usualMonths && f.PeriodsHeld == usualMonths {
			out = append(out, Fact{Kind: habit.kind, Amount: money.New(f.ExtraPerDayMinor(), b.Rates.Base)})
		}
	}
	return out, nil
}

func (s service) Dismiss(ctx context.Context, findingID string) (kernel.Receipt, error) {
	return s.do(ctx, "dismiss", kernel.EditRecords, func(tx *kernel.Tx) error {
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		all, err := b.findings()
		if err != nil {
			return err
		}
		var ids []string
		for _, f := range all.list {
			for _, each := range append(slices.Clone(f.Each), f) {
				if f.ID == findingID || each.ID == findingID {
					ids = append(ids, each.ID)
				}
			}
		}
		if len(ids) == 0 {
			return nil // it is hidden already, or settled
		}
		settings, err := hints(tx)
		if err != nil {
			return err
		}
		return keep(tx, kernel.SettingValues, keySmart, settings.DismissAll(ids))
	})
}

func (s service) Judge(ctx context.Context, shiftID string, verdict Verdict) (kernel.Receipt, error) {
	said, ok := map[Verdict]flagverdict.Verdict{OneTime: flagverdict.OneTime, Expected: flagverdict.Expected}[verdict]
	if !ok {
		return kernel.Receipt{}, kernel.ErrInvalid
	}
	return s.do(ctx, "judge", kernel.EditRecords, func(tx *kernel.Tx) error {
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		memory, err := b.verdicts()
		if err != nil {
			return err
		}
		if record, done := memory.For(shiftID); done && record.Verdict == said {
			return nil
		}
		at := slices.IndexFunc(b.categories, func(c domain.Category) bool { return verdictKey(c.ID, dateutil.MonthStart(b.Today)) == shiftID })
		if at < 0 {
			return notFound(kernel.Categories, shiftID)
		}
		memory = memory.Record(flagverdict.Record{Key: shiftID, Subject: b.categories[at].ID, Verdict: said, At: tx.Now()})
		return kernel.SetValue(tx, kernel.SettingValues, keyVerdicts, memory.Marshal())
	})
}
