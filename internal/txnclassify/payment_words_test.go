// SPDX-License-Identifier: MIT

package txnclassify

import "testing"

func TestReadsLikeDebtPayment(t *testing.T) {
	for words, want := range map[string]bool{
		"Payment thank you": true, "AUTOPAY": true, "Debt payments": true, "Loan payoff": true,
		"": false, "Corner shop": false, "Refund of a payment": false, "Statement credit": false,
	} {
		if got := ReadsLikeDebtPayment(words); got != want {
			t.Errorf("%q: %v", words, got)
		}
	}
}
