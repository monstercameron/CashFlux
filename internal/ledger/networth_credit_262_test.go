// SPDX-License-Identifier: MIT

package ledger

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNetWorthPreservesCreditCardOverpaymentDirection_262(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	checking := domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(100000, "USD"), // $1,000.00
	}

	cases := []struct {
		name      string
		sign      domain.LiabilitySign
		opening   int64
		txnDelta  int64 // single transaction delta in account's stored convention
		wantNet   int64
		wantAsset int64
		wantLiab  int64
	}{
		// Positive-owed convention (created via "amount you owe" form):
		{name: "pos-owed debt $100", sign: domain.LiabilityPositiveOwed, opening: 10000, txnDelta: 0, wantNet: 90000, wantAsset: 100000, wantLiab: 10000},
		{name: "pos-owed zero", sign: domain.LiabilityPositiveOwed, opening: 10000, txnDelta: -10000, wantNet: 100000, wantAsset: 100000, wantLiab: 0},
		{name: "pos-owed overpayment +$20", sign: domain.LiabilityPositiveOwed, opening: 10000, txnDelta: -12000, wantNet: 102000, wantAsset: 102000, wantLiab: 0},
		{name: "pos-owed overpayment +$120", sign: domain.LiabilityPositiveOwed, opening: 10000, txnDelta: -22000, wantNet: 112000, wantAsset: 112000, wantLiab: 0},
		// Negative-owed convention (sample household style):
		{name: "neg-owed debt $120", sign: domain.LiabilityNegativeOwed, opening: -10000, txnDelta: -2000, wantNet: 88000, wantAsset: 100000, wantLiab: 12000},
		{name: "neg-owed zero", sign: domain.LiabilityNegativeOwed, opening: -10000, txnDelta: 10000, wantNet: 100000, wantAsset: 100000, wantLiab: 0},
		{name: "neg-owed overpayment +$20", sign: domain.LiabilityNegativeOwed, opening: -10000, txnDelta: 12000, wantNet: 102000, wantAsset: 102000, wantLiab: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			card := domain.Account{
				ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
				LiabilitySign: tc.sign, Currency: "USD", OpeningBalance: money.New(tc.opening, "USD"),
				OwnerID: "m1",
			}
			var txns []domain.Transaction
			if tc.txnDelta != 0 {
				txns = append(txns, domain.Transaction{
					ID: "t1", AccountID: "card", Amount: money.New(tc.txnDelta, "USD"),
				})
			}
			accounts := []domain.Account{checking, card}
			net, assets, liabs, err := NetWorth(accounts, txns, rates)
			if err != nil {
				t.Fatalf("NetWorth: %v", err)
			}
			if net.Amount != tc.wantNet || assets.Amount != tc.wantAsset || liabs.Amount != tc.wantLiab {
				t.Fatalf("got net=%d assets=%d liabs=%d, want net=%d assets=%d liabs=%d",
					net.Amount, assets.Amount, liabs.Amount, tc.wantNet, tc.wantAsset, tc.wantLiab)
			}
			byOwner, err := NetByOwner([]domain.Account{card}, txns, rates)
			if err != nil {
				t.Fatalf("NetByOwner: %v", err)
			}
			wantOwner := tc.wantNet - 100000
			if byOwner["m1"].Amount != wantOwner {
				t.Fatalf("NetByOwner[m1] = %d, want %d", byOwner["m1"].Amount, wantOwner)
			}
		})
	}
}
