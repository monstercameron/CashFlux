// SPDX-License-Identifier: MIT

// Package nlauthor compiles natural-language authoring requests into a validated
// automation Workflow (AG4). The assistant's tools parse the model's structured arguments,
// resolve names to IDs, and hand the resolved pieces here; this package assembles
// the typed object and validates it (a workflow condition through the SAME
// formula language the engine evaluates, so an invalid condition is rejected
// before it can ever be saved).
//
// Pure Go, no syscall/js — unit-tested natively. It never persists anything and
// never assigns identity beyond what the caller passes in; the wasm layer owns id
// generation, name resolution, and the approval/preview loop.
package nlauthor

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// WorkflowInput is the resolved shape of a natural-language workflow request.
// Condition is an optional formula-language expression (the engine's condition
// language); Actions are already resolved to typed workflow.Action values.
type WorkflowInput struct {
	ID        string
	Name      string
	Trigger   workflow.Trigger
	Condition string
	Actions   []workflow.Action
	Enabled   bool
}

// CompileWorkflow assembles a workflow.Workflow from resolved input, validating
// its condition through formula.Validate (against the known-variable predicate)
// BEFORE building — the engine's conditions ARE the formula language, so an
// unknown variable or a syntax error is caught here rather than at run time — and
// then running the workflow engine's own structural Validate. known reports
// whether a variable name is part of the live engine surface (pass
// app.WorkflowVariableNamesFor as a set); a nil known skips the general reference
// check but still parses the expression and rejects transaction-only variables
// on other triggers. Returns the workflow and any plain-English
// problems (empty when valid and safe to save).
func CompileWorkflow(in WorkflowInput, known func(name string) bool) (workflow.Workflow, []string) {
	wf := workflow.Workflow{
		ID:        strings.TrimSpace(in.ID),
		Name:      strings.TrimSpace(in.Name),
		Enabled:   in.Enabled,
		Trigger:   in.Trigger,
		Condition: strings.TrimSpace(in.Condition),
		Actions:   in.Actions,
	}
	var errs []string
	if cond := wf.Condition; cond != "" {
		knownForTrigger := func(name string) bool {
			if workflow.IsTransactionVariable(name) && wf.Trigger.Kind != workflow.TriggerTxnAdded {
				return false
			}
			return known == nil || known(name)
		}
		if err := formula.Validate(cond, knownForTrigger); err != nil {
			errs = append(errs, "The condition isn't valid: "+err.Error())
		}
	}
	errs = append(errs, workflow.Validate(wf)...)
	return wf, errs
}
