// SPDX-License-Identifier: MIT

package mainmoney

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

// Older versions kept some amounts without a currency. As long as the main currency stays the same they are
// read in it. Another main currency must not turn them into its own money, so the command that changes it
// writes the currency down that they were read in until then. Each function here does that for one kind of
// record, and reports whether there was anything to write. base is the main currency that held until then.

// Account writes down the currency of an account, with that of its opening balance. Its entries go along, see
// Entry.
func Account(a domain.Account, base string) (domain.Account, bool) {
	if a.Currency != "" {
		return a, false
	}
	a.Currency = base
	a.OpeningBalance.Currency = cmp.Or(a.OpeningBalance.Currency, base)
	return a, true
}

// Entry writes the currency of its account into an entry that does not name one.
func Entry(t domain.Transaction, account string) (domain.Transaction, bool) {
	if t.Amount.Currency != "" || account == "" {
		return t, false
	}
	t.Amount.Currency = account
	t.Splits = slices.Clone(t.Splits)
	for i := range t.Splits {
		t.Splits[i].Amount.Currency = cmp.Or(t.Splits[i].Amount.Currency, account)
	}
	return t, true
}

// Budget writes down that of a budget.
func Budget(b domain.Budget, base string) (domain.Budget, bool) {
	named := b.WithBaseCurrency(base)
	return named, named.Limit != b.Limit || named.TargetAmount != b.TargetAmount
}

// Bill writes down that of a bill or of other repeating money.
func Bill(r domain.Recurring, base string) (domain.Recurring, bool) {
	if r.Amount.Currency != "" || r.Amount.Amount == 0 {
		return r, false
	}
	r.Amount.Currency = base
	return r, true
}

// Earmark writes down that of a transfer still to be made.
func Earmark(e domain.Earmark, base string) (domain.Earmark, bool) {
	if e.Amount.Currency != "" || e.Currency != "" {
		return e, false
	}
	e.Amount.Currency, e.Currency = base, base
	return e, true
}

// Holding writes down that of a holding, with its purchases. account is the currency of its account. When
// nobody can know the currency, what is written down is the one that the household counted in when the holding
// was entered. The question to the person stays, about the same two currencies.
func Holding(h domain.Holding, account, base string) (domain.Holding, bool) {
	currency, entered := spelled(h.Currency, h.Entered, account, base)
	changed := currency != h.Currency || entered != h.Entered
	h.Currency, h.Entered = currency, entered
	return h, changed
}

// Sale does the same for a sale, and for the holding that it closed.
func Sale(s domain.RealizedSale, account, base string) (domain.RealizedSale, bool) {
	currency, entered := spelled(s.Currency, s.Entered, account, base)
	changed := currency != s.Currency || entered != s.Entered
	s.Currency, s.Entered = currency, entered
	if s.Closed != nil && s.Closed.Currency == "" && s.Closed.Entered == "" {
		closed := *s.Closed
		closed.Currency, closed.Entered = currency, entered
		s.Closed, changed = &closed, true
	}
	return s, changed
}

func spelled(currency, entered, account, base string) (string, string) {
	if currency != "" || entered != "" {
		return currency, entered
	}
	if code, known := holdings.Currency("", "", cmp.Or(account, base), base); known {
		return code, ""
	}
	return "", base
}

// Templates writes the currency into the stored templates of payments that do not name one. accountOf
// returns the currency of an account, and "" for one that is gone.
func Templates(raw, base string, accountOf func(accountID string) string) (string, bool, error) {
	o, err := decode(raw)
	if err != nil {
		return raw, false, nil // the page cannot read it either
	}
	items, _ := o["items"].([]any)
	changed := false
	for _, each := range items {
		item, ok := each.(object)
		if !ok {
			continue
		}
		minor, _ := item["amountMinor"].(json.Number)
		if code, _ := item["currency"].(string); code != "" || minor == "" || minor == "0" {
			continue
		}
		account, _ := item["accountId"].(string)
		item["currency"], changed = cmp.Or(accountOf(account), base), true
	}
	if !changed {
		return raw, false, nil
	}
	text, err := encode(o)
	return text, err == nil, err
}

// TemplatesKey is where the templates of Templates are stored.
const TemplatesKey = txntemplate.Key
