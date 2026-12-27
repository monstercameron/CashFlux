// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// NoRateError says that a transfer paid a bill in a currency without an exchange rate, and that what arrived has
// none either. A budget that tracks the bill has no figures then, as with a purchase in such a currency.
type NoRateError struct {
	// Currency is the one that needs a rate.
	Currency string
	Err      error
}

func (e *NoRateError) Error() string {
	return fmt.Sprintf("a transfer in %s has no exchange rate: %v", e.Currency, e.Err)
}

// Unwrap returns the error of the conversion.
func (e *NoRateError) Unwrap() error { return e.Err }

func isRateErr(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

// ArrivingLeg finds the entry of an outgoing transfer in the account that it went to. Transfers from an old file
// have no group: then it is the first one of the same day.
func ArrivingLeg(out domain.Transaction, all []domain.Transaction) (domain.Transaction, bool) {
	if !out.IsTransfer() || !out.Amount.IsNegative() {
		return domain.Transaction{}, false
	}
	for i := range all {
		t := &all[i]
		if t.AccountID != out.TransferAccountID || t.TransferAccountID != out.AccountID || !t.Amount.IsPositive() || t.TransferGroupID != out.TransferGroupID {
			continue
		}
		if out.TransferGroupID != "" || dateutil.CalendarDayUTC(t.Date).Equal(dateutil.CalendarDayUTC(out.Date)) {
			return *t, true
		}
	}
	return domain.Transaction{}, false
}

// transferWorth returns what an outgoing transfer moved, as an amount that has an exchange rate to code: what
// left the account, or else what arrived.
func transferWorth(out domain.Transaction, all []domain.Transaction, code string, rates currency.Rates) (money.Money, error) {
	full, err := out.Amount.AbsChecked()
	if err != nil {
		return money.Money{}, err
	}
	if _, err = rates.Convert(full, code); !isRateErr(err) {
		return full, err
	}
	if leg, ok := ArrivingLeg(out, all); ok {
		if _, legErr := rates.Convert(leg.Amount, code); !isRateErr(legErr) {
			return leg.Amount, legErr
		}
	}
	return money.Money{}, &NoRateError{Currency: full.Currency, Err: err}
}

// WithWorth keeps the transactions that have an exchange rate to a currency, and the outgoing transfers of which
// at least what arrived has one. Those can still have paid a bill.
func WithWorth(all []domain.Transaction, code string, rates currency.Rates) []domain.Transaction {
	var out []domain.Transaction
	for _, t := range all {
		_, err := rates.Convert(money.Zero(t.Amount.Currency), code)
		if isRateErr(err) && t.IsTransfer() {
			_, err = transferWorth(t, all, code, rates)
		}
		if !isRateErr(err) {
			out = append(out, t)
		}
	}
	return out
}
