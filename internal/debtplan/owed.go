// SPDX-License-Identifier: MIT

package debtplan

import (
	"fmt"
	"math"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Owed lists the debts that carry a balance, in the base currency of rates, and the accounts they
// come from in the same order. missing names the debts whose balance, rate or payment cannot be
// worked out in that currency: they belong in no comparison, and the reader has to know it.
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
	if apr, ok := a.RateAPR(); ok && (math.IsNaN(apr) || math.IsInf(apr, 0)) {
		return Debt{}, fmt.Errorf("debtplan: account %s interest rate %v: %w", a.ID, apr, money.ErrInvalidRate)
	}
	if balance, err = rates.Convert(balance, rates.Base); err != nil {
		return Debt{}, err
	}
	// A debt that is strictly positive in its own currency is still owed even if FX conversion
	// rounds it below half a base minor unit.
	balance.Amount = max(1, balance.Amount)
	payment := money.Zero(rates.Base)
	if a.MinPayment.Amount > 0 {
		minPay := money.New(a.MinPayment.Amount, a.Currency)
		if a.MinPayment.Currency != "" {
			stated := money.New(a.MinPayment.Amount, a.MinPayment.Currency)
			if stated.Currency != minPay.Currency {
				return Debt{}, fmt.Errorf("debtplan: account %s minimum payment currency %q != account currency %q: %w", a.ID, stated.Currency, minPay.Currency, money.ErrCurrencyMismatch)
			}
		}
		if payment, err = rates.Convert(minPay, rates.Base); err != nil {
			return Debt{}, err
		}
		payment.Amount = max(1, payment.Amount)
	}
	return Debt{
		ID: a.ID, Name: a.Name, BalanceMinor: balance.Amount,
		APRPct: a.RateAPROrZero(), MinPaymentMinor: payment.Amount,
	}, nil
}
