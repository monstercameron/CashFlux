// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"maps"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// reviewing is a proposal while somebody looks at it.
type reviewing struct {
	*page
	id  string
	now rx.Getter[assistant.Proposal]
	// left are the changes somebody took the tick from.
	left *rx.Signal[map[string]bool]
	// moved is set when the data changed between looking and pressing.
	moved *rx.Signal[bool]
	again func()
}

// review shows the changes the service proposes, each with a box. Only the ticked ones are made,
// and only after the button is pressed.
func (p *page) review(ctx context.Context, id string) h.Node {
	data := design.Read(ctx, func(ctx context.Context) (found[assistant.Proposal], error) { return orGone(p.area.Proposal(ctx, id)) })
	r := &reviewing{page: p, id: id, left: rx.NewEqual(map[string]bool{}, maps.Equal), moved: rx.New(false), again: data.Reload}
	return loadFound(ctx, data, p.closePanel, func(ctx context.Context, now rx.Getter[assistant.Proposal]) h.Node {
		r.now = now
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{r.says, r.possible, r.impossible, r.buttons}})
	})
}

// waits reports that this member can decide.
func (r *reviewing) waits(t *rx.Track) bool {
	v := r.now(t)
	return v.State == assistant.Open && v.CanEdit
}

func (r *reviewing) says(ctx context.Context) h.Node {
	return h.Div(ds.ColTight, h.Aria("live", "polite"),
		h.If(r.moved.Get, func(ctx context.Context) h.Node {
			return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Msg("web.assistant.plan.moved")})
		}),
		h.P(ds.Prose, h.Text(func(t *rx.Track) string {
			if v := r.now(t); v.State != assistant.Open {
				return decided(ctx, v.ProposalLine)
			}
			return i18n.T(ctx, "web.assistant.plan.says")
		})))
}

// decided says what became of a proposal.
func decided(ctx context.Context, line assistant.ProposalLine) string {
	switch {
	case line.State == assistant.Declined:
		return i18n.T(ctx, "web.assistant.plan.declined")
	case line.State == assistant.Undone:
		return i18n.T(ctx, "web.assistant.plan.undone")
	case line.Made == line.Count:
		return design.Plural(ctx, "web.assistant.plan.made", line.Made)
	}
	return design.Plural(ctx, "web.assistant.plan.madeOf", line.Count, design.Count("made", line.Made))
}

func (r *reviewing) possible(ctx context.Context) h.Node {
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.assistant.plan.title"), Rows: func(t *rx.Track) []design.Row { return r.rows(ctx, t, true) }})
}

func (r *reviewing) impossible(ctx context.Context) h.Node {
	return h.If(func(t *rx.Track) bool {
		return slices.ContainsFunc(r.now(t).Changes, func(c assistant.Change) bool { return c.Problem != nil })
	}, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.assistant.plan.gone"), Title: kit.Msg("web.assistant.plan.gone"),
			Rows: func(t *rx.Track) []design.Row { return r.rows(ctx, t, false) }})
	})
}

func (r *reviewing) rows(ctx context.Context, t *rx.Track, possible bool) []design.Row {
	v := r.now(t)
	var out []design.Row
	for _, change := range v.Changes {
		if (change.Problem == nil) != possible {
			continue
		}
		row := design.Row{ID: change.ID, Title: change.Says.Name, Detail: said(ctx, change.Says, v.Today)}
		if !change.Says.Amount.IsZero() {
			row.Total = &kernel.Total{Amount: change.Says.Amount}
		}
		switch {
		case change.Problem != nil:
			row.Note = reason(ctx, *change.Problem, "")
		case r.waits(t):
			row.Tick = &design.Tick{
				Done: !r.left.Get(t)[change.ID], Label: i18n.T(ctx, "web.assistant.plan.include", design.Named("name", change.Says.Name)),
				Set: func(on bool) { r.tick(change.ID, on) },
			}
		case change.Made:
			row.Note = i18n.T(ctx, "web.assistant.plan.done")
		}
		out = append(out, row)
	}
	return out
}

func (r *reviewing) tick(id string, on bool) {
	next := maps.Clone(r.left.Peek())
	next[id] = !on
	r.left.Set(next)
}

func (r *reviewing) chosen(t *rx.Track) []string {
	var out []string
	for _, change := range r.now(t).Changes {
		if change.Problem == nil && !r.left.Get(t)[change.ID] {
			out = append(out, change.ID)
		}
	}
	return out
}

func (r *reviewing) buttons(ctx context.Context) h.Node {
	return h.If(r.waits, func(ctx context.Context) h.Node {
		none := func(t *rx.Track) bool { return len(r.chosen(t)) == 0 }
		return h.Div(ds.ColTight,
			h.Div(ds.RowWrap,
				design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "make", Disabled: none}, Busy: r.do.IsBusy, OnClick: func() { r.approve(ctx) },
					Label: kit.Fn(func(t *rx.Track) string {
						if none(t) {
							return i18n.T(ctx, "web.assistant.plan.make.none")
						}
						return design.Plural(ctx, "web.assistant.plan.make", len(r.chosen(t)))
					})}),
				button(ctx, "decline", kit.Msg("web.assistant.plan.no"), kit.Ghost, r.decline)),
			quiet(func(t *rx.Track) string {
				if none(t) {
					return i18n.T(ctx, "web.assistant.plan.none")
				}
				return ""
			}))
	})
}

func (r *reviewing) approve(ctx context.Context) {
	approval := assistant.Approval{ProposalID: r.id, ChangeIDs: r.chosen(rx.Untracked()), Stamp: r.now(rx.Untracked()).Stamp}
	r.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return r.area.Approve(ctx, approval) },
		Done: kit.Lit(design.Plural(ctx, "web.assistant.plan.made", len(approval.ChangeIDs))),
		Then: func(kernel.Receipt) { r.closePanel(); r.reload() },
		// The drawer stays and shows what the changes look like now.
		Conflict: func() { r.moved.Set(true); r.again() },
	})
}

func (r *reviewing) decline() {
	r.change(kit.Msg("web.assistant.plan.declined"), func(ctx context.Context) (kernel.Receipt, error) { return r.area.Decline(ctx, r.id) }, r.closePanel)
}
