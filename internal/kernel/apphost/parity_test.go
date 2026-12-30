// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/store"
)

func loadParityApp(t *testing.T, data store.Dataset, now time.Time) *appstate.App {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return now })
	if err := app.Store().Load(data); err != nil {
		t.Fatal(err)
	}
	return app
}

func runParityHousehold(t *testing.T, h parityHousehold) []parityDiff {
	t.Helper()
	oldApp := loadParityApp(t, h.data, h.now)
	newApp := loadParityApp(t, h.data, h.now)
	host, err := New(newApp, Options{})
	if err != nil {
		t.Fatalf("%s: apphost.New: %v", h.name, err)
	}
	base := h.data.Settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	checker := &parityChecker{
		t:         t,
		household: h.name,
		now:       h.now,
		today:     dateutil.CalendarDayUTC(h.now),
		oldApp:    oldApp,
		host:      host,
		rates:     currency.Rates{Base: base, Rates: h.data.Settings.FXRates, TwoDecimals: h.data.Settings.TwoDecimals},
	}
	checker.compareAll()
	return checker.diffs
}

func paritySeedPlan(t *testing.T) (baseSeed uint64, count int) {
	t.Helper()
	baseSeed = 20260318
	count = 8
	if os.Getenv("CASHFLUX_HEAVY") != "" || os.Getenv("CASHFLUX_HEAVY_SEEDS") != "" {
		count = 200
		if raw := os.Getenv("CASHFLUX_HEAVY_SEEDS"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				count = n
			}
		}
		if os.Getenv("CASHFLUX_PARITY_SEED") == "" {
			baseSeed = uint64(time.Now().UnixNano())
		}
	}
	if raw := os.Getenv("CASHFLUX_PARITY_SEED"); raw != "" {
		if s, err := strconv.ParseUint(raw, 10, 64); err == nil {
			baseSeed = s
		}
	}
	if testing.Short() && count > 5 {
		count = 5
	}
	return baseSeed, count
}

// TestOldAppVsKernelParity runs the same household through today's app code and through the new
// kernel across balances, net worth, income & spending, budgets with rollover, goals, debt payoff,
// bills due, reports, investments, tax, and conversions.
func TestOldAppVsKernelParity(t *testing.T) {
	t.Parallel()
	dumpAll := os.Getenv("CASHFLUX_PARITY_DUMP") != ""
	households := []parityHousehold{paritySampleHousehold()}
	households = append(households, parityHardHouseholds()...)

	baseSeed, randomCount := paritySeedPlan(t)
	t.Logf("parity random baseSeed=%d count=%d (reproduce with CASHFLUX_PARITY_SEED=%d)", baseSeed, randomCount, baseSeed)
	for i := range randomCount {
		households = append(households, parityRandomHousehold(baseSeed+uint64(i)))
	}

	knownWanted := map[string]wantedDifference{}
	for _, w := range wantedDifferences {
		if w.ID == "" || w.Domain == "" || w.Figure == "" || w.Reason == "" || w.Issue == "" {
			t.Fatalf("incomplete wantedDifference entry: %+v", w)
		}
		knownWanted[w.ID] = w
	}

	var allDiffs []parityDiff
	wantedSeen := map[string]int{}
	for _, h := range households {
		t.Run(h.name, func(t *testing.T) {
			diffs := runParityHousehold(t, h)
			allDiffs = append(allDiffs, diffs...)
			for _, d := range diffs {
				if dumpAll {
					t.Logf("DIFF [%s] %s | %s | old=%s | kernel=%s | delta=%s | wanted=%s",
						d.household, d.domain, d.figure, d.oldVal, d.kernelVal, d.delta, d.wantedID)
					continue
				}
				if d.wantedID == "" {
					t.Errorf("%s [%s] %s: old=%s, kernel=%s (%s)", d.household, d.domain, d.figure, d.oldVal, d.kernelVal, d.delta)
					continue
				}
				if _, ok := knownWanted[d.wantedID]; !ok {
					t.Errorf("%s [%s] %s: unknown wantedID %q", d.household, d.domain, d.figure, d.wantedID)
					continue
				}
				wantedSeen[d.wantedID]++
			}
		})
	}
	if !dumpAll {
		for _, w := range wantedDifferences {
			t.Logf("wanted %s (%s): seen %dx — %s", w.ID, w.Issue, wantedSeen[w.ID], w.Figure)
		}
	}
	if dumpAll {
		t.Logf("TOTAL RAW DIFFS: %d across %d households", len(allDiffs), len(households))
		// Print a compact summary by domain+figure pattern.
		counts := map[string]int{}
		for _, d := range allDiffs {
			counts[fmt.Sprintf("%s :: %s", d.domain, d.figure)]++
		}
		for k, n := range counts {
			t.Logf("SUMMARY (%dx): %s", n, k)
		}
	}
}
