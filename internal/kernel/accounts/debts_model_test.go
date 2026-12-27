// SPDX-License-Identifier: MIT

package accounts_test

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

// newYear is day 0 of the file.
var newYear = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

func modelNumber(t *testing.T, text string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// modelDebt saves the card of one line the way an earlier version did.
func modelDebt(t *testing.T, f []string) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	var rows []domain.Transaction
	matched, ticks := modelNumber(t, f[0]), false
	for i, raw := range strings.Split(f[1], ";") {
		if raw == "-" {
			break
		}
		p := strings.Split(raw, " ")
		on, amount := newYear.AddDate(0, 0, int(modelNumber(t, p[0]))), modelNumber(t, p[2])
		row := domain.Transaction{ID: fmt.Sprintf("e%d", i), AccountID: "card", Date: on, Desc: "Shop", Amount: usd(amount)}
		switch p[1] {
		case "x":
			row.TransferAccountID, row.TransferGroupID = "bank", "g-"+row.ID
			other := row
			// The card stores what is owed as positive, so both sides have the same sign.
			other.ID, other.AccountID, other.TransferAccountID = row.ID+"-bank", "bank", "card"
			rows = append(rows, other)
		case "s":
			row.Source = domain.TxnSourceScanned
		case "f":
			row.Source = domain.TxnSourceManual
		case "m":
			row.Source, row.Cleared, row.ClearedAt = domain.TxnSourceManual, true, on
			matched, ticks = matched+amount, true
		case "c":
			row.Source, row.ExcludeFromReports, row.BalanceCheckpointAt = domain.TxnSourceManual, true, on
		case "u":
		default:
			t.Fatalf("unknown entry %q", raw)
		}
		rows = append(rows, row)
	}
	fixture, api := oldCard(t, rows...)
	card := record(t, fixture, kernel.Accounts, "card")
	card.OpeningBalance = usd(modelNumber(t, f[0]))
	if ticks {
		card.Reconciliations = []domain.Reconciliation{{StatementDate: newYear.AddDate(0, 0, 74), StatementBalance: usd(-matched), At: newYear.AddDate(0, 0, 75)}}
	}
	kerneltest.Seed(t, fixture, kernel.Accounts, card)
	return fixture, api
}

// modelMonths writes the months of a report as the file has them.
func modelMonths(months []accounts.DebtRepairMonth) string {
	if len(months) == 0 {
		return "-"
	}
	var out []string
	for _, m := range months {
		out = append(out, fmt.Sprintf("%d:%d/%d,%d/%d", int(m.Month.Month())-1, m.EarnedBefore.Amount, m.EarnedAfter.Amount, m.SpentBefore.Amount, m.SpentAfter.Amount))
	}
	return strings.Join(out, ";")
}

// modelQuestion compares what a person is shown before the debt is converted.
func modelQuestion(t *testing.T, row accounts.DebtRepairRow, f []string) {
	t.Helper()
	asked, before, shown, typed := int(modelNumber(t, f[2])), usd(modelNumber(t, f[3])), usd(modelNumber(t, f[4])), usd(modelNumber(t, f[7]))
	if row.Before != before || len(row.Open) != asked {
		t.Errorf("before %v with %d in question, want %v with %d", row.Before, len(row.Open), before, asked)
	}
	if asked == 0 {
		if row.State != accounts.DebtReady || row.After != shown || strconv.Itoa(row.Entries) != f[5] || modelMonths(row.Months) != f[6] {
			t.Errorf("ready: %+v, want %v", row, f[4:7])
		}
		return
	}
	if row.State != accounts.DebtAsks || row.After != before || row.Shown == nil || *row.Shown != shown || row.Typed == nil || *row.Typed != typed || row.Entries != 0 {
		t.Errorf("question: %+v, want %v or %v", row, shown, typed)
	}
}

// TestDebtRepairsMatchTheProvedModel asks about a debt, converts it with each answer and reads the report.
// The file is formal/lean/vectors/debt-repairs.tsv (CashFlux.DebtRepairs).
func TestDebtRepairsMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "debt-repairs.tsv")
	if len(lines) < 100 {
		t.Fatalf("only %d lines", len(lines))
	}
	for i, line := range lines {
		f := strings.Split(line, "\t")
		answers := map[accounts.DebtReading][]string{accounts.DebtAsShown: f[4:7], accounts.DebtAsTyped: f[7:10]}
		if f[2] == "0" {
			answers[accounts.DebtUndecided] = f[4:7]
		}
		for reading, want := range answers {
			t.Run(fmt.Sprintf("line %d %s", i+1, reading), func(t *testing.T) {
				fixture, api := modelDebt(t, f)
				modelQuestion(t, repairs(t, api)["card"], f)
				if f[2] != "0" {
					saved := fixture.Store.Dump()
					if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"}); !slices.Equal(problemCodes(t, err), []string{"reading=" + accounts.ProblemDebtUnclear}) {
						t.Fatalf("without an answer: %v", err)
					}
					if !reflect.DeepEqual(fixture.Store.Dump(), saved) {
						t.Fatal("a refused conversion changed something")
					}
				}
				after := usd(modelNumber(t, want[0]))
				if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: reading, Expected: &after}); err != nil {
					t.Fatal(err)
				}
				row := repairs(t, api)["card"]
				if row.State != accounts.DebtDone || row.Before != usd(modelNumber(t, f[3])) || row.After != after ||
					strconv.Itoa(row.Entries) != want[1] || modelMonths(row.Months) != want[2] || strconv.Itoa(row.Chosen) != f[2] {
					t.Errorf("report: %+v (%s), want %v", row, modelMonths(row.Months), want)
				}
				if now, err := api.Balance(t.Context(), "card"); err != nil || now.Now != after {
					t.Errorf("the account reads %v, %v, want %v", now.Now, err, after)
				}
				// An entry written afterwards has the one sign already and is not on the report.
				if _, err := fixture.Kernel.Do(t.Context(), kernel.Command{Name: "test.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.Create(tx, kernel.Transactions, expense("later", 2, 30_00, func(t *domain.Transaction) { t.Date = newYear.AddDate(0, 0, -9) }))
				}}); err != nil {
					t.Fatal(err)
				}
				if later := repairs(t, api)["card"]; !reflect.DeepEqual(later, row) {
					t.Errorf("after a purchase the report is %+v, want %+v", later, row)
				}
			})
		}
	}
}
