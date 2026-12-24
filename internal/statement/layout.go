// SPDX-License-Identifier: MIT

package statement

import "strings"

// Layout says which column holds what. A column that is not there is -1.
type Layout struct {
	Day, Text, Amount, Out, In, Balance int
	// Direction holds "debit" or "credit" where the amounts have no sign.
	Direction int
	// Currency, Category and Account hold what the file says about each line.
	Currency, Category, Account int
}

// NoLayout is a layout without any column.
func NoLayout() Layout {
	return Layout{Day: -1, Text: -1, Amount: -1, Out: -1, In: -1, Balance: -1, Direction: -1, Currency: -1, Category: -1, Account: -1}
}

// Usable reports whether lines can be read with it.
func (l Layout) Usable() bool { return l.Day >= 0 && (l.Amount >= 0 || l.Out >= 0 || l.In >= 0) }

// textColumns are names for what a payment is about, best first. A reference is a number that only
// helps when there is nothing else.
var textColumns = []string{
	"description", "original description", "payee", "merchant", "narrative", "buchungstext", "verwendungszweck", "omschrijving",
	"libelle", "concepto", "motif", "details", "name", "memo", "transaction", "reference",
}

// LayoutOf finds the columns by their names.
func LayoutOf(header []string) Layout {
	l := NoLayout()
	take := func(column *int, i int) {
		if *column < 0 {
			*column = i
		}
	}
	best, both := len(textColumns), -1 // both is a column for debit and credit together
	for i, raw := range header {
		name := normalizeHeader(raw)
		switch name {
		case "buchungstag", "wertstellung", "day", "boekdatum":
			take(&l.Day, i)
			continue
		case "account", "account name", "account number", "account id":
			take(&l.Account, i)
			continue
		case "currency", "currency code", "ccy", "wahrung", "devise":
			take(&l.Currency, i)
			continue
		case "category", "kategorie", "categorie":
			take(&l.Category, i)
			continue
		case "type", "transaction type", "txn type", "direction", "dr cr", "cr dr", "credit debit indicator", "debit credit indicator", "af bij":
			take(&l.Direction, i)
			continue
		case "debit credit", "credit debit":
			take(&both, i)
			continue
		}
		switch headerRole(name) {
		case "date":
			take(&l.Day, i)
			continue
		case "amount":
			take(&l.Amount, i)
			continue
		case "debit":
			take(&l.Out, i)
			continue
		case "credit":
			take(&l.In, i)
			continue
		case "balance":
			take(&l.Balance, i)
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
