// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"maps"
	"net/url"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// atOnce is how many lines a group shows at first, and how many it grows by.
const atOnce = 100

func number(n int) string { return design.CountText(n) }

// need lists the lines with a question.
func (r *review) need(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return len(r.now(t).Lines.Need) > 0 }, func(ctx context.Context) h.Node {
		return h.Div(h.Ref(r.places["need"]), design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.documents.lines.need"), Groups: func(t *rx.Track) []design.Group {
			now := r.now(t)
			group := r.group(ctx, now, "need", now.Lines.Need, r.shown.Get(t))
			if len(now.SameIDs) > 1 && now.CanEdit {
				group.Action = &widgets.Action{ID: "same", Label: kit.Lit(i18n.T(ctx, "web.documents.do.allSame", design.Count("count", len(now.SameIDs)))), Variant: kit.Ghost, OnClick: func() {
					r.decide(ctx, documents.Decision{Kind: documents.Same}, nil, now.SameIDs...)
				}}
			}
			return []design.Group{group}
		}}))
	})
}

// fresh lists the lines that will be added. Several can be chosen to give them a category.
func (r *review) fresh(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return len(r.now(t).Lines.New) > 0 }, func(ctx context.Context) h.Node {
		o := design.RowsOpts{Label: kit.Msg("web.documents.lines.new"), Groups: func(t *rx.Track) []design.Group {
			now := r.now(t)
			return []design.Group{r.group(ctx, now, "new", now.Lines.New, r.shown.Get(t))}
		}}
		if now := r.now(rx.Untracked()); !now.CanEdit || now.Kind != documents.Statement {
			return h.Div(h.Ref(r.places["new"]), design.Rows(ctx, o))
		}
		o.Selection = design.NewSelection(ctx, func(t *rx.Track) []string {
			lines := r.now(t).Lines.New
			ids := make([]string, len(lines))
			for i, line := range lines {
				ids[i] = line.ID
			}
			return ids
		})
		return h.Div(h.Ref(r.places["new"]), stack(ctx, widgets.GapSM,
			o.Selection.Button,
			func(ctx context.Context) h.Node { return design.Rows(ctx, o) },
			func(ctx context.Context) h.Node { return design.SelectionBar(ctx, o.Selection, r.bulk(ctx)) },
		))
	})
}

func (r *review) bulk(ctx context.Context) []design.BulkAction {
	submit := func(done kit.Text, do func(context.Context) (kernel.Receipt, error)) error {
		return r.do.Submit(ctx, design.RunOpts{Do: do, Done: done, Then: func(kernel.Receipt) { r.refresh() }})
	}
	counted := func(key string, ids []string) kit.Text {
		return kit.Lit(i18n.Plural(ctx, "web.documents.did."+key, float64(len(ids)), design.Count("count", len(ids))))
	}
	var categories []design.BulkChoice
	for _, category := range r.now(rx.Untracked()).Categories {
		categories = append(categories, design.BulkChoice{ID: category.ID, Label: kit.Lit(category.Name), Run: func(ids []string) error {
			return submit(counted("category", ids), func(ctx context.Context) (kernel.Receipt, error) {
				return r.area.Categorize(ctx, r.id, category.ID, ids...)
			})
		}})
	}
	return []design.BulkAction{
		{ID: "category", Label: kit.Msg("web.documents.form.category"), Choices: categories},
		{ID: "leave", Label: kit.Msg("web.documents.do.leaveAll"), Run: func(ids []string) error {
			return submit(counted("leave", ids), func(ctx context.Context) (kernel.Receipt, error) {
				return r.area.Decide(ctx, r.id, documents.Decision{Kind: documents.Leave}, ids...)
			})
		}},
	}
}

// rest lists what was there already and what was left out. It is folded until somebody wants to see it, unless
// the bank called something off.
func (r *review) rest(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { lines := r.now(t).Lines; return len(lines.Here)+len(lines.Left) > 0 }, func(ctx context.Context) h.Node {
		return h.Div(h.Ref(r.places["rest"]), design.Rows(ctx, design.RowsOpts{
			Label: kit.Msg("web.documents.lines.rest"),
			OnFold: func(id string, folded bool) {
				next := maps.Clone(r.folded.Peek())
				next[id] = folded
				r.folded.Set(next)
			},
			Groups: func(t *rx.Track) []design.Group {
				now := r.now(t)
				var out []design.Group
				for _, part := range []struct {
					id    string
					lines []documents.Line
				}{{"here", now.Lines.Here}, {"left", now.Lines.Left}} {
					if len(part.lines) == 0 {
						continue
					}
					group := r.group(ctx, now, part.id, part.lines, r.shown.Get(t))
					folded, chosen := r.folded.Get(t)[part.id]
					// What the bank itself called off is no choice of a person, so it is shown with the reason.
					unseen := slices.ContainsFunc(part.lines, func(l documents.Line) bool { return l.State == documents.StateLeft && l.CalledOff != "" })
					group.Folded = folded || !chosen && !unseen
					out = append(out, group)
				}
				return out
			},
		}))
	})
}

func (r *review) group(ctx context.Context, now documents.Review, id string, lines []documents.Line, shown map[string]int) design.Group {
	out := design.Group{ID: id, Title: i18n.T(ctx, "web.documents.lines."+id), Count: len(lines)}
	limit := max(shown[id], atOnce)
	for _, line := range lines[:min(limit, len(lines))] {
		out.Rows = append(out.Rows, r.lineRow(ctx, now, line))
	}
	if limit < len(lines) {
		out.More = &widgets.Action{ID: "more", Label: kit.Msg("web.documents.more"), Variant: kit.Ghost, OnClick: func() {
			next := maps.Clone(r.shown.Peek())
			next[id] = limit + atOnce
			r.shown.Set(next)
		}}
	}
	return out
}

func (r *review) lineRow(ctx context.Context, now documents.Review, line documents.Line) design.Row {
	out := lineRow(ctx, line, now.Today)
	out.Href = "?" + lineKey + "=" + url.QueryEscape(line.ID)
	switch {
	case line.TookBack != nil && now.CanEdit:
		r.tookBackRow(ctx, line, &out)
	case line.State == documents.StateLeft && line.CalledOff != "" && now.CanEdit:
		out.Actions = []widgets.Action{{ID: "anyway", Label: kit.Msg("web.documents.do.anyway"), Variant: kit.Ghost, OnClick: func() {
			r.decide(ctx, documents.Decision{Kind: documents.Separate}, nil, line.ID)
		}}}
		out.ActionLabels = []kit.Text{kit.Msg("web.documents.do.anyway.of", i18n.Str("name", out.Title))}
	case line.State == documents.StateLeft && now.CanEdit:
		out.Actions = []widgets.Action{{ID: "again", Label: kit.Msg("web.documents.do.again"), Variant: kit.Ghost, OnClick: func() {
			r.decide(ctx, documents.Decision{Kind: documents.Again}, nil, line.ID)
		}}}
		out.ActionLabels = []kit.Text{kit.Msg("web.documents.do.again.of", i18n.Str("name", out.Title))}
	case line.State == documents.StateNew && line.CategoryID == "" && line.ProposedCategoryID != "" && now.CanEdit:
		out.Actions = []widgets.Action{r.accepting(ctx, line.ID, line.ProposedCategoryID)}
		out.ActionLabels = []kit.Text{kit.Msg("web.documents.do.accept.of", i18n.Str("name", out.Title))}
	}
	return out
}

// accepting takes the category that Smart+ proposed for a line.
func (r *review) accepting(ctx context.Context, lineID, categoryID string) widgets.Action {
	return design.Smart(ctx, widgets.Action{ID: "accept", Label: kit.Msg("web.documents.do.accept"), Variant: kit.Outline, OnClick: func() {
		r.acceptProposal(ctx, lineID, categoryID)
	}})
}

func (r *review) acceptProposal(ctx context.Context, lineID, categoryID string) {
	r.run(ctx, kit.Msg("web.documents.did.save"), func(ctx context.Context) (kernel.Receipt, error) {
		return r.area.Categorize(ctx, r.id, categoryID, lineID)
	}, nil)
}

// decide gives an answer for lines. then runs once it is saved.
func (r *review) decide(ctx context.Context, decision documents.Decision, then func(), lineIDs ...string) {
	r.run(ctx, kit.Msg("web.documents.did.answer"), func(ctx context.Context) (kernel.Receipt, error) {
		return r.area.Decide(ctx, r.id, decision, lineIDs...)
	}, then)
}
