// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

// Area is a part of the menu. Each has an ink of its own, so that a colour says where one is. It is only
// for what nobody presses and what judges nothing: the sign of a page, the lines under its head and
// bars without a tone. The words beside it always say the same.
type Area string

// The areas, by the ids of the groups in the menu.
const (
	AreaDaily      Area = "daily"
	AreaPlan       Area = "plan"
	AreaUnderstand Area = "understand"
	AreaOwn        Area = "own"
	AreaSetup      Area = "setup"
)

// areaInks are inks of the charts. Left out are green and amber, which judge, and violet, which is for
// what one can press.
var areaInks = []struct {
	area Area
	ink  string
}{
	{AreaDaily, "--fw-chart-6"},
	{AreaPlan, "--fw-chart-5"},
	{AreaUnderstand, "--fw-chart-4"},
	{AreaOwn, "--fw-chart-7"},
	{AreaSetup, "--fw-chart-8"},
}

// areaInk is the ink of the area something stands in. Outside of all areas it is grey.
const areaInk = "var(--c-area, var(--fw-border-strong))"

// areaRules give every area its ink.
func areaRules() []css.GlobalRule {
	out := make([]css.GlobalRule, len(areaInks))
	for i, a := range areaInks {
		out[i] = css.Global(css.LayerBase, `[data-area="`+string(a.area)+`"]`, css.Decls("--c-area: var("+a.ink+")"))
	}
	return out
}

// sign is the picture of a page: a glyph of Widgets, or a path where Widgets has none.
type sign struct {
	area  Area
	glyph *glyph.Symbol
	path  Icon
}

var signs = map[string]sign{
	"/":             {area: AreaDaily, glyph: glyph.Home},
	"/transactions": {area: AreaDaily, path: IconTransactions},
	"/accounts":     {area: AreaDaily, path: "M18 9V5H6a2 2 0 0 0 0 4h14v11H6a2 2 0 0 1-2-2V7M16 14.5v.1"},
	"/recurring":    {area: AreaDaily, glyph: glyph.Calendar},
	"/todo":         {area: AreaDaily, path: "M4 7l1.5 1.5L8.5 5M4 16.5 5.5 18l3-3.5M12 7h8M12 17h8"},
	"/household":    {area: AreaDaily, path: "M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7M2.5 20a6.5 6.5 0 0 1 13 0M16 4.4a3.5 3.5 0 0 1 0 6.2M18.2 14.4a6.5 6.5 0 0 1 3.3 5.6"},

	"/budgets":  {area: AreaPlan, path: IconBudgets},
	"/goals":    {area: AreaPlan, path: "M12 3.5a8.5 8.5 0 1 0 0 17 8.5 8.5 0 0 0 0-17M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8M12 12v.1"},
	"/allocate": {area: AreaPlan, path: "M12 3v16M12 8c0 4-7 3-7 9M12 8c0 4 7 3 7 9M2.8 15 5 17.5 7.2 15M9.8 17.5 12 20l2.2-2.5M16.8 15l2.2 2.5 2.2-2.5"},
	"/debt":     {area: AreaPlan, path: "M3.5 6h17v12.5h-17zM3.5 10.5h17M7 15h3.5"},
	"/planning": {area: AreaPlan, path: "M3.5 18.5 9 12l4 3 7-9M15 6h5v5"},
	"/events":   {area: AreaPlan, path: "M6 21V4M6 5h12.5l-3 4 3 4H6"},

	"/reports":     {area: AreaUnderstand, glyph: glyph.Chart},
	"/networth":    {area: AreaUnderstand, path: "M4 7c0-1.7 3.6-3 8-3s8 1.3 8 3-3.6 3-8 3-8-1.3-8-3v5c0 1.7 3.6 3 8 3s8-1.3 8-3V7M4 12v5c0 1.7 3.6 3 8 3s8-1.3 8-3v-5"},
	"/investments": {area: AreaUnderstand, path: "M12 20.5V12c0-4 3-6.5 8-6.5 0 4.5-3 6.5-8 6.5M12 15c0-3.5-3-5.5-8-5.5 0 3.5 3 5.5 8 5.5"},
	"/health":      {area: AreaUnderstand, path: "M12 20S4 15 4 9.2A4.2 4.2 0 0 1 12 7a4.2 4.2 0 0 1 8 2.2C20 15 12 20 12 20z"},
	"/plan":        {area: AreaUnderstand, path: "M3.5 19.5H9V15h5v-5h5V4.5M16 7.5l3-3 3 3"},
	"/assistant":   {area: AreaUnderstand, glyph: glyph.Chat},

	"/p": {area: AreaOwn, path: "M4 4h7v9H4zM13.5 4H20v5h-6.5zM13.5 11.5H20V20h-6.5zM4 15.5h7V20H4z"},

	"/categories":    {area: AreaSetup, path: "M4 4h7l9 9-7 7-9-9zM8 8v.1"},
	"/rules":         {area: AreaSetup, glyph: glyph.Branch},
	"/documents":     {area: AreaSetup, glyph: glyph.Download},
	"/artifacts":     {area: AreaSetup, glyph: glyph.Folder},
	"/studio":        {area: AreaSetup, glyph: glyph.Edit},
	"/activity":      {area: AreaSetup, glyph: glyph.Clock},
	"/settings":      {area: AreaSetup, path: "M4 7h9M17 7h3M4 17h3M11 17h9M15 5a2 2 0 1 0 0 4 2 2 0 0 0 0-4M9 15a2 2 0 1 0 0 4 2 2 0 0 0 0-4"},
	"/help":          {area: AreaSetup, path: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18M9.5 9.5a2.5 2.5 0 1 1 3.6 2.3c-.8.4-1.1.9-1.1 1.7M12 16.8v.1"},
	"/about":         {area: AreaSetup, glyph: glyph.Info},
	"/plans":         {area: AreaSetup, glyph: glyph.Package},
	"/admin":         {area: AreaSetup, path: "M4 4.5h16V11H4zM4 13h16v6.5H4zM7.5 7.7v.1M7.5 16.2v.1"},
	"/setup":         {area: AreaSetup, glyph: glyph.CheckCircle},
	"/duplicates":    {area: AreaDaily, glyph: glyph.Copy},
	"/notifications": {area: AreaDaily, glyph: glyph.Bell},
}

// signOf finds the sign of an address by its first part.
func signOf(path string) (sign, bool) {
	first, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	s, ok := signs["/"+first]
	return s, ok
}

// AreaOf says which area an address belongs to, or nothing.
func AreaOf(path string) Area {
	s, _ := signOf(path)
	return s.area
}

var signStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: inline-flex; flex: none; color: " + areaInk))
}}

// Sign draws the sign of the page with this address in the ink of its area. Somebody who points at the
// link or button around it sees it being drawn.
func Sign(path string) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node { return drawSign(ctx, path, glyph.OnHover) }
}

func drawSign(ctx context.Context, path string, when glyph.Trigger) h.Node {
	s, ok := signOf(path)
	if !ok {
		return h.Fragment()
	}
	how := glyph.AnimDraw
	if when == glyph.OnLoad && !visitOf(ctx).first("sign") {
		how = glyph.NoAnim
	}
	return h.Span(signStyle.Sheet(), h.Data("area", string(s.area)), h.Aria("hidden", "true"), s.draw(ctx, how, when))
}

func (s sign) draw(ctx context.Context, how glyph.Anim, when glyph.Trigger) h.Node {
	if s.glyph != nil {
		return glyph.Glyph(ctx, glyph.Opts{Symbol: s.glyph, Decorative: true, Inline: true, Anim: how, Trigger: when})
	}
	// Widgets has no glyph for these and takes none from outside. This one moves like the others.
	return h.Svg(iconStyle.Sheet(), h.Data("glyph", "page"), h.Data("inline", ""), h.Data("anim", string(how)), h.Data("trigger", string(when)),
		h.Attr("viewBox", "0 0 24 24"), h.Aria("hidden", "true"), h.Attr("focusable", "false"),
		h.Path(h.Attr("d", string(s.path)), h.Attr("pathLength", "1")))
}
