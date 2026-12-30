// SPDX-License-Identifier: MIT

package mainmoney

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/money"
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
	if t.Amount.Currency != "" || t.Amount.Amount == 0 || account == "" {
		return t, false
	}
	t.Amount.Currency = account
	t.Splits = slices.Clone(t.Splits)
	for i := range t.Splits {
		t.Splits[i].Amount.Currency = cmp.Or(t.Splits[i].Amount.Currency, account)
	}
	return t, true
}

// Old knows what the amounts without a currency were read in. Budgets, bills, transfers still to be made and
// templates are given that currency. Where nothing says that it is right, the record keeps the amount that was
// assumed (Assumed), and as long as it still is the amount of the record, Settings asks.
type Old struct {
	// First is what the household counted in to begin with, as far as its books say.
	First string
	// told means that they do say so: it counts in another currency now.
	told bool
	// others means that there is a currency beside First that it could have been.
	others   bool
	accounts map[string]string
}

// OldIn returns that for a household. unread are the currencies with a rate that cannot be read.
func OldIn(rates currency.Rates, unread []string, accounts []domain.Account) Old {
	out := Old{First: rates.First(), told: rates.First() != rates.Base, others: len(Known(rates, unread, accounts)) > 1, accounts: make(map[string]string, len(accounts))}
	for _, a := range accounts {
		out.accounts[a.ID] = a.Currency
	}
	return out
}

// assumed returns an amount when nothing says that it is in the currency it was given. accountID is the account it
// belongs to, or "".
func (o Old) assumed(m money.Money, accountID string) *money.Money {
	doubt := !o.told && o.others
	if code := o.accounts[accountID]; code != "" {
		doubt = code != o.First
	}
	if !doubt || m.Amount == 0 {
		return nil
	}
	return &m
}

// Budget names the currency of a budget.
func (o Old) Budget(b domain.Budget) (domain.Budget, bool) {
	named := b.WithBaseCurrency(o.First)
	if b.Limit.Currency == "" {
		named.Assumed = o.assumed(named.Limit, "")
	}
	return named, named.Limit != b.Limit || named.TargetAmount != b.TargetAmount
}

// Bill names that of a bill or of other repeating money.
func (o Old) Bill(r domain.Recurring) (domain.Recurring, bool) {
	if r.Amount.Currency != "" || r.Amount.Amount == 0 {
		return r, false
	}
	r.Amount.Currency = o.First
	r.Assumed = o.assumed(r.Amount, r.AccountID)
	return r, true
}

// Earmark names that of a transfer still to be made.
func (o Old) Earmark(e domain.Earmark) (domain.Earmark, bool) {
	if e.Amount.Currency != "" || e.Currency != "" || e.Amount.Amount == 0 {
		return e, false
	}
	e.Amount.Currency, e.Currency = o.First, o.First
	e.Assumed = o.assumed(e.Amount, cmp.Or(e.FromID, e.DestinationID))
	return e, true
}

// Templates names that of the stored templates of payments. A template is in the currency of its account.
func (o Old) Templates(raw string) (string, error) {
	return eachTemplate(raw, func(item object) (bool, error) {
		number, _ := item["amountMinor"].(json.Number)
		minor, err := number.Int64()
		if code, _ := item["currency"].(string); code != "" || err != nil || minor == 0 {
			return false, nil
		}
		account, _ := item["accountId"].(string)
		if code := o.accounts[account]; code != "" {
			item["currency"] = code
			return true, nil
		}
		item["currency"] = o.First
		if doubt := o.assumed(money.New(minor, o.First), ""); doubt != nil {
			item["assumed"] = object{"Amount": number, "Currency": o.First}
		}
		return true, nil
	})
}

// Account names that of an account that has none, as Entry does for its payments.
func (o Old) Account(a domain.Account) (domain.Account, bool) { return Account(a, o.First) }

// Entry names that of a payment: it always was that of its account.
func (o Old) Entry(t domain.Transaction) (domain.Transaction, bool) {
	return Entry(t, cmp.Or(o.accounts[t.AccountID], o.First))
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
