// SPDX-License-Identifier: MIT

package reports_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func parseOptMoney(t *testing.T, s string) *money.Money {
	t.Helper()
	if s == "N" {
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	m := usd(v)
	return &m
}

func checkEstimateVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	if len(f) != 20 {
		t.Fatalf("line %d: tax row has %d fields, want 20", lineNo, len(f))
	}
	year, _ := strconv.Atoi(f[1])
	month, _ := strconv.Atoi(f[2])
	day, _ := strconv.Atoi(f[3])
	inc, _ := strconv.ParseInt(f[4], 10, 64)
	ded, _ := strconv.ParseInt(f[5], 10, 64)
	rateBps, _ := strconv.Atoi(f[6])
	lastTax := parseOptMoney(t, f[7])
	lastInc := parseOptMoney(t, f[8])
	sep := f[9] == "1"
	sentAmt, _ := strconv.ParseInt(f[10], 10, 64)

	fx := kerneltest.New(t)
	fx.Clock.Set(time.Date(year, time.Month(month), day, 12, 0, 0, 0, time.UTC))
	do(t, fx, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	})
	api := reports.New(fx.Kernel)
	kerneltest.Seed(t, fx, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	})
	kerneltest.Seed(t, fx, kernel.Categories,
		domain.Category{ID: "gigs", Name: "Gigs", Kind: domain.KindIncome},
		domain.Category{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true},
	)
	jan1 := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	var txns []domain.Transaction
	if inc > 0 {
		txns = append(txns, domain.Transaction{
			ID: "inc", AccountID: "chk", CategoryID: "gigs", Date: jan1, Amount: usd(inc), Reviewed: true,
		})
	}
	if ded > 0 {
		txns = append(txns, domain.Transaction{
			ID: "ded", AccountID: "chk", CategoryID: "office", Date: jan1, Amount: usd(-ded), Reviewed: true,
		})
	}
	kerneltest.Seed(t, fx, kernel.Transactions, txns...)

	var sent [4]*money.Money
	if sentAmt > 0 {
		m := usd(sentAmt)
		sent[0] = &m
	}
	stamp := tax(t, api, year).Stamp
	must[kernel.Receipt](t)(api.EditTax(t.Context(), reports.TaxEdit{
		Stamp: stamp,
		TaxDraft: reports.TaxDraft{
			Year: year, IncomeCategoryIDs: []string{"gigs"}, Rate: &rateBps,
			LastTax: lastTax, LastIncome: lastInc, Separate: sep, Sent: sent,
		},
	}))
	got := tax(t, api, year)
	verifyEstimateResult(t, lineNo, got.Estimate, sentAmt, f)
}

func verifyEstimateResult(t *testing.T, lineNo int, e *reports.Estimate, sentAmt int64, f []string) {
	t.Helper()
	if e == nil {
		t.Fatalf("line %d: Estimate is nil", lineNo)
	}
	wantYearTax, _ := strconv.ParseInt(f[11], 10, 64)
	wantEnough, _ := strconv.ParseInt(f[12], 10, 64)
	wantSafePct, _ := strconv.Atoi(f[13])
	wantSafe := parseOptMoney(t, f[14])
	wantPay, _ := strconv.Atoi(f[16])
	wantDueShare, _ := strconv.ParseInt(f[17], 10, 64)
	wantDue, _ := strconv.ParseInt(f[19], 10, 64)

	if e.YearTax.Amount != wantYearTax || e.Enough.Amount != wantEnough || e.Payment != wantPay ||
		e.DueShare.Amount != wantDueShare || e.Due.Amount != wantDue || e.Sent.Amount != sentAmt {
		t.Fatalf("line %d: Estimate = (YT=%d En=%d Pay=%d DS=%d Due=%d Sent=%d), want (%d %d %d %d %d %d)",
			lineNo, e.YearTax.Amount, e.Enough.Amount, e.Payment, e.DueShare.Amount, e.Due.Amount, e.Sent.Amount,
			wantYearTax, wantEnough, wantPay, wantDueShare, wantDue, sentAmt)
	}
	if (e.Safe == nil) != (wantSafe == nil) || (e.Safe != nil && (*e.Safe != *wantSafe || e.SafePercent != wantSafePct)) {
		t.Fatalf("line %d: Safe = (%v, %d%%), want (%v, %d%%)", lineNo, e.Safe, e.SafePercent, wantSafe, wantSafePct)
	}
	if min(e.Sent.Amount, e.DueShare.Amount)+e.Due.Amount != e.DueShare.Amount {
		t.Fatalf("line %d: min(sent=%d, share=%d) + due=%d != share", lineNo, e.Sent.Amount, e.DueShare.Amount, e.Due.Amount)
	}
}

// TestEstimateMatchesTheProvedModel verifies kernel/reports/tax.go:estimate via
// reports.API.Tax against formal/lean/vectors/shared-costs-tax.tsv (CashFlux.SharedCosts),
// covering row 15: safe-harbor threshold edges ($150k/$75k), refunds, withholding above
// the tax, nothing earned, leap year, day 31, and large amounts.
func TestEstimateMatchesTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-tax.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "tax" {
			continue
		}
		checked++
		checkEstimateVector(t, idx+1, f)
	}
	if checked < 60 {
		t.Fatalf("too few estimate vectors checked: %d", checked)
	}
	verifyEstimateRefundAndMissing(t)
}

func verifyEstimateRefundAndMissing(t *testing.T) {
	t.Helper()
	fx := kerneltest.New(t)
	fx.Clock.Set(time.Date(2026, time.December, 31, 12, 0, 0, 0, time.UTC))
	do(t, fx, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	})
	api := reports.New(fx.Kernel)
	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Chk", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "jpy", Name: "JPY", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "JPY"},
	)
	kerneltest.Seed(t, fx, kernel.Categories,
		domain.Category{ID: "gigs", Name: "Gigs", Kind: domain.KindIncome},
		domain.Category{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true},
	)
	jan5 := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, fx, kernel.Transactions,
		domain.Transaction{ID: "inc", AccountID: "chk", CategoryID: "gigs", Date: jan5, Amount: usd(100000), Reviewed: true},
		domain.Transaction{ID: "exp", AccountID: "chk", CategoryID: "office", Date: jan5, Amount: usd(-40000), Reviewed: true},
		domain.Transaction{ID: "ref", AccountID: "chk", Date: jan5, Amount: usd(15000), Reviewed: true},
		domain.Transaction{ID: "unr", AccountID: "jpy", CategoryID: "gigs", Date: jan5, Amount: money.New(500, "JPY"), Reviewed: true},
	)
	kerneltest.Seed(t, fx, kernel.TxnLinks, domain.TxnLink{
		ID: "lnk", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"exp", "ref"},
	})
	rate := 2000
	stamp := tax(t, api, 2026).Stamp
	must[kernel.Receipt](t)(api.EditTax(t.Context(), reports.TaxEdit{
		Stamp: stamp, TaxDraft: reports.TaxDraft{Year: 2026, IncomeCategoryIDs: []string{"gigs"}, Rate: &rate},
	}))
	e := tax(t, api, 2026).Estimate
	// Net = 100000 - (40000 - 15000) = 75000; 20% = 15000; 90% = 13500; Missing = [JPY].
	if e == nil || e.Deductions.Amount != 25000 || e.YearTax.Amount != 15000 || e.Due.Amount != 13500 || !slices.Equal(e.Missing, []string{"JPY"}) {
		t.Fatalf("refund + missing rate estimate = %+v", e)
	}
}

func checkReportListVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	if len(f) != 5 {
		t.Fatalf("line %d: list row has %d fields, want 5", lineNo, len(f))
	}
	wantTotal, _ := strconv.ParseInt(f[3], 10, 64)
	var wantMiss []string
	if f[4] != "" {
		wantMiss = strings.Split(f[4], ",")
	}
	fx := kerneltest.New(t)
	do(t, fx, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	})
	api := reports.New(fx.Kernel)
	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "usd", Name: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "jpy", Name: "JPY", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "JPY"},
		domain.Account{ID: "bhd", Name: "BHD", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "BHD"},
		domain.Account{ID: "chf", Name: "CHF", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF"},
	)
	kerneltest.Seed(t, fx, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "rent", Name: "Rent", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
	)
	var txns []domain.Transaction
	if f[1] != "" {
		for i, raw := range strings.Split(f[1], ";") {
			p := strings.Split(raw, ":")
			amt, _ := strconv.ParseInt(p[2], 10, 64)
			if amt == 0 {
				continue
			}
			cur := "USD"
			catID := p[0]
			if p[1] != "" {
				cur = p[1]
				catID = "food"
			}
			txns = append(txns, domain.Transaction{
				ID: fmt.Sprintf("t%d", i), AccountID: strings.ToLower(cur), CategoryID: catID,
				Date: on(3, 10), Amount: money.New(-amt, cur), Reviewed: true,
			})
		}
	}
	kerneltest.Seed(t, fx, kernel.Transactions, txns...)
	page := must[reports.Page](t)(api.Page(t.Context(), reports.View{Time: reports.Time{Kind: reports.Month, From: on(3, 1)}}))
	if page.Went.Total.Amount.Amount != wantTotal {
		t.Fatalf("line %d: Went.Total = %d, want %d", lineNo, page.Went.Total.Amount.Amount, wantTotal)
	}
	// Note: zero-amount unrated rows produce no transaction, so filter wantMiss to non-zero inputs.
	var ratedSum int64
	for _, ln := range page.Went.Lines {
		if ln.Kind != reports.NoRate {
			ratedSum += ln.Amount.Amount
		}
	}
	if ratedSum != page.Went.Total.Amount.Amount {
		t.Fatalf("line %d: sum(rated lines)=%d != Total=%d", lineNo, ratedSum, page.Went.Total.Amount.Amount)
	}
	if !strings.Contains(f[1], ":0:") && !slices.Equal(page.Went.Total.Missing, wantMiss) {
		t.Fatalf("line %d: Missing = %v, want %v", lineNo, page.Went.Total.Missing, wantMiss)
	}
}

// TestReportListsMatchTheProvedModel verifies kernel/reports/lists.go row sums and
// missing-rate honesty via reports.API.Page against formal/lean/vectors/shared-costs-reports.tsv.
func TestReportListsMatchTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-reports.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "list" {
			continue
		}
		checked++
		checkReportListVector(t, idx+1, f)
	}
	if checked < 40 {
		t.Fatalf("too few report list vectors checked: %d", checked)
	}
}
