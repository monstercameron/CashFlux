// SPDX-License-Identifier: MIT

package investments

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// moves are what happened since the window opened, none of them negative.
type moves struct{ in, out, income, fees int64 }

// state is how things stand at the end of a day.
type state struct {
	day   time.Time
	worth int64
	moves
}

// paidIn is what the worth would be without gains and losses.
func (s state) paidIn(start int64) (int64, error) {
	sum, err := money.Add(start, s.in)
	if err != nil {
		return 0, err
	}
	return money.Sub(sum, s.out)
}

// history is how a number of accounts did over a window, in the base currency. It has a state for
// each day asked for and for each day on which money was paid in or taken out.
type history []state

// window says which accounts and days a history is about. The window opens with the end of from.
type window struct {
	accounts []domain.Account
	from     time.Time
	// adjustment is View.Adjustment.
	adjustment string
}

// history works out the states. Each account is added up in its own currency, and each of its sums
// is converted once, so that no cent is lost however many payments there were.
func (b *books) history(w window, days []time.Time) (history, error) {
	set := make(map[string]bool, len(w.accounts))
	acctByID := make(map[string]domain.Account, len(w.accounts))
	for _, account := range w.accounts {
		set[account.ID] = true
		acctByID[account.ID] = account
	}
	entries := make(map[string][]entry, len(w.accounts))
	stated := ledger.StatedBalances(w.adjustment)
	days = append(slices.Clone(days), w.from, b.today)
	for i := range b.transactions {
		txn := &b.transactions[i]
		acct, ok := acctByID[txn.AccountID]
		if !ok || !ledger.Countable(acct, txn.Amount) {
			continue
		}
		if day := dayOf(txn.Date); !day.After(b.today) {
			e := entry{day: day, amount: txn.Amount.Amount, kind: b.kindOf(txn, stated(*txn), set)}
			entries[txn.AccountID] = append(entries[txn.AccountID], e)
			if e.kind == paid && day.After(w.from) {
				days = append(days, day)
			}
		}
	}
	for _, account := range w.accounts {
		if first, ok := ledger.FirstDay([]domain.Account{account}, b.transactions); ok && first.After(w.from) && !first.After(b.today) {
			entries[account.ID] = append(entries[account.ID], entry{day: first, amount: account.OpeningBalance.Amount, kind: paid})
			days = append(days, first)
		} else {
			entries[account.ID] = append(entries[account.ID], entry{amount: account.OpeningBalance.Amount, kind: other})
		}
	}
	slices.SortFunc(days, time.Time.Compare)
	days = slices.Compact(days)
	out := make(history, len(days))
	for i := range out {
		out[i].day = days[i]
	}
	for _, account := range w.accounts {
		if err := b.add(out, account, entries[account.ID], w.from); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// kind is what a transaction means for the result.
type kind int

const (
	// other is a change of worth that nobody paid: a stated balance, or money that went from one of
	// the accounts to another.
	other kind = iota
	paid
	income
	spent
)

// entry is a transaction as the result sees it.
type entry struct {
	day    time.Time
	amount int64
	kind   kind
}

func (b *books) kindOf(txn *domain.Transaction, stated bool, inside map[string]bool) kind {
	isCharge := lookback.ChargeOf(txn.Desc, txn.Payee, b.categoryName(txn.CategoryID)) != lookback.NoCharge
	isInvRet := b.isInvestmentReturnCategory(txn.CategoryID, txn.Amount.IsNegative())
	switch holdings.ClassifyEntry(holdings.AccountEntry{
		Amount:           txn.Amount.Amount,
		Stated:           stated,
		InternalTransfer: txn.IsTransfer() && inside[txn.TransferAccountID],
		ExternalTransfer: txn.IsTransfer() && !inside[txn.TransferAccountID],
		HasHolding:       txn.HoldingID != "",
		InvestmentReturn: isInvRet,
		Uncategorized:    txn.CategoryID == "",
		IsCharge:         isCharge,
	}) {
	case holdings.EntryReturnGain, holdings.EntryReturnLoss:
		if txn.HoldingID != "" && !stated && !txn.IsTransfer() && !txn.Amount.IsNegative() {
			return income
		}
		return other
	case holdings.EntryFee:
		return spent
	default:
		return paid
	}
}

func (b *books) isInvestmentReturnCategory(id string, negative bool) bool {
	if id == "" {
		return false
	}
	switch id {
	case "cat-invest-inc", "cat-invest-loss", "cat-investing-income", "cat-investing-loss", "cat-interest":
		return true
	}
	for _, c := range b.categories {
		if c.ID == id {
			if c.InvestmentReturn {
				return true
			}
			if !isMarketReturnCategory(c.Name) {
				return false
			}
			return !negative || lookback.ChargeOf(c.Name) == lookback.NoCharge
		}
	}
	return false
}

func isMarketReturnCategory(name string) bool {
	tokens := tokenizeCategoryWords(name)
	if len(tokens) == 0 {
		return false
	}
	for _, needle := range []string{
		"investing gain", "investing gains", "investing loss", "investing losses",
		"investment gain", "investment gains", "investment loss", "investment losses",
		"capital gain", "capital gains", "capital loss", "capital losses",
		"market gain", "market gains", "market loss", "market losses",
		"unrealized", "realized",
		"trading gain", "trading gains", "trading loss", "trading losses",
		"interest", "dividend", "dividends",
		"ganancia de inversion", "ganancias de inversion", "ganancia de capital", "ganancias de capital",
		"perdida de inversion", "perdidas de inversion", "perdida de capital", "perdidas de capital",
		"ganancia bursatil", "ganancias bursatiles", "perdida bursatil", "perdidas bursatiles",
		"plusvalia", "plusvalias", "minusvalia", "minusvalias",
		"rendimiento", "rendimientos", "rentabilidad",
		"interes", "intereses", "dividendo", "dividendos",
	} {
		if containsWordPhrase(tokens, tokenizeCategoryWords(needle)) {
			return true
		}
	}
	return false
}

var marketReturnAccents = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
)

func tokenizeCategoryWords(s string) []string {
	folded := marketReturnAccents.Replace(strings.ToLower(strings.TrimSpace(s)))
	return strings.FieldsFunc(folded, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func containsWordPhrase(tokens, phrase []string) bool {
	if len(phrase) == 0 || len(phrase) > len(tokens) {
		return false
	}
	for i := 0; i <= len(tokens)-len(phrase); i++ {
		if slices.Equal(tokens[i:i+len(phrase)], phrase) {
			return true
		}
	}
	return false
}

// add puts what one account did into the states.
func (b *books) add(out history, account domain.Account, entries []entry, from time.Time) error {
	slices.SortStableFunc(entries, func(x, y entry) int { return x.day.Compare(y.day) })
	var now state
	next := 0
	for i := range out {
		for ; next < len(entries) && !entries[next].day.After(out[i].day); next++ {
			if err := now.take(entries[next], from); err != nil {
				return err
			}
		}
		for _, part := range []struct {
			native int64
			sum    *int64
		}{{now.worth, &out[i].worth}, {now.in, &out[i].in}, {now.out, &out[i].out}, {now.income, &out[i].income}, {now.fees, &out[i].fees}} {
			converted, err := b.rates.Convert(money.New(part.native, account.Currency), b.rates.Base)
			if err != nil {
				return err
			}
			if *part.sum, err = money.Add(*part.sum, converted.Amount); err != nil {
				return err
			}
		}
	}
	return nil
}

// take counts one entry. What happened until the end of from is part of the start.
func (s *state) take(e entry, from time.Time) error {
	var err error
	if s.worth, err = money.Add(s.worth, e.amount); err != nil || !e.day.After(from) {
		return err
	}
	size, sum := e.amount, (*int64)(nil)
	switch {
	case e.kind == income:
		sum = &s.income
	case e.kind == paid && e.amount >= 0:
		sum = &s.in
	case e.kind == paid:
		sum = &s.out
	case e.kind == spent:
		sum = &s.fees
	default:
		return nil
	}
	if size, err = money.Abs(size); err != nil {
		return err
	}
	*sum, err = money.Add(*sum, size)
	return err
}

// at returns the state on a day that is one of the history.
func (h history) at(day time.Time) state {
	i, _ := slices.BinarySearchFunc(h, day, func(s state, day time.Time) int { return s.day.Compare(day) })
	return h[i]
}

// until returns the part of the history up to a day.
func (h history) until(day time.Time) history {
	return h[:slices.IndexFunc(h, func(s state) bool { return s.day.Equal(day) })+1]
}

// flows are the payments between the states, in the amounts that make them add up.
func (h history) flows() ([]holdings.Worth, []holdings.Flow, error) {
	worths := make([]holdings.Worth, len(h))
	var flows []holdings.Flow
	for i, s := range h {
		worths[i] = holdings.Worth{Day: s.day, Amount: s.worth}
		if i == 0 {
			continue
		}
		before := h[i-1]
		if s.in == before.in && s.out == before.out {
			continue
		}
		amount, err := money.Sub(s.in-before.in, s.out-before.out) // neither part ever becomes less
		if err != nil {
			return nil, nil, err
		}
		flows = append(flows, holdings.Flow{Day: s.day, Amount: amount})
	}
	return worths, flows, nil
}

// days are those of the points of a window: from, the last day of each month, and today, or every day
// of a window of one month.
func (b *books) days(from time.Time, months int) []time.Time {
	out := []time.Time{from}
	next := func(day time.Time) time.Time {
		return dateutil.AddMonths(dateutil.MonthStart(day.AddDate(0, 0, 1)), 1).AddDate(0, 0, -1)
	}
	if months == 1 {
		next = func(day time.Time) time.Time { return day.AddDate(0, 0, 1) }
	}
	for day := next(from); day.Before(b.today); day = next(day) {
		out = append(out, day)
	}
	if from.Before(b.today) {
		out = append(out, b.today)
	}
	return out
}
