// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func onDay(day int) time.Time { return time.Date(2026, time.July, day, 0, 0, 0, 0, time.UTC) }

// someFlows remembers what was asked of it. It has one workflow that is on and one that is off.
type someFlows struct {
	workflows.API
	did   noted[string]
	added noted[workflows.Draft]
	none  bool
	// leftOut are the months that the round-up names.
	leftOut []time.Time
}

var reminder = workflows.Draft{
	ID: "tidy", Name: "Tidy up", On: true, Start: workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Monthly, FirstDay: onDay(20)},
	Actions: []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "Compare the accounts"}},
}

func (s *someFlows) Page(context.Context) (workflows.Page, error) {
	if s.none {
		return workflows.Page{Today: onDay(14), CanEdit: true}, nil
	}
	tidy := workflows.Row{ID: "tidy", Name: "Tidy up", On: true, Start: reminder.Start, NextDay: onDay(20), LastDay: onDay(13), CanRun: true}
	return workflows.Page{
		Today: onDay(14), CanEdit: true, On: []workflows.Row{tidy}, Next: &tidy,
		Off:    []workflows.Row{{ID: workflows.RoundUpID, Start: workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Monthly}}},
		Failed: []workflows.Failure{{ID: "tidy", Name: "Tidy up", Day: onDay(13), Reason: workflows.ProblemOff}},
	}, nil
}

func (s *someFlows) run(state workflows.State) workflows.Run {
	return workflows.Run{WorkflowID: "tidy", Name: "Tidy up", Day: onDay(13), Matched: true, Done: 1, Effects: []workflows.Effect{{Action: reminder.Actions[0], State: state}}}
}

func (s *someFlows) Workflow(_ context.Context, id string) (workflows.Details, error) {
	if id == workflows.RoundUpID && s.leftOut != nil {
		return workflows.Details{Row: workflows.Row{ID: id, On: true, NextDay: onDay(20)}, Today: onDay(14), LeftOut: s.leftOut}, nil
	}
	if id != "tidy" {
		return workflows.Details{}, kernel.ErrNotFound
	}
	did := s.run(workflows.Done)
	did.ID = "run"
	return workflows.Details{
		Row: workflows.Row{ID: id, Name: "Tidy up", On: true, Start: reminder.Start, NextDay: onDay(20), CanRun: true}, Today: onDay(14), CanEdit: true,
		Draft: reminder, Now: s.run(workflows.Would), Last: []workflows.Run{did},
	}, nil
}

func (s *someFlows) Runs(context.Context, int) (workflows.Runs, error) {
	if s.none {
		return workflows.Runs{Today: onDay(14)}, nil
	}
	did := s.run(workflows.Done)
	did.ID = "run"
	return workflows.Runs{Today: onDay(14), Runs: []workflows.Run{did}, More: true}, nil
}

func (s *someFlows) Form(_ context.Context, seed workflows.Seed) (workflows.Form, error) {
	form := workflows.Form{
		Draft: workflows.Draft{ID: "new", On: true, Start: workflows.Start{Kind: workflows.StartManual}}, CanEdit: true, Currency: "USD",
		Ready:    []string{workflows.RoundUpID, "big-charge-review", "budget-over-task"},
		Accounts: []workflows.Choice{{ID: "a", Name: "Checking", Currency: "USD"}, {ID: "b", Name: "Savings", Currency: "USD"}},
		Figures:  []workflows.Compared{{Name: "txn_abs", Title: "Size of the payment", Kind: workflows.Amount, OfTransaction: true}},
	}
	switch {
	case seed.WorkflowID == "tidy":
		form.Draft = reminder
	case seed.WorkflowID != "":
		return form, kernel.ErrNotFound
	case seed.ReadyID == workflows.RoundUpID:
		form.Draft.ID = workflows.RoundUpID
		form.Draft.Start = workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Monthly, FirstDay: onDay(31)}
		form.Draft.Actions = []workflows.Action{{Kind: workflows.ActionRoundUp, FromAccountID: "a", ToAccountID: "b", Step: 5}}
	case seed.ReadyID == "big-charge-review":
		limit := money.New(50000, "USD")
		form.Draft.Start.Kind = workflows.StartTxnAdded
		form.Draft.Only = &workflows.Clause{Name: "txn_abs", Is: workflows.More, Amount: &limit}
		form.Draft.Actions = []workflows.Action{{Kind: workflows.ActionFlagReview}}
	}
	return form, nil
}

func (s *someFlows) Try(_ context.Context, draft workflows.Draft) (workflows.Run, error) {
	if draft.Name == "" && draft.ID != workflows.RoundUpID {
		return workflows.Run{Failed: true, Reason: workflows.ProblemName}, nil
	}
	run := workflows.Run{Matched: true}
	for _, action := range draft.Actions {
		run.Effects = append(run.Effects, workflows.Effect{Action: action, State: workflows.Would, Names: map[string]string{"a": "Checking", "b": "Savings"}})
		run.Done++
	}
	if draft.Start.Kind == workflows.StartTxnAdded {
		run.Transaction = &workflows.Transaction{ID: "t", Payee: "Garage", Amount: money.New(-81200, "USD")}
	}
	return run, nil
}

func (s *someFlows) Add(_ context.Context, draft workflows.Draft) (kernel.Receipt, error) {
	s.added.add(draft)
	return kernel.Receipt{}, nil
}

func (s *someFlows) SetOn(_ context.Context, id string, on bool) (kernel.Receipt, error) {
	if on {
		s.did.add("on " + id)
	} else {
		s.did.add("off " + id)
	}
	return kernel.Receipt{}, nil
}

func (s *someFlows) Run(_ context.Context, id, press string) (workflows.Ran, error) {
	if press == "" {
		s.did.add("no press")
	}
	s.did.add("run " + id)
	return workflows.Ran{Run: s.run(workflows.Done)}, nil
}

func openFlows(t *testing.T, flows workflows.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/studio", address, page.Page(page.Areas{Made: page.Example(), Workflows: flows}), page.Copy)
}

func says(t *testing.T, s *webuitest.Screen, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(s.Text(), want) {
			t.Errorf("the page does not say %q", want)
		}
	}
}

func TestWorkflows(t *testing.T) {
	flows := &someFlows{}
	s := openFlows(t, flows, "/studio?view=workflows")
	s.WaitFor("the answer", has(s, "1 workflow is on. Next is Tidy up"))
	s.WaitFor("what they did", has(s, "1 thing done."))
	says(t, s, "Tidy up did not work", "Every month", "Round up and save", "Show older ones")
	if len(s.QueryAll("#older svg")) == 0 {
		t.Error("#older button is missing its leading sign")
	}
	leadsTo(t, s, "/studio?open=tidy&view=workflows")
	switches := s.QueryAll(`[role="switch"]`)
	if len(switches) != 1 {
		t.Fatalf("%d switches, want one for the workflow that is on", len(switches))
	}
	leadsTo(t, s, "/studio?open=round-up&view=workflows")
	s.User.Click(switches[0])
	s.WaitFor("the switch", func() bool { return slices.Equal(flows.did.list(), []string{"off tidy"}) })
}

// The round-up names the months whose change it did not move.
func TestARoundUpNamesTheMonthsItLeftOut(t *testing.T) {
	month := func(m time.Month) time.Time { return time.Date(2026, m, 1, 0, 0, 0, 0, time.UTC) }
	for _, tc := range []struct {
		months []time.Time
		want   string
	}{
		{[]time.Time{month(1)}, "The change of January 2026 was not moved, because this only moves the change of last month."},
		{[]time.Time{month(1), month(3)}, "The change from January 2026 to March 2026 was not moved, because this only moves the change of last month."},
	} {
		s := openFlows(t, &someFlows{leftOut: tc.months}, "/studio?view=workflows&open="+workflows.RoundUpID)
		s.WaitFor(tc.want, has(s, tc.want))
	}
}

// Somebody without a workflow sees a finished one, with what it would do on their own records.
func TestFinishedWorkflows(t *testing.T) {
	s := openFlows(t, &someFlows{none: true}, "/studio?view=workflows")
	s.WaitFor("the first one", has(s, "Mark the transaction for review"))
	says(t, s, "What it would do now", "Your workflows will stand here")
	if strings.Contains(s.Text(), "Round up and save") {
		t.Error("a workflow that still needs its accounts stands among the finished ones")
	}
	s.User.Click(s.Find("button", "Look at large payments"))
	s.WaitFor("the condition", has(s, "Only if Size of the payment is more than $500"))
	s.WaitFor("the transaction", has(s, "Tried on Garage"))
	leadsTo(t, s, "/studio?from=big-charge-review&open=new&view=workflows")
	for _, id := range []string{"#keep", "#more"} {
		if len(s.QueryAll(id+" svg")) == 0 {
			t.Errorf("%s button is missing its leading sign", id)
		}
	}
}

func TestWorkflow(t *testing.T) {
	flows := &someFlows{}
	s := openFlows(t, flows, "/studio?view=workflows&open=tidy")
	s.WaitFor("what it does", has(s, "Add the to-do “Compare the accounts”"))
	says(t, s, "Tidy up is on.", "What it did last")
	s.Press("button", "Run now")
	s.WaitFor("the run", func() bool { return slices.Equal(flows.did.list(), []string{"run tidy"}) })
	s = openFlows(t, flows, "/studio?view=workflows&open=gone")
	s.WaitFor("the lost one", func() bool { return !strings.Contains(s.Text(), "What it did last") && s.Text() != "" })
}

func TestAddWorkflow(t *testing.T) {
	flows := &someFlows{}
	s := openFlows(t, flows, "/studio?view=workflows&open=new")
	s.WaitFor("the ready ones", has(s, "Start empty"))
	leadsTo(t, s, "/studio?from=round-up&open=new&view=workflows")
	s = openFlows(t, flows, "/studio?view=workflows&open=new&from=round-up")
	s.WaitFor("what rounding up would do", has(s, "Round payments up to the next 5 and move the difference from Checking to Savings"))
	s = openFlows(t, flows, "/studio?view=workflows&open=new&from=empty")
	s.Fill("Name", "Plants")
	s.Fill("To-do", "Water the plants")
	s.WaitFor("what it would do", has(s, "it would do this now: Add the to-do “Water the plants”."))
	s.Press("button", "Save workflow")
	s.WaitFor("the workflow", func() bool {
		return len(flows.added.list()) == 1 && flows.added.list()[0].Name == "Plants" && len(flows.added.list()[0].Actions) == 1 && flows.added.list()[0].Actions[0].Title == "Water the plants"
	})
	s = openFlows(t, flows, "/studio?view=workflows&open=new&from=big-charge-review")
	s.WaitFor("a ready one", has(s, "it would do this now: Mark the transaction for review."))
	s.Press("button", "Save workflow")
	s.WaitFor("its name", func() bool {
		return len(flows.added.list()) == 2 && flows.added.list()[1].Name == "Look at large payments"
	})
	if only := flows.added.list()[1].Only; only == nil || only.Amount == nil || only.Amount.Amount != 50000 {
		t.Errorf("the condition changed to %+v", only)
	}
}

func TestOwnWorkflowsAppearBeforeReadyPresets(t *testing.T) {
	flows := &someFlows{}
	s := openFlows(t, flows, "/studio?view=workflows")
	s.WaitFor("own and ready workflows", has(s, "Tidy up", "Start from a finished workflow"))
	text := s.Text()
	ownPos := strings.Index(text, "Tidy up")
	readyPos := strings.Index(text, "Start from a finished workflow")
	if ownPos < 0 || readyPos < 0 || ownPos > readyPos {
		t.Fatalf("own workflows (pos %d) should appear before ready presets (pos %d)", ownPos, readyPos)
	}
}

type gatedFlows struct {
	*someFlows
	gate  chan struct{}
	mu    sync.Mutex
	calls int
}

func (g *gatedFlows) Page(ctx context.Context) (workflows.Page, error) {
	g.mu.Lock()
	g.calls++
	g.mu.Unlock()
	if g.gate != nil {
		select {
		case <-g.gate:
		case <-ctx.Done():
			return workflows.Page{}, ctx.Err()
		}
	}
	return g.someFlows.Page(ctx)
}

func TestWorkflowsTabHoldsOpeningSpaceAndNoEmptyFlash(t *testing.T) {
	flows := &gatedFlows{someFlows: &someFlows{}, gate: make(chan struct{})}
	defer func() {
		select {
		case <-flows.gate:
		default:
			close(flows.gate)
		}
	}()
	s := openFlows(t, flows, "/studio")
	s.WaitFor("tiles answer", has(s, "You have made 13 tiles."))

	s.Press("tab", "Workflows")
	s.WaitFor("workflows pending opening", func() bool {
		return len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-pending="true"]`)) == 1
	})
	if strings.Contains(s.Text(), "No workflows yet") {
		t.Fatal("Workflows tab flashed empty state before workflows loaded")
	}
	close(flows.gate)
	s.WaitFor("workflows loaded", has(s, "Tidy up"))

	// Revisiting Workflows keeps loaded data without re-querying.
	s.Press("tab", "Tiles")
	s.WaitFor("tiles back", has(s, "You have made 13 tiles."))
	s.Press("tab", "Workflows")
	s.WaitFor("workflows still loaded", has(s, "Tidy up"))
	flows.mu.Lock()
	calls := flows.calls
	flows.mu.Unlock()
	if calls != 1 {
		t.Fatalf("Workflows.Page called %d times across tab revisit, want 1", calls)
	}
}

// slowTiles never says which tiles there are.
type slowTiles struct{ studio.API }

func (slowTiles) Page(ctx context.Context) (studio.Page, error) {
	<-ctx.Done()
	return studio.Page{}, ctx.Err()
}

// What can be made was said only once the tiles had been read, and pushed the search and the lists down.
func TestWhatCanBeMadeIsSaidAtOnce(t *testing.T) {
	for view, says := range map[string]string{
		"": "Make your own tiles, figures, workflows and pages.", "?view=figures": "Look up any figure, or work out your own.",
	} {
		s := open(t, slowTiles{page.Example()}, "/studio"+view)
		s.WaitFor("the sentence of "+view, has(s, says))
	}
}

// What the workflows did stood on the page before the workflows, and moved down by 350 pixels when they came.
// slowReady works out one ready workflow only when the test lets it.
type slowReady struct {
	*someFlows
	gate chan struct{}
}

func (f slowReady) Form(ctx context.Context, seed workflows.Seed) (workflows.Form, error) {
	if seed.ReadyID == "budget-over-task" {
		<-f.gate
	}
	return f.someFlows.Form(ctx, seed)
}

// The workflow that is shown stays until the next one is worked out. Six lines of waiting in between took everything
// below up and down again, and the page with it.
func TestTheReadyWorkflowStaysUntilTheNextIsThere(t *testing.T) {
	flows := slowReady{&someFlows{}, make(chan struct{})}
	s := openFlows(t, flows, "/studio?view=workflows")
	s.WaitFor("the first one", has(s, "What it would do now"))
	s.WaitFor("the choice", has(s, "Act on a budget that is over"))
	s.Press("button", "Act on a budget that is over")
	time.Sleep(50 * time.Millisecond) // for what does not wait
	if !has(s, "What it would do now")() {
		t.Error("the workflow that was shown is gone before the next is there")
	}
	close(flows.gate)
	s.WaitFor("the next one", func() bool {
		keep := s.QueryAll("#keep")
		href := ""
		if len(keep) == 1 {
			href, _ = keep[0].Attr("href")
		}
		return strings.Contains(href, "budget-over-task")
	})
}

func TestWhatWorkflowsDidComesAfterThem(t *testing.T) {
	flows := &gatedFlows{someFlows: &someFlows{}, gate: make(chan struct{})}
	s := openFlows(t, flows, "/studio?view=workflows")
	s.WaitFor("the page", has(s, "Let CashFlux do what you would otherwise do by hand."))
	time.Sleep(50 * time.Millisecond) // for what does not wait
	if has(s, "What they did")() {
		t.Error("the history is there before the workflows")
	}
	close(flows.gate)
	s.WaitFor("both", has(s, "Tidy up", "What they did"))
}
