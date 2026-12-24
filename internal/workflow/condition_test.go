// SPDX-License-Identifier: MIT

package workflow

import (
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestSimpleClause(t *testing.T) {
	clear := map[string]Clause{
		"txn_abs > 100":                    {"txn_abs", Over, "100"},
		" txn_abs>=100 ":                   {"txn_abs", AtLeast, "100"},
		"net_worth < -5.50":                {"net_worth", Under, "-5.50"},
		"net_worth <= 5":                   {"net_worth", AtMost, "5"},
		`txn_payee == "Corner shop"`:       {"txn_payee", Equals, "Corner shop"},
		"txn_payee != 'Shop'":              {"txn_payee", Differs, "Shop"},
		`contains(txn_payee, "Corner sh")`: {"txn_payee", Contains, "Corner sh"},
	}
	for condition, want := range clear {
		if got, ok := SimpleClause(condition); !ok || got != want {
			t.Errorf("%q: got %+v, %v", condition, got, ok)
		}
	}
	for _, condition := range []string{
		"", "txn_abs", "> 5", "5 > txn_abs", "txn_abs >", `txn_payee == ""`, "a > 1 && b > 2", "a > b > c",
		"abs(txn) > 5", "txn_abs > max(1, 2)", "a = 5", "contains(txn_payee)", `contains(txn_payee, "")`,
		`contains(txn_payee, "a") && x`, `contains(txn_payee, "a", "b")`, `contains(lower(x), "a")`,
	} {
		if got, ok := SimpleClause(condition); ok {
			t.Errorf("%q counts as simple: %+v", condition, got)
		}
	}
}

func TestVariables(t *testing.T) {
	w := Workflow{Condition: "txn_abs > net_worth", Actions: []Action{
		{Title: "Ask about {{txn_payee}}", Notes: "It was {{ txn_abs }}, usually {{typical * 2}}"},
		{Message: "Not closed: {{oops"}, {Prompt: "{{broken (}} and {{income}}"},
	}}
	if got, want := Variables(w), []string{"income", "net_worth", "txn_abs", "txn_payee", "typical"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := Variables(Workflow{Condition: "(("}); len(got) != 0 {
		t.Errorf("got %q", got)
	}
}

func TestChangeTransaction(t *testing.T) {
	was := domain.Transaction{ID: "1", CategoryID: "food", Tags: []string{"old"}}
	cases := []struct {
		name    string
		t       domain.Transaction
		effect  Effect
		changed bool
		want    domain.Transaction
	}{
		{"category", was, Effect{Kind: ActionSetCategory, CategoryID: "fun"}, true, domain.Transaction{ID: "1", CategoryID: "fun", Tags: []string{"old"}}},
		{"same category", was, Effect{Kind: ActionSetCategory, CategoryID: "food"}, false, was},
		{"tag", was, Effect{Kind: ActionAddTag, Tag: " new "}, true, domain.Transaction{ID: "1", CategoryID: "food", Tags: []string{"old", "new"}}},
		{"same tag", was, Effect{Kind: ActionAddTag, Tag: "old"}, false, was},
		{"no tag", was, Effect{Kind: ActionAddTag, Tag: " "}, false, was},
		{"flag", was, Effect{Kind: ActionFlagReview, Tag: ReviewTag}, true, domain.Transaction{ID: "1", CategoryID: "food", Tags: []string{"old", ReviewTag}}},
		{"flag what was confirmed", domain.Transaction{ID: "1", Reviewed: true}, Effect{Kind: ActionFlagReview, Tag: ReviewTag}, false, domain.Transaction{ID: "1", Reviewed: true}},
		{"something else", was, Effect{Kind: ActionNotify}, false, was},
	}
	for _, c := range cases {
		got, changed := ChangeTransaction(c.t, c.effect)
		if changed != c.changed || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, %v", c.name, got, changed)
		}
	}
	if len(was.Tags) != 1 {
		t.Error("the original changed too")
	}
}

func TestIssues(t *testing.T) {
	transfer := Action{Kind: ActionTransfer, TransferFromAccountID: "checking", TransferToAccountID: "savings", TransferAmount: 5000}
	same := transfer
	same.TransferToAccountID = "checking"
	below := transfer
	below.TransferAmount = -100
	weekly := Trigger{Kind: TriggerScheduled, Cadence: domain.CadenceWeekly}
	added := Trigger{Kind: TriggerTxnAdded}
	cases := []struct {
		name    string
		trigger Trigger
		action  Action
		want    []Issue
	}{
		{"a transfer on a schedule", weekly, transfer, nil},
		{"a transfer by hand", Trigger{Kind: TriggerManual}, transfer, nil},
		{"a transfer to the same account", weekly, same, []Issue{{IssueTransferSame, 0}}},
		{"a transfer of less than nothing", weekly, below, []Issue{{IssueTransferAmount, 0}}},
		{"a transfer of nothing from nowhere", weekly, Action{Kind: ActionTransfer}, []Issue{{IssueTransferFrom, 0}, {IssueTransferTo, 0}, {IssueTransferAmount, 0}}},
		{"a transfer for every transaction", added, transfer, []Issue{{IssueNotOnAdditions, 0}}},
		{"a question for every transaction", added, Action{Kind: ActionAgentRun, Prompt: "Why?"}, []Issue{{IssueNotOnAdditions, 0}}},
		{"a tag without a transaction", weekly, Action{Kind: ActionAddTag, Tag: "x"}, []Issue{{IssueNeedsAddition, 0}}},
		{"empty tag and no transaction", weekly, Action{Kind: ActionAddTag, Tag: " "}, []Issue{{IssueTag, 0}, {IssueNeedsAddition, 0}}},
		{"no category", added, Action{Kind: ActionSetCategory}, []Issue{{IssueCategory, 0}}},
		{"no message", weekly, Action{Kind: ActionNotify, Message: " "}, []Issue{{IssueMessage, 0}}},
		{"unknown rhythm", Trigger{Kind: TriggerScheduled, Cadence: "hourly"}, transfer, []Issue{{IssueUnknownSchedule, -1}}},
		{"unknown trigger", Trigger{Kind: "sunrise"}, transfer, []Issue{{IssueTrigger, -1}}},
		{"unknown action", weekly, Action{Kind: "dance"}, []Issue{{IssueUnknownAction, 0}}},
	}
	for _, c := range cases {
		if got := Issues(Workflow{ID: "1", Name: "n", Trigger: c.trigger, Actions: []Action{c.action}}); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	if got, want := Issues(Workflow{Trigger: weekly}), []Issue{{IssueID, -1}, {IssueName, -1}, {IssueNoActions, -1}}; !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	twice := Workflow{ID: "1", Name: "n", Trigger: weekly, Actions: []Action{{Kind: ActionNotify}, {Kind: ActionNotify}}}
	if got := Validate(twice); !slices.Equal(got, []string{issueTexts[IssueMessage]}) {
		t.Errorf("got %q", got)
	}
}

func TestOncePerChange(t *testing.T) {
	if !OncePerChange(ActionApplyRules) || OncePerChange(ActionNotify) {
		t.Error("rules are applied once per change, and messages are written for every transaction")
	}
}

func TestMissing(t *testing.T) {
	ctx := Context{Vars: map[string]float64{"net_worth": 1}, Strs: map[string]string{"txn_payee": ""}}
	for text, want := range map[string]string{
		"Hello": "", "{{net_worth}} at {{txn_payee}}": "", "{{net_worth + gone}}": "gone", "{{also_gone}} {{gone}}": "also_gone", "{{net_worth": "",
	} {
		if got := Missing(Action{Notes: text}, ctx); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
