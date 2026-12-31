// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// source is where a tile gets what it shows. Without an area it is a picture of the tile, in which
// nothing can be pressed.
type source struct {
	area    studio.API
	picture Picture
	// short leaves out the way to the page behind the tile.
	short bool
	// saved is true only for saved tiles drawn on a board, never previews or starter samples.
	saved bool
}

func (p *page) source() source { return source{area: p.Made, picture: p.Picture} }

// look is how a tile is drawn, wherever it stands.
type look struct {
	title kit.Text
	// says and empty return nil when there is nothing of the kind.
	says  rx.Getter[*design.Sentence]
	empty rx.Getter[*widgets.EmptyOpts]
	body  func(context.Context) h.Node
}

// Tile returns how a board draws the tiles that were made here.
func Tile(area studio.API, picture Picture) func(ctx context.Context, id string) design.Tile {
	return func(ctx context.Context, id string) design.Tile {
		data := design.Read(ctx, func(ctx context.Context) (studio.Shown, error) { return area.Tile(ctx, id, studio.View{}) })
		look := source{area: area, picture: picture, saved: true}.drawn(ctx, data, true)
		return design.Tile{Title: look.title, Says: look.says, Empty: look.empty, Body: look.body}
	}
}

// Tiles returns a batched tile drawer that evaluates all ids on a board in one ShowTiles query.
func Tiles(area studio.API, picture Picture) func(ctx context.Context, ids rx.Getter[[]string]) func(ctx context.Context, id string) design.Tile {
	return func(ctx context.Context, ids rx.Getter[[]string]) func(ctx context.Context, id string) design.Tile {
		idsKey := func(t *rx.Track) string {
			list := slices.Clone(ids(t))
			slices.Sort(list)
			return strings.Join(slices.Compact(list), "\x00")
		}
		batch := design.ReadBy(ctx, idsKey, func(ctx context.Context, key string) (map[string]studio.Shown, error) {
			if key == "" {
				return map[string]studio.Shown{}, nil
			}
			return area.ShowTiles(ctx, strings.Split(key, "\x00"), studio.View{})
		})
		s := source{area: area, picture: picture, saved: true}
		return func(ctx context.Context, id string) design.Tile {
			shown := func(t *rx.Track) (studio.Shown, bool) {
				all, ok := batch.Get(t)
				if !ok {
					return studio.Shown{}, false
				}
				one, has := all[id]
				return one, has
			}
			title := kit.Fn(func(t *rx.Track) string { design.Tongue(ctx)(t); one, _ := shown(t); return shownTitle(ctx, one.Title) })
			saysFn := func(t *rx.Track) *design.Sentence {
				one, ok := shown(t)
				if !ok {
					return nil
				}
				return says(ctx, one)
			}
			emptyFn := func(t *rx.Track) *widgets.EmptyOpts {
				one, ok := shown(t)
				if !ok {
					return nil
				}
				return emptyText(ctx, one, true)
			}
			body := func(ctx context.Context) h.Node {
				language := design.Tongue(ctx)
				return h.IfElse(func(t *rx.Track) bool { _, ok := shown(t); return ok }, func(ctx context.Context) h.Node {
					return h.Key(func(t *rx.Track) string { one, _ := shown(t); return language(t) + shape(one) }, func(ctx context.Context, _ string) h.Node {
						one, _ := shown(rx.Untracked())
						return s.evidence(ctx, one)
					})
				}, func(ctx context.Context) h.Node {
					return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 3})
				})
			}
			waiting := func(t *rx.Track) bool { _, ok := batch.Get(t); return !ok }
			return design.Tile{Title: title, Says: saysFn, Empty: emptyFn, Body: body, Waiting: waiting}
		}
	}
}

// shownTitle gives an untitled tile preview a non-empty heading and chart label.
func shownTitle(ctx context.Context, title string) string {
	if strings.TrimSpace(title) == "" {
		return i18n.T(ctx, "web.studio.preview.untitled")
	}
	return title
}

// drawn is a tile on what the kernel says it shows. Only a saved tile has a way back to its form.
func (s source) drawn(ctx context.Context, data *design.Data[studio.Shown], saved bool) look {
	s.saved = saved
	language := design.Tongue(ctx)
	return look{
		title: kit.Fn(func(t *rx.Track) string { language(t); shown, _ := data.Get(t); return shownTitle(ctx, shown.Title) }),
		says:  design.Field(data, func(s studio.Shown) *design.Sentence { return says(ctx, s) }),
		empty: func(t *rx.Track) *widgets.EmptyOpts {
			shown, ok := data.Get(t)
			if !ok {
				return nil
			}
			return emptyText(ctx, shown, saved)
		},
		body: func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[studio.Shown]{Data: data, Lines: 3, View: func(ctx context.Context, shown rx.Getter[studio.Shown]) h.Node {
				return h.Key(func(t *rx.Track) string { return language(t) + shape(shown(t)) }, func(ctx context.Context, _ string) h.Node {
					return s.evidence(ctx, shown(rx.Untracked()))
				})
			}})
		},
	}
}

// still is a picture of a tile.
func (s source) still(ctx context.Context, shown studio.Shown) look {
	s.area = nil
	s.saved = false
	return look{
		title: kit.Lit(shownTitle(ctx, shown.Title)), says: rx.Const(says(ctx, shown)), empty: rx.Const(emptyText(ctx, shown, false)),
		body: func(ctx context.Context) h.Node { return s.evidence(ctx, shown) },
	}
}

// panel draws the tile by itself, with its title as a heading of this level.
func (l look) panel(ctx context.Context, level int) h.Node {
	language := design.Tongue(ctx)
	return design.Panel(ctx, widgets.PanelOpts{Title: l.title, HeadingLevel: level, Body: func(ctx context.Context) h.Node {
		return h.Key(func(t *rx.Track) string { return language(t) + emptyShape(ctx, l.empty(t)) }, func(ctx context.Context, _ string) h.Node {
			if nothing := l.empty(rx.Untracked()); nothing != nil {
				return design.EmptyState(ctx, *nothing)
			}
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{l.sentence, l.body}})
		})
	}})
}

func (l look) sentence(ctx context.Context) h.Node {
	language := design.Tongue(ctx)
	text := func(t *rx.Track) string {
		tag := language(t)
		if now := l.says(t); now != nil {
			return tag + now.String(ctx)
		}
		return ""
	}
	return h.Key(text, func(ctx context.Context, _ string) h.Node {
		if now := l.says(rx.Untracked()); now != nil {
			return h.P(ds.Prose, now.Nodes(ctx))
		}
		return h.Fragment()
	})
}

func emptyShape(ctx context.Context, nothing *widgets.EmptyOpts) string {
	if nothing == nil {
		return ""
	}
	return nothing.Title.Resolve(ctx) + "\x00" + nothing.Text.Resolve(ctx)
}

// shape changes with anything in a tile or a draft, so that it is drawn or asked for again only then.
func shape[T any](shown T) string {
	text, _ := json.Marshal(shown)
	return string(text)
}

// emptyText is what stands in a tile that has nothing to show, or nil.
func emptyText(ctx context.Context, shown studio.Shown, saved bool) *widgets.EmptyOpts {
	switch {
	case shown.Waiting:
		return &widgets.EmptyOpts{Title: kit.Msg("web.studio.preview.wait")}
	case shown.Trouble != nil:
		out := &widgets.EmptyOpts{Title: kit.Lit(troubleShort(ctx, *shown.Trouble))}
		switch {
		case !saved:
		case isDamaged(shown.Trouble):
			out.Actions = []widgets.Action{{ID: "studio", Label: kit.Msg("web.studio.tile.toWall"), Href: address{view: tilesView}.href()}}
		default:
			out.Actions = []widgets.Action{{ID: "change", Label: kit.Msg("web.studio.tile.change"), Href: changeTile(shown.ID).href()}}
		}
		return out
	case shown.Empty:
		out := &widgets.EmptyOpts{Title: kit.Msg("web.studio.tile.empty")}
		if len(shown.Missing) > 0 {
			out.Text = kit.Lit(withoutText(ctx, shown.Missing))
		}
		return out
	}
	return nil
}

// says is the one sentence of a tile: its only figure, or what its chart has to say.
func says(ctx context.Context, shown studio.Shown) *design.Sentence {
	switch {
	case shown.Kind == studio.Figure && len(shown.Lines) == 1:
		line := shown.Lines[0]
		value, below := design.Figure("value", valueText(ctx, line.Value), design.Plain), design.Word("below", wordsText(ctx, line.Below))
		without := design.Word("currencies", design.Listed(ctx, line.Missing))
		out := design.Say("web.studio.says.figure", value, below)
		switch {
		case len(line.Missing) == 0:
		case below.Text == "":
			out = design.Say("web.studio.part", value, without)
		default:
			out = design.Say("web.studio.says.part", value, below, without)
		}
		return &out
	case shown.Kind == studio.Chart && course(shown) == nil: // a line says it itself
		return message(ctx, shown)
	}
	return nil
}

func message(ctx context.Context, shown studio.Shown) *design.Sentence {
	var out design.Sentence
	m := shown.Says
	value := design.Figure("value", valueText(ctx, m.Value), design.Plain)
	change := design.Figure("change", valueText(ctx, m.Change), design.Plain)
	switch m.Kind {
	case studio.Rose, studio.Fell:
		since, month := design.Word("since", design.Month(m.Since)), design.Word("month", design.Month(m.Day))
		if out = design.Say("web.studio.says."+string(m.Kind), change, since, month); m.Change.Kind == studio.Percent {
			// From 68% to 26% is 42 points, which nobody should read as 42%.
			first, last := shortPercents(ctx, m.From, m.Value)
			out = design.Say("web.studio.says.went", design.Figure("from", first, design.Plain), since, design.Figure("to", last, design.Plain), month)
		}
	case studio.Same:
		out = design.Say("web.studio.says.same", design.Word("since", design.Month(m.Since)), design.Word("month", design.Month(m.Day)), value)
	case studio.Highest:
		out = design.Say("web.studio.says.highest", design.Word("month", design.Month(m.Day)), value)
	case studio.Leads:
		out = design.Say("web.studio.says.leads", design.Word("name", m.Name), value)
	case studio.Kept, studio.Overspent:
		out = design.Say("web.studio.says."+string(m.Kind), value)
	default:
		return nil
	}
	return &out
}

// wordsText is a text with its figures filled in, as plain text.
func wordsText(ctx context.Context, words []studio.Words) string {
	var out strings.Builder
	for _, word := range words {
		if word.Value != nil {
			out.WriteString(valueText(ctx, *word.Value))
			continue
		}
		out.WriteString(word.Text)
	}
	return out.String()
}
