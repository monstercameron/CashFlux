// SPDX-License-Identifier: MIT

package debtplan

import (
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Owed lists the debts that carry a balance, in the base currency of rates, and the accounts they
// come from in the same order. missing names the debts whose balance or payment cannot be worked
// out in that currency: they belong in no comparison, and the reader has to know it.
func Owed(accounts []domain.Account, txns []domain.Transaction, rates currency.Rates) (debts []Debt, from []domain.Account, missing []string) {
	for _, a := range accounts {
		if !a.CountsInNetWorth() || (!a.IsLiability() && !a.Type.IsLiability()) {
			continue
		}
		debt, err := owed(a, txns, rates)
		switch {
		case err != nil:
			missing = append(missing, a.Name)
		case debt.BalanceMinor > 0:
			debts = append(debts, debt)
			from = append(from, a)
		}
	}
	return debts, from, missing
}

func owed(a domain.Account, txns []domain.Transaction, rates currency.Rates) (Debt, error) {
	balance, err := ledger.Balance(a, txns)
	if err != nil || balance.Amount == 0 {
		return Debt{}, err
	}
	a.Class = domain.ClassLiability
	if balance, err = balance.Mul(-a.InflowSign()); err != nil {
		return Debt{}, err
	}
	if balance.Amount <= 0 {
		return Debt{}, nil
	}
	if balance, err = rates.Convert(balance, rates.Base); err != nil {
		return Debt{}, err
	}
	payment := money.Zero(rates.Base)
	if a.MinPayment.Amount > 0 {
		if payment, err = rates.Convert(money.New(a.MinPayment.Amount, a.Currency), rates.Base); err != nil {
			return Debt{}, err
		}
	}
	return Debt{
		ID: a.ID, Name: a.Name, BalanceMinor: balance.Amount,
		APRPct: a.RateAPROrZero(), MinPaymentMinor: payment.Amount,
	}, nil
}
