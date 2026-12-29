// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// savedKey is the word with which another page leads to a saved view by its id. That page cannot know
// the words of the view, so they take its place in the address as soon as the view is there.
const savedKey = "saved"

// savedView returns the saved view as the address would ask for it, and its words. One that no longer
// exists has none, and is the page as it opens. members are those the other page is about; the kernel's
// SavedAnswers applies them when the view names no members of its own.
func (p *ledger) savedView(ctx context.Context, id string, members []string) (transactions.View, map[string]string, error) {
	memberID := ""
	if len(members) == 1 && members[0] != transactions.None {
		memberID = members[0]
	}
	memberGone := false
	answers, err := p.area.SavedAnswers(ctx, []string{id}, memberID)
	if memberID != "" && errors.Is(err, kernel.ErrNotFound) { // the member left the household; the view is still there
		memberGone = true
		answers, err = p.area.SavedAnswers(ctx, []string{id}, "")
	}
	if err != nil {
		return transactions.View{}, without(lookKeys...), err
	}
	kept, ok := answers[id]
	if !ok {
		return transactions.View{}, without(lookKeys...), nil
	}
	said := words(kept.View)
	view := lookOf(said, false).view()
	view.Min, view.Max = kept.View.Min, kept.View.Max
	if memberGone {
		p.memberGoneQuery.Store(lookOf(said, false).values().Encode())
		p.memberGone.Set(true)
	}
	return view, said, nil
}

// lookOf is what the address asks for once it has these words.
func lookOf(words map[string]string, wide bool) look {
	asked := url.Values{}
	for key, value := range words {
		if value != "" {
			asked.Set(key, value)
		}
	}
	return newLook(asked, wide)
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

// dropStrayThisMonth removes months=this when neither bill, event, import nor Review is set, because
// the page already defaults to this month there.
func (p *ledger) dropStrayThisMonth(ctx context.Context) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		words := p.look(t).values()
		if words.Get(monthsKey) != thisMonth || words.Get(savedKey) != "" || defaultsToAll(words) {
			return
		}
		rx.AfterCommit(ctx, func() {
			now := p.look(rx.Untracked()).values()
			if now.Get(monthsKey) == thisMonth && now.Get(savedKey) == "" && !defaultsToAll(now) {
				p.show(without(monthsKey))
			}
		})
	})
}

// keepThisMonthOnStep writes months=this when stepping the period arrows from the adjacent month or
// year into the current one while bill, event, import or Review is active. design.Period clears
// month/year for the current period, which would otherwise fall back to all dates.
func (p *ledger) keepThisMonthOnStep(ctx context.Context) {
	var prev url.Values
	var prevOpen string
	rx.WatchSync(ctx, func(t *rx.Track) {
		cur := p.look(t).values()
		open := p.rc.Query(t, design.OpenKey)
		today := p.today(t)
		should := prevOpen == "" && open == "" && steppedToCurrent(prev, cur, today)
		prev, prevOpen = cur, open
		if !should {
			return
		}
		rx.AfterCommit(ctx, func() {
			now := p.look(rx.Untracked()).values()
			if defaultsToAll(now) && now.Get(monthsKey) == "" && !hasExplicitDate(now) && now.Get(savedKey) == "" {
				p.show(map[string]string{monthsKey: thisMonth})
			}
		})
	})
}

// steppedToCurrent reports whether cur cleared only an adjacent month or year while bill, event,
// import or Review is active and no other time word remains.
func steppedToCurrent(prev, cur url.Values, today time.Time) bool {
	if today.IsZero() || len(prev) == 0 || !defaultsToAll(cur) || cur.Get(savedKey) != "" {
		return false
	}
	if cur.Get(monthsKey) != "" || hasExplicitDate(cur) {
		return false
	}
	if prev.Get(monthsKey) != "" && prev.Get(monthsKey) != thisMonth {
		return false
	}
	changed := ""
	for _, key := range []string{monthKey, yearKey} {
		if prev.Get(key) != "" && cur.Get(key) == "" {
			if changed != "" {
				return false
			}
			changed = key
		}
	}
	if changed == "" {
		return false
	}
	prevCopy, curCopy := maps.Clone(prev), maps.Clone(cur)
	delete(prevCopy, changed)
	delete(curCopy, changed)
	if prevCopy.Encode() != curCopy.Encode() {
		return false
	}
	if changed == monthKey {
		m, err := time.Parse(monthLayout, prev.Get(monthKey))
		if err != nil {
			return false
		}
		now := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		return m.Equal(now.AddDate(0, -1, 0)) || m.Equal(now.AddDate(0, 1, 0))
	}
	y, err := time.Parse("2006", prev.Get(yearKey))
	return err == nil && (y.Year() == today.Year()-1 || y.Year() == today.Year()+1)
}
