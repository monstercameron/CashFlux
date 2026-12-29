// SPDX-License-Identifier: MIT

package dues_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// TestWhatTheAppMovesByItselfStays looks at what leaves Checking until March 31 and at its lowest day within ninety days,
// with workflows of all kinds. It is March 18 and Checking has $2,000.
func TestWhatTheAppMovesByItselfStays(t *testing.T) {
	scheduled := func(every domain.RecurringCadence, first time.Time) workflow.Trigger {
		return workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: every, NextRun: first}
	}
	gives := func(to string, amount int64) workflow.Action {
		return workflow.Action{Kind: workflow.ActionTransfer, TransferFromAccountID: "chk", TransferToAccountID: to, TransferAmount: amount, DedupeKey: "wf:w:{period}"}
	}
	monthly := func(first time.Time) workflow.Workflow {
		return workflow.Workflow{ID: "w", Name: "Save", Enabled: true, Trigger: scheduled(domain.CadenceMonthly, first), Actions: []workflow.Action{gives("sav", 100_00)}}
	}
	with20 := func(change func(*workflow.Workflow)) workflow.Workflow {
		w := monthly(day(3, 20))
		change(&w)
		return w
	}
	cardBill := domain.Recurring{ID: "visa", Label: "Visa", Amount: usd(-80_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 25), AccountID: "chk", PaysAccountID: "card"}
	booksItself := cardBill
	booksItself.Autopost = true
	for name, tt := range map[string]struct {
		flow        workflow.Workflow
		run         *workflow.Run
		handled     string
		items       []domain.Recurring
		decided     []domain.Earmark
		month, most int64
	}{
		"each month until June 16":     {flow: monthly(day(3, 20)), month: 100_00, most: 300_00},
		"from next month on":           {flow: monthly(day(4, 2)), month: 0, most: 300_00},
		"a turn that is late is today": {flow: monthly(day(3, 10)), month: 100_00, most: 400_00},
		"it was moved this month": {flow: monthly(day(3, 20)), month: 0, most: 200_00,
			run: &workflow.Run{ID: "r", WorkflowID: "w", Effects: []workflow.Effect{{Kind: workflow.ActionTransfer, DedupeKey: "wf:w:2026-03", State: workflow.EffectDone}}}},
		"somebody took this turn back": {flow: monthly(day(3, 18)), handled: "2026-03-18 2026-03-18", month: 0, most: 200_00},
		"each week":                    {flow: with20(func(w *workflow.Workflow) { w.Trigger.Cadence = domain.CadenceWeekly }), month: 200_00, most: 1300_00},
		"it is off":                    {flow: with20(func(w *workflow.Workflow) { w.Enabled = false })},
		"with a condition":             {flow: with20(func(w *workflow.Workflow) { w.Condition = "net_worth > 1" })},
		"it waits for somebody":        {flow: with20(func(w *workflow.Workflow) { w.Trigger = workflow.Trigger{Kind: workflow.TriggerManual} })},
		"the account is gone":          {flow: with20(func(w *workflow.Workflow) { w.Actions = append(w.Actions, gives("gone", 1_00)) })},
		"two at once":                  {flow: with20(func(w *workflow.Workflow) { w.Actions = append(w.Actions, gives("own", 5_00)) }), month: 105_00, most: 315_00},
		"into the account": {flow: with20(func(w *workflow.Workflow) {
			w.Actions[0].TransferFromAccountID, w.Actions[0].TransferToAccountID = "sav", "chk"
		})},
		"with each bill": {flow: with20(func(w *workflow.Workflow) {
			w.Trigger = workflow.Trigger{Kind: workflow.TriggerBillDue}
			w.Actions[0].DedupeKey = ""
		}),
			items: []domain.Recurring{item("gym", usd(-30_00), domain.CadenceMonthly, day(3, 25), "chk")}, month: 130_00, most: 390_00},
		"it pays the bill of a card": {flow: with20(func(w *workflow.Workflow) { w.Actions[0].TransferToAccountID = "card" }), items: []domain.Recurring{cardBill}, month: 100_00, most: 300_00},
		// $300 is owed on the card. After $100, $80 and $100 the bill of April books the last $20 and that of May nothing.
		"a bill that books itself is paid too": {flow: with20(func(w *workflow.Workflow) { w.Actions[0].TransferToAccountID = "card" }), items: []domain.Recurring{booksItself}, month: 180_00, most: 400_00},
		"it pays a part of the bill":           {flow: with20(func(w *workflow.Workflow) { w.Actions[0] = gives("card", 50_00) }), items: []domain.Recurring{cardBill}, month: 80_00, most: 240_00},
		"it does what was decided on Allocate": {flow: monthly(day(3, 20)), decided: []domain.Earmark{{ID: "e", FromID: "chk", DestinationID: "sav", DestinationKind: domain.EarmarkKindAccount, Amount: usd(100_00), Currency: "USD", CreatedAt: day(3, 18)}}, month: 100_00, most: 300_00},
	} {
		t.Run(name, func(t *testing.T) {
			fx := home(t)
			kerneltest.Seed(t, fx, kernel.Workflows, tt.flow)
			kerneltest.Seed(t, fx, kernel.Recurring, tt.items...)
			if tt.run != nil {
				kerneltest.Seed(t, fx, kernel.WorkflowRuns, *tt.run)
			}
			if tt.handled != "" {
				if _, err := fx.Do(t.Context(), kernel.Command{Name: "test.handled", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.SetValue(tx, kernel.Values, workflow.HandledKey+"w", tt.handled)
				}}); err != nil {
					t.Fatal(err)
				}
			}
			leaves := with(t, fx, func(b dues.Book) (map[string]dues.Leaving, error) { return b.LeavingThisMonth(tt.decided) })
			if total, err := leaves["chk"].Total(); err != nil || total != usd(tt.month) {
				t.Errorf("%v leaves this month, want %v (%v)", total, usd(tt.month), err)
			}
			held := with(t, fx, func(b dues.Book) (dues.Held, error) {
				chk, _ := b.Account("chk")
				return b.HeldIn(chk, nil, tt.decided)
			})
			if held.Coming != tt.most {
				t.Errorf("%d stays for what is still to come, want %d", held.Coming, tt.most)
			}
		})
	}
}
