// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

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

// figureList is every figure by subject, the household's own first. There are hundreds, so all but the
// first subject are folded until somebody searches or looks.
func (p *page) figureList(ctx context.Context) h.Node {
	// Read here and not with the page: every figure of the household is worked out for it.
	// Load all figures once and filter/sort by the active locale's translated title and description.
	all := design.Read(ctx, func(ctx context.Context) (studio.Figures, error) { return p.Made.Figures(ctx, "") })
	open := rx.NewEqual(map[string]bool{}, func(a, b map[string]bool) bool { return false })
	folded := func(t *rx.Track, subject studio.Subject, searching bool) bool {
		if choice, chosen := open.Get(t)[string(subject)]; chosen {
			return !choice
		}
		made, _ := p.tiles.Get(t)
		first := studio.Yours
		if made.OwnFigures == 0 {
			first = studio.Money
		}
		return subject != first && !searching
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Filters(ctx, p.rc, design.FiltersOpts{Search: kit.Msg("web.studio.figures.search"), KeepSearch: true})
		},
		func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[studio.Figures]{
				Data: all, Lines: 8,
				Empty:     func(found studio.Figures) bool { return len(found.Groups) == 0 },
				EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.studio.figures.none"), HeadingLevel: 2, Compact: true},
				View: func(ctx context.Context, found rx.Getter[studio.Figures]) h.Node {
					groups := func(t *rx.Track) []design.Group {
						search := p.rc.Query(t, design.SearchKey)
						searching := search != ""
						var out []design.Group
						for _, group := range filterFigureGroups(ctx, found(t).Groups, search) {
							out = append(out, design.Group{
								ID: string(group.Subject), Title: i18n.T(ctx, "web.studio.subject."+string(group.Subject)),
								Count: len(group.Figures), Rows: figureRows(ctx, group.Figures, search), Folded: folded(t, group.Subject, searching),
							})
						}
						return out
					}
					return h.IfElse(func(t *rx.Track) bool { return len(groups(t)) == 0 },
						func(ctx context.Context) h.Node {
							return design.NothingFound(ctx, widgets.EmptyOpts{Title: kit.Msg("web.studio.figures.none"), HeadingLevel: 2, Compact: true})
						},
						func(ctx context.Context) h.Node {
							return design.Rows(ctx, design.RowsOpts{
								Label:  kit.Msg("web.studio.view.figures"),
								Groups: groups,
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
						})
				},
			})
		},
	}})
}

// searchFold strips common Spanish/Latin diacritics and lowercases text for locale-aware search & sorting.
var searchFold = strings.NewReplacer(
	"á", "a", "à", "a", "ä", "a", "â", "a",
	"é", "e", "è", "e", "ë", "e", "ê", "e",
	"í", "i", "ì", "i", "ï", "i", "î", "i",
	"ó", "o", "ò", "o", "ö", "o", "ô", "o",
	"ú", "u", "ù", "u", "ü", "u", "û", "u",
	"ñ", "n", "ç", "c",
)

func foldSearch(s string) string {
	return searchFold.Replace(strings.ToLower(s))
}

// filterFigureGroups filters and sorts figures using the active locale's translated title and description.
func filterFigureGroups(ctx context.Context, groups []studio.FigureGroup, search string) []studio.FigureGroup {
	words := strings.Fields(foldSearch(search))
	out := make([]studio.FigureGroup, 0, len(groups))
	for _, group := range groups {
		var matched []studio.FigureRow
		titles := make(map[string]string, len(group.Figures))
		for _, figure := range group.Figures {
			title := labelText(ctx, figure.Title)
			foldedTitle := foldSearch(title)
			if len(words) > 0 {
				hay := foldedTitle + "\n" + foldSearch(labelText(ctx, figure.About)) + "\n" + strings.ToLower(figure.Name)
				if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
					continue
				}
			}
			titles[figure.Name] = foldedTitle
			matched = append(matched, figure)
		}
		if len(matched) == 0 {
			continue
		}
		slices.SortFunc(matched, func(a, b studio.FigureRow) int {
			return cmp.Or(strings.Compare(titles[a.Name], titles[b.Name]), strings.Compare(a.Name, b.Name))
		})
		out = append(out, studio.FigureGroup{Subject: group.Subject, Figures: matched})
	}
	return out
}

func figureRows(ctx context.Context, figures []studio.FigureRow, search string) []design.Row {
	rows := make([]design.Row, len(figures))
	for i, figure := range figures {
		row := design.Row{
			ID: figure.Name, Title: labelText(ctx, figure.Title), Href: address{view: figuresView, open: figure.Name, search: search}.href(), Detail: aboutOf(ctx, figure),
			Reading: readingOf(ctx, figure),
		}
		switch {
		case figure.Problem != nil:
			row.Note, row.NoteTone = problemText(ctx, figure.Problem), design.Watch
		case len(figure.Missing) > 0:
			row.Note = withoutText(ctx, figure.Missing)
		case figure.Uses > 0:
			row.Note = i18n.Plural(ctx, "web.studio.figure.uses", float64(figure.Uses), design.Count("count", figure.Uses))
		}
		rows[i] = row
	}
	return rows
}

// aboutOf explains a figure. One of the household's own that nobody explained says so.
func aboutOf(ctx context.Context, figure studio.FigureRow) string {
	if about := labelText(ctx, figure.About); about != "" || !figure.Own {
		return about
	}
	return i18n.T(ctx, "web.studio.figure.noAbout")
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
		details, err := p.Made.Figure(ctx, name)
		if errors.Is(err, kernel.ErrNotFound) {
			return opened{missing: true}, nil
		}
		return opened{FigureDetails: details}, err
	}
}

// figure is one figure in the drawer: what it is now, how it is worked out and what uses it.
func (p *page) figure(ctx context.Context, asked address) h.Node {
	data := design.Read(ctx, p.read(asked.open))
	return design.Load(ctx, design.LoadOpts[opened]{Data: data, Lines: 6, View: func(ctx context.Context, _ rx.Getter[opened]) h.Node {
		now := follow(ctx, p, data, asked)
		// The rest follows by itself.
		alike := func(a, b opened) bool {
			return a.missing == b.missing && a.CanEdit == b.CanEdit && a.Name == b.Name && a.Own == b.Own
		}
		return design.Anew(ctx, now, alike, func(ctx context.Context, first opened) h.Node {
			if first.missing {
				return design.Gone(ctx, p.close)
			}
			return p.figureRecord(ctx, first, now)
		})
	}})
}

func (p *page) figureRecord(ctx context.Context, first opened, now rx.Getter[opened]) h.Node {
	shown := design.RecordOpts{Answer: func(t *rx.Track) []design.Sentence { return figureAnswer(ctx, now(t).FigureRow) }}
	if first.CanEdit {
		shown.Main = &widgets.Action{ID: "tile", Label: kit.Msg("web.studio.figure.tile"), Href: address{edit: design.OpenNew, figure: first.Name}.href()}
		if first.Own {
			shown.Actions = []widgets.Action{{ID: "figure-edit", Label: kit.Msg("web.studio.figure.change"), Href: address{view: figuresView, edit: first.Name}.href()}}
		} else {
			shown.Actions = []widgets.Action{{ID: "own", Label: kit.Msg("web.studio.figure.own"), Href: address{view: figuresView, open: design.OpenNew, figure: first.Name}.href()}}
		}
	}
	about := func(t *rx.Track) string { return labelText(ctx, now(t).About) }
	made := func(t *rx.Track) bool { return now(t).Formula != "" }
	shown.Sections = []design.Section{
		{Title: kit.Msg("web.studio.counts"), When: func(t *rx.Track) bool { return about(t) != "" }, Body: func(context.Context) h.Node {
			return h.P(ds.Prose, h.Text(about))
		}},
		{Title: kit.Msg("web.studio.figure.how"), When: made, Body: func(ctx context.Context) h.Node {
			return stacked(ctx,
				func(context.Context) h.Node {
					return h.P(ds.Prose, h.Code(h.Text(func(t *rx.Track) string { return now(t).Formula })))
				},
				func(ctx context.Context) h.Node { return p.partRows(ctx, now) })
		}},
		{Title: kit.Msg("web.studio.figure.used"), Body: func(ctx context.Context) h.Node { return p.useRows(ctx, now) }},
		{Title: kit.Msg("web.studio.figure.name"), Body: func(context.Context) h.Node {
			return h.P(ds.Prose, h.Code(h.Text(func(t *rx.Track) string { return now(t).Name })))
		}},
	}
	return design.Record(ctx, shown)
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

// partRows are the figures inside a formula, each with its value and what it counts. Below them stand
// the figures inside the household's own ones that nobody explained. Without any it shows nothing.
func (p *page) partRows(ctx context.Context, now rx.Getter[opened]) h.Node {
	parts := func(t *rx.Track) []studio.FigurePart { return now(t).Parts }
	data := design.ReadBy(ctx, func(t *rx.Track) string { return now(t).Formula }, func(ctx context.Context, formula string) ([]counted, error) {
		return p.countedBy(ctx, formula)
	})
	return h.If(func(t *rx.Track) bool { return len(parts(t)) > 0 }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.figure.how"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			told, _ := data.Get(t)
			var rows []design.Row
			for _, part := range parts(t) {
				row := design.Row{ID: part.Name, Title: labelText(ctx, part.Title), Detail: part.Name}
				if part.Value != nil {
					row.Reading = sumText(ctx, *part.Value, part.Missing)
				}
				if i := slices.IndexFunc(told, func(one counted) bool { return one.id == part.Name }); i >= 0 {
					row.Note = told[i].about
				}
				rows = append(rows, row)
			}
			for _, one := range told {
				if !slices.ContainsFunc(rows, func(row design.Row) bool { return row.ID == one.id }) {
					rows = append(rows, design.Row{ID: one.id, Title: one.title, Detail: one.id, Note: one.about})
				}
			}
			return rows
		}})
	})
}

func (p *page) useRows(ctx context.Context, now rx.Getter[opened]) h.Node {
	some := func(t *rx.Track) bool { return len(now(t).Used) > 0 }
	return h.IfElse(some, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.figure.used"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			var rows []design.Row
			for _, use := range now(t).Used {
				rows = append(rows, design.Row{ID: string(use.Kind) + use.ID, Title: use.Title, Href: p.useHref(t, use), Detail: i18n.T(ctx, "web.studio.use."+string(use.Kind))})
			}
			return rows
		}})
	}, func(ctx context.Context) h.Node { return h.P(ds.Muted, kit.Msg("web.studio.figure.unused").Node(ctx)) })
}

func (p *page) useHref(t *rx.Track, use studio.Use) string {
	switch use.Kind {
	case studio.InTile:
		return changeTile(use.ID).href()
	case studio.InFigure:
		return showFigure(use.ID).href()
	case studio.InWorkflow:
		if p.flows != nil {
			return showFlow(use.ID).href()
		}
	case studio.InPage:
		if p.own == nil {
			return ""
		}
		own, _ := p.own.Get(t)
		for _, one := range own.list.Pages {
			if one.ID == use.ID {
				return pageHref(one.Slug)
			}
		}
	}
	return ""
}
