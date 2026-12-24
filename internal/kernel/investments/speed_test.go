// SPDX-License-Identifier: MIT

package investments_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestFiveHundredHoldingsWithThousandsOfLots(t *testing.T) {
	const (
		numAccounts     = 5
		numHoldings     = 500
		lotsPerHolding  = 6 // 3,000 lots total
		sharesPerLot    = 2
		pricePerShare   = int64(100_00)
		baseLotCost     = int64(100_00)
		lotCostStep     = int64(10_00)
	)

	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	setBase(t, f, "USD", nil)
	api := investments.New(f.Kernel)

	perHoldingShares := float64(lotsPerHolding * sharesPerLot)
	perHoldingWorth := int64(lotsPerHolding*sharesPerLot) * pricePerShare
	var perHoldingCost int64
	for l := range lotsPerHolding {
		perHoldingCost += baseLotCost + int64(l)*lotCostStep
	}
	perAccountHoldings := numHoldings / numAccounts
	accountWorth := int64(perAccountHoldings) * perHoldingWorth

	accts := make([]domain.Account, numAccounts)
	for i := range numAccounts {
		accts[i] = account(fmt.Sprintf("broker-%d", i), domain.TypeInvestment, usd(accountWorth), today.AddDate(-2, 0, 0))
	}
	kerneltest.Seed(t, f, kernel.Accounts, accts...)

	held := make([]domain.Holding, numHoldings)
	for i := range numHoldings {
		lots := make([]domain.Lot, lotsPerHolding)
		for l := range lotsPerHolding {
			lots[l] = domain.Lot{
				ID:             fmt.Sprintf("h%03d-lot-%d", i, l),
				Date:           today.AddDate(0, -(l + 1), 0),
				Shares:         sharesPerLot,
				CostBasisMinor: baseLotCost + int64(l)*lotCostStep,
			}
		}
		held[i] = domain.Holding{
			ID:                        fmt.Sprintf("h%03d", i),
			AccountID:                 fmt.Sprintf("broker-%d", i%numAccounts),
			Name:                      fmt.Sprintf("Fund %03d", i),
			Ticker:                    fmt.Sprintf("F%03d", i),
			Shares:                    perHoldingShares,
			CostBasisMinor:            perHoldingCost,
			CurrentPriceMinorPerShare: pricePerShare,
			PriceAsOf:                 today,
			AssetClass:                string(investments.Stocks),
			Lots:                      lots,
		}
	}
	kerneltest.Seed(t, f, kernel.Holdings, held...)

	got, err := api.Page(t.Context(), investments.View{})
	if err != nil {
		t.Fatalf("investments.Page: %v", err)
	}
	wantWorth := int64(numHoldings) * perHoldingWorth
	wantGain := int64(numHoldings) * (perHoldingWorth - perHoldingCost)
	if len(got.ByGain) != numHoldings {
		t.Fatalf("len(ByGain) = %d, want %d", len(got.ByGain), numHoldings)
	}
	if got.Total.Amount.Amount != wantWorth {
		t.Fatalf("Total = %d, want %d", got.Total.Amount.Amount, wantWorth)
	}
	if got.Opening.Gain.Amount.Amount != wantGain {
		t.Fatalf("Gain = %d, want %d", got.Opening.Gain.Amount.Amount, wantGain)
	}

	one, err := api.Holding(t.Context(), "h000")
	if err != nil {
		t.Fatalf("Holding(h000): %v", err)
	}
	if len(one.Purchases) != lotsPerHolding {
		t.Fatalf("len(Purchases) = %d, want %d", len(one.Purchases), lotsPerHolding)
	}
}
