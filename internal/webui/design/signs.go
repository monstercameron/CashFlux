// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

// picture is a sign Widgets has no glyph for. It is drawn on the same grid of 24 by 24 and, like every
// glyph of Widgets, has a movement of its own that shows what it stands for. It plays once while somebody
// points at the link or button around it.
type picture struct {
	name  string
	parts []signPart
}

// signPart is a piece of a picture that can move by itself. x and y are the point it turns and grows from.
type signPart struct {
	path string
	x, y float64
	move signMove
}

// signMove is what a part does. Without steps it stays where it is. Lengths are units of the grid.
type signMove struct {
	steps             []signStep
	time, ease, after string
}

type signStep struct{ at, look string }

// The times and curves are the ones the glyphs of Widgets move with.
const (
	signQuick  = "var(--fw-duration-glyph-quick)"
	signBrisk  = "var(--fw-duration-glyph-brisk)"
	signSteady = "var(--fw-duration-glyph-steady)"

	signNow   = "0s"
	afterStep = "var(--fw-delay-glyph-step)"
	afterBeat = "var(--fw-delay-glyph-beat)"
	afterLate = "var(--fw-delay-glyph-late)"

	signSettles = "var(--fw-ease-out)"
	signSwings  = "var(--fw-ease-in-out)"
	signSprings = "var(--fw-ease-spring)"
)

// drawn is a line that draws itself.
func drawn(after string) signMove {
	return signMove{[]signStep{{"from", "stroke-dashoffset: 1"}}, signBrisk, signSwings, after}
}

// popped is a part that grows out of its point.
func popped(after string) signMove {
	return signMove{[]signStep{{"from", "transform: scale(0)"}}, signBrisk, signSprings, after}
}

// away is a part that goes somewhere and comes back.
func away(where, time, after string) signMove {
	return signMove{[]signStep{{"40%", "transform: " + where}}, time, signSwings, after}
}

// swung is a part that swings out: first by the given angle, then less each time.
func swung(degrees float64) signMove {
	turn := func(share float64) string { return fmt.Sprintf("transform: rotate(%gdeg)", degrees*share) }
	return signMove{[]signStep{{"25%", turn(1)}, {"50%", turn(-0.6)}, {"75%", turn(0.3)}}, signSteady, signSwings, signNow}
}

// The lines of a register with their amounts, which the bottom bar has as well.
const registerLines, registerSums = "M4 6.5h9M4 12h9M4 17.5h9", "M17 6.5h3M17 12h3M17 17.5h3"

// The two arrows of money that goes from one place to another.
const goesOut, comesIn = "M4 7h13M14 4l3 3-3 3", "M20 17H7M10 14l-3 3 3 3"

// The two pieces of the round budget.
const mostOfIt, slice = "M11 4.5a8 8 0 1 0 8.5 8.5H11z", "M14.5 3.5a7.5 7.5 0 0 1 6 6h-6z"

// The pictures of the pages.
var (
	// The lines of the register are written, then their amounts.
	picTransactions = &picture{"transactions", []signPart{{path: registerLines, move: drawn(signNow)}, {path: registerSums, move: drawn(afterBeat)}}}
	// The wallet opens, and its clasp closes again.
	picAccounts = &picture{"accounts", []signPart{
		{path: "M18 9V5H6a2 2 0 0 0 0 4", x: 4, y: 9, move: away("translateY(-1.5px) rotate(-8deg)", signBrisk, signNow)},
		{path: "M6 9h14v11H6a2 2 0 0 1-2-2V7"}, {path: "M16 14.5v.1", x: 16, y: 14.5, move: popped(afterBeat)},
	}}
	// One task after the other is ticked off.
	picTodo = &picture{"todo", []signPart{{path: "M4 7l1.5 1.5L8.5 5", move: drawn(signNow)}, {path: "M4 16.5 5.5 18l3-3.5", move: drawn(afterBeat)}, {path: "M12 7h8M12 17h8"}}}
	// The second person steps out from behind the first.
	picHousehold = &picture{"household", []signPart{
		{path: "M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7M2.5 20a6.5 6.5 0 0 1 13 0"},
		{path: "M16 4.4a3.5 3.5 0 0 1 0 6.2M18.2 14.4a6.5 6.5 0 0 1 3.3 5.6", move: signMove{[]signStep{{"from", "transform: translateX(-5px); opacity: 0"}}, signBrisk, signSprings, signNow}},
	}}
	// A slice is taken out and put back.
	picBudgets = &picture{"budgets", []signPart{{path: mostOfIt}, {path: slice, move: away("translate(2px, -2px)", signBrisk, signNow)}}}
	// The rings close in on the middle.
	picGoals = &picture{"goals", []signPart{
		{path: "M12 3.5a8.5 8.5 0 1 0 0 17 8.5 8.5 0 0 0 0-17", x: 12, y: 12, move: signMove{[]signStep{{"from", "transform: scale(1.25); opacity: 0"}}, signBrisk, signSettles, signNow}},
		{path: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8", x: 12, y: 12, move: signMove{[]signStep{{"from", "transform: scale(1.6); opacity: 0"}}, signBrisk, signSettles, afterStep}},
		{path: "M12 12v.1", x: 12, y: 12, move: popped(afterBeat)},
	}}
	// The money runs down and arrives in three places.
	picAllocate = &picture{"allocate", []signPart{
		{path: "M12 3v16", move: drawn(signNow)}, {path: "M12 8c0 4-7 3-7 9", move: drawn(afterStep)}, {path: "M12 8c0 4 7 3 7 9", move: drawn(afterStep)},
		{path: "M2.8 15 5 17.5 7.2 15M9.8 17.5 12 20l2.2-2.5M16.8 15l2.2 2.5 2.2-2.5", move: signMove{[]signStep{{"from", "transform: translateY(-4px); opacity: 0"}}, signBrisk, signSprings, afterBeat}},
	}}
	// The card is pulled through a reader.
	picDebt = &picture{"debt", []signPart{{path: "M3.5 6h17v12.5h-17zM3.5 10.5h17M7 15h3.5", x: 12, y: 12, move: signMove{[]signStep{{"25%", "transform: translateX(-3px) rotate(-8deg)"}, {"60%", "transform: translateX(3px) rotate(-8deg)"}}, signSteady, signSwings, signNow}}}}
	// The line climbs, and its point arrives.
	picPlanning = &picture{"planning", []signPart{{path: "M3.5 18.5 9 12l4 3 7-9", move: drawn(signNow)}, {path: "M15 6h5v5", move: signMove{[]signStep{{"from", "transform: translate(-4px, 4px); opacity: 0"}}, signQuick, signSprings, afterLate}}}}
	// The flag waves.
	picEvents = &picture{"events", []signPart{{path: "M6 21V4"}, {path: "M6 5h12.5l-3 4 3 4H6", x: 6, y: 9, move: signMove{[]signStep{{"25%", "transform: skewY(-10deg) scaleX(0.9)"}, {"55%", "transform: skewY(8deg)"}, {"80%", "transform: skewY(-3deg)"}}, signSteady, signSwings, signNow}}}}

	// The coins jump up and land on each other.
	picNetWorth = &picture{"networth", []signPart{
		{path: "M4 7c0-1.7 3.6-3 8-3s8 1.3 8 3-3.6 3-8 3-8-1.3-8-3", move: away("translateY(-3px)", signBrisk, signNow)},
		{path: "M4 7v5c0 1.7 3.6 3 8 3s8-1.3 8-3V7", move: away("translateY(-1.5px)", signBrisk, signNow)}, {path: "M4 12v5c0 1.7 3.6 3 8 3s8-1.3 8-3v-5"},
	}}
	// The leaves grow out of the stem.
	picInvestments = &picture{"investments", []signPart{
		{path: "M12 20.5V12", move: drawn(signNow)}, {path: "M12 15c0-3.5-3-5.5-8-5.5 0 3.5 3 5.5 8 5.5", x: 12, y: 15, move: popped(afterStep)}, {path: "M12 12c0-4 3-6.5 8-6.5 0 4.5-3 6.5-8 6.5", x: 12, y: 12, move: popped(afterBeat)},
	}}
	// The heart beats twice.
	picHealth = &picture{"health", []signPart{{path: "M12 20S4 15 4 9.2A4.2 4.2 0 0 1 12 7a4.2 4.2 0 0 1 8 2.2C20 15 12 20 12 20z", x: 12, y: 13, move: signMove{[]signStep{{"20%", "transform: scale(1.15)"}, {"40%", "transform: scale(0.95)"}, {"60%", "transform: scale(1.12)"}}, signSteady, signSwings, signNow}}}}
	// The arrow goes up the stairs.
	picPlan = &picture{"plan", []signPart{{path: "M3.5 19.5H9V15h5v-5h5V4.5"}, {path: "M16 7.5l3-3 3 3", move: signMove{[]signStep{
		{"from", "transform: translate(-12px, 9px); opacity: 0"}, {"30%", "transform: translate(-7px, 4.5px); opacity: 1"}, {"60%", "transform: translate(-5px, 1px)"},
	}, signSteady, signSwings, signNow}}}}

	// The tiles take their places one after the other.
	picOwn = &picture{"own", []signPart{
		{path: "M4 4h7v9H4z", x: 7.5, y: 8.5, move: popped(signNow)}, {path: "M13.5 4H20v5h-6.5z", x: 16.8, y: 6.5, move: popped(afterStep)},
		{path: "M13.5 11.5H20V20h-6.5z", x: 16.8, y: 15.8, move: popped(afterBeat)}, {path: "M4 15.5h7V20H4z", x: 7.5, y: 17.8, move: popped(afterLate)},
	}}

	// The label swings on its hole.
	picCategories = &picture{"categories", []signPart{{path: "M4 4h7l9 9-7 7-9-9zM8 8v.1", x: 8, y: 8, move: swung(16)}}}
	// The slash draws itself across the eye.
	picHidden = &picture{"hidden", []signPart{
		{path: "M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12zM15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0"},
		{path: "M4 4l16 16", move: drawn(signNow)},
	}}
	// Both sliders are moved.
	picSettings = &picture{"settings", []signPart{
		{path: "M4 7h9M17 7h3M4 17h3M11 17h9"}, {path: "M15 5a2 2 0 1 0 0 4 2 2 0 0 0 0-4", move: away("translateX(-5px)", signSteady, signNow)}, {path: "M9 15a2 2 0 1 0 0 4 2 2 0 0 0 0-4", move: away("translateX(5px)", signSteady, signNow)},
	}}
	// The question mark tilts its head, and its dot hops.
	picHelp = &picture{"help", []signPart{
		{path: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18"}, {path: "M9.5 9.5a2.5 2.5 0 1 1 3.6 2.3c-.8.4-1.1.9-1.1 1.7", x: 12, y: 13.5, move: swung(18)}, {path: "M12 16.8v.1", move: away("translateY(-2px)", signBrisk, afterStep)},
	}}
	// The lights of the server blink.
	picAdmin = &picture{"admin", []signPart{
		{path: "M4 4.5h16V11H4zM4 13h16v6.5H4z"}, {path: "M7.5 7.7v.1", x: 7.5, y: 7.7, move: popped(signNow)}, {path: "M7.5 16.2v.1", x: 7.5, y: 16.2, move: popped(afterBeat)},
	}}
)

// The pictures of the areas. Every day has the sun of Widgets.
var (
	// The needle looks for its direction.
	picCompass = &picture{"compass", []signPart{{path: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18"}, {path: "m15.8 8.2-2.2 5.4-5.4 2.2 2.2-5.4z", x: 12, y: 12, move: swung(70)}}}
	// The wire of the lamp lights up.
	picLamp = &picture{"lamp", []signPart{
		{path: "M9.5 17.5h5M10.5 20.5h3"}, {path: "M9.5 17.5c0-1.8-.7-2.7-1.6-3.6a6 6 0 1 1 8.2 0c-.9.9-1.6 1.8-1.6 3.6", x: 12, y: 17.5, move: away("scale(1.08)", signBrisk, afterLate)}, {path: "M10 10.5l2 2 2-2M12 12.5v5", move: drawn(signNow)},
	}}
	// The star turns on to its next point.
	picStar = &picture{"star", []signPart{{path: "m12 3.5 2.6 5.4 5.9.8-4.3 4.1 1 5.9-5.2-2.8-5.2 2.8 1-5.9-4.3-4.1 5.9-.8z", x: 12, y: 12.3, move: signMove{[]signStep{{"from", "transform: rotate(-72deg)"}}, signSteady, signSprings, signNow}}}}
	// The upper drawer of the cabinet comes out.
	picCabinet = &picture{"cabinet", []signPart{{path: "M5 3.5h14v17H5zM5 12h14M10 16.3h4"}, {path: "M10 7.8h4", x: 12, y: 7.8, move: away("translateY(2px) scale(1.3)", signBrisk, signNow)}}}
	// The box of tools opens.
	picToolbox = &picture{"toolbox", []signPart{{path: "M4 13V9h16v4M9 9V6h6v3", x: 4, y: 13, move: away("rotate(-16deg)", signSteady, signNow)}, {path: "M4 13h16v6.5H4zM12 12v2.5"}}}
)

// The column beside the page becomes narrow or wide.
var picColumn = &picture{"column", []signPart{{path: "M4 5h16v14H4z"}, {path: "M9.5 5v14", move: away("translateX(4px)", signBrisk, signNow)}}}

func (p *picture) draw(how glyph.Anim, when glyph.Trigger) h.Node {
	items := make([]h.Item, 0, 9+len(p.parts))
	items = append(items, iconStyle.Sheet(), h.Data("glyph", "page"), h.Data("sign", p.name), h.Data("inline", ""), h.Data("anim", string(how)), h.Data("trigger", string(when)),
		h.Attr("viewBox", "0 0 24 24"), h.Aria("hidden", "true"), h.Attr("focusable", "false"))
	for i, part := range p.parts {
		items = append(items, h.Path(h.Attr("d", part.path), h.Attr("pathLength", "1"), h.Data("p", strconv.Itoa(i))))
	}
	return h.Svg(items...)
}

// rules let the parts move. Somebody who asked for less movement sees none.
func (p *picture) rules() []css.GlobalRule {
	const host = `:is(a, button, [data-glyph-host]):is(:hover, :focus-visible) `
	var out []css.GlobalRule
	for i, part := range p.parts {
		if len(part.move.steps) == 0 {
			continue
		}
		name := fmt.Sprintf("sign-%s-%d", p.name, i)
		stops := make([]css.KeyframeStop, len(part.move.steps))
		for n, s := range part.move.steps {
			stops[n] = css.KeyframeStop{Offset: s.at, Rules: []css.Rule{css.Decls(s.look)}}
		}
		decls := fmt.Sprintf("transform-origin: %gpx %gpx; animation: %s %s %s %s both", part.x, part.y, name, part.move.time, part.move.ease, part.move.after)
		if part.move.steps[0].look == "stroke-dashoffset: 1" {
			decls += "; stroke-dasharray: 1"
		}
		out = append(out, css.Keyframes(name, stops...), css.GlobalMedia(css.LayerWhen, "(prefers-reduced-motion: no-preference)",
			fmt.Sprintf(`%ssvg[data-sign="%s"][data-anim="special"] [data-p="%d"]`, host, p.name, i), css.Decls(decls)))
	}
	return out
}

// AskSign is the balloon for a question to the assistant that can be pressed.
func AskSign(ctx context.Context) h.Node {
	return sign{glyph: glyph.Chat}.draw(ctx, glyph.AnimSpecial, glyph.OnHover)
}

// BellSign is the bell for the alerts. It swings while somebody points at its button.
func BellSign(ctx context.Context) h.Node {
	return glyph.Glyph(ctx, glyph.Opts{Symbol: glyph.Bell, Decorative: true, Inline: true, Anim: glyph.AnimSpecial, Trigger: glyph.OnHover})
}

// SearchSign is the lens for the search over everything. It moves while somebody points at its button.
func SearchSign(ctx context.Context) h.Node { return lens(ctx) }

// signRules are the movements of every sign the app draws.
func signRules() []css.GlobalRule {
	symbols, out := []*glyph.Symbol{glyph.Search, glyph.Bell}, picColumn.rules()
	seen := map[*picture]bool{}
	add := func(s sign) {
		switch {
		case s.glyph != nil:
			if !slices.Contains(symbols, s.glyph) {
				symbols = append(symbols, s.glyph)
			}
		case !seen[s.picture]:
			seen[s.picture] = true
			out = append(out, s.picture.rules()...)
		}
	}
	for _, path := range slices.Sorted(maps.Keys(signs)) {
		add(signs[path])
	}
	for _, act := range slices.Concat(actSigns, choiceSigns) {
		add(act.sign)
	}
	for _, area := range slices.Sorted(maps.Keys(areaSigns)) {
		add(areaSigns[area])
	}
	for _, s := range []sign{heartSign, groupsSign, linkSign, {glyph: glyph.Eye}} {
		add(s)
	}
	return append(glyph.Globals(symbols...), out...)
}
