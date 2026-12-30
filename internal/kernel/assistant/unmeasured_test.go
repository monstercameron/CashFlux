// SPDX-License-Identifier: MIT

package assistant

import (
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// The limits from which a payment is large are in dollars. A household with francs only, without a rate for the
// dollar, is told that a payment could not be checked, and by which rate.
func TestTheRateThatALargePaymentNeedsIsNamed(t *testing.T) {
	francs := func(minor int64) money.Money { return money.New(minor, "CHF") }
	for name, tc := range map[string]struct {
		last  int64 // the last payment; the ones before are 20 francs
		rated bool
		large int
		want  []string
	}{
		"much larger, no rate":   {last: 900_00, want: []string{"USD"}},
		"much larger and a rate": {last: 900_00, rated: true, large: 1},
		"as always":              {last: 20_00},
	} {
		t.Run(name, func(t *testing.T) {
			h := &home{Fixture: kerneltest.New(t), service: &fakeService{answer: says("")}}
			h.API = NewWith(h.Kernel, Outside{Talker: h.service})
			h.set(t, func(s *settings.Settings) {
				s.BaseCurrency, s.FXRates = "CHF", nil
				if tc.rated {
					s.FXRates = currency.Quotes(map[string]float64{"USD": 0.9})
				}
			})
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("ch", "Zurich", domain.TypeChecking, francs(5000_00)))
			for i := range 6 {
				kerneltest.Seed(t, h.Fixture, kernel.Transactions, domain.Transaction{ID: fmt.Sprint("p", i), AccountID: "ch", Date: day(2, 1+4*i), Payee: "Migros", Desc: "Migros", Amount: francs(-20_00), Reviewed: true})
			}
			kerneltest.Seed(t, h.Fixture, kernel.Transactions, domain.Transaction{ID: "last", AccountID: "ch", Date: day(3, 15), Payee: "Migros", Desc: "Migros", Amount: francs(-tc.last), Reviewed: true})
			got := must(h.Insights(t.Context()))(t)
			large := 0
			for _, f := range got.Findings {
				if f.Says.Kind == FoundLarge {
					large++
				}
			}
			if large != tc.large || !slices.Equal(got.Unchecked, tc.want) {
				t.Errorf("%d large payments and unchecked %v, want %d and %v", large, got.Unchecked, tc.large, tc.want)
			}
			said, _ := h.put(t, "c", "q", "does anything look unusual")
			at := slices.IndexFunc(said.Says, func(f Fact) bool { return f.Kind == SayUnchecked })
			if (at >= 0) != (tc.want != nil) || at >= 0 && !slices.Equal(said.Says[at].Currencies, tc.want) {
				t.Errorf("the answer says %+v", said.Says)
			}
		})
	}
}
