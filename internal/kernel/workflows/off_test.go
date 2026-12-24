// SPDX-License-Identifier: MIT

package workflows_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// Whoever turns a workflow on sees before on which day it starts, also when its last planned day has
// passed. Saving the form with the switch on plans the same day as the switch in the list.
func TestAWorkflowThatIsOffShowsTheDayItWouldStart(t *testing.T) {
	const both = `{"roundUpEnabled":false,"roundUpFromAccountId":"checking","roundUpToAccountId":"savings","roundUpGranularityMinor":100,"roundUpLastPeriod":"2026-02",
		"sweepEnabled":false,"sweepFromAccountId":"checking","sweepToAccountId":"savings","sweepLastPeriod":"2026-02"}`
	start := func(t *testing.T) workflows.API {
		f, api := members(t,
			flow("passed", workflow.TriggerScheduled, off, every(domain.CadenceMonthly, day(time.March, 5)), notify("x")),
			flow("ahead", workflow.TriggerScheduled, off, every(domain.CadenceWeekly, day(time.March, 20)), notify("x")),
			flow("today", workflow.TriggerScheduled, off, every(domain.CadenceWeekly, day(time.March, 18)), notify("x")),
			flow("never", workflow.TriggerScheduled, off, every(domain.CadenceWeekly, time.Time{}), notify("x")),
			flow("31st", workflow.TriggerScheduled, off, every(domain.CadenceMonthly, day(time.January, 31)), notify("x")))
		preferences(t, f, both)
		return api
	}
	for id, want := range map[string]time.Time{
		"passed": day(time.April, 5), "ahead": day(time.March, 20), "today": day(time.March, 18), "never": day(time.March, 25),
		"31st": day(time.March, 31), workflows.RoundUpID: day(time.April, 1), workflows.SpareMoneyID: day(time.April, 1),
	} {
		t.Run(id, func(t *testing.T) {
			api := start(t)
			before := detailsOf(t, api, id)
			if got := before.Draft.Start.FirstDay; !got.Equal(want) || !before.NextDay.IsZero() {
				t.Errorf("while it is off: got %v, want %v", got, want)
			}
			must[kernel.Receipt](t)(api.SetOn(t.Context(), id, true))
			if got := detailsOf(t, api, id).NextDay; !got.Equal(want) {
				t.Errorf("turned on in the list: got %v, want %v", got, want)
			}
			if id == workflows.SpareMoneyID {
				return // It has no form.
			}
			api = start(t)
			form := formOf(t, api, workflows.Seed{WorkflowID: id})
			form.Draft.On = true
			must[kernel.Receipt](t)(api.Edit(t.Context(), workflows.Edit{Draft: form.Draft, Stamp: form.Stamp}))
			if got := detailsOf(t, api, id).NextDay; !form.Draft.Start.FirstDay.Equal(want) || !got.Equal(want) {
				t.Errorf("turned on in the form: it offers %v and plans %v, want %v", form.Draft.Start.FirstDay, got, want)
			}
		})
	}
}

// A schedule for the 31st that is turned on in the form keeps its day after a shorter month.
func TestTurningOnInTheFormKeepsTheDayOfTheMonth(t *testing.T) {
	f, api := members(t, flow("31st", workflow.TriggerScheduled, off, every(domain.CadenceMonthly, day(time.January, 31)), notify("x")))
	f.Clock.Set(at(time.April, 2))
	form := formOf(t, api, workflows.Seed{WorkflowID: "31st"})
	form.Draft.On = true
	must[kernel.Receipt](t)(api.Edit(t.Context(), workflows.Edit{Draft: form.Draft, Stamp: form.Stamp}))
	got := find(t, f, kernel.Workflows, "31st").Trigger
	if !got.NextRun.Equal(day(time.April, 30)) || got.Day != 31 {
		t.Errorf("got %v for day %d", got.NextRun, got.Day)
	}
}
