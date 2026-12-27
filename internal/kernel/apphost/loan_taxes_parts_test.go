// SPDX-License-Identifier: MIT

package apphost

import (
	"maps"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func payPart(t *testing.T, h *Host, id string, day time.Time, amount int64) {
	t.Helper()
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
		ID: id, FromAccountID: "checking", ToAccountID: "home", Amount: money.New(amount, "USD"), Day: day,
	}); err != nil {
		t.Fatal(err)
	}
}

func setPayment(t *testing.T, h *Host, id string, change func(edit *transactions.Edit)) {
	t.Helper()
	form, err := h.Transactions.Form(t.Context(), transfer.RowID(id, "in"), transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	change(&form.Edit)
	if _, err := h.Transactions.Edit(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
}

// Somebody who paid $1,500.00 in two halves got no taxes and insurance at all, and neither did a payment that was
// typed as $150.00 and corrected. They come with what completes the payment, once.
func TestTaxesComeWithThePaymentThatCompletesADueDate(t *testing.T) {
	type steps = func(t *testing.T, h *Host)
	pay := func(id string, day int, amount int64) steps {
		return func(t *testing.T, h *Host) { payPart(t, h, id, utcOn(2026, 3, day), amount) }
	}
	to := func(id string, amount int64) steps {
		return func(t *testing.T, h *Host) {
			setPayment(t, h, id, func(edit *transactions.Edit) { size := money.New(amount, "USD"); edit.Amount = &size })
		}
	}
	on := func(id string, day int) steps {
		return func(t *testing.T, h *Host) {
			setPayment(t, h, id, func(edit *transactions.Edit) { edit.Day = utcOn(2026, 3, day) })
		}
	}
	remove := func(id string) steps {
		return func(t *testing.T, h *Host) {
			if _, err := h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, h, transfer.RowID(id, "in"))}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, c := range map[string]struct {
		steps []steps
		want  string // the day, or empty without an entry
	}{
		"half":                       {[]steps{pay("a", 3, 750_00)}, ""},
		"two halves":                 {[]steps{pay("a", 3, 750_00), pay("b", 10, 750_00)}, "03-10"},
		"two halves, entered late":   {[]steps{pay("b", 10, 750_00), pay("a", 3, 750_00)}, "03-10"},
		"three parts":                {[]steps{pay("a", 3, 500_00), pay("b", 5, 500_00), pay("c", 9, 500_00)}, "03-09"},
		"halves and something extra": {[]steps{pay("a", 3, 750_00), pay("b", 10, 750_00), pay("c", 12, 750_00)}, "03-10"},
		"the first half is removed":  {[]steps{pay("a", 3, 750_00), pay("b", 10, 750_00), remove("a")}, ""},
		"the second half is removed": {[]steps{pay("a", 3, 750_00), pay("b", 10, 750_00), remove("b")}, ""},
		"extra takes the place":      {[]steps{pay("a", 3, 750_00), pay("b", 10, 750_00), pay("c", 12, 750_00), remove("b")}, "03-12"},
		"corrected":                  {[]steps{pay("a", 3, 150_00), to("a", 1_500_00)}, "03-03"},
		"a typing mistake":           {[]steps{pay("a", 3, 1_500_00), to("a", 150_00)}, ""},
		"half of it is lower":        {[]steps{pay("a", 3, 750_00), pay("b", 10, 750_00), to("a", 700_00)}, ""},
		"another day":                {[]steps{pay("a", 3, 750_00), pay("b", 10, 750_00), on("a", 12)}, "03-12"},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 3, 14).Add(12 * time.Hour)
			h := mortgageWithTaxes(t, &now, 15)
			for _, step := range c.steps {
				step(t, h)
			}
			want := map[string]string{}
			if c.want != "" {
				want["2026-03"] = c.want
			}
			if got := taxesOf(t, h); !maps.Equal(got, want) {
				t.Errorf("taxes and insurance %v, want %v", got, want)
			}
		})
	}
}

// Undo of the part that completed a payment takes its taxes and insurance along, and doing it again brings them back.
func TestUndoOfAPartTakesItsTaxesBack(t *testing.T) {
	now := utcOn(2026, 3, 14).Add(12 * time.Hour)
	h := mortgageWithTaxes(t, &now, 15)
	payPart(t, h, "a", utcOn(2026, 3, 3), 750_00)
	before := transactionsOf(t, h)
	receipt, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
		ID: "b", FromAccountID: "checking", ToAccountID: "home", Amount: money.New(750_00, "USD"), Day: utcOn(2026, 3, 10),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := taxesOf(t, h); len(got) != 1 {
		t.Fatalf("taxes and insurance %v after both halves", got)
	}
	if _, err := h.Kernel.Undo(t.Context(), receipt.Receipt); err != nil {
		t.Fatal(err)
	}
	if after := transactionsOf(t, h); len(after) != len(before) || len(taxesOf(t, h)) != 0 {
		t.Errorf("%d entries after undo, %d before", len(after), len(before))
	}
	payPart(t, h, "b", utcOn(2026, 3, 10), 750_00)
	if got := taxesOf(t, h); !maps.Equal(got, map[string]string{"2026-03": "03-10"}) {
		t.Errorf("taxes and insurance %v when it was paid again", got)
	}
}

// Another amount for taxes and insurance rewrote those of all months before, and with them what is owed. It counts
// from the next payment on.
func TestANewAmountForTaxesLeavesWhatIsBooked(t *testing.T) {
	size := func(amount int64) *money.Money { m := money.New(amount, "USD"); return &m }
	for name, c := range map[string]struct {
		paid              int64
		payment, includes *money.Money
		next              int64 // what the payment of March brings
	}{
		"lower":                 {1_500_00, size(1_400_00), size(100_00), 100_00},
		"none":                  {1_500_00, size(1_500_00), nil, 0},
		"higher":                {1_500_00, size(1_600_00), size(300_00), 300_00},
		"higher, extra is paid": {1_700_00, size(1_600_00), size(300_00), 300_00},
		"higher alone":          {1_500_00, size(1_500_00), size(300_00), 300_00},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 1, 15).Add(12 * time.Hour)
			h := mortgageWithTaxes(t, &now, 15)
			payPart(t, h, "jan", now, c.paid)
			now = utcOn(2026, 2, 15).Add(12 * time.Hour)
			payPart(t, h, "feb", now, c.paid)
			now = utcOn(2026, 3, 10).Add(12 * time.Hour)
			booked, owed := taxesOf(t, h), *loanPage(t, h).Loan.Owed

			form, err := h.Loans.Form(t.Context(), "home")
			if err != nil {
				t.Fatal(err)
			}
			edit := form.Edit
			edit.Payment, edit.Includes = c.payment, c.includes
			seen, err := h.Loans.PreviewTerms(t.Context(), edit.Terms)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.Loans.SetTerms(t.Context(), edit); err != nil {
				t.Fatal(err)
			}
			if got, is := taxesOf(t, h), *loanPage(t, h).Loan.Owed; seen.Months != 0 || !seen.OwedChange.IsZero() || is != owed || !maps.Equal(got, booked) {
				t.Errorf("the preview changes %d months by %v, owed %v became %v and %v became %v", seen.Months, seen.OwedChange, owed, is, booked, got)
			}
			payPart(t, h, "mar", now, 1_600_00)
			got := int64(0)
			for _, row := range transactionsOf(t, h) {
				if row.ID == "loan-included-home-2026-03" {
					got = -row.Amount.Amount
				}
			}
			if got != c.next {
				t.Errorf("the payment of March brings %d for taxes and insurance, want %d", got, c.next)
			}
		})
	}
}

// Bills counts $200.00 on top of a payment for the next due date and asks for $1,300.00 then. Those two are a whole
// payment, but no taxes and insurance were booked for that date.
func TestAPartOnTopBringsTaxesWithTheNextPayment(t *testing.T) {
	for name, c := range map[string]struct {
		top, next int64
		want      map[string]string
	}{
		"nothing on top":           {0, 1_300_00, map[string]string{"2026-03": "03-02"}},
		"a part, and the rest":     {200_00, 1_300_00, map[string]string{"2026-03": "03-02", "2026-04": "04-15"}},
		"a part, and too little":   {200_00, 1_299_99, map[string]string{"2026-03": "03-02"}},
		"a part, and a whole one":  {200_00, 1_500_00, map[string]string{"2026-03": "03-02", "2026-04": "04-15"}},
		"a whole one on top":       {1_500_00, 100_00, map[string]string{"2026-03": "03-02"}},
		"a whole one on top, next": {1_500_00, 1_500_00, map[string]string{"2026-03": "03-02", "2026-04": "04-15"}},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 3, 2).Add(12 * time.Hour)
			h := mortgageWithTaxes(t, &now, 15)
			payPart(t, h, "mar", utcOn(2026, 3, 2), 1_500_00)
			now = utcOn(2026, 3, 9).Add(12 * time.Hour)
			if c.top > 0 {
				payPart(t, h, "top", utcOn(2026, 3, 9), c.top)
			}
			now = utcOn(2026, 4, 15).Add(12 * time.Hour)
			payPart(t, h, "apr", utcOn(2026, 4, 15), c.next)
			if got := taxesOf(t, h); !maps.Equal(got, c.want) {
				t.Errorf("taxes and insurance on %v, want %v", got, c.want)
			}
		})
	}
}
