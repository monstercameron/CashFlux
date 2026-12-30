// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func automation(id string, trigger workflow.TriggerKind, kinds ...workflow.ActionKind) workflow.Workflow {
	w := workflow.Workflow{ID: id, Name: "Name of " + id, Enabled: true, Trigger: workflow.Trigger{Kind: trigger}}
	for _, kind := range kinds {
		w.Actions = append(w.Actions, workflow.Action{Kind: kind, Prompt: "How was the week?", Title: "Look"})
	}
	return w
}

func automationHost(t *testing.T, app *appstate.App, flows ...workflow.Workflow) *Host {
	t.Helper()
	for _, w := range flows {
		if err := app.Store().PutWorkflow(w); err != nil {
			t.Fatal(err)
		}
	}
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return host
}

// outcome lists what the latest run did and how each part ended.
func outcome(t *testing.T, host *Host) []string {
	t.Helper()
	page, err := host.OldWorkflows.Page(t.Context())
	if err != nil || len(page.Runs) == 0 {
		t.Fatalf("no run: %v", err)
	}
	var out []string
	for _, e := range page.Runs[0].Effects {
		out = append(out, string(e.Kind)+" "+string(e.State)+" "+e.Problem)
	}
	return out
}

type workflowAsker struct {
	state assistant.ServiceState
	asked []string
}

func (s *workflowAsker) Connection(context.Context) (aidesk.Connection, error) {
	return aidesk.Connection{State: s.state, Name: "Test", Address: "https://ai.example", Model: "small", Price: &aidesk.Price{In: 1, Out: 1}}, nil
}

func (s *workflowAsker) Ask(_ context.Context, req aidesk.Talk, _ func(string)) (aidesk.Answer, error) {
	if n := len(req.Turns); n > 0 {
		s.asked = append(s.asked, req.Turns[n-1].Text)
	}
	return aidesk.Answer{Text: "All is well.", Counted: true, In: 10, Out: 10}, nil
}

func (s *workflowAsker) Terms(context.Context, aidesk.Job) (aidesk.Terms, error) {
	return aidesk.Terms{}, nil
}

func (s *workflowAsker) Send(context.Context, aidesk.Job) (aidesk.Reply, error) {
	return aidesk.Reply{}, nil
}

func TestTheErrandsOfAWorkflowAreDoneAfterItRan(t *testing.T) {
	app := upkeepApp(t, domain.Recurring{ID: "r", Label: "Rent", AccountID: "checking", Amount: money.New(-100, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: today(), Autopost: true})
	store := app.Store()
	for _, err := range []error{
		store.PutCategory(domain.Category{ID: "coffee", Name: "Coffee", Kind: domain.KindExpense}),
		store.PutRule(rules.Rule{ID: "rule", Match: "roastery", SetCategoryID: "coffee"}),
		store.PutTransaction(domain.Transaction{ID: "old", AccountID: "checking", Date: today(), Payee: "Roastery", Desc: "Beans", Amount: money.New(-500, "USD")}),
		store.PutWorkflow(automation("all", workflow.TriggerManual, workflow.ActionApplyRules, workflow.ActionPostRecurring, workflow.ActionAgentRun)),
		store.PutWorkflow(automation("added", workflow.TriggerTxnAdded, workflow.ActionCreateTask)),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	service := &workflowAsker{state: assistant.Ready}
	host, err := New(app, Options{AI: service})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Assistant.Preview(t.Context(), "workflow:all", assistant.Totals); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Assistant.Allow(t.Context(), "workflow:all", assistant.Totals); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Assistant.SetHelper(t.Context(), "workflow:all", assistant.WithWorkflow); err != nil {
		t.Fatal(err)
	}
	if _, err := host.OldWorkflows.Run(t.Context(), "run", "all"); err != nil {
		t.Fatal(err)
	}
	if got, want := outcome(t, host), []string{"applyRules  ", "postRecurring  ", "agentRun  "}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if !slices.Equal(service.asked, []string{"How was the week?"}) {
		t.Errorf("asked %q", service.asked)
	}
	page, err := host.Assistant.Page(t.Context(), assistant.View{})
	if err != nil || len(page.Conversations) != 1 || page.Conversations[0].Helper != assistant.HelperWorkflow {
		t.Errorf("conversations = %+v, %v", page.Conversations, err)
	}
	if old, _ := app.TransactionByID("old"); old.CategoryID != "coffee" || len(app.Transactions()) != 2 {
		t.Errorf("got %+v", app.Transactions())
	}
	if runs := app.WorkflowRuns(); len(runs) != 1 {
		t.Errorf("what a workflow did started another one: %+v", runs)
	}
}

func TestAQuestionWithoutAnAssistantIsAFailure(t *testing.T) {
	host := automationHost(t, upkeepApp(t), automation("ask", workflow.TriggerManual, workflow.ActionAgentRun))
	if _, err := host.OldWorkflows.Run(t.Context(), "run", "ask"); err != nil {
		t.Fatal(err)
	}
	if got := outcome(t, host); got[0] != "agentRun failed "+workflows.ProblemNoAssistant {
		t.Errorf("got %q", got)
	}

	// With a service configured, a workflow whose helper has no consent still sends nothing.
	app := upkeepApp(t)
	if err := app.Store().PutWorkflow(automation("ask", workflow.TriggerManual, workflow.ActionAgentRun)); err != nil {
		t.Fatal(err)
	}
	service := &workflowAsker{state: assistant.Ready}
	host, err := New(app, Options{AI: service})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.OldWorkflows.Run(t.Context(), "run", "ask"); err != nil {
		t.Fatal(err)
	}
	if got := outcome(t, host); got[0] != "agentRun failed "+workflows.ProblemNoAssistant || len(service.asked) != 0 {
		t.Errorf("got %q, asked %q", got, service.asked)
	}
}

func TestOnlyWhoMayChangeRecordsDoesErrands(t *testing.T) {
	app := upkeepApp(t)
	run := workflow.Run{ID: "left", WorkflowID: "gone", At: app.ClockNow().UTC().Format("2006-01-02T15:04:05Z"), Matched: true,
		Effects: []workflow.Effect{{Kind: workflow.ActionApplyRules, State: workflow.EffectWaiting}, {Kind: "dance", State: workflow.EffectWaiting}}}
	if err := app.Store().PutWorkflowRun(run); err != nil {
		t.Fatal(err)
	}
	host := automationHost(t, app)
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleViewer })
	if err := Automations(app, host).DoErrands(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := outcome(t, host); got[0] != "applyRules waiting " {
		t.Errorf("got %q", got)
	}
	app.SetActiveRoleFunc(nil)
	if err := Automations(app, host).DoErrands(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, want := outcome(t, host), []string{"applyRules skipped " + workflows.ProblemAlreadySo, "dance failed " + workflows.ProblemUnknownAction}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// What a workflow could not book is named, and the rest is booked.
func TestAWorkflowBooksWhatIsDue(t *testing.T) {
	item := func(id, account string) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: account, Amount: money.New(-100, "USD"),
			Cadence: domain.CadenceMonthly, NextDue: today(), Autopost: true}
	}
	app := upkeepApp(t, item("Closed", "gone"), item("Rent", "checking"))
	var said []kernel.Notice
	host, err := New(app, Options{Observers: []kernel.Observer{listener(func(r kernel.Receipt) { said = append(said, r.Notices...) })}})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Store().PutWorkflow(automation("post", workflow.TriggerManual, workflow.ActionPostRecurring)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second"} {
		if _, err := host.OldWorkflows.Run(t.Context(), id, "post"); err != nil {
			t.Fatal(err)
		}
	}
	if rows := app.Transactions(); len(rows) != 1 || rows[0].Desc != "Rent" {
		t.Errorf("booked %+v", rows)
	}
	if !slices.ContainsFunc(said, func(n kernel.Notice) bool { return n.Code == recurring.NoticeNotPosted && n.Args[0] == "Closed" }) {
		t.Errorf("notices = %+v", said)
	}
}

type listener func(kernel.Receipt)

func (l listener) Committed(_ context.Context, r kernel.Receipt) { l(r) }

// An import carries out workflows itself. The reasons it gives have to be ones the pages can word.
func TestAnImportSaysWhatItsWorkflowsCouldNotDo(t *testing.T) {
	app := upkeepApp(t)
	w := automation("all", workflow.TriggerTxnAdded, workflow.ActionTransfer, workflow.ActionAgentRun, "dance", workflow.ActionSetCategory,
		workflow.ActionNotify, workflow.ActionFlagBudgetOver, workflow.ActionCreateTask)
	w.Actions = append(w.Actions, workflow.Action{Kind: workflow.ActionCreateTask}, workflow.Action{Kind: workflow.ActionAddTag, Tag: "new"},
		workflow.Action{Kind: workflow.ActionAddTag, Tag: "new"})
	host := automationHost(t, app, w)
	result, err := app.ImportTransactionsCSV([]byte("date,desc,amount\n2026-03-01,One,-2\n2026-03-02,Two,-3\n"), "checking", "")
	if err != nil || result.Imported != 2 {
		t.Fatalf("a workflow refused the import: %+v, %v", result, err)
	}
	page, err := host.OldWorkflows.Page(t.Context())
	if err != nil || len(page.Runs) != 2 {
		t.Fatalf("%d runs, %v", len(page.Runs), err)
	}
	want := []string{"transfer failed " + workflows.ProblemTransferTrigger, "agentRun failed " + workflows.ProblemTransferTrigger,
		"dance failed " + workflows.ProblemUnknownAction, "setCategory failed " + workflows.ProblemCategoryGone, "notify failed " + workflows.ProblemMessage,
		"flagBudgetOver skipped " + workflows.ProblemStopped, "createTask skipped " + workflows.ProblemStopped,
		"createTask failed " + workflows.ProblemTaskTitle, "addTag skipped " + workflows.ProblemStopped, "addTag skipped " + workflows.ProblemAlreadySo}
	var got [][]string
	for _, run := range page.Runs {
		var effects []string
		for _, e := range run.Effects {
			effects = append(effects, string(e.Kind)+" "+string(e.State)+" "+e.Problem)
		}
		got = append(got, effects)
	}
	if !slices.Equal(got[0], want) || !slices.Equal(got[1], want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if slices.ContainsFunc(app.Transactions(), func(t domain.Transaction) bool { return len(t.Tags) != 0 }) || len(app.Tasks()) != 0 {
		t.Errorf("half of a run that failed was done: %+v, %+v", app.Transactions(), app.Tasks())
	}
}

// Without a failure the same actions are done, and what is about the whole household is asked for once.
func TestAnImportCarriesOutItsWorkflows(t *testing.T) {
	app := upkeepApp(t)
	w := automation("all", workflow.TriggerTxnAdded, workflow.ActionFlagBudgetOver, workflow.ActionCreateTask)
	w.Actions = append(w.Actions, workflow.Action{Kind: workflow.ActionAddTag, Tag: "new"})
	missing := automation("missing", workflow.TriggerTxnAdded)
	missing.Actions = []workflow.Action{{Kind: workflow.ActionAddTag, Tag: "never"}, {Kind: workflow.ActionNotify, Message: "{{gone}}"}}
	host := automationHost(t, app, w, missing)
	if _, err := app.ImportTransactionsCSV([]byte("date,desc,amount\n2026-03-01,One,-2\n2026-03-02,Two,-3\n"), "checking", ""); err != nil {
		t.Fatal(err)
	}
	page, err := host.OldWorkflows.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, run := range page.Runs {
		for _, e := range run.Effects {
			count[string(e.Kind)+" "+string(e.State)+" "+e.Problem]++
		}
	}
	want := map[string]int{"flagBudgetOver skipped " + workflows.ProblemNoneOver: 1, "flagBudgetOver skipped " + workflows.ProblemOncePerChange: 1,
		"createTask  ": 1, "createTask skipped " + workflows.ProblemTaskOpen: 1, "addTag  ": 2,
		"addTag skipped " + workflows.ProblemStopped: 2, "notify failed " + workflows.ProblemNoFigure: 2}
	if !maps.Equal(count, want) {
		t.Errorf("got  %v\nwant %v", count, want)
	}
	if slices.ContainsFunc(app.Transactions(), func(t domain.Transaction) bool { return !slices.Equal(t.Tags, []string{"new"}) }) {
		t.Errorf("got %+v", app.Transactions())
	}
}

func TestNothingStartsInACopy(t *testing.T) {
	app := upkeepApp(t)
	automationHost(t, app, automation("added", workflow.TriggerTxnAdded, workflow.ActionCreateTask))
	err := app.WithoutWorkflows(func() error {
		return app.PutTransaction(domain.Transaction{ID: "x", AccountID: "checking", Date: today(), Desc: "x", Amount: money.New(-1, "USD")})
	})
	if err != nil || len(app.WorkflowRuns()) != 0 {
		t.Errorf("%v, %+v", err, app.WorkflowRuns())
	}
	if _, err := appstate.NewAutomations(nil); err == nil {
		t.Error("automations without a dataset")
	}
	if err := app.WithoutWorkflows(func() error { return errors.New("no") }); err == nil {
		t.Error("the error is lost")
	}
}

// taken is a list of errands of which each has something wrong with it.
type taken struct {
	workflows.OldAPI
	broken   error
	begin    map[string]error
	finished map[string]string
}

func (s taken) Errands(context.Context) ([]workflows.Errand, error) {
	var out []workflows.Errand
	for _, id := range slices.Sorted(maps.Keys(s.begin)) {
		out = append(out, workflows.Errand{RunID: id, Kind: workflow.ActionAgentRun})
	}
	return out, s.broken
}

func (s taken) Begin(_ context.Context, errand workflows.Errand) (kernel.Receipt, error) {
	return kernel.Receipt{}, s.begin[errand.RunID]
}

func (s taken) Finish(_ context.Context, errand workflows.Errand, problem string) (kernel.Receipt, error) {
	s.finished[errand.RunID] = problem
	return kernel.Receipt{}, nil
}

type mute struct{ assistant.API }

var errMute = errors.New("nothing can be asked")

func (mute) AskWorkflow(context.Context, string, string) (bool, error) { return false, errMute }

// TestAnErrandThatFailsLeavesTheOthersAlone fails when an errand somebody else took on is done twice,
// or when one that cannot be done stops the rest or passes for done.
func TestAnErrandThatFailsLeavesTheOthersAlone(t *testing.T) {
	odd := errors.New("odd")
	flows := taken{finished: map[string]string{}, begin: map[string]error{"a": kernel.ErrConflict, "b": kernel.ErrNotFound, "c": odd, "d": nil, "e": nil}}
	app := upkeepApp(t)
	for _, id := range []string{"d", "e"} {
		if err := app.Store().PutWorkflowRun(workflow.Run{ID: id, WorkflowID: "w"}); err != nil {
			t.Fatal(err)
		}
	}
	c := courier{app, &Host{OldWorkflows: flows, Assistant: mute{}, Kernel: automationHost(t, app).Kernel}}
	if err := c.DoErrands(t.Context()); !errors.Is(err, odd) || !errors.Is(err, errMute) {
		t.Errorf("it says %v", err)
	}
	if want := map[string]string{"d": workflows.ProblemErrandFailed, "e": workflows.ProblemErrandFailed}; !maps.Equal(flows.finished, want) {
		t.Errorf("ended as %v", flows.finished)
	}
}

// TestACommandStaysDoneWhenItsErrandsFail checks that the command that asked for errands is not
// reported as failed, because it is saved.
func TestACommandStaysDoneWhenItsErrandsFail(t *testing.T) {
	c := courier{upkeepApp(t), &Host{OldWorkflows: taken{broken: errMute}}}
	c.Committed(t.Context(), kernel.Receipt{Changes: []kernel.Change{{Table: kernel.WorkflowRuns.Table(), ID: "run", After: []byte("{}")}}})
	if err := c.DoErrands(t.Context()); !errors.Is(err, errMute) {
		t.Errorf("it says %v", err)
	}
}
