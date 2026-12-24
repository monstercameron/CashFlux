// SPDX-License-Identifier: MIT

package recurringreview

import (
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
)

// CandidateAmount returns the signed recurring amount for a discovered
// candidate. When all matching evidence transactions share a single non-base
// currency, it returns the charge amount directly in that currency so tracking
// does not round-trip it through the household currency (#535).
func CandidateAmount(c recurdiscover.Candidate, txns []domain.Transaction, rates currency.Rates) money.Money {
	base := rates.Base
	if base == "" {
		base = "USD"
		rates.Base = base
	}
	amount := money.New(c.Evidence.Amount.Typical, base)
	if len(c.Evidence.TxnIDs) > 0 {
		txnByID := make(map[string]domain.Transaction, len(txns))
		for _, t := range txns {
			txnByID[t.ID] = t
		}
		var code string
		var best money.Money
		var bestDist int64
		same := true
		matched := 0
		for _, id := range c.Evidence.TxnIDs {
			t, ok := txnByID[id]
			if !ok {
				continue
			}
			if matched == 0 {
				code = t.Amount.Currency
			} else if t.Amount.Currency != code {
				same = false
				break
			}
			if code == "" || code == base {
				same = false
				break
			}
			conv, err := rates.Convert(t.Amount.Abs(), base)
			if err != nil {
				same = false
				break
			}
			diff := conv.Amount - c.Evidence.Amount.Typical
			if diff < 0 {
				diff = -diff
			}
			if matched == 0 || diff <= bestDist {
				best, bestDist = t.Amount.Abs(), diff
			}
			matched++
		}
		if same && matched > 0 {
			amount = best
		}
	}
	if c.Direction == recurdiscover.Out {
		amount = amount.Neg()
	}
	return amount
}
