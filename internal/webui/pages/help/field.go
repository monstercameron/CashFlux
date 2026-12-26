// SPDX-License-Identifier: MIT

package help

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// searchKey is the word of the address that holds what is searched for.
const searchKey = "q"

// restBeforeSearch is how long typing pauses before the page searches.
const restBeforeSearch = 250 * time.Millisecond

// searchField writes what is typed into the address, a little later, and follows the address when it
// changes in another way. The key / leads to it.
func (g *guide) searchField(ctx context.Context) h.Node {
	typed, last := rx.New(""), ""
	search := func() {
		last = typed.Peek()
		g.search(last)
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		if asked := g.rc.Query(t, searchKey); asked != last {
			last = asked
			typed.Set(asked)
		}
	})
	rests := rx.Debounce(ctx, restBeforeSearch, search)
	return h.Div(
		design.SingleKeyShortcut(ctx, "/", func(h.Event) { g.field.Focus() }, h.SkipEditable()),
		kit.SearchField(ctx, kit.SearchFieldOpts{
			Common:      kit.Common{ID: "search", AriaLabel: kit.Msg("web.help.search"), Attrs: []h.Item{h.Ref(g.field)}},
			Placeholder: kit.Msg("web.help.search"), Value: typed, Clearable: true,
			OnInput: func(string) { rests() }, OnSearch: func(string) { search() },
		}),
	)
}

// search shows what fits line. Nothing ends the search.
func (g *guide) search(line string) {
	g.rc.SetQuery(searchKey, line, router.WithReplace(), router.WithScroll(false))
}
