// SPDX-License-Identifier: MIT

package investments_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestContractEmptyHousehold(t *testing.T) {
	f, api := empty(t)
	oldAPI := investments.NewOld(f.Kernel)
	ctx := t.Context()

	// All queries on an empty household return clean empty values or ErrNotFound.
	p, err := api.Page(ctx, investments.View{})
	if err != nil || !p.Empty || !p.CanEdit || len(p.Accounts) != 0 {
		t.Fatalf("Page empty = %+v, %v", p, err)
	}
	op, err := oldAPI.OldPage(ctx, investments.View{})
	if err != nil || !op.Empty || !op.CanEdit || len(op.Holdings) != 0 {
		t.Fatalf("OldPage empty = %+v, %v", op, err)
	}
	charts, err := oldAPI.OldCharts(ctx, investments.View{}, []string{"missing"})
	if err != nil || len(charts) != 1 || len(charts[0].Points) != 0 || charts[0].Result != nil {
		t.Fatalf("OldCharts empty = %+v, %v", charts, err)
	}
	if _, err := api.Holding(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Holding empty = %v, want ErrNotFound", err)
	}
	if _, err := api.Sale(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Sale empty = %v, want ErrNotFound", err)
	}
	prices, err := api.Prices(ctx)
	if err != nil || len(prices.Rows) != 0 || !prices.CanEdit {
		t.Fatalf("Prices empty = %+v, %v", prices, err)
	}
	form, err := api.Form(ctx, "")
	if err != nil || len(form.Accounts) != 0 || form.Edit != nil {
		t.Fatalf("Form(\"\") empty = %+v, %v", form, err)
	}
	if _, err := api.Form(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Form(missing) empty = %v, want ErrNotFound", err)
	}
	if _, err := api.PreviewMove(ctx, "missing", "acc"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("PreviewMove empty = %v, want ErrNotFound", err)
	}
	if _, err := api.PreviewBuy(ctx, investments.Purchase{ID: "p", HoldingID: "missing", Day: today, Shares: one, Paid: usd(100)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("PreviewBuy empty = %v, want ErrNotFound", err)
	}
	if _, err := api.PreviewSell(ctx, investments.Order{ID: "s", HoldingID: "missing", Day: today, Shares: one, Received: usd(100)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("PreviewSell empty = %v, want ErrNotFound", err)
	}
	if _, err := api.PreviewImport(ctx, investments.Import{ID: "i", AccountID: "missing", Day: today, Table: "Symbol,Quantity\nVTI,1"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("PreviewImport empty = %v, want ErrNotFound", err)
	}
	if idx, err := api.ReadIndex(ctx, investments.Index{}); err != nil || idx != (investments.IndexPreview{}) {
		t.Errorf("ReadIndex empty = %+v, %v", idx, err)
	}

	// Record-scoped commands on an empty household return ErrNotFound cleanly.
	if _, err := api.Add(ctx, investments.Draft{ID: "h", AccountID: "missing", Shares: one, Details: investments.Details{Name: "VTI"}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Add empty = %v, want ErrNotFound", err)
	}
	if _, err := api.Edit(ctx, investments.Edit{HoldingID: "missing", Shares: one, Details: investments.Details{Name: "VTI"}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Edit empty = %v, want ErrNotFound", err)
	}
	if _, err := api.Remove(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Remove empty = %v, want ErrNotFound", err)
	}
	if _, err := api.SetPrices(ctx, today, investments.NewPrice{SecurityID: "missing", Price: *price(one, "USD")}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("SetPrices empty = %v, want ErrNotFound", err)
	}
	if _, err := api.ConfirmPrices(ctx, today, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("ConfirmPrices empty = %v, want ErrNotFound", err)
	}
	if _, err := api.Buy(ctx, investments.Purchase{ID: "p", HoldingID: "missing", Day: today, Shares: one, Paid: usd(100)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Buy empty = %v, want ErrNotFound", err)
	}
	if _, err := api.EditPurchase(ctx, investments.PurchaseEdit{Purchase: investments.Purchase{ID: "p", HoldingID: "missing", Day: today, Shares: one, Paid: usd(100)}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("EditPurchase empty = %v, want ErrNotFound", err)
	}
	if _, err := api.RemovePurchase(ctx, "missing", "p"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("RemovePurchase empty = %v, want ErrNotFound", err)
	}
	if _, err := api.Sell(ctx, investments.Order{ID: "s", HoldingID: "missing", Day: today, Shares: one, Received: usd(100)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Sell empty = %v, want ErrNotFound", err)
	}
	if _, err := api.TakeBack(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("TakeBack empty = %v, want ErrNotFound", err)
	}
	if _, err := api.RecordIncome(ctx, investments.Income{ID: "d", HoldingID: "missing", Day: today, Amount: usd(100), CategoryID: "div"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("RecordIncome empty = %v, want ErrNotFound", err)
	}
	if _, err := api.Import(ctx, investments.Import{ID: "i", AccountID: "missing", Day: today, Table: "Symbol,Quantity\nVTI,1"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Import empty = %v, want ErrNotFound", err)
	}
	if _, err := api.SetCurrency(ctx, "missing", investments.Answer{Currency: "USD"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("SetCurrency empty = %v, want ErrNotFound", err)
	}

	// Household-level commands work cleanly and undo on an empty household.
	before := f.Store.Dump()
	rTargets, err := api.SetTargets(ctx, []investments.Target{{Class: investments.Stocks, Percent: ref(10000)}})
	done(t, rTargets, err)
	undo(t, f, rTargets, before)

	rIndex, err := api.SetIndex(ctx, investments.Index{Name: "World", Table: "2025-01-01,100\n2026-01-01,110"})
	done(t, rIndex, err)
	undo(t, f, rIndex, before)

	if _, err := api.RemoveIndex(ctx); err != nil {
		t.Errorf("RemoveIndex empty = %v", err)
	}
}

func TestContractViewer(t *testing.T) {
	f, api := traded(t)
	oldAPI := investments.NewOld(f.Kernel)
	ctx := t.Context()

	kerneltest.Seed(t, f, kernel.Accounts, account("other", domain.TypeInvestment, usd(100000), on(2024, 1, 1)))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "div", Name: "Dividends", Kind: domain.KindIncome})
	kerneltest.Seed(t, f, kernel.Holdings, holding("u", "euros", 2, 1000, 500))

	h := open(t, api, "h")
	r, err := api.Sell(ctx, investments.Order{ID: "s1", HoldingID: "h", Day: on(2026, 3, 10), Shares: one, Received: usd(16000), Stamp: h.Stamp})
	done(t, r, err)
	h = open(t, api, "h")
	quotes, err := api.Prices(ctx)
	if err != nil || len(quotes.Rows) == 0 {
		t.Fatalf("Prices = %+v, %v", quotes, err)
	}
	quote := quotes.Rows[0]
	imp := investments.Import{
		ID: "imp", AccountID: "broker", Day: today,
		Table: "Symbol,Description,Quantity,Price,Cost Basis Total\nNEWF,New Fund,2,50,90",
	}
	preview, err := api.PreviewImport(ctx, imp)
	if err != nil || preview.Unsure {
		t.Fatalf("PreviewImport = %+v, %v", preview, err)
	}
	imp.Stamp = preview.Stamp
	idx := investments.Index{Name: "World", Table: "2025-01-01,100\n2026-01-01,110"}
	r, err = api.SetIndex(ctx, idx)
	done(t, r, err)

	before := f.Store.Dump()
	f.Identity.Become(domain.RoleViewer)

	// Every query succeeds for a viewer and reports CanEdit == false where present.
	if p, err := api.Page(ctx, investments.View{}); err != nil || p.CanEdit {
		t.Errorf("viewer Page = %v, CanEdit=%v", err, p.CanEdit)
	}
	if op, err := oldAPI.OldPage(ctx, investments.View{}); err != nil || op.CanEdit {
		t.Errorf("viewer OldPage = %v, CanEdit=%v", err, op.CanEdit)
	}
	if _, err := oldAPI.OldCharts(ctx, investments.View{}, []string{"broker"}); err != nil {
		t.Errorf("viewer OldCharts = %v", err)
	}
	if got, err := api.Holding(ctx, "h"); err != nil || got.CanEdit {
		t.Errorf("viewer Holding = %v, CanEdit=%v", err, got.CanEdit)
	}
	if got, err := api.Sale(ctx, "s1"); err != nil || got.CanEdit {
		t.Errorf("viewer Sale = %v, CanEdit=%v", err, got.CanEdit)
	}
	if got, err := api.Prices(ctx); err != nil || got.CanEdit {
		t.Errorf("viewer Prices = %v, CanEdit=%v", err, got.CanEdit)
	}
	if _, err := api.Form(ctx, "h"); err != nil {
		t.Errorf("viewer Form = %v", err)
	}
	if _, err := api.PreviewMove(ctx, "h", "other"); err != nil {
		t.Errorf("viewer PreviewMove = %v", err)
	}
	if _, err := api.PreviewBuy(ctx, investments.Purchase{ID: "p2", HoldingID: "h", Day: today, Shares: one, Paid: usd(1000)}); err != nil {
		t.Errorf("viewer PreviewBuy = %v", err)
	}
	if _, err := api.PreviewSell(ctx, investments.Order{ID: "s2", HoldingID: "h", Day: today, Shares: one, Received: usd(1000)}); err != nil {
		t.Errorf("viewer PreviewSell = %v", err)
	}
	if _, err := api.PreviewImport(ctx, imp); err != nil {
		t.Errorf("viewer PreviewImport = %v", err)
	}
	if _, err := api.ReadIndex(ctx, idx); err != nil {
		t.Errorf("viewer ReadIndex = %v", err)
	}

	// Every mutating command refuses a viewer with kernel.ErrForbidden.
	for _, tc := range []struct {
		name string
		run  func() (kernel.Receipt, error)
	}{
		{"Add", func() (kernel.Receipt, error) {
			return api.Add(ctx, investments.Draft{ID: "v", AccountID: "broker", Shares: one, Details: investments.Details{Name: "Viewer"}})
		}},
		{"Edit", func() (kernel.Receipt, error) {
			return api.Edit(ctx, investments.Edit{HoldingID: "h", Shares: h.Shares, Details: h.Details, Paid: h.Cost, Stamp: h.Stamp})
		}},
		{"Remove", func() (kernel.Receipt, error) { return api.Remove(ctx, "h") }},
		{"SetPrices", func() (kernel.Receipt, error) {
			return api.SetPrices(ctx, today, investments.NewPrice{SecurityID: quote.SecurityID, Price: *price(200*one, quote.Currency), Shown: quote.Price})
		}},
		{"ConfirmPrices", func() (kernel.Receipt, error) {
			return api.ConfirmPrices(ctx, today, quote.SecurityID)
		}},
		{"Buy", func() (kernel.Receipt, error) {
			return api.Buy(ctx, investments.Purchase{ID: "p2", HoldingID: "h", Day: today, Shares: one, Paid: usd(1000)})
		}},
		{"EditPurchase", func() (kernel.Receipt, error) {
			lot := h.Purchases[0]
			return api.EditPurchase(ctx, investments.PurchaseEdit{Purchase: lot.Purchase, Stamp: lot.Stamp})
		}},
		{"RemovePurchase", func() (kernel.Receipt, error) {
			return api.RemovePurchase(ctx, "h", h.Purchases[0].ID)
		}},
		{"Sell", func() (kernel.Receipt, error) {
			return api.Sell(ctx, investments.Order{ID: "s2", HoldingID: "h", Day: today, Shares: one, Received: usd(1000), Stamp: h.Stamp})
		}},
		{"TakeBack", func() (kernel.Receipt, error) { return api.TakeBack(ctx, "s1") }},
		{"RecordIncome", func() (kernel.Receipt, error) {
			return api.RecordIncome(ctx, investments.Income{ID: "d1", HoldingID: "h", Day: today, Amount: usd(500), CategoryID: "div"})
		}},
		{"Import", func() (kernel.Receipt, error) { return api.Import(ctx, imp) }},
		{"SetCurrency", func() (kernel.Receipt, error) {
			return api.SetCurrency(ctx, "euros", investments.Answer{Currency: "EUR"})
		}},
		{"SetTargets", func() (kernel.Receipt, error) {
			return api.SetTargets(ctx, []investments.Target{{Class: investments.Stocks, Percent: ref(10000)}})
		}},
		{"SetIndex", func() (kernel.Receipt, error) { return api.SetIndex(ctx, idx) }},
		{"RemoveIndex", func() (kernel.Receipt, error) { return api.RemoveIndex(ctx) }},
	} {
		if _, err := tc.run(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("viewer %s = %v, want ErrForbidden", tc.name, err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("viewer commands mutated store")
	}
}

func TestContractUndo(t *testing.T) {
	ctx := t.Context()

	setup := func(t *testing.T) (*kerneltest.Fixture, investments.API) {
		t.Helper()
		f, api := traded(t)
		kerneltest.Seed(t, f, kernel.Accounts, account("other", domain.TypeInvestment, usd(100000), on(2024, 1, 1)))
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "div", Name: "Dividends", Kind: domain.KindIncome})
		kerneltest.Seed(t, f, kernel.Holdings, holding("u", "euros", 2, 1000, 500))
		return f, api
	}

	check := func(t *testing.T, name string, run func(*kerneltest.Fixture, investments.API) (kernel.Receipt, map[string]map[string]string)) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			f, api := setup(t)
			receipt, before := run(f, api)
			if !receipt.Changed() {
				t.Fatalf("%s did not change state", name)
			}
			undo(t, f, receipt, before)
		})
	}

	check(t, "Add", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		before := f.Store.Dump()
		r, err := api.Add(ctx, investments.Draft{ID: "new-h", AccountID: "broker", Shares: 2 * one, Paid: ref(usd(10000)), Details: investments.Details{Name: "New"}})
		return done(t, r, err), before
	})
	check(t, "Edit", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		h := open(t, api, "h")
		before := f.Store.Dump()
		d := h.Details
		d.Name = "Renamed Fund"
		r, err := api.Edit(ctx, investments.Edit{HoldingID: "h", AccountID: "other", Shares: h.Shares, Details: d, Paid: h.Cost, Stamp: h.Stamp})
		return done(t, r, err), before
	})
	check(t, "Remove", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		before := f.Store.Dump()
		r, err := api.Remove(ctx, "h")
		return done(t, r, err), before
	})
	check(t, "SetPrices", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		quotes, err := api.Prices(ctx)
		if err != nil {
			t.Fatal(err)
		}
		q := quotes.Rows[0]
		before := f.Store.Dump()
		r, err := api.SetPrices(ctx, today, investments.NewPrice{SecurityID: q.SecurityID, Price: *price(175*one, q.Currency), Shown: q.Price})
		return done(t, r, err), before
	})
	check(t, "ConfirmPrices", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		quotes, err := api.Prices(ctx)
		if err != nil {
			t.Fatal(err)
		}
		q := quotes.Rows[0]
		before := f.Store.Dump()
		r, err := api.ConfirmPrices(ctx, today, q.SecurityID)
		return done(t, r, err), before
	})
	check(t, "Buy", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		before := f.Store.Dump()
		r, err := api.Buy(ctx, investments.Purchase{ID: "p-new", HoldingID: "h", Day: today, Shares: 2 * one, Paid: usd(30000)})
		return done(t, r, err), before
	})
	check(t, "EditPurchase", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		lot := open(t, api, "h").Purchases[0]
		before := f.Store.Dump()
		edit := lot.Purchase
		edit.Paid = usd(46000)
		r, err := api.EditPurchase(ctx, investments.PurchaseEdit{Purchase: edit, Stamp: lot.Stamp})
		return done(t, r, err), before
	})
	check(t, "RemovePurchase", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		lot := open(t, api, "h").Purchases[0]
		before := f.Store.Dump()
		r, err := api.RemovePurchase(ctx, "h", lot.ID)
		return done(t, r, err), before
	})
	check(t, "Sell", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		h := open(t, api, "h")
		before := f.Store.Dump()
		r, err := api.Sell(ctx, investments.Order{ID: "s1", HoldingID: "h", Day: today, Shares: 2 * one, Received: usd(32000), Stamp: h.Stamp})
		return done(t, r, err), before
	})
	check(t, "TakeBack", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		h := open(t, api, "h")
		rSell, err := api.Sell(ctx, investments.Order{ID: "s1", HoldingID: "h", Day: today, Shares: 2 * one, Received: usd(32000), Stamp: h.Stamp})
		done(t, rSell, err)
		before := f.Store.Dump()
		r, err := api.TakeBack(ctx, "s1")
		return done(t, r, err), before
	})
	check(t, "RecordIncome", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		before := f.Store.Dump()
		r, err := api.RecordIncome(ctx, investments.Income{ID: "d1", HoldingID: "h", Day: today, Amount: usd(500), CategoryID: "div"})
		return done(t, r, err), before
	})
	check(t, "Import", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		imp := investments.Import{
			ID: "imp", AccountID: "broker", Day: today,
			Table: "Symbol,Description,Quantity,Price,Cost Basis Total\nNEWF,New Fund,2,50,90",
		}
		preview, err := api.PreviewImport(ctx, imp)
		if err != nil || preview.Unsure {
			t.Fatalf("PreviewImport = %+v, %v", preview, err)
		}
		imp.Stamp = preview.Stamp
		before := f.Store.Dump()
		r, err := api.Import(ctx, imp)
		return done(t, r, err), before
	})
	check(t, "SetCurrency", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		before := f.Store.Dump()
		r, err := api.SetCurrency(ctx, "euros", investments.Answer{Currency: "EUR"})
		return done(t, r, err), before
	})
	check(t, "SetTargets", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		before := f.Store.Dump()
		r, err := api.SetTargets(ctx, []investments.Target{
			{Class: investments.Stocks, Percent: ref(6000)},
			{Class: investments.Bonds, Percent: ref(4000)},
		})
		return done(t, r, err), before
	})
	check(t, "SetIndex", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		before := f.Store.Dump()
		r, err := api.SetIndex(ctx, investments.Index{Name: "World", Table: "2025-01-01,100\n2026-01-01,110"})
		return done(t, r, err), before
	})
	check(t, "RemoveIndex", func(f *kerneltest.Fixture, api investments.API) (kernel.Receipt, map[string]map[string]string) {
		rSet, err := api.SetIndex(ctx, investments.Index{Name: "World", Table: "2025-01-01,100\n2026-01-01,110"})
		done(t, rSet, err)
		before := f.Store.Dump()
		r, err := api.RemoveIndex(ctx)
		return done(t, r, err), before
	})
}

func TestContractErrors(t *testing.T) {
	f, api := traded(t)
	oldAPI := investments.NewOld(f.Kernel)
	ctx := t.Context()

	// Invalid views refused on Page, OldPage, OldCharts.
	badView := investments.View{AccountID: "broker", MemberID: investments.Household}
	if _, err := api.Page(ctx, badView); err == nil {
		t.Error("Page allowed two filters")
	}
	if _, err := oldAPI.OldPage(ctx, badView); err == nil {
		t.Error("OldPage allowed two filters")
	}
	if _, err := oldAPI.OldCharts(ctx, badView, []string{"broker"}); err == nil {
		t.Error("OldCharts allowed two filters")
	}

	// SetTargets validation errors.
	_, err := api.SetTargets(ctx, []investments.Target{{Class: investments.Stocks, Percent: ref(5000)}})
	refuses(t, err, "targets targets")
	_, err = api.SetTargets(ctx, []investments.Target{{Class: "bogus", Percent: ref(10000)}})
	refuses(t, err, "targets range")

	// SetCurrency validation errors.
	_, err = api.SetCurrency(ctx, "euros", investments.Answer{Currency: "NOPE"})
	refuses(t, err, "currency unknownCurrency")
	if receipt, err := api.SetCurrency(ctx, "euros", investments.Answer{Currency: "JPY"}); err != nil || receipt.Changed() {
		t.Errorf("nothing was unclear: %v, %v", receipt.Changed(), err)
	}
	kerneltest.Seed(t, f, kernel.Holdings, holding("unclear", "euros", 1, 1, 1))
	_, err = api.SetCurrency(ctx, "euros", investments.Answer{Currency: "JPY"})
	refuses(t, err, "then then") // typed as dollars or as yen: that makes a hundredfold difference

	// Failed storage commit leaves store unchanged.
	var failOn bool
	errDisk := errors.New("disk full")
	fFail := kerneltest.New(t, func(c *kernel.Config) {
		c.Storage = failCommitStorage{Storage: c.Storage, fail: func() bool { return failOn }, err: errDisk}
	})
	setBase(t, fFail, "USD", map[string]float64{"EUR": 2})
	kerneltest.Seed(t, fFail, kernel.Accounts, account("broker", domain.TypeInvestment, usd(50000), on(2024, 1, 1)))
	failAPI := investments.New(fFail.Kernel)
	before := fFail.Store.Dump()
	failOn = true
	if _, err := failAPI.Add(ctx, investments.Draft{ID: "h1", AccountID: "broker", Shares: one, Details: investments.Details{Name: "VTI"}}); !errors.Is(err, errDisk) {
		t.Fatalf("Add failing Commit = %v, want %v", err, errDisk)
	}
	if _, err := failAPI.SetTargets(ctx, []investments.Target{{Class: investments.Stocks, Percent: ref(10000)}}); !errors.Is(err, errDisk) {
		t.Fatalf("SetTargets failing Commit = %v, want %v", err, errDisk)
	}
	failOn = false
	if !reflect.DeepEqual(fFail.Store.Dump(), before) {
		t.Fatal("failed commits mutated store")
	}
}
