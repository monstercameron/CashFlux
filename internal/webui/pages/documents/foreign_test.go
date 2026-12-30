// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
)

// Foreign money has its own sign, no sum mixes two currencies, and the form of such a line waits for what the
// account was charged.
func TestTheReviewShowsEachCurrencyByItself(t *testing.T) {
	f := household(t)
	area := documents.New(f.Kernel)
	file := documents.File{Name: "Trip.csv", Data: []byte("Date,Description,Amount,Currency\n2026-07-05,Bakery,-1250.00,RUB\n2026-07-06,Sushi,-3200,JPY\n2026-07-07,Diner,-20.00,USD\n")}
	if _, err := area.Read(t.Context(), "trip", file); err != nil {
		t.Fatal(err)
	}
	s := f.Open(t, "/documents", "/documents?review=trip", page.Page(area), page.Copy)
	shows(s, "That is $0 in and $20 + ¥3,200 + RUB 1,250 out.")
	hides(s, "$3,200")
	hides(s, "$1,250")

	if _, err := area.Answer(t.Context(), "trip", documents.QuestionAccount, "checking"); err != nil {
		t.Fatal(err)
	}
	s = f.Open(t, "/documents", "/documents?review=trip&line=edit:3", page.Page(area), page.Copy)
	shows(s, "That is $0 in and $20 out.", "It is in JPY, and the account is not.")
	hides(s, "$3,200")
	if got := s.Field("Amount").Value(); got != "" {
		t.Errorf("the form proposes %q dollars for 3,200 yen", got)
	}
}
