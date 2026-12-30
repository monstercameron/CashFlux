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
	day   time.Time
}

// alike is what the two entries of one payment have in common. The payee is empty where it does not
// matter.
type alike struct {
	account, currency string
	amount            int64
	payee             string
}

func upperASCII(s string) string {
	for i := range len(s) {
		if b := s[i]; b >= 'a' && b <= 'z' {
			return strings.ToUpper(s)
		} else if b >= 0x80 {
			return strings.ToUpper(s)
		}
	}
	return s
}

func alikeOf(t *domain.Transaction) alike {
	return alike{account: t.AccountID, currency: upperASCII(t.Amount.Currency), amount: t.Amount.Amount}
}

func dayOf(t domain.Transaction) time.Time { return dateutil.CalendarDayUTC(t.Date) }

func daysApart(a, b domain.Transaction) int {
	days := dateutil.DaysBetween(dayOf(a), dayOf(b))
	return max(days, -days)
}

// near returns the pairs of a row on the left and one on the right that are alike, with at most Near
// days between them.
func near(left, right map[alike][]row, reason Reason) []pair {
	var out []pair
	for key, mine := range left {
		theirs := right[key]
		if len(theirs) == 0 {
			continue
		}
		slices.SortFunc(theirs, func(x, y row) int { return cmp.Or(x.day.Compare(y.day), x.entry-y.entry) })
		for _, l := range mine {
			first, last := l.day.AddDate(0, 0, -Near), l.day.AddDate(0, 0, Near)
			from, _ := slices.BinarySearchFunc(theirs, first, func(r row, day time.Time) int { return r.day.Compare(day) })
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

// keepTwice marks the transactions of Twice, of those that still have one account and amount, and returns
// how many it added.
func (f *finder) keepTwice(keep []bool) int {
	if len(f.Twice) == 0 {
		return 0
	}
	at := make(map[string]int, len(f.Transactions))
	for i := range f.Transactions {
		at[f.Transactions[i].ID] = i
	}
	added := 0
	for _, pair := range f.Twice {
		a, first := at[pair[0]]
		b, second := at[pair[1]]
		if !first || !second || alikeOf(&f.Transactions[a]) != alikeOf(&f.Transactions[b]) {
			continue
		}
		for _, i := range []int{a, b} {
			if !keep[i] {
				keep[i] = true
				added++
			}
		}
	}
	return added
}

// twice pairs the entries that two files booked for one line of the bank.
func (f *finder) twice() []pair {
	if len(f.Twice) == 0 {
		return nil
	}
	type place struct {
		entry int
		alike
	}
	of := map[string]place{}
	for i, e := range f.entries {
		of[e.ID()] = place{i, alikeOf(&e.From)}
		if e.To != nil {
			of[e.To.ID] = place{i, alikeOf(e.To)}
		}
	}
	var out []pair
	for _, ids := range f.Twice {
		a, first := of[ids[0]]
		b, second := of[ids[1]]
		if !first || !second || a.entry == b.entry || a.alike != b.alike {
			continue
		}
		reason := TwoFiles
		if x, y := f.entries[a.entry], f.entries[b.entry]; x.To != nil && y.To != nil {
			reason = Transfers
		} else if x.To != nil || y.To != nil {
			reason = TransferAndFile
		}
		out = append(out, pair{a: min(a.entry, b.entry), b: max(a.entry, b.entry), reason: reason})
	}
	return nearestFirst(out)
}

// payeeDays pairs entries of one payee that somebody wrote down with those only a file knows, on two
// days. On one day they are a group already.
func (f *finder) payeeDays() []pair {
	written, file := map[alike][]row{}, map[alike][]row{}
	for i, e := range f.entries {
		if e.To != nil {
			continue
		}
		key := f.withPayee(i)
		switch {
		case onlyFile(e.From):
			file[key] = append(file[key], row{i, f.days[i]})
		case waits(e.From):
			written[key] = append(written[key], row{i, f.days[i]})
		}
	}
	pairs := near(written, file, Days)
	for i, p := range pairs {
		if byBill(f.entries[p.a].From) || byBill(f.entries[p.b].From) {
			pairs[i].reason = BillDays
		}
	}
	return slices.DeleteFunc(pairs, func(p pair) bool { return p.days == 0 })
}

// billDays pairs what a bill added with an entry of a file, which often has another name for it.
func (f *finder) billDays() []pair {
	bills, file := map[alike][]row{}, map[alike][]row{}
	for i, e := range f.entries {
		key := alikeOf(&e.From)
		switch {
		case e.To != nil:
		case byBill(e.From):
			bills[key] = append(bills[key], row{i, f.days[i]})
		case onlyFile(e.From):
			file[key] = append(file[key], row{i, f.days[i]})
		}
	}
	return near(bills, file, BillDays)
}

// otherNames pairs what somebody wrote down with an entry of a file that is called differently, for a bank has its own
// name for many shops, and with what a bill added, unless it is known to have paid another due date. An import asks
// about the same pairs, but it can only ask about what its own device had.
func (f *finder) otherNames() []pair {
	typed, file, bills := map[alike][]row{}, map[alike][]row{}, map[alike][]row{}
	for i, e := range f.entries {
		if e.To != nil {
			continue
		}
		list := typed
		switch {
		case onlyFile(e.From):
			list = file
		case byBill(e.From):
			list = bills
		case !waits(e.From):
			continue
		}
		key := alikeOf(&e.From)
		list[key] = append(list[key], row{i, f.days[i]})
	}
	paidOther := func(p pair) bool {
		return slices.ContainsFunc([]int{p.a, p.b}, func(i int) bool {
			_, paid := f.bills[f.entries[i].ID()]
			return paid && !byBill(f.entries[i].From)
		})
	}
	return slices.Concat(slices.DeleteFunc(near(typed, bills, BillTyped), paidOther), near(typed, file, OtherName))
}

// transfers pairs transfers that move the same between the same accounts.
func (f *finder) transfers() ([]pair, error) {
	type move struct{ from, to alike }
	byMove := map[move][]int{}
	for i, e := range f.entries {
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
				days := dateutil.DaysBetween(f.days[a], f.days[b])
				if days < 0 {
					days = -days
				}
				if days > Near {
					break // they are in the order of these days
				}
				both, err := f.listedTwice(x, y)
				if err != nil {
					return nil, err
				}
				if !both {
					out = append(out, pair{a: a, b: b, days: days, reason: Transfers})
				}
			}
		}
	}
	return nearestFirst(out), nil
}

// transferAndFile pairs a transfer with an entry of a file that has the amount of one of its sides.
func (f *finder) transferAndFile() ([]pair, error) {
	sides, file := map[alike][]row{}, map[alike][]row{}
	for i, e := range f.entries {
		if e.To == nil {
			if onlyFile(e.From) {
				file[alikeOf(&e.From)] = append(file[alikeOf(&e.From)], row{i, f.days[i]})
			}
			continue
		}
		sides[alikeOf(&e.From)] = append(sides[alikeOf(&e.From)], row{i, f.days[i]})
		sides[alikeOf(e.To)] = append(sides[alikeOf(e.To)], row{i, dayOf(*e.To)})
	}
	var out []pair
	for _, p := range near(sides, file, TransferAndFile) {
		both, err := f.listedTwice(f.entries[p.a], f.entries[p.b])
		if err != nil {
			return nil, err
		}
		if !both {
			out = append(out, p)
		}
	}
	return out, nil
}

// listedTwice reports whether the bank of an account listed a payment of two entries on two days, so
// that both are real.
func (f *finder) listedTwice(x, y Entry) (bool, error) {
	for _, a := range x.Rows() {
		for _, b := range y.Rows() {
			if a.AccountID != b.AccountID || !FromFile(a) || !FromFile(b) || daysApart(a, b) == 0 {
				continue
			}
			first, err := f.elsewhere(a)
			if err != nil {
				return false, err
			}
			second, err := f.elsewhere(b)
			if err != nil {
				return false, err
			}
			if !first && !second {
				return true, nil
			}
		}
	}
	return false, nil
}

func (f *finder) elsewhere(t domain.Transaction) (bool, error) {
	if f.Elsewhere == nil {
		return false, nil
	}
	return f.Elsewhere(t)
}
