// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
)

// A fund for a year of retirement holds bonds too, so the example does not count it as stocks.
func TestTheExampleSortsItsRetirementFundAsMixed(t *testing.T) {
	_, h := emptyHost(t)
	if _, err := h.Setup.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	fund, err := h.Investments.Holding(t.Context(), "hold-401k-tdf")
	if err != nil || fund.Details.Class != investments.MixedFunds {
		t.Fatalf("%+v, %v", fund, err)
	}
	page, err := h.Investments.Page(t.Context(), investments.View{Months: 12})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range page.Mix.By[0].Parts {
		if part.ID == string(investments.MixedFunds) && part.Value.Amount == *fund.Value {
			return
		}
	}
	t.Errorf("mixed funds are not a part of their own: %+v", page.Mix.By[0].Parts)
}
