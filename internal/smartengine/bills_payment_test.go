// SPDX-License-Identifier: MIT

package smartengine

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/smart"
)

func TestBL3WaitsFiveDaysAndIgnoresPurchasesRefundsAndCorrections(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	card := liabilityCard("card", "Rewards Card", 15, 50_00)
	card.OpeningBalance = usd(-500_00)
	buy := domain.Transaction{ID: "buy", AccountID: "card", Date: day(time.January, 5), Payee: "Shoe Shop", Desc: "Boots", Amount: usd(-100_00)}
	purchaseAfterDue := domain.Transaction{ID: "coffee", AccountID: "card", Date: day(time.June, 16), Payee: "Cafe", Desc: "Coffee", Amount: usd(-5_00)}
	refund := domain.Transaction{ID: "refund", AccountID: "card", Date: day(time.June, 18), Payee: "Shoe Shop", Desc: "Return", Amount: usd(50_00)}
	checkpoint := domain.Transaction{ID: "cp", AccountID: "card", Date: day(time.June, 18), Amount: usd(50_00), BalanceCheckpointAt: day(time.June, 18)}
	adjust := domain.Transaction{ID: "reconcile-adjust-1", AccountID: "card", Date: day(time.June, 18), Amount: usd(50_00)}
	billLinked := domain.Transaction{ID: "bill", AccountID: "checking", BillAccountID: "card", Date: day(time.June, 14), Amount: usd(-50_00)}
	transferEarly := domain.Transaction{ID: "early", AccountID: "card", TransferAccountID: "checking", Date: day(time.June, 10), Amount: usd(50_00)}
	unexplained := domain.Transaction{ID: "mystery", AccountID: "card", Date: day(time.June, 18), Payee: "Unknown Sender", Amount: usd(50_00)}

	t.Run("inside five day grace period is not alerted as missed", func(t *testing.T) {
		for _, d := range []int{18, 19, 20} {
			in := baseInput()
			in.Now = day(time.June, d)
			in.Accounts = []domain.Account{card}
			in.Transactions = []domain.Transaction{buy}
			if got := bl3MissedBill(in); len(got) != 0 {
				t.Errorf("June %d: inside five-day grace period, got %+v", d, got)
			}
		}
	})

	for name, tc := range map[string]struct {
		txns      []domain.Transaction
		wantAlert bool
	}{
		"purchase after due does not silence missed bill":    {[]domain.Transaction{buy, purchaseAfterDue}, true},
		"refund from prior merchant does not silence missed": {[]domain.Transaction{buy, refund}, true},
		"balance checkpoint does not silence missed":         {[]domain.Transaction{buy, checkpoint}, true},
		"reconcile adjustment does not silence missed":       {[]domain.Transaction{buy, adjust}, true},
		"bill linked payment settles due date":               {[]domain.Transaction{buy, billLinked}, false},
		"transfer before due date settles due date":          {[]domain.Transaction{buy, transferEarly}, false},
		"unexplained credit is not alerted as missed":        {[]domain.Transaction{buy, unexplained}, false},
	} {
		t.Run(name, func(t *testing.T) {
			in := baseInput()
			in.Now = day(time.June, 21)
			in.Accounts = []domain.Account{card}
			in.Transactions = tc.txns
			ins, ok := findInsight(bl3MissedBill(in), "SMART-BL3")
			if tc.wantAlert && (!ok || ins.Severity != smart.SeverityAlert) {
				t.Errorf("expected alert, got ok=%v ins=%+v", ok, ins)
			}
			if !tc.wantAlert && ok {
				t.Errorf("expected no alert, got %+v", ins)
			}
		})
	}
}

func TestBL4AndBL15IgnorePurchasesRefundsAndAdjustments(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	card := liabilityCard("card", "Rewards Card", 5, 50_00)
	card.OpeningBalance = usd(-500_00)
	buy := domain.Transaction{ID: "buy", AccountID: "card", Date: day(time.January, 5), Payee: "Shoe Shop", Amount: usd(-100_00)}
	purchaseNearDue := domain.Transaction{ID: "p1", AccountID: "card", Date: day(time.June, 5), Payee: "Cafe", Amount: usd(-12_00)}
	refundNearDue := domain.Transaction{ID: "r1", AccountID: "card", Date: day(time.June, 6), Payee: "Shoe Shop", Amount: usd(50_00)}
	purchaseMay := domain.Transaction{ID: "p2", AccountID: "card", Date: day(time.May, 6), Payee: "Cafe", Amount: usd(-12_00)}
	adjust := domain.Transaction{ID: "reconcile-adjust-1", AccountID: "card", Date: day(time.June, 6), Amount: usd(50_00)}
	unexplained := domain.Transaction{ID: "mystery", AccountID: "card", Date: day(time.June, 6), Payee: "Unknown Sender", Amount: usd(50_00)}

	for name, txns := range map[string][]domain.Transaction{
		"purchase":    {buy, purchaseNearDue, purchaseMay},
		"refund":      {buy, refundNearDue, purchaseMay},
		"adjustment":  {buy, adjust, purchaseMay},
		"unexplained": {buy, unexplained, purchaseMay},
	} {
		t.Run(name, func(t *testing.T) {
			in := baseInput()
			in.Now = day(time.June, 15)
			in.Accounts = []domain.Account{card}
			in.Transactions = txns
			if got := bl4Autopay(in); len(got) != 0 {
				t.Errorf("bl4Autopay falsely treated %s as autopay: %+v", name, got)
			}
			if got := bl15GracePeriod(in); len(got) != 0 {
				t.Errorf("bl15GracePeriod falsely treated %s as payment: %+v", name, got)
			}
		})
	}
}
