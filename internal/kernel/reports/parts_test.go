// SPDX-License-Identifier: MIT

package reports_test

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
)

// open opens a line, its parts and all of theirs. It checks for each that it is the one that was
// pressed, and that its parts, its steps and its payments add up to it. What has no exchange rate is in
// no sum: its payments come to the parts of kind NoRate. It returns how many it opened.
func open(t *testing.T, api reports.API, view reports.View, pressed reports.Line, deep int) int {
	t.Helper()
	d := must[reports.Detail](t)(api.Line(t.Context(), view, pressed.ID, 1000))
	if d.Line.ID != pressed.ID || d.Line.Amount != pressed.Amount || d.Line.Name != pressed.Name || d.Line.Kind != pressed.Kind || !reflect.DeepEqual(d.Line.Change, pressed.Change) {
		t.Errorf("%q: pressed %+v, opened %+v", pressed.ID, pressed, d.Line)
	}
	var parts, steps, payments int64
	for _, point := range d.Points {
		steps += point.Amount.Amount
	}
	unrated, unratedParts, codes := map[string]int64{}, map[string]int64{}, map[string]bool{}
	for _, payment := range d.Payments {
		if payment.NoRate {
			unrated[payment.Counted.Currency] += payment.Counted.Amount
			codes[payment.Counted.Currency] = true
			continue
		}
		payments += payment.Counted.Amount
	}
	if missing := slices.Sorted(maps.Keys(codes)); !slices.Equal(missing, d.Missing) {
		t.Errorf("%q misses %q, and its payments are in %q", pressed.ID, d.Missing, missing)
	}
	opened := 1
	for _, part := range d.Parts {
		if part.Kind == reports.NoRate {
			unratedParts[part.Amount.Currency] += part.Amount.Amount
			continue
		}
		parts += part.Amount.Amount
		if deep == 9 {
			t.Fatalf("%q has no end", part.ID)
		}
		opened += open(t, api, view, part, deep+1)
	}
	if d.PartsBy != "" && !maps.Equal(unrated, unratedParts) {
		t.Errorf("%q has payments without an exchange rate of %v, and parts of %v", pressed.ID, unrated, unratedParts)
	}
	if want := d.Line.Amount.Amount; steps != want || payments != want || d.PartsBy != "" && parts != want || d.Count != len(d.Payments) {
		t.Errorf("%q comes to %d, its parts to %d, its steps to %d and its %d payments to %d", pressed.ID, want, parts, steps, d.Count, payments)
	}
	return opened
}

func openAll(t *testing.T, api reports.API, view reports.View) int {
	t.Helper()
	opened := 0
	for _, by := range []reports.By{reports.ByCategory, reports.ByShop, reports.ByMember, reports.ByTag, reports.ByClass, "field:project", "field:work"} {
		view.By = by
		p := page(t, api, view)
		flows(t, p)
		lines := p.Went.Lines
		if by == reports.ByCategory {
			lines = append(slices.Clone(lines), p.Came.Lines...)
		}
		for _, line := range lines {
			if line.Kind != reports.NoRate {
				opened += open(t, api, view, line, 0)
			}
		}
	}
	return opened
}

func TestEveryPartIsWhatItSays(t *testing.T) {
	f, api := household(t)
	yen(t, f, on(3, 13))
	slash := paid("slash", on(3, 4), -700, "snacks", "ann")
	slash.Payee, slash.Tags = "7/11 100% %2f", []string{"a/b", "a/b"}
	kerneltest.Seed(t, f, kernel.Transactions, slash)
	if n := openAll(t, api, march); n < 60 {
		t.Errorf("only %d lines", n)
	}
	d := detail(t, api, march, "member:bo/food")
	if d.MemberID != "bo" || d.CategoryID != "food" || d.Shop != "" || d.BudgetID != "" || d.Line.Name != "Food" || d.Line.Amount != usd(2000) ||
		len(d.PartOf) != 1 || d.PartOf[0].ID != "member:bo" || d.PartOf[0].Name != "Bo" || d.Parts[0].ID != "member:bo/food/." {
		t.Errorf("what Bo spent on food: %+v", d)
	}
	d = detail(t, api, march, "member:ann/snacks/shop:mega mart")
	if d.MemberID != "ann" || d.CategoryID != "snacks" || d.Shop != "Mega Mart" || d.Parts != nil || d.PartsBy != "" || len(d.PartOf) != 2 || d.PartOf[1].ID != "member:ann/snacks" || d.PartOf[1].Name != "Snacks" {
		t.Errorf("snacks for Ann at the Mega Mart: %+v", d)
	}
	if d = detail(t, api, march, "food/shop:mega mart"); d.Line.Amount != usd(4000) || *d.Line.Percent != 3 || d.CategoryID != "food" || d.Shop != "Mega Mart" {
		t.Errorf("food at the Mega Mart: %+v", d) // 40 of 1,152
	}
	if d = detail(t, api, march, "in:salary/shop:pay"); !d.Income || d.Line.Amount != usd(300000) || *d.Line.Percent != 100 {
		t.Errorf("salary: %+v", d)
	}
	if d = detail(t, api, march, "member:ann/none"); d.CategoryID != reports.None || d.Line.Kind != reports.NoValue || d.Line.Amount != usd(0) {
		t.Errorf("nothing of hers lacks a category: %+v", d)
	}
	for _, id := range []string{
		"food/snacks", "none/.", "./food", "/", "food/", "food/./.", "food/shop:x/shop:y", "food/shop:x/.", "shop:x/shop:y", "member:ann/.", "member:ann/shop:x",
		"member:ann/tag:trip", "member:ann/in:salary", "member:nobody/food", "food/nothing", "in:salary/food", "member:ann/food/snacks",
	} {
		if _, err := api.Line(t.Context(), march, id, 1); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

// flows checks what holds for the way of the money on every page.
func flows(t *testing.T, p reports.Page) {
	t.Helper()
	if p.Flow == nil {
		if p.In.Amount.IsPositive() && !p.Out.Amount.IsNegative() || p.Out.Amount.IsPositive() && !p.In.Amount.IsNegative() {
			t.Errorf("no flow for %v and %v", p.In, p.Out)
		}
		return
	}
	if p.Flow.Through.Amount != max(p.In.Amount.Amount, p.Out.Amount.Amount) {
		t.Errorf("%v goes through, of %v and %v", p.Flow.Through, p.In, p.Out)
	}
	for _, lines := range [][]reports.Line{p.Flow.From, p.Flow.To, p.Flow.Few} {
		sum, percent := int64(0), 0
		for _, line := range lines {
			sum, percent = sum+line.Amount.Amount, percent+*line.Percent
			if !line.Amount.IsPositive() || (line.Change == nil) != (p.Before == nil) {
				t.Errorf("a line of the flow: %+v", line)
			}
		}
		if sum != p.Flow.Through.Amount || percent != 100 {
			t.Errorf("%s of %v, %d%%", text(lines), p.Flow.Through, percent)
		}
	}
}

func TestFlow(t *testing.T) {
	f, api := household(t)
	p := page(t, api, march)
	flows(t, p)
	// In February by the 18th 2,020 was kept: 3,000 less 980.
	if got, want := text(p.Flow.From)+text(p.Flow.To), "Salary 3000.00 100% same 0.00\n"+
		"Home 1000.00 33% more 100.00\n<none> 60.00 2% new 60.00\nFood 60.00 2% less 20.00\nOffice 20.00 1% new 20.00\nGifts 5.00 0% new 5.00\n<kept> 1855.00 62% less 165.00\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	if text(p.Flow.Few) != text(p.Flow.To) {
		t.Errorf("five categories fit: %s", text(p.Flow.Few))
	}
	for i := range 12 {
		id := "c" + strconv.Itoa(i)
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Transactions, paid(id, on(3, 3), -int64(100000+i*10000), id), paid(id+"-before", on(2, 3), -5000, id))
	}
	p = page(t, api, march)
	flows(t, p)
	// The ten largest of 1,000 to 2,110 leave c0, c1 and what was there before: home, food and the small ones.
	if got := p.Flow.To[len(p.Flow.To)-1]; len(p.Flow.To) != 11 || got.Kind != reports.Others || got.Amount != usd(100000+110000+114500) || *got.Change != (reports.Change{Way: reports.More, By: usd(324500 - 98000 - 10000)}) {
		t.Errorf("%s%+v", text(p.Flow.To), got)
	}
	// The five largest are the first five of To; the others take in c2 to c6 too, 120,000 to 160,000 each, and what they were before.
	others, few := p.Flow.To[10], p.Flow.Few
	if len(few) != 6 || few[5].Kind != reports.Others || few[5].Amount != usd(others.Amount.Amount+700000) ||
		*few[5].Change != (reports.Change{Way: reports.More, By: usd(others.Change.By.Amount + 700000 - 25000)}) {
		t.Fatalf("%s%+v", text(few), few[len(few)-1])
	}
	for i, line := range few[:5] {
		if to := p.Flow.To[i]; line.ID != to.ID || line.Amount != to.Amount || line.Kind != reports.Named {
			t.Errorf("%+v is not %+v", line, to)
		}
	}
	if got := p.Flow.From[len(p.Flow.From)-1]; got.Kind != reports.FromSavings || got.Amount != usd(p.Out.Amount.Amount-300000) || got.Change.Way != reports.Fresh || got.ID != "" {
		t.Errorf("%+v", got)
	}
	alone := march
	alone.Against = reports.Nothing
	flows(t, page(t, api, alone))
}

func TestFlowOfOneSide(t *testing.T) {
	f, api := empty(t, "USD")
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "USD", "", domain.TypeChecking))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "deposit", Name: "Deposit", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions, paid("early", on(1, 1), -100, "food"))
	if p := page(t, api, march); p.Flow != nil {
		t.Errorf("nothing happened: %+v", p.Flow)
	}
	groceries := paid("groceries", on(3, 2), -900, "", "ann")
	groceries.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-1000)}, {CategoryID: "deposit", Amount: usd(100)}}
	kerneltest.Seed(t, f, kernel.Transactions, groceries)
	p := page(t, api, march)
	flows(t, p)
	if text(p.Flow.From) != "<savings> 9.00 100% new 9.00\n" || text(p.Flow.To) != "<others> 9.00 100% new 9.00\n" {
		t.Errorf("%s%s", text(p.Flow.From), text(p.Flow.To))
	}
}

// A category with more money back than spending stands before one that came to nothing in this period.
func TestFlowTakesMoneyBackInBesideAnEmptyCategory(t *testing.T) {
	f, api := empty(t, "USD")
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "USD", "", domain.TypeChecking))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "deposit", Name: "Deposit", Kind: domain.KindExpense}, domain.Category{ID: "past", Name: "Past", Kind: domain.KindExpense})
	groceries := paid("groceries", on(3, 2), -900, "", "ann")
	groceries.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-1000)}, {CategoryID: "deposit", Amount: usd(100)}}
	kerneltest.Seed(t, f, kernel.Transactions, paid("early", on(1, 1), -100, "food"), paid("before", on(2, 2), -300, "past"), groceries)
	p := page(t, api, march)
	flows(t, p)
	if got := text(p.Flow.To); got != "<others> 9.00 100% more 6.00\n" {
		t.Error(got)
	}
}

// Four quarters come to their year, in every category too, whatever was moved, divided or returned in
// between. What was returned in another quarter counts in both where the purchase does.
func TestQuartersAddUpToTheYear(t *testing.T) {
	seed := uint64(2025)
	random := func(n int64) int64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int64(seed>>33) % n
	}
	some := func(from ...string) string { return from[random(int64(len(from)))] }
	for range 12 {
		f, api := household(t)
		for i := range 40 {
			id, date := "r"+strconv.Itoa(i), time.Date(2025, 1, 1+int(random(365)), 0, 0, 0, 0, time.UTC)
			txn := paid(id, date, -100-random(30000), some("food", "snacks", "home", "gone", ""))
			switch random(5) {
			case 0:
				txn.Amount, txn.CategoryID = usd(1+random(90000)), some("salary", "gigs", "")
			case 1:
				part := random(100)
				txn.CategoryID = ""
				txn.Splits = []domain.CategorySplit{{CategoryID: "office", Amount: usd(-part)}, {CategoryID: "food", Amount: usd(txn.Amount.Amount + part)}}
			case 2:
				kerneltest.Seed(t, f, kernel.Transactions, paid(id+"-back", date.AddDate(0, 0, int(random(100))), 1+random(100), ""))
				kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: id, Kind: domain.TxnLinkRefundPair, TxnIDs: []string{id, id + "-back"}})
			case 3:
				kerneltest.Seed(t, f, kernel.Transactions, transfer(id+"-move", date, 1+random(9000))...)
			}
			kerneltest.Seed(t, f, kernel.Transactions, txn)
		}
		figures := func(times ...reports.Time) map[string]int64 {
			sums := map[string]int64{}
			for _, span := range times {
				p := page(t, api, reports.View{Time: span})
				sums["in"] += p.In.Amount.Amount
				sums["out"] += p.Out.Amount.Amount
				sums["kept"] += p.Kept.Amount
				for _, line := range slices.Concat(p.Went.Lines, p.Came.Lines) {
					sums["line "+line.ID] += line.Amount.Amount
				}
			}
			maps.DeleteFunc(sums, func(_ string, sum int64) bool { return sum == 0 })
			return sums
		}
		var quarters []reports.Time
		for month := time.January; month <= time.December; month += 3 {
			first := time.Date(2025, month, 1, 0, 0, 0, 0, time.UTC)
			quarters = append(quarters, reports.Time{Kind: reports.Days, From: first, To: first.AddDate(0, 3, -1)})
		}
		year := figures(reports.Time{Kind: reports.Year, From: quarters[0].From})
		if got := figures(quarters...); !maps.Equal(got, year) || year["out"] == 0 {
			t.Fatalf("the quarters come to %v, the year to %v", got, year)
		}
	}
}

// FuzzEveryPart builds random households and opens everything there is to open.
func FuzzEveryPart(f *testing.F) {
	for seed := range uint64(12) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		random := func(n uint64) int64 {
			seed = seed*6364136223846793005 + 1442695040888963407
			return int64((seed >> 33) % n)
		}
		pick := func(from ...string) string { return from[random(uint64(len(from)))] }
		fixture, api := household(t)
		kerneltest.Seed(t, fixture, kernel.Categories, domain.Category{ID: "sweets", Name: "Sweets", Kind: domain.KindExpense, ParentID: "snacks"})
		categories := []string{"food", "snacks", "sweets", "home", "office", "", "gone"}
		for i := range 25 {
			txn := paid("r"+strconv.Itoa(i), on(3, 1+int(random(18))), random(40001)-30000, pick(categories...), [][]string{nil, {"ann"}, {"ann", "bo"}}[random(3)]...)
			txn.Payee, txn.Tags = pick("Corner Cafe", "corner cafe", "A/B", "", "100%"), [][]string{nil, {"x/y"}, {"x/y", "z"}}[random(3)]
			if random(5) == 0 {
				txn.AccountID, txn.Amount = "yen", money.New(-1-random(900), "JPY")
			} else if random(3) == 0 {
				part := random(20001) - 10000
				txn.CategoryID = ""
				txn.Splits = []domain.CategorySplit{{CategoryID: pick(categories...), Amount: usd(part)}, {CategoryID: pick(categories...), Amount: usd(txn.Amount.Amount - part)}}
			}
			kerneltest.Seed(t, fixture, kernel.Transactions, txn)
		}
		openAll(t, api, march)
	})
}
