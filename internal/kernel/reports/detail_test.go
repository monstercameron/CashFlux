// SPDX-License-Identifier: MIT

package reports_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
)

func detail(t *testing.T, api reports.API, view reports.View, lineID string) reports.Detail {
	t.Helper()
	d := must[reports.Detail](t)(api.Line(t.Context(), view, lineID, 9))
	parts, points := int64(0), int64(0)
	for _, part := range d.Parts {
		if part.Kind != reports.NoRate {
			parts += part.Amount.Amount
		}
	}
	for _, point := range d.Points {
		points += point.Amount.Amount
	}
	if all := d.Line.Amount.Amount; parts != all && d.PartsBy != "" || points != all || d.Line.ID != lineID {
		t.Errorf("%s comes to %v, its parts to %d and its steps to %d", d.Line.ID, d.Line.Amount, parts, points)
	}
	return d
}

func TestEveryLineCanBeOpened(t *testing.T) {
	f, api := household(t)
	yen(t, f, on(3, 13))
	for _, by := range []reports.By{reports.ByCategory, reports.ByShop, reports.ByMember, reports.ByTag, reports.ByClass, "field:project", "field:work"} {
		view := march
		view.By = by
		p := page(t, api, view)
		for _, line := range slices.Concat(p.Went.Lines, p.Came.Lines) {
			if line.Kind == reports.NoRate {
				continue
			}
			d := detail(t, api, view, line.ID)
			if d.Line.Amount != line.Amount || d.Line.Name != line.Name || d.Line.Kind != line.Kind || *d.Line.Percent != *line.Percent {
				t.Errorf("by %q: %+v became %+v", by, line, d.Line)
			}
			sum := int64(0)
			for _, payment := range d.Payments {
				if !payment.NoRate {
					sum += payment.Counted.Amount
				}
			}
			if sum != line.Amount.Amount || d.Count != len(d.Payments) {
				t.Errorf("by %q: %d payments of %s come to %d", by, d.Count, line.ID, sum)
			}
		}
	}
}

func TestCategoryDetail(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b2", Name: "Some food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(1)},
		domain.Budget{ID: "b1", Name: "All food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(1)})
	d := detail(t, api, march, "food")
	if d.PartsBy != reports.Subcategories || text(d.Parts) != "Food 30.00 50% less 50.00\nSnacks 30.00 50% new 30.00\n" ||
		d.Parts[0].ID != "food/." || d.Parts[1].ID != "snacks" || d.BudgetID != "b1" || d.CategoryID != "food" || d.Count != 3 {
		t.Errorf("food: %+v\n%s", d, text(d.Parts))
	}
	first, lunch, mart := d.Payments[0], d.Payments[1], d.Payments[2]
	if first.TransactionID != "tonight" || first.Whole != nil || first.Returned != nil || first.Account != "checking" || !first.Day.Equal(on(3, 18)) {
		t.Errorf("tonight: %+v", first)
	}
	if lunch.Counted != usd(2000) || lunch.Whole == nil || *lunch.Whole != money.New(1000, "EUR") {
		t.Errorf("lunch: %+v", lunch)
	}
	if mart.Name != "Mega Mart" || mart.Counted != usd(3000) || *mart.Whole != usd(5000) {
		t.Errorf("mart: %+v", mart)
	}
	if d := detail(t, api, march, "snacks"); d.PartsBy != reports.Shops || text(d.Parts) != "Mega Mart 30.00 100% new 30.00\n" || d.BudgetID != "b1" || *d.Line.Percent != 3 {
		t.Errorf("snacks: %+v", d)
	}
	none := detail(t, api, march, reports.None)
	if none.Line.Kind != reports.NoValue || none.CategoryID != reports.None || *none.Payments[0].Returned != usd(4000) || *none.Payments[0].Whole != usd(10000) {
		t.Errorf("without a category: %+v", none)
	}
	in := detail(t, api, march, "in:salary")
	if !in.Income || in.CategoryID != "salary" || in.BudgetID != "" || in.Count != 1 {
		t.Errorf("salary: %+v", in)
	}
	if d := detail(t, api, march, "in:gigs"); d.Count != 0 || d.Payments != nil || d.Line.Name != "Gigs" || d.Line.Amount != usd(0) {
		t.Errorf("nothing came in: %+v", d)
	}
	if d := must[reports.Detail](t)(api.Line(t.Context(), march, "food", 1)); len(d.Payments) != 1 || d.Count != 3 {
		t.Errorf("one of three: %+v", d)
	}
}

func TestOtherDetails(t *testing.T) {
	_, api := household(t)
	if d := detail(t, api, march, reports.FeesID); d.Line.Amount != usd(500) || d.Count != 1 || d.PartsBy != reports.Categories || d.CategoryID != "" {
		t.Errorf("fees: %+v", d)
	}
	if d := detail(t, api, march, "shop:mega mart"); d.Shop != "Mega Mart" || d.Count != 2 {
		t.Errorf("a shop: %+v", d)
	}
	if d := detail(t, api, march, "shop:nobody"); d.Shop != "nobody" || d.Count != 0 {
		t.Errorf("a shop without payments: %+v", d)
	}
	if d := detail(t, api, march, "member:bo"); d.MemberID != "bo" || text(d.Parts) != "Home 500.00 96% more 50.00\nFood 20.00 4% new 20.00\n" {
		t.Errorf("a person: %+v", d)
	}
	if d := detail(t, api, march, "member:"); d.MemberID != reports.None || d.Line.Kind != reports.NoValue {
		t.Errorf("nobody: %+v", d)
	}
	if d := detail(t, api, march, "tag:trip"); d.Tag != "Trip" {
		t.Errorf("a tag: %+v", d)
	}
	if d := detail(t, api, march, "tags:several"); d.Tag != "" || d.Line.Kind != reports.SeveralTags || d.Count != 1 {
		t.Errorf("several tags: %+v", d)
	}
	for _, id := range []string{"nothing", "in:nothing", "member:nobody", "class:nothing", "field:nothing:x", "other:x", ""} {
		if _, err := api.Line(t.Context(), march, id, 1); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestCategoriesInACircle(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "x", Name: "X", Kind: domain.KindExpense, ParentID: "y"}, domain.Category{ID: "y", Name: "Y", Kind: domain.KindExpense, ParentID: "x"})
	kerneltest.Seed(t, f, kernel.Transactions, paid("odd", on(3, 3), -100, "x"))
	if d := must[reports.Detail](t)(api.Line(t.Context(), march, "home", 9)); d.Count != 1 {
		t.Errorf("home: %+v", d)
	}
}

func row(r reports.TableRow) string {
	name := r.Line.Name
	if r.Line.Kind != reports.Named {
		name = "<" + string(r.Line.Kind) + ">"
	}
	out := []string{name}
	for _, cell := range append(slices.Clone(r.Cells), r.Total) {
		out = append(out, money.FormatMinor(cell.Amount, 2))
	}
	return strings.Join(out, " ")
}

func TestTable(t *testing.T) {
	f, api := household(t)
	yen(t, f, on(2, 13))
	table := must[reports.Table](t)(api.Table(t.Context(), reports.View{Time: reports.Time{Kind: reports.Year}}))
	var rows []string
	for _, r := range table.Rows {
		rows = append(rows, row(r))
	}
	want := []string{
		"Home 0.00 900.00 1000.00 1900.00", "Food 0.00 100.00 60.00 160.00", "<none> 0.00 0.00 60.00 60.00",
		"Office 0.00 0.00 20.00 20.00", "Gifts 0.00 0.00 5.00 5.00", "<noRate> 0.00 7.00 0.00 7.00",
		"Salary 0.00 3000.00 3000.00 6000.00", "Gigs 10.00 0.00 0.00 10.00",
	}
	if !slices.Equal(rows, want) || table.Cut || len(table.Columns) != 3 || table.Columns[2].ID != "2026-03" || !table.Columns[2].Running {
		t.Errorf("%+v\n%s", table.Columns, strings.Join(rows, "\n"))
	}
	if table.Rows[5].Income || !table.Rows[6].Income || !table.In.Income {
		t.Errorf("which came in: %+v", table.Rows)
	}
	if in, out, kept := row(table.In), row(table.Out), row(table.Kept); in != " 10.00 3000.00 3000.00 6010.00" ||
		out != " 0.00 1000.00 1145.00 2145.00" || kept != " 10.00 2000.00 1855.00 3865.00" {
		t.Errorf("totals:%s,%s,%s", in, out, kept)
	}
	long := must[reports.Table](t)(api.Table(t.Context(), reports.View{Time: reports.Time{Kind: reports.Months, Months: 200}}))
	if !long.Cut || len(long.Columns) != 12 || long.Columns[11].ID != "2026" || long.In.Total != usd(601000) {
		t.Errorf("years: %+v", long.Columns)
	}
}

func TestFull(t *testing.T) {
	f, api := household(t)
	for i := range 30 {
		kerneltest.Seed(t, f, kernel.Transactions, paid("shop "+string(rune('a'+i)), on(3, 4), -100, "food"))
	}
	full := must[reports.Full](t)(api.Full(t.Context(), march))
	var ways []string
	for _, list := range full.Lists {
		ways = append(ways, string(list.Way.By))
	}
	if !slices.Equal(ways, []string{"shop", "member", "tag", "class", "field:project", "field:work"}) || len(full.Table.Rows) == 0 {
		t.Errorf("lists: %q", ways)
	}
	shops := full.Lists[0].List
	if len(shops.Lines) != 26 || shops.Lines[25].Kind != reports.Others || shops.Lines[25].ID != "" {
		t.Errorf("%d shops, the last %+v", len(shops.Lines), shops.Lines[len(shops.Lines)-1])
	}
	sum := int64(0)
	for _, line := range shops.Lines {
		sum += line.Amount.Amount
	}
	if sum != shops.Total.Amount.Amount {
		t.Errorf("the shops come to %d, not %v", sum, shops.Total)
	}
}

func file(t *testing.T, api reports.API, view reports.View, request reports.FileRequest) string {
	t.Helper()
	out := must[reports.File](t)(api.File(t.Context(), view, request))
	if out.MIME != "text/csv" || !strings.HasPrefix(out.Name, string(request.Kind)+"-2026-") || !strings.HasSuffix(out.Name, ".csv") {
		t.Errorf("file: %s, %s", out.Name, out.MIME)
	}
	table, marked := strings.CutPrefix(string(out.Data), csvsafe.Mark)
	if !marked {
		t.Errorf("%s does not say which letters it has", out.Name)
	}
	return table
}

func TestFiles(t *testing.T) {
	f, api := household(t)
	yen(t, f, on(3, 13))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "office", Name: "=Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"})
	const days = "2026-03-01/2026-03-18,2026-02-01/2026-02-18"
	words := map[string]string{"category": "Kategorie", "none": "Ohne", "noRate": "Ohne Kurs"}
	if got, want := file(t, api, march, reports.FileRequest{Kind: reports.CategoriesFile, Headings: words}),
		"Kategorie,amount,before,currency,days,daysBefore\nHome,1000.00,900.00,USD,"+days+"\nOhne,60.00,0.00,USD,"+days+"\nFood,60.00,80.00,USD,"+days+
			"\n'=Office,20.00,0.00,USD,"+days+"\nGifts,5.00,0.00,USD,"+days+"\nOhne Kurs,700,0,JPY,"+days+"\n"; got != want {
		t.Errorf("categories:\n%s\nwant\n%s", got, want)
	}
	if got, want := file(t, api, march, reports.FileRequest{Kind: reports.MonthsFile}),
		"month,in,out,kept,missing,monthBefore,inBefore,outBefore,keptBefore,missingBefore,currency,days,daysBefore\n"+
			"2026-03,3000.00,1145.00,1855.00,JPY,2026-02,3000.00,980.00,2020.00,,USD,"+days+"\n"; got != want {
		t.Errorf("months:\n%s", got)
	}
	if got := file(t, api, march, reports.FileRequest{Kind: reports.ShopsFile}); !strings.HasPrefix(got, "shop,amount,before,currency,days,daysBefore\nRent,1000.00,0.00,") || !strings.Contains(got, "\nFeb-rent,0.00,900.00,") || strings.Contains(got, "Feb-late") {
		t.Errorf("shops:\n%s", got)
	}
	if got := file(t, api, march, reports.FileRequest{Kind: reports.MembersFile}); !strings.HasPrefix(got, "member,amount,before,currency,days,daysBefore\nAnn,550.00,450.00,") {
		t.Errorf("members:\n%s", got)
	}
	if got := file(t, api, march, reports.FileRequest{Kind: reports.IncomeFile}); got != "category,amount,before,currency,days,daysBefore\nSalary,3000.00,3000.00,USD,"+days+"\n" {
		t.Errorf("income:\n%s", got)
	}
	const alone = "2026-03-01/2026-03-18"
	payments := file(t, api, march, reports.FileRequest{Kind: reports.PaymentsFile})
	for _, want := range []string{
		"day,shop,account,category,amount,paid,paidCurrency,currency,days\n",
		"\n2026-03-05,Mega Mart,checking,Snacks,30.00,30.00,USD,USD," + alone + "\n2026-03-05,Mega Mart,checking,'=Office,20.00,20.00,USD,USD,",
		"\n2026-03-10,Shoes,checking,none,60.00,60.00,USD,USD,",
		"\n2026-03-12,Lunch,euro,Food,20.00,10.00,EUR,USD,",
		"\n2026-03-13,Noodles-0313,yen,Food,,700,JPY,USD,",
		"\n2026-03-01,Pay,checking,Salary,-3000.00,-3000.00,USD,USD,",
	} {
		if !strings.Contains(payments, want) {
			t.Errorf("payments lack %q:\n%s", want, payments)
		}
	}
	if _, err := api.File(t.Context(), march, reports.FileRequest{Kind: "nothing"}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("no such file: %v", err)
	}
}

// The page and its files are compared with the same days.
func TestFilesSayWhatTheyAreComparedWith(t *testing.T) {
	f, api := household(t)
	months := func(view reports.View) string {
		return file(t, api, view, reports.FileRequest{Kind: reports.MonthsFile})
	}
	alone := march
	alone.Against = reports.Nothing
	const only = "2026-03-01/2026-03-18"
	if got := months(alone); got != "month,in,out,kept,currency,days\n2026-03,3000.00,1145.00,1855.00,USD,"+only+"\n" {
		t.Errorf("compared with nothing:\n%s", got)
	}
	if got := file(t, api, alone, reports.FileRequest{Kind: reports.IncomeFile}); got != "category,amount,currency,days\nSalary,3000.00,USD,"+only+"\n" {
		t.Errorf("income compared with nothing:\n%s", got)
	}
	// These fourteen days are in one month, and the fourteen before them in two.
	yen(t, f, on(2, 21))
	view := reports.View{Time: reports.Time{Kind: reports.Days, From: on(3, 5), To: on(3, 18)}, Against: reports.TimeBefore}
	const days = "2026-03-05/2026-03-18,2026-02-19/2026-03-04"
	if got, want := months(view), "month,in,out,kept,missing,monthBefore,inBefore,outBefore,keptBefore,missingBefore,currency,days,daysBefore\n"+
		"2026-03,0.00,145.00,-145.00,,2026-02,0.00,20.00,-20.00,JPY,USD,"+days+"\n"+
		",,,,,2026-03,3000.00,1000.00,2000.00,,USD,"+days+"\n"; got != want {
		t.Errorf("one month beside two:\n%s\nwant\n%s", got, want)
	}
	// Money without an exchange rate that was spent only before has a line of its own.
	if got := file(t, api, view, reports.FileRequest{Kind: reports.CategoriesFile}); !strings.HasSuffix(got, "\nnoRate,0,700,JPY,"+days+"\n") {
		t.Errorf("yen before:\n%s", got)
	}
	before := page(t, api, view).Before
	if got := before.From.Format(time.DateOnly) + "/" + before.To.Format(time.DateOnly); !strings.HasSuffix(days, ","+got) {
		t.Errorf("the page is compared with %s", got)
	}
}

func TestUnlinkedMoneyBackIsNotMarkedAsPartial(t *testing.T) {
	f, api := household(t)
	fullBack := paid("full-back", on(3, 17), 10000, "food")
	fullBack.MoneyBack = true
	splitBack := paid("split-back", on(3, 16), 5000, "")
	splitBack.MoneyBack = true
	splitBack.Splits = []domain.CategorySplit{
		{CategoryID: "food", Amount: usd(2000)},
		{CategoryID: "office", Amount: usd(3000)},
	}
	kerneltest.Seed(t, f, kernel.Transactions, fullBack, splitBack)

	d := detail(t, api, march, "food")
	byID := map[string]reports.Payment{}
	for _, p := range d.Payments {
		byID[p.TransactionID] = p
	}
	gotFull, ok := byID["full-back"]
	if !ok {
		t.Fatalf("full-back missing from food payments: %+v", d.Payments)
	}
	if gotFull.Counted != usd(-10000) || gotFull.Whole != nil || gotFull.Returned != nil {
		t.Errorf("full unlinked money-back: got %+v, want Counted=-$100 and Whole=nil", gotFull)
	}
	gotSplit, ok := byID["split-back"]
	if !ok {
		t.Fatalf("split-back missing from food payments: %+v", d.Payments)
	}
	if gotSplit.Counted != usd(-2000) || gotSplit.Whole == nil || *gotSplit.Whole != usd(5000) {
		t.Errorf("split unlinked money-back: got %+v, want Counted=-$20 and Whole=$50", gotSplit)
	}
}
