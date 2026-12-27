// SPDX-License-Identifier: MIT

package recurring

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var mwCurrencies = []string{"USD", "JPY", "KWD"}

func mwInt(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("atoi(%q): %v", s, err)
	}
	return n
}

func mwInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

// TestMoveWindowAndLaterMatchTheProvedModel compares recurring.records.window and lowWithout
// against formal/lean/CashFlux/BillOptimize.lean via formal/lean/vectors/bill-optimize.tsv.
func TestMoveWindowAndLaterMatchTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "bill-optimize.tsv")
	k1, k2 := 0, 0
	for i, line := range rows {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "1":
			k1++
			next, today := modelDate(t, f[2]), modelDate(t, f[3])
			item := domain.Recurring{ID: "bill", Label: "Bill", Amount: money.New(-5000, "USD"), Cadence: domain.RecurringCadence(f[1]), NextDue: next}
			got := records{Book: dues.Book{Today: today}}.window(item)
			if f[4] == "0" {
				if got != nil {
					t.Errorf("row %d: %s, next on %s, today %s: window %+v, want none", i+1, f[1], f[2], f[3], got)
				}
				continue
			}
			if got == nil || !got.From.Equal(modelDate(t, f[5])) || !got.To.Equal(modelDate(t, f[6])) || !got.Due.Equal(next) {
				t.Errorf("row %d: %s, next on %s, today %s: window %+v, want %s to %s", i+1, f[1], f[2], f[3], got, f[5], f[6])
			}
		case "2":
			k2++
			cur := mwCurrencies[mwInt(t, f[1])]
			startBal := mwInt64(t, f[2])
			billDay := mwInt(t, f[3])
			billAmt := mwInt64(t, f[4])
			incDay := mwInt(t, f[5])
			incAmt := mwInt64(t, f[6])
			wantOrigLow := mwInt64(t, f[7])
			wantNewLow := mwInt64(t, f[8])
			wantGain := mwInt64(t, f[9])

			today := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
			fix := kerneltest.New(t)
			fix.Clock.Set(today.Add(12 * time.Hour))
			if _, err := fix.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.PutSettings(tx, settings.Settings{BaseCurrency: cur})
			}}); err != nil {
				t.Fatal(err)
			}
			kerneltest.Seed(t, fix, kernel.Accounts, domain.Account{
				ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: cur, OpeningBalance: money.New(startBal, cur), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			})
			kerneltest.Seed(t, fix, kernel.Recurring,
				domain.Recurring{ID: "bill", Label: "Rent", AccountID: "chk", Amount: money.New(billAmt, cur), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, billDay)},
				domain.Recurring{ID: "pay", Label: "Paycheck", AccountID: "chk", Amount: money.New(incAmt, cur), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, incDay)},
			)
			// Check through real Forecast + lowWithout AND real API.Page Later suggestions!
			var fc dues.Forecast
			var laterRows []LaterDay
			if _, err := kernel.Query(t.Context(), fix.Kernel, func(r kernel.Reader) (struct{}, error) {
				book, err := dues.Read(r, fix.Kernel.Now())
				if err != nil {
					return struct{}{}, err
				}
				fc, err = book.Forecast(today.AddDate(0, 0, 14))
				if err != nil {
					return struct{}{}, err
				}
				laterRows, err = (records{Book: book, now: fix.Kernel.Now()}).later(fc)
				return struct{}{}, err
			}); err != nil {
				t.Fatalf("row %d: query: %v", i+1, err)
			}
			if fc.Low.Amount.Amount != wantOrigLow {
				t.Fatalf("row %d: Forecast.Low=%d, want %d", i+1, fc.Low.Amount.Amount, wantOrigLow)
			}
			if wantGain > 0 {
				if len(laterRows) != 1 || laterRows[0].Gain.Amount != wantGain || !laterRows[0].New.Equal(today.AddDate(0, 0, incDay+1)) {
					t.Fatalf("row %d: later=%+v, want gain=%d new=%s", i+1, laterRows, wantGain, today.AddDate(0, 0, incDay+1).Format(time.DateOnly))
				}
			}
			billIdx := -1
			for idx, ev := range fc.Events {
				if ev.ItemID == "bill" {
					billIdx = idx
					break
				}
			}
			if billIdx < 0 {
				t.Fatalf("row %d: bill event missing", i+1)
			}
			gotNewLow, err := lowWithout(fc, billIdx, today.AddDate(0, 0, incDay+1))
			if err != nil || gotNewLow.Amount != wantNewLow {
				t.Fatalf("row %d: lowWithout=%v (err=%v), want %d", i+1, gotNewLow, err, wantNewLow)
			}
		}
	}
	if k1 < 40 || k2 < 5 {
		t.Fatalf("too few rows checked: k1=%d k2=%d", k1, k2)
	}
}
