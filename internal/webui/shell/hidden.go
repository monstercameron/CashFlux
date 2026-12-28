// SPDX-License-Identifier: MIT

package shell

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var hiddenStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-sm) var(--fw-space-md); margin-block-end: var(--fw-space-lg); padding: var(--fw-space-sm) var(--fw-space-md); border-radius: var(--fw-radius-md); background: var(--fw-surface-alt)"))
}}

var hiddenTextStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("margin: 0; max-inline-size: var(--fw-size-measure)"))
}}

// hides reports whether the household left a page out of the menu.
func (c chosen) hides(id string) bool {
	return slices.Contains(c.Pages, settings.MenuPage{ID: id, Hidden: true})
}

// shown leaves out the entries of hidden pages.
func (c chosen) shown(groups []design.MenuGroup) []design.MenuGroup {
	for i := range groups {
		groups[i].Items = slices.DeleteFunc(groups[i].Items, func(item design.MenuItem) bool { return c.hides(item.ID) })
	}
	return groups
}

// pageAt returns the id of the page of the menu that an address belongs to, or nothing.
func pageAt(path string) string {
	for _, group := range groups {
		for _, d := range group.Entries {
			if path == d.Address || d.Address != "/" && strings.HasPrefix(path, d.Address+"/") {
				return d.ID
			}
		}
	}
	return ""
}

// hiddenNote says above a page that the menu does not have it, and puts it back. The address keeps
// working, so that a saved link still leads somewhere.
func hiddenNote(ctx context.Context, look *design.Data[chosen], area settings.API) h.Node {
	rc, command, language := router.From(ctx), design.NewCommand(ctx), design.Tongue(ctx)
	here := func(t *rx.Track) string {
		lang := language(t)
		c, _ := look.Get(t)
		if id := pageAt(rc.Location(t).Path); c.hides(id) {
			return lang + "\x00" + id
		}
		return ""
	}
	return h.Key(here, func(ctx context.Context, keyed string) h.Node {
		if keyed == "" {
			return h.Fragment()
		}
		_, id, _ := strings.Cut(keyed, "\x00")
		name := kit.Msg("web.nav." + id).Resolve(ctx)
		text := "web.hidden.text"
		c, _ := look.Get(rx.Untracked())
		if !c.CanEdit {
			text = "web.hidden.ask"
		}
		return h.Aside(hiddenStyle.Sheet(), kit.Msg("web.hidden").Attr(ctx, "aria-label"),
			h.P(hiddenTextStyle.Sheet(), kit.Msg(text, i18n.Str("page", name)).Node(ctx)),
			h.If(rx.Const(c.CanEdit), func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "show-page", Size: kit.SizeSm}, Variant: kit.Secondary, Label: kit.Msg("web.hidden.show"), Busy: command.IsBusy,
					OnClick: func() {
						command.Run(design.RunOpts{
							Do:   func(ctx context.Context) (kernel.Receipt, error) { return area.SetPageHidden(ctx, id, false) },
							Done: kit.Msg("web.hidden.done", i18n.Str("page", name)),
						})
					},
				})
			}),
		)
	})
}
