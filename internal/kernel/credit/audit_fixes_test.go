// SPDX-License-Identifier: MIT

package credit_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLateCardKeepsOverdueDueDate(t *testing.T) {
	for _, tc := range []struct {
		name       string
		today      time.Time
		withBill   bool
		wantLate   bool
		wantJudged int
	}{
		{"4 days late no bill", on(2026, 12, 29), false, false, 2},
		{"6 days late no bill", on(2026, 12, 31), false, true, 3},
		{"next month no bill", on(2027, 1, 2), false, true, 3},
		{"next month with bill", on(2027, 1, 2), true, true, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := with(card("my-card", 500_00, 2000_00), func(a *domain.Account) {
				a.DueDayOfMonth = 25
				a.MinPayment = usd(50_00)
				apr := 20.0
				a.InterestRateAPR = &apr
			})
			f, api := household(t, c)
			f.Clock.Set(tc.today.Add(12 * time.Hour))
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "buy", AccountID: "my-card", Date: on(2026, 10, 1), Amount: usd(-600_00), Desc: "Purchase"},
			)
			pay(t, f, "oct", "my-card", on(2026, 10, 25), 50_00)
			pay(t, f, "nov", "my-card", on(2026, 11, 25), 50_00)
			if tc.withBill {
				kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
					ID: "bill", Label: "My Card bill", AccountID: "checking",
					PaysAccountID: "my-card", Amount: usd(-50_00),
					Cadence: domain.CadenceMonthly, NextDue: on(2026, 12, 25),
				})
			}
			got := page(t, api, "")
			if len(got.Cards) != 1 {
				t.Fatalf("got %d cards, want 1", len(got.Cards))
			}
			cd := got.Cards[0]
			wantDue := on(2026, 12, 25)
			if !cd.Due.Equal(wantDue) {
				t.Errorf("Card.Due = %s, want %s (DuePaid=%v)", cd.Due.Format(time.DateOnly), wantDue.Format(time.DateOnly), cd.DuePaid)
			}
			if cd.DuePaid {
				t.Errorf("Card.DuePaid = true, want false")
			}
			if cd.DueLeast == nil || *cd.DueLeast != usd(50_00) {
				t.Errorf("Card.DueLeast = %v, want %v", cd.DueLeast, usd(50_00))
			}
			if (len(got.Late) > 0) != tc.wantLate {
				t.Errorf("len(Late) = %d, wantLate=%v", len(got.Late), tc.wantLate)
			}
			if got.Payments.Judged != tc.wantJudged {
				t.Errorf("Payments.Judged = %d, want %d", got.Payments.Judged, tc.wantJudged)
			}
		})
	}
}

func TestCanPayFalseWithoutFundingAccount(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(on(2026, 12, 29).Add(12 * time.Hour))
	solo := with(card("solo", 400_00, 1000_00), func(a *domain.Account) {
		a.DueDayOfMonth = 15
		a.MinPayment = usd(50_00)
		apr := 20.0
		a.InterestRateAPR = &apr
	})
	kerneltest.Seed(t, f, kernel.Accounts, solo)
	got := page(t, credit.New(f.Kernel), "")
	if !got.CanEdit {
		t.Fatalf("CanEdit = false, want true")
	}
	if got.CanPay {
		t.Fatalf("CanPay = true with no funding account, want false")
	}
}

func TestCreditSharedOnlyFlag(t *testing.T) {
	mine := with(card("mine", 300_00, 1000_00), func(a *domain.Account) { a.OwnerID = "sam" })
	_, api := household(t, mine)
	got := page(t, api, "none")
	if !got.SharedOnly || got.Member != "" || len(got.Cards) != 0 {
		t.Fatalf("MemberID=none: SharedOnly=%v Member=%q len(Cards)=%d, want true, \"\", 0", got.SharedOnly, got.Member, len(got.Cards))
	}
}

func TestCardWithDueDayAndNoMinimumFlagsMissingMinimum(t *testing.T) {
	noMin := with(card("nomin", 400_00, 2000_00), func(a *domain.Account) {
		a.DueDayOfMonth = 15
		a.MinPayment = money.Money{}
	})
	paidOff := with(card("zero", 0, 2000_00), func(a *domain.Account) {
		a.DueDayOfMonth = 15
		a.MinPayment = money.Money{}
	})
	_, api := household(t, noMin, paidOff)
	got := page(t, api, "")
	for _, c := range got.Cards {
		switch c.AccountID {
		case "nomin":
			if !c.MissingMinimum {
				t.Errorf("nomin: MissingMinimum = false, want true")
			}
		case "zero":
			if c.MissingMinimum {
				t.Errorf("zero: MissingMinimum = true, want false when nothing is owed")
			}
		}
	}
}

func TestBlankCreditLimitCurrencyDoesNotEmitEmptyMissingCode(t *testing.T) {
	bad := with(card("blank-lim", 400_00, 0), func(a *domain.Account) {
		a.CreditLimit = money.Money{Amount: 5000_00, Currency: ""}
	})
	_, api := household(t, bad)
	got := page(t, api, "")
	if len(got.Cards) != 1 || got.Cards[0].State != credit.NoLimit {
		t.Fatalf("Card = %+v, want State=noLimit", got.Cards)
	}
	for _, code := range got.Answer.Missing {
		if code == "" {
			t.Errorf("Answer.Missing contains empty currency code: %+v", got.Answer.Missing)
		}
	}
}
