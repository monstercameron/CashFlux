// SPDX-License-Identifier: MIT

package workflows_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// members is the household of these tests with what its pages use.
func members(t *testing.T, flows ...workflow.Workflow) (*kerneltest.Fixture, workflows.API) {
	t.Helper()
	f, _ := household(t, flows...)
	return f, workflows.New(f.Kernel, alone)
}

func short(code string) string { return strings.TrimPrefix(code, "workflows.problem.") }

// acts writes a run down: what became of it and of each action, with everything a page can show.
func acts(run workflows.Run) []string {
	var out []string
	switch {
	case run.Failed:
		out = append(out, strings.Join(append([]string{"failed", short(run.Reason)}, run.Args...), " "))
	case !run.Matched:
		out = append(out, strings.TrimSpace("no match "+short(run.Reason)))
	}
	for _, e := range run.Effects {
		a := e.Action
		parts := []string{string(a.Kind), string(e.State), short(e.Reason)}
		parts = append(parts, e.Args...)
		parts = append(parts, a.Title, a.Notes, a.DoneWhen, a.Text, a.Tag, e.Names[a.CategoryID])
		if a.FromAccountID != "" {
			parts = append(parts, e.Names[a.FromAccountID]+" > "+e.Names[a.ToAccountID])
		}
		for _, amount := range []*money.Money{a.Amount, e.Arrives} {
			if amount != nil {
				parts = append(parts, fmt.Sprintf("%d %s", amount.Amount, amount.Currency))
			}
		}
		out = append(out, strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "|"))
	}
	return out
}

func formOf(t *testing.T, api workflows.API, seed workflows.Seed) workflows.Form {
	t.Helper()
	return must[workflows.Form](t)(api.Form(t.Context(), seed))
}

func detailsOf(t *testing.T, api workflows.API, id string) workflows.Details {
	t.Helper()
	return must[workflows.Details](t)(api.Workflow(t.Context(), id))
}

func lists(t *testing.T, api workflows.API) workflows.Page {
	t.Helper()
	return must[workflows.Page](t)(api.Page(t.Context()))
}

func ids(rows []workflows.Row) []string {
	var out []string
	for _, row := range rows {
		out = append(out, row.ID)
	}
	return out
}

// A ready workflow says exactly what it would do, before it is saved and after.
func TestReadyWorkflowsSayWhatTheyWouldDo(t *testing.T) {
	f, api := members(t)
	bought := purchase("latest", "Stream", -60000)
	kerneltest.Seed(t, f, kernel.Transactions, bought)
	for i, id := range []string{"a", "b", "c"} {
		older := purchase(id, "Stream", -1000)
		older.Date = day(time.March, 1+i)
		kerneltest.Seed(t, f, kernel.Transactions, older)
	}
	want := map[string][]string{
		workflows.RoundUpID: {"failed transferFrom"},
		"subscription-price-change": {"createTask|would|Check the price change at Stream|This charge was $600; this merchant normally bills $10. " +
			"Worth confirming whether the plan changed, and whether it is still worth it."},
		"overdue-bill-task":      {"createTask|would|Pay the bill that is due|A bill reached its due date. Pay it, then mark this done."},
		"big-charge-review":      {"flagReview|would|needs-review", "notify|would|Flagged a $600 charge from Stream for review."},
		"monthly-reconciliation": {"applyRules|skipped|alreadySo", "createTask|would|Reconcile last month|Match every account's balance to its statement, clear what has settled, and check that nothing is left uncategorized."},
		"quarterly-account-update": {"createTask|would|Update the accounts that do not sync|Refresh balances for anything the app cannot see automatically — retirement, " +
			"property, loans — so net worth is telling the truth."},
		"budget-over-task": {"flagBudgetOver|would"},
	}
	form := formOf(t, api, workflows.Seed{})
	ready := form.Ready
	if form.Currency != "USD" {
		t.Errorf("amounts are compared in %q", form.Currency)
	}
	if len(ready) != len(want) || ready[0] != workflows.RoundUpID {
		t.Fatalf("got %q", ready)
	}
	before := f.Store.Dump()
	for _, id := range ready {
		draft := formOf(t, api, workflows.Seed{ReadyID: id}).Draft
		if draft.Name != "" || !draft.On || draft.ID == "" {
			t.Errorf("%s starts as %+v", id, draft)
		}
		draft.Name = "Mine"
		run := must[workflows.Run](t)(api.Try(t.Context(), draft))
		same(t, id, acts(run), want[id])
		aboutOne := draft.Start.Kind == workflow.TriggerTxnAdded
		if run.ID != "" || run.Name != "Mine" || !run.Day.Equal(day(time.March, 18)) || (run.Transaction != nil) != aboutOne {
			t.Errorf("%s: got %+v", id, run)
		}
		if aboutOne && *run.Transaction != (workflows.Transaction{ID: "latest", Payee: "Stream", Amount: usd(-60000)}) {
			t.Errorf("%s was tried on %+v", id, run.Transaction)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("trying changed something")
	}
	for _, id := range ready[1:] {
		draft := formOf(t, api, workflows.Seed{ReadyID: id}).Draft
		draft.ID, draft.Name = id, "Mine"
		must[kernel.Receipt](t)(api.Add(t.Context(), draft))
		got := detailsOf(t, api, id)
		same(t, id+" once it is saved", acts(got.Now), want[id])
		if !reflect.DeepEqual(got.Draft, draft) || len(got.Last) != 0 || !got.LastDay.IsZero() {
			t.Errorf("%s: got %+v\nwant %+v", id, got, draft)
		}
	}
	if ran := must[workflows.OldRan](t)(workflows.NewOld(f.Kernel, alone).RunDue(t.Context())); len(ran.Runs) != 0 {
		t.Errorf("a new one ran at once: %+v", ran.Runs)
	}
}

func TestThePageSaysWhatIsOnAndWhatWentWrong(t *testing.T) {
	unnamed := flow("anon", workflow.TriggerManual, notify("x"))
	unnamed.Name = ""
	f, api := members(t, unnamed,
		flow("late", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 1)), notify("x")),
		flow("soon", workflow.TriggerScheduled, every(domain.CadenceWeekly, day(time.March, 20)), notify("x")),
		flow("hand", workflow.TriggerManual, notify("Hi")),
		flow("sleeping", workflow.TriggerScheduled, off, every(domain.CadenceWeekly, day(time.March, 20)), todo("Wake up")),
		flow("fails", workflow.TriggerTxnAdded, todo("{{txn_payee}}")),
		flow("figure", workflow.TriggerManual, notify("{{gone}}")),
		flow("gone", workflow.TriggerManual, move("nowhere", "savings", 5, "")))
	p := lists(t, api)
	same(t, "on", ids(p.On), []string{"fails", "figure", "gone", "hand", "late", "soon", "anon"})
	same(t, "off", ids(p.Off), []string{"sleeping"})
	if !p.CanEdit || !p.Today.Equal(day(time.March, 18)) || p.Next == nil || p.Next.ID != "late" || !p.Next.NextDay.Equal(p.Today) {
		t.Errorf("got %+v", p)
	}
	if !p.Off[0].NextDay.IsZero() || p.Off[0].CanRun || p.Off[0].Start.Every != domain.CadenceWeekly {
		t.Errorf("off: got %+v", p.Off[0])
	}
	for _, row := range p.On {
		if want := !slices.Contains([]string{"fails", "figure", "gone"}, row.ID); row.CanRun != want || !row.LastDay.IsZero() {
			t.Errorf("before it ran: got %+v", row)
		}
	}
	want := []workflows.Failure{
		{ID: "figure", Name: "Name of figure", Reason: workflows.ProblemUnknown, Args: []string{"gone"}},
		{ID: "gone", Name: "Name of gone", Reason: workflows.ProblemAccountGone}}
	if !reflect.DeepEqual(p.Failed, want) {
		t.Errorf("got  %+v\nwant %+v", p.Failed, want)
	}

	put(t, f, kernel.Transactions, purchase("1", "", -100))
	must[workflows.Ran](t)(api.Run(t.Context(), "hand", "press"))
	p = lists(t, api)
	want = append(want, workflows.Failure{ID: "fails", Name: "Name of fails", Day: day(time.March, 18), Reason: workflows.ProblemTaskTitle})
	if !reflect.DeepEqual(p.Failed, want) {
		t.Errorf("got  %+v\nwant %+v", p.Failed, want)
	}
	if last := p.On[3].LastDay; !last.Equal(p.Today) || !p.On[0].LastDay.IsZero() {
		t.Errorf("got %v and %v", last, p.On[0].LastDay)
	}

	asleep := detailsOf(t, api, "sleeping")
	same(t, "one that is off", acts(asleep.Now), []string{"createTask|would|Wake up"})
	if asleep.On || asleep.CanRun || len(asleep.Last) != 0 || !asleep.Draft.Start.FirstDay.Equal(day(time.March, 20)) || !asleep.CanEdit {
		t.Errorf("got %+v", asleep)
	}
	failed := detailsOf(t, api, "fails")
	if len(failed.Last) != 1 || !failed.Last[0].Failed || failed.Last[0].Broken != 1 || failed.Last[0].Transaction == nil || failed.Last[0].Transaction.ID != "1" {
		t.Errorf("got %+v", failed.Last)
	}
	if _, err := api.Workflow(t.Context(), "nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}

	runs := must[workflows.Runs](t)(api.Runs(t.Context(), 1))
	if len(runs.Runs) != 1 || !runs.More || !runs.Today.Equal(p.Today) {
		t.Errorf("got %+v", runs)
	}
	if runs = must[workflows.Runs](t)(api.Runs(t.Context(), 2)); len(runs.Runs) != 2 || runs.More {
		t.Errorf("got %+v", runs)
	}
}

func TestAPageOfOneWorkflowListsFiveRuns(t *testing.T) {
	_, api := members(t, flow("hand", workflow.TriggerManual, notify("Hi")), flow("other", workflow.TriggerManual, notify("Ho")))
	for i := range 7 {
		must[workflows.Ran](t)(api.Run(t.Context(), "hand", fmt.Sprint("press ", i)))
	}
	must[workflows.Ran](t)(api.Run(t.Context(), "other", "press"))
	got := detailsOf(t, api, "hand")
	if len(got.Last) != 5 || got.Last[0].ID != "press 6" || got.Last[0].Done != 1 {
		t.Errorf("got %+v", got.Last)
	}
	// Nothing to do is no news.
	_, quiet := members(t, flow("over", workflow.TriggerManual, does(workflow.Action{Kind: workflow.ActionFlagBudgetOver})))
	ran := must[workflows.Ran](t)(quiet.Run(t.Context(), "over", "press"))
	same(t, "nothing to do", acts(ran.Run), []string{"flagBudgetOver|skipped|noneOver"})
	if runs := must[workflows.Runs](t)(quiet.Runs(t.Context(), 5)); len(runs.Runs) != 0 || ran.Run.Skipped != 1 || ran.Run.Failed {
		t.Errorf("got %+v", runs)
	}
}

func TestPressingRunsAWorkflowOnce(t *testing.T) {
	f, api := members(t,
		flow("tip", workflow.TriggerManual, todo("Save more")),
		flow("rich", workflow.TriggerManual, when("net_worth > 1000000"), todo("Retire")),
		flow("euro", workflow.TriggerManual, move("euro", "savings", 5000, "")),
		flow("half", workflow.TriggerManual, todo("Look"), move("checking", "old", 5000, "")),
		flow("sleeping", workflow.TriggerManual, off, todo("x")),
		flow("added", workflow.TriggerTxnAdded, todo("x")),
		flow("broken", workflow.TriggerManual, when("gone > 1"), todo("x")))
	ran := must[workflows.Ran](t)(api.Run(t.Context(), "tip", "r1"))
	same(t, "the first press", acts(ran.Run), []string{"createTask|done|Save more"})
	if ran.Run.ID != "r1" || ran.Run.Name != "Name of tip" || !ran.Run.Day.Equal(day(time.March, 18)) {
		t.Errorf("got %+v", ran.Run)
	}
	again := must[workflows.Ran](t)(api.Run(t.Context(), "tip", "r1"))
	if len(again.Changes) != 0 || !reflect.DeepEqual(again.Run, ran.Run) {
		t.Errorf("pressing twice ran it twice: %+v", again)
	}
	if _, err := api.Run(t.Context(), "rich", "r1"); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("got %v", err)
	}
	if none := must[workflows.Ran](t)(api.Run(t.Context(), "rich", "r2")); len(none.Changes) != 0 || none.Run.Matched || none.Run.Failed {
		t.Errorf("got %+v", none)
	}
	moved := must[workflows.Ran](t)(api.Run(t.Context(), "euro", "r3"))
	same(t, "between currencies", acts(moved.Run), []string{"transfer|done|Euro account > Savings|5000 EUR|6250 USD"})
	half := must[workflows.Ran](t)(api.Run(t.Context(), "half", "r4"))
	same(t, "one that fails", acts(half.Run), []string{"failed ", "createTask|skipped|stopped|Look", "transfer|failed|accountUnusable|Checking > Old account|5000 USD"})
	same(t, "its notice", notices(half.Receipt), []string{workflows.NoticeFailed + " Name of half"})
	if len(kerneltest.All(t, f, kernel.Tasks)) != 1 || len(kerneltest.All(t, f, kernel.Transactions)) != 2 {
		t.Error("half of a run that failed was done")
	}
	broken := must[workflows.Ran](t)(api.Run(t.Context(), "broken", "r5"))
	same(t, "one that cannot start", acts(broken.Run), []string{"failed unknown gone"})
	for _, test := range []struct{ id, press, want string }{
		{"sleeping", "x", "id " + workflows.ProblemOff}, {"added", "x", "start.kind " + workflows.ProblemNeedsTransaction}, {"tip", " ", "press " + workflows.ProblemID},
	} {
		if _, err := api.Run(t.Context(), test.id, test.press); !slices.Equal(codes(t, err), []string{test.want}) {
			t.Errorf("%s: got %v", test.id, err)
		}
	}
	if _, err := api.Run(t.Context(), "nobody", "x"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), ran.Receipt); err != nil || len(kerneltest.All(t, f, kernel.Tasks)) != 0 {
		t.Errorf("undo: %v", err)
	}
}

func TestTryingAWorkflow(t *testing.T) {
	f, api := members(t)
	say := []workflows.Action{{Kind: workflow.ActionNotify, Text: " {{txn_payee}} "}}
	added := workflows.Draft{ID: "x", Name: "X", Start: workflows.Start{Kind: workflow.TriggerTxnAdded}, Actions: say}
	manual := func(formula string, actions ...workflows.Action) workflows.Draft {
		return workflows.Draft{ID: "x", Name: "X", Formula: formula, Start: workflows.Start{Kind: workflow.TriggerManual}, Actions: actions}
	}
	amount := usd(500)
	hello := workflows.Action{Kind: workflow.ActionNotify, Text: "Hello"}
	try := func(what string, d workflows.Draft, want ...string) workflows.Run {
		t.Helper()
		run := must[workflows.Run](t)(api.Try(t.Context(), d))
		same(t, what, acts(run), want)
		return run
	}
	try("without a transaction", added, "no match noTransactions")
	shop, leg := purchase("1", "Shop", -5), purchase("2", "Move", -5)
	cinema := purchase("3", "Cinema", -5)
	shop.Date, leg.TransferAccountID, leg.CategoryID, cinema.Date = day(time.March, 2), "savings", "", day(time.March, 1)
	other := leg
	other.ID, other.AccountID, other.TransferAccountID, other.Amount = "4", "savings", "checking", usd(5)
	kerneltest.Seed(t, f, kernel.Transactions, shop, leg, other, cinema)
	try("on the latest one", added, "notify|would|Shop")
	added.Only = &workflows.Clause{Name: "txn_payee", Is: workflows.Equal, Text: "cinema"}
	try("on the latest it would start for", added, "notify|would|Cinema")
	added.Only.Text = "nobody"
	try("on none", added, "no match noTransactions")
	try("no match", manual("net_worth > 1000000", hello), "no match")
	try("a transfer", manual("", workflows.Action{Kind: workflow.ActionTransfer, FromAccountID: "checking", ToAccountID: "euro", Amount: &amount}),
		"transfer|would|Checking > Euro account|500 USD|400 EUR")
	try("an unknown figure", manual("gone > 1", hello), "failed unknown gone")
	try("nothing to do", manual("", hello, workflows.Action{Kind: workflow.ActionFlagBudgetOver}), "notify|would|Hello", "flagBudgetOver|skipped|noneOver")
	try("a figure of a transaction", manual("", workflows.Action{Kind: workflow.ActionNotify, Text: "{{txn_abs}}"}), "failed needsTransaction")
	try("the spare money", workflows.Draft{ID: "x", Name: "X", Start: workflows.Start{Kind: workflow.TriggerManual},
		Actions: []workflows.Action{{Kind: workflows.ActionSpareMoney}}}, "failed elsewhere")

	yen := purchase("5", "Bank", 0)
	yen.AccountID, yen.Amount = "yen", money.New(100000, "JPY")
	put(t, f, kernel.Transactions, yen)
	try("a figure without a value", manual("liquid_cash > 1", hello), "failed noFigure liquid_cash")
	try("a text without a value", manual("", hello, workflows.Action{Kind: workflow.ActionNotify, Text: "{{liquid_cash}}"}),
		"failed ", "notify|skipped|stopped|Hello", "notify|failed|noFigure|liquid_cash|{{liquid_cash}}")
}

func TestAWorkflowIsSavedAsItsFormSays(t *testing.T) {
	f, api := members(t)
	amount := usd(5000)
	form := formOf(t, api, workflows.Seed{})
	draft := form.Draft
	if form.Stamp != "" || !draft.On || draft.Start.Kind != workflow.TriggerManual || draft.ID == "" || len(draft.Actions) != 0 {
		t.Errorf("got %+v", form)
	}
	draft.Name = "  Rent  "
	draft.Start = workflows.Start{Kind: workflow.TriggerScheduled, Every: domain.CadenceMonthly, FirstDay: day(time.March, 31)}
	draft.Only = &workflows.Clause{Name: "txn_abs", Is: workflows.More, Amount: &amount}
	draft.Actions = []workflows.Action{
		{Kind: workflow.ActionTransfer, FromAccountID: "checking", ToAccountID: "savings", Amount: &amount},
		{Kind: workflow.ActionCreateTask, Title: " Pay ", Notes: " Now ", DoneWhen: " net_worth > 1 "},
		{Kind: workflow.ActionAgentRun, Text: " Why? "}}
	if _, err := api.Add(t.Context(), draft); !slices.Equal(codes(t, err), []string{"only.name " + workflows.ProblemNeedsTransaction}) {
		t.Errorf("got %v", err)
	}
	draft.Only.Name = "net_worth"
	receipt := must[kernel.Receipt](t)(api.Add(t.Context(), draft))
	stored := find(t, f, kernel.Workflows, draft.ID)
	if stored.Name != "Rent" || stored.Condition != "net_worth > 50.00" || stored.Actions[0].DedupeKey != "wf:"+draft.ID+":{period}" ||
		stored.Actions[1].Title != "Pay" || stored.Actions[1].Notes != "Now" || stored.Actions[1].ResolveCondition != "net_worth > 1" || stored.Actions[2].Prompt != "Why?" {
		t.Errorf("got %+v", stored)
	}
	if again := must[kernel.Receipt](t)(api.Add(t.Context(), draft)); len(again.Changes) != 0 {
		t.Error("pressing twice changed something")
	}
	other := draft
	other.Name = "Other"
	if _, err := api.Add(t.Context(), other); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("got %v", err)
	}
	details := detailsOf(t, api, draft.ID)
	if details.CompareAs == nil || details.CompareAs.Kind != workflows.Amount || details.CompareAs.Code != "studio.figure.net_worth" ||
		!reflect.DeepEqual(details.Names, map[string]string{"checking": "Checking", "savings": "Savings"}) {
		t.Errorf("got %+v", details)
	}

	// The key that lets the money move once a month outlives an edit, and so does the form.
	form = formOf(t, api, workflows.Seed{WorkflowID: draft.ID})
	form.Draft.Name, form.Draft.Actions = "Flat", form.Draft.Actions[:1]
	if form.Draft.Only == nil || form.Draft.Formula != "" || !form.CanEdit {
		t.Errorf("got %+v", form.Draft)
	}
	edit := workflows.Edit{Draft: form.Draft, Stamp: form.Stamp}
	edited := must[kernel.Receipt](t)(api.Edit(t.Context(), edit))
	if got := find(t, f, kernel.Workflows, draft.ID); got.Name != "Flat" || len(got.Actions) != 1 || got.Actions[0].DedupeKey != stored.Actions[0].DedupeKey ||
		!got.Trigger.NextRun.Equal(day(time.March, 31)) {
		t.Errorf("got %+v", got)
	}
	if _, err := api.Edit(t.Context(), edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an outdated form was saved: %v", err)
	}
	edit.Stamp, edit.Name = formOf(t, api, workflows.Seed{WorkflowID: draft.ID}).Stamp, " "
	if _, err := api.Edit(t.Context(), edit); !slices.Equal(codes(t, err), []string{"name " + workflows.ProblemName}) {
		t.Errorf("got %v", err)
	}
	for _, r := range []kernel.Receipt{edited, receipt} {
		if _, err := f.Kernel.Undo(t.Context(), r); err != nil {
			t.Error(err)
		}
	}
	if p := lists(t, api); len(p.On)+len(p.Off) != 0 {
		t.Errorf("undo left %+v", p)
	}
}

// A schedule for the 31st that stands on the 30th because of a short month goes back to the 31st.
func TestAnEditKeepsTheDayOfASchedule(t *testing.T) {
	w := flow("rent", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.April, 30)), notify("x"))
	w.Trigger.Day = 31
	f, api := members(t, w)
	save := func(change func(*workflows.Draft)) int {
		form := formOf(t, api, workflows.Seed{WorkflowID: "rent"})
		change(&form.Draft)
		must[kernel.Receipt](t)(api.Edit(t.Context(), workflows.Edit{Draft: form.Draft, Stamp: form.Stamp}))
		return find(t, f, kernel.Workflows, "rent").Trigger.Day
	}
	if got := save(func(d *workflows.Draft) { d.Name = "Flat" }); got != 31 {
		t.Errorf("a new name moved it to day %d", got)
	}
	if got := save(func(d *workflows.Draft) { d.Start.FirstDay = day(time.April, 15) }); got != 0 {
		t.Errorf("another day was ignored: %d", got)
	}
}

func TestADraftSaysWhatIsWrongWithIt(t *testing.T) {
	_, api := members(t)
	amount, other := usd(500), money.New(500, "EUR")
	draft := func(start workflow.TriggerKind, actions ...workflows.Action) workflows.Draft {
		return workflows.Draft{ID: "x", Name: "X", Start: workflows.Start{Kind: start}, Actions: actions}
	}
	hello := workflows.Action{Kind: workflow.ActionNotify, Text: "Hello"}
	schedule := func(every domain.RecurringCadence, first time.Time) workflows.Draft {
		d := draft(workflow.TriggerScheduled, hello)
		d.Start.Every, d.Start.FirstDay = every, first
		return d
	}
	long := draft(workflow.TriggerManual, hello)
	long.Name = strings.Repeat("ä", 61)
	formula := draft(workflow.TriggerManual, hello)
	formula.Formula = "net_worth >"
	pay := workflows.Action{Kind: workflow.ActionTransfer, FromAccountID: "checking", ToAccountID: "savings", Amount: &other}
	unpaid := pay
	unpaid.Amount = nil
	ends := func(condition string) workflows.Draft {
		return draft(workflow.TriggerManual, workflows.Action{Kind: workflow.ActionCreateTask, Title: "x", DoneWhen: condition})
	}
	odd := workflows.Draft{ID: workflows.SpareMoneyID, Name: "X", Start: workflows.Start{Kind: workflow.TriggerManual}, Actions: []workflows.Action{hello}}
	for name, test := range map[string]struct {
		draft workflows.Draft
		want  []string
	}{
		"empty":                 {workflows.Draft{}, []string{"id id", "name name", "start.kind trigger", "actions actions"}},
		"long name":             {long, []string{"name nameLong"}},
		"no rhythm":             {schedule("", day(time.March, 18)), []string{"start.every schedule"}},
		"strange rhythm":        {schedule("hourly", day(time.March, 18)), []string{"start.every schedule"}},
		"no first day":          {schedule(domain.CadenceWeekly, time.Time{}), []string{"start.firstDay firstDay"}},
		"yesterday":             {schedule(domain.CadenceWeekly, day(time.March, 17)), []string{"start.firstDay firstDay"}},
		"unreadable":            {formula, []string{"formula condition"}},
		"euros from dollars":    {draft(workflow.TriggerManual, pay), []string{"actions.0.amount transferAmount"}},
		"no amount":             {draft(workflow.TriggerManual, unpaid), []string{"actions.0.amount transferAmount"}},
		"second action":         {draft(workflow.TriggerManual, hello, workflows.Action{Kind: workflow.ActionNotify}), []string{"actions.1.text message"}},
		"round-up elsewhere":    {draft(workflow.TriggerManual, workflows.Action{Kind: workflows.ActionRoundUp}), []string{"actions.0.kind roundUp"}},
		"spare money":           {draft(workflow.TriggerManual, workflows.Action{Kind: workflows.ActionSpareMoney}), []string{"actions.0.kind elsewhere"}},
		"an odd end":            {ends("net_worth >"), []string{"actions.0.doneWhen condition"}},
		"an end that is gone":   {ends("gone > 1"), []string{"actions.0.doneWhen unknown"}},
		"an end about a bill":   {ends("txn_abs > 1"), []string{"actions.0.doneWhen needsTransaction"}},
		"an action from ahead":  {draft(workflow.TriggerManual, workflows.Action{Kind: "dance"}), []string{"actions.0.kind unknownAction"}},
		"a purchase that moves": {draft(workflow.TriggerTxnAdded, workflows.Action{Kind: workflow.ActionAgentRun, Text: "?"}), []string{"actions.0.kind transferTrigger"}},
		"spare money itself":    {odd, []string{"id elsewhere"}},
	} {
		_, err := api.Add(t.Context(), test.draft)
		var got []string
		for _, one := range codes(t, err) {
			got = append(got, strings.Replace(one, "workflows.problem.", "", 1))
		}
		same(t, name, got, test.want)
	}
	good := draft(workflow.TriggerManual, workflows.Action{Kind: workflow.ActionTransfer, FromAccountID: "checking", ToAccountID: "savings", Amount: &amount})
	must[kernel.Receipt](t)(api.Add(t.Context(), good))
}

func TestTurningAWorkflowOnAndRemovingIt(t *testing.T) {
	f, api := members(t,
		flow("late", workflow.TriggerScheduled, off, every(domain.CadenceMonthly, day(time.January, 31)), notify("late")),
		flow("broken", workflow.TriggerManual, off, when("gone > 1"), notify("x")))
	must[kernel.Receipt](t)(api.SetOn(t.Context(), "late", true))
	if p := lists(t, api); len(p.On) != 1 || !p.Next.NextDay.Equal(day(time.March, 31)) {
		t.Errorf("got %+v", p)
	}
	if again := must[kernel.Receipt](t)(api.SetOn(t.Context(), "late", true)); len(again.Changes) != 0 {
		t.Error("turning it on twice changed something")
	}
	must[kernel.Receipt](t)(api.SetOn(t.Context(), "late", false))
	if _, err := api.SetOn(t.Context(), "broken", true); !slices.Equal(codes(t, err), []string{"formula " + workflows.ProblemUnknown}) {
		t.Errorf("got %v", err)
	}
	receipt := must[kernel.Receipt](t)(api.Remove(t.Context(), "late"))
	for _, id := range []string{"late", workflows.RoundUpID, workflows.SpareMoneyID} {
		if _, err := api.SetOn(t.Context(), id, true); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: got %v", id, err)
		}
		if _, err := api.Run(t.Context(), id, "x"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: got %v", id, err)
		}
	}
	if _, err := api.Remove(t.Context(), "late"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || len(lists(t, api).Off) != 2 {
		t.Errorf("undo: %v", err)
	}
}

func TestAViewerCanReadWorkflows(t *testing.T) {
	f, api := members(t, flow("tip", workflow.TriggerManual, todo("Save more")))
	f.Identity.Become(domain.RoleViewer)
	form := formOf(t, api, workflows.Seed{WorkflowID: "tip"})
	if lists(t, api).CanEdit || detailsOf(t, api, "tip").CanEdit || form.CanEdit {
		t.Error("a viewer is offered to change something")
	}
	same(t, "a try", acts(must[workflows.Run](t)(api.Try(t.Context(), form.Draft))), []string{"createTask|would|Save more"})
	before := f.Store.Dump()
	_, run := api.Run(t.Context(), "tip", "x")
	_, add := api.Add(t.Context(), form.Draft)
	_, edit := api.Edit(t.Context(), workflows.Edit{Draft: form.Draft, Stamp: form.Stamp})
	_, turn := api.SetOn(t.Context(), "tip", false)
	_, remove := api.Remove(t.Context(), "tip")
	for i, err := range []error{run, add, edit, turn, remove} {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%d: got %v", i, err)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a viewer changed something")
	}
}

func TestBigChargePresetSkipsIncomeAndSavedWorkflowGetsOffer(t *testing.T) {
	f, api := members(t)
	bonus := purchase("bonus", "R7 Bonus", 250000)
	kerneltest.Seed(t, f, kernel.Transactions, bonus)
	// The ready preset only looks at money going out, so $2,500 income does not match.
	draft := formOf(t, api, workflows.Seed{ReadyID: "big-charge-review"}).Draft
	draft.Name = "Look at large payments"
	run := must[workflows.Run](t)(api.Try(t.Context(), draft))
	if run.Matched {
		t.Fatalf("big-charge-review matched +$2,500 income: %+v", run)
	}
	// A workflow already saved with txn_abs > 500 is not mutated, but Details offers the spending-only clause.
	saved := workflow.Workflow{
		ID: "old-big", Name: "Old large charges", Enabled: true,
		Trigger:   workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Condition: "txn_abs > 500",
		Actions: []workflow.Action{
			{Kind: workflow.ActionFlagReview},
			{Kind: workflow.ActionNotify, Message: "Flagged a {{txn_abs}} charge from {{txn_payee}} for review."},
		},
	}
	kerneltest.Seed(t, f, kernel.Workflows, saved)
	before := f.Store.Dump()
	det := detailsOf(t, api, "old-big")
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("reading Details mutated the saved workflow")
	}
	if det.OnlyOutgoing == nil || det.OnlyOutgoing.Name != "txn_amount" || det.OnlyOutgoing.Is != workflows.Less ||
		det.OnlyOutgoing.Amount == nil || *det.OnlyOutgoing.Amount != usd(-50000) {
		t.Fatalf("OnlyOutgoing = %+v, want txn_amount < -$500", det.OnlyOutgoing)
	}
	if det.Stamp == "" {
		t.Fatal("Details.Stamp is empty")
	}
	updated := det.Draft
	updated.Only, updated.Formula = det.OnlyOutgoing, ""
	rec := must[kernel.Receipt](t)(api.Edit(t.Context(), workflows.Edit{Draft: updated, Stamp: det.Stamp}))
	after := detailsOf(t, api, "old-big")
	if after.OnlyOutgoing != nil {
		t.Fatalf("OnlyOutgoing still offered after switch: %+v", after.OnlyOutgoing)
	}
	if after.Now.Matched {
		t.Fatalf("switched workflow still matched +$2,500 income: %+v", after.Now)
	}
	if _, err := f.Kernel.Undo(t.Context(), rec); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := detailsOf(t, api, "old-big"); got.OnlyOutgoing == nil {
		t.Fatal("undo did not restore the original txn_abs condition")
	}
}

func TestWorkflowMessagesFormatAmountsWithCurrencyInBothLanguages(t *testing.T) {
	f, api := members(t)
	piano := purchase("piano", "R7 Piano shop", -123450)
	kerneltest.Seed(t, f, kernel.Transactions, piano)

	for lang, msg := range map[string]struct {
		template, want string
	}{
		"English": {"Flagged a {{txn_abs}} charge from {{txn_payee}} for review.", "Flagged a $1,234.50 charge from R7 Piano shop for review."},
		"Spanish": {"Se marcó para revisión un cargo de {{txn_abs}} de {{txn_payee}}.", "Se marcó para revisión un cargo de $1,234.50 de R7 Piano shop."},
	} {
		t.Run(lang, func(t *testing.T) {
			draft := formOf(t, api, workflows.Seed{ReadyID: "big-charge-review"}).Draft
			draft.Name = "Large payments"
			draft.Actions[1].Text = msg.template
			run := must[workflows.Run](t)(api.Try(t.Context(), draft))
			if !run.Matched || len(run.Effects) < 2 {
				t.Fatalf("unexpected run: %+v", run)
			}
			if got := run.Effects[1].Action.Text; got != msg.want {
				t.Fatalf("got %q, want %q", got, msg.want)
			}
		})
	}

	// Non-USD transactions use their own currency and decimal places (e.g. EUR, JPY).
	t.Run("EUR and JPY", func(t *testing.T) {
		f2, api2 := members(t)
		eurAcct := domain.Account{ID: "eur-card", Name: "Euro Card", OwnerID: domain.GroupOwnerID, Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "EUR"}
		kerneltest.Seed(t, f2, kernel.Accounts, eurAcct)
		kerneltest.Seed(t, f2, kernel.Transactions, domain.Transaction{
			ID: "euro-piano", AccountID: "eur-card", Date: day(time.March, 10), Payee: "R7 Piano shop", Amount: money.New(-123450, "EUR"),
		})
		draft := formOf(t, api2, workflows.Seed{ReadyID: "big-charge-review"}).Draft
		draft.Name = "Large payments"
		draft.Actions[1].Text = "Se marcó para revisión un cargo de {{txn_abs}} de {{txn_payee}}."
		run := must[workflows.Run](t)(api2.Try(t.Context(), draft))
		if got, want := run.Effects[1].Action.Text, "Se marcó para revisión un cargo de €1,234.50 de R7 Piano shop."; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestCopyWorkflowStartsOff(t *testing.T) {
	on := flow("on-flow", workflow.TriggerManual, todo("Save more"))
	on.Name = "Enabled flow"
	off := flow("off-flow", workflow.TriggerManual, todo("Review bills"))
	off.Name, off.Enabled = "Disabled flow", false
	_, api := members(t, on, off)

	for _, tc := range []struct {
		id, name string
	}{
		{"on-flow", "Enabled flow"},
		{"off-flow", "Disabled flow"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			twin := formOf(t, api, workflows.Seed{CopyID: tc.id})
			if twin.Draft.ID == "" || twin.Draft.ID == tc.id {
				t.Errorf("copy kept or cleared id: %q", twin.Draft.ID)
			}
			if twin.Draft.Name != tc.name {
				t.Errorf("got name %q, want %q", twin.Draft.Name, tc.name)
			}
			if twin.Stamp != "" {
				t.Errorf("expected empty stamp, got %q", twin.Stamp)
			}
			if twin.Draft.On {
				t.Errorf("copied workflow started on: %+v", twin.Draft)
			}
		})
	}
}

func TestRunMarksDeletedWorkflow(t *testing.T) {
	temp := flow("temp", workflow.TriggerManual, todo("Check fees"))
	temp.Name = "Temp flow"
	live := flow("live", workflow.TriggerManual, todo("Check rent"))
	live.Name = "Live flow"
	f, api := members(t, temp, live)

	must[workflows.Ran](t)(api.Run(t.Context(), "temp", "run-temp"))
	must[workflows.Ran](t)(api.Run(t.Context(), "live", "run-live"))

	byWorkflow := func(t *testing.T) map[string]workflows.Run {
		t.Helper()
		history := must[workflows.Runs](t)(api.Runs(t.Context(), 10))
		out := make(map[string]workflows.Run, len(history.Runs))
		for _, r := range history.Runs {
			out[r.WorkflowID] = r
		}
		return out
	}

	runs := byWorkflow(t)
	if runs["temp"].Deleted || runs["temp"].Name != "Temp flow" || runs["live"].Deleted || runs["live"].Name != "Live flow" {
		t.Fatalf("before delete: got temp=%+v live=%+v", runs["temp"], runs["live"])
	}

	receipt := must[kernel.Receipt](t)(api.Remove(t.Context(), "temp"))
	runs = byWorkflow(t)
	if !runs["temp"].Deleted || runs["temp"].Name != "" {
		t.Errorf("after delete: temp run should be marked deleted with empty name, got %+v", runs["temp"])
	}
	if runs["live"].Deleted || runs["live"].Name != "Live flow" {
		t.Errorf("after delete: live run changed unexpectedly: %+v", runs["live"])
	}

	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatalf("undo remove: %v", err)
	}
	runs = byWorkflow(t)
	if runs["temp"].Deleted || runs["temp"].Name != "Temp flow" {
		t.Errorf("after undo: temp run should be restored, got %+v", runs["temp"])
	}

	draft := formOf(t, api, workflows.Seed{}).Draft
	draft.Name = "Draft only"
	draft.Actions = []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "Preview task"}}
	tried := must[workflows.Run](t)(api.Try(t.Context(), draft))
	if tried.Deleted {
		t.Errorf("try on unsaved draft should not be marked deleted: %+v", tried)
	}
}
