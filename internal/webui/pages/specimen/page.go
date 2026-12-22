// SPDX-License-Identifier: MIT

// Package specimen is a page for looking at the shared parts in every state, with invented data.
// People never see it: the app lists it only when webui.Options.Specimen asks for it.
//
// Each part has an address of its own, /specimen?view=<id>, so that tools/webpreview can take its
// picture. A file adds its parts to the list in parts.
package specimen

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// part is one view of the page.
type part struct {
	id    string
	title string
	show  func(ctx context.Context, rc *router.Context) h.Node
}

// parts are the views in the order of the index.
func parts() []part {
	return slices.Concat(
		pageParts(),
		pictureParts(),
		frameParts(),
		toolParts(),
		formParts(),
		rowParts(),
	)
}

// Page shows the part the address names, or links to all of them.
func Page(ctx context.Context, rc *router.Context) h.Node {
	return h.Key(func(t *rx.Track) int { return find(parts(), rc.Query(t, "view")) }, func(ctx context.Context, i int) h.Node {
		if i >= 0 {
			return parts()[i].show(ctx, rc)
		}
		return index(ctx, parts())
	})
}

// find returns where the part for a word of the address is, or -1. A part with topics uses the same
// word for them: ?view=topics-money.
func find(all []part, view string) int {
	is := func(id string) int { return slices.IndexFunc(all, func(p part) bool { return p.id == id }) }
	if i := is(view); i >= 0 {
		return i
	}
	before, _, _ := strings.Cut(view, "-")
	return is(before)
}

func index(ctx context.Context, all []part) h.Node {
	return design.Page(ctx, design.PageOpts{Title: kit.Msg("web.specimen.title"), Body: func(ctx context.Context) h.Node {
		var links []h.Item
		for _, p := range all {
			links = append(links, h.Li(kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(p.title), Href: "/specimen?view=" + p.id})))
		}
		return h.Ul(links...)
	}})
}

// Copy is the wording of the page itself. The invented records are not worth a translation.
var Copy = i18n.Catalog{Messages: map[string]string{
	"web.specimen.title":  "Specimens",
	"web.specimen.answer": "You can spend {amount} until {day}.",
	"web.specimen.figure": "{amount}",
}}
