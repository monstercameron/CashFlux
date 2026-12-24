// SPDX-License-Identifier: MIT

package dedupe

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// pair are two entries that may be the same, a before b.
type pair struct {
	a, b   int
	days   int
	reason Reason
}

// row is a transaction that is compared across days, with the entry it belongs to.
type row struct {
	entry int
	domain.Transaction
}

// timedRow is a transaction index paired with its calendar day, avoiding struct copies.
type timedRow struct {
	entry int
	day   time.Time
}

// alike is what the two entries of one payment have in common. The payee is empty where it does not
// matter.
type alike struct {
	account, currency string
	amount            int64
	payee             string
}

func alikeOf(t *domain.Transaction) alike {
	return alike{account: t.AccountID, currency: strings.ToUpper(t.Amount.Currency), amount: t.Amount.Amount}
}

func dayOf(t domain.Transaction) time.Time { return dateutil.CalendarDayUTC(t.Date) }

func daysApart(a, b domain.Transaction) int {
	days := dateutil.DaysBetween(dayOf(a), dayOf(b))
	return max(days, -days)
}

// near returns the pairs of a row on the left and one on the right that are alike, with at most Near
// days between them.
func near(left, right map[alike][]row, reason Reason) []pair {
	type timed struct {
		r   row
		day time.Time
	}
	var out []pair
	for key, mine := range left {
		src := right[key]
		if len(src) == 0 {
			continue
		}
		theirs := make([]timed, len(src))
		for i, r := range src {
			theirs[i] = timed{r: r, day: dayOf(r.Transaction)}
		}
		slices.SortFunc(theirs, func(x, y timed) int { return cmp.Or(x.day.Compare(y.day), x.r.entry-y.r.entry) })
		for _, l := range mine {
			lDay := dayOf(l.Transaction)
			first, last := lDay.AddDate(0, 0, -Near), lDay.AddDate(0, 0, Near)
			from, _ := slices.BinarySearchFunc(theirs, first, func(r timed, day time.Time) int { return r.day.Compare(day) })
			for _, r := range theirs[from:] {
				if r.day.After(last) {
					break
				}
				days := dateutil.DaysBetween(lDay, r.day)
				out = append(out, pair{a: min(l.entry, r.r.entry), b: max(l.entry, r.r.entry), days: max(days, -days), reason: reason})
			}
		}
	}
	return nearestFirst(out)
}

func nearTimed(left, right map[alike][]timedRow, reason Reason) []pair {
	var out []pair
	for key, mine := range left {
		theirs := right[key]
		if len(theirs) == 0 {
			continue
		}
		slices.SortFunc(theirs, func(x, y timedRow) int { return cmp.Or(x.day.Compare(y.day), x.entry-y.entry) })
		for _, l := range mine {
			first, last := l.day.AddDate(0, 0, -Near), l.day.AddDate(0, 0, Near)
			from, _ := slices.BinarySearchFunc(theirs, first, func(r timedRow, day time.Time) int { return r.day.Compare(day) })
			for _, r := range theirs[from:] {
				if r.day.After(last) {
					break
				}
				days := dateutil.DaysBetween(l.day, r.day)
				out = append(out, pair{a: min(l.entry, r.entry), b: max(l.entry, r.entry), days: max(days, -days), reason: reason})
			}
		}
	}
	return nearestFirst(out)
}

// nearestFirst sorts pairs so that each entry is taken with the nearest one.
func nearestFirst(pairs []pair) []pair {
	slices.SortFunc(pairs, func(x, y pair) int { return cmp.Or(x.days-y.days, x.a-y.a, x.b-y.b) })
	return pairs
}

// payeeDays pairs entries of one payee that somebody wrote down with those only a file knows, on two
// days. On one day they are a group already.
func (f *finder) payeeDays() []pair {
	written, file := map[alike][]timedRow{}, map[alike][]timedRow{}
	for i := range f.entries {
		e := &f.entries[i]
		if e.To != nil {
			continue
		}
		key := f.withPayee(i)
		switch {
		case onlyFile(e.From):
			file[key] = append(file[key], timedRow{i, dayOf(e.From)})
		case waits(e.From):
			written[key] = append(written[key], timedRow{i, dayOf(e.From)})
		}
	}
	pairs := nearTimed(written, file, Days)
	for i, p := range pairs {
		if byBill(f.entries[p.a].From) || byBill(f.entries[p.b].From) {
			pairs[i].reason = BillDays
		}
	}
	return slices.DeleteFunc(pairs, func(p pair) bool { return p.days == 0 })
}

// billDays pairs what a bill added with an entry of a file, which often has another name for it.
func (f *finder) billDays() []pair {
	bills, file := map[alike][]timedRow{}, map[alike][]timedRow{}
	for i := range f.entries {
		e := &f.entries[i]
		key := alikeOf(&e.From)
		switch {
		case e.To != nil:
		case byBill(e.From):
			bills[key] = append(bills[key], timedRow{i, dayOf(e.From)})
		case onlyFile(e.From):
			file[key] = append(file[key], timedRow{i, dayOf(e.From)})
		}
	}
	return nearTimed(bills, file, BillDays)
}

// transfers pairs transfers that move the same between the same accounts.
func (f *finder) transfers() []pair {
	type move struct{ from, to alike }
	byMove := map[move][]int{}
	for i := range f.entries {
		e := &f.entries[i]
		if e.To != nil {
			key := move{alikeOf(&e.From), alikeOf(e.To)}
			byMove[key] = append(byMove[key], i)
		}
	}
	var out []pair
	for _, same := range byMove {
		for at, a := range same {
			for _, b := range same[at+1:] {
				x, y := f.entries[a], f.entries[b]
				days := daysApart(x.From, y.From)
				if days > Near {
					break // they are in the order of these days
				}
				if !listedTwice(x.From, y.From) && !listedTwice(*x.To, *y.To) {
					out = append(out, pair{a: a, b: b, days: days, reason: Transfers})
				}
			}
		}
	}
	return nearestFirst(out)
}

// transferAndFile pairs a transfer with an entry of a file that has the amount of one of its sides.
func (f *finder) transferAndFile() []pair {
	sides, file := map[alike][]timedRow{}, map[alike][]timedRow{}
	for i := range f.entries {
		e := &f.entries[i]
		if e.To == nil {
			if onlyFile(e.From) {
				file[alikeOf(&e.From)] = append(file[alikeOf(&e.From)], timedRow{i, dayOf(e.From)})
			}
			continue
		}
		sides[alikeOf(&e.From)] = append(sides[alikeOf(&e.From)], timedRow{i, dayOf(e.From)})
		sides[alikeOf(e.To)] = append(sides[alikeOf(e.To)], timedRow{i, dayOf(*e.To)})
	}
	return slices.DeleteFunc(nearTimed(sides, file, TransferAndFile), func(p pair) bool {
		transfer, entry := f.entries[p.a], f.entries[p.b]
		if transfer.To == nil {
			transfer, entry = entry, transfer
		}
		return slices.ContainsFunc(transfer.Rows(), func(t domain.Transaction) bool {
			return t.AccountID == entry.From.AccountID && listedTwice(t, entry.From)
		})
	})
}

// listedTwice reports whether banks listed two payments on two days, so that both are real.
func listedTwice(a, b domain.Transaction) bool {
	return FromFile(a) && FromFile(b) && daysApart(a, b) > 0
}
