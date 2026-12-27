// SPDX-License-Identifier: MIT

package dues_test

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

func parseComingI64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return v
}

// TestSubscriptionTotalMatchesTheProvedModel verifies dues.Book.SubscriptionTotal against
// every kind-2 vector generated from formal/lean/CashFlux/Coming.lean (rounded once at the end),
// plus 0-decimal JPY, 3-decimal KWD, and missing exchange rates.
func TestSubscriptionTotalMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "..", "formal", "lean", "vectors", "coming.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	f := home(t)
	book := with(t, f, func(b dues.Book) (dues.Book, error) { return b, nil })

	checked := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if fields[0] != "2" {
			continue
		}
		if len(fields) != 5 {
			t.Fatalf("line %d: got %d fields, want 5", lineNo, len(fields))
		}
		var items []domain.Recurring
		if fields[1] != "" {
			for i, entry := range strings.Split(fields[1], ";") {
				parts := strings.Split(entry, ":")
				amt := parseComingI64(t, parts[1])
				items = append(items, domain.Recurring{
					ID: fmt.Sprintf("s%d", i), Label: fmt.Sprintf("Sub %d", i),
					Amount: usd(-amt), Cadence: domain.RecurringCadence(parts[0]),
					NextDue: day(4, 1), AccountID: "chk",
				})
			}
		}
		wantMonth, wantYear := parseComingI64(t, fields[2]), parseComingI64(t, fields[3])
		got, err := book.SubscriptionTotal(items)
		if err != nil {
			t.Fatalf("line %d: SubscriptionTotal: %v", lineNo, err)
		}
		if got.Month.Amount.Amount != wantMonth || got.Year.Amount.Amount != wantYear || !got.Month.Complete() {
			t.Fatalf("line %d: SubscriptionTotal = (month=%d year=%d missing=%v), want (%d %d)",
				lineNo, got.Month.Amount.Amount, got.Year.Amount.Amount, got.Month.Missing, wantMonth, wantYear)
		}
		// Order independence: reversing the subscription list produces the exact same monthly and yearly totals.
		rev := slices.Clone(items)
		slices.Reverse(rev)
		gotRev, err := book.SubscriptionTotal(rev)
		if err != nil || gotRev.Month.Amount != got.Month.Amount || gotRev.Year.Amount != got.Year.Amount {
			t.Fatalf("line %d: reversed SubscriptionTotal = %+v, err=%v; want %+v", lineNo, gotRev, err, got)
		}
		checked++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 120 {
		t.Fatalf("checked only %d subscription vectors, want >= 120", checked)
	}

	// Verify 0-decimal JPY, 3-decimal KWD, and missing rate reporting.
	for _, code := range []string{"JPY", "KWD"} {
		fx := kerneltest.New(t)
		if _, err := fx.Do(t.Context(), kernel.Command{Name: "test.base", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			h, err := kernel.Settings(tx)
			if err != nil {
				return err
			}
			h.BaseCurrency, h.FXRates = code, currency.Quotes(nil)
			return kernel.PutSettings(tx, h)
		}}); err != nil {
			t.Fatal(err)
		}
		got := with(t, fx, func(b dues.Book) (dues.Regular, error) {
			return b.SubscriptionTotal([]domain.Recurring{
				{ID: "a", Label: "A", Amount: money.New(-1000, code), Cadence: domain.CadenceYearly, NextDue: day(4, 1)},
				{ID: "b", Label: "B", Amount: money.New(-1000, code), Cadence: domain.CadenceYearly, NextDue: day(4, 1)},
				{ID: "c", Label: "C", Amount: money.New(-1000, code), Cadence: domain.CadenceYearly, NextDue: day(4, 1)},
				{ID: "miss", Label: "Miss", Amount: money.New(-500, "CHF"), Cadence: domain.CadenceMonthly, NextDue: day(4, 1)},
			})
		})
		if got.Year.Amount != money.New(3000, code) || got.Month.Amount != money.New(250, code) ||
			!slices.Equal(got.Month.Missing, []string{"CHF"}) || !slices.Equal(got.Year.Missing, []string{"CHF"}) {
			t.Fatalf("%s SubscriptionTotal = %+v, want month=250 year=3000 missing=[CHF]", code, got)
		}
	}
}

// TestAccountForecastMatchesTheProvedModel verifies dues.Book.AccountForecast (start/overdrawn,
// lowest day, lowest amount, and ending balance) against single-account kind-0 vectors from Coming.lean.
func TestAccountForecastMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "..", "formal", "lean", "vectors", "coming.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	today := day(3, 18)
	checked := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if f[0] != "0" {
			continue
		}
		accts := strings.Split(f[1], ",")
		if len(accts) != 1 {
			continue // single-account rows map directly to AccountForecast
		}
		startBal := parseComingI64(t, accts[0])
		moveStrs := strings.Split(f[2], ",")
		wantPos, wantOver := parseComingI64(t, f[8]), parseComingI64(t, f[9])
		wantLowIdx, wantLowVal, wantEndVal := int(parseComingI64(t, f[10])), parseComingI64(t, f[11]), parseComingI64(t, f[12])

		fx := home(t)
		kerneltest.Seed(t, fx, kernel.Accounts, account("solo", domain.TypeChecking, usd(startBal)))
		var items []domain.Recurring
		for d, ms := range moveStrs {
			mv := parseComingI64(t, ms)
			if mv == 0 {
				continue
			}
			items = append(items, domain.Recurring{
				ID: fmt.Sprintf("m%d", d), Label: fmt.Sprintf("Move %d", d),
				Amount: usd(mv), Cadence: domain.CadenceYearly,
				NextDue: today.AddDate(0, 0, d), AccountID: "solo",
			})
		}
		if len(items) == 0 {
			continue
		}
		kerneltest.Seed(t, fx, kernel.Recurring, items...)
		got := with(t, fx, func(b dues.Book) (dues.Forecast, error) {
			fc, ok, err := b.AccountForecast("solo", today.AddDate(0, 0, len(moveStrs)-1))
			if err == nil && !ok {
				t.Fatalf("line %d: AccountForecast returned ok=false", lineNo)
			}
			return fc, err
		})
		if got.Start.Amount.Amount != wantPos || got.Overdrawn.Amount.Amount != wantOver ||
			!got.Low.Day.Equal(today.AddDate(0, 0, wantLowIdx)) || got.Low.Amount.Amount != wantLowVal ||
			got.End.Amount != wantEndVal {
			t.Fatalf("line %d: AccountForecast = (start=%d over=%d low=%s/%d end=%d), want (%d %d +%d/%d %d)",
				lineNo, got.Start.Amount.Amount, got.Overdrawn.Amount.Amount,
				got.Low.Day.Format("2006-01-02"), got.Low.Amount.Amount, got.End.Amount,
				wantPos, wantOver, wantLowIdx, wantLowVal, wantEndVal)
		}
		checked++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 10 {
		t.Fatalf("checked only %d single-account AccountForecast vectors, want >= 10", checked)
	}
}
