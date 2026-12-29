// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

// The pictures of ways to look at something, where Widgets has no glyph.
var (
	// One arrow goes out while the other comes in: money that goes from one place to another.
	picMove = &picture{"move", []signPart{{path: goesOut, move: away("translateX(3px)", signBrisk, signNow)}, {path: comesIn, move: away("translateX(-3px)", signBrisk, afterStep)}}}
	// The lines are written one after the other.
	picList = &picture{"list", []signPart{{path: "M4 6.5v.1M4 12v.1M4 17.5v.1"}, {path: "M8 6.5h12", move: drawn(signNow)}, {path: "M8 12h12", move: drawn(afterStep)}, {path: "M8 17.5h12", move: drawn(afterBeat)}}}
	// The columns grow down.
	picBoard = &picture{"board", []signPart{{path: "M4 4.5h4.5V19H4z", x: 6, y: 4.5, move: popped(signNow)}, {path: "M10 4.5h4.5V14H10z", x: 12, y: 4.5, move: popped(afterStep)}, {path: "M16 4.5h4.5v7H16z", x: 18, y: 4.5, move: popped(afterBeat)}}}
	picTable = &picture{"table", []signPart{{path: "M4 5h16v14H4z"}, {path: "M4 10h16", move: drawn(signNow)}, {path: "M4 14.5h16", move: drawn(afterStep)}, {path: "M10 5v14", move: drawn(afterBeat)}}}
	// The roof is lifted off the bank.
	picBank = &picture{"bank", []signPart{{path: "M3.5 9.5 12 4l8.5 5.5z", x: 12, y: 9.5, move: away("translateY(-2px)", signBrisk, signNow)}, {path: "M6 12.5V17M12 12.5V17M18 12.5V17M4 20h16"}}}
	// The bag is taken by its handles.
	picBag = &picture{"bag", []signPart{{path: "M5.5 8.5h13l1 11.5h-15z"}, {path: "M9 11V7a3 3 0 0 1 6 0v4", x: 12, y: 8.5, move: away("translateY(-2px)", signBrisk, signNow)}}}
	// The months of the year go by.
	picYear = &picture{"year", []signPart{{path: "M4 4.5h16v15.5H4z"}, {path: "M8 9v.1M12 9v.1M16 9v.1", move: drawn(signNow)}, {path: "M8 12.5v.1M12 12.5v.1M16 12.5v.1", x: 12, y: 12.5, move: popped(afterStep)}, {path: "M8 16v.1M12 16v.1M16 16v.1", x: 12, y: 16, move: popped(afterBeat)}}}
	// The picture on the screen comes on.
	picDevice = &picture{"device", []signPart{{path: "M3.5 5h17v11h-17zM9 20h6M12 16v4"}, {path: "m9 10.5 2 2 4-4", move: drawn(signNow)}}}

	// The tick comes into the shield.
	picShield = &picture{"shield", []signPart{{path: "M12 3.5 19 6v5.5c0 4.4-3 7.4-7 9-4-1.6-7-4.6-7-9V6z"}, {path: "m9 11.5 2.2 2.2 3.8-3.9", move: drawn(signNow)}}}
	// The pin lands on its place.
	picTrip = &picture{"trip", []signPart{{path: "M12 20.5c-4-4.4-6-7.3-6-10.2a6 6 0 0 1 12 0c0 2.9-2 5.8-6 10.2zM12 8.1a2.2 2.2 0 1 0 0 4.4 2.2 2.2 0 0 0 0-4.4z", x: 12, y: 12, move: away("translateY(-3px)", signBrisk, signNow)}}}
	// Struck out: the question does not count.
	picBeside = &picture{"beside", []signPart{{path: "M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16z"}, {path: "m6.4 6.4 11.2 11.2", move: drawn(signNow)}}}

	picMinus = &picture{"minus", []signPart{{path: "M5 12h14", x: 12, y: 12, move: away("scale(0.7, 1)", signBrisk, signNow)}}}
	picUp    = &picture{"up", []signPart{{path: "M12 19V5M6 11l6-6 6 6", move: away("translateY(-3px)", signBrisk, signNow)}}}
	picDown  = &picture{"down", []signPart{{path: "M12 5v14M6 13l6 6 6-6", move: away("translateY(3px)", signBrisk, signNow)}}}
)

// choiceSigns say what a tab or a choice shows. They count before actSigns, which are for what a button does.
var choiceSigns = []labelSign{
	{sign{picture: picList}, map[string][]string{"en": {"list", "all items"}, "es": {"lista", "todos"}}},
	{sign{picture: picBoard}, map[string][]string{"en": {"board"}, "es": {"tablero"}}},
	{sign{picture: picTable}, map[string][]string{"en": {"table"}, "es": {"tabla"}}},
	{sign{picture: picOwn}, map[string][]string{"en": {"wall", "tiles"}, "es": {"mural", "recuadros"}}},
	{sign{glyph: glyph.Clock}, map[string][]string{"en": {"coming up", "history"}, "es": {"próximamente", "historial"}}},
	{sign{glyph: glyph.Bell}, map[string][]string{"en": {"now"}, "es": {"ahora"}}},
	{sign{glyph: glyph.Calendar}, map[string][]string{"en": {"calendar", "month", "day"}, "es": {"calendario", "mes", "día"}}},
	{sign{picture: picYear}, map[string][]string{"en": {"year", "year ahead"}, "es": {"año", "el año próximo"}}},
	{sign{glyph: glyph.Chart}, map[string][]string{"en": {"by day", "by month", "by year", "figures", "what you own and owe"}, "es": {"por día", "por mes", "por año", "cifras", "lo que tienes y lo que debes"}}},
	{sign{picture: picPlanning}, map[string][]string{"en": {"net worth", "by gain", "changed most"}, "es": {"patrimonio", "por ganancia", "lo que más cambió"}}},
	{sign{picture: picSort}, map[string][]string{"en": {"my order", "largest"}, "es": {"mi orden", "las más grandes"}}},
	{sign{picture: picEvents}, map[string][]string{"en": {"priority"}, "es": {"prioridad"}}},
	{sign{picture: picUp}, map[string][]string{"en": {"important"}, "es": {"importante"}}},
	{sign{picture: picMinus}, map[string][]string{"en": {"normal", "you owe"}, "es": {"normal", "debes"}}},
	{sign{picture: picDown}, map[string][]string{"en": {"low"}, "es": {"baja"}}},
	{sign{glyph: glyph.Plus}, map[string][]string{"en": {"in your favor"}, "es": {"a tu favor"}}},
	{sign{picture: picCategories}, map[string][]string{"en": {"kind", "merchant names"}, "es": {"tipo", "nombres de comercios"}}},
	{sign{picture: picBank}, map[string][]string{"en": {"bank", "loans"}, "es": {"banco", "préstamos"}}},
	{sign{glyph: glyph.Folder}, map[string][]string{"en": {"my groups"}, "es": {"mis grupos"}}},
	{sign{picture: picAccounts}, map[string][]string{"en": {"cash", "by account"}, "es": {"efectivo", "por cuenta"}}},
	{sign{picture: picBag}, map[string][]string{"en": {"purchase"}, "es": {"compra"}}},
	{sign{glyph: glyph.Sun}, map[string][]string{"en": {"retirement", "light"}, "es": {"jubilación", "claro"}}},
	{sign{glyph: glyph.Moon}, map[string][]string{"en": {"dark"}, "es": {"oscuro"}}},
	{sign{glyph: glyph.Contrast}, map[string][]string{"en": {"high contrast"}, "es": {"alto contraste"}}},
	{sign{picture: picDevice}, map[string][]string{"en": {"as your device"}, "es": {"como tu dispositivo"}}},
	{sign{picture: picLamp}, map[string][]string{"en": {"insights"}, "es": {"observaciones"}}},
	{sign{glyph: glyph.Refresh}, map[string][]string{"en": {"automations", "workflows"}, "es": {"automatizaciones"}}},
	{sign{picture: picPlan}, map[string][]string{"en": {"plan"}, "es": {"plan"}}},
	{sign{picture: picDebt}, map[string][]string{"en": {"cards"}, "es": {"tarjetas"}}},
	{sign{picture: picHousehold}, map[string][]string{"en": {"people"}, "es": {"personas"}}},
	{sign{glyph: glyph.Share}, map[string][]string{"en": {"shared costs"}, "es": {"gastos compartidos"}}},
	{sign{glyph: glyph.Branch}, map[string][]string{"en": {"rules"}, "es": {"reglas"}}},
	{sign{glyph: glyph.File}, map[string][]string{"en": {"pages"}, "es": {"páginas"}}},
}

func choiceSign(label string) *sign {
	if found := signIn(choiceSigns, label); found != nil {
		return found
	}
	return actSign(label)
}

var choiceSignStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: inline-flex; align-items: center; justify-content: center; vertical-align: -0.2em; flex: none"))
}}

// choiceMarks draws a sign for each of these labels, or none at all. Signs help to tell choices apart, so
// either every choice has one of its own or all stay plain, such as 30, 60 and 90 days.
func choiceMarks(labels []string) []func(context.Context) h.Node {
	seen, out := map[sign]bool{}, make([]func(context.Context) h.Node, len(labels))
	letters := 0
	for _, label := range labels {
		s := choiceSign(label)
		if s == nil || seen[*s] {
			return nil
		}
		seen[*s] = true
		letters += utf8.RuneCountInString(label)
	}
	// On a phone the words come first: signs that would push them out of sight are left out.
	room := "phone"
	if letters*9+len(labels)*56 > 320 {
		room = "wide"
	}
	for i, label := range labels {
		s := choiceSign(label)
		out[i] = func(ctx context.Context) h.Node {
			return h.Span(choiceSignStyle.Sheet(), h.Data("choice-sign", room), h.Aria("hidden", "true"), s.draw(ctx, glyph.AnimSpecial, glyph.OnHover))
		}
	}
	return out
}

func choiceRules() []css.GlobalRule {
	const long = `[data-choice-sign="wide"]`
	return []css.GlobalRule{
		// The place Widgets has for a sign is a line of text, on which a picture would stand too high.
		css.Global(css.LayerWhen, "span:has(> [data-choice-sign])", css.Decls("display: flex")),
		// Center all category icons (both static SVG paths and wrapped picture signs) evenly inside pickers and rows.
		css.Global(css.LayerWhen, "span:has(> [data-category-sign])", css.Decls("display: inline-flex; align-items: center; justify-content: center")),
		// On the baseline the line would keep room for the tails of letters below, and the words stand too high.
		css.Global(css.LayerWhen, "button > span:has(> span > [data-choice-sign])", css.Decls("vertical-align: top")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, long+", span:has(> "+long+")", css.Decls("display: none")),
	}
}

// Segmented is kit.Segmented with a sign on each choice that says what it shows. A choice that has a sign
// already keeps it.
func Segmented(ctx context.Context, o kit.SegmentedOpts) h.Node {
	signed := func(options []kit.Option) []kit.Option {
		labels := make([]string, len(options))
		for i, option := range options {
			if option.Leading != nil {
				return options
			}
			labels[i] = option.Label.Resolve(ctx)
		}
		marks := choiceMarks(labels)
		if marks == nil {
			return options
		}
		out := slices.Clone(options)
		for i := range out {
			out[i].Leading = marks[i]
		}
		return out
	}
	o.Options = signed(o.Options)
	if get := o.OptionsFn; get != nil {
		o.OptionsFn = func(t *rx.Track) []kit.Option { return signed(get(t)) }
	}
	return kit.Segmented(ctx, o)
}

// tabSigns puts a sign before the name of each tab. A tab of Widgets takes only a letter for a sign, but
// what is in its Attrs stands in the same place.
func tabSigns(ctx context.Context, tabs []widgets.Tab) {
	labels := make([]string, len(tabs))
	for i, tab := range tabs {
		labels[i] = tab.Label.Resolve(ctx)
	}
	for i, mark := range choiceMarks(labels) {
		tabs[i].Attrs = append(slices.Clone(tabs[i].Attrs), mark(ctx))
	}
}
