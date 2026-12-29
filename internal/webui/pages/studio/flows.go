// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// flowView shows the household's own workflows first, then ready-made workflow presets, then what
// they did. What stands below the household's own comes with them or after them, so that they do not push it down.
func (p *page) flowView(ctx context.Context) h.Node {
	listed := func(t *rx.Track) bool {
		res, _ := p.flows.Get(t)
		return res.loaded || p.flows.Err(t) != nil
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
		p.flowList,
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return listed(t) && p.canEdit(t) }, p.readyFlows)
		},
		func(context.Context) h.Node { return h.If(listed, p.whatTheyDid) },
	}})
}

// tried is a workflow nobody has saved, with what it would do at this moment.
type tried struct {
	workflows.Form
	run workflows.Run
	// readyID is the ready workflow it is.
	readyID string
}

// tryReady works out a ready workflow, or an empty one, on the household's own records. It comes without
// a name, and one without a name would not be saved, so it is tried with the name it gets when it is kept.
func (p *page) tryReady(ctx context.Context, id, name string) (tried, error) {
	form, err := p.Workflows.Form(ctx, workflows.Seed{ReadyID: id})
	if err != nil || id == "" {
		return tried{Form: form}, err
	}
	form.Draft.Name = name
	form.Draft.Actions = localizePresetActions(ctx, id, form.Draft.Actions)
	run, err := p.Workflows.Try(ctx, form.Draft)
	return tried{form, run, id}, err
}

// mostReady is how many ready workflows stand on the page. The others are behind "Add workflow".
const mostReady = 4

func (p *page) readyFlows(ctx context.Context) h.Node {
	first := design.Read(ctx, func(ctx context.Context) (tried, error) { return p.tryReady(ctx, "", "") })
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg("web.studio.flow.samples"), HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[tried]{Data: first, Lines: 6, View: func(ctx context.Context, now rx.Getter[tried]) h.Node {
				// Rounding up is only finished once somebody says between which accounts.
				ready := func(t *rx.Track) []string {
					ids := slices.DeleteFunc(slices.Clone(now(t).Ready), func(id string) bool { return id == workflows.RoundUpID })
					return ids[:min(len(ids), mostReady)]
				}
				return design.Anew(ctx, ready, nil, func(ctx context.Context, ids []string) h.Node {
					if len(ids) == 0 {
						return h.P(ds.Prose, kit.Msg("web.studio.flow.samples.text").Node(ctx))
					}
					return p.flowSampler(ctx, ids)
				})
			}})
		},
	})
}

func (p *page) flowSampler(ctx context.Context, ids []string) h.Node {
	chosen := rx.New(ids[0])
	chips := make([]kit.Option, len(ids))
	for i, id := range ids {
		chips[i] = kit.Option{Value: id, Label: kit.Msg("web.studio.flow.ready." + id)}
	}
	return widgets.Grid(ctx, widgets.GridOpts{Columns: 2, Gap: widgets.GapLG, Items: []widgets.GridItem{
		{Body: func(ctx context.Context) h.Node {
			return stacked(ctx,
				func(ctx context.Context) h.Node {
					return h.P(ds.Prose, kit.Msg("web.studio.flow.samples.text").Node(ctx))
				},
				func(ctx context.Context) h.Node {
					return kit.Segmented(ctx, kit.SegmentedOpts{Label: kit.Msg("web.studio.flow.samples.pick"), Value: chosen, Options: chips, Wrap: true})
				})
		}},
		{Body: func(ctx context.Context) h.Node {
			// The one before stays until the next is worked out: with lines of waiting in between everything below went up
			// and down again.
			data := design.ReadBy(ctx, chosen.Get, func(ctx context.Context, id string) (tried, error) {
				return p.tryReady(ctx, id, i18n.T(ctx, "web.studio.flow.ready."+id))
			})
			return h.Div(h.Aria("live", "polite"), design.Load(ctx, design.LoadOpts[tried]{Data: data, Lines: 6, View: func(ctx context.Context, now rx.Getter[tried]) h.Node {
				alike := func(a, b tried) bool {
					return a.readyID == b.readyID && sameFlow(flowOpened{Form: a.Form}, flowOpened{Form: b.Form}) && design.Same(a.run, b.run)
				}
				return design.Anew(ctx, now, alike, func(ctx context.Context, now tried) h.Node { return p.readyFlow(ctx, now.readyID, now) })
			}}))
		}},
	}})
}

func (p *page) readyFlow(ctx context.Context, id string, now tried) h.Node {
	return stacked(ctx,
		func(ctx context.Context) h.Node {
			return flowSteps(ctx, now.Draft, namesOf(now.Form), comparedIn(now.Form, now.Draft), now.Form.Currency)
		},
		func(ctx context.Context) h.Node {
			return stacked(ctx,
				func(ctx context.Context) h.Node { return h.H3(kit.Msg("web.studio.flow.would").Node(ctx)) },
				func(ctx context.Context) h.Node { return runBody(ctx, now.run) })
		},
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "keep", AriaLabel: kit.Msg("web.studio.samples.use.of", design.Named("name", i18n.T(ctx, "web.studio.flow.ready."+id)))},
						Label:  kit.Msg("web.studio.samples.use"), Href: newFlow(id).href(), Variant: kit.Secondary,
					})
				},
				func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "more"}, Label: kit.Msg("web.studio.samples.more"), Variant: kit.Ghost, OnClick: p.add})
				},
			}})
		})
}

func (p *page) flowList(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[flowsResult]{
		Data: p.flows, Lines: 4,
		Empty: func(res flowsResult) bool {
			return res.loaded && len(res.page.On)+len(res.page.Off)+len(res.page.Damaged) == 0
		},
		EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.studio.flow.empty"), Text: kit.Msg("web.studio.flow.empty.text"), HeadingLevel: 2, Compact: true},
		View: func(ctx context.Context, res rx.Getter[flowsResult]) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return res(t).loaded }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.view.workflows"), Groups: func(t *rx.Track) []design.Group {
					now := res(t).page
					var groups []design.Group
					for _, part := range []struct {
						id   string
						rows []workflows.Row
					}{{"on", now.On}, {"off", now.Off}, {"damaged", now.Damaged}} {
						if len(part.rows) == 0 {
							continue
						}
						group := design.Group{ID: part.id, Title: i18n.T(ctx, "web.studio.flow."+part.id), Count: len(part.rows)}
						for _, row := range part.rows {
							group.Rows = append(group.Rows, p.flowRow(ctx, now, row))
						}
						groups = append(groups, group)
					}
					return groups
				}})
			}, func(ctx context.Context) h.Node {
				return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 4})
			})
		},
	})
}

func (p *page) flowRow(ctx context.Context, now workflows.Page, flow workflows.Row) design.Row {
	name := flowName(ctx, flow.ID, flow.Name)
	if flow.Damaged {
		row := design.Row{ID: flow.ID, Title: name, Href: showFlow(flow.ID).href(), Note: i18n.T(ctx, "web.studio.flow.isDamaged"), NoteTone: design.Watch}
		if now.CanEdit {
			row.Actions = []widgets.Action{{
				ID: "delete", Variant: kit.Secondary, Label: kit.Msg("web.studio.flow.delete"), OnClick: func() { p.removeFlow(flow.ID) },
				Attrs: []h.Item{h.Aria("label", i18n.T(ctx, "web.studio.flow.delete.of", design.Named("name", name)))},
			}}
		}
		return row
	}
	row := design.Row{ID: flow.ID, Title: name, Href: showFlow(flow.ID).href(), Detail: startText(ctx, flow.Start)}
	if !flow.NextDay.IsZero() {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.studio.flow.next", i18n.Str("day", design.Day(ctx, flow.NextDay, now.Today)))})
	}
	last := i18n.T(ctx, "web.studio.flow.never")
	if !flow.LastDay.IsZero() {
		last = i18n.T(ctx, "web.studio.flow.last", i18n.Str("day", design.Day(ctx, flow.LastDay, now.Today)))
	}
	row.Facts = append(row.Facts, design.Fact{Text: last})
	switch {
	case !now.CanEdit:
	case flow.On:
		row.Switch = &design.Switch{On: true, Label: i18n.T(ctx, "web.studio.flow.isOn", design.Named("name", name)), Set: func(on bool) { p.turn(flow.ID, on) }}
	default: // turning it on is in its record, below what it will do then
		row.Actions = []widgets.Action{{
			ID: "turnOn", Variant: kit.Secondary, Label: kit.Msg("web.studio.flow.turnOn.look"), Href: showFlow(flow.ID).href(),
			Attrs: []h.Item{h.Aria("label", i18n.T(ctx, "web.studio.flow.turnOn.of", design.Named("name", name)))},
		}}
	}
	return row
}

func (p *page) turn(id string, on bool) {
	done := "web.studio.flow.turnedOff"
	if on {
		done = "web.studio.flow.turnedOn"
	}
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.Workflows.SetOn(ctx, id, on) },
		Done: kit.Msg(done),
	})
}

// flowOpening says what a workflow is for, then how many are on and which runs next. One that did
// not work comes first.
func (p *page) flowOpening(ctx context.Context, t *rx.Track) *design.Opening {
	out := &design.Opening{Answer: []design.Sentence{design.Say("web.studio.answer.can." + workflowsView)}, Notes: 1}
	if p.flows == nil {
		return out
	}
	res, ok := p.flows.Get(t)
	if !ok || !res.loaded {
		if p.flows.Err(t) == nil {
			out.Pending = true
		}
		return out
	}
	now := res.page
	if wrong := len(now.Failed); wrong > 0 {
		out.Answer = []design.Sentence{design.SayCount("web.studio.answer.wrong", wrong)}
	}
	for _, failure := range now.Failed[:min(len(now.Failed), mostNeeds)] {
		key, words := "web.studio.need.workflow.now", []design.Part{
			design.Word("name", flowName(ctx, failure.ID, failure.Name)), design.Word("why", reasonText(ctx, failure.Reason, failure.Args)),
		}
		if !failure.Day.IsZero() {
			key, words = "web.studio.need.workflow", append(words, design.Word("day", design.Day(ctx, failure.Day, now.Today)))
		}
		out.Attention = append(out.Attention, design.Attention{
			ID: needID(failure.ID), Tone: design.Watch, Text: design.Say(key, words...),
			Action: widgets.Action{ID: "look", Label: kit.Msg("web.studio.act.look"), Href: showFlow(failure.ID).href()},
		})
	}
	switch on := len(now.On); {
	case now.Next != nil:
		out.Answer = append(out.Answer, design.SayCount("web.studio.answer.next", on,
			design.Word("name", flowName(ctx, now.Next.ID, now.Next.Name)), design.Word("day", design.Day(ctx, now.Next.NextDay, now.Today))))
	case on > 0:
		out.Answer = append(out.Answer, design.SayCount("web.studio.answer.waiting", on))
	case len(now.Off) > 0:
		out.Answer = append(out.Answer, design.SayCount("web.studio.answer.off", len(now.Off)))
	}
	return out
}
