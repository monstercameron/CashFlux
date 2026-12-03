// SPDX-License-Identifier: MIT

package store

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestSampleTravelCardUsesNegativeOwedSign(t *testing.T) {
	ds := SampleDataset()
	var found bool
	for _, a := range ds.Accounts {
		if a.ID == "acct-travelcard" {
			found = true
			if a.LiabilitySign != domain.LiabilityNegativeOwed {
				t.Fatalf("acct-travelcard LiabilitySign = %q, want %q", a.LiabilitySign, domain.LiabilityNegativeOwed)
			}
			if a.InflowSign() != 1 {
				t.Fatalf("acct-travelcard InflowSign() = %d, want +1", a.InflowSign())
			}
		}
	}
	if !found {
		t.Fatal("acct-travelcard not found in SampleDataset")
	}
}
