// SPDX-License-Identifier: MIT

package repay

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// On $5,500.00 at 24 % the bank charges 2 % a month, $110.00. The bill of the card is due on the 5th.
func TestWhatTheBankOfACardStillCharges(t *testing.T) {
	entry := func(on time.Time, amount int64, what string) domain.Transaction {
		return domain.Transaction{ID: what + on.String(), AccountID: "card", Date: on, Amount: money.New(amount, "USD"), Payee: what}
	}
	payment := entry(day(2026, 3, 3), 500_00, "Payment")
	payment.TransferAccountID = "checking"
	for name, c := range map[string]struct {
		apr       float64
		owed      int64
		rows      []domain.Transaction
		confirmed time.Time
		statement int
		today     int // of March 2026
		want      int64
		// next is what the payment of 5 April is charged: the same, and 2 % on what is owed with it.
		next int64
	}{
		"nothing is entered":                 {apr: 24, owed: 5_500_00, today: 1, want: 110_00, next: 110_00 + 112_20},
		"0 %":                                {apr: 0, owed: 5_500_00, today: 1},
		"paid before the bank charges":       {apr: 24, owed: 5_000_00, rows: []domain.Transaction{payment}, today: 4, want: 110_00, next: 110_00 + 102_20},
		"the bill's day has passed":          {apr: 24, owed: 5_500_00, today: 31, want: 110_00, next: 110_00 + 112_20},
		"entered":                            {apr: 24, owed: 5_607_00, rows: []domain.Transaction{entry(day(2026, 3, 2), -107_00, "Interest")}, today: 4, next: 112_14},
		"entered for a later day":            {apr: 24, owed: 5_500_00, rows: []domain.Transaction{entry(day(2026, 3, 20), -107_00, "Interest")}, today: 4, want: 107_00, next: 107_00 + 112_14},
		"entered last month":                 {apr: 24, owed: 5_500_00, rows: []domain.Transaction{entry(day(2026, 2, 28), -107_00, "Interest")}, today: 4, want: 110_00, next: 110_00 + 112_20},
		"a purchase is no interest":          {apr: 24, owed: 5_500_00, rows: []domain.Transaction{entry(day(2026, 3, 2), -107_00, "Shop")}, today: 4, want: 110_00, next: 110_00 + 112_20},
		"confirmed before the bill's day":    {apr: 24, owed: 5_500_00, confirmed: day(2026, 3, 2), today: 9, want: 110_00, next: 110_00 + 112_20},
		"confirmed after it":                 {apr: 24, owed: 5_500_00, confirmed: day(2026, 3, 8), today: 9, next: 110_00},
		"confirmed before the statement":     {apr: 24, owed: 5_500_00, confirmed: day(2026, 3, 8), statement: 25, today: 9, want: 110_00, next: 110_00 + 112_20},
		"paid off":                           {apr: 24, owed: 0, today: 4},
		"more was paid than was owed":        {apr: 24, owed: -20_00, today: 4},
		"more interest than any payment has": {apr: 36, owed: 90_000_00, today: 4, want: 2_700_00, next: 2_700_00 + 2_781_00},
	} {
		t.Run(name, func(t *testing.T) {
			card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", InterestRateAPR: &c.apr,
				LiabilitySign: domain.LiabilityNegativeOwed, DueDayOfMonth: 5, StatementDay: c.statement, BalanceAsOf: c.confirmed}
			h := Household{Today: day(2026, 3, c.today), Rows: func(string) []domain.Transaction { return c.rows },
				Stated: func(domain.Account) (int64, bool) { return -c.owed, true }}
			got, err := h.BankCharge(card)
			if err != nil || got != c.want {
				t.Errorf("the bank still charges %d, want %d, %v", got, c.want, err)
			}
			open, err := h.ChargedByBank(card, Open{Due: day(2026, 4, 5)})
			if err != nil {
				t.Fatal(err)
			}
			if c.owed > 0 && (open.Interest == nil || *open.Interest != c.next) || c.owed <= 0 && open.Interest != nil {
				t.Errorf("the next payment is charged %v, want %d", open.Interest, c.next)
			}
		})
	}
}

// A card that keeps what is owed above zero is charged like any other, and a loan by the app and not by its bank.
func TestTheBankChargesCardsOfBothSigns(t *testing.T) {
	apr := 24.0
	card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", InterestRateAPR: &apr, LiabilitySign: domain.LiabilityPositiveOwed}
	h := Household{Today: day(2026, 3, 9), Stated: func(domain.Account) (int64, bool) { return -5_500_00, true }, Rows: func(string) []domain.Transaction {
		return []domain.Transaction{{AccountID: "card", Date: day(2026, 3, 2), Amount: money.New(110_00, "USD"), Payee: "Interest"}}
	}}
	if got, err := h.BankCharge(card); err != nil || got != 0 {
		t.Errorf("the entered interest is charged again: %d, %v", got, err)
	}
	card.Type = domain.TypeLoan
	if got, err := h.BankCharge(card); err != nil || got != 0 {
		t.Errorf("the bank of a loan charges %d, %v", got, err)
	}
}

// bank-charge.tsv is what formal/lean/generate/DebtGoal.lean wrote from the definitions that "the entered interest takes the
// place of the expected one" and "Debt and Goals owe the same next month" are proved about.
func TestTheBankChargesWhatIsProved(t *testing.T) {
	vectors(t, "bank-charge.tsv", 6, func(v []int64) {
		owed, paid, entered, apr := v[0], v[1], v[2], float64(v[3])/100
		card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", InterestRateAPR: &apr, LiabilitySign: domain.LiabilityNegativeOwed}
		rows := []domain.Transaction{{AccountID: "card", TransferAccountID: "checking", Date: day(2026, 3, 3), Amount: money.New(paid, "USD")}}
		if entered >= 0 {
			rows = append(rows, domain.Transaction{AccountID: "card", Date: day(2026, 3, 2), Amount: money.New(-entered, "USD"), Payee: "Interest"})
		}
		h := Household{Today: day(2026, 3, 9), Rows: func(string) []domain.Transaction { return rows }, Stated: func(domain.Account) (int64, bool) { return -owed, true }}
		if got, err := h.BankCharge(card); err != nil || got != v[4] {
			t.Errorf("%v: the bank charges %d, %v", v, got, err)
		}
		if open, err := h.ChargedByBank(card, Open{Due: day(2026, 4, 5)}); err != nil || *open.Interest != v[5] {
			t.Errorf("%v: the next payment is charged %d, %v", v, *open.Interest, err)
		}
	})
}
