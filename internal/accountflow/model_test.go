// SPDX-License-Identifier: MIT

package accountflow

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestTheFlowMatchesTheProvedModel compares the flow of an account with CashFlux.AccountFlow, of which is proved that the
// figures and what is in none of them lead from the balance at the start to the one at the end.
func TestTheFlowMatchesTheProvedModel(t *testing.T) {
	account := domain.Account{ID: "a", Currency: "USD"}
	number := func(text string) int64 {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	on := func(text string) time.Time { return time.Date(2026, 1, 20+int(number(text)), 0, 0, 0, 0, time.UTC) }
	moved := 0
	for i, line := range leanvectors.Lines(t, "account-flow.tsv") {
		fields := strings.Split(line, "\t")
		if len(fields) != 9 {
			t.Fatalf("line %d has %d fields", i+1, len(fields))
		}
		rows := []domain.Transaction{{ID: "elsewhere", AccountID: "b", Date: on(fields[0]), Amount: money.New(5, "USD")}}
		hidden := int64(0) // what is left out of reports and corrects nothing, for which the flow has only a number
		for k, text := range strings.Fields(fields[2]) {
			e := strings.Split(text, ":")
			row := domain.Transaction{ID: fmt.Sprint("t", k), AccountID: "a", Date: on(e[0]), Amount: money.New(number(e[1]), "USD"), ExcludeFromReports: e[3] == "1"}
			if e[2] == "1" {
				row.TransferAccountID = "b"
			}
			if e[4] == "1" { // both ways to make a balance right
				if row.BalanceCheckpointAt = row.Date; k%2 == 0 {
					row.BalanceCheckpointAt, row.ID = time.Time{}, domain.AdjustmentPrefix+row.ID
				}
			}
			if e[2] == "0" && e[3] == "1" && e[4] == "0" && !row.Date.Before(on(fields[0])) && row.Date.Before(on(fields[1])) {
				hidden += row.Amount.Amount
			}
			rows = append(rows, row)
		}
		got, err := PeriodFlowChecked(account, rows, on(fields[0]), on(fields[1]))
		if err != nil {
			t.Fatal(err)
		}
		says := fmt.Sprint(got.In.Amount, got.Out.Amount, got.Brought.Amount, got.Took.Amount, got.LeftOut)
		if want := fmt.Sprint(number(fields[3]), number(fields[4]), number(fields[5]), number(fields[6]), number(fields[7])); says != want {
			t.Errorf("line %d: %s, proved %s", i+1, says, want)
		}
		if rest := number(fields[8]); got.Corrected.Amount+hidden != rest {
			t.Errorf("line %d: corrections of %d and %d left out of reports, proved %d in all", i+1, got.Corrected.Amount, hidden, rest)
		}
		if got.Net.Amount != got.In.Amount-got.Out.Amount || got.Transfer.Amount != got.Brought.Amount-got.Took.Amount {
			t.Errorf("line %d: %+v does not add up", i+1, got)
		}
		if got.Brought.Amount > 0 && got.Out.Amount > 0 {
			moved++
		}
	}
	if moved < 20 {
		t.Errorf("only %d lines have a transfer next to a payment", moved)
	}
}
