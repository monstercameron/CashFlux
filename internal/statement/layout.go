// SPDX-License-Identifier: MIT

package statement

import (
	"slices"
	"strings"
)

// Layout says which column holds what. A column that is not there is -1.
type Layout struct {
	Day, Text, Amount, Out, In, Balance int
	// Direction holds "debit" or "credit" where the amounts have no sign.
	Direction int
	// Currency, Category and Account hold what the file says about each line.
	Currency, Category, Account int
	// State says what became of a payment, and Fee what it cost beside its amount. They are always found by
	// their names and never kept with the columns that a person chose: Beside adds them.
	State int `json:"-"`
	Fee   int `json:"-"`
}

// NoLayout is a layout without any column.
func NoLayout() Layout {
	return Layout{Day: -1, Text: -1, Amount: -1, Out: -1, In: -1, Balance: -1, Direction: -1, Currency: -1, Category: -1, Account: -1, State: -1, Fee: -1}
}

// Usable reports whether lines can be read with it.
func (l Layout) Usable() bool { return l.Day >= 0 && (l.Amount >= 0 || l.Out >= 0 || l.In >= 0) }

// Beside returns the layout with the columns for the state and the fee that a header names, unless they are used
// for something else.
func (l Layout) Beside(header []string) Layout {
	named := LayoutOf(header)
	used := []int{l.Day, l.Text, l.Amount, l.Out, l.In, l.Balance, l.Direction, l.Currency, l.Category, l.Account}
	if l.State = named.State; slices.Contains(used, l.State) {
		l.State = -1
	}
	if l.Fee = named.Fee; slices.Contains(used, l.Fee) {
		l.Fee = -1
	}
	return l
}

// LayoutOf finds the columns by their names. Of two for the same thing the first one counts.
func LayoutOf(header []string) Layout {
	l, both := NoLayout(), -1 // both is a column for debit and credit together
	columns := map[string]*int{
		"both": &both, "direction": &l.Direction, "state": &l.State, "fee": &l.Fee, "account": &l.Account, "currency": &l.Currency,
		"category": &l.Category, "date": &l.Day, "amount": &l.Amount, "debit": &l.Out, "credit": &l.In, "balance": &l.Balance,
	}
	best := len(textColumns)
	for i, raw := range header {
		name := normalizeHeader(raw)
		if column := columns[columnRole(name)]; column != nil {
			if *column < 0 {
				*column = i
			}
			continue
		}
		for rank, term := range textColumns[:best] {
			if hasHeaderTerm(name, term) {
				l.Text, best = i, rank
				break
			}
		}
	}
	switch {
	case both < 0:
	case l.Amount >= 0:
		l.Direction = both // Beside an amount it holds the words.
	case l.Out < 0 && l.In < 0:
		l.Amount = both
	}
	if l.Amount >= 0 && l.Out >= 0 && l.In >= 0 {
		// The two columns say the direction for certain.
		l.Amount = -1
	}
	return l
}

// guess finds the columns by what is in them. It only says what is beyond doubt: one column of days
// and one of amounts.
func (s Source) guess() Layout {
	l := NoLayout()
	width := 0
	for _, line := range s.Lines {
		width = max(width, len(line.Cells))
	}
	days, amounts, longest := 0, 0, 0
	for i := range width {
		day, amount, letters, filled := 0, 0, 0, 0
		for _, line := range s.Lines {
			if i >= len(line.Cells) || line.Cells[i] == "" {
				continue
			}
			filled++
			cell := line.Cells[i]
			_, monthFirst := readDay(cell, MonthDay, dayOptions{})
			_, dayFirst := readDay(cell, DayMonth, dayOptions{})
			switch {
			case monthFirst == nil || dayFirst == nil:
				day++
			case looksLikeAmount(cell):
				amount++
			default:
				letters += len(cell)
			}
		}
		switch {
		case filled == 0:
		case day*10 >= filled*9:
			days++
			if l.Day < 0 {
				l.Day = i
			}
		case amount*10 >= filled*9:
			amounts++
			l.Amount = i
		case letters > longest:
			l.Text, longest = i, letters
		}
	}
	if days == 0 || amounts != 1 {
		l.Amount = -1
	}
	return l
}

// looksLikeAmount reports whether a cell is a number with a decimal mark, a sign or a currency, and
// not just a number such as that of a check.
func looksLikeAmount(cell string) bool {
	if _, err := ParseAmount(cell, 3); err != nil {
		return false
	}
	return strings.ContainsAny(cell, ".,-+($£€¥\u2212")
}
