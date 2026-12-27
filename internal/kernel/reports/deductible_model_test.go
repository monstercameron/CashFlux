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
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/schedulec"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func schedLineKey(slot int) string {
	if slot == 0 {
		return ""
	}
	if slot < 1 || slot > len(schedulec.Lines) {
		return "99z"
	}
	return schedulec.Lines[slot-1].Key
}

func schedSlotCode(slot, year int) string {
	if slot == 0 {
		return ""
	}
	on, _ := schedulec.LineOf(schedulec.Lines[slot-1].Key, year)
	return on.Code
}

func seedDeductibleEntries(t *testing.T, f *kerneltest.Fixture, year int, encoded string) {
	t.Helper()
	inDay := time.Date(year, time.January, 15, 0, 0, 0, 0, time.UTC)
	outDay := time.Date(year+1, time.January, 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "usd", Name: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav-usd", Name: "SavUSD", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		domain.Account{ID: "jpy", Name: "JPY", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "JPY"},
		domain.Account{ID: "sav-jpy", Name: "SavJPY", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "JPY"},
		domain.Account{ID: "bhd", Name: "BHD", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "BHD"},
		domain.Account{ID: "sav-bhd", Name: "SavBHD", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "BHD"},
		domain.Account{ID: "chf", Name: "CHF", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF"},
		domain.Account{ID: "sav-chf", Name: "SavCHF", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF"},
	)
	if encoded == "" {
		return
	}
	var cats []domain.Category
	var txns []domain.Transaction
	hasBadDir, hasTransferExtras := false, false
	for i, raw := range strings.Split(encoded, ",") {
		p := strings.Split(raw, ":")
		kind, _ := strconv.Atoi(p[0])
		amt, _ := strconv.ParseInt(p[1], 10, 64)
		slot, _ := strconv.Atoi(p[3])
		catID := fmt.Sprintf("c%d", i)
		catKind := domain.KindExpense
		if kind == 0 {
			catKind = domain.KindIncome
		}
		cats = append(cats, domain.Category{
			ID: catID, Name: catID, Kind: catKind, Deductible: p[2] == "1", TaxLine: domain.TaxLine(schedLineKey(slot)),
		})
		acctID := strings.ToLower(p[5])
		tx := domain.Transaction{
			ID: fmt.Sprintf("t%d", i), AccountID: acctID, CategoryID: catID,
			Date: inDay, Amount: money.New(amt, p[5]), MoneyBack: kind == 1 && amt > 0, Reviewed: true,
		}
		switch kind {
		case 2:
			savID := "sav-" + acctID
			tx.TransferAccountID = savID
			hasTransferExtras = true
			txns = append(txns, domain.Transaction{
				ID: fmt.Sprintf("t%d-leg", i), AccountID: savID, TransferAccountID: acctID,
				Date: inDay, Amount: money.New(-amt, p[5]), Reviewed: true,
			})
		case 3:
			tx.ExcludeFromReports = true
		case 4:
			tx.BalanceCheckpointAt = inDay
		case 5:
			tx.Date = outDay
		}
		if !tx.IsTransfer() && !tx.CategoryFits(catKind) {
			hasBadDir = true
		}
		txns = append(txns, tx)
	}
	var broken []integrity.Check
	if hasBadDir {
		broken = append(broken, integrity.CheckCategoryDirection)
	}
	if hasTransferExtras {
		broken = append(broken, integrity.CheckTransferExtras)
	}
	if len(broken) > 0 {
		f.Broken("schedule-c model vectors include signed entries in income categories and categorized transfers", broken...)
	}
	kerneltest.Seed(t, f, kernel.Categories, cats...)
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
}

func checkDeductibleVector(t *testing.T, lineNo int, fields []string) {
	t.Helper()
	if len(fields) != 6 {
		t.Fatalf("line %d: deductible has %d fields, want 6", lineNo, len(fields))
	}
	year, _ := strconv.Atoi(fields[1])
	wantTotal, _ := strconv.ParseInt(fields[3], 10, 64)
	f := kerneltest.New(t)
	do(t, f, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	})
	api := reports.New(f.Kernel)
	seedDeductibleEntries(t, f, year, fields[2])

	got := tax(t, api, year)
	if got.Deductible.Amount.Amount != wantTotal {
		t.Fatalf("line %d: Deductible.Amount = %d, want %d", lineNo, got.Deductible.Amount.Amount, wantTotal)
	}
	var wantMiss []string
	if fields[5] != "" {
		wantMiss = strings.Split(fields[5], ",")
	}
	if !slices.Equal(got.Deductible.Missing, wantMiss) {
		t.Fatalf("line %d: Deductible.Missing = %v, want %v", lineNo, got.Deductible.Missing, wantMiss)
	}
	var wantCodes []string
	var wantAmts []int64
	if fields[4] != "" {
		for _, pair := range strings.Split(fields[4], ",") {
			kv := strings.Split(pair, ":")
			slot, _ := strconv.Atoi(kv[0])
			amt, _ := strconv.ParseInt(kv[1], 10, 64)
			wantCodes = append(wantCodes, schedSlotCode(slot, year))
			wantAmts = append(wantAmts, amt)
		}
	}
	if len(got.Lines) != len(wantCodes) {
		t.Fatalf("line %d: len(Lines) = %d, want %d (%+v)", lineNo, len(got.Lines), len(wantCodes), got.Lines)
	}
	var sum int64
	for i, line := range got.Lines {
		if line.Code != wantCodes[i] || line.Total.Amount != wantAmts[i] {
			t.Fatalf("line %d row %d: got (%q, %d), want (%q, %d)",
				lineNo, i, line.Code, line.Total.Amount, wantCodes[i], wantAmts[i])
		}
		sum += line.Total.Amount
	}
	if sum != got.Deductible.Amount.Amount {
		t.Fatalf("line %d: sum(Lines)=%d != Deductible=%d", lineNo, sum, got.Deductible.Amount.Amount)
	}
}

func TestDeductibleMatchesTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "schedule-c.tsv") {
		fields := strings.Split(line, "\t")
		if fields[0] != "deductible" {
			continue
		}
		checked++
		checkDeductibleVector(t, idx+1, fields)
	}
	if checked < 80 {
		t.Fatalf("too few deductible vectors checked: %d", checked)
	}
}
