// SPDX-License-Identifier: MIT

package investments_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestAdd(t *testing.T) {
	f, api := traded(t)
	form, err := api.Form(t.Context(), "")
	if err != nil || len(form.Accounts) != 2 || form.Accounts[0] != (investments.FormAccount{ID: "broker", Name: "The broker", Currency: "USD"}) || form.Edit != nil || !form.Today.Equal(today) {
		t.Errorf("%+v, %v", form, err)
	}
	before := f.Store.Dump()
	draft := investments.Draft{
		ID: "coin", AccountID: "euros", Shares: 123_456_789, Paid: ref(eur(0)), Price: price(2300, "EUR"), Bought: on(2024, 2, 29),
		Details: investments.Details{Ticker: " abc ", Class: investments.Crypto, Fee: ref(investments.Decimal(3_500_000)), Industry: " Web ", Region: "World"},
	}
	receipt, err := api.Add(t.Context(), draft)
	done(t, receipt, err)
	if again, err := api.Add(t.Context(), draft); err != nil || again.Changed() {
		t.Errorf("added twice: %v", err)
	}
	h := open(t, api, "coin")
	// 1.23456789 shares at EUR 0.000023 are worth nothing in cents, and were free.
	if h.Shares != draft.Shares || *h.Price != *draft.Price || *h.Value != eur(0) || *h.Cost != eur(0) || h.Percent != nil || *h.Gain != eur(0) || !h.Priced.Equal(today) {
		t.Errorf("%+v", h.Row)
	}
	if h.Details != (investments.Details{Ticker: "abc", Class: investments.Crypto, Fee: h.Details.Fee, Industry: "Web", Region: "World"}) || *h.Details.Fee != 3_500_000 {
		t.Errorf("%+v", h.Details)
	}
	if len(h.Purchases) != 1 || !h.Purchases[0].Long || h.Purchases[0].CostUnknown || h.Undated != 0 {
		t.Errorf("%+v", h.Purchases)
	}
	if stored := kerneltest.All(t, f, kernel.Holdings)[0]; stored.Currency != "EUR" {
		t.Errorf("it does not say what it is in: %+v", stored)
	}
	undo(t, f, receipt, before)

	draft = investments.Draft{ID: "plain", AccountID: "broker", Shares: 2 * one, Bought: on(2025, 1, 1), Details: investments.Details{Name: "Plain"}}
	works(t)(api.Add(t.Context(), draft))
	h = open(t, api, "plain")
	if h.Cost != nil || h.Price != nil || h.Each != nil || !h.Purchases[0].CostUnknown || h.Paid.Tenths != nil {
		t.Errorf("nobody said what it cost: %+v", h)
	}
	// What is not known about one purchase is not known about a sale of it.
	order := investments.Order{ID: "s", HoldingID: "plain", Day: today, Shares: one, Received: usd(500), Stamp: h.Stamp}
	if outcome, err := api.PreviewSell(t.Context(), order); err != nil || outcome.Gain != nil || outcome.Cost != nil || outcome.Parts != (investments.Parts{}) {
		t.Errorf("%+v, %v", outcome, err)
	}
	works(t)(api.Sell(t.Context(), order))
	if sale, err := api.Sale(t.Context(), "s"); err != nil || sale.Gain != nil || sale.Used[0].Gain != nil || !sale.CanTakeBack {
		t.Errorf("%+v, %v", sale, err)
	}
	if years := page(t, api, investments.View{}).Sales; years[0].Unknown != 1 || !years[0].Gain.Amount.IsZero() {
		t.Errorf("%+v", years)
	}
}

// Nobody has said what the first shares cost. Selling them and taking that back leaves it so.
func TestTakeBackKeepsACostUnknown(t *testing.T) {
	_, api := traded(t)
	works(t)(api.Add(t.Context(), investments.Draft{ID: "plain", AccountID: "broker", Shares: 10 * one, Bought: on(2025, 1, 1), Details: investments.Details{Name: "Plain"}}))
	works(t)(api.Buy(t.Context(), investments.Purchase{ID: "more", HoldingID: "plain", Day: today, Shares: 10 * one, Paid: usd(1_000)}))
	before := open(t, api, "plain")
	order := investments.Order{ID: "s", HoldingID: "plain", Day: today, Shares: 10 * one, Received: usd(1_000), Stamp: before.Stamp}
	works(t)(api.Sell(t.Context(), order))
	works(t)(api.TakeBack(t.Context(), "s"))
	after := open(t, api, "plain")
	if after.Cost != nil || after.Gain != nil || !after.Purchases[len(after.Purchases)-1].CostUnknown && !after.Purchases[0].CostUnknown {
		t.Errorf("cost %v, gain %v, purchases %+v", after.Cost, after.Gain, after.Purchases)
	}
	order.Stamp = after.Stamp
	if outcome, err := api.PreviewSell(t.Context(), order); err != nil || outcome.Gain != nil {
		t.Errorf("selling them again: %+v, %v", outcome, err)
	}
}

func TestAddRefuses(t *testing.T) {
	_, api := traded(t)
	late := on(2026, 3, 19)
	for name, c := range map[string]struct {
		draft investments.Draft
		want  []string
	}{
		"no account":   {investments.Draft{}, []string{"account missing"}},
		"nothing":      {investments.Draft{AccountID: "broker"}, []string{"name name", "shares positive"}},
		"all wrong":    {investments.Draft{AccountID: "broker", Shares: 1, Details: investments.Details{Name: "x", Class: "socks", Fee: ref(-one)}, Paid: ref(usd(-1)), Price: price(-1, "USD"), Priced: late, Bought: late}, []string{"class range", "fee negative", "paid negative", "price negative", "priced future", "bought future"}},
		"currencies":   {investments.Draft{AccountID: "broker", Shares: 1, Details: investments.Details{Name: "x", Fee: ref(101 * one)}, Paid: ref(eur(1)), Price: price(1, "EUR")}, []string{"fee range", "paid currency", "price currency"}},
		"much too big": {investments.Draft{AccountID: "broker", Shares: 1 << 60, Details: investments.Details{Name: "x"}, Price: price(1<<60, "USD")}, []string{"shares range"}},
	} {
		c.draft.ID = "x"
		_, err := api.Add(t.Context(), c.draft)
		if got := problems(t, err); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if _, err := api.Add(t.Context(), investments.Draft{ID: "x", AccountID: "gone"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestEdit(t *testing.T) {
	f, api := traded(t)
	form, err := api.Form(t.Context(), "h")
	if err != nil || form.Account.ID != "broker" || form.Edit.Shares != 10*one || *form.Edit.Paid != usd(100000) {
		t.Fatalf("%+v, %v", form, err)
	}
	before := f.Store.Dump()
	edit := *form.Edit
	edit.Class, edit.Name, edit.Shares, edit.Paid = investments.Bonds, "Other", 12*one, ref(usd(110000))
	receipt, err := api.Edit(t.Context(), edit)
	done(t, receipt, err)
	h := open(t, api, "h")
	if h.Name != "Other" || h.Details.Class != investments.Bonds || h.Undated != 5*one || *h.UndatedCost != usd(25000) || h.Purchases[1].Paid != usd(40000) {
		t.Errorf("%+v", h)
	}
	if _, err := api.Edit(t.Context(), edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("%v", err)
	}
	undo(t, f, receipt, before)
	edit = *form.Edit
	edit.Shares = 7*one - 1
	_, err = api.Edit(t.Context(), edit)
	refuses(t, err, "shares purchases")
	edit.Shares, edit.Paid = 7*one, ref(usd(85001))
	_, err = api.Edit(t.Context(), edit)
	refuses(t, err, "paid purchases")
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid); invalid.Problems[0].Args[0] != usd(85000) {
		t.Errorf("%v", invalid.Problems[0].Args)
	}
	edit.Shares, edit.Paid, edit.Name, edit.Ticker = 0, ref(eur(1)), " ", ""
	_, err = api.Edit(t.Context(), edit)
	refuses(t, err, "name name", "shares positive", "paid currency")

	// A holding that contradicts its purchases can be renamed as it is.
	differs := holding("differs", "broker", 2, 1000, 100)
	differs.AssetClass, differs.SecurityType = "", domain.SecurityStock
	differs.Lots = []domain.Lot{{ID: "x", Date: on(2024, 1, 1), Shares: 5, CostBasisMinor: 500}}
	kerneltest.Seed(t, f, kernel.Holdings, differs)
	if form, err = api.Form(t.Context(), "differs"); err != nil || form.Edit.Class != investments.Stocks {
		t.Fatalf("%+v, %v", form, err)
	}
	edit = *form.Edit
	edit.Name, edit.Class = "Renamed", investments.Unsorted
	works(t)(api.Edit(t.Context(), edit))
	if h := open(t, api, "differs"); h.Name != "Renamed" || h.Details.Class != investments.Unsorted || *h.Explained != 5*one || h.Shares != 2*one {
		t.Errorf("%+v", h)
	}
	if _, err := api.Remove(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
	if _, err := api.Form(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

// Editing a holding saves a yearly fee finer than 0.01% (such as 0.015%), a 0% fee, industry and
// region without losing its purchases, including in a zero-decimal currency (#630).
func TestEditSavesFineFeeAndDetails(t *testing.T) {
	f, api := traded(t)
	form, err := api.Form(t.Context(), "h")
	if err != nil {
		t.Fatal(err)
	}
	edit := *form.Edit
	edit.Fee = ref(investments.Decimal(1_500_000)) // 0.015%
	edit.Industry, edit.Region = "Index", "United States"
	works(t)(api.Edit(t.Context(), edit))

	h := open(t, api, "h")
	if h.Details.Fee == nil || *h.Details.Fee != 1_500_000 || h.Details.Industry != "Index" || h.Details.Region != "United States" || len(h.Purchases) != 2 {
		t.Fatalf("after editing fee and details: %+v", h)
	}
	// h is 10 shares at $150.00 = $1,500.00; 0.015% of $1,500.00 is $0.225 -> $0.23.
	if got := page(t, api, investments.View{}).Fees; len(got.Rows) != 1 || got.Rows[0].Percent != 1_500_000 || got.Rows[0].Yearly != usd(23) || got.Unknown != 0 {
		t.Errorf("fees at 0.015%%: %+v", got)
	}
	// A 0% fee counts as entered, not missing.
	form, err = api.Form(t.Context(), "h")
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Fee = ref(investments.Decimal(0))
	works(t)(api.Edit(t.Context(), *form.Edit))
	if got := page(t, api, investments.View{}).Fees; len(got.Rows) != 1 || got.Rows[0].Percent != 0 || got.Rows[0].Yearly != usd(0) || got.Unknown != 0 {
		t.Errorf("fees at 0%%: %+v", got)
	}

	// Zero-decimal currency (JPY): 100 shares at ¥10,000 = ¥1,000,000; 0.015% = ¥150.
	jpyAcct := account("yen", domain.TypeInvestment, money.New(1_000_000, "JPY"), on(2025, 1, 1))
	kerneltest.Seed(t, f, kernel.Accounts, jpyAcct)
	works(t)(api.Add(t.Context(), investments.Draft{
		ID: "jpyfund", AccountID: "yen", Shares: 100 * one, Price: price(10000*one, "JPY"),
		Details: investments.Details{Name: "Topix", Class: investments.Stocks, Fee: ref(investments.Decimal(1_500_000))},
	}))
	got := page(t, api, investments.View{AccountID: "yen"}).Fees
	if len(got.Rows) != 1 || got.Rows[0].Yearly != money.New(150, "JPY") {
		t.Errorf("JPY fee at 0.015%%: %+v", got)
	}
}

func TestFormWords(t *testing.T) {
	_, api := held(t)
	if form, err := api.Form(t.Context(), ""); err != nil || !slices.Equal(form.Industries, []string{"Tech"}) || form.Regions != nil {
		t.Errorf("%+v, %v", form, err)
	}
}

// Two contracts at $220.00 for one contract are $440.00 (#689), until their last day is over. What comes
// after it only a person can say.
func TestOption(t *testing.T) {
	f, api := traded(t)
	shares := holding("shares", "broker", 1, 100, 15000)
	shares.Ticker, shares.SecurityType = "ABC", domain.SecurityStock
	kerneltest.Seed(t, f, kernel.Holdings, shares)
	works(t)(api.Add(t.Context(), investments.Draft{
		ID: "calls", AccountID: "broker", Shares: 2 * one, Paid: ref(usd(30000)), Price: price(220*one, "USD"),
		Details: investments.Details{Name: "ABC calls", Ticker: "ABC", Class: investments.Stocks, Option: true, Expires: today, Fee: ref(one)},
	}))
	h := open(t, api, "calls")
	if h.Unit != investments.ContractsUnit || *h.Value != usd(44000) || *h.Gain != usd(14000) || h.Expired || !h.Expires.Equal(today) || h.Details.Class != investments.Stocks {
		t.Errorf("on its last day: %+v", h)
	}
	if h := open(t, api, "shares"); h.Unit != investments.SharesUnit || h.Details.Option || !h.Expires.IsZero() {
		t.Errorf("%+v", h)
	}
	if h := open(t, api, "h"); h.Unit != investments.NoUnit || h.Expired {
		t.Errorf("nobody has said its type: %+v", h.Row)
	}
	// The price of the shares is not that of the option on them.
	works(t)(api.SetPrices(t.Context(), today, investments.NewPrice{SecurityID: "USD|securities|ABC", Price: *price(160*one, "USD"), Shown: price(150*one, "USD")}))
	if h := open(t, api, "calls"); *h.Value != usd(44000) {
		t.Errorf("%+v", h.Row)
	}
	set := func(change func(*investments.Edit)) investments.Holding {
		t.Helper()
		form, err := api.Form(t.Context(), "calls")
		if err != nil {
			t.Fatal(err)
		}
		change(form.Edit)
		works(t)(api.Edit(t.Context(), *form.Edit))
		return open(t, api, "calls")
	}
	before := page(t, api, investments.View{})
	h = set(func(e *investments.Edit) { e.Expires = today.AddDate(0, 0, -1) })
	if !h.Expired || h.Price != nil || h.Value != nil || h.Gain != nil || h.Percent != nil || h.Old || !h.Priced.IsZero() || *h.Cost != usd(30000) || h.Shares != 2*one {
		t.Errorf("the day after: %+v", h)
	}
	after := page(t, api, investments.View{})
	if after.Total.Amount != before.Total.Amount || after.Opening.Unknown != before.Opening.Unknown+1 || after.Opening.Prices != before.Opening.Prices-1 || len(after.Fees.Rows) != len(before.Fees.Rows)-1 || after.Fees.Unknown != before.Fees.Unknown {
		t.Errorf("before %+v, %+v, after %+v, %+v", before.Opening, before.Fees, after.Opening, after.Fees)
	}
	if _, err := api.SetPrices(t.Context(), today, investments.NewPrice{SecurityID: "calls", Price: *price(one, "USD")}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a price for an option that is over: %v", err)
	}
	// Renaming it loses nothing, and somebody who entered a wrong day gets the value back.
	set(func(e *investments.Edit) { e.Name = "Calls" })
	if h = set(func(e *investments.Edit) { e.Expires = today.AddDate(0, 0, 1) }); h.Name != "Calls" || h.Expired || *h.Value != usd(44000) {
		t.Errorf("%+v", h)
	}
	if h = set(func(e *investments.Edit) { e.Class = investments.Unsorted }); h.Unit != investments.ContractsUnit || h.Details.Class != investments.Unsorted {
		t.Errorf("%+v", h)
	}
	if h = set(func(e *investments.Edit) { e.Option, e.Class = false, investments.Stocks }); h.Unit != investments.NoUnit || !h.Expires.IsZero() || h.Details.Class != investments.Stocks || h.Expired {
		t.Errorf("no option any more: %+v", h)
	}
	// It ended worthless: a sale for nothing on its last day.
	h = set(func(e *investments.Edit) { e.Option, e.Expires = true, today.AddDate(0, 0, -1) })
	works(t)(api.Sell(t.Context(), investments.Order{ID: "over", HoldingID: "calls", Day: h.Expires, Shares: 2 * one, Received: usd(0), Stamp: h.Stamp}))
	if sale, err := api.Sale(t.Context(), "over"); err != nil || *sale.Gain != usd(-30000) {
		t.Errorf("%+v, %v", sale, err)
	}
}

// One price counts for every holding of a security. Newer ones are not overwritten by older ones.
func TestPrices(t *testing.T) {
	f, api := held(t)
	same := holding("same", "pension", 1, 100, 5100)
	same.Ticker, same.Currency, same.PriceAsOf = "TA ", "EUR", on(2026, 1, 1)
	coins := account("coins", domain.TypeCrypto, usd(100000), on(2026, 1, 1))
	kerneltest.Seed(t, f, kernel.Accounts, coins)
	coin := holding("coin", "coins", 1, 100, 100)
	coin.Ticker = "TA"
	kerneltest.Seed(t, f, kernel.Holdings, same, coin)
	got, err := api.Prices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byTicker := map[string]investments.Quote{}
	for _, quote := range got.Rows {
		byTicker[quote.SecurityID] = quote
	}
	if got.Rows[0].Price != nil || got.Rows[0].Ticker != "Tc" || got.Rows[1].Ticker != "Te" || !got.Rows[1].Old || len(got.Rows) != 6 {
		t.Errorf("the missing one first, then the oldest: %+v", got.Rows)
	}
	euro := byTicker["EUR|securities|TA"]
	if !slices.Equal(euro.HoldingIDs, []string{"d", "same"}) || *euro.Price != *price(25*one, "EUR") || !euro.Priced.Equal(on(2026, 3, 1)) {
		t.Errorf("%+v", euro)
	}
	before := f.Store.Dump()
	next := investments.NewPrice{SecurityID: euro.SecurityID, Price: *price(2_612_345_678, "EUR"), Shown: euro.Price}
	receipt, err := api.SetPrices(t.Context(), today, next)
	done(t, receipt, err)
	if again, err := api.SetPrices(t.Context(), today, next); err != nil || again.Changed() {
		t.Errorf("sent twice: %v", err)
	}
	for _, id := range euro.HoldingIDs {
		if h := open(t, api, id); *h.Price != next.Price || !h.Priced.Equal(today) {
			t.Errorf("%s: %+v", id, h.Row)
		}
	}
	if h := open(t, api, "d"); *h.Value != eur(26123) {
		t.Errorf("ten shares at EUR 26.12345678 are worth %v", h.Value)
	}
	next.Price.Units++
	if _, err := api.SetPrices(t.Context(), today, next); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("somebody else changed it: %v", err)
	}
	undo(t, f, receipt, before)
	receipt, err = api.ConfirmPrices(t.Context(), on(2026, 3, 10), euro.SecurityID, "USD|securities|TE")
	if !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
	receipt, err = api.ConfirmPrices(t.Context(), on(2026, 3, 10), euro.SecurityID)
	done(t, receipt, err)
	if h := open(t, api, "same"); *h.Price != *euro.Price || !h.Priced.Equal(on(2026, 3, 10)) {
		t.Errorf("%+v", h.Row)
	}
	_, err = api.ConfirmPrices(t.Context(), on(2026, 3, 9), euro.SecurityID, "USD|securities|TC")
	refuses(t, err, "day older", "price noPrice")
	_, err = api.SetPrices(t.Context(), on(2026, 3, 19), investments.NewPrice{SecurityID: euro.SecurityID, Price: *price(-1, "EUR"), Shown: euro.Price}, investments.NewPrice{SecurityID: "USD|securities|TC", Price: *price(1, "EUR")})
	refuses(t, err, "day future", "price negative", "price currency")
	_, err = api.SetPrices(t.Context(), on(2026, 3, 9), investments.NewPrice{SecurityID: euro.SecurityID, Price: *price(1, "EUR"), Shown: euro.Price})
	refuses(t, err, "day older")
	kerneltest.Seed(t, f, kernel.Holdings, holding("many", "broker", 3_000_000, 100, 100))
	_, err = api.SetPrices(t.Context(), today, investments.NewPrice{SecurityID: "USD|securities|TMANY", Price: *price(1<<62, "USD"), Shown: price(one, "USD")})
	refuses(t, err, "price range")
	if _, err := api.SetPrices(t.Context(), today, investments.NewPrice{SecurityID: "gone"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
	// Worth nothing is a price.
	free := investments.NewPrice{SecurityID: "USD|securities|TC", Price: *price(0, "USD")}
	works(t)(api.SetPrices(t.Context(), today, free))
	if h := open(t, api, "c"); h.Price == nil || *h.Value != usd(0) || h.Old {
		t.Errorf("%+v", h.Row)
	}
}

// Older records in an account of another currency do not say what they are in. Nothing is made of
// them until somebody says so, and what they say changes no amount (#625).
func TestUnclear(t *testing.T) {
	f, api := traded(t)
	kerneltest.Seed(t, f, kernel.Holdings, holding("u", "euros", 10, 90000, 10000))
	kerneltest.Seed(t, f, kernel.RealizedSales, domain.RealizedSale{ID: "us", AccountID: "euros", Name: "Old", Date: on(2025, 2, 2), Shares: 1, ProceedsMinor: 900, GainMinor: 100, BasisMinor: 800})
	got := page(t, api, investments.View{Months: 12})
	want := []investments.Unclear{{AccountID: "euros", Account: "The euros", HoldingIDs: []string{"u"}, SaleIDs: []string{"us"}, Entered: "USD", Currency: "EUR"}}
	readings := got.Unclear[0].Readings
	got.Unclear[0].Readings = nil
	if !reflect.DeepEqual(got.Unclear, want) {
		t.Errorf("%+v", got.Unclear)
	}
	// Each answer says what comes of it. In yen the numbers were typed as dollars, or as yen before that.
	for _, c := range []struct {
		investments.Answer
		likely                      bool
		cost, value, received, gain int64
	}{
		{investments.Answer{Currency: "EUR", Then: "EUR"}, true, 90000, 100000, 900, 100},
		{investments.Answer{Currency: "USD", Then: "USD"}, true, 90000, 100000, 900, 100},
		{investments.Answer{Currency: "JPY", Then: "JPY"}, false, 90000, 100000, 900, 100},
		{investments.Answer{Currency: "JPY", Then: "USD"}, false, 900, 1000, 9, 1},
		{investments.Answer{Currency: "KWD", Then: "USD"}, false, 900000, 1000000, 9000, 1000},
	} {
		i := slices.IndexFunc(readings, func(r investments.Reading) bool { return r.Answer == c.Answer })
		if i < 0 {
			t.Errorf("%+v is not offered", c.Answer)
			continue
		}
		in := func(minor int64) money.Money { return money.New(minor, c.Currency) }
		if r := readings[i]; r.Likely != c.likely || *r.Cost != in(c.cost) || *r.Value != in(c.value) || *r.Received != in(c.received) || *r.Gain != in(c.gain) {
			t.Errorf("%+v leads to cost %v, value %v, received %v, gain %v; likely %v", c.Answer, r.Cost, r.Value, r.Received, r.Gain, r.Likely)
		}
	}
	if got.Total.Amount != usd(1500000) || got.Opening.Gain.Amount != usd(50000) || got.Opening.Prices != 1 || len(got.Fees.Rows) != 0 {
		t.Errorf("total %v, %+v", got.Total, got.Opening)
	}
	euros := got.Accounts[0]
	if row := euros.Rows[0]; !row.Unclear || row.Price != nil || row.Value != nil || row.Cost != nil || row.Gain != nil || *euros.Cash != eur(500000) {
		t.Errorf("%+v", euros)
	}
	if sold := got.Sales[0]; sold.Unknown != 1 || !sold.Rows[0].Unclear || sold.Rows[0].Gain != nil || !sold.Rows[0].Received.IsZero() {
		t.Errorf("%+v", sold)
	}
	if sale, err := api.Sale(t.Context(), "us"); err != nil || !sale.Unclear || sale.Parts != (investments.Parts{}) {
		t.Errorf("%+v, %v", sale, err)
	}
	if h := open(t, api, "u"); !h.Unclear || h.UndatedCost != nil || h.Each != nil {
		t.Errorf("%+v", h)
	}
	for name, try := range map[string]func() error{
		"form": func() error { _, err := api.Form(t.Context(), "u"); return err },
		"edit": func() error { _, err := api.Edit(t.Context(), investments.Edit{HoldingID: "u"}); return err },
		"buy":  func() error { _, err := api.Buy(t.Context(), investments.Purchase{HoldingID: "u"}); return err },
		"sell": func() error { _, err := api.PreviewSell(t.Context(), investments.Order{HoldingID: "u"}); return err },
		"import": func() error {
			_, err := api.PreviewImport(t.Context(), investments.Import{ID: "i", AccountID: "euros", Day: today, Table: "ticker,shares\nTu,3"})
			return err
		},
	} {
		if got := problems(t, try()); !slices.Equal(got, []string{"currency unclear"}) {
			t.Errorf("%s: %v", name, got)
		}
	}
	_, err := api.SetCurrency(t.Context(), "euros", investments.Answer{Currency: "ABC"})
	refuses(t, err, "currency unknownCurrency")
	_, err = api.SetCurrency(t.Context(), "euros", investments.Answer{Currency: "JPY"})
	refuses(t, err, "then then")
	_, err = api.SetCurrency(t.Context(), "euros", investments.Answer{Currency: "JPY", Then: "?"})
	refuses(t, err, "currency unknownCurrency")
	if _, err := api.SetCurrency(t.Context(), "gone", investments.Answer{Currency: "EUR"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}

	before := f.Store.Dump()
	receipt, err := api.SetCurrency(t.Context(), "euros", investments.Answer{Currency: "eur"})
	done(t, receipt, err)
	if got := page(t, api, investments.View{}); got.Unclear != nil || got.Opening.Gain.Amount != usd(50000+20000) || *got.Accounts[0].Cash != eur(400000) || got.Sales[0].Gain.Amount != usd(200) {
		t.Errorf("%+v", got)
	}
	if again, err := api.SetCurrency(t.Context(), "euros", investments.Answer{Currency: "USD"}); err != nil || again.Changed() {
		t.Errorf("an answer was given already: %v", err)
	}
	undo(t, f, receipt, before)

	receipt, err = api.SetCurrency(t.Context(), "euros", investments.Answer{Currency: "JPY", Then: "USD"})
	done(t, receipt, err)
	if h := open(t, api, "u"); *h.Cost != money.New(900, "JPY") || *h.Value != money.New(1000, "JPY") {
		t.Errorf("in yen: %+v", h.Row)
	}
	undo(t, f, receipt, before)

	// The other answer: dollars in an account in euros. A euro is two dollars, so $1,000 are EUR 500.
	receipt, err = api.SetCurrency(t.Context(), "euros", investments.Answer{Currency: "USD"})
	done(t, receipt, err)
	got = page(t, api, investments.View{})
	if row := got.Accounts[0].Rows[0]; *row.Value != usd(100000) || *got.Accounts[0].Cash != eur(450000) || got.Opening.Gain.Amount != usd(60000) {
		t.Errorf("%+v, cash %v", row, got.Accounts[0].Cash)
	}
	if part := got.Mix.By[0].Parts[0]; part.Value.Amount != usd(150000+100000) {
		t.Errorf("%+v", part)
	}
	// A dividend goes to the account, so it is in the currency of that, and a rate would mix the two.
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "div", Name: "Dividends", Kind: domain.KindIncome})
	works(t)(api.RecordIncome(t.Context(), investments.Income{ID: "d", HoldingID: "u", Day: today, Amount: eur(300), CategoryID: "div"}))
	if paid := open(t, api, "u").Paid; paid.Year != eur(300) || paid.Tenths != nil {
		t.Errorf("%+v", paid)
	}
	preview, err := api.PreviewImport(t.Context(), investments.Import{ID: "i", AccountID: "euros", Day: today, Table: "ticker,shares\nTu,3"})
	if err != nil || len(preview.LeftOut) != 1 || preview.LeftOut[0].Reason != investments.OtherCurrency || preview.LeftOut[0].Text != "USD" || preview.Missing != nil {
		t.Errorf("%+v, %v", preview, err)
	}
}

// The household may change its currency. What was clear stays what it was once it was saved here.
func TestAnotherHouseholdCurrency(t *testing.T) {
	f, api := traded(t)
	bought := investments.Purchase{ID: "n", HoldingID: "h", Day: today, Shares: one, Paid: usd(100)}
	receipt, err := api.Buy(t.Context(), bought)
	done(t, receipt, err)
	kerneltest.Seed(t, f, kernel.Holdings, holding("never", "broker", 1, 100, 200))
	setBase(t, f, "EUR", map[string]float64{"USD": 0.5})
	got := page(t, api, investments.View{})
	if len(got.Unclear) != 1 || !slices.Equal(got.Unclear[0].HoldingIDs, []string{"never"}) || got.Unclear[0].Entered != "EUR" {
		t.Errorf("%+v", got.Unclear)
	}
	if h := open(t, api, "h"); h.Unclear || *h.Cost != usd(100100) {
		t.Errorf("%+v", h.Row)
	}

	// The tables of exchange rates remember that the household began in dollars, when that one was entered.
	// Then nobody has to be asked, and one in the account in euros is still a question.
	kerneltest.Seed(t, f, kernel.Holdings, holding("u", "euros", 1, 100, 200))
	works(t)(f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR", FXRates: currency.Quotes(map[string]float64{"USD": 0.5}),
			PastRates: []currency.Past{{Until: on(2026, 3, 1), Base: "USD"}, {Until: on(2026, 3, 2), Base: "JPY"}}})
	}}))
	if h := open(t, api, "never"); h.Unclear || *h.Cost != usd(100) {
		t.Errorf("%+v", h.Row)
	}
	// Another one was entered while the household counted in yen: that is asked once the first is answered.
	kerneltest.Seed(t, f, kernel.Holdings, func() domain.Holding { h := holding("yen", "euros", 1, 100, 200); h.Entered = "JPY"; return h }())
	for _, want := range []investments.Unclear{
		{AccountID: "euros", Account: "The euros", HoldingIDs: []string{"yen"}, Entered: "JPY", Currency: "EUR"},
		{AccountID: "euros", Account: "The euros", HoldingIDs: []string{"u"}, Entered: "USD", Currency: "EUR"},
	} {
		got := page(t, api, investments.View{}).Unclear
		if len(got) != 1 {
			t.Fatalf("it asks about %+v", got)
		}
		if got[0].Readings = nil; !reflect.DeepEqual(got[0], want) {
			t.Fatalf("it asks about %+v, want %+v", got, want)
		}
		works(t)(api.SetCurrency(t.Context(), "euros", investments.Answer{Currency: want.Entered}))
	}
	if got := page(t, api, investments.View{}).Unclear; got != nil {
		t.Errorf("it asks again: %+v", got)
	}
}

func TestImport(t *testing.T) {
	f, api := traded(t)
	keep := holding("keep", "broker", 3, 900, 400)
	keep.Ticker, keep.AssetClass, keep.PriceAsOf = "KEEP", "stocks", on(2026, 3, 17)
	gone := holding("gone", "broker", 1, 100, 100)
	kerneltest.Seed(t, f, kernel.Holdings, keep, gone)
	file := investments.Import{ID: "i", AccountID: "broker", Day: on(2026, 3, 17), Table: "Symbol,Description,Quantity,Price,Cost Basis Total,Type,Currency\n" +
		"th,Fund h,8,151.25,900.00,Equity,USD\n" + // two fewer than on record
		"KEEP,Fund keep,2,4.00,6.00,Equity,USD\nKEEP,Fund keep,1,4.00,3.00,Equity,USD\n" + // one line for each purchase
		"NEW,New one,1.5,10,,ETF,USD\nCHF,Swiss,1,10,,ETF,CHF\nTotal,,12.5,,,,\n"}
	got, err := api.PreviewImport(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	if got.Unsure || len(got.New) != 1 || len(got.Changed) != 1 || len(got.Same) != 1 || len(got.Missing) != 1 || len(got.LeftOut) != 2 {
		t.Fatalf("%+v", got)
	}
	added := got.New[0]
	if added.Name != "New one" || added.HoldingID != "" || added.Before != nil || added.After.Shares != one+one/2 || added.After.Cost != nil || *added.After.Price != *price(10*one, "USD") {
		t.Errorf("%+v", added)
	}
	changed := got.Changed[0]
	if changed.HoldingID != "h" || changed.Fewer != 2*one || *changed.After.Cost != usd(90000) || *changed.Before.Cost != usd(100000) {
		t.Errorf("%+v", changed)
	}
	if same := got.Same[0]; !slices.Equal(same.Lines, []int{3, 4}) || same.Line != 3 || same.After.Shares != 3*one {
		t.Errorf("%+v", same)
	}
	if got.LeftOut[0].Reason != investments.OtherCurrency || got.LeftOut[1].Reason != investments.SumLine || got.Missing[0].HoldingID != "gone" || got.Count != 2 {
		t.Errorf("%+v, %+v, %d", got.LeftOut, got.Missing, got.Count)
	}
	if len(got.Columns) != 7 || got.Columns[4].Use != investments.CostColumn || got.Columns[4].Title != "Cost Basis Total" || got.Columns[4].Sample != "900.00" {
		t.Errorf("%+v", got.Columns)
	}
	if _, err := api.Import(t.Context(), file); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("nobody agreed to it: %v", err)
	}
	file.GoneIDs = []string{"gone", "gone"}
	if got, err = api.PreviewImport(t.Context(), file); err != nil || got.Count != 3 {
		t.Fatalf("%d, %v", got.Count, err)
	}
	file.Stamp = got.Stamp
	before := f.Store.Dump()
	receipt, err := api.Import(t.Context(), file)
	done(t, receipt, err)
	if again, err := api.Import(t.Context(), file); err != nil || again.Changed() {
		t.Errorf("imported twice: %v", err)
	}
	if h := open(t, api, "i-3"); h.Name != "New one" || h.Details.Class != investments.Unsorted || !h.Priced.Equal(file.Day) || h.Account != "The broker" {
		t.Errorf("%+v", h)
	}
	if _, err := api.Holding(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
	undo(t, f, receipt, before)
	// Meanwhile somebody changed a holding.
	h := open(t, api, "h")
	works(t)(api.RemovePurchase(t.Context(), "h", h.Purchases[0].ID))
	if _, err := api.Import(t.Context(), file); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("%v", err)
	}
}

// A list only changes what it says, and all of that is in the preview: also the kind of a holding. "Cash" in the
// column "Type" of Fidelity is the part of the account and no kind.
func TestImportShowsWhatChanges(t *testing.T) {
	const head = "Symbol,Description,Quantity,Last Price,Cost Basis Total,"
	for name, tc := range map[string]struct {
		table  string
		class  investments.Class
		change bool
	}{
		"the part of the account": {head + "Type\nKEEP,Fund keep,3,4.00,9.00,Cash\n", investments.Stocks, false},
		"another kind":            {head + "Asset Class,Sector,Region\nKEEP,Fund keep,3,4.00,9.00,Bonds,Energy,Europe\n", investments.Bonds, true},
		"another name":            {head + "Type\nKEEP,Fund of the broker,3,4.00,9.00,Margin\n", investments.Stocks, true},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := traded(t)
			keep := holding("keep", "broker", 3, 900, 400)
			keep.Ticker, keep.AssetClass, keep.PriceAsOf = "KEEP", "stocks", on(2026, 3, 17)
			kerneltest.Seed(t, f, kernel.Holdings, keep)
			file := investments.Import{ID: "i", AccountID: "broker", Day: on(2026, 3, 17), Table: tc.table}
			got, err := api.PreviewImport(t.Context(), file)
			if err != nil || got.Unsure || len(got.Changed) != map[bool]int{true: 1}[tc.change] || len(got.Changed)+len(got.Same) != 1 {
				t.Fatalf("%+v, %v", got, err)
			}
			before, file := f.Store.Dump(), investments.Import{ID: "i", AccountID: "broker", Day: file.Day, Table: tc.table, Stamp: got.Stamp}
			receipt, err := api.Import(t.Context(), file)
			if err != nil {
				t.Fatal(err)
			}
			h := open(t, api, "keep")
			if h.Details.Class != tc.class {
				t.Errorf("it is in %q, want %q", h.Details.Class, tc.class)
			}
			if !tc.change {
				if receipt.Changed() {
					t.Error("it changed something")
				}
				return
			}
			was, is := *got.Changed[0].Before, *got.Changed[0].After
			if was.Class != investments.Stocks || is.Class != h.Details.Class || is.Name != h.Name || is.Industry != h.Details.Industry || is.Region != h.Details.Region || reflect.DeepEqual(was, is) {
				t.Errorf("the preview says %+v becomes %+v, and it is %+v", was, is, h.Details)
			}
			undo(t, f, receipt, before)
		})
	}
}

func TestImportAsks(t *testing.T) {
	_, api := traded(t)
	file := investments.Import{ID: "i", AccountID: "broker", Day: today, Table: "Symbol,Shares,Cost\nABC,2,10\n"}
	got, err := api.PreviewImport(t.Context(), file)
	if err != nil || !got.Unsure || !got.Columns[2].Unsure || got.New != nil {
		t.Fatalf("a cost of one share or of all: %+v, %v", got, err)
	}
	file.Stamp = got.Stamp
	_, err = api.Import(t.Context(), file)
	refuses(t, err, "columns columns")
	file.Columns = map[int]investments.ColumnUse{2: investments.CostShareColumn}
	if got, err = api.PreviewImport(t.Context(), file); err != nil || *got.New[0].After.Cost != usd(2000) {
		t.Errorf("%+v, %v", got, err)
	}
	file.LeaveOut = []int{2}
	if got, err = api.PreviewImport(t.Context(), file); err != nil || got.New != nil || got.LeftOut[0].Reason != investments.ByChoice {
		t.Errorf("%+v, %v", got, err)
	}
	for _, c := range []struct {
		change func(*investments.Import)
		want   []string
	}{
		{func(i *investments.Import) { i.AccountID = "" }, []string{"account missing"}},
		{func(i *investments.Import) { i.Day, i.Columns = on(2026, 3, 19), map[int]investments.ColumnUse{0: "x"} }, []string{"day future", "columns range"}},
		{func(i *investments.Import) { i.Table = " \n" }, []string{"table table"}},
	} {
		wrong := file
		c.change(&wrong)
		_, err := api.PreviewImport(t.Context(), wrong)
		refuses(t, err, c.want...)
	}
	file.AccountID = "gone"
	if _, err := api.PreviewImport(t.Context(), file); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
	file.AccountID, file.GoneIDs = "broker", []string{"h"}
	file.Table, file.LeaveOut = "Symbol,Shares\nTh,2", nil
	file.Columns = nil
	if _, err := api.PreviewImport(t.Context(), file); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a holding of the file cannot be gone: %v", err)
	}
}

// Records that cannot be read are an error everywhere, and never an empty page.
func TestUnreadable(t *testing.T) {
	for _, table := range []string{"settings", "accounts", "transactions", "holdings", "realizedsales", "members", "accountgroups"} {
		f, api := traded(t)
		f.Unreadable("a damaged record")
		id := "bad"
		if table == "settings" {
			id = "app"
		}
		f.Store.Write(t, table, id, 5)
		if _, err := api.Page(t.Context(), investments.View{}); err == nil {
			t.Errorf("%s: no error", table)
		}
	}
	f, api := traded(t)
	kerneltest.Seed(t, f, kernel.Holdings, holding("huge", "broker", 1e300, 1, 1))
	prices, err := api.Prices(t.Context())
	if err != nil || slices.ContainsFunc(prices.Rows, func(q investments.Quote) bool { return slices.Contains(q.HoldingIDs, "huge") }) {
		t.Errorf("a number that does not fit has a price: %+v, %v", prices.Rows, err)
	}
}

// The three shares of a sale would be six after a split, and only three would come back.
func TestASaleBeforeASplitIsNotTakenBack(t *testing.T) {
	f, api := traded(t)
	kerneltest.Seed(t, f, kernel.Holdings, domain.Holding{ID: "s", AccountID: "broker", Name: "Chips", Ticker: "CHIP", Shares: 5, CostBasisMinor: 180_00, AssetClass: "stocks", SecurityType: domain.SecurityStock,
		HoldingDetails: domain.HoldingDetails{Currency: "USD"}, Lots: []domain.Lot{{ID: "a", Date: on(2024, 1, 2), Shares: 3, CostBasisMinor: 90_00}, {ID: "b", Date: on(2026, 1, 2), Shares: 2, CostBasisMinor: 90_00}}})
	receipt, err := api.Sell(t.Context(), investments.Order{ID: "x", HoldingID: "s", Day: today, Shares: 3 * one, Received: usd(240_00), Stamp: open(t, api, "s").Stamp})
	done(t, receipt, err)
	file := investments.Import{ID: "i", AccountID: "broker", Day: today, Table: "Symbol,Description,Quantity,Price,Cost Basis Total\nCHIP,Chips,4,30.00,90.00\n"}
	seen, err := api.PreviewImport(t.Context(), file)
	if err != nil || len(seen.Changed) != 1 || !seen.Changed[0].Split {
		t.Fatalf("no split: %+v, %v", seen, err)
	}
	file.Stamp = seen.Stamp
	before := f.Store.Dump()
	receipt, err = api.Import(t.Context(), file)
	done(t, receipt, err)
	_, err = api.TakeBack(t.Context(), "x")
	refuses(t, err, "sale keeps")
	undo(t, f, receipt, before)
	form, err := api.Form(t.Context(), "s")
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Shares = 4 * one
	receipt, err = api.Edit(t.Context(), *form.Edit)
	done(t, receipt, err)
	_, err = api.TakeBack(t.Context(), "x")
	refuses(t, err, "sale keeps")
	undo(t, f, receipt, before)
	receipt, err = api.TakeBack(t.Context(), "x")
	done(t, receipt, err)
	if h := open(t, api, "s"); h.Shares != 5*one || *h.Cost != usd(180_00) {
		t.Errorf("without the split it comes back: %+v", h.Row)
	}
}

// Undoing the split on the page Activity, long after, also takes the note off the sale, which can be taken back again.
func TestAnUndoOfASplitFromActivityFreesTheSale(t *testing.T) {
	f, api := traded(t)
	kerneltest.Seed(t, f, kernel.Holdings, domain.Holding{ID: "s", AccountID: "broker", Name: "Chips", Ticker: "CHIP", Shares: 5, CostBasisMinor: 180_00, AssetClass: "stocks", SecurityType: domain.SecurityStock,
		HoldingDetails: domain.HoldingDetails{Currency: "USD"}, Lots: []domain.Lot{{ID: "a", Date: on(2024, 1, 2), Shares: 5, CostBasisMinor: 180_00}}})
	receipt, err := api.Sell(t.Context(), investments.Order{ID: "x", HoldingID: "s", Day: today, Shares: 3 * one, Received: usd(240_00), Stamp: open(t, api, "s").Stamp})
	done(t, receipt, err)
	form, err := api.Form(t.Context(), "s")
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Shares = 4 * one
	split, err := api.Edit(t.Context(), *form.Edit)
	done(t, split, err)
	if _, err := f.Reverse(t.Context(), split.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
		t.Fatal(err)
	}
	receipt, err = api.TakeBack(t.Context(), "x")
	done(t, receipt, err)
	if h := open(t, api, "s"); h.Shares != 5*one || *h.Cost != usd(180_00) {
		t.Errorf("the sale comes back as %+v", h.Row)
	}
}

// After a split of shares a broker's list has more shares at the same cost. Shares that were bought would have cost
// something, so every purchase keeps its day and its cost and gets its part. The page asks, and somebody can say no.
func TestImportAfterASplit(t *testing.T) {
	f, api := traded(t)
	kerneltest.Seed(t, f, kernel.Holdings, domain.Holding{ID: "s", AccountID: "broker", Name: "Chips", Ticker: "CHIP", Shares: 5, CostBasisMinor: 180_00, AssetClass: "stocks", SecurityType: domain.SecurityStock,
		HoldingDetails: domain.HoldingDetails{Currency: "USD"}, Lots: []domain.Lot{{ID: "a", Date: on(2024, 1, 2), Shares: 3, CostBasisMinor: 90_00}, {ID: "b", Date: on(2026, 1, 2), Shares: 2, CostBasisMinor: 90_00}}})
	list := func(shares, cost string) investments.Import {
		return investments.Import{ID: "i", AccountID: "broker", Day: today, Table: "Symbol,Description,Quantity,Price,Cost Basis Total\nCHIP,Chips," + shares + ",30.00," + cost + "\n"}
	}
	seen := func(file investments.Import) (investments.Import, investments.ImportRow) {
		t.Helper()
		got, err := api.PreviewImport(t.Context(), file)
		if err != nil || len(got.Changed) != 1 {
			t.Fatalf("%+v, %v", got, err)
		}
		file.Stamp = got.Stamp
		return file, got.Changed[0]
	}
	before := f.Store.Dump()

	file, row := seen(list("10", "180.00"))
	if !row.Split || row.Fewer != 0 || *row.After.Cost != usd(180_00) {
		t.Errorf("it does not ask: %+v", row)
	}
	receipt, err := api.Import(t.Context(), file)
	done(t, receipt, err)
	h := open(t, api, "s")
	if h.Shares != 10*one || h.Undated != 0 || *h.Cost != usd(180_00) || h.Purchases[1].Shares != 6*one || h.Purchases[0].Shares != 4*one || h.Purchases[0].Paid != usd(90_00) {
		t.Errorf("%+v, purchases %+v", h.Row, h.Purchases)
	}
	if got, err := api.PreviewImport(t.Context(), list("10", "180.00")); err != nil || got.Count != 0 {
		t.Errorf("the same list again: %+v, %v", got, err)
	}
	// Six of the old ones for $240: they cost $90 and had been held for long.
	sale, err := api.PreviewSell(t.Context(), investments.Order{ID: "x", HoldingID: "s", Day: today, Shares: 6 * one, Received: usd(240_00), Stamp: h.Stamp})
	if err != nil || *sale.Gain != usd(150_00) || sale.Parts.Long == nil || *sale.Parts.Long != usd(150_00) {
		t.Errorf("sold: %+v, %v", sale, err)
	}
	undo(t, f, receipt, before)

	// One for five, which has fewer shares and is no sale either.
	file, row = seen(list("1", "180.00"))
	if !row.Split || row.Fewer != 0 {
		t.Errorf("put together: %+v", row)
	}
	receipt, err = api.Import(t.Context(), file)
	done(t, receipt, err)
	if h := open(t, api, "s"); h.Shares != one || h.Undated != 0 || h.Purchases[1].Shares != 6*one/10 {
		t.Errorf("%+v", h)
	}
	undo(t, f, receipt, before)

	// Somebody says that it was none: the purchases stay, and the others have no day.
	no := list("10", "180.00")
	no.NotSplitIDs = []string{"s"}
	file, row = seen(no)
	if !row.Split {
		t.Errorf("the question is gone with the answer: %+v", row)
	}
	if err := func() error {
		wrong := file
		wrong.NotSplitIDs = nil
		_, err := api.Import(t.Context(), wrong)
		return err
	}(); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("another answer than the one that was shown: %v", err)
	}
	receipt, err = api.Import(t.Context(), file)
	done(t, receipt, err)
	if h := open(t, api, "s"); h.Undated != 5*one || h.Purchases[1].Shares != 3*one {
		t.Errorf("%+v", h)
	}
	undo(t, f, receipt, before)

	// More shares that cost more were bought, and that is not asked.
	if _, row = seen(list("10", "400.00")); row.Split {
		t.Errorf("bought: %+v", row)
	}

	// The form of the holding has the same rule, and says so.
	form, err := api.Form(t.Context(), "s")
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Shares = 10 * one
	receipt, err = api.Edit(t.Context(), *form.Edit)
	done(t, receipt, err)
	if h := open(t, api, "s"); h.Undated != 0 || h.Purchases[0].Shares != 4*one || len(receipt.Notices) != 1 || receipt.Notices[0].Code != investments.NoticeSplit {
		t.Errorf("%+v, it says %+v", h, receipt.Notices)
	}
}
