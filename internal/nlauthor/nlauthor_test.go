// SPDX-License-Identifier: MIT

package nlauthor

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestCompileWorkflowValidatesCondition(t *testing.T) {
	known := func(name string) bool { return name == "txn_abs" }
	in := WorkflowInput{
		ID: "w1", Name: "Big spend review", Enabled: true,
		Trigger:   workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Condition: "txn_abs > 500",
		Actions:   []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "Review large charge"}},
	}
	wf, errs := CompileWorkflow(in, known)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if wf.Condition != "txn_abs > 500" || wf.Trigger.Kind != workflow.TriggerTxnAdded {
		t.Fatalf("workflow = %+v", wf)
	}
}

func TestCompileWorkflowRejectsUnknownVariable(t *testing.T) {
	known := func(name string) bool { return false }
	in := WorkflowInput{
		ID: "w1", Name: "x",
		Trigger:   workflow.Trigger{Kind: workflow.TriggerTxnAdded},
		Condition: "nonsense_var > 1",
		Actions:   []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "t"}},
	}
	_, errs := CompileWorkflow(in, known)
	if len(errs) == 0 || !strings.Contains(strings.Join(errs, " "), "condition isn't valid") {
		t.Fatalf("expected condition error, got: %v", errs)
	}
}

func TestCompileWorkflowRejectsSyntaxError(t *testing.T) {
	in := WorkflowInput{
		ID: "w1", Name: "x",
		Trigger:   workflow.Trigger{Kind: workflow.TriggerScheduled},
		Condition: "income >",
		Actions:   []workflow.Action{{Kind: workflow.ActionNotify, Message: "hi"}},
	}
	_, errs := CompileWorkflow(in, nil) // nil known still parses
	if len(errs) == 0 {
		t.Fatalf("expected syntax error")
	}
}

func TestCompileWorkflowStructuralValidation(t *testing.T) {
	in := WorkflowInput{
		ID: "w1", Name: "x",
		Trigger: workflow.Trigger{Kind: workflow.TriggerManual},
		// no actions -> workflow.Validate should complain
	}
	_, errs := CompileWorkflow(in, nil)
	if len(errs) == 0 || !strings.Contains(strings.Join(errs, " "), "at least one action") {
		t.Fatalf("expected structural error, got: %v", errs)
	}
}
