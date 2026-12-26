// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestMemberScopeFiltersJointSpendingAndSurfacesCardsOwed(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "priya", Name: "Priya"},
		domain.Member{ID: "marcus", Name: "Marcus"},
	)
	joint := account("joint", "USD", 500000)
	joint.OwnerID = domain.GroupOwnerID
	card := account("visa", "USD", -42000)
	card.Class, card.Type, card.LiabilitySign, card.OwnerID = domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityNegativeOwed, domain.GroupOwnerID
	kerneltest.Seed(t, f, kernel.Accounts, joint, card)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t-priya", AccountID: "joint", Date: on(3, 10), Payee: "Market", CategoryID: "food", Amount: usd(-10000), MemberID: "priya"},
		domain.Transaction{ID: "t-marcus", AccountID: "joint", Date: on(3, 11), Payee: "Gadgets", CategoryID: "fun", Amount: usd(-35000), MemberID: "marcus"},
	)

	priyaPage := home(t, api, "priya", dashboard.TileMonth)
	if priyaPage.Tiles.Month == nil {
		t.Fatal("missing Month tile")
	}
	if priyaPage.Tiles.Month.Spending.Amount != usd(10000) {
		t.Errorf("Priya's spending = %v, want $100 (must exclude Marcus's $350 on joint checking)", priyaPage.Tiles.Month.Spending.Amount)
	}
	if priyaPage.Spendable.CardsOwed.Amount != usd(42000) {
		t.Errorf("CardsOwed = %v, want $420", priyaPage.Spendable.CardsOwed.Amount)
	}
}
