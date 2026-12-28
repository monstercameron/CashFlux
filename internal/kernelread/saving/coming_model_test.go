// SPDX-License-Identifier: MIT

package saving_test

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
)

func parseCSVInt64(t *testing.T, raw string) []int64 {
	t.Helper()
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]int64, len(parts))
	for i, p := range parts {
		out[i] = parseI64(t, p)
	}
	return out
}

func parseI64(t *testing.T, raw string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", raw, err)
	}
	return v
}

type dailyCase struct {
	accts, moves                                []int64
	paydayDays                                  int
	keep, aside, goalAsk, planned               int64
	wantPos, wantOver, wantLowVal, wantEndVal   int64
	wantLowIdx, wantLimDay                      int
	wantState                                   saving.DailyState
	wantAmt, wantShort, wantFGFree, wantFGSpend int64
}

func parseDailyCase(t *testing.T, f []string) dailyCase {
	t.Helper()
	return dailyCase{
		accts: parseCSVInt64(t, f[1]), moves: parseCSVInt64(t, f[2]),
		paydayDays: int(parseI64(t, f[3])),
		keep:       parseI64(t, f[4]), aside: parseI64(t, f[5]), goalAsk: parseI64(t, f[6]), planned: parseI64(t, f[7]),
		wantPos: parseI64(t, f[8]), wantOver: parseI64(t, f[9]),
		wantLowIdx: int(parseI64(t, f[10])), wantLowVal: parseI64(t, f[11]), wantEndVal: parseI64(t, f[12]),
		wantState: saving.DailyState(f[13]), wantAmt: parseI64(t, f[14]), wantLimDay: int(parseI64(t, f[15])),
		wantShort: parseI64(t, f[16]), wantFGFree: parseI64(t, f[17]), wantFGSpend: parseI64(t, f[18]),
	}
}

func seedDailyFixture(t *testing.T, c dailyCase, withMoves bool) *kerneltest.Fixture {
	t.Helper()
	today := day(3, 18)
	accs := make([]domain.Account, 0, len(c.accts)+1)
	for i, bal := range c.accts {
		accs = append(accs, account(fmt.Sprintf("a%d", i), domain.TypeChecking, usd(bal)))
	}
	accs = append(accs, account("inv", domain.TypeInvestment, usd(0)))
	fx := home(t, accs...)
	if withMoves {
		seedDailyMoves(t, fx, c.moves, c.paydayDays)
	}
	var gs []domain.Goal
	if c.aside > 0 {
		gs = append(gs, domain.Goal{
			ID: "g-aside", Name: "Aside", TargetAmount: usd(c.aside + 1_000_000),
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Allocations: []domain.GoalAllocation{{AccountID: "a0", Amount: usd(c.aside)}},
		})
	}
	if c.goalAsk > 0 {
		gs = append(gs, domain.Goal{
			ID: "g-ask", Name: "Ask", TargetAmount: usd(c.goalAsk + 1_000_000),
			MonthlyContribution: usd(c.goalAsk), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		})
	}
	if len(gs) > 0 {
		kerneltest.Seed(t, fx, kernel.Goals, gs...)
	}
	if c.planned > 0 && c.accts[0] >= 0 {
		arrives := usd(c.planned)
		kerneltest.Seed(t, fx, kernel.Earmarks, domain.Earmark{
			ID: "e0", FromID: "a0", DestinationID: "inv", DestinationKind: domain.EarmarkKindAccount,
			Amount: usd(c.planned), Currency: "USD", Arrives: &arrives, CreatedAt: today,
		})
	}
	if c.keep > 0 {
		fx.Store.Write(t, "appkv", bills.KeepKey, fmt.Sprintf(`{"Amount":%d,"Currency":"USD"}`, c.keep))
	}
	return fx
}

func seedDailyMoves(t *testing.T, fx *kerneltest.Fixture, moves []int64, paydayDays int) {
	t.Helper()
	today := day(3, 18)
	var items []domain.Recurring
	for d, mv := range moves {
		dueDay := today.AddDate(0, 0, d)
		if d == paydayDays {
			if mv > 0 {
				items = append(items, domain.Recurring{ID: "payday", Label: "Paycheck", Amount: usd(mv), Cadence: domain.CadenceYearly, NextDue: dueDay, AccountID: "a0"})
			} else {
				const pay = 1_000_000
				items = append(items,
					domain.Recurring{ID: "payday", Label: "Paycheck", Amount: usd(pay), Cadence: domain.CadenceYearly, NextDue: dueDay, AccountID: "a0"},
					domain.Recurring{ID: "payday-bill", Label: "Payday Bill", Amount: usd(mv - pay), Cadence: domain.CadenceYearly, NextDue: dueDay, AccountID: "a0"},
				)
			}
			continue
		}
		if mv != 0 {
			items = append(items, domain.Recurring{ID: fmt.Sprintf("m%d", d), Label: fmt.Sprintf("Move %d", d), Amount: usd(mv), Cadence: domain.CadenceYearly, NextDue: dueDay, AccountID: "a0"})
		}
	}
	kerneltest.Seed(t, fx, kernel.Recurring, items...)
}

// TestDailyMatchesTheProvedModel checks saving.Book.Forecast, saving.Book.Daily (including
// Daily.most and Trouble), and saving.Book.FreeForGoals against every kind-0 vector generated
// from formal/lean/CashFlux/Coming.lean.
func TestDailyMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "..", "formal", "lean", "vectors", "coming.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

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
		if len(f) != 19 {
			t.Fatalf("line %d: got %d fields, want 19", lineNo, len(f))
		}
		checkDailyVector(t, lineNo, parseDailyCase(t, f))
		checked++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 120 {
		t.Fatalf("checked only %d daily vectors, want >= 120", checked)
	}
}

func checkDailyVector(t *testing.T, lineNo int, c dailyCase) {
	t.Helper()
	today := day(3, 18)
	b := read(t, seedDailyFixture(t, c, true))
	fc, err := b.Forecast(today.AddDate(0, 0, len(c.moves)-1))
	if err != nil {
		t.Fatalf("line %d: Forecast: %v", lineNo, err)
	}
	if fc.Start.Amount.Amount != c.wantPos || fc.Overdrawn.Amount.Amount != c.wantOver ||
		!fc.Low.Day.Equal(today.AddDate(0, 0, c.wantLowIdx)) || fc.Low.Amount.Amount != c.wantLowVal ||
		fc.End.Amount != c.wantEndVal {
		t.Fatalf("line %d: Forecast = (pos=%d over=%d low=%s/%d end=%d), want (%d %d +%d/%d %d)",
			lineNo, fc.Start.Amount.Amount, fc.Overdrawn.Amount.Amount,
			fc.Low.Day.Format("2006-01-02"), fc.Low.Amount.Amount, fc.End.Amount,
			c.wantPos, c.wantOver, c.wantLowIdx, c.wantLowVal, c.wantEndVal)
	}
	if c.accts[0] < c.aside || (c.planned > 0 && c.accts[0] < 0) {
		return
	}
	got, err := b.Daily(fc)
	if err != nil || got == nil {
		t.Fatalf("line %d: Daily = (%v, %v)", lineNo, got, err)
	}
	if got.State != c.wantState || got.Amount.Amount != c.wantAmt || !got.Day.Equal(today.AddDate(0, 0, c.wantLimDay)) {
		t.Fatalf("line %d: Daily = (state=%s amt=%d day=%s), want (%s %d +%d)",
			lineNo, got.State, got.Amount.Amount, got.Day.Format("2006-01-02"), c.wantState, c.wantAmt, c.wantLimDay)
	}
	if c.wantState == saving.DailyShort {
		if got.Short == nil || got.Short.Amount != c.wantShort {
			t.Fatalf("line %d: Daily.Short = %v, want %d", lineNo, got.Short, c.wantShort)
		}
	} else if got.Short != nil {
		t.Fatalf("line %d: unexpected Daily.Short = %v", lineNo, got.Short)
	}
	gotFree, gotSpend, err := read(t, seedDailyFixture(t, c, false)).FreeForGoals(saving.View{})
	if err != nil || gotFree.Amount.Amount != c.wantFGFree || gotSpend.Amount.Amount != c.wantFGSpend {
		t.Fatalf("line %d: FreeForGoals = (%v %v %v), want (%d %d)", lineNo, gotFree, gotSpend, err, c.wantFGFree, c.wantFGSpend)
	}
}

// TestDailyEdgeScenarios exercises the table-2 "No" inputs end-to-end: bill on payday, income today,
// goals above cash, missing exchange rate, 0-decimal JPY and 3-decimal KWD base currencies.
func TestDailyEdgeScenarios(t *testing.T) {
	today := day(3, 18)
	t.Run("missing rate in forecast and goals", func(t *testing.T) {
		fx := home(t, account("chk", domain.TypeChecking, usd(100000)), account("chf", domain.TypeSavings, in("CHF", 5000)))
		kerneltest.Seed(t, fx, kernel.Recurring,
			domain.Recurring{ID: "pay", Label: "Pay", Amount: usd(200000), Cadence: domain.CadenceMonthly, NextDue: day(3, 28), AccountID: "chk"},
			domain.Recurring{ID: "jpybill", Label: "Tokyo", Amount: in("JPY", -5000), Cadence: domain.CadenceMonthly, NextDue: day(3, 25), AccountID: "chk"},
		)
		kerneltest.Seed(t, fx, kernel.Goals, domain.Goal{
			ID: "g-krw", Name: "Korea", TargetAmount: in("KRW", 500000), MonthlyContribution: in("KRW", 10000),
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		})
		b := read(t, fx)
		fc, err := b.Forecast(day(3, 31))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(fc.Start.Missing, []string{"CHF"}) || !slices.Equal(fc.Out.Missing, []string{"JPY"}) {
			t.Fatalf("Forecast missing start=%v out=%v, want [CHF] and [JPY]", fc.Start.Missing, fc.Out.Missing)
		}
		d, err := b.Daily(fc)
		if err != nil || d == nil || !slices.Equal(d.Missing, []string{"KRW"}) {
			t.Fatalf("Daily = (%+v, %v), want Missing=[KRW]", d, err)
		}
	})
	for _, tc := range []struct {
		code       string
		cash, bill int64
		wantDaily  int64
	}{
		{"JPY", 100_000, -40_000, 6_000},
		{"KWD", 1_000_000, -400_000, 60_000},
	} {
		t.Run("currency_"+tc.code, func(t *testing.T) {
			fx := kerneltest.New(t)
			if _, err := fx.Do(t.Context(), kernel.Command{Name: "test.base", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				h, err := kernel.Settings(tx)
				if err != nil {
					return err
				}
				h.BaseCurrency, h.FXRates = tc.code, currency.Quotes(nil)
				return kernel.PutSettings(tx, h)
			}}); err != nil {
				t.Fatal(err)
			}
			kerneltest.Seed(t, fx, kernel.Accounts, account("chk", domain.TypeChecking, in(tc.code, tc.cash)))
			kerneltest.Seed(t, fx, kernel.Recurring,
				domain.Recurring{ID: "b", Label: "Rent", Amount: in(tc.code, tc.bill), Cadence: domain.CadenceMonthly, NextDue: day(3, 22), AccountID: "chk"},
				domain.Recurring{ID: "p", Label: "Pay", Amount: in(tc.code, tc.cash), Cadence: domain.CadenceMonthly, NextDue: day(3, 28), AccountID: "chk"},
			)
			b := read(t, fx)
			fc, err := b.Forecast(day(3, 31))
			if err != nil {
				t.Fatal(err)
			}
			d, err := b.Daily(fc)
			if err != nil || d == nil || d.State != saving.DailyFree || d.Amount != in(tc.code, tc.wantDaily) || !d.Day.Equal(today.AddDate(0, 0, 9)) {
				t.Fatalf("%s Daily = (%+v, %v), want free %d on +9", tc.code, d, err, tc.wantDaily)
			}
		})
	}
}
