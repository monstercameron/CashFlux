// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type (
	flowModel = *validate.TypedForm[workflows.Draft]
	flowField = widgets.FormField[workflows.Draft]
)

// What a new workflow starts from, besides the id of a ready one.
const (
	fromNothing = "empty"
	fromCopy    = "copy:"
)

// flowStarts is what a new workflow can begin with.
func (p *page) flowStarts(ctx context.Context) h.Node {
	data := design.Read(ctx, func(ctx context.Context) (workflows.Form, error) { return p.Workflows.Form(ctx, workflows.Seed{}) })
	return design.Load(ctx, design.LoadOpts[workflows.Form]{Data: data, Lines: 8, View: func(ctx context.Context, now rx.Getter[workflows.Form]) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return now(t).CanEdit }, func(ctx context.Context) h.Node { return p.flowOffers(ctx, now) }, p.onlyLooking)
	}})
}

// flowOffers are the ready workflows, and one of one's own.
func (p *page) flowOffers(ctx context.Context, now rx.Getter[workflows.Form]) h.Node {
	tongue := design.Tongue(ctx)
	return design.Record(ctx, design.RecordOpts{Sections: []design.Section{
		{Title: kit.Msg("web.studio.new.ready"), When: func(t *rx.Track) bool { return len(now(t).Ready) > 0 }, Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.new.ready"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				tongue(t)
				ids := now(t).Ready
				rows := make([]design.Row, len(ids))
				for i, id := range ids {
					key := "web.studio.flow.ready." + id
					rows[i] = design.Row{ID: id, Title: i18n.T(ctx, key), Detail: i18n.T(ctx, key+".text"), Href: newFlow(id).href()}
				}
				return rows
			}})
		}},
		{Title: kit.Msg("web.studio.flow.start.own"), Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.flow.start.own"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				tongue(t)
				return []design.Row{
					{ID: fromNothing, Title: i18n.T(ctx, "web.studio.flow.empty.start"), Detail: i18n.T(ctx, "web.studio.flow.empty.start.text"), Href: newFlow(fromNothing).href()},
					{ID: "transfer", Title: i18n.T(ctx, "web.studio.flow.transfer"), Detail: i18n.T(ctx, "web.studio.flow.transfer.text"), Href: "/accounts?open=transfer"},
				}
			}})
		}},
	}})
}

// flowForm adds a workflow or changes one.
func (p *page) flowForm(ctx context.Context, asked address) h.Node {
	seed := workflows.Seed{WorkflowID: asked.edit}
	if id, ok := strings.CutPrefix(asked.from, fromCopy); ok {
		seed.CopyID = id
	} else if asked.from != fromNothing {
		seed.ReadyID = asked.from
	}
	data := design.Read(ctx, func(ctx context.Context) (flowOpened, error) {
		form, err := p.Workflows.Form(ctx, seed)
		if errors.Is(err, kernel.ErrNotFound) {
			return flowOpened{missing: true}, nil
		}
		return flowOpened{Form: form}, err
	})
	return design.Load(ctx, design.LoadOpts[flowOpened]{Data: data, Lines: 8, View: func(ctx context.Context, _ rx.Getter[flowOpened]) h.Node {
		return design.Anew(ctx, follow(ctx, p, data, asked), sameFlow, func(ctx context.Context, form flowOpened) h.Node {
			switch {
			case form.missing:
				return design.Gone(ctx, p.close)
			case !form.CanEdit:
				return p.onlyLooking(ctx)
			}
			if seed.WorkflowID == "" {
				form.Draft.ID = design.Remembered(ctx, "id", func() string { return form.Draft.ID })
			}
			return p.flowEditor(ctx, seed, form.Form)
		})
	}})
}

// flowOpened is what the form of a workflow is made of. Missing means that the workflow does not exist.
type flowOpened struct {
	workflows.Form
	missing bool
}

// sameFlow compares them. A workflow that nobody has saved gets another id each time.
func sameFlow(a, b flowOpened) bool {
	if a.Stamp == "" {
		b.Draft.ID = a.Draft.ID
	}
	return design.Same(a, b)
}

// beginsWith is the draft that a form begins with, in the words of the page.
func beginsWith(ctx context.Context, seed workflows.Seed, draft workflows.Draft) workflows.Draft {
	switch {
	case seed.ReadyID != "" && draft.ID != workflows.RoundUpID:
		if draft.Name == "" {
			draft.Name = i18n.T(ctx, "web.studio.flow.ready."+seed.ReadyID)
		}
		draft.Actions = localizePresetActions(ctx, seed.ReadyID, draft.Actions)
	case seed == workflows.Seed{} && len(draft.Actions) == 0:
		draft.Actions = []workflows.Action{{Kind: actionKinds[0]}}
	case seed.CopyID != "":
		draft.Name = i18n.T(ctx, "web.studio.copyOf", i18n.Str("name", draft.Name))
	}
	return draft
}

// flowEditor is the form with what the workflow and the household have now.
func (p *page) flowEditor(ctx context.Context, seed workflows.Seed, form workflows.Form) h.Node {
	editor := design.EditorOpts[workflows.Draft]{
		Title: kit.Msg("web.studio.flow.new"), Initial: beginsWith(ctx, seed, form.Draft), Close: p.close, History: true, Says: p.wouldDo,
		SaveLabel: kit.Msg("web.studio.flow.save"), Saved: kit.Msg("web.studio.flow.saved"), Save: p.addsFlow(),
		Fields: func(model flowModel) []flowField { return flowFields(model, form) },
	}
	if seed.WorkflowID != "" {
		editor.Title, editor.Save = kit.Msg("web.studio.flow.edit"), p.replacesFlow(form.Stamp)
		editor.Reload = func(ctx context.Context) (workflows.Draft, func(context.Context, workflows.Draft) (kernel.Receipt, error), error) {
			newest, err := p.Workflows.Form(ctx, seed)
			return newest.Draft, p.replacesFlow(newest.Stamp), err
		}
		editor.RemoveLabel, editor.Removed = kit.Msg("web.studio.flow.remove"), kit.Msg("web.studio.flow.deleted")
		editor.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.Workflows.Remove(ctx, seed.WorkflowID) }
	}
	return design.Editor(ctx, editor)
}

type presetActionKey struct {
	title, notes, message string
}

// presetActionKeys mirrors the wfpreset catalog's action wording keys so pages only import internal/kernel.
var presetActionKeys = map[string][]presetActionKey{
	"subscription-price-change": {{title: "wfpreset.priceChange.task.title", notes: "wfpreset.priceChange.task.notes"}},
	"overdue-bill-task":         {{title: "wfpreset.overdueBill.task.title", notes: "wfpreset.overdueBill.task.notes"}},
	"big-charge-review":         {{}, {message: "wfpreset.bigCharge.notify.msg"}},
	"monthly-reconciliation":    {{}, {title: "wfpreset.monthlyRecon.task.title", notes: "wfpreset.monthlyRecon.task.notes"}},
	"quarterly-account-update":  {{title: "wfpreset.quarterlyAccounts.task.title", notes: "wfpreset.quarterlyAccounts.task.notes"}},
}

// localizePresetActions replaces preset action templates with the active locale's wording.
func localizePresetActions(ctx context.Context, readyID string, actions []workflows.Action) []workflows.Action {
	keys := presetActionKeys[readyID]
	if len(keys) == 0 {
		return actions
	}
	out := slices.Clone(actions)
	for i := 0; i < len(out) && i < len(keys); i++ {
		if keys[i].title != "" {
			out[i].Title = design.Wording(ctx, keys[i].title)
		}
		if keys[i].notes != "" {
			out[i].Notes = design.Wording(ctx, keys[i].notes)
		}
		if keys[i].message != "" {
			out[i].Text = design.Wording(ctx, keys[i].message)
		}
	}
	return out
}

// onlyLooking stands in the place of a form for somebody who may not change anything.
func (p *page) onlyLooking(ctx context.Context) h.Node {
	return design.Record(ctx, design.RecordOpts{Answer: rx.Const([]design.Sentence{
		design.Say("web.studio.flow.say", design.Word("text", design.WhyViewOnly(ctx).Resolve(ctx))),
	})})
}

// addsFlow saves a new workflow and maps refusal problems to top-level controls so they clear on edit.
func (p *page) addsFlow() func(context.Context, workflows.Draft) (kernel.Receipt, error) {
	return func(ctx context.Context, draft workflows.Draft) (kernel.Receipt, error) {
		receipt, err := p.Workflows.Add(ctx, draft)
		return receipt, flowFieldErrors(err)
	}
}

// replacesFlow saves a workflow over the one with this stamp.
func (p *page) replacesFlow(stamp kernel.Stamp) func(context.Context, workflows.Draft) (kernel.Receipt, error) {
	return func(ctx context.Context, draft workflows.Draft) (kernel.Receipt, error) {
		receipt, err := p.Workflows.Edit(ctx, workflows.Edit{Draft: draft, Stamp: stamp})
		return receipt, flowFieldErrors(err)
	}
}

// flowFieldErrors attaches workflow action sub-field and unfielded refusal problems onto top-level
// controls ("start.kind" or "actions") so widgets.Form clears them as soon as the trigger or action
// changes.
func flowFieldErrors(err error) error {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return err
	}
	changed := false
	problems := slices.Clone(invalid.Problems)
	for i := range problems {
		field := problems[i].Field
		triggerCode := problems[i].Code == workflows.ProblemNeedsTransaction || problems[i].Code == workflows.ProblemTransferTrigger || problems[i].Code == workflows.ProblemRoundUp
		switch {
		case triggerCode && (field == "" || strings.HasPrefix(field, "actions.")):
			problems[i].Field = "start.kind"
			changed = true
		case field == "" || strings.HasPrefix(field, "actions."):
			problems[i].Field = "actions"
			changed = true
		}
	}
	if !changed {
		return err
	}
	return &kernel.InvalidError{Problems: problems}
}

// wouldDo tries a workflow as it stands in the form, on the household's own records. Nothing changes.
func (p *page) wouldDo(ctx context.Context, draft workflows.Draft) ([]design.Sentence, error) {
	run, err := p.Workflows.Try(ctx, draft)
	if err != nil {
		return nil, err
	}
	say := func(key, text string) design.Sentence { return design.Say(key, design.Word("text", text)) }
	var out []design.Sentence
	if run.Transaction != nil {
		out = append(out, say("web.studio.flow.say", i18n.T(ctx, "web.studio.flow.tried", i18n.Str("transaction", transactionText(ctx, *run.Transaction)))))
	}
	if run.Failed || !run.Matched || len(run.Effects) == 0 {
		return append(out, say("web.studio.flow.say", runText(ctx, run))), nil
	}
	for _, effect := range run.Effects {
		text := effectText(ctx, effect)
		if effect.State == workflows.Skipped {
			out = append(out, design.Say("web.studio.flow.say.skipped", design.Word("text", text), design.Word("why", reasonText(ctx, effect.Reason, effect.Args))))
			continue
		}
		out = append(out, say("web.studio.flow.say.would", text))
	}
	return out, nil
}

// startKinds and cadences are what can start a workflow.
var (
	startKinds = []workflows.StartKind{
		workflows.StartScheduled, workflows.StartTxnAdded, workflows.StartBillDue, workflows.StartBudgetExceeded,
		workflows.StartGoalReached, workflows.StartManual,
	}
	cadences = []workflows.Cadence{
		workflows.Daily, workflows.Weekly, workflows.Biweekly, workflows.Semimonthly, workflows.Monthly, workflows.Quarterly, workflows.Yearly,
	}
)

func flowFields(model flowModel, form workflows.Form) []flowField {
	type draft = workflows.Draft
	scheduled := func(t *rx.Track, _ func(string) string) bool {
		return model.Value(t).Start.Kind != workflows.StartScheduled
	}
	every := design.ChosenInput(model, widgets.Field{Name: "start.every", Label: kit.Msg("web.studio.flow.often"), Hidden: scheduled},
		func(d draft) string { return string(d.Start.Every) }, func(d *draft, v string) { d.Start.Every = workflows.Cadence(v) }, design.WordOptions("web.studio.flow.every.", cadences...))
	first := design.DayInput(model, widgets.Field{Name: "start.firstDay", Label: kit.Msg("web.studio.flow.first"), Hidden: scheduled},
		func(d draft) time.Time { return d.Start.FirstDay }, func(d *draft, v time.Time) { d.Start.FirstDay = v })
	on := design.SwitchInput(model, widgets.Field{Name: "on", Label: kit.Msg("web.studio.flow.turned")},
		func(d draft) bool { return d.On }, func(d *draft, v bool) { d.On = v })
	if model.Peek().ID == workflows.RoundUpID { // it has one name, one action and starts on the first of a month
		return []flowField{actionFields(model, form, []workflows.ActionKind{workflows.ActionRoundUp}, 1), on}
	}
	fields := []flowField{
		design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.studio.flow.name"), Required: true, MaxLength: 60},
			func(d draft) string { return d.Name }, func(d *draft, v string) { d.Name = v }),
		startKindField(model, form),
		every, first,
	}
	fields = append(fields, onlyFields(model, form)...)
	return append(fields, actionFields(model, form, actionKinds, mostActions), on)
}

func startKindField(model flowModel, form workflows.Form) flowField {
	type draft = workflows.Draft
	startOpts := design.WordOptions("web.studio.flow.start.", startKinds...)
	field := widgets.Field{Name: "start.kind", Label: kit.Msg("web.studio.flow.when"), Options: startOpts}
	field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
		first := true
		var prev []workflows.Action
		rx.WatchSync(ctx, func(t *rx.Track) {
			actions := model.Value(t).Actions
			if first {
				first, prev = false, slices.Clone(actions)
				return
			}
			if !reflect.DeepEqual(actions, prev) {
				prev = slices.Clone(actions)
				if !b.Error(rx.Untracked()).Zero() {
					b.Set(b.Value.Peek())
				}
			}
		})
		value := rx.New(b.Value.Peek())
		rx.WatchSync(ctx, func(t *rx.Track) { value.Set(b.Value.Get(t)) })
		return kit.Select(ctx, kit.SelectOpts{
			Common:   kit.Common{ID: b.ID, Disabled: b.Disabled, Description: b.Help, Attrs: []h.Item{h.Ref(b.Ref)}},
			Label:    b.Label,
			Value:    value,
			Options:  startOpts,
			Invalid:  func(t *rx.Track) bool { return !b.Error(t).Zero() },
			Error:    kit.Fn(func(t *rx.Track) string { return b.Error(t).Getter(ctx)(t) }),
			OnChange: b.Set,
		})
	}
	return design.ChosenInput(model, field,
		func(d draft) string { return string(d.Start.Kind) },
		func(d *draft, v string) {
			d.Start.Kind = workflows.StartKind(v)
			if d.Start.Kind == workflows.StartScheduled && d.Start.Every == "" {
				d.Start.Every = workflows.Monthly
			}
			if d.Start.Kind != workflows.StartTxnAdded && d.Only != nil {
				if at := slices.IndexFunc(form.Figures, func(f workflows.Compared) bool { return f.Name == d.Only.Name }); at >= 0 && form.Figures[at].OfTransaction {
					d.Only = nil
				}
			}
		}, startOpts)
}
