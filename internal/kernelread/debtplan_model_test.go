// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var debtPagesCurrencies = []string{"BHD", "CLP", "COP", "EUR", "GBP", "JPY", "KWD", "USD", "ZZZ"}

var debtPagesFX = map[string]float64{
	"CLP": 0.001,
	"COP": 0.00001,
	"EUR": 1.13,
	"JPY": 0.0067,
	"KWD": 3.25,
}

func debtPagesOutside(code int64) kernelread.Outside {
	switch code {
	case 0:
		return kernelread.InPlan
	case 1:
		return kernelread.LeftOut
	case 4:
		return kernelread.Chosen
	case 9:
		return kernelread.NoExchange
	default:
		return kernelread.Outside("unknown")
	}
}

func debtPagesHousehold(t *testing.T, accounts ...domain.Account) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	saveDebts(t, f, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(debtPagesFX)})
	})
	return f
}

func dueDateForDay(dueDay int) time.Time {
	if dueDay > 20 {
		return bills.NextDue(dueDay, june(20))
	}
	return bills.NextDue(dueDay, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC))
}

func parseTSVRow(t *testing.T, file string, lineNo int, line string, wantFields int) []int64 {
	t.Helper()
	parts := strings.Split(strings.TrimSpace(line), "\t")
	if len(parts) != wantFields {
		t.Fatalf("%s line %d has %d fields, want %d", file, lineNo, len(parts), wantFields)
	}
	v := make([]int64, wantFields)
	for j, s := range parts {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("%s line %d col %d (%q): %v", file, lineNo, j+1, s, err)
		}
		v[j] = n
	}
	return v
}

// TestPaidAheadMatchesTheProvedModel compares Debts.PlannedDebts against the proved paid-ahead
// definitions in formal/lean/CashFlux/Debt.lean (debt-paid-ahead.tsv) and
// formal/lean/CashFlux/DebtPages.lean (debt-pages-ahead.tsv), including Finding 1's two examples,
// JPY/KWD/COP currencies, missing exchange rates, day 31 due dates, and large amounts.
func TestPaidAheadMatchesTheProvedModel(t *testing.T) {
	t.Run("Debt", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-paid-ahead.tsv"))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) < 200 {
			t.Fatalf("debt-paid-ahead.tsv has only %d lines, want >= 200", len(lines))
		}
		apr, yes := 6.0, true
		for i, line := range lines {
			v := parseTSVRow(t, "debt-paid-ahead.tsv", i+1, line, 5)
			payment, includes, found, done, want := v[0], v[1], v[2], v[3] == 1, v[4]
			least := payment + includes
			balance := least*12 + found + 1000_00
			loan := domain.Account{
				ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeMortgage,
				Currency: "USD", OpeningBalance: money.New(-balance, "USD"), InterestRateAPR: &apr,
				MinPayment: money.New(least, "USD"), DueDayOfMonth: 25, IncludeInPayoff: &yes,
			}
			if includes > 0 {
				inc := money.New(includes, "USD")
				loan.PaymentIncludes = &inc
			}
			chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(balance, "USD")}
			f := debtHousehold(t, loan, chk)
			seedPaymentState(t, f, "loan", "chk", "USD", june(25), least, found, done)
			planned, err := readDebts(t, f).PlannedDebts()
			if err != nil {
				t.Fatalf("line %d: PlannedDebts: %v", i+1, err)
			}
			if len(planned) != 1 || planned[0].Outside != kernelread.InPlan {
				t.Fatalf("line %d: got %+v, want 1 debt in plan", i+1, planned)
			}
			if planned[0].Ahead != want {
				t.Errorf("line %d (payment=%d includes=%d found=%d done=%v): Ahead = %d, want %d",
					i+1, payment, includes, found, done, planned[0].Ahead, want)
			}
		}
	})

	t.Run("DebtPages", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-pages-ahead.tsv"))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) < 150 {
			t.Fatalf("debt-pages-ahead.tsv has only %d lines, want >= 150", len(lines))
		}
		yes := true
		for i, line := range lines {
			v := parseTSVRow(t, "debt-pages-ahead.tsv", i+1, line, 18)
			cur := debtPagesCurrencies[v[0]]
			dueDay, owed, aprBps, payment, includes, found, done := int(v[1]), v[2], v[3], v[4], v[5], v[6], v[7] == 1
			wantOut, wantAhead, wantBal, wantMin, wantBaseAhead := debtPagesOutside(v[12]), v[13], v[14], v[15], v[16]
			least := payment + includes
			apr := float64(aprBps) / 100
			loan := domain.Account{
				ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeMortgage,
				Currency: cur, OpeningBalance: money.New(-(owed + found), cur), InterestRateAPR: &apr,
				MinPayment: money.New(least, cur), DueDayOfMonth: dueDay, IncludeInPayoff: &yes,
			}
			if includes > 0 {
				inc := money.New(includes, cur)
				loan.PaymentIncludes = &inc
			}
			chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: cur, OpeningBalance: money.New(owed+found+least, cur)}
			f := debtPagesHousehold(t, loan, chk)
			seedPaymentState(t, f, "loan", "chk", cur, dueDateForDay(dueDay), least, found, done)
			planned, err := readDebts(t, f).PlannedDebts()
			if err != nil {
				t.Fatalf("line %d: PlannedDebts: %v", i+1, err)
			}
			if len(planned) != 1 {
				t.Fatalf("line %d: got %d planned debts, want 1", i+1, len(planned))
			}
			got := planned[0]
			if got.Outside != wantOut {
				t.Fatalf("line %d (%s): Outside = %q, want %q", i+1, cur, got.Outside, wantOut)
			}
			if wantOut == kernelread.InPlan {
				if got.Ahead != wantAhead || got.InBase.Balance != wantBal || got.InBase.MinPayment != wantMin || got.InBase.Ahead != wantBaseAhead {
					t.Errorf("line %d (%s pay=%d inc=%d found=%d done=%v): got (ahead=%d bal=%d min=%d baseAhead=%d), want (%d %d %d %d)",
						i+1, cur, payment, includes, found, done, got.Ahead, got.InBase.Balance, got.InBase.MinPayment, got.InBase.Ahead,
						wantAhead, wantBal, wantMin, wantBaseAhead)
				}
			} else if got.InBase.Balance != 0 || got.InBase.MinPayment != 0 || got.InBase.Ahead != 0 {
				t.Errorf("line %d (%s): non-planned debt has non-zero InBase %+v", i+1, cur, got.InBase)
			}
		}
	})
}

func seedPaymentState(t *testing.T, f *kerneltest.Fixture, loanID, chkID, cur string, due time.Time, least, found int64, done bool) {
	t.Helper()
	if found > 0 {
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "p-out", AccountID: chkID, Date: june(18), Amount: money.New(-found, cur), TransferAccountID: loanID, TransferGroupID: "p"},
			domain.Transaction{ID: "p-in", AccountID: loanID, Date: june(18), Amount: money.New(found, cur), TransferAccountID: chkID, TransferGroupID: "p"})
	}
	if done && found < least {
		paidMap, err := json.Marshal(map[string]int64{domain.OccurrenceKey(loanID, due): least})
		if err != nil {
			t.Fatal(err)
		}
		f.Store.Write(t, "appkv", bills.PaidKey, string(paidMap))
	}
	if !done && found >= least {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "auto", Label: "Loan payment", AccountID: chkID, Amount: money.New(-least, cur),
			Cadence: domain.CadenceMonthly, NextDue: due, Autopost: true,
		})
	}
}

// TestDebtTotalMissingRatesMatchTheProvedModel compares Debts.AddTo against
// CashFlux.DebtPages.totalDebts via formal/lean/vectors/debt-pages-misc.tsv (kind 0).
func TestDebtTotalMissingRatesMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-pages-misc.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	f := debtPagesHousehold(t)
	debts := readDebts(t, f)
	checked := 0
	for i, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) == 0 || parts[0] != "0" {
			continue
		}
		v := parseTSVRow(t, "debt-pages-misc.tsv", i+1, line, 18)
		total := kernel.Total{Amount: money.Zero("USD")}
		for k := range 3 {
			outCode, known, owed, curIdx := v[1+4*k], v[2+4*k] == 1, v[3+4*k], v[4+4*k]
			if debtPagesOutside(outCode) == kernelread.LeftOut || !known {
				continue
			}
			if err := debts.AddTo(&total, money.New(owed, debtPagesCurrencies[curIdx])); err != nil {
				t.Fatalf("line %d item %d: AddTo: %v", i+1, k, err)
			}
		}
		wantAmt, wantMissCount := v[13], int(v[14])
		var wantMissing []string
		for k := range wantMissCount {
			wantMissing = append(wantMissing, debtPagesCurrencies[v[15+k]])
		}
		if total.Amount.Amount != wantAmt || !slices.Equal(total.Missing, wantMissing) {
			t.Errorf("line %d: got (amount=%d missing=%v), want (%d %v)",
				i+1, total.Amount.Amount, total.Missing, wantAmt, wantMissing)
		}
		checked++
	}
	if checked < 40 {
		t.Fatalf("checked only %d kind-0 vectors, want >= 40", checked)
	}
}
