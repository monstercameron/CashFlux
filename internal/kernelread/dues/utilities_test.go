// SPDX-License-Identifier: MIT

package dues_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

func TestUtilityAccountOmittedFromDueBills(t *testing.T) {
	f := home(t)
	power := domain.Account{
		ID: "power", Name: "City Power", Currency: "USD",
		Class: domain.ClassLiability, Type: domain.TypeUtilities,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: usd(-30000), DueDayOfMonth: 15, MinPayment: usd(15000),
	}
	priorOut := domain.Transaction{
		ID: "prior-out", Desc: "City Power", Date: day(2, 15),
		Amount: usd(-15000), AccountID: "chk",
		TransferAccountID: "power", TransferGroupID: "feb-power",
	}
	priorIn := domain.Transaction{
		ID: "prior-in", Desc: "City Power", Date: day(2, 15),
		Amount: usd(15000), AccountID: "power",
		TransferAccountID: "chk", TransferGroupID: "feb-power",
	}
	kerneltest.Seed(t, f, kernel.Accounts, power)
	kerneltest.Seed(t, f, kernel.Transactions, priorOut, priorIn)

	with(t, f, func(b dues.Book) (int, error) {
		mins, err := b.Minimums()
		if err != nil {
			return 0, err
		}
		if len(mins) != 0 {
			t.Errorf("Minimums() = %+v, want none", mins)
		}
		_, out, err := b.Regular()
		if err != nil {
			return 0, err
		}
		if out.Month.Amount != usd(0) || out.Year.Amount != usd(0) {
			t.Errorf("Regular() out = %+v, want zero", out)
		}
		behind, err := b.Behind(b.Accounts)
		if err != nil {
			return 0, err
		}
		if len(behind) != 0 {
			t.Errorf("Behind() = %+v, want none", behind)
		}
		listed, err := b.Between(day(3, 1), day(4, 30))
		if err != nil {
			return 0, err
		}
		if len(listed) != 0 {
			t.Errorf("Between() = %+v, want none", listed)
		}
		return 0, nil
	})
}
