// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCrossCurrencyRefundFormAndNeighbours(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "eur", Name: "Euro", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "EUR", OpeningBalance: money.New(500_00, "EUR"),
	})
	buy := domain.Transaction{ID: "buy", AccountID: "checking", Date: day(6), Payee: "Hotel", Desc: "Hotel", Amount: usd(-100_00), CategoryID: "food"}
	sameRef := domain.Transaction{ID: "ref-usd", AccountID: "checking", Date: day(7), Payee: "Hotel", Desc: "Hotel", Amount: usd(20_00), CategoryID: "food"}
	fxRef := domain.Transaction{ID: "ref-eur", AccountID: "eur", Date: day(8), Payee: "Hotel", Desc: "Hotel", Amount: money.New(30_00, "EUR"), CategoryID: "food"}
	kerneltest.Seed(t, f, kernel.Transactions, buy, sameRef, fxRef)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "l-usd", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "ref-usd"}},
		domain.TxnLink{ID: "l-eur", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "ref-eur"}},
	)

	// One purchase with one same-currency refund and one cross-currency refund:
	// only the cross-currency refund gets OtherCurrencyRefund=true.
	formUSD, err := api.Form(t.Context(), "ref-usd", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	if !formUSD.IsRefund || formUSD.OtherCurrencyRefund {
		t.Errorf("same-currency refund form: IsRefund=%v OtherCurrencyRefund=%v, want true false", formUSD.IsRefund, formUSD.OtherCurrencyRefund)
	}
	formEUR, err := api.Form(t.Context(), "ref-eur", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	if !formEUR.IsRefund || !formEUR.OtherCurrencyRefund {
		t.Errorf("cross-currency refund form: IsRefund=%v OtherCurrencyRefund=%v, want true true", formEUR.IsRefund, formEUR.OtherCurrencyRefund)
	}

	// SetCategory on cross-currency refund marks MoneyBack when filed under a spending category,
	// while same-currency refund stays unmarked.
	dUSD := formUSD.Draft
	formUSD.SetCategory(&dUSD, "fun")
	if dUSD.MoneyBack {
		t.Errorf("same-currency refund SetCategory(fun) set MoneyBack=true")
	}
	dEUR := formEUR.Draft
	formEUR.SetCategory(&dEUR, "fun")
	if !dEUR.MoneyBack {
		t.Errorf("cross-currency refund SetCategory(fun) left MoneyBack=false")
	}

	// Flipping direction to spending clears MoneyBack.
	formEUR.SetDirection(&dEUR, false)
	if dEUR.MoneyBack {
		t.Errorf("SetDirection(false) left MoneyBack=true")
	}

	// Save with MoneyBack=true via Form/Save, then bulk-file same-currency vs cross-currency.
	dEUR = formEUR.Draft
	formEUR.SetMoneyBack(&dEUR, true)
	if _, err := api.Edit(t.Context(), transactions.Edit{Draft: dEUR, Stamp: formEUR.Stamp, FormStamp: formEUR.FormStamp}); err != nil {
		t.Fatal(err)
	}
	if !record(t, f, kernel.Transactions, "ref-eur").MoneyBack {
		t.Errorf("cross-currency refund did not persist MoneyBack=true")
	}

	// Unlinking afterwards keeps MoneyBack=true and leaves IsRefund=false, OtherCurrencyRefund=false.
	refs, err := api.Refs(t.Context(), []string{"ref-eur"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Unlink(t.Context(), transactions.Link{Transaction: refs[0], Kind: transactions.LinkRefund, RecordID: "buy"}); err != nil {
		t.Fatal(err)
	}
	after, err := api.Form(t.Context(), "ref-eur", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	if after.IsRefund || after.OtherCurrencyRefund || !after.Draft.MoneyBack {
		t.Errorf("after unlink: IsRefund=%v OtherCurrencyRefund=%v MoneyBack=%v, want false false true", after.IsRefund, after.OtherCurrencyRefund, after.Draft.MoneyBack)
	}

	// Re-link cross-currency link and test bulk Change(CategoryID: "fun") marks MoneyBack on cross-currency refund.
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "l-eur-2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "ref-eur"}})
	off := false
	refs, err = api.Refs(t.Context(), []string{"ref-usd", "ref-eur"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Change(t.Context(), transactions.Change{Transactions: refs, MoneyBack: &off}); err != nil {
		t.Fatal(err)
	}
	fun := "fun"
	refs, err = api.Refs(t.Context(), []string{"ref-usd", "ref-eur"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Change(t.Context(), transactions.Change{Transactions: refs, CategoryID: &fun}); err != nil {
		t.Fatal(err)
	}
	if record(t, f, kernel.Transactions, "ref-usd").MoneyBack {
		t.Errorf("bulk Change(CategoryID: fun) marked same-currency refund as MoneyBack")
	}
	if !record(t, f, kernel.Transactions, "ref-eur").MoneyBack {
		t.Errorf("bulk Change(CategoryID: fun) did not mark cross-currency refund as MoneyBack")
	}

	// Template created from cross-currency refund succeeds.
	if _, err := api.SaveTemplate(t.Context(), "tpl-eur", "ref-eur"); err != nil {
		t.Errorf("SaveTemplate on cross-currency refund failed: %v", err)
	}
}
