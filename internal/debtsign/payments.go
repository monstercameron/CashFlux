// SPDX-License-Identifier: MIT

package debtsign

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/debtpay"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transferpair"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// PaymentWindow is how many days lie at most between a payment on a debt and the money leaving
// another account.
const PaymentWindow = 5

// Household is what can speak for a payment on a debt.
type Household struct {
	Accounts   []domain.Account
	Rows       []domain.Transaction
	Links      []domain.DebtPaymentLink
	Rules      []domain.DebtPayeeRule
	Categories []domain.Category
	Rates      currency.Rates
}

// Payments returns the ids of entries that were typed as an expense on a debt that stores what is
// owed as positive, or booked as due there, and that something speaks for being a payment instead.
// "Expense" is what the form offers first, and on such a debt it lowered what is owed as a payment
// should, so nobody noticed. What speaks for a payment is a link or a rule somebody confirmed, the
// same amount leaving a bank account within PaymentWindow, a category for payments, or the words.
//
// An entry that was converted already is looked at too, unless a person decided about it: the other
// side of a payment can come in later.
func (h Household) Payments() map[string]bool {
	debts := map[string]domain.Account{}
	for _, account := range h.Accounts {
		if account.IsLiability() && (Waiting(account) || account.DebtRepair != nil) {
			debts[account.ID] = account
		}
	}
	flow := h.FlowScanned()
	var asked []domain.Transaction
	for _, row := range h.Rows {
		if _, ok := debts[row.AccountID]; !ok || row.DebtMark.Of(row.ID) && !doubtful(row) || !row.Amount.IsNegative() {
			continue
		}
		if booked, _ := bookingOf(row, false, flow[row.AccountID]); booked == asFlow {
			asked = append(asked, row)
		}
	}
	if len(asked) == 0 {
		return nil
	}
	linked := map[string]bool{}
	for _, link := range h.Links {
		for _, id := range link.TransactionIDs {
			linked[id] = true
		}
	}
	categories := make(map[string]string, len(h.Categories))
	for _, c := range h.Categories {
		categories[c.ID] = c.Name
	}
	left := h.moneyLeft()
	out := map[string]bool{}
	for _, row := range asked {
		if linked[row.ID] || h.ruled(row) || readsLikePayment(row, categories) || left.fits(row, h.Rates) {
			out[row.ID] = true
		}
	}
	return out
}

// FlowScanned reports the waiting or repaired debts whose scanned entries were booked as money in
// or out (negative charges, positive payments) rather than as positive-owed amounts. Earlier
// statement scanners wrote credit card and utility charges as negative expenses even on accounts
// whose opening balance was stored as positive; flipping them would turn purchases into income.
func (h Household) FlowScanned() map[string]bool {
	debts := map[string]bool{}
	for _, account := range h.Accounts {
		if account.IsLiability() && (Waiting(account) || account.DebtRepair != nil) {
			debts[account.ID] = true
		}
	}
	if len(debts) == 0 {
		return nil
	}
	catName := make(map[string]string, len(h.Categories))
	catKind := make(map[string]domain.CategoryKind, len(h.Categories))
	for _, c := range h.Categories {
		catName[c.ID] = c.Name
		catKind[c.ID] = c.Kind
	}
	type tally struct{ negExpense, posExpense, posPayment int }
	counts := map[string]*tally{}
	for _, row := range h.Rows {
		if !debts[row.AccountID] || row.Source != domain.TxnSourceScanned || len(row.Splits) > 0 || len(row.Attachments) > 0 {
			continue
		}
		if row.IsBalanceCheckpoint() || row.IsTransfer() || row.IsMoneyBack() {
			continue
		}
		was := row.Amount.Amount
		if row.DebtMark.Of(row.ID) {
			if row.DebtMark.Read == domain.DebtNew {
				continue
			}
			was = row.DebtMark.Was
		}
		if was == 0 {
			continue
		}
		t := counts[row.AccountID]
		if t == nil {
			t = &tally{}
			counts[row.AccountID] = t
		}
		isPayment := readsLikePayment(row, catName)
		switch {
		case was > 0 && isPayment:
			t.posPayment++
		case catKind[row.CategoryID] == domain.KindExpense && !isPayment:
			if was < 0 {
				t.negExpense++
			} else {
				t.posExpense++
			}
		}
	}
	var out map[string]bool
	for id, t := range counts {
		if t.negExpense > t.posExpense || (t.posPayment > 0 && t.posExpense == 0) {
			if out == nil {
				out = map[string]bool{}
			}
			out[id] = true
		}
	}
	return out
}

func (h Household) ruled(row domain.Transaction) bool {
	return slices.ContainsFunc(h.Rules, func(rule domain.DebtPayeeRule) bool {
		return rule.DebtAccountID == row.AccountID && debtpay.SamePayee(rule.Payee, row.Payee)
	})
}

func readsLikePayment(row domain.Transaction, categories map[string]string) bool {
	row.ExcludeFromReports = false // says nothing about what it was
	if _, ok := txnclassify.Suspected(row, categories[row.CategoryID]); ok {
		return true
	}
	words := []string{row.Desc, row.Payee, categories[row.CategoryID]}
	for _, part := range row.Splits {
		words = append(words, categories[part.CategoryID])
	}
	return slices.ContainsFunc(words, txnclassify.ReadsLikeDebtPayment)
}

// outflows are the entries with which money left an account that is no debt, by day. What is charged to
// another card is a purchase there and pays nothing.
type outflows struct {
	rows  []outflow
	home  Household
	sides *transferpair.Sides
}

type outflow struct {
	id     string
	on     time.Time
	amount money.Money
	// to is the account the entry names as where the money went, or "".
	to string
}

func (h Household) moneyLeft() *outflows {
	banks := make(map[string]bool, len(h.Accounts))
	for _, account := range h.Accounts {
		banks[account.ID] = !account.IsLiability()
	}
	out := &outflows{home: h}
	for i := range h.Rows {
		row := &h.Rows[i]
		if !banks[row.AccountID] || !row.Amount.IsNegative() || row.IsBalanceCheckpoint() {
			continue
		}
		to := row.TransferAccountID
		if to == "" {
			to = row.BillAccountID
		}
		out.rows = append(out.rows, outflow{row.ID, dateutil.CalendarDayUTC(row.Date), row.Amount, to})
	}
	slices.SortStableFunc(out.rows, func(a, b outflow) int { return a.on.Compare(b.on) })
	return out
}

// fits reports whether one of the entries can be where the money of a payment came from: it names no
// other account, and nothing on the debt is linked to it yet.
func (o *outflows) fits(payment domain.Transaction, rates currency.Rates) bool {
	on := dateutil.CalendarDayUTC(payment.Date)
	from, to := on.AddDate(0, 0, -PaymentWindow), on.AddDate(0, 0, PaymentWindow)
	at, _ := slices.BinarySearchFunc(o.rows, from, func(row outflow, day time.Time) int { return row.on.Compare(day) })
	for _, row := range o.rows[at:] {
		if row.on.After(to) {
			break
		}
		if (row.to == "" || row.to == payment.AccountID && !o.paired(row.id)) && sameSize(row.amount, payment.Amount, rates) {
			return true
		}
	}
	return false
}

func (o *outflows) paired(id string) bool {
	if o.sides == nil {
		sides := transferpair.NewSides(o.home.Rows, o.home.Rates, o.home.Accounts...)
		o.sides = &sides
	}
	_, paired := o.sides.Of(id)
	return paired
}

// sameSize compares two amounts whatever their sign. A bank converts at its own rate, so amounts in
// two currencies count as the same when they differ by at most a twentieth. Without a rate they do not.
func sameSize(a, b money.Money, rates currency.Rates) bool {
	if strings.EqualFold(a.Currency, b.Currency) {
		return a.Amount == b.Amount || a.Amount == -b.Amount
	}
	converted, err := rates.Convert(a, b.Currency)
	if err != nil {
		return false
	}
	size, err := money.Abs(converted.Amount)
	want, wrong := money.Abs(b.Amount)
	if err != nil || wrong != nil {
		return false
	}
	return max(size, want)-min(size, want) <= want/20
}
