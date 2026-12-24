// SPDX-License-Identifier: MIT

package investments_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// traded has one holding of ten shares that cost $1,000: four bought in 2024 for $400, three in 2025
// for $450, and three nobody has a day for, for $150.
func traded(t testing.TB) (*kerneltest.Fixture, investments.API) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		account("broker", domain.TypeInvestment, usd(500000), on(2024, 1, 1)), account("euros", domain.TypeInvestment, eur(500000), on(2024, 1, 1)))
	h := holding("h", "broker", 10, 100000, 15000)
	h.Lots = []domain.Lot{
		{ID: "first", Date: on(2024, 1, 10), Shares: 4, CostBasisMinor: 40000, Note: "gift"},
		{ID: "second", Date: on(2025, 6, 1), Shares: 3, CostBasisMinor: 45000},
	}
	kerneltest.Seed(t, f, kernel.Holdings, h)
	return f, api
}

func open(t testing.TB, api investments.API, id string) investments.Holding {
	t.Helper()
	out, err := api.Holding(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func done(t testing.TB, receipt kernel.Receipt, err error) kernel.Receipt {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func undo(t testing.TB, f *kerneltest.Fixture, receipt kernel.Receipt, before map[string]map[string]string) {
	t.Helper()
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if now := f.Store.Dump(); !reflect.DeepEqual(now, before) {
		t.Errorf("Undo left %v, want %v", now, before)
	}
}

func TestSell(t *testing.T) {
	_, api := traded(t)
	order := investments.Order{ID: "s", HoldingID: "h", Day: on(2026, 3, 10), Shares: 5 * one, Received: usd(75000)}
	want := investments.Outcome{
		Left: 5 * one, Cost: ref(usd(65000)), Gain: ref(usd(40000)),
		Parts: investments.Parts{Long: ref(usd(10000)), Undated: ref(usd(30000))},
	}
	if got, err := api.PreviewSell(t.Context(), order); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := api.Sell(t.Context(), order); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("sold without having seen the holding: %v", err)
	}
	order.Stamp = open(t, api, "h").Stamp
	receipt, err := api.Sell(t.Context(), order)
	done(t, receipt, err)
	if receipt, err = api.Sell(t.Context(), order); err != nil || receipt.Changed() {
		t.Errorf("sold twice: %v, %v", receipt, err)
	}
	other := order
	other.Received = usd(1)
	if _, err := api.Sell(t.Context(), other); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("another sale with the same id: %v", err)
	}
	h := open(t, api, "h")
	if h.Shares != 5*one || *h.Cost != usd(65000) || h.Undated != 0 || len(h.Purchases) != 2 || h.Purchases[1].Shares != 2*one || h.Purchases[1].Paid != usd(20000) || len(h.Sales) != 1 {
		t.Errorf("left %+v", h)
	}
	sale, err := api.Sale(t.Context(), "s")
	if err != nil {
		t.Fatal(err)
	}
	if sale.Name != "Fund h" || sale.Account != "The broker" || *sale.Gain != usd(40000) || !reflect.DeepEqual(sale.Parts, want.Parts) || !sale.CanTakeBack || !sale.CanEdit {
		t.Errorf("%+v", sale)
	}
	used := []investments.Used{
		{Shares: 3 * one, Received: usd(45000), Gain: ref(usd(30000))},
		{Bought: on(2024, 1, 10), Long: true, Shares: 2 * one, Received: usd(30000), Gain: ref(usd(10000))},
	}
	if !reflect.DeepEqual(sale.Used, used) {
		t.Errorf("used %+v", sale.Used)
	}
	years := page(t, api, investments.View{}).Sales
	if len(years) != 1 || years[0].Year != 2026 || years[0].Gain.Amount != usd(40000) || years[0].Unknown != 0 || len(years[0].Rows) != 1 {
		t.Errorf("%+v", years)
	}
	receipt, err = api.TakeBack(t.Context(), "s")
	done(t, receipt, err)
	if h := open(t, api, "h"); h.Shares != 10*one || *h.Cost != usd(100000) || h.Undated != 3*one || *h.UndatedCost != usd(15000) || h.Purchases[1].Note != "gift" {
		t.Errorf("taken back: %+v", h)
	}
	if _, err := api.Sale(t.Context(), "s"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("the sale is still there: %v", err)
	}
}

func TestSellEverything(t *testing.T) {
	f, api := traded(t)
	before := f.Store.Dump()
	order := investments.Order{ID: "all", HoldingID: "h", Day: today, Shares: 10 * one, Received: usd(0), Pick: investments.DearestFirst, Stamp: open(t, api, "h").Stamp}
	receipt, err := api.Sell(t.Context(), order)
	done(t, receipt, err)
	if _, err := api.Holding(t.Context(), "h"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a holding without shares: %v", err)
	}
	if sale, err := api.Sale(t.Context(), "all"); err != nil || *sale.Gain != usd(-100000) || !sale.CanTakeBack || *sale.Parts.Short != usd(-45000) {
		t.Errorf("%+v, %v", sale, err)
	}
	receipt, err = api.TakeBack(t.Context(), "all")
	done(t, receipt, err)
	if now := f.Store.Dump(); !reflect.DeepEqual(now, before) {
		t.Errorf("it is not there again as it was: %v, want %v", now, before)
	}
}

// A sale says what it counts, also when the holding is gone. The type of a holding can be corrected
// after a sale, and a sale from before the type was kept has that of the holding it used up.
func TestUnitOfASale(t *testing.T) {
	f, api := traded(t)
	h := holding("coins", "broker", 4, 40000, 15000)
	h.SecurityType = domain.SecurityCrypto
	closed := holding("old", "broker", 1, 100, 100)
	closed.SecurityType = domain.SecurityOption
	kerneltest.Seed(t, f, kernel.Holdings, h)
	kerneltest.Seed(t, f, kernel.RealizedSales,
		domain.RealizedSale{ID: "closed", AccountID: "broker", HoldingID: "old", Name: "Old", Date: on(2025, 2, 2), Shares: 1, SaleDetails: domain.SaleDetails{Closed: &closed}},
		domain.RealizedSale{ID: "untold", AccountID: "broker", HoldingID: "older", Name: "Older", Date: on(2025, 2, 2), Shares: 1})
	sell := func(id string, shares investments.Decimal) {
		t.Helper()
		works(t)(api.Sell(t.Context(), investments.Order{ID: id, HoldingID: "coins", Day: today, Shares: shares, Received: usd(100), Pick: investments.OldestFirst, Stamp: open(t, api, "coins").Stamp}))
	}
	says := func(want map[string]investments.Unit) {
		t.Helper()
		for id, unit := range want {
			if sale, err := api.Sale(t.Context(), id); err != nil || sale.Unit != unit {
				t.Errorf("%s: %q, %v, not %q", id, sale.Unit, err, unit)
			}
		}
	}
	sell("some", one)
	says(map[string]investments.Unit{"some": investments.CoinsUnit, "closed": investments.ContractsUnit, "untold": investments.NoUnit})
	h.Shares, h.SecurityType = 3, domain.SecurityETF
	kerneltest.Seed(t, f, kernel.Holdings, h)
	says(map[string]investments.Unit{"some": investments.SharesUnit})
	sell("rest", 3*one)
	says(map[string]investments.Unit{"some": investments.CoinsUnit, "rest": investments.SharesUnit})
}

func TestSellRefuses(t *testing.T) {
	f, api := traded(t)
	differs := holding("differs", "broker", 2, 1000, 100)
	differs.Lots = []domain.Lot{{ID: "x", Date: on(2024, 1, 1), Shares: 5, CostBasisMinor: 500}}
	kerneltest.Seed(t, f, kernel.Holdings, differs)
	good := investments.Order{HoldingID: "h", Day: today, Shares: one, Received: usd(1)}
	for name, c := range map[string]struct {
		change func(*investments.Order)
		want   []string
	}{
		"nothing filled in":  {func(o *investments.Order) { *o = investments.Order{HoldingID: "h"} }, []string{"day missing", "shares positive", "received currency"}},
		"wrong":              {func(o *investments.Order) { o.Day, o.Received, o.Pick = on(2026, 3, 19), usd(-1), "best" }, []string{"day future", "received negative", "pick range"}},
		"too many":           {func(o *investments.Order) { o.Shares = 10*one + 1 }, []string{"shares tooMany"}},
		"not bought by then": {func(o *investments.Order) { o.Day, o.Shares = on(2025, 5, 31), 8*one }, []string{"shares tooMany"}},
		"contradicts":        {func(o *investments.Order) { o.HoldingID = "differs" }, []string{"shares purchases"}},
	} {
		order := good
		c.change(&order)
		_, err := api.PreviewSell(t.Context(), order)
		if got := problems(t, err); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
	good.Day, good.Shares = on(2025, 5, 31), 8*one
	_, err := api.PreviewSell(t.Context(), good)
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Args[0] != 7*one {
		t.Errorf("it does not say how many there were: %v", err)
	}
	if h := open(t, api, "differs"); *h.Explained != 5*one || h.Undated != 0 {
		t.Errorf("%+v", h)
	}
	good.HoldingID = "gone"
	if _, err := api.PreviewSell(t.Context(), good); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.Sell(t.Context(), good); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("%v", err)
	}
}

// A sale stays as long as what it used is no longer as it left it.
func TestKeepsASale(t *testing.T) {
	f, api := traded(t)
	sell := func(id string, shares investments.Decimal) {
		t.Helper()
		receipt, err := api.Sell(t.Context(), investments.Order{ID: id, HoldingID: "h", Day: today, Shares: shares, Received: usd(100), Stamp: open(t, api, "h").Stamp})
		done(t, receipt, err)
	}
	sell("one", 4*one)
	sell("two", one)
	if sale, err := api.Sale(t.Context(), "one"); err != nil || sale.CanTakeBack {
		t.Errorf("a later sale used the same purchase: %+v, %v", sale, err)
	}
	_, err := api.TakeBack(t.Context(), "one")
	refuses(t, err, "sale keeps")
	receipt, err := api.Remove(t.Context(), "h")
	done(t, receipt, err)
	_, err = api.TakeBack(t.Context(), "two")
	refuses(t, err, "sale keeps")
	if sales := page(t, api, investments.View{}).Sales; len(sales[0].Rows) != 2 {
		t.Errorf("the sales of a deleted holding: %+v", sales)
	}
	// Older versions did not keep the purchases, and only know two parts.
	kerneltest.Seed(t, f, kernel.RealizedSales, domain.RealizedSale{
		ID: "old", AccountID: "broker", Name: "Old", Date: on(2024, 5, 5), Shares: 0.1 + 0.2, ProceedsMinor: 900, BasisMinor: 700, GainMinor: 200, LongTermGainMinor: 200})
	old, err := api.Sale(t.Context(), "old")
	if err != nil || old.CanTakeBack || old.Used != nil || old.Shares != 30_000_000 || *old.Gain != usd(200) || *old.Parts.Long != usd(200) || old.Parts.Short != nil {
		t.Errorf("%+v, %v", old, err)
	}
	if _, err := api.TakeBack(t.Context(), "none"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestPurchases(t *testing.T) {
	f, api := traded(t)
	before := f.Store.Dump()
	bought := investments.Purchase{ID: "new", HoldingID: "h", Day: on(2026, 2, 1), Shares: one / 2, Paid: usd(7000), Note: " again "}
	if got, err := api.PreviewBuy(t.Context(), bought); err != nil || got.Left != 10*one+one/2 || *got.Cost != usd(107000) || got.Gain != nil {
		t.Errorf("%+v, %v", got, err)
	}
	receipt, err := api.Buy(t.Context(), bought)
	done(t, receipt, err)
	if again, err := api.Buy(t.Context(), bought); err != nil || again.Changed() {
		t.Errorf("bought twice: %v", err)
	}
	other := bought
	other.Paid = usd(1)
	if _, err := api.Buy(t.Context(), other); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("%v", err)
	}
	h := open(t, api, "h")
	if h.Purchases[0].Note != "again" || h.Purchases[0].Long || !h.Purchases[2].Long || *h.Each != *price(10_190_000_000, "USD") {
		t.Errorf("%+v, each %v", h.Purchases, h.Each)
	}
	undo(t, f, receipt, before)

	works(t)(api.Buy(t.Context(), bought))
	edit := investments.PurchaseEdit{Purchase: bought, Stamp: open(t, api, "h").Purchases[0].Stamp}
	edit.Shares, edit.Paid = 2*one, usd(9000)
	if got, err := api.PreviewBuy(t.Context(), edit.Purchase); err != nil || got.Left != 12*one || *got.Cost != usd(109000) {
		t.Errorf("%+v, %v", got, err)
	}
	receipt, err = api.EditPurchase(t.Context(), edit)
	done(t, receipt, err)
	if _, err := api.EditPurchase(t.Context(), edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old stamp: %v", err)
	}
	receipt, err = api.RemovePurchase(t.Context(), "h", "new")
	done(t, receipt, err)
	if h := open(t, api, "h"); h.Shares != 10*one || *h.Cost != usd(100000) {
		t.Errorf("%+v", h.Row)
	}
	if _, err := api.RemovePurchase(t.Context(), "h", "new"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
	edit.Stamp = open(t, api, "h").Stamp
	if _, err := api.EditPurchase(t.Context(), edit); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
	for _, c := range []struct {
		purchase investments.Purchase
		want     []string
	}{
		{investments.Purchase{HoldingID: "h"}, []string{"day missing", "shares positive", "paid currency"}},
		{investments.Purchase{HoldingID: "h", Day: on(2027, 1, 1), Shares: 1, Paid: usd(-1)}, []string{"day future", "paid negative"}},
		{investments.Purchase{HoldingID: "h", Day: today, Shares: 1 << 62, Paid: usd(1)}, []string{"shares range"}},
	} {
		_, err := api.PreviewBuy(t.Context(), c.purchase)
		refuses(t, err, c.want...)
	}
}

func works(t testing.TB) func(kernel.Receipt, error) {
	return func(receipt kernel.Receipt, err error) { t.Helper(); done(t, receipt, err) }
}

// What a share cost is rounded to the cent, and only finer below one dollar.
func TestCostOfOneShare(t *testing.T) {
	f, api := traded(t)
	kerneltest.Seed(t, f, kernel.Holdings, holding("fund", "broker", 19.6, 442000, 23000), holding("one", "broker", 3, 300, 100), holding("coin", "broker", 3, 100, 40))
	for id, want := range map[string]investments.Decimal{"fund": 22_551_000_000, "one": 100_000_000, "coin": 33_333_333} {
		if got := open(t, api, id).Each; got == nil || *got != *price(want, "USD") {
			t.Errorf("%s: %+v", id, got)
		}
	}
}

func TestPurchaseThatWasSold(t *testing.T) {
	_, api := traded(t)
	receipt, err := api.Sell(t.Context(), investments.Order{ID: "s", HoldingID: "h", Day: on(2025, 7, 1), Shares: 4 * one, Received: usd(1), Stamp: open(t, api, "h").Stamp})
	done(t, receipt, err)
	first := open(t, api, "h").Purchases[1]
	edit := investments.PurchaseEdit{Purchase: first.Purchase, Stamp: first.Stamp}
	edit.Day = on(2025, 7, 2)
	_, err = api.EditPurchase(t.Context(), edit)
	refuses(t, err, "day range")
	receipt, err = api.RemovePurchase(t.Context(), "h", "second")
	done(t, receipt, err)
	_, err = api.RemovePurchase(t.Context(), "h", "first")
	refuses(t, err, "shares lastShares")
}

func TestIncome(t *testing.T) {
	f, api := traded(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "div", Name: "Dividends", Kind: domain.KindIncome},
		domain.Category{ID: "int", Name: "Interest", Kind: domain.KindIncome},
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	paid := investments.Income{ID: "d", HoldingID: "h", Day: on(2026, 3, 1), Amount: usd(1500), CategoryID: "div", Description: "Dividend from Fund h"}
	receipt, err := api.RecordIncome(t.Context(), paid)
	done(t, receipt, err)
	if again, err := api.RecordIncome(t.Context(), paid); err != nil || again.Changed() {
		t.Errorf("booked twice: %v", err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, entry("salary", "broker", on(2026, 3, 1), usd(9)))
	h := open(t, api, "h")
	if h.Paid.Year != usd(1500) || len(h.Paid.Rows) != 1 || h.Paid.Rows[0].TransactionID != "d" || h.Paid.Tenths != nil {
		t.Errorf("%+v", h.Paid)
	}
	if h.Paid.LastCategoryID != "div" || len(h.Paid.Categories) != 2 || h.Paid.Categories[0].ID != "div" || h.Paid.Categories[1].ID != "int" {
		t.Errorf("paid categories = %+v, last = %q", h.Paid.Categories, h.Paid.LastCategoryID)
	}
	if got := page(t, api, investments.View{AccountID: "broker", Months: 6}).Result; got.Income != usd(1500) || got.In != usd(9) || got.Prices != usd(0) {
		t.Errorf("%+v", got)
	}
	_, err = api.RecordIncome(t.Context(), investments.Income{ID: "e", HoldingID: "h", Amount: usd(0)})
	refuses(t, err, "day missing", "amount positive", "category category")
	_, err = api.RecordIncome(t.Context(), investments.Income{ID: "e", HoldingID: "h", Day: today, Amount: eur(5), CategoryID: "div"})
	refuses(t, err, "amount currency")
	_, err = api.RecordIncome(t.Context(), investments.Income{ID: "e", HoldingID: "h", Day: today, Amount: usd(500), CategoryID: "food"})
	refuses(t, err, "category category")
	_, err = api.RecordIncome(t.Context(), investments.Income{ID: "e", HoldingID: "h", Day: today, Amount: usd(500), CategoryID: "gone"})
	refuses(t, err, "category category")
	// The rate is known once the shares were held all year. A payment of a year ago is not in it.
	quiet := holding("quiet", "broker", 1, 20000, 100)
	kerneltest.Seed(t, f, kernel.Holdings, quiet)
	for i, day := range []int{18, 19} {
		row := entry("q"+strconv.Itoa(i), "broker", on(2025, 3, day), usd(500))
		row.HoldingID = "quiet"
		kerneltest.Seed(t, f, kernel.Transactions, row)
	}
	if paid := open(t, api, "quiet").Paid; paid.Year != usd(500) || *paid.Tenths != 25 || len(paid.Rows) != 2 || !paid.Rows[0].Day.Equal(on(2025, 3, 19)) || paid.LastCategoryID != "" {
		t.Errorf("%+v", paid)
	}
}

// TestRecordIncomeCategoryAndContract checks category suggestion, refusal without one,
// viewer permissions, Undo, failed save, and an empty household for RecordIncome.
func TestRecordIncomeCategoryAndContract(t *testing.T) {
	// Empty household: no accounts, holdings, or categories.
	emptyF, emptyAPI := empty(t)
	_ = emptyF
	if p := page(t, emptyAPI, investments.View{}); !p.Empty {
		t.Fatalf("empty household Page.Empty = false")
	}
	if _, err := emptyAPI.RecordIncome(t.Context(), investments.Income{ID: "d", HoldingID: "none", Day: today, Amount: usd(100), CategoryID: "div"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("empty RecordIncome = %v, want ErrNotFound", err)
	}

	f, api := traded(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "div", Name: "Dividends", Kind: domain.KindIncome},
		domain.Category{ID: "int", Name: "Interest", Kind: domain.KindIncome},
	)
	other := holding("other", "broker", 1, 10000, 100)
	kerneltest.Seed(t, f, kernel.Holdings, other)

	// Refused without a category, changing nothing.
	before := f.Store.Dump()
	_, err := api.RecordIncome(t.Context(), investments.Income{ID: "d0", HoldingID: "h", Day: today, Amount: usd(250)})
	refuses(t, err, "category category")
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("refused RecordIncome changed store")
	}

	// Viewer is refused and changes nothing.
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.RecordIncome(t.Context(), investments.Income{ID: "dv", HoldingID: "h", Day: today, Amount: usd(250), CategoryID: "div"}); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("viewer RecordIncome = %v, want ErrForbidden", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("viewer RecordIncome changed store")
	}
	f.Identity.Become(domain.RoleOwner)

	// Record first dividend with "div": saved as Reviewed=true, suggested for the same holding only.
	receipt, err := api.RecordIncome(t.Context(), investments.Income{ID: "d1", HoldingID: "h", Day: on(2026, 2, 1), Amount: usd(250), CategoryID: "div", Description: "Dividend"})
	done(t, receipt, err)
	txn, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Transaction, error) {
		return kernel.Require(r, kernel.Transactions, "d1")
	})
	if err != nil || txn.CategoryID != "div" || !txn.Reviewed {
		t.Fatalf("saved dividend = %+v, %v", txn, err)
	}
	if got := open(t, api, "h").Paid.LastCategoryID; got != "div" {
		t.Errorf("same holding LastCategoryID = %q, want div", got)
	}
	if got := open(t, api, "other").Paid.LastCategoryID; got != "" {
		t.Errorf("other holding LastCategoryID = %q, want empty", got)
	}

	// Undo removes the dividend and clears the suggestion.
	undo(t, f, receipt, before)
	if got := open(t, api, "h").Paid.LastCategoryID; got != "" {
		t.Errorf("after Undo LastCategoryID = %q, want empty", got)
	}

	// Person can change the suggested category on a later dividend, and the latest wins.
	r1, err := api.RecordIncome(t.Context(), investments.Income{ID: "d1", HoldingID: "h", Day: on(2026, 2, 1), Amount: usd(250), CategoryID: "div"})
	done(t, r1, err)
	r2, err := api.RecordIncome(t.Context(), investments.Income{ID: "d2", HoldingID: "h", Day: on(2026, 3, 1), Amount: usd(300), CategoryID: "int"})
	done(t, r2, err)
	if got := open(t, api, "h").Paid.LastCategoryID; got != "int" {
		t.Errorf("latest dividend LastCategoryID = %q, want int", got)
	}

	// Non-person cause (kernel.CauseOf) is allowed without a category and stored unreviewed.
	autoCtx := kernel.Through(t.Context(), kernel.Cause{Kind: kernel.CauseImport, ID: "imp"})
	rAuto, err := api.RecordIncome(autoCtx, investments.Income{ID: "d-auto", HoldingID: "h", Day: on(2026, 3, 2), Amount: usd(100)})
	done(t, rAuto, err)
	autoTxn, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Transaction, error) {
		return kernel.Require(r, kernel.Transactions, "d-auto")
	})
	if err != nil || autoTxn.CategoryID != "" || autoTxn.Reviewed {
		t.Fatalf("automated dividend = %+v, %v", autoTxn, err)
	}

	// Failed save returns error and leaves state unchanged.
	var failOn bool
	errDiskFull := errors.New("disk full")
	fFail := kerneltest.New(t, func(c *kernel.Config) {
		c.Storage = failCommitStorage{Storage: c.Storage, fail: func() bool { return failOn }, err: errDiskFull}
	})
	fFail.Clock.Set(today)
	kerneltest.Seed(t, fFail, kernel.Accounts, account("broker", domain.TypeInvestment, usd(50000), on(2024, 1, 1)))
	kerneltest.Seed(t, fFail, kernel.Holdings, holding("h", "broker", 1, 10000, 100))
	kerneltest.Seed(t, fFail, kernel.Categories, domain.Category{ID: "div", Name: "Dividends", Kind: domain.KindIncome})
	failBefore := fFail.Store.Dump()
	failOn = true
	failAPI := investments.New(fFail.Kernel)
	if _, err := failAPI.RecordIncome(t.Context(), investments.Income{ID: "df", HoldingID: "h", Day: today, Amount: usd(100), CategoryID: "div"}); !errors.Is(err, errDiskFull) {
		t.Fatalf("RecordIncome with failing Commit = %v, want %v", err, errDiskFull)
	}
	failOn = false
	if !reflect.DeepEqual(failBefore, fFail.Store.Dump()) {
		t.Fatal("failed save changed store")
	}
}

type failCommitStorage struct {
	kernel.Storage
	fail func() bool
	err  error
}

func (s failCommitStorage) Commit(ctx context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	if s.fail() {
		return 0, s.err
	}
	return s.Storage.Commit(ctx, base, changes)
}

// dice are random numbers that follow from the first one (splitmix64), so that a failure can be repeated.
type dice uint64

func (d *dice) Int64N(n int64) int64 {
	*d += 0x9e3779b97f4a7c15
	z := uint64(*d)
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return int64((z ^ z>>31) % uint64(n))
}

func (d *dice) IntN(n int) int { return int(d.Int64N(int64(n))) }

// addsUp checks that the holdings of each account and the cash beside them are its balance. There is no
// cash when the holdings are worth more.
func addsUp(t *testing.T, api investments.API) {
	t.Helper()
	page, err := api.Page(t.Context(), investments.View{Months: 12})
	if err != nil || len(page.Accounts) != 2 {
		t.Fatalf("%d accounts, %v", len(page.Accounts), err)
	}
	for _, a := range page.Accounts {
		left := a.Balance
		for _, row := range a.Rows {
			if row.Value == nil || row.Value.Currency != left.Currency {
				t.Fatalf("%s in %s has the value %v", row.ID, left.Currency, row.Value)
			}
			left.Amount -= row.Value.Amount
		}
		if a.Cash == nil && left.Amount >= 0 || a.Cash != nil && *a.Cash != left {
			t.Fatalf("%s: %v is left of the balance, and the cash is %v", a.ID, left, a.Cash)
		}
	}
}

// Whatever a person does in whatever order: no cent of the cost gets lost, Undo leaves exactly what
// was there, and no command changes a balance unless it books money (#364).
func FuzzTrades(f *testing.F) {
	for seed := range uint64(60) { // so that go test alone goes through many of them
		f.Add(seed, uint8(30))
	}
	f.Fuzz(func(t *testing.T, seed uint64, steps uint8) {
		fixture, api := traded(t)
		random := dice(seed)
		spent := int64(100000) // what all shares ever cost that were not sold or removed
		for i := range min(steps, 30) {
			before := fixture.Store.Dump()
			h, err := api.Holding(t.Context(), "h")
			if errors.Is(err, kernel.ErrNotFound) {
				return // everything was sold
			}
			if err != nil {
				t.Fatal(err)
			}
			id := "n" + strconv.Itoa(int(i))
			var receipt kernel.Receipt
			change := int64(0)
			switch action := random.IntN(4); {
			case action == 0:
				shares := 1 + investments.Decimal(random.Int64N(int64(h.Shares)))
				order := investments.Order{ID: id, HoldingID: "h", Day: today, Shares: shares, Received: usd(random.Int64N(1e6)), Stamp: h.Stamp}
				outcome, err := api.PreviewSell(t.Context(), order)
				if err != nil {
					t.Fatal(err)
				}
				if receipt, err = api.Sell(t.Context(), order); err != nil {
					t.Fatal(err)
				}
				sum := money.Money{Currency: "USD"}
				for _, part := range []*money.Money{outcome.Parts.Long, outcome.Parts.Short, outcome.Parts.Undated} {
					if part != nil {
						sum.Amount += part.Amount
					}
				}
				if sum != *outcome.Gain {
					t.Fatalf("parts add up to %v, gain %v", sum, *outcome.Gain)
				}
				change = -(order.Received.Amount - outcome.Gain.Amount)
			case action == 1 && len(h.Sales) > 0:
				sale, err := api.Sale(t.Context(), h.Sales[random.IntN(len(h.Sales))].ID)
				if err != nil {
					t.Fatal(err)
				}
				receipt, err = api.TakeBack(t.Context(), sale.ID)
				if sale.CanTakeBack != (err == nil) {
					t.Fatalf("can take back: %v, but %v", sale.CanTakeBack, err)
				}
				if err != nil {
					continue
				}
				change = sale.Received.Amount - sale.Gain.Amount
			case action == 2 && len(h.Purchases) > 1:
				gone := h.Purchases[random.IntN(len(h.Purchases))]
				if receipt, err = api.RemovePurchase(t.Context(), "h", gone.ID); err != nil {
					t.Fatal(err)
				}
				change = -gone.Paid.Amount
			default:
				change = random.Int64N(1e6)
				bought := investments.Purchase{ID: id, HoldingID: "h", Day: on(2025, 1, 1+random.IntN(300)), Shares: 1 + investments.Decimal(random.Int64N(1e10)), Paid: usd(change)}
				if receipt, err = api.Buy(t.Context(), bought); err != nil {
					t.Fatal(err)
				}
			}
			after := fixture.Store.Dump()
			if !reflect.DeepEqual(after["transactions"], before["transactions"]) || !reflect.DeepEqual(after["accounts"], before["accounts"]) {
				t.Fatal("a trade changed the books")
			}
			spent += change
			if now, err := api.Holding(t.Context(), "h"); err == nil && now.Cost.Amount != spent {
				t.Fatalf("step %d: the cost is %v, want %d", i, now.Cost, spent)
			}
			if random.IntN(3) == 0 {
				undo(t, fixture, receipt, before)
				spent -= change
			}
			addsUp(t, api)
		}
	})
}
