// SPDX-License-Identifier: MIT

package reports_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

// A sale inside a retirement account is neither taxed nor a loss to deduct. It is named and in no sum.
func TestSalesInARetirementAccountAreNotTaxed(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("ira", "USD", "b1", domain.TypeRetirement), account("broker", "USD", "b1", domain.TypeInvestment))
	sale := func(id, account string, gain int64) domain.RealizedSale {
		return domain.RealizedSale{ID: id, AccountID: account, Name: id, Date: on(2, 10), Shares: 1, ProceedsMinor: 900_000 + gain, BasisMinor: 900_000, GainMinor: gain, ShortTermGainMinor: gain}
	}
	kerneltest.Seed(t, f, kernel.RealizedSales, sale("ira-loss", "ira", -500_000), sale("ira-gain", "ira", 146_000), sale("stock", "broker", 20_000))
	got := tax(t, api, 2026).Sales
	if got == nil || got.ShortGain.Amount != 20_000 || !got.LongGain.IsZero() || len(got.Short) != 1 || got.Short[0].ID != "stock" || got.LossNow != nil || got.LossLater != nil {
		t.Fatalf("only the sale of the brokerage counts: %+v", got)
	}
	if len(got.LeftOut) != 2 || got.LeftOut[0].Why != reports.InRetirement || got.LeftOut[1].Why != reports.InRetirement {
		t.Errorf("both sales of the retirement account are named: %+v", got.LeftOut)
	}
	csv := file(t, api, march, reports.FileRequest{Kind: reports.SalesFile, Year: 2026, Headings: map[string]string{"retirement": "Not taxed"}})
	if strings.Count(csv, "Not taxed") != 2 || strings.Contains(csv, "1460") || strings.Contains(csv, "5000") || !strings.Contains(csv, "200.00") {
		t.Errorf("the file names them without a gain:\n%s", csv)
	}
}

// Interest that a retirement account earns is no income to send tax for, though its category is one of
// those the household chose.
func TestIncomeInsideARetirementAccountIsNotInTheEstimate(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("ira", "USD", "b1", domain.TypeRetirement), account("broker", "USD", "b1", domain.TypeInvestment))
	inside, outside := paid("inside", on(3, 9), 4_250, "gigs"), paid("outside", on(3, 9), 1_000_000, "gigs")
	inside.AccountID, outside.AccountID = "ira", "broker"
	kerneltest.Seed(t, f, kernel.Transactions, inside, outside)
	must[kernel.Receipt](t)(api.EditTax(t.Context(), reports.TaxEdit{TaxDraft: reports.TaxDraft{
		Year: 2026, IncomeCategoryIDs: []string{"gigs"}, Rate: some(2500),
	}, Stamp: tax(t, api, 0).Stamp}))
	if e := tax(t, api, 0).Estimate; e == nil || e.Income != usd(1_001_000) { // with the 10 of January
		t.Errorf("estimate: %+v", e)
	}
}
