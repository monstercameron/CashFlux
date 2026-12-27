// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// carBill looks like the payment of the car loan of setup, which asks for $480.00.
func carBill(change func(*domain.Recurring)) domain.Recurring {
	b := bill("car-bill", day(3, 17))
	b.Label, b.Amount = "Car payment", usd(-48000)
	if change != nil {
		change(&b)
	}
	return b
}

// The link is saved as soon as it is certain, together with what made it so, and Undo takes both back.
func TestTheLinkIsSavedWhenItIsCertain(t *testing.T) {
	toLoan := func(tx *kernel.Tx) error {
		if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "moved", AccountID: "chk", Date: day(3, 17), Amount: usd(-55000), TransferAccountID: "car", TransferGroupID: "g"}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.TxnLinks, domain.BillLink("car-bill", day(3, 17), "moved", tx.Now()))
	}
	for name, c := range map[string]struct {
		bill domain.Recurring
		do   func(*kerneltest.Fixture, API) (kernel.Receipt, error)
		pays string
	}{
		"it is paid": {carBill(nil), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)})
			return paid.Receipt, err
		}, "car"},
		"it is paid with more, for good": {carBill(nil), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17), Amount: usd(60000), UseAmount: true})
			return paid.Receipt, err
		}, "car"},
		"it books itself": {carBill(func(b *domain.Recurring) { b.Autopost = true }), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			posted, err := api.PostDue(t.Context())
			return posted.Receipt, err
		}, "car"},
		"a new price is accepted": {carBill(nil), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			return api.AcceptPrice(t.Context(), PriceChange{ID: "car-bill", Price: usd(60000)})
		}, "car"},
		"a transfer to the loan is matched to it": {bill("car-bill", day(3, 17)), func(f *kerneltest.Fixture, _ API) (kernel.Receipt, error) {
			return f.Do(t.Context(), kernel.Command{Name: "test.link", Needs: kernel.EditRecords, Plan: toLoan})
		}, "car"},
		"somebody said that it pays none": {carBill(func(b *domain.Recurring) { b.PaysNoDebt = true }), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)})
			return paid.Receipt, err
		}, ""},
		"it pays something else": {bill("car-bill", day(3, 17)), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)})
			return paid.Receipt, err
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, c.bill)
			before := item(t, f, "car-bill")
			receipt, err := c.do(f, api)
			if err != nil {
				t.Fatal(err)
			}
			if got := item(t, f, "car-bill"); got.PaysAccountID != c.pays {
				t.Errorf("it pays %q, want %q", got.PaysAccountID, c.pays)
			}
			if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if got := item(t, f, "car-bill"); got.PaysAccountID != before.PaysAccountID || got.Amount != before.Amount {
				t.Errorf("after Undo it is %+v", got)
			}
		})
	}
}

// With a link every later payment lowers the loan, whatever it costs by then.
func TestALinkedBillLowersTheLoanWithAnyAmount(t *testing.T) {
	f, api := setup(t, carBill(func(b *domain.Recurring) { b.PaysAccountID, b.Label, b.Amount = "car", "Honda", usd(-70000) }))
	if _, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)}); err != nil {
		t.Fatal(err)
	}
	arrived := false
	for _, row := range booked(t, f) {
		arrived = arrived || row.AccountID == "car" && row.TransferAccountID == "chk" && money.New(max(row.Amount.Amount, -row.Amount.Amount), "USD") == usd(70000)
	}
	if !arrived {
		t.Errorf("nothing arrived on the loan: %+v", booked(t, f))
	}
}

func TestSomebodyChoosesWhichDebtABillPays(t *testing.T) {
	f, api := setup(t, carBill(nil))
	form, err := api.Form(t.Context(), "car-bill")
	if err != nil || form.PaysAccountID != "car" || form.PaysNoDebt {
		t.Fatalf("the form says %q, %v, %v", form.PaysAccountID, form.PaysNoDebt, err)
	}
	// Another amount for good: the debt that the form showed is kept.
	form.Amount = usd(-70000)
	if _, err := api.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "car-bill"); got.PaysAccountID != "car" || got.Amount != usd(-70000) {
		t.Errorf("saved %+v", got)
	}
	edit := func(change func(*Form)) error {
		t.Helper()
		form, err := api.Form(t.Context(), "car-bill")
		if err != nil {
			t.Fatal(err)
		}
		change(&form)
		_, err = api.Edit(t.Context(), form)
		return err
	}
	if err := edit(func(f *Form) { f.PaysAccountID, f.PaysNoDebt, f.Amount = "", true, usd(-48000) }); err != nil {
		t.Fatal(err)
	}
	if form, err = api.Form(t.Context(), "car-bill"); err != nil || form.PaysAccountID != "" || !form.PaysNoDebt {
		t.Errorf("cleared, and the form says %q, %v, %v", form.PaysAccountID, form.PaysNoDebt, err)
	}
	refused(t, edit(func(f *Form) { f.PaysAccountID = "eur" }), ProblemDebt)
	refused(t, edit(func(f *Form) { f.PaysAccountID = "gone" }), ProblemDebt)
	refused(t, edit(func(f *Form) { f.PaysAccountID, f.AccountID = "car", "car" }), ProblemDebt)
	if err := edit(func(f *Form) { f.PaysAccountID, f.Amount = "car", usd(48000) }); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "car-bill"); got.PaysAccountID != "" || got.PaysNoDebt {
		t.Errorf("income pays %q", got.PaysAccountID)
	}
	choices, err := api.Choices(t.Context())
	if err != nil || len(choices.Debts) != 1 || choices.Debts[0].ID != "car" {
		t.Errorf("the debts to choose from are %+v, %v", choices.Debts, err)
	}
}

// A debt that was closed since is no reason to refuse another change of the bill.
func TestAStaleDebtDoesNotStopAnEdit(t *testing.T) {
	f, api := setup(t, carBill(func(b *domain.Recurring) { b.PaysAccountID = "car" }))
	mustDo(t, f, func(tx *kernel.Tx) error {
		loan, err := kernel.Require(tx, kernel.Accounts, "car")
		if err != nil {
			return err
		}
		loan.Archived = true
		return kernel.Put(tx, kernel.Accounts, loan)
	})
	form, err := api.Form(t.Context(), "car-bill")
	if err != nil {
		t.Fatal(err)
	}
	form.Name = "Old car"
	if _, err := api.Edit(t.Context(), form); err != nil {
		t.Errorf("renaming it: %v", err)
	}
}
