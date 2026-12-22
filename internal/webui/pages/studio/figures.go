// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// figureList is every figure by subject, the household's own first. There are hundreds, so the
// others are folded until somebody searches or looks.
func (p *page) figureList(ctx context.Context) h.Node {
	open := rx.NewEqual(map[string]bool{}, func(a, b map[string]bool) bool { return false })
	folded := func(t *rx.Track, subject studio.Subject, searching bool) bool {
		if choice, chosen := open.Get(t)[string(subject)]; chosen {
			return !choice
		}
		return subject != studio.Yours && !searching
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[studio.Figures]{
				Data: p.figures, Lines: 8,
				Empty:     func(found studio.Figures) bool { return len(found.Groups) == 0 },
				EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.studio.figures.none"), HeadingLevel: 2, Compact: true},
				View: func(ctx context.Context, found rx.Getter[studio.Figures]) h.Node {
					return design.Rows(ctx, design.RowsOpts{
						Label: kit.Msg("web.studio.view.figures"),
						Groups: func(t *rx.Track) []design.Group {
							searching := p.rc.Query(t, searchKey) != ""
							var groups []design.Group
							for _, group := range found(t).Groups {
								groups = append(groups, design.Group{
									ID: string(group.Subject), Title: i18n.T(ctx, "web.studio.subject."+string(group.Subject)),
									Count: len(group.Figures), Rows: figureRows(ctx, group.Figures), Folded: folded(t, group.Subject, searching),
								})
							}
							return groups
						},
						OnFold: func(subject string, fold bool) {
							open.Update(func(now map[string]bool) map[string]bool {
								next := map[string]bool{subject: !fold}
								for other, is := range now {
									if other != subject {
										next[other] = is
									}
								}
								return next
							})
						},
					})
				},
			})
		},
	}})
}

func figureRows(ctx context.Context, figures []studio.FigureRow) []design.Row {
	rows := make([]design.Row, len(figures))
	for i, figure := range figures {
		row := design.Row{
			ID: figure.Name, Title: labelText(ctx, figure.Title), Href: showFigure(figure.Name).href(), Detail: labelText(ctx, figure.About),
			Reading: readingOf(ctx, figure),
		}
		switch {
		case figure.Problem != nil:
			row.Note, row.NoteTone = problemText(ctx, figure.Problem), design.Watch
		case len(figure.Missing) > 0:
			row.Note = withoutText(ctx, figure.Missing)
		case figure.Uses > 0:
			row.Note = i18n.Plural(ctx, "web.studio.figure.uses", float64(figure.Uses), i18n.Int("count", figure.Uses))
		}
		rows[i] = row
	}
	return rows
}

func readingOf(ctx context.Context, figure studio.FigureRow) string {
	if figure.Value == nil {
		return ""
	}
	return valueText(ctx, *figure.Value)
}

// opened is a figure to read or change. Missing means that it does not exist.
type opened struct {
	studio.FigureDetails
	missing bool
}

func (p *page) read(name string) func(context.Context) (opened, error) {
	return func(ctx context.Context) (opened, error) {
		if name == "" || name == design.OpenNew {
			return opened{}, nil
		}
		details, err := p.area.Figure(ctx, name)
		if errors.Is(err, kernel.ErrNotFound) {
			return opened{missing: true}, nil
		}
		return opened{FigureDetails: details}, err
	}
}

// figure is one figure in the drawer: what it is now, how it is worked out and what uses it.
func (p *page) figure(ctx context.Context, name string) h.Node {
	data := design.Read(ctx, p.read(name))
	return design.Load(ctx, design.LoadOpts[opened]{Data: data, Lines: 6, View: func(ctx context.Context, now rx.Getter[opened]) h.Node {
		return h.Key(func(t *rx.Track) bool { return now(t).missing }, func(ctx context.Context, missing bool) h.Node {
			if missing {
				return design.Gone(ctx, p.close)
			}
			return p.figureRecord(ctx, now)
		})
	}})
}

func (p *page) figureRecord(ctx context.Context, now rx.Getter[opened]) h.Node {
	first := now(rx.Untracked())
	shown := recordOpts{Close: p.close, Answer: func(t *rx.Track) []design.Sentence { return figureAnswer(ctx, now(t).FigureRow) }}
	if first.CanEdit {
		shown.Main = &widgets.Action{ID: "tile", Label: kit.Msg("web.studio.figure.tile"), Href: address{edit: design.OpenNew, figure: first.Name}.href()}
		if first.Own {
			shown.Actions = []widgets.Action{{ID: "edit", Label: kit.Msg("web.studio.figure.change"), Href: address{view: figuresView, edit: first.Name}.href()}}
		} else {
			shown.Actions = []widgets.Action{{ID: "own", Label: kit.Msg("web.studio.figure.own"), Href: address{view: figuresView, open: design.OpenNew, figure: first.Name}.href()}}
		}
	}
	about := func(t *rx.Track) string { return labelText(ctx, now(t).About) }
	shown.Sections = []section{
		{Title: kit.Msg("web.studio.figure.how"), Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				h.If(func(t *rx.Track) bool { return about(t) != "" }, func(context.Context) h.Node { return h.P(ds.Prose, h.Text(about)) }),
				h.If(func(t *rx.Track) bool { return now(t).Formula != "" }, func(context.Context) h.Node {
					return h.P(ds.Prose, h.Code(h.Text(func(t *rx.Track) string { return now(t).Formula })))
				}),
				partRows(ctx, func(t *rx.Track) []studio.FigurePart { return now(t).Parts }))
		}},
		{Title: kit.Msg("web.studio.figure.used"), Body: func(ctx context.Context) h.Node { return useRows(ctx, now) }},
		{Title: kit.Msg("web.studio.figure.name"), Body: func(context.Context) h.Node {
			return h.P(ds.Prose, h.Code(h.Text(func(t *rx.Track) string { return now(t).Name })))
		}},
	}
	return record(ctx, shown)
}

func figureAnswer(ctx context.Context, figure studio.FigureRow) []design.Sentence {
	name := design.Word("figure", labelText(ctx, figure.Title))
	if figure.Value == nil {
		return []design.Sentence{design.Say("web.studio.need.formula", design.Word("name", name.Text), design.Word("why", problemText(ctx, figure.Problem)))}
	}
	out := []design.Sentence{design.Say("web.studio.figure.is", name, design.Figure("value", valueText(ctx, *figure.Value), design.Plain))}
	if len(figure.Missing) > 0 {
		out = append(out, design.Say("web.studio.figure.without", design.Word("text", withoutText(ctx, figure.Missing))))
	}
	return out
}

// partRows are the figures inside a formula with their values. Without any it shows nothing.
func partRows(ctx context.Context, parts rx.Getter[[]studio.FigurePart]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(parts(t)) > 0 }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.figure.how"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			var rows []design.Row
			for _, part := range parts(t) {
				row := design.Row{ID: part.Name, Title: labelText(ctx, part.Title), Detail: part.Name}
				if part.Value != nil {
					row.Reading = valueText(ctx, *part.Value)
				}
				rows = append(rows, row)
			}
			return rows
		}})
	})
}

func useRows(ctx context.Context, now rx.Getter[opened]) h.Node {
	some := func(t *rx.Track) bool { return len(now(t).Used) > 0 }
	return h.IfElse(some, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.figure.used"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			var rows []design.Row
			for _, use := range now(t).Used {
				rows = append(rows, design.Row{ID: string(use.Kind) + use.ID, Title: use.Title, Href: useHref(use), Detail: i18n.T(ctx, "web.studio.use."+string(use.Kind))})
			}
			return rows
		}})
	}, func(ctx context.Context) h.Node { return h.P(ds.Muted, kit.Msg("web.studio.figure.unused").Node(ctx)) })
}

func useHref(use studio.Use) string {
	switch use.Kind {
	case studio.InTile:
		return changeTile(use.ID).href()
	case studio.InFigure:
		return showFigure(use.ID).href()
	case studio.InWorkflow:
		return address{view: workflowsView, open: use.ID}.href()
	}
	return address{view: pagesView, open: use.ID}.href()
}
