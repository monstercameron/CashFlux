// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// look is how a tile is drawn, wherever it stands.
type look struct {
	title kit.Text
	// says and empty return nil when there is nothing of the kind.
	says  rx.Getter[*design.Sentence]
	empty rx.Getter[*widgets.EmptyOpts]
	body  func(context.Context) h.Node
}

// drawn is a tile on what the kernel says it shows. Only a saved tile has a way back to its form.
func drawn(ctx context.Context, area studio.API, data *design.Data[studio.Shown], saved bool) look {
	return look{
		title: kit.Fn(design.Field(data, func(s studio.Shown) string { return s.Title })),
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
				return h.Key(func(t *rx.Track) string { return shape(shown(t)) }, func(ctx context.Context, _ string) h.Node {
					return evidence(ctx, area, shown(rx.Untracked()))
				})
			}})
		},
	}
}

// panel draws the tile by itself, while it is made.
func (l look) panel(ctx context.Context) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{Title: l.title, HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
		return h.Key(func(t *rx.Track) string { return emptyShape(ctx, l.empty(t)) }, func(ctx context.Context, _ string) h.Node {
			if nothing := l.empty(rx.Untracked()); nothing != nil {
				return widgets.EmptyState(ctx, *nothing)
			}
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{l.sentence, l.body}})
		})
	}})
}

func (l look) sentence(ctx context.Context) h.Node {
	text := func(t *rx.Track) string {
		if now := l.says(t); now != nil {
			return now.String(ctx)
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
	return nothing.Title.Resolve(ctx)
}

// shape changes with anything a tile shows, so that it is drawn again only then.
func shape(shown studio.Shown) string {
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
		if saved {
			out.Actions = []widgets.Action{{ID: "change", Label: kit.Msg("web.studio.tile.change"), Href: changeTile(shown.ID).href()}}
		}
		return out
	case shown.Empty:
		return &widgets.EmptyOpts{Title: kit.Msg("web.studio.tile.empty")}
	}
	return nil
}

// says is the one sentence of a tile: its only figure, or what its chart has to say.
func says(ctx context.Context, shown studio.Shown) *design.Sentence {
	switch {
	case shown.Kind == studio.Figure && len(shown.Lines) == 1:
		line := shown.Lines[0]
		out := design.Say("web.studio.says.figure", design.Figure("value", valueText(ctx, line.Value), design.Plain), design.Word("below", wordsText(ctx, line.Below)))
		return &out
	case shown.Kind == studio.Chart:
		return message(ctx, shown.Says)
	}
	return nil
}

func message(ctx context.Context, m studio.Message) *design.Sentence {
	var out design.Sentence
	value := design.Figure("value", valueText(ctx, m.Value), design.Plain)
	change := design.Figure("change", valueText(ctx, m.Change), design.Plain)
	switch m.Kind {
	case studio.Rose, studio.Fell:
		out = design.Say("web.studio.says."+string(m.Kind), change)
	case studio.Highest:
		out = design.Say("web.studio.says.highest", design.Word("month", design.Month(m.Day)), value)
	case studio.Leads:
		out = design.Say("web.studio.says.leads", design.Word("name", m.Name), value)
	case studio.Same, studio.Kept, studio.Overspent:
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
