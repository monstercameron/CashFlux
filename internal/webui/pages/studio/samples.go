// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// tileView is every tile the household has made, and below them finished ones to start from. Somebody
// who has never made one sees a finished one first, with the household's own figures in it.
func (p *page) tileView(ctx context.Context) h.Node {
	samples := func(made bool) func(context.Context) h.Node {
		return func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool {
				now, _ := p.tiles.Get(t)
				return now.CanEdit && (len(now.Tiles) > 0) == made
			}, func(ctx context.Context) h.Node { return p.samplesDeferred(ctx, made) })
		}
	}
	return design.Stacked(ctx, samples(false), p.tileList, samples(true))
}

// shownSamples are the finished tiles that stand on the page, one of each kind that people ask for
// most. The others are behind "Add tile".
var shownSamples = []string{"daily", "flow", "largest", "kept"}

// samplesDeferred loads Ready immediately when it stands at the top of an empty Studio, and waits
// until it scrolls near the window (or receives interaction) when it sits below the household's tiles.
func (p *page) samplesDeferred(ctx context.Context, deferLoad bool) h.Node {
	if !deferLoad {
		return p.samples(ctx)
	}
	load := rx.New(false)
	start := func() {
		if !load.Peek() {
			load.Set(true)
		}
	}
	return h.Div(
		h.On("pointerdown", func(h.Event) { start() }),
		h.On("focusin", func(h.Event) { start() }),
		h.On("keydown", func(h.Event) { start() }),
		h.OnMount(func(ctx context.Context, el *h.ElRef) {
			stopgap.AfterFirstPaint(ctx, func() {
				if ctx.Err() != nil || load.Peek() {
					return
				}
				near := stopgap.NearWindow(ctx, el, design.BoardNearWindow)
				rx.WatchSync(ctx, func(t *rx.Track) {
					if near(t) {
						start()
					}
				})
			})
		}),
		h.IfElse(load.Get, p.samples, func(ctx context.Context) h.Node {
			return design.Panel(ctx, widgets.PanelOpts{
				Title: kit.Msg("web.studio.samples"), HeadingLevel: 2,
				Body: func(ctx context.Context) h.Node {
					return h.P(ds.Prose, kit.Msg("web.studio.samples.text").Node(ctx))
				},
			})
		}),
	)
}

// How many lines of waiting are as high as the finished tiles: beside their names, and below them on a phone.
const wideSamples, narrowSamples = 10, 34

// samples shows finished tiles one at a time, as they would look when they are kept as they are.
func (p *page) samples(ctx context.Context) h.Node {
	ready := design.Read(ctx, p.Made.Ready)
	return design.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg("web.studio.samples"), HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			lines := wideSamples
			if observers.MatchMedia(ctx, ds.BelowMD)(rx.Untracked()) {
				lines = narrowSamples
			}
			return design.Load(ctx, design.LoadOpts[[]studio.Ready]{Data: ready, Lines: lines, View: p.sampler})
		},
	})
}

func (p *page) sampler(ctx context.Context, all rx.Getter[[]studio.Ready]) h.Node {
	language := design.Tongue(ctx)
	chosen := rx.New(shownSamples[0])
	chips := make([]kit.Option, len(shownSamples))
	for i, id := range shownSamples {
		id := id
		chips[i] = kit.Option{Value: id, Label: kit.Fn(func(t *rx.Track) string { language(t); return readyTitle(ctx, id) })}
	}
	// The chosen one is drawn again when it, or what it shows, changes.
	now := func(t *rx.Track) studio.Ready {
		id, tiles := chosen.Get(t), all(t)
		if at := slices.IndexFunc(tiles, func(tile studio.Ready) bool { return tile.ID == id }); at >= 0 {
			return tiles[at]
		}
		return studio.Ready{ID: id, Shown: studio.Shown{Empty: true}}
	}
	return widgets.Grid(ctx, widgets.GridOpts{Columns: 2, Gap: widgets.GapLG, Items: []widgets.GridItem{
		{Body: func(ctx context.Context) h.Node {
			return stacked(ctx,
				func(ctx context.Context) h.Node { return h.P(ds.Prose, kit.Msg("web.studio.samples.text").Node(ctx)) },
				func(ctx context.Context) h.Node {
					return design.Segmented(ctx, kit.SegmentedOpts{Label: kit.Msg("web.studio.samples.pick"), Value: chosen, Options: chips, Wrap: true})
				})
		}},
		{Body: func(ctx context.Context) h.Node {
			return h.Div(h.Aria("live", "polite"), h.Key(func(t *rx.Track) string { one := now(t); return language(t) + "\x00" + one.ID + shape(one.Shown) }, func(ctx context.Context, _ string) h.Node {
				return p.finished(ctx, now(rx.Untracked()))
			}))
		}},
	}})
}

// finished is one ready tile with the way to make it one's own.
func (p *page) finished(ctx context.Context, tile studio.Ready) h.Node {
	shown := brief(tile.Shown)
	shown.Title = readyTitle(ctx, tile.ID)
	if shown.Kind == studio.Figure && len(shown.Lines) == 1 {
		if below := readyBelow(ctx, tile.ID); below != "" {
			lines := slices.Clone(shown.Lines)
			lines[0].Below = localizeBelowWords(below, lines[0].Below)
			shown.Lines = lines
		}
	}
	title, below := shown.Title, readyBelow(ctx, tile.ID)
	return stacked(ctx,
		func(ctx context.Context) h.Node { return p.source().still(ctx, shown).panel(ctx, 3) },
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "keep-as-is", Disabled: p.do.IsBusy, AriaLabel: kit.Msg("web.studio.starter.keep.of", design.Named("name", title))},
						Label:  kit.Msg("web.studio.starter.keep"), Variant: kit.Secondary,
						OnClick: func() { p.keepStarter(tile.ID, title, below) },
					})
				},
				func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "keep", AriaLabel: kit.Msg("web.studio.samples.use.of", design.Named("name", title))},
						Label:  kit.Msg("web.studio.samples.use"), Href: newTile(tile.ID).href(), Variant: kit.Outline,
					})
				},
				func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "more"}, Label: kit.Msg("web.studio.samples.more"), Variant: kit.Ghost, OnClick: p.add})
				},
			}})
		})
}

// applyStarter fills a new starter tile draft with its localized title and caption.
func applyStarter(draft studio.Draft, title, below string) studio.Draft {
	if draft.Title == "" && title != "" {
		draft.Title = title
	}
	if below == "" {
		return draft
	}
	if len(draft.Lines) == 1 {
		lines := slices.Clone(draft.Lines)
		lines[0].Below = below
		draft.Lines = lines
	}
	if len(draft.Steps) > 0 {
		steps := slices.Clone(draft.Steps)
		for i := range steps {
			if steps[i].Kind == studio.Show && steps[i].Line.Below != "" {
				steps[i].Line.Below = below
			}
		}
		draft.Steps = steps
	}
	return draft
}

func (p *page) keepStarter(id, title, below string) {
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			form, err := p.Made.Form(ctx, studio.Seed{From: id})
			if err != nil {
				return kernel.Receipt{}, err
			}
			return p.Made.AddTile(ctx, applyStarter(form.Draft, title, below))
		},
		Done: kit.Msg("web.studio.saved"),
	})
}

// readyBelow returns the localized caption template for a ready figure tile, or "" if none.
func readyBelow(ctx context.Context, id string) string {
	key := "studio.below." + id
	if text := design.Wording(ctx, key); text != key {
		return text
	}
	return ""
}

// localizeBelowWords swaps the text segments of an evaluated caption with the localized template,
// keeping the already-evaluated formula values in place.
func localizeBelowWords(template string, current []studio.Words) []studio.Words {
	var values []studio.Words
	for _, w := range current {
		if w.Value != nil || w.Problem != nil {
			values = append(values, w)
		}
	}
	var out []studio.Words
	rest, vi := template, 0
	for {
		open := strings.Index(rest, "{{")
		if open < 0 {
			if rest != "" {
				out = append(out, studio.Words{Text: rest})
			}
			break
		}
		end := strings.Index(rest[open:], "}}")
		if end < 0 {
			if rest != "" {
				out = append(out, studio.Words{Text: rest})
			}
			break
		}
		if open > 0 {
			out = append(out, studio.Words{Text: rest[:open]})
		}
		if vi < len(values) {
			out = append(out, values[vi])
			vi++
		}
		rest = rest[open+end+2:]
	}
	return out
}

// stacked puts parts below one another, close together.
func stacked(ctx context.Context, parts ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapMD, Items: parts})
}
