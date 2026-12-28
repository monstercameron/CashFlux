// SPDX-License-Identifier: MIT

package workflow

import (
	"strings"
	"testing"
	"time"
)

func TestMatch(t *testing.T) {
	wf := Workflow{Trigger: Trigger{Kind: TriggerTxnAdded}}
	if !Match(wf.Trigger, TriggerTxnAdded) {
		t.Error("should match txn-added")
	}
	if Match(wf.Trigger, TriggerManual) {
		t.Error("should not match manual")
	}
}

func TestEval(t *testing.T) {
	ctx := Context{Vars: map[string]float64{"expense": 3000, "income": 2000}}
	if ok, err := Eval("", ctx); !ok || err != nil {
		t.Errorf("empty condition should hold: %v %v", ok, err)
	}
	if ok, err := Eval("expense > income", ctx); !ok || err != nil {
		t.Errorf("expense>income should hold: %v %v", ok, err)
	}
	if ok, _ := Eval("income > expense", ctx); ok {
		t.Error("income>expense should not hold")
	}
	if ok, _ := Eval("expense", ctx); !ok {
		t.Error("non-zero number should be truthy")
	}
	if ok, _ := Eval("expense - expense", ctx); ok {
		t.Error("zero should be falsy")
	}
	if _, err := Eval("unknownvar > 1", ctx); err == nil {
		t.Error("unknown var should error")
	}
}

// Per-transaction conditions: amount + string matching on payee/category — the
// thing that makes txn-added genuinely useful.
func TestEvalPerTransaction(t *testing.T) {
	ctx := Context{
		Vars: map[string]float64{"txn_amount": -250, "txn_abs": 250},
		Strs: map[string]string{"txn_payee": "BISTRO ROMA", "txn_category": "Dining"},
	}
	cases := []struct {
		cond string
		want bool
	}{
		{"txn_abs > 200", true},
		{"txn_abs > 500", false},
		{`txn_category == "Dining"`, true},
		{`txn_category == "Groceries"`, false},
		{`contains(txn_payee, "bistro")`, true}, // case-insensitive
		{`txn_amount < 0`, true},                // it's an expense
	}
	for _, c := range cases {
		got, err := Eval(c.cond, ctx)
		if err != nil {
			t.Errorf("Eval(%q) error: %v", c.cond, err)
			continue
		}
		if got != c.want {
			t.Errorf("Eval(%q) = %v, want %v", c.cond, got, c.want)
		}
	}
}

func TestPlan(t *testing.T) {
	wf := Workflow{
		ID: "w1", Name: "Overspend alert", Trigger: Trigger{Kind: TriggerTxnAdded},
		Condition: "expense > income",
		Actions: []Action{
			{Kind: ActionCreateTask, Title: "Review spending", Notes: "You overspent"},
			{Kind: ActionApplyRules},
			{Kind: ActionNotify, Message: "Heads up: over budget"},
		},
	}
	// Condition holds → all actions planned.
	effs, matched, err := Plan(wf, Context{Vars: map[string]float64{"expense": 3000, "income": 2000}})
	if err != nil || !matched {
		t.Fatalf("expected match: %v %v", matched, err)
	}
	if len(effs) != 3 {
		t.Fatalf("want 3 effects, got %d", len(effs))
	}
	if effs[0].Kind != ActionCreateTask || effs[0].Title != "Review spending" ||
		effs[0].Summary != "Create task: Review spending" {
		t.Errorf("createTask effect wrong: %+v", effs[0])
	}
	if effs[2].Summary != "Notify: Heads up: over budget" {
		t.Errorf("notify summary wrong: %q", effs[2].Summary)
	}
	// Condition fails → no match, no effects.
	effs, matched, err = Plan(wf, Context{Vars: map[string]float64{"expense": 1000, "income": 2000}})
	if err != nil || matched || effs != nil {
		t.Errorf("expected no match: %v %v %v", matched, err, effs)
	}
	// Bad condition → error.
	if _, _, err := Plan(Workflow{Condition: "income +"}, Context{Vars: map[string]float64{"income": 1}}); err == nil {
		t.Error("bad condition should error")
	}
}

// Transaction-mutating actions carry the triggering transaction id and resolved
// fields from the context.
func TestPlanTxnActions(t *testing.T) {
	wf := Workflow{
		ID: "w", Name: "Route dining", Trigger: Trigger{Kind: TriggerTxnAdded},
		Actions: []Action{
			{Kind: ActionSetCategory, CategoryID: "cat-dining"},
			{Kind: ActionAddTag, Tag: "eating-out"},
			{Kind: ActionFlagReview},
		},
	}
	effs, matched, err := Plan(wf, Context{TxnID: "txn-1", Vars: map[string]float64{}})
	if err != nil || !matched || len(effs) != 3 {
		t.Fatalf("plan: %v %v %d", err, matched, len(effs))
	}
	if effs[0].Kind != ActionSetCategory || effs[0].TxnID != "txn-1" || effs[0].CategoryID != "cat-dining" {
		t.Errorf("setCategory effect wrong: %+v", effs[0])
	}
	if effs[1].TxnID != "txn-1" || effs[1].Tag != "eating-out" {
		t.Errorf("addTag effect wrong: %+v", effs[1])
	}
	if effs[2].Tag != ReviewTag || effs[2].TxnID != "txn-1" {
		t.Errorf("flagReview effect wrong: %+v", effs[2])
	}
}

func TestValidate(t *testing.T) {
	good := Workflow{ID: "w", Name: "n", Trigger: Trigger{Kind: TriggerManual},
		Actions: []Action{{Kind: ActionApplyRules}}}
	if errs := Validate(good); errs != nil {
		t.Errorf("valid workflow flagged: %v", errs)
	}
	if errs := Validate(Workflow{Trigger: Trigger{Kind: "bogus"}}); len(errs) == 0 {
		t.Error("bogus workflow should be invalid")
	}
	// CreateTask without a title is invalid.
	noTitle := Workflow{ID: "w", Name: "n", Trigger: Trigger{Kind: TriggerManual},
		Actions: []Action{{Kind: ActionCreateTask}}}
	if errs := Validate(noTitle); len(errs) == 0 {
		t.Error("createTask without title should be invalid")
	}
}

func TestAgentRunPlansAReadableSummary(t *testing.T) {
	e := PlanAction(Action{Kind: ActionAgentRun, Prompt: "Summarise my week"}, Context{})
	if e.Prompt != "Summarise my week" {
		t.Fatalf("prompt = %q", e.Prompt)
	}
	if !strings.Contains(e.Summary, "Summarise my week") {
		t.Fatalf("summary = %q", e.Summary)
	}
}

func TestAgentRunPromptExpandsAgainstLiveFigures(t *testing.T) {
	// A scheduled question can carry the numbers it is asking about, the same way
	// a scheduled notification can.
	e := PlanAction(Action{Kind: ActionAgentRun, Prompt: "We spent {{spend}} — unusual?"},
		Context{Vars: map[string]float64{"spend": 312}})
	if strings.Contains(e.Prompt, "{{") {
		t.Fatalf("prompt was not expanded: %q", e.Prompt)
	}
	if !strings.Contains(e.Prompt, "312") {
		t.Fatalf("prompt = %q, want the live figure", e.Prompt)
	}
}

func TestAnAgentRunWithNoQuestionSaysSoRatherThanLookingEmpty(t *testing.T) {
	e := PlanAction(Action{Kind: ActionAgentRun}, Context{})
	if !strings.Contains(e.Summary, "no question") {
		t.Fatalf("summary = %q", e.Summary)
	}
}

func TestALongScheduledQuestionIsTruncatedOnARuneBoundary(t *testing.T) {
	// A summary is a label, not a transcript — and cutting mid-rune would print
	// mojibake in the run log.
	long := strings.Repeat("héllo wörld ", 20)
	e := PlanAction(Action{Kind: ActionAgentRun, Prompt: long}, Context{})
	if strings.Contains(e.Summary, "�") {
		t.Fatalf("summary split a rune: %q", e.Summary)
	}
	if len([]rune(e.Summary)) > summaryPromptLimit+40 {
		t.Fatalf("summary is %d runes", len([]rune(e.Summary)))
	}
}

func TestAnAgentRunWithoutAQuestionIsRejectedAtSave(t *testing.T) {
	// Otherwise it fires on cadence forever, does nothing, and never says why.
	errs := Validate(Workflow{
		ID: "w", Name: "Friday review",
		Trigger: Trigger{Kind: TriggerScheduled},
		Actions: []Action{{Kind: ActionAgentRun}},
	})
	found := false
	for _, e := range errs {
		if strings.Contains(e, "needs a question") {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want one about the missing question", errs)
	}
}

func TestAnAgentRunWithAQuestionValidates(t *testing.T) {
	errs := Validate(Workflow{
		ID: "w", Name: "Friday review",
		Trigger: Trigger{Kind: TriggerScheduled},
		Actions: []Action{{Kind: ActionAgentRun, Prompt: "summarise my week"}},
	})
	if len(errs) != 0 {
		t.Fatalf("errors = %v, want none", errs)
	}
}

// The due dates of bills count from the day on which a workflow that waits for them was made or switched on.
func TestBegun(t *testing.T) {
	today := time.Date(2026, time.March, 9, 18, 0, 0, 0, time.FixedZone("UTC-5", -5*60*60))
	first, earlier := time.Date(2026, time.March, 9, 0, 0, 0, 0, time.UTC), time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	flow := func(on bool, kind TriggerKind, since time.Time) Workflow {
		return Workflow{ID: "w", Enabled: on, Trigger: Trigger{Kind: kind, Since: since}}
	}
	for name, tc := range map[string]struct {
		now, before Workflow
		want        time.Time
	}{
		"new":                       {flow(true, TriggerBillDue, time.Time{}), Workflow{}, first},
		"new and off":               {flow(false, TriggerBillDue, time.Time{}), Workflow{}, time.Time{}},
		"a copy with an old day":    {flow(true, TriggerBillDue, earlier), Workflow{}, first},
		"switched on":               {flow(true, TriggerBillDue, time.Time{}), flow(false, TriggerBillDue, time.Time{}), first},
		"switched off":              {flow(false, TriggerBillDue, earlier), flow(true, TriggerBillDue, earlier), time.Time{}},
		"renamed":                   {flow(true, TriggerBillDue, time.Time{}), flow(true, TriggerBillDue, earlier), earlier},
		"of an earlier version":     {flow(true, TriggerBillDue, time.Time{}), flow(true, TriggerBillDue, time.Time{}), time.Time{}},
		"with another start before": {flow(true, TriggerBillDue, time.Time{}), flow(true, TriggerScheduled, time.Time{}), first},
		"with another start now":    {flow(true, TriggerScheduled, earlier), flow(true, TriggerBillDue, earlier), time.Time{}},
	} {
		if got := Begun(tc.now, tc.before, today).Trigger.Since; !got.Equal(tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
