// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// savedKey is the word with which another page leads to a saved view by its id. That page cannot know
// the words of the view, so they take its place in the address as soon as the view is there.
const savedKey = "saved"

// savedView returns the saved view as the address would ask for it, and its words. One that no longer
// exists has none, and is the page as it opens. members are those the other page is about: a view for
// everyone is then about them, as the total that led here was.
func (p *ledger) savedView(ctx context.Context, id string, members []string) (transactions.View, map[string]string, error) {
	page, err := p.area.Page(ctx, transactions.View{})
	for _, kept := range page.Views {
		if kept.ID == id {
			if len(kept.View.MemberIDs) == 0 {
				kept.View.MemberIDs = members
			}
			said := words(kept.View)
			view := lookOf(said, false).view()
			view.Min, view.Max = kept.View.Min, kept.View.Max
			return view, said, err
		}
	}
	return transactions.View{}, without(lookKeys...), err
}

// lookOf is what the address asks for once it has these words.
func lookOf(words map[string]string, wide bool) look {
	asked := url.Values{}
	for key, value := range words {
		if value != "" {
			asked.Set(key, value)
		}
	}
	return look{words: asked.Encode(), wide: wide}
}

// spellOut puts the words of a saved view into the address in place of its id. It waits until the view
// is on screen, so that nothing else appears before.
func (p *ledger) spellOut(ctx context.Context) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		s, _ := p.data.Get(t)
		if s.saved == nil {
			return
		}
		rx.AfterCommit(ctx, func() {
			if p.look(rx.Untracked()).values().Get(savedKey) != "" {
				p.show(s.saved)
			}
		})
	})
}
