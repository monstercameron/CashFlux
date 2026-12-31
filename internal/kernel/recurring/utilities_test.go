// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestUtilityAccountRejectedAsDebtBill(t *testing.T) {
	f, api := setup(t)
	power := domain.Account{
		ID: "power", Name: "City Power", Currency: "USD",
		Class: domain.ClassLiability, Type: domain.TypeUtilities,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: usd(-12000), DueDayOfMonth: 15, MinPayment: usd(12000),
	}
	kerneltest.Seed(t, f, kernel.Accounts, power)

	_, err := api.MarkPaid(t.Context(), "power", day(3, 15))
	refused(t, err, ProblemAccount)

	_, err = api.Pay(t.Context(), Payment{ID: "power", Due: day(3, 15)})
	if !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Pay(power) error = %v, want %v", err, kernel.ErrNotFound)
	}
}

func TestUtilityAccountExcludedFromPage(t *testing.T) {
	f, api := setup(t)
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

	page, err := api.Page(t.Context(), View{From: day(3, 1), To: day(4, 30)})
	if err != nil {
		t.Fatal(err)
	}
	if page.Out.Month.Amount != usd(0) || page.Out.Year.Amount != usd(0) {
		t.Errorf("Out = %+v, want zero", page.Out)
	}
	if page.ToPost != 0 {
		t.Errorf("ToPost = %d, want 0", page.ToPost)
	}
	if len(page.Items) != 0 {
		t.Errorf("Items = %+v, want none", page.Items)
	}
	if len(page.Overdue) != 0 {
		t.Errorf("Overdue = %+v, want none", page.Overdue)
	}
	if len(page.Forecast.Events) != 0 || len(page.Forecast.OutsideCash) != 0 {
		t.Errorf("Forecast events = %+v / outside = %+v, want none", page.Forecast.Events, page.Forecast.OutsideCash)
	}
	for _, stretch := range page.Ahead {
		if len(stretch.Dues) != 0 {
			t.Errorf("Ahead stretch %+v has dues, want none", stretch)
		}
	}
	if len(page.Agenda.Dues) != 0 {
		t.Errorf("Agenda.Dues = %+v, want none", page.Agenda.Dues)
	}
}
