// SPDX-License-Identifier: MIT

package household_test

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/household"
)

func TestSplitRefusesMaxAmountAndOneCentBetweenTwoPeople(t *testing.T) {
	h := open(t)

	huge := household.CostDraft{
		ID:       "huge",
		Amount:   ptr(usd(math.MaxInt64)),
		Currency: "USD",
		PayerID:  "ana",
		SharedBy: []string{"ana", "ben"},
		How:      household.Equally,
	}
	_, err := h.Split(t.Context(), huge)
	refused(t, err, "amount tooLarge")

	penny := household.CostDraft{
		ID:       "penny",
		Amount:   ptr(usd(1)),
		Currency: "USD",
		PayerID:  "ana",
		SharedBy: []string{"ana", "ben"},
		How:      household.Equally,
	}
	_, err = h.Split(t.Context(), penny)
	refused(t, err, "amount splitTooSmall")

	onlyPayer := household.CostDraft{
		ID:       "self",
		Amount:   ptr(usd(100)),
		Currency: "USD",
		PayerID:  "ana",
		SharedBy: []string{"ana"},
		How:      household.Equally,
	}
	_, err = h.Split(t.Context(), onlyPayer)
	refused(t, err, "sharedBy onlyPayer")
}
