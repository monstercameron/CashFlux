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
	AreaOrganize   Area = "organize"
	AreaSetup      Area = "setup"
)

// areaInks are inks of the charts. Left out are green and amber, which judge, and violet, which is for
// what one can press. The app itself is no part of the money and has the ink of quiet words.
var areaInks = []struct {
	area Area
	ink  string
}{
	{AreaDaily, "--fw-chart-6"},
	{AreaPlan, "--fw-chart-5"},
	{AreaUnderstand, "--fw-chart-4"},
	{AreaOwn, "--fw-chart-7"},
	{AreaOrganize, "--fw-chart-8"},
	{AreaSetup, "--fw-muted"},
}

// areaInk is the ink of the area something stands in. Outside of all areas it is grey.
const areaInk = "var(--c-area, var(--fw-border-strong))"

// titleLine is the double line in the ink of the area below the title of a page.
const titleLine = "var(--fw-size-bar-thin) double " + areaInk

// areaRules give every area its ink.
func areaRules() []css.GlobalRule {
	out := make([]css.GlobalRule, len(areaInks))
	for i, a := range areaInks {
		out[i] = css.Global(css.LayerBase, `[data-area="`+string(a.area)+`"]`, css.Decls("--c-area: var("+a.ink+")"))
	}
	return out
}

// sign is the picture of a page: a glyph of Widgets, or a drawing where Widgets has none.
type sign struct {
	area    Area
	glyph   *glyph.Symbol
	picture *picture
}

var signs = map[string]sign{
	"/":             {area: AreaDaily, glyph: glyph.Home},
	"/transactions": {area: AreaDaily, picture: picTransactions},
	"/accounts":     {area: AreaDaily, picture: picAccounts},
	"/recurring":    {area: AreaDaily, glyph: glyph.Calendar},
	"/todo":         {area: AreaDaily, picture: picTodo},
	"/household":    {area: AreaDaily, picture: picHousehold},

	"/budgets":  {area: AreaPlan, picture: picBudgets},
	"/goals":    {area: AreaPlan, picture: picGoals},
	"/allocate": {area: AreaPlan, picture: picAllocate},
	"/debt":     {area: AreaPlan, picture: picDebt},
	"/plan":     {area: AreaPlan, picture: picPlan},
	"/planning": {area: AreaPlan, picture: picPlanning},
	"/events":   {area: AreaPlan, picture: picEvents},

	"/reports":     {area: AreaUnderstand, glyph: glyph.Chart},
	"/networth":    {area: AreaUnderstand, picture: picNetWorth},
	"/investments": {area: AreaUnderstand, picture: picInvestments},
	"/health":      {area: AreaUnderstand, picture: picHealth},
	"/assistant":   {area: AreaUnderstand, glyph: glyph.Chat},

	"/p": {area: AreaOwn, picture: picOwn},

	"/categories":    {area: AreaOrganize, picture: picCategories},
	"/rules":         {area: AreaOrganize, glyph: glyph.Branch},
	"/documents":     {area: AreaOrganize, glyph: glyph.Upload},
	"/artifacts":     {area: AreaOrganize, glyph: glyph.Folder},
	"/studio":        {area: AreaSetup, glyph: glyph.Edit},
	"/activity":      {area: AreaOrganize, glyph: glyph.Clock},
	"/settings":      {area: AreaSetup, picture: picSettings},
	"/help":          {area: AreaSetup, picture: picHelp},
	"/about":         {area: AreaSetup, glyph: glyph.Info},
	"/plans":         {area: AreaSetup, glyph: glyph.Package},
	"/admin":         {area: AreaSetup, picture: picAdmin},
	"/setup":         {area: AreaSetup, glyph: glyph.CheckCircle},
	"/duplicates":    {area: AreaDaily, glyph: glyph.Copy},
	"/notifications": {area: AreaDaily, glyph: glyph.Bell},
}

// areaSigns stand for a whole area, for example when its part of the menu is closed.
var areaSigns = map[Area]sign{
	AreaDaily:      {area: AreaDaily, glyph: glyph.Sun},
	AreaPlan:       {area: AreaPlan, picture: picCompass},
	AreaUnderstand: {area: AreaUnderstand, picture: picLamp},
	AreaOwn:        {area: AreaOwn, picture: picStar},
	AreaOrganize:   {area: AreaOrganize, picture: picCabinet},
	AreaSetup:      {area: AreaSetup, picture: picToolbox},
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
// link or button around it sees it move in its own way.
func Sign(path string) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node { return drawSign(ctx, path, glyph.OnHover) }
}

// areaSign draws the sign of a whole area.
func areaSign(ctx context.Context, area Area) h.Node {
	s, ok := areaSigns[area]
	if !ok {
		return h.Fragment()
	}
	return h.Span(signStyle.Sheet(), h.Data("area", string(area)), h.Aria("hidden", "true"), s.draw(ctx, glyph.AnimSpecial, glyph.OnHover))
}

func drawSign(ctx context.Context, path string, when glyph.Trigger) h.Node {
	s, ok := signOf(path)
	if !ok {
		return h.Fragment()
	}
	how := glyph.AnimSpecial
	if when == glyph.OnLoad {
		how = glyph.AnimDraw
	}
	if when == glyph.OnLoad && !visitOf(ctx).first("sign") {
		how = glyph.NoAnim
	}
	return h.Span(signStyle.Sheet(), h.Data("area", string(s.area)), h.Aria("hidden", "true"), s.draw(ctx, how, when))
}

func (s sign) draw(ctx context.Context, how glyph.Anim, when glyph.Trigger) h.Node {
	if s.glyph != nil {
		return glyph.Glyph(ctx, glyph.Opts{Symbol: s.glyph, Decorative: true, Inline: true, Anim: how, Trigger: when})
	}
	return s.picture.draw(how, when)
}
