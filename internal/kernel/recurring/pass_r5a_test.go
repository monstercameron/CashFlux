// SPDX-License-Identifier: MIT

package recurring

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestAddRefusesAmountAboveMax(t *testing.T) {
	_, api := setup(t)
	d := draft("huge-bill")
	d.Amount = usd(-math.MaxInt64)
	d.Cadence = domain.CadenceMonthly
	_, err := api.Add(t.Context(), d)
	refused(t, err, ProblemTooLarge)

	d.Amount = usd(math.MaxInt64)
	_, err = api.Add(t.Context(), d)
	refused(t, err, ProblemTooLarge)
}
