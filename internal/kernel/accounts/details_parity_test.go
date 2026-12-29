// SPDX-License-Identifier: MIT

package accounts

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestDetailsFastPathMatchesReference verifies that readDetailsBooks + detailsForm +
// rowWithoutPast match the full readBooks + form + rows path on every field shown by
// the account drawer and checked by callers (ignoring Form fields only used by Edit form:
// CurrencyFixed, KindFixed, Currencies, and Row.Past which the drawer never renders).
func TestDetailsFastPathMatchesReference(t *testing.T) {
	f := kerneltest.New(t)
	api := New(f.Kernel)
	now := f.Kernel.Now()
	f.Store.Write(t, kernel.Institutions.Table(), "bank-1", domain.Institution{
		ID: "bank-1", Name: "First Bank", Color: "#112233", SupportURL: "https://example.com", SupportPhone: "555-0100",
	})
	f.Store.Write(t, kernel.Accounts.Table(), "checking", domain.Account{
		ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD",
		InstitutionID: "bank-1", OpeningBalance: money.New(100000, "USD"),
	})
	f.Store.Write(t, kernel.Accounts.Table(), "card", domain.Account{
		ID: "card", Name: "Rewards Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD",
		CreditLimit: money.New(500000, "USD"), OpeningBalance: money.New(25000, "USD"),
	})
	f.Store.Write(t, kernel.Accounts.Table(), "arch", domain.Account{
		ID: "arch", Name: "Old", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", Archived: true,
		OpeningBalance: money.New(5000, "USD"),
	})
	f.Store.Write(t, kernel.SweepRules.Table(), "sr-1", domain.SweepRule{
		ID: "sr-1", SourceAccountID: "checking", DestAccountID: "arch", KeepMinor: 10000, Enabled: true,
	})
	f.Store.Write(t, kernel.Transactions.Table(), "t1", domain.Transaction{
		ID: "t1", AccountID: "checking", Date: now.AddDate(0, 0, -5), Payee: "Market", Amount: money.New(-5000, "USD"),
	})
	for _, id := range []string{"checking", "card", "arch"} {
		for _, months := range []int{3, 0} {
			got, err := api.Details(t.Context(), id, months)
			if err != nil {
				t.Fatalf("Details(%s, %d): %v", id, months, err)
			}
			_, err = kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
				account, err := kernel.Require(r, kernel.Accounts, id)
				if err != nil {
					return struct{}{}, err
				}
				full, err := readBooks(r, now, f.Kernel.Today())
				if err != nil {
					return struct{}{}, err
				}
				var own []domain.Transaction
				for _, tx := range full.transactions {
					if tx.AccountID == account.ID {
						own = append(own, tx)
					}
				}
				want, err := full.details(account, own, months)
				if err != nil {
					return struct{}{}, err
				}
				want.Row = full.rows([]domain.Account{account}, want.Concerns)[0]
				if want.Debt {
					if want.Row, err = owed(want.Row); err != nil {
						return struct{}{}, err
					}
				}
				want.Row.Past = nil
				if want.Form, err = form(r, id, true, full.today); err != nil {
					return struct{}{}, err
				}
				if !reflect.DeepEqual(got.Row, want.Row) {
					t.Errorf("%s/%d Row mismatch:\n got=%+v\nwant=%+v", id, months, got.Row, want.Row)
				}
				if !reflect.DeepEqual(got.Concerns, want.Concerns) {
					t.Errorf("%s/%d Concerns mismatch:\n got=%+v\nwant=%+v", id, months, got.Concerns, want.Concerns)
				}
				if !reflect.DeepEqual(got.Past, want.Past) || !reflect.DeepEqual(got.Ahead, want.Ahead) {
					t.Errorf("%s/%d Past/Ahead mismatch", id, months)
				}
				if got.Form.Stamp != want.Form.Stamp || !reflect.DeepEqual(got.Form.Details, want.Form.Details) || !reflect.DeepEqual(got.Form.Owners, want.Form.Owners) {
					t.Errorf("%s/%d Form mismatch:\n got=%+v\nwant=%+v", id, months, got.Form, want.Form)
				}
				if got.Form.CanEdit != want.Form.CanEdit || !reflect.DeepEqual(got.Form.Fields, want.Form.Fields) {
					t.Errorf("%s/%d Form CanEdit/Fields mismatch", id, months)
				}
				for _, inst := range want.Form.Institutions {
					if inst.ID == want.Form.InstitutionID {
						if len(got.Form.Institutions) != 1 || !reflect.DeepEqual(got.Form.Institutions[0], inst) {
							t.Errorf("%s/%d Institution mismatch:\n got=%+v\nwant=%+v", id, months, got.Form.Institutions, inst)
						}
					}
				}
				return struct{}{}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
