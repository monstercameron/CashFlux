// SPDX-License-Identifier: MIT

//go:build js && wasm

// COORDINATOR: register via append(tools, agToolsAuthoring(app, base, rates)...) in buildChatTools

package screens

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/nlauthor"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// assistantObjectArgs requires one object and rejects unknown or mistyped fields.
func assistantObjectArgs(raw json.RawMessage, out any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return fmt.Errorf("arguments must be one JSON object")
	}
	if err := assistantDataArgs(raw, out); err != nil {
		return err
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	return assistantArgumentShape(value, reflect.TypeOf(out).Elem())
}

// JSON's null and case-insensitive struct field matching are more permissive
// than these tool schemas. Check their shape after typed decoding as well.
func assistantArgumentShape(value any, target reflect.Type) error {
	if value == nil {
		return fmt.Errorf("null is not allowed in these tool arguments")
	}
	switch v := value.(type) {
	case map[string]any:
		if target.Kind() != reflect.Struct {
			return nil // RawMessage fields perform their own value validation.
		}
		fields := map[string]reflect.Type{}
		for i := range target.NumField() {
			field := target.Field(i)
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			fields[name] = field.Type
		}
		for name, child := range v {
			fieldType, ok := fields[name]
			if !ok {
				return fmt.Errorf("unknown argument %q", name)
			}
			if err := assistantArgumentShape(child, fieldType); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	case []any:
		if target.Kind() == reflect.Slice {
			for _, child := range v {
				if err := assistantArgumentShape(child, target.Elem()); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// agToolsAuthoring exposes natural-language rule authoring (AG3) and workflow
// authoring (AG4) as mutating assistant tools. The model turns the user's plain
// English into structured arguments; these tools resolve names to IDs, compile the
// typed domain object through the pure nlauthor helpers (a workflow condition is
// validated through the SAME formula language the engine runs, before saving), and
// preview the compiled result and current match count for approval. Saving a rule
// leaves existing transactions unchanged.
func agToolsAuthoring(app *appstate.App, base string, rates currency.Rates) []chatTool {
	resolveCategory := func(name string) (domain.Category, bool) {
		q := strings.ToLower(strings.TrimSpace(name))
		var exact, partial []domain.Category
		for _, c := range app.Categories() {
			if strings.ToLower(c.Name) == q {
				exact = append(exact, c)
			} else if q != "" && strings.Contains(strings.ToLower(c.Name), q) {
				partial = append(partial, c)
			}
		}
		if len(exact) == 1 {
			return exact[0], true
		}
		if len(exact) == 0 && len(partial) == 1 {
			return partial[0], true
		}
		return domain.Category{}, false
	}
	catNames := func() string {
		cats := app.Categories()
		ns := make([]string, 0, len(cats))
		for _, c := range cats {
			ns = append(ns, c.Name)
		}
		return strings.Join(ns, ", ")
	}
	type wfActionArg struct {
		Kind     string `json:"kind"`
		Title    string `json:"title"`
		Message  string `json:"message"`
		Category string `json:"category"`
		Tag      string `json:"tag"`
	}
	type wfArgs struct {
		Name      string        `json:"name"`
		Trigger   string        `json:"trigger"`
		Condition string        `json:"condition"`
		Actions   []wfActionArg `json:"actions"`
	}
	buildActions := func(in []wfActionArg) ([]workflow.Action, []string) {
		var out []workflow.Action
		var errs []string
		for _, a := range in {
			act := workflow.Action{Kind: workflow.ActionKind(strings.TrimSpace(a.Kind))}
			unused := false
			switch act.Kind {
			case workflow.ActionCreateTask:
				act.Title, act.Notes = strings.TrimSpace(a.Title), strings.TrimSpace(a.Message)
				unused = a.Category != "" || a.Tag != ""
			case workflow.ActionNotify:
				act.Message = strings.TrimSpace(a.Message)
				if act.Message == "" {
					errs = append(errs, "A notification action needs a message.")
				}
				unused = a.Title != "" || a.Category != "" || a.Tag != ""
			case workflow.ActionSetCategory:
				if c, ok := resolveCategory(a.Category); ok {
					act.CategoryID = c.ID
				} else {
					errs = append(errs, "No unique category matching “"+a.Category+"” for the set-category action.")
				}
				unused = a.Title != "" || a.Message != "" || a.Tag != ""
			case workflow.ActionAddTag:
				act.Tag = strings.TrimSpace(a.Tag)
				unused = a.Title != "" || a.Message != "" || a.Category != ""
			case workflow.ActionFlagReview:
				unused = a.Title != "" || a.Message != "" || a.Category != "" || a.Tag != ""
			default:
				errs = append(errs, "Unsupported action kind “"+a.Kind+"”.")
			}
			if unused {
				errs = append(errs, "Action “"+a.Kind+"” includes fields that it does not use.")
			}
			out = append(out, act)
		}
		return out, errs
	}
	parseWorkflow := func(raw json.RawMessage, workflowID string) (wfArgs, workflow.Workflow, []string, bool) {
		var a wfArgs
		if err := assistantObjectArgs(raw, &a); err != nil {
			return a, workflow.Workflow{}, []string{err.Error()}, false
		}
		acts, actErrs := buildActions(a.Actions)
		trig := workflow.Trigger{Kind: workflow.TriggerKind(strings.TrimSpace(a.Trigger))}
		known := func(name string) bool { return false }
		names := app.WorkflowVariableNamesFor(trig.Kind)
		set := make(map[string]bool, len(names))
		for _, n := range names {
			set[n] = true
		}
		known = func(name string) bool { return set[name] }
		wf, errs := nlauthor.CompileWorkflow(nlauthor.WorkflowInput{
			ID: workflowID, Name: a.Name, Trigger: trig, Condition: a.Condition, Actions: acts, Enabled: true,
		}, known)
		errs = append(actErrs, errs...)
		return a, wf, errs, len(errs) == 0
	}

	type workflowPlan struct {
		wf   workflow.Workflow
		errs []string
		ok   bool
	}
	workflowPlans := map[string]workflowPlan{}
	prepareWorkflow := func(raw json.RawMessage) workflowPlan {
		workflowID := workflowPlans[string(raw)].wf.ID
		if workflowID == "" {
			workflowID = id.New()
		}
		_, wf, errs, ok := parseWorkflow(raw, workflowID)
		value := workflowPlan{wf, errs, ok}
		workflowPlans[string(raw)] = value
		return value
	}

	return []chatTool{
		assistantRuleTool(resolveCategory, catNames),
		{
			spec: ai.FunctionTool("create_workflow",
				"Author an automation WORKFLOW from a natural-language description. Choose a trigger (txn-added, scheduled, budget-exceeded, goal-reached, bill-due, manual), an optional condition in the formula language (e.g. txn_abs > 500 — validated before saving), and one or more actions (createTask, notify, setCategory, addTag, flagReview). Transaction-changing actions (setCategory/addTag/flagReview) require the txn-added trigger. Previews the compiled workflow before applying.",
				json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},"trigger":{"type":"string","enum":["txn-added","scheduled","budget-exceeded","goal-reached","bill-due","manual"]},"condition":{"type":"string","description":"optional formula over engine variables + txn_* fields, e.g. txn_abs > 500"},"actions":{"type":"array","items":{"type":"object","properties":{"kind":{"type":"string","enum":["createTask","notify","setCategory","addTag","flagReview"]},"title":{"type":"string"},"message":{"type":"string"},"category":{"type":"string"},"tag":{"type":"string"}},"required":["kind"],"additionalProperties":false}}},"required":["name","trigger","actions"],"additionalProperties":false}`)),
			mutates: true,
			preview: func(raw json.RawMessage) string {
				value := prepareWorkflow(raw)
				if !value.ok {
					return "Can't create that workflow: " + strings.Join(value.errs, " ")
				}
				return describeWorkflow(value.wf, app.Categories())
			},
			run: func(raw json.RawMessage) string {
				value, exists := workflowPlans[string(raw)]
				if !exists {
					value = prepareWorkflow(raw)
				}
				if !value.ok {
					return "Can't create that workflow: " + strings.Join(value.errs, " ")
				}
				for _, existing := range app.Workflows() {
					if existing.ID == value.wf.ID {
						if reflect.DeepEqual(existing, value.wf) {
							return "That workflow is already saved; nothing changed." + openLink("/workflows", existing.ID)
						}
						return "That workflow changed after the preview; review it again. Nothing changed."
					}
				}
				_, live, _, valid := parseWorkflow(raw, value.wf.ID)
				if !valid || !reflect.DeepEqual(live, value.wf) {
					return "The workflow's inputs changed after the preview; review it again. Nothing changed."
				}
				if app != appstate.Default {
					// The kernel saves in the open household, and this was checked against another one.
					return "Couldn't save the workflow: another household was opened after the preview. Nothing changed."
				}
				if problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) error {
					_, err := api.Add(ctx, draftOf(value.wf))
					return err
				}); problem != "" {
					return "Couldn't save the workflow: " + problem
				}
				return "Created the workflow: " + describeWorkflow(value.wf, app.Categories()) + openLink("/workflows", value.wf.ID)
			},
		},
	}
}

// describeWorkflow renders a compiled workflow in the editor's own vocabulary, so
// the preview teaches the DSL by example (AG4).
func describeWorkflow(wf workflow.Workflow, categories []domain.Category) string {
	s := fmt.Sprintf("Save enabled workflow %q (ID %s) — WHEN %s", wf.Name, wf.ID, wf.Trigger.Kind)
	if wf.Condition != "" {
		s += " AND (" + wf.Condition + ")"
	}
	for i, action := range wf.Actions {
		detail := ""
		switch action.Kind {
		case workflow.ActionCreateTask:
			detail = fmt.Sprintf("create to-do %q; notes %q", action.Title, action.Notes)
		case workflow.ActionNotify:
			detail = fmt.Sprintf("notify with message %q", action.Message)
		case workflow.ActionSetCategory:
			name := action.CategoryID
			for _, category := range categories {
				if category.ID == action.CategoryID {
					name = category.Name
				}
			}
			detail = fmt.Sprintf("set the triggering transaction's category to %q (category ID %s)", name, action.CategoryID)
		case workflow.ActionAddTag:
			detail = fmt.Sprintf("add tag %q to the triggering transaction", action.Tag)
		case workflow.ActionFlagReview:
			detail = fmt.Sprintf("add review tag %q to the triggering transaction", workflow.ReviewTag)
		}
		s += fmt.Sprintf("\n%d. %s", i+1, detail)
	}
	return s
}

// assistantRuleSpec describes create_rule to the model.
func assistantRuleSpec() ai.Tool {
	return ai.FunctionTool("create_rule",
		"Save a categorization rule for future rule application. Give a payee/description match phrase, a category name, optional tags, and an optional description rewrite. Approval saves only the rule; existing transactions are not recategorized.",
		json.RawMessage(`{"type":"object","properties":{"match":{"type":"string","description":"case-insensitive phrase in the payee/description, e.g. Trader Joe's"},"category":{"type":"string"},"tags":{"type":"array","items":{"type":"string"}},"rename_desc":{"type":"string","description":"optional: rewrite the matched transaction's description"}},"required":["match"],"additionalProperties":false}`))
}

// draftOf turns a workflow the assistant compiled into a draft for the kernel.
func draftOf(wf workflow.Workflow) workflows.OldDraft {
	draft := workflows.OldDraft{ID: wf.ID, Name: wf.Name, Enabled: wf.Enabled, Trigger: wf.Trigger.Kind, Condition: wf.Condition}
	for _, a := range wf.Actions {
		draft.Actions = append(draft.Actions, workflows.OldAction{Kind: a.Kind, Title: a.Title, Notes: a.Notes,
			Message: a.Message, CategoryID: a.CategoryID, Tag: a.Tag})
	}
	return draft
}
