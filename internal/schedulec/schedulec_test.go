// SPDX-License-Identifier: MIT

package schedulec

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

var rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"USD": 1, "EUR": 1.1})}

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

func year2026() (time.Time, time.Time) {
	return d(2026, time.January, 1), d(2027, time.January, 1)
}

func cat(id string, deductible bool, line string) domain.Category {
	return domain.Category{ID: id, Name: id, Deductible: deductible, TaxLine: domain.TaxLine(line)}
}

func spend(catID string, when time.Time, minor int64) domain.Transaction {
	return domain.Transaction{CategoryID: catID, Date: when, Amount: money.New(-minor, "USD")}
}

func group(t *testing.T, txns []domain.Transaction, cats []domain.Category, from, to time.Time) Summary {
	t.Helper()
	return grouped(t, Input{Transactions: txns, Categories: cats, From: from, To: to, Rates: rates})
}

func grouped(t *testing.T, in Input) Summary {
	t.Helper()
	s, err := Group(in)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGroupTotalsByTaxLine(t *testing.T) {
	cats := []domain.Category{cat("office", true, "18"), cat("supplies", true, "22")}
	txns := []domain.Transaction{
		spend("office", d(2026, time.March, 1), 10_000),
		spend("office", d(2026, time.April, 1), 5_000),
		spend("supplies", d(2026, time.May, 1), 2_500),
	}
	from, to := year2026()
	s := group(t, txns, cats, from, to)
	if len(s.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(s.Rows))
	}
	if s.Total != 17_500 {
		t.Errorf("total = %d, want 17500", s.Total)
	}
	if s.Rows[0].Line.Code != "18" || s.Rows[0].AmountMinor != 15_000 {
		t.Errorf("first row = %+v, want line 18 at 15000", s.Rows[0])
	}
}

func TestRowsComeOutInFormOrderNotBySize(t *testing.T) {
	// The report is transcribed onto a document that runs in form order; sorting
	// by amount would make the reader hunt for each line.
	cats := []domain.Category{cat("meals", true, "24b"), cat("ads", true, "8")}
	txns := []domain.Transaction{
		spend("meals", d(2026, time.March, 1), 90_000),
		spend("ads", d(2026, time.March, 1), 1_000),
	}
	from, to := year2026()
	s := group(t, txns, cats, from, to)
	if s.Rows[0].Line.Code != "8" {
		t.Errorf("first row = %s, want line 8 despite being the smaller amount", s.Rows[0].Line.Code)
	}
}

func TestUnassignedIsSurfacedNotSweptIntoOtherExpenses(t *testing.T) {
	// "Other expenses" is a real line with real rules. Treating "we do not know where
	// this goes" as "put it there" turns an open question into a filed position.
	cats := []domain.Category{cat("mystery", true, "")}
	txns := []domain.Transaction{spend("mystery", d(2026, time.March, 1), 4_200)}
	from, to := year2026()
	s := group(t, txns, cats, from, to)
	if len(s.Rows) != 0 {
		t.Errorf("rows = %d, want none — nothing was classified", len(s.Rows))
	}
	if s.UnassignedMinor != 4_200 || len(s.UnassignedIDs) != 1 {
		t.Errorf("unassigned = %d over %v, want 4200 for one category", s.UnassignedMinor, s.UnassignedIDs)
	}
	if s.Total != 0 {
		t.Errorf("total = %d — unclassified spending must not be counted as classified", s.Total)
	}
}

func TestANonDeductibleCategoryIsExcludedEvenWithATaxLine(t *testing.T) {
	// The two flags answer different questions, and not-deductible is a decision
	// the household already made on purpose.
	cats := []domain.Category{cat("personal", false, "18")}
	txns := []domain.Transaction{spend("personal", d(2026, time.March, 1), 9_000)}
	from, to := year2026()
	s := group(t, txns, cats, from, to)
	if s.Total != 0 || s.UnassignedMinor != 0 {
		t.Errorf("summary = %+v, want everything excluded", s)
	}
}

func TestIncomeAndTransfersAreNotExpenses(t *testing.T) {
	cats := []domain.Category{cat("office", true, "18")}
	income := domain.Transaction{CategoryID: "office", Date: d(2026, time.March, 1), Amount: money.New(5_000, "USD")}
	transfer := spend("office", d(2026, time.March, 2), 5_000)
	transfer.TransferAccountID = "savings"
	from, to := year2026()
	s := group(t, []domain.Transaction{income, transfer}, cats, from, to)
	if s.Total != 0 {
		t.Errorf("total = %d, want 0", s.Total)
	}
}

func TestExcludedFromReportsIsExcludedHere(t *testing.T) {
	cats := []domain.Category{cat("office", true, "18")}
	tx := spend("office", d(2026, time.March, 1), 5_000)
	tx.ExcludeFromReports = true
	from, to := year2026()
	if s := group(t, []domain.Transaction{tx}, cats, from, to); s.Total != 0 {
		t.Errorf("total = %d, want 0 for an excluded transaction", s.Total)
	}
}

func TestOutOfWindowSpendingIsIgnored(t *testing.T) {
	cats := []domain.Category{cat("office", true, "18")}
	txns := []domain.Transaction{
		spend("office", d(2025, time.December, 31), 1_000),
		spend("office", d(2026, time.January, 1), 2_000),
		spend("office", d(2027, time.January, 1), 4_000),
	}
	from, to := year2026()
	s := group(t, txns, cats, from, to)
	if s.Total != 2_000 {
		t.Errorf("total = %d, want only the 2000 inside the year", s.Total)
	}
}

func TestForeignSpendConvertsToBase(t *testing.T) {
	cats := []domain.Category{cat("office", true, "18")}
	tx := domain.Transaction{CategoryID: "office", Date: d(2026, time.March, 1), Amount: money.New(-1_000, "EUR")}
	from, to := year2026()
	if s := group(t, []domain.Transaction{tx}, cats, from, to); s.Total != 1_100 {
		t.Errorf("total = %d, want 1100", s.Total)
	}
}

func TestRowsNameTheCategoriesThatFedThem(t *testing.T) {
	// A total nobody can decompose is a total nobody can check.
	cats := []domain.Category{cat("phone", true, "25"), cat("power", true, "25")}
	txns := []domain.Transaction{
		spend("phone", d(2026, time.March, 1), 1_000),
		spend("power", d(2026, time.March, 2), 2_000),
	}
	from, to := year2026()
	s := group(t, txns, cats, from, to)
	if len(s.Rows) != 1 {
		t.Fatalf("rows = %d, want 1 (both are line 25)", len(s.Rows))
	}
	got := strings.Join(s.Rows[0].CategoryIDs, ",")
	if got != "phone,power" {
		t.Errorf("categories = %q, want a stable \"phone,power\"", got)
	}
}

func TestAnUnknownLineCodeIsTreatedAsUnassigned(t *testing.T) {
	// A category carrying a code the taxonomy does not know must not invent a row
	// for it — the form has no such line to transcribe onto.
	cats := []domain.Category{cat("weird", true, "99z")}
	txns := []domain.Transaction{spend("weird", d(2026, time.March, 1), 3_000)}
	from, to := year2026()
	s := group(t, txns, cats, from, to)
	if len(s.Rows) != 0 || s.UnassignedMinor != 3_000 {
		t.Errorf("summary = %+v, want it reported as unassigned", s)
	}
}

func TestCSVKeepsTheUnclassifiedTotalVisible(t *testing.T) {
	// An export that silently drops what the app could not classify reads as
	// complete to whoever opens it next, who is usually not the person who knew.
	cats := []domain.Category{cat("office", true, "18"), cat("mystery", true, "")}
	txns := []domain.Transaction{
		spend("office", d(2026, time.March, 1), 1_000),
		spend("mystery", d(2026, time.March, 2), 500),
	}
	from, to := year2026()
	s := group(t, txns, cats, from, to)
	out := string(CSV(s, func(id string) string { return id }, func(v int64) string {
		return money.New(v, "USD").String()
	}))
	if !strings.Contains(out, "Not assigned to a line") {
		t.Errorf("CSV omitted the unclassified row:\n%s", out)
	}
	if !strings.Contains(out, "Office expense") {
		t.Errorf("CSV omitted the classified row:\n%s", out)
	}
}

func TestCSVQuotesFieldsContainingCommas(t *testing.T) {
	s := Summary{Rows: []Row{{
		Line:        Line{Code: "20a", Label: "Rent or lease — vehicles, machinery, equipment"},
		AmountMinor: 1_000, CategoryIDs: []string{"a"},
	}}}
	out := string(CSV(s, func(id string) string { return id }, func(v int64) string { return "1.00" }))
	if !strings.Contains(out, `"Rent or lease — vehicles, machinery, equipment"`) {
		t.Errorf("a label with a comma must be quoted:\n%s", out)
	}
}

func numbers(year int) string {
	var out []string
	for _, l := range Form(year) {
		out = append(out, l.Code)
	}
	return strings.Join(out, " ")
}

// The numbers were compared with the forms of the Internal Revenue Service for 2018 to 2026.
func TestTheNumbersAreThoseOfTheForm(t *testing.T) {
	const upTo24 = "8 9 10 11 14 15 16a 16b 17 18 19 20a 20b 21 22 23 24a 24b 25 26 27a 30"
	want := map[int]string{2017: upTo24, FirstYear: upTo24, 2023: upTo24, 2024: upTo24,
		2025:         "8 9 10 11 14 15 16a 16b 17 18 19 20a 20b 21 22 23 24a 24b 25 26 27b 30",
		LastYear:     "8 9 10 11 14 15 16a 16b 16c 17 18 19 20a 20b 21 22 23 24a 24b 25 26 27b 30",
		LastYear + 1: "8 9 10 11 14 15 16a 16b 16c 17 18 19 20a 20b 21 22 23 24a 24b 25 26 27b 30",
	}
	for year, codes := range want {
		if got := numbers(year); got != codes {
			t.Errorf("%d:\n got %s\nwant %s", year, got, codes)
		}
		for _, l := range Form(year) {
			if l.Label == "" || !Valid(l.Key) {
				t.Errorf("%d: %+v", year, l)
			}
			if line, ok := LineOf(l.Key, year); !ok || line != l {
				t.Errorf("%d: %q is on %+v, want %+v", year, l.Key, line, l)
			}
		}
	}
}

// A category keeps its line when the form gives it another number.
func TestACategoryStaysOnItsLine(t *testing.T) {
	cats := []domain.Category{cat("bank", true, "16b"), cat("misc", true, "27a"), cat("van", true, "16-vehicle")}
	for year, want := range map[int]string{
		2024: "16b Interest — other 300, 27a Other expenses 400",
		2025: "16b Interest — other 300, 27b Other expenses 400",
		2026: "16b Interest — vehicle loan 200, 16c Interest — other 100, 27b Other expenses 400",
	} {
		txns := []domain.Transaction{spend("bank", d(year, time.May, 1), 100), spend("van", d(year, time.May, 1), 200), spend("misc", d(year, time.May, 1), 400)}
		s := group(t, txns, cats, d(year, time.January, 1), d(year+1, time.January, 1))
		var rows []string
		for _, r := range s.Rows {
			rows = append(rows, fmt.Sprintf("%s %s %d", r.Line.Code, r.Line.Label, r.AmountMinor))
		}
		if got := strings.Join(rows, ", "); got != want || s.Total != 700 || s.Year != year {
			t.Errorf("%d: %s (total %d)", year, got, s.Total)
		}
	}
}

func TestSplitsAndRefundsCountAsTheyDoElsewhere(t *testing.T) {
	cats := []domain.Category{cat("office", true, "18"), cat("misc", true, ""), cat("food", false, "")}
	from, to := year2026()
	// $300 at one store: $80 for the office less a coupon of $10, the rest is food.
	shop := spend("food", d(2026, time.March, 1), 30_000)
	shop.ID = "shop"
	shop.Splits = []domain.CategorySplit{
		{CategoryID: "office", Amount: money.New(-8_000, "USD")},
		{CategoryID: "office", Amount: money.New(1_000, "USD")},
		{CategoryID: "food", Amount: money.New(-23_000, "USD")},
	}
	// A chair for $200 comes back in the next year.
	chair := spend("office", d(2026, time.December, 20), 20_000)
	chair.ID = "chair"
	back := domain.Transaction{ID: "back", CategoryID: "office", Date: d(2027, time.January, 5), Amount: money.New(20_000, "USD")}
	// A quarter of a purchase without a line comes back.
	misc := spend("misc", d(2026, time.June, 1), 4_000)
	misc.ID = "misc"
	part := domain.Transaction{ID: "part", CategoryID: "misc", Date: d(2026, time.June, 9), Amount: money.New(1_000, "USD")}
	in := Input{
		Transactions: []domain.Transaction{shop, chair, back, misc, part}, Categories: cats, From: from, To: to, Rates: rates,
		Links: []domain.TxnLink{
			{ID: "1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"chair", "back"}},
			{ID: "2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"misc", "part"}},
		},
	}
	if s := grouped(t, in); s.Total != 7_000 || len(s.Rows) != 1 || s.UnassignedMinor != 3_000 {
		t.Errorf("%+v, want 70.00 for the office and 30.00 without a line", s)
	}
}

func TestAMissingRateIsNamed(t *testing.T) {
	cats := []domain.Category{cat("office", true, "18"), cat("food", false, "")}
	yen := func(category string) domain.Transaction {
		return domain.Transaction{CategoryID: category, Date: d(2026, time.March, 1), Amount: money.New(-1_000, "JPY")}
	}
	from, to := year2026()
	s := group(t, []domain.Transaction{spend("office", d(2026, time.March, 1), 500), yen("office"), yen("office")}, cats, from, to)
	if s.Total != 500 || len(s.NoRate) != 1 || s.NoRate[0] != "JPY" {
		t.Errorf("%+v, want 5.00 and JPY missing", s)
	}
	out := string(CSV(s, func(id string) string { return id }, func(v int64) string { return money.FormatMinor(v, 2) }))
	if !strings.Contains(out, "without an exchange rate,,JPY") {
		t.Errorf("the file does not say what is missing:\n%s", out)
	}
	if s := group(t, []domain.Transaction{yen("food")}, cats, from, to); len(s.NoRate) != 0 {
		t.Errorf("spending that is not deductible is missing: %+v", s)
	}
}

func TestTooLargeAmountsAreAnError(t *testing.T) {
	cats := []domain.Category{cat("office", true, "18"), cat("supplies", true, "22"), cat("mystery", true, "")}
	from, to := year2026()
	most := spend("office", d(2026, time.March, 1), math.MaxInt64)
	other := spend("supplies", d(2026, time.March, 1), 1)
	unassigned := spend("mystery", d(2026, time.March, 1), 1)
	for name, txns := range map[string][]domain.Transaction{
		"line":             {most, most},
		"total":            {most, other},
		"total+unassigned": {most, unassigned},
	} {
		if s, err := Group(Input{Transactions: txns, Categories: cats, From: from, To: to, Rates: rates}); err == nil {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func TestExcludedAndTransferOverflowsAreIgnored(t *testing.T) {
	cats := []domain.Category{cat("office", true, "18")}
	from, to := year2026()
	excluded := domain.Transaction{ID: "ex", CategoryID: "office", Date: d(2026, time.March, 1), ExcludeFromReports: true, Amount: money.New(-math.MaxInt64, "EUR")}
	transfer := domain.Transaction{ID: "tr", CategoryID: "office", Date: d(2026, time.March, 2), TransferAccountID: "savings", Amount: money.New(-math.MaxInt64, "EUR")}
	income := domain.Transaction{ID: "in", CategoryID: "office", Date: d(2026, time.March, 3), Amount: money.New(math.MaxInt64, "EUR")}
	checkpoint := domain.Transaction{ID: "cp", CategoryID: "office", Date: d(2026, time.March, 4), BalanceCheckpointAt: d(2026, time.March, 4), Amount: money.New(-math.MaxInt64, "EUR")}
	valid := spend("office", d(2026, time.March, 5), 2_500)
	s := group(t, []domain.Transaction{excluded, transfer, income, checkpoint, valid}, cats, from, to)
	if s.Total != 2_500 || len(s.Rows) != 1 || s.UnassignedMinor != 0 {
		t.Fatalf("non-expense/excluded overflow should be ignored, got %+v", s)
	}
}

func TestFullyRefundedCategoriesAreOmittedFromCategoryIDsAndUnassignedIDs(t *testing.T) {
	cats := []domain.Category{
		cat("chair", true, "18"),
		cat("pens", true, "18"),
		cat("misc", true, ""),
	}
	from, to := year2026()
	chair := spend("chair", d(2026, time.March, 1), 20_000)
	chair.ID = "chair"
	chairBack := domain.Transaction{ID: "chair-back", CategoryID: "chair", Date: d(2026, time.March, 5), Amount: money.New(20_000, "USD")}
	pens := spend("pens", d(2026, time.March, 2), 1_000)
	pens.ID = "pens"
	misc := spend("misc", d(2026, time.March, 3), 4_000)
	misc.ID = "misc"
	miscBack := domain.Transaction{ID: "misc-back", CategoryID: "misc", Date: d(2026, time.March, 6), Amount: money.New(4_000, "USD")}
	s := grouped(t, Input{
		Transactions: []domain.Transaction{chair, chairBack, pens, misc, miscBack},
		Categories:   cats,
		From:         from,
		To:           to,
		Rates:        rates,
		Links: []domain.TxnLink{
			{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"chair", "chair-back"}},
			{ID: "l2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"misc", "misc-back"}},
		},
	})
	if s.Total != 1_000 || len(s.Rows) != 1 {
		t.Fatalf("got %+v, want single row for pens (1000)", s)
	}
	if strings.Join(s.Rows[0].CategoryIDs, ",") != "pens" {
		t.Errorf("row CategoryIDs = %v, want [pens] (fully refunded chair omitted)", s.Rows[0].CategoryIDs)
	}
	if s.UnassignedMinor != 0 || len(s.UnassignedIDs) != 0 {
		t.Errorf("unassigned = %d / %v, want 0 / empty", s.UnassignedMinor, s.UnassignedIDs)
	}
}

func TestCSVGuardsFormulaNamesAndQuotesCarriageReturn(t *testing.T) {
	s := Summary{
		Rows:            []Row{{Line: Line{Code: "18", Label: "Office expense"}, AmountMinor: 1_000, CategoryIDs: []string{"c1"}}},
		Total:           1_000,
		UnassignedMinor: 500,
		UnassignedIDs:   []string{"c2"},
	}
	names := map[string]string{"c1": "=SUM(A1)", "c2": "line\rbreak"}
	out := string(CSV(s, func(id string) string { return names[id] }, func(v int64) string { return fmt.Sprintf("%d", v) }))
	if !strings.Contains(out, "'=SUM(A1)") {
		t.Errorf("CSV did not guard formula-leading category name:\n%s", out)
	}
	if !strings.Contains(out, "\"line\rbreak\"") {
		t.Errorf("CSV did not quote carriage return:\n%s", out)
	}
}
