// SPDX-License-Identifier: MIT

package dues_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// TestWorkflowStopMatchesTheProvedModel compares dues.Book.started (bill-triggered workflows
// stopping once a debt is paid off) against CashFlux.DaysAhead.startedDebt.
func TestWorkflowStopMatchesTheProvedModel(t *testing.T) {
	checked, dropped := 0, 0
	for i, line := range leanvectors.Lines(t, "days-ahead.tsv") {
		f := strings.Split(line, "\t")
		if len(f) == 0 || f[0] != "2" {
			continue
		}
		if len(f) != 7 {
			t.Fatalf("line %d: got %d fields, want 7", i+1, len(f))
		}
		owed := parseComingI64(t, f[1])
		autoAsk := parseComingI64(t, f[2])
		wfAmt := parseComingI64(t, f[3])
		schedAmt := parseComingI64(t, f[4])
		wantMonths := strings.Fields(f[5])
		wantBills := strings.Fields(f[6])

		fx := home(t)
		chk := account("wchk", domain.TypeChecking, usd(500_000_00))
		card := account("wcard", domain.TypeCreditCard, usd(-owed))
		card.LiabilitySign = domain.LiabilityNegativeOwed
		kerneltest.Seed(t, fx, kernel.Accounts, chk, card)

		bill := domain.Recurring{
			ID: "auto-card", Label: "Auto Card", Amount: usd(-autoAsk),
			Cadence: domain.CadenceMonthly, NextDue: day(4, 5),
			AccountID: "wchk", PaysAccountID: "wcard", Autopost: true,
		}
		kerneltest.Seed(t, fx, kernel.Recurring, bill)
		kerneltest.Seed(t, fx, kernel.Workflows, workflow.Workflow{
			ID: "wf-bill", Name: "After Bill", Enabled: true,
			Trigger: workflow.Trigger{Kind: workflow.TriggerBillDue},
			Actions: []workflow.Action{{
				Kind: workflow.ActionTransfer, TransferFromAccountID: "wchk",
				TransferToAccountID: "wcard", TransferAmount: wfAmt,
			}},
		})
		if schedAmt > 0 {
			kerneltest.Seed(t, fx, kernel.Workflows, workflow.Workflow{
				ID: "wf-sched", Name: "Monthly Extra", Enabled: true,
				Trigger: workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: domain.CadenceMonthly, NextRun: day(4, 1)},
				Actions: []workflow.Action{{
					Kind: workflow.ActionTransfer, TransferFromAccountID: "wchk",
					TransferToAccountID: "wcard", TransferAmount: schedAmt, DedupeKey: "wf:s:{period}",
				}},
			})
		}

		// Compare total leaving checking over 5 months (Apr..Aug, 2026-08-25) against the proved model.
		// Checking starts at $500,000; every surviving autopost bill, bill-triggered move, and
		// scheduled move leaves wchk on its exact day.
		until := time.Date(2026, time.August, 25, 0, 0, 0, 0, time.UTC)
		got := with(t, fx, func(b dues.Book) (dues.Forecast, error) {
			f, _, err := b.AccountForecast("wchk", until)
			return f, err
		})
		var wantOut int64
		for _, s := range wantBills {
			wantOut += parseComingI64(t, s)
		}
		wantOut += int64(len(wantMonths)) * wfAmt
		wantOut += 5 * schedAmt
		gotEnd := got.Days[len(got.Days)-1].Amount.Amount
		wantEnd := int64(500_000_00) - wantOut
		if gotEnd != wantEnd {
			t.Errorf("line %d (owed=%d auto=%d wf=%d sched=%d): checking ends at %d, proved %d (wfMonths=%v bills=%v)",
				i+1, owed, autoAsk, wfAmt, schedAmt, gotEnd, wantEnd, wantMonths, wantBills)
		}
		// Check each month's bill day (5th of Apr..Aug) individually via day-over-day drop on wchk.
		for m := 1; m <= 5; m++ {
			billDay := time.Date(2026, time.Month(3+m), 5, 0, 0, 0, 0, time.UTC)
			var prevBal, dayBal int64
			for _, pt := range got.Days {
				if pt.Day.Equal(billDay.AddDate(0, 0, -1)) {
					prevBal = pt.Amount.Amount
				}
				if pt.Day.Equal(billDay) {
					dayBal = pt.Amount.Amount
				}
			}
			gotDrop := prevBal - dayBal
			wantDrop := parseComingI64(t, wantBills[m-1])
			for _, wm := range wantMonths {
				if wm == fmt.Sprint(m) {
					wantDrop += wfAmt
				}
			}
			if gotDrop != wantDrop {
				t.Errorf("line %d month %d: checking drops by %d on %s, proved %d",
					i+1, m, gotDrop, billDay.Format("2006-01-02"), wantDrop)
			}
		}
		if len(wantMonths) < 5 {
			dropped++
		}
		checked++
	}
	if checked < 100 || dropped < 50 {
		t.Fatalf("checked %d workflow vectors (%d stopped early)", checked, dropped)
	}
}
