// SPDX-License-Identifier: MIT

package taxgather

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestOnlyWordsForDonationsAndInterestCount(t *testing.T) {
	start, end, err := YearBounds(2026)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name               string
		donation, interest bool
	}{
		{"Charitable giving", true, false},
		{"Charities", true, false},
		{"Donations", true, false},
		{"Tithe", true, false},
		{"Church tithing", true, false},
		{"Gifts/Giving", true, false},
		{"Thanksgiving", false, false},
		{"Christmas gifts", false, false},
		{"Mortgage interest", false, true},
		{"INTEREST-PAID", false, true},
		{"Interests & hobbies", false, false},
		{"Interest-free phone plan", false, false},
		{"Phone (interest free)", false, false},
	} {
		for _, by := range []string{"category", "tag"} {
			txn := domain.Transaction{ID: "t", CategoryID: "c", Payee: "Shop", Date: start.Add(24 * time.Hour), Amount: money.New(-30_000, "USD")}
			category := domain.Category{ID: "c", Name: c.name}
			if by == "tag" {
				category.Name, txn.Tags = "Other", []string{"2026", c.name}
			}
			s, err := Gather([]domain.Transaction{txn}, []domain.Category{category}, 2026, start, end, currency.Rates{Base: "USD"})
			if err != nil {
				t.Fatal(err)
			}
			want := func(counts bool) Bucket {
				if counts {
					return Bucket{Count: 1, Total: 30_000}
				}
				return Bucket{}
			}
			if s.Charitable != want(c.donation) {
				t.Errorf("%s %q: donations %+v, want %+v", by, c.name, s.Charitable, want(c.donation))
			}
			if s.InterestPaid != want(c.interest) {
				t.Errorf("%s %q: interest %+v, want %+v", by, c.name, s.InterestPaid, want(c.interest))
			}
		}
	}
}
