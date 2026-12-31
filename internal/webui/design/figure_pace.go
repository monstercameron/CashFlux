// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/money"
)

// PaceBar is an amount that fills up to a limit, such as a budget.
type PaceBar struct {
	ID, Name string
	// Sign is the glyph of a category, by its name, right before the name. See CategorySign.
	Sign string
	// Says is what is left or over: "$38.00 over".
	Says         string
	Tone         Tone
	Spent, Limit money.Money
	// Base is the regular limit before carried-over money or shared-pool coverage. When positive
	// and below Limit in the same currency, the track marks Base and shades the extra cushion
	// between Base and Limit so rollover and pool coverage are visible on the bar itself.
	Base money.Money
	// Elapsed is how much of the time is over, in percent. 0 draws no mark.
	Elapsed int
	// Note holds quiet lines shown under "$242.50 of $205.20", separated by newlines.
	Note string
	// Whole is the bar for all the others together. It is larger and cannot be pressed.
	Whole bool
	// Compare says that Limit is no limit but the usual amount. The figures read "$292.20, usually
	// $171.80", and what goes past it is a deeper ink instead of red.
	Compare bool
}

// share is how much of the limit is used, from 0.
func (b PaceBar) share() float64 {
	if b.Limit.Amount <= 0 {
		if b.Spent.Amount > 0 {
			return math.Inf(1)
		}
		return 0
	}
	return max(PlotValue(b.Spent)/PlotValue(b.Limit), 0)
}

// baseShare is where the regular limit ends as a share of Limit, strictly in (0, 1), or 0 when
// there is no rollover or shared-pool cushion to mark.
func (b PaceBar) baseShare() float64 {
	if !b.Base.IsPositive() || !b.Limit.IsPositive() || b.Base.Currency != b.Limit.Currency || b.Base.Amount >= b.Limit.Amount {
		return 0
	}
	return PlotValue(b.Base) / PlotValue(b.Limit)
}

// PacePicture draws all bars on one scale, their limit at the same place, with a mark for today
// across them: whatever reaches past the mark goes faster than the month. When money moves from
// one limit to another, it pours from bar to bar.
func PacePicture(bars rx.Getter[[]PaceBar]) Picture {
	p := &pace{bars: bars, words: context.Background()}
	return Picture{parts: p.parts, bare: true, draw: p.draw, begin: func(ctx context.Context) { p.words = ctx }}
}

type pace struct {
	bars  rx.Getter[[]PaceBar]
	words context.Context // the language of the frame
}

// of are the figures of a bar: "$242.50 of $205.20".
func (p *pace) of(b PaceBar) string {
	key := "web.picture.pace"
	if b.Compare {
		key = "web.picture.pace.usual"
	}
	return i18n.T(p.words, key, i18n.Str("spent", FullAmount(b.Spent)), i18n.Str("limit", FullAmount(b.Limit)))
}

// detail adds any extra note lines for the accessible numbers table.
func (p *pace) detail(b PaceBar) string {
	text := p.of(b)
	if lines := noteLines(b.Note); len(lines) > 0 {
		text += ", " + strings.Join(lines, ", ")
	}
	return text
}

func noteLines(note string) []string {
	if note == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(note, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (p *pace) parts(t *rx.Track) []PicturePart {
	var out []PicturePart
	for _, b := range p.bars(t) {
		out = append(out, PicturePart{ID: b.ID, Name: b.Name, Value: b.Says, Note: p.detail(b), Tone: b.Tone})
	}
	return out
}

// paceMost is the largest share of a limit that is drawn.
const paceMost = 2.75

// full is the share of the limit at the end of the track. There is always some room beyond the
// limit, and more for a large overrun, in few steps so that the limit rarely moves. A bar that is
// longer than the last of them is torn off at the end.
func (p *pace) full(t *rx.Track) float64 {
	most := 1.0
	for _, b := range p.bars(t) {
		most = max(most, b.share())
	}
	for _, room := range []float64{1.12, 1.25, 1.5, 2} {
		if most <= room {
			return room
		}
	}
	return paceMost
}

// wideBars is where a bar has its name, its lane and its words beside each other. All bars and the line
// above them then share the columns of the picture: with columns of its own the lane of a bar with long
// words would be shorter, and its limit would stand elsewhere.
const (
	wideBars  = "(min-width: 44rem)"
	ofAllBars = "grid-column: 1 / -1; grid-template-columns: subgrid"
)

var (
	paceStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: grid; margin: 0; padding: 0"),
			css.Container(wideBars, css.Decls("grid-template-columns: minmax(10rem, 18rem) minmax(0, 1fr) minmax(7rem, auto); column-gap: var(--fw-space-md)")))
	}}
	paceList = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; margin: 0; padding: 0; list-style: none"), css.Container(wideBars, css.Decls(ofAllBars)))
	}}
	paceItem = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; min-width: 0"), css.Container(wideBars, css.Decls(ofAllBars)))
	}}
	paceRow = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: baseline; gap: var(--fw-space-2xs) var(--fw-space-md); width: 100%; margin: 0; padding: var(--fw-space-xs) 0; border: none; border-radius: var(--fw-radius-sm); background: none; font: inherit; line-height: var(--fw-leading-tight); text-align: start; color: inherit"),
			css.AttrSel(`[data-whole="true"]`, css.Decls("--pace-weight: var(--fw-weight-semibold); --pace-text: var(--fw-text-lg); --pace-gap: 0.375rem; --pace-lane: 3.75rem; --pace-lane-small: 2.25rem; margin-block-end: var(--fw-space-xs); padding-block-end: var(--fw-space-sm); border-block-end: var(--fw-line-subtle); border-radius: 0")),
			css.AttrSel(`[type="button"]`, css.Decls("--pace-weight: var(--fw-weight-semibold); cursor: pointer"),
				css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-surface-alt); box-shadow: 0 0 0 var(--fw-space-2xs) var(--fw-surface-alt)")))),
			css.Container(wideBars, css.Decls(ofAllBars+"; align-items: center; padding-block: var(--fw-space-xs)"),
				css.AttrSel(`[data-whole="true"]`, css.Decls("padding-block: 0 var(--fw-space-xs)"))),
			css.Container(narrowList, css.Decls("grid-template-columns: minmax(0, 1fr)")),
			css.Container(slimList, css.Decls("grid-template-columns: minmax(0, 1fr)")), ds.FocusRing)
	}}
	paceName = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-3xs, 0.125rem); min-width: 0; word-break: normal; overflow-wrap: break-word"))
	}}
	// A name of two lines stays beside its glyph.
	paceNamed = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("display: flex; align-items: start")) }}
	paceTitle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-weight: var(--pace-weight, var(--fw-weight-medium)); font-size: var(--pace-text, inherit)"),
			css.Container(slimList, css.Decls("hyphens: auto; "+fmt.Sprintf(slimTitle, "var(--pace-text, var(--fw-text-base))")), css.RawDecl("hyphenate-limit-chars", "12 5 4")))
	}}
	paceLink = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Media("(hover: hover)", css.Hover(css.Decls("text-decoration: underline; text-underline-offset: var(--fw-size-underline-offset)"))))
	}}
	paceNote = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-size: var(--fw-text-sm); font-variant-numeric: lining-nums; color: var(--fw-muted)"))
	}}
	paceSays = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("font-variant-numeric: tabular-nums lining-nums; text-align: end; white-space: nowrap; color: var(--fw-fg-soft)"),
			css.AttrSel(`[data-tone="bad"]`, css.Decls("font-weight: var(--fw-weight-semibold)")), css.Container(wideBars, css.Decls("order: 3")),
			css.Container(narrowList, css.Decls("text-align: start; white-space: normal")),
			css.Container(slimList, css.Decls("text-align: start; white-space: normal")))...)
	}}
	// The rows touch each other, so that the marks of today make one line down the picture.
	paceLane = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; position: relative; display: block; height: var(--pace-lane-small, 1.5rem); overflow: clip"),
			css.Container(wideBars, css.Decls("grid-column: auto; order: 2; height: var(--pace-lane, 3.25rem)")))
	}}
	paceTrack = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0.25rem; inset-inline-start: 0; width: var(--limit); background: "+emptyTrack+"; overflow: visible"),
			css.Container(wideBars, css.Decls("inset-block: var(--pace-gap, 0.875rem)")))
	}}
	paceCushion = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0.25rem; inset-inline-start: var(--base); width: calc(var(--limit) - var(--base)); pointer-events: none; background: repeating-linear-gradient(-45deg, color-mix(in srgb, var(--fw-chart-2) 22%, transparent) 0 4px, transparent 4px 8px)"),
			css.Container(wideBars, css.Decls("inset-block: var(--pace-gap, 0.875rem)")),
			css.Media(forced, css.Decls("border-inline-start: var(--fw-border-width) dashed CanvasText")))
	}}
	paceBase = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0.125rem; inset-inline-start: var(--base); width: 0; border-inline-start: var(--fw-border-width) dotted var(--fw-muted); pointer-events: none"),
			css.Container(wideBars, css.Decls("inset-block: calc(var(--pace-gap, 0.875rem) - 0.125rem)")))
	}}
	paceFill = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0.25rem; inset-inline: 0; transform-origin: 0 50%; scale: var(--share) 1; background: var(--fw-chart-1)"),
			css.AttrSel(`[data-tone="watch"]`, css.Decls("background: var(--fw-chart-3)")), css.AttrSel(`[data-over="true"]`, css.Decls("background: var(--fw-signal); scale: var(--all) 1")),
			css.AttrSel(`[data-over="usual"]`, css.Decls("background: color-mix(in srgb, var(--fw-chart-1) 60%, var(--fw-fg)); scale: var(--all) 1")),
			css.AttrSel(`[data-torn="true"]`, css.Decls("clip-path: polygon(0 0, 100% 0, calc(100% - 0.5rem) 16%, 100% 33%, calc(100% - 0.5rem) 50%, 100% 67%, calc(100% - 0.5rem) 84%, 100% 100%, 0 100%)")),
			css.Container(wideBars, css.Decls("inset-block: var(--pace-gap, 0.875rem)")),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("scale var(--fw-duration-long) var(--fw-ease-out)")))
	}}
	paceLimit = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0; inset-inline-start: var(--limit); width: var(--fw-border-width-strong); margin-inline-start: calc(-1 * var(--fw-border-width-strong)); background: var(--fw-fg)"),
			css.Container(wideBars, css.Decls("inset-block: calc(var(--pace-gap, 0.875rem) - 0.25rem)")))
	}}
	paceToday = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0; inset-inline-start: var(--today); border-inline-start: var(--fw-border-width-strong) dashed var(--fw-fg)"))
	}}
	paceHead = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: none"),
			css.Container(wideBars, css.Decls("display: grid; "+ofAllBars+"; height: 1.25rem; font-size: var(--fw-text-sm); line-height: 1; color: var(--fw-muted)")))
	}}
	paceHeadLane  = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("grid-column: 2; position: relative")) }}
	paceTodayText = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline-start: var(--today); translate: -50% 0; white-space: nowrap"))
	}}
	pourStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 0; inset-inline-start: 0; width: 1.125rem; height: 1.5rem; margin: -0.75rem 0 0 -0.5625rem; fill: var(--fw-blue); pointer-events: none"))
	}}
)

func (p *pace) draw(ctx context.Context, s *stage) h.Node {
	list := &h.ElRef{}
	return h.Div(paceStyle.Sheet(), h.Ref(list), p.today(ctx),
		h.Ol(paceList.Sheet(), h.Role("list"), h.ForSlice(p.bars, func(b PaceBar) string { return b.ID }, func(a, b PaceBar) bool { return a == b },
			func(ctx context.Context, item rx.Read[PaceBar], _ rx.Read[int]) h.Node {
				return h.Li(paceItem.Sheet(), h.Data("bar", item.Peek().ID), p.bar(ctx, s, item))
			})),
		p.pouring(ctx, list))
}

// commonDay is where the word for today stands: over the mark of the whole, or over the one most
// bars have. Budgets of a week and of a year have theirs elsewhere.
func commonDay(bars []PaceBar) int {
	count := map[int]int{}
	best := 0
	for _, b := range bars {
		if b.Elapsed <= 0 || b.Elapsed >= 100 {
			continue
		}
		if b.Whole {
			return b.Elapsed
		}
		if count[b.Elapsed]++; count[b.Elapsed] > count[best] {
			best = b.Elapsed
		}
	}
	return best
}

// today names the marks.
func (p *pace) today(ctx context.Context) h.Node {
	same := func(t *rx.Track) int { return commonDay(p.bars(t)) }
	return h.If(func(t *rx.Track) bool { return same(t) > 0 }, func(ctx context.Context) h.Node {
		return h.Div(paceHead.Sheet(), h.Aria("hidden", "true"), h.Div(paceHeadLane.Sheet(),
			h.Span(paceTodayText.Sheet(), css.BindProp("--today", func(t *rx.Track) string { return percent(float64(same(t)) / 100 / p.full(t)) }), kit.Msg("web.picture.today").Node(ctx))))
	})
}

func (p *pace) bar(ctx context.Context, s *stage, item rx.Read[PaceBar]) h.Node {
	v := visitOf(ctx)
	first := v.first(s.name + " bar " + item.Peek().ID)
	place := func(share func(PaceBar) float64) rx.Getter[string] {
		return func(t *rx.Track) string { return percent(min(share(item.Get(t))/p.full(t), 1)) }
	}
	tone := toneAttr(func(t *rx.Track) Tone { return item.Get(t).Tone })
	fills := func(share func(PaceBar) float64, look ...h.Item) h.Node {
		return h.Span(append(look, paceFill.Sheet(), h.OnMount(func(ctx context.Context, el *h.ElRef) {
			if first && v.moves(el) {
				newMover(ctx, el).play(movement{wait: drawWait, time: drawTime, ease: easeOut, frames: []graphics.Keyframe{{"scale": "0 1"}, {"scale": place(share)(rx.Untracked()) + " 1"}}}, nil)
			}
		}))...)
	}
	torn := h.BindAttr("data-torn", func(t *rx.Track) string { return boolText(item.Get(t).share() > paceMost) })
	over := h.BindAttr("data-over", func(t *rx.Track) string {
		if item.Get(t).Compare {
			return "usual"
		}
		return "true"
	})
	// Up to the limit it is ink like the others. Only what goes over it is red.
	// When the effective limit is zero or negative (e.g. a carried deficit), nothing is within allowance.
	within := func(b PaceBar) float64 {
		if b.Limit.Amount <= 0 {
			return 0
		}
		return min(b.share(), 1)
	}
	clickable := s.choose != nil && !item.Peek().Whole
	nameClass := h.Group(paceTitle.Sheet())
	if clickable {
		nameClass = h.Group(paceTitle.Sheet(), paceLink.Sheet())
	}
	title := h.Span(nameClass, h.Data("pace-title", ""), h.Text(func(t *rx.Track) string { return item.Get(t).Name }))
	sign := signBefore(ctx, func(t *rx.Track) string { return item.Get(t).Sign })
	notes := h.ForSlice(func(t *rx.Track) []string { return noteLines(item.Get(t).Note) }, func(line string) string { return line }, func(a, b string) bool { return a == b },
		func(_ context.Context, line rx.Read[string], _ rx.Read[int]) h.Node {
			return h.Span(paceNote.Sheet(), h.Span(ds.SrOnly, h.T(", ")), h.Text(line.Get))
		})
	hasCushion := func(t *rx.Track) bool { return item.Get(t).baseShare() > 0 }
	items := []h.Item{paceRow.Sheet(),
		h.Span(paceName.Sheet(), h.Span(paceNamed.Sheet(), sign, title), h.T(" "),
			h.Span(paceNote.Sheet(), h.Text(func(t *rx.Track) string { return p.of(item.Get(t)) })), notes), h.T(" "),
		h.Span(paceSays.Sheet(), tone, h.Text(func(t *rx.Track) string { return item.Get(t).Says })), h.T(" "),
		h.Span(paceLane.Sheet(), h.Aria("hidden", "true"), h.Data("lane", ""),
			css.BindProp("--limit", place(func(PaceBar) float64 { return 1 })), css.BindProp("--share", place(within)), css.BindProp("--all", place(PaceBar.share)),
			css.BindProp("--base", place(PaceBar.baseShare)),
			css.BindProp("--today", place(func(b PaceBar) float64 { return float64(b.Elapsed) / 100 })),
			h.Span(paceTrack.Sheet()),
			h.If(hasCushion, func(context.Context) h.Node { return h.Span(paceCushion.Sheet(), h.Data("cushion", "true")) }),
			fills(PaceBar.share, over, torn), fills(within, tone),
			h.If(hasCushion, func(context.Context) h.Node { return h.Span(paceBase.Sheet(), h.Data("base-mark", "true")) }),
			h.Span(paceLimit.Sheet()),
			h.If(func(t *rx.Track) bool { e := item.Get(t).Elapsed; return e > 0 && e < 100 }, func(context.Context) h.Node { return h.Span(paceToday.Sheet()) })),
		h.BindAttr("data-whole", func(t *rx.Track) string { return boolText(item.Get(t).Whole) })}
	if !clickable {
		return h.Div(items...)
	}
	id := item.Peek().ID
	return h.Button(append(items, h.Type("button"), keepOnPaper(), h.OnClick(func(h.Event) { s.choose(id) }))...)
}

// pour is money that has just gone from one limit to another.
type pour struct{ from, to string }

// poured finds it: one limit went down by as much as another went up. Undoing it pours it back.
func poured(before, now []PaceBar) (pour, bool) {
	var out pour
	var down, up int64
	for _, b := range now {
		i := slices.IndexFunc(before, func(old PaceBar) bool { return old.ID == b.ID })
		if i < 0 || before[i].Limit.Currency != b.Limit.Currency {
			continue
		}
		switch by := b.Limit.Amount - before[i].Limit.Amount; {
		case by < 0 && out.from == "":
			out.from, down = b.ID, -by
		case by > 0 && out.to == "":
			out.to, up = b.ID, by
		case by != 0:
			return pour{}, false
		}
	}
	return out, down > 0 && down == up
}

// pouring lets a drop go from the bar that gave to the bar that got.
func (p *pace) pouring(ctx context.Context, list *h.ElRef) h.Node {
	v := visitOf(ctx)
	before := p.bars(rx.Untracked())
	drop := rx.New(pour{})
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := p.bars(t)
		moved, found := poured(before, now)
		before = now
		if found && v.moves(list) {
			drop.Set(moved)
		}
	})
	return h.Key(drop.Get, func(ctx context.Context, moved pour) h.Node {
		if moved.from == "" {
			return h.Fragment()
		}
		return h.Svg(pourStyle.Sheet(), h.Attr("viewBox", "0 0 12 16"), h.Attr("focusable", "false"), h.Aria("hidden", "true"), h.Path(h.Attr("d", dropShape)),
			h.OnMount(func(ctx context.Context, el *h.ElRef) {
				end := func() { rx.After(ctx, time.Millisecond, func() { drop.Set(pour{}) }) }
				from, ok := p.end(list, moved.from)
				to, found := p.end(list, moved.to)
				if !ok || !found {
					end()
					return
				}
				newMover(ctx, el).play(movement{time: 2 * changeTime, ease: easeInOut, frames: []graphics.Keyframe{
					{"translate": from, "scale": "0.4", "opacity": "0"}, {"translate": from, "scale": "1", "opacity": "1"}, {"translate": to, "scale": "1", "opacity": "1"}, {"translate": to, "scale": "0.4", "opacity": "0"},
				}}, end)
			}))
	})
}

// end is where the limit of a bar is, seen from the list.
func (p *pace) end(list *h.ElRef, id string) (string, bool) {
	lane := list.Find(`[data-bar="` + id + `"] [data-lane]`)
	if lane == nil {
		return "", false
	}
	paper, box := list.BoundingRect(), lane.BoundingRect()
	limit := box.Width / p.full(rx.Untracked())
	return px(box.Left-paper.Left+limit) + " " + px(box.Top-paper.Top+box.Height/2), box.Width > 0
}
