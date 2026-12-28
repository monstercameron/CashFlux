// SPDX-License-Identifier: MIT

package saving_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReadSharedMatchesRead(t *testing.T) {
	apr := 19.99
	card := account("cc", domain.TypeCreditCard, usd(-600_00))
	card.InterestRateAPR = &apr
	card.MinPayment = usd(40_00)
	card.DueDayOfMonth = 25

	f := home(t,
		account("chk", domain.TypeChecking, usd(3500_00)),
		account("sav", domain.TypeSavings, usd(2000_00)),
		card,
	)
	usual(t, f, 5000_00, 2200_00)
	kerneltest.Seed(t, f, kernel.Recurring,
		bill("rent", usd(-1500_00), day(3, 28)),
		bill("internet", usd(-80_00), day(3, 22)),
	)
	kerneltest.Seed(t, f, kernel.Goals,
		monthly("emergency", 1, usd(300_00)),
		goal("trip", usd(400_00)),
	)
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{
		ID: "em-1", FromID: "chk", DestinationID: "sav", Amount: usd(250_00), Currency: "USD", Note: "Move to savings",
	})

	var plain, shared saving.Book
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		var err error
		if plain, err = saving.Read(r, f.Kernel.Now()); err != nil {
			return struct{}{}, err
		}
		accts, err := kernel.List(r, kernel.Accounts)
		if err != nil {
			return struct{}{}, err
		}
		txns, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return struct{}{}, err
		}
		items, err := kernelread.Recurring(r)
		if err != nil {
			return struct{}{}, err
		}
		shared, err = saving.ReadShared(r, f.Kernel.Now(), accts, txns, items)
		return struct{}{}, err
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}

	if !reflect.DeepEqual(shared.All, plain.All) {
		t.Errorf("All mismatch:\nshared=%+v\n plain=%+v", shared.All, plain.All)
	}
	if !reflect.DeepEqual(shared.Goals, plain.Goals) {
		t.Errorf("Goals mismatch:\nshared=%+v\n plain=%+v", shared.Goals, plain.Goals)
	}
	if !reflect.DeepEqual(shared.Month, plain.Month) {
		t.Errorf("Month mismatch:\nshared=%+v\n plain=%+v", shared.Month, plain.Month)
	}
	if !reflect.DeepEqual(shared.Left, plain.Left) {
		t.Errorf("Left mismatch: shared=%v plain=%v", shared.Left, plain.Left)
	}
	if !reflect.DeepEqual(shared.Holders(), plain.Holders()) {
		t.Errorf("Holders mismatch:\nshared=%+v\n plain=%+v", shared.Holders(), plain.Holders())
	}
	pFree, pSpend, err := plain.FreeForGoals(saving.View{})
	if err != nil {
		t.Fatalf("plain.FreeForGoals: %v", err)
	}
	sFree, sSpend, err := shared.FreeForGoals(saving.View{})
	if err != nil {
		t.Fatalf("shared.FreeForGoals: %v", err)
	}
	if !reflect.DeepEqual(sFree, pFree) || !reflect.DeepEqual(sSpend, pSpend) {
		t.Errorf("FreeForGoals mismatch: shared=(%v,%v) plain=(%v,%v)", sFree, sSpend, pFree, pSpend)
	}
	pShares, pOK, err := plain.Shares()
	if err != nil {
		t.Fatalf("plain.Shares: %v", err)
	}
	sShares, sOK, err := shared.Shares()
	if err != nil {
		t.Fatalf("shared.Shares: %v", err)
	}
	if sOK != pOK || !reflect.DeepEqual(sShares, pShares) {
		t.Errorf("Shares mismatch: shared=(%v,%v) plain=(%v,%v)", sShares, sOK, pShares, pOK)
	}
	pToSpend, err := plain.ToSpend(saving.View{})
	if err != nil {
		t.Fatalf("plain.ToSpend: %v", err)
	}
	sToSpend, err := shared.ToSpend(saving.View{})
	if err != nil {
		t.Fatalf("shared.ToSpend: %v", err)
	}
	if !reflect.DeepEqual(sToSpend, pToSpend) {
		t.Errorf("ToSpend mismatch:\nshared=%+v\n plain=%+v", sToSpend, pToSpend)
	}
	_ = money.Zero("USD")
}
