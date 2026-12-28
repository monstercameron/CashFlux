// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// flowShown is a workflow to read. Missing means that it does not exist.
type flowShown struct {
	workflows.Details
	missing bool
}

// flow is one workflow in the drawer: what it does, what it would do now and what it did last.
func (p *page) flow(ctx context.Context, id string) h.Node {
	data := design.Read(ctx, func(ctx context.Context) (flowShown, error) {
		found, err := p.Workflows.Workflow(ctx, id)
		if errors.Is(err, kernel.ErrNotFound) {
			return flowShown{missing: true}, nil
		}
		return flowShown{Details: found}, err
	})
	return design.Load(ctx, design.LoadOpts[flowShown]{Data: data, Lines: 8, View: func(ctx context.Context, now rx.Getter[flowShown]) h.Node {
		return design.Rewritten(ctx, func(t *rx.Track) string { return shape(now(t).Details) }, func(ctx context.Context) h.Node {
			shown := now(rx.Untracked())
			if shown.missing {
				return design.Gone(ctx, p.close)
			}
			return p.flowRecord(ctx, shown.Details)
		})
	}})
}

func (p *page) flowRecord(ctx context.Context, now workflows.Details) h.Node {
	once := now.ID == workflows.SpareMoneyID // it is set up on Accounts
	o := design.RecordOpts{Answer: rx.Const(flowAnswer(ctx, now))}
	did := design.Section{Title: kit.Msg("web.studio.flow.did"), When: rx.Const(len(now.Last) > 0), Body: func(ctx context.Context) h.Node {
		rows := make([]design.Row, len(now.Last))
		for i, run := range now.Last {
			rows[i] = runRow(ctx, run, now.Today)
		}
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.flow.did"), Plain: true, Rows: rx.Const(rows)})
	}}
	if now.Damaged { // what it does is lost
		if now.CanEdit {
			o.Main = &widgets.Action{ID: "delete", Label: kit.Msg("web.studio.flow.delete"), OnClick: func() { p.removeFlow(now.ID) }}
		}
		o.Sections = []design.Section{did}
		return design.Record(ctx, o)
	}
	if now.CanEdit {
		if now.OnlyOutgoing != nil && now.Stamp != "" {
			o.Attention = rx.Const([]design.Attention{{
				ID: "outgoing", Tone: design.Watch,
				Text: design.Say("web.studio.flow.onlyOutgoing"),
				Action: widgets.Action{ID: "outgoing", Label: kit.Msg("web.studio.flow.onlyOutgoing.use"), OnClick: func() {
					updated := now.Draft
					updated.Only, updated.Formula = now.OnlyOutgoing, ""
					p.do.Run(design.RunOpts{
						Do: func(ctx context.Context) (kernel.Receipt, error) {
							return p.Workflows.Edit(ctx, workflows.Edit{Draft: updated, Stamp: now.Stamp})
						},
						Done: kit.Msg("web.studio.flow.saved"),
					})
				}},
			}})
		}
		edit := widgets.Action{ID: "edit", Label: kit.Msg("web.studio.flow.change"), Href: address{view: workflowsView, edit: now.ID}.href()}
		if once {
			edit.Label, edit.Href = kit.Msg("web.studio.flow.spare.open"), "/accounts?open=spare"
		}
		if now.On {
			o.Main = &edit
		} else {
			o.Main = &widgets.Action{ID: "turnOn", Label: kit.Msg("web.studio.flow.turnOn"), OnClick: func() { p.turn(now.ID, true) }}
			o.Actions = append(o.Actions, edit)
		}
		if now.CanRun {
			o.Actions = append(o.Actions, widgets.Action{ID: "run", Label: kit.Msg("web.studio.flow.run"), OnClick: func() { p.runFlow(ctx, now) }})
		}
		entry := func(id string, does func()) {
			o.More = append(o.More, widgets.MenuEntry{ID: id, Label: kit.Msg("web.studio.flow." + id), OnSelect: does})
		}
		if now.On {
			entry("turnOff", func() { p.turn(now.ID, false) })
		}
		if !once {
			if now.ID != workflows.RoundUpID {
				entry("copy", func() { p.goTo(address{view: workflowsView, open: design.OpenNew, from: "copy:" + now.ID}) })
			}
			entry("delete", func() { p.removeFlow(now.ID) })
		}
	}
	o.Sections = []design.Section{
		{Title: kit.Msg("web.studio.flow.does"), Body: func(ctx context.Context) h.Node {
			return flowSteps(ctx, now.Draft, now.Names, now.CompareAs, now.Currency)
		}},
		{Title: kit.Msg("web.studio.flow.would"), Body: func(ctx context.Context) h.Node { return runBody(ctx, now.Now) }},
		did,
	}
	return design.Record(ctx, o)
}

// removeFlow deletes a workflow and leaves its record, when that is open.
func (p *page) removeFlow(id string) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.Workflows.Remove(ctx, id) },
		Done: kit.Msg("web.studio.flow.deleted"),
		Then: func(kernel.Receipt) {
			if p.at(rx.Untracked()).drawer() != "" {
				p.close()
			}
		},
	})
}

// flowAnswer says whether a workflow is on, and of one that is off what turning it on will change.
func flowAnswer(ctx context.Context, now workflows.Details) []design.Sentence {
	name := design.Word("name", flowName(ctx, now.ID, now.Name))
	switch {
	case now.Damaged && now.CanEdit:
		return []design.Sentence{design.Say("web.studio.flow.is.damaged", name), design.Say("web.studio.flow.is.lost")}
	case now.Damaged:
		return []design.Sentence{design.Say("web.studio.flow.is.damaged", name)}
	case !now.On:
		out := []design.Sentence{design.Say("web.studio.flow.is.off", name), design.Say("web.studio.flow.then." + string(now.Start.Kind))}
		if !now.Start.FirstDay.IsZero() {
			out = append(out, design.Say("web.studio.flow.is.first", design.Figure("day", design.Day(ctx, now.Start.FirstDay, now.Today), design.Plain)))
		}
		return out
	}
	out := []design.Sentence{design.Say("web.studio.flow.is.on", name)}
	if !now.NextDay.IsZero() {
		out = append(out, design.Say("web.studio.flow.is.next", design.Figure("day", design.Day(ctx, now.NextDay, now.Today), design.Plain)))
	}
	switch left := now.LeftOut; len(left) {
	case 0:
	case 1:
		out = append(out, design.Say("web.studio.flow.leftOut.one", design.Word("month", design.Month(left[0]))))
	default:
		out = append(out, design.Say("web.studio.flow.leftOut.many", design.Word("first", design.Month(left[0])), design.Word("last", design.Month(left[len(left)-1]))))
	}
	return out
}

// runFlow carries a workflow out now, once for each press, and says what became of it. The message
// with Undo comes only when something changed, so a run that did nothing says why itself.
func (p *page) runFlow(ctx context.Context, now workflows.Details) {
	press, done, toasts := kernel.NewID(), rx.New(""), design.Use(ctx).Toasts
	p.do.Run(design.RunOpts{
		Do: func(asked context.Context) (kernel.Receipt, error) {
			ran, err := p.Workflows.Run(asked, now.ID, press)
			if err != nil {
				return ran.Receipt, err
			}
			what := runText(ctx, ran.Run)
			done.Set(i18n.T(ctx, "web.studio.flow.ran", i18n.Str("name", flowName(ctx, now.ID, now.Name)), i18n.Str("what", what)))
			if !ran.Changed() {
				tone := widgets.ToneInfo
				if ran.Run.Failed {
					tone = widgets.ToneDanger
				}
				toasts.Show(widgets.Toast{ID: "ran", Tone: tone, Text: kit.Lit(what)})
			}
			return ran.Receipt, nil
		},
		Done: kit.Fn(done.Get),
	})
}
