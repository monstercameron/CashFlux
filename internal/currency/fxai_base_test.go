// SPDX-License-Identifier: MIT

package currency

import "testing"

func TestAnAnswerAboutAnotherMainCurrency(t *testing.T) {
	if _, _, err := ParseFXReply(`{"base":"EUR","asOf":"2026-03-17","rates":{"GBP":1.17}}`, "USD"); err == nil {
		t.Error("euros were taken for dollars")
	}
	if rates, _, err := ParseFXReply(`{"base":" usd ","asOf":"2026-03-17","rates":{"GBP":1.27}}`, "USD"); err != nil || rates["GBP"].String() != "1.27" {
		t.Errorf("got %v, %v", rates, err)
	}
}
