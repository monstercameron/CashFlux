// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// flowName is what a workflow is called. The two that exist once have no name of their own.
func flowName(ctx context.Context, id, name string) string {
	switch {
	case name != "":
		return name
	case id == workflows.RoundUpID:
		return i18n.T(ctx, "web.studio.flow.ready.round-up")
	case id == workflows.SpareMoneyID:
		return i18n.T(ctx, "web.studio.flow.spare")
	}
	return i18n.T(ctx, "web.studio.flow.noName")
}

// startText says what starts a workflow: "Every month".
func startText(ctx context.Context, start workflows.Start) string {
	if start.Kind == workflows.StartScheduled {
		return i18n.T(ctx, "web.studio.flow.every."+string(start.Every))
	}
	return i18n.T(ctx, "web.studio.flow.start."+string(start.Kind))
}

// flowSteps is a workflow from its start to its last action, as one path to read down.
func flowSteps(ctx context.Context, draft workflows.Draft, names map[string]string, compared *workflows.Compared, currency string) h.Node {
	steps := []widgets.FlowStep{{Kind: widgets.FlowStart, Label: kit.Lit(startText(ctx, draft.Start))}}
	if only := onlyText(ctx, draft, compared); only != "" {
		step := widgets.FlowStep{Kind: widgets.FlowCondition, Label: kit.Lit(only)}
		if draft.Formula != "" { // its numbers do not say it
			step.Detail = kit.Msg("web.studio.flow.only.in", i18n.Str("currency", currency))
		}
		steps = append(steps, step)
	}
	for _, action := range draft.Actions {
		label := previewTokens(ctx, actionText(ctx, action, names))
		detail := previewTokens(ctx, action.Notes)
		steps = append(steps, widgets.FlowStep{Label: kit.Lit(label), Detail: kit.Lit(detail)})
	}
	return widgets.FlowSteps(ctx, widgets.FlowStepsOpts{Label: kit.Msg("web.studio.flow.does"), Steps: steps})
}

// txnTokenKeys maps workflow template tokens to localized placeholder names for read-only previews.
var txnTokenKeys = []string{
	"txn_payee_typical", "txn_vs_typical", "txn_amount", "txn_abs",
	"txn_payee", "txn_desc", "txn_tags", "txn_account", "txn_category",
}

// previewTokens replaces raw {{txn_*}} template tokens with localized human-readable placeholders
// so workflow previews read cleanly without altering the saved workflow template syntax.
func previewTokens(ctx context.Context, text string) string {
	if !strings.Contains(text, "{{txn_") {
		return text
	}
	for _, token := range txnTokenKeys {
		raw := "{{" + token + "}}"
		if strings.Contains(text, raw) {
			text = strings.ReplaceAll(text, raw, i18n.T(ctx, "web.studio.flow.token."+token))
		}
	}
	return text
}

// onlyText is the condition in words, or the formula it is written as.
func onlyText(ctx context.Context, draft workflows.Draft, compared *workflows.Compared) string {
	if draft.Only == nil {
		if draft.Formula == "" {
			return ""
		}
		return i18n.T(ctx, "web.studio.flow.only.formula", i18n.Str("formula", draft.Formula))
	}
	name := draft.Only.Name
	if compared != nil {
		name = comparedName(ctx, *compared)
	}
	return i18n.T(ctx, "web.studio.flow.only."+string(draft.Only.Is), i18n.Str("figure", name), i18n.Str("value", clauseValue(ctx, *draft.Only)))
}

func clauseValue(ctx context.Context, clause workflows.Clause) string {
	switch {
	case clause.Amount != nil:
		return design.AmountText(*clause.Amount)
	case clause.Hundredths != nil:
		return numberText(ctx, int64(*clause.Hundredths))
	}
	return clause.Text
}

func comparedName(ctx context.Context, figure workflows.Compared) string {
	if figure.Title != "" {
		return figure.Title
	}
	return design.Wording(ctx, figure.Code, figure.Args...)
}

// comparedIn is the figure in the condition of a draft, from what its form can choose.
func comparedIn(form workflows.Form, draft workflows.Draft) *workflows.Compared {
	if draft.Only == nil {
		return nil
	}
	if at := slices.IndexFunc(form.Figures, func(f workflows.Compared) bool { return f.Name == draft.Only.Name }); at >= 0 {
		return &form.Figures[at]
	}
	return nil
}

func namesOf(form workflows.Form) map[string]string {
	names := map[string]string{}
	for _, one := range slices.Concat(form.Accounts, form.Categories) {
		names[one.ID] = one.Name
	}
	return names
}

// actionText says what an action does. A record that was deleted is named as such.
func actionText(ctx context.Context, action workflows.Action, names map[string]string) string {
	name := func(id string) string {
		if name := names[id]; name != "" || id == "" {
			return name
		}
		return i18n.T(ctx, "web.studio.any.deleted")
	}
	key := "web.studio.flow.do." + string(action.Kind)
	switch action.Kind {
	case workflows.ActionCreateTask:
		return i18n.T(ctx, key, i18n.Str("title", action.Title))
	case workflows.ActionNotify, workflows.ActionAgentRun:
		return i18n.T(ctx, key, i18n.Str("text", action.Text))
	case workflows.ActionSetCategory:
		return i18n.T(ctx, key, i18n.Str("category", name(action.CategoryID)))
	case workflows.ActionAddTag:
		return i18n.T(ctx, key, i18n.Str("tag", action.Tag))
	case workflows.ActionRoundUp:
		if action.FromAccountID == "" || action.ToAccountID == "" {
			return i18n.T(ctx, key+".open", i18n.Int("step", action.Step))
		}
		return i18n.T(ctx, key, i18n.Int("step", action.Step), i18n.Str("from", name(action.FromAccountID)), i18n.Str("to", name(action.ToAccountID)))
	case workflows.ActionTransfer, workflows.ActionSpareMoney:
		if action.Amount == nil {
			return i18n.T(ctx, key+".gone")
		}
		return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(*action.Amount)), i18n.Str("from", name(action.FromAccountID)), i18n.Str("to", name(action.ToAccountID)))
	}
	return i18n.T(ctx, key)
}

// effectText says what an action of a run moved or did. The two that work their amount out are then
// like any other transfer.
func effectText(ctx context.Context, effect workflows.Effect) string {
	action := effect.Action
	if (action.Kind == workflows.ActionApplyRules || action.Kind == workflows.ActionPostRecurring) && effect.Count > 0 {
		key := "web.studio.flow.do." + string(action.Kind) + ".done"
		if effect.State == workflows.Would {
			key = "web.studio.flow.do." + string(action.Kind) + ".would"
		}
		return i18n.Plural(ctx, key, float64(effect.Count), design.Count("count", effect.Count))
	}
	worked := action.Kind == workflows.ActionRoundUp || action.Kind == workflows.ActionSpareMoney
	if moved := effect.State == workflows.Would || effect.State == workflows.Done; worked && moved && action.Amount != nil {
		action.Kind = workflows.ActionTransfer
	}
	return actionText(ctx, action, effect.Names)
}

// runText sums up a run in one sentence: why nothing was done, or how much was.
func runText(ctx context.Context, run workflows.Run) string {
	switch {
	case run.Reason != "":
		return reasonText(ctx, run.Reason, run.Args)
	case run.Failed:
		for _, effect := range run.Effects {
			if effect.State == workflows.Failed {
				return reasonText(ctx, effect.Reason, effect.Args)
			}
		}
		return i18n.T(ctx, "web.studio.flow.run.failed")
	case !run.Matched:
		return i18n.T(ctx, "web.studio.flow.run.notMet")
	}
	var parts []string
	updated := 0
	for _, effect := range run.Effects {
		if effect.Action.Kind == workflows.ActionApplyRules && effect.State == workflows.Done {
			updated += effect.Count
		}
	}
	if updated > 0 {
		parts = append(parts, i18n.Plural(ctx, "web.studio.flow.run.updated", float64(updated), design.Count("count", updated)))
	}
	if run.Done > 0 || run.Skipped == 0 {
		if updated == 0 || run.Done > 1 {
			parts = append(parts, i18n.Plural(ctx, "web.studio.flow.run.done", float64(run.Done), design.Count("count", run.Done)))
		}
	}
	if run.Skipped > 0 {
		parts = append(parts, i18n.Plural(ctx, "web.studio.flow.run.skipped", float64(run.Skipped), design.Count("count", run.Skipped)))
	}
	return strings.Join(parts, " ")
}

func reasonText(ctx context.Context, reason string, args []string) string {
	if reason == "" {
		return i18n.T(ctx, "web.studio.flow.run.failed")
	}
	words := make([]any, len(args))
	for i, arg := range args {
		words[i] = arg
	}
	return design.Wording(ctx, reason, words...)
}

// runRow is one run in a list.
func runRow(ctx context.Context, run workflows.Run, today time.Time) design.Row {
	row := design.Row{
		ID: run.ID, Title: design.Day(ctx, run.Day, today), Detail: runText(ctx, run),
	}
	if run.Transaction != nil {
		row.Facts = append(row.Facts, design.Fact{Text: transactionText(ctx, *run.Transaction)})
	}
	if run.Failed {
		row.Detail, row.Note, row.NoteTone = "", row.Detail, design.Bad
	}
	return row
}

func transactionText(ctx context.Context, about workflows.Transaction) string {
	return i18n.T(ctx, "web.studio.flow.about", i18n.Str("payee", about.Payee), i18n.Str("amount", design.AmountText(about.Amount)))
}

// runBody is everything a run did or would do, one action after the other, with why one was left out.
func runBody(ctx context.Context, run workflows.Run) h.Node {
	var parts []func(context.Context) h.Node
	say := func(text string) {
		parts = append(parts, func(context.Context) h.Node { return h.P(ds.Prose, h.T(text)) })
	}
	if run.Transaction != nil {
		say(i18n.T(ctx, "web.studio.flow.tried", i18n.Str("transaction", transactionText(ctx, *run.Transaction))))
	}
	if run.Reason != "" || !run.Matched || len(run.Effects) == 0 {
		say(runText(ctx, run))
	}
	if len(run.Effects) > 0 {
		rows := make([]design.Row, len(run.Effects))
		for i, effect := range run.Effects {
			rows[i] = design.Row{ID: strconv.Itoa(i), Title: effectText(ctx, effect), Detail: i18n.T(ctx, "web.studio.flow.state."+string(effect.State))}
			if effect.Arrives != nil {
				rows[i].Facts = append(rows[i].Facts, design.Fact{Text: rows[i].Detail}, design.Fact{Text: i18n.T(ctx, "web.studio.flow.arrives", i18n.Str("amount", design.AmountText(*effect.Arrives)))})
				rows[i].Detail = ""
			}
			if effect.Reason != "" {
				rows[i].Note = reasonText(ctx, effect.Reason, effect.Args)
			}
			if effect.State == workflows.Failed {
				rows[i].NoteTone = design.Bad
			}
		}
		parts = append(parts, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.flow.would"), Plain: true, Rows: rx.Const(rows)})
		})
	}
	return stacked(ctx, parts...)
}
