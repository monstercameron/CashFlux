// SPDX-License-Identifier: MIT

package transactions_test

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestAddRefusesAmountAboveMax(t *testing.T) {
	_, api := household(t)
	huge := size(math.MaxInt64) // 92233720368547758.07
	draft := transactions.Draft{
		ID:         "too-big",
		Amount:     huge,
		Day:        day(18),
		AccountID:  "checking",
		Payee:      "Overflow Inc",
		CategoryID: "food",
	}
	refused(t, transactions.ProblemTooLarge)(api.Add(t.Context(), draft))
}
