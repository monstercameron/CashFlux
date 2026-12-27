// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// heldShape is the shape of a part with a menu. What has a new shape is drawn anew, and that would
// close an open menu under the finger. So the shape stands still until the menu is closed.
type heldShape struct {
	now   rx.Getter[string]
	open  *rx.Signal[bool]
	drawn guarded[string]
}

func holdShape(now rx.Getter[string]) *heldShape { return &heldShape{now: now, open: rx.New(false)} }

func (s *heldShape) get(t *rx.Track) string {
	now := s.now(t)
	if s.open.Get(t) {
		return s.drawn.get()
	}
	s.drawn.set(now)
	return now
}

// liveEntries returns the entries there are now, with texts and commands that follow the newest
// ones: widgets.Menu keeps the entries it was drawn with. An entry that is gone while the menu is
// open stays what it was, so that no press does something else than its text says.
func liveEntries(ctx context.Context, entries rx.Getter[[]widgets.MenuEntry]) []widgets.MenuEntry {
	drawn := entries(rx.Untracked())
	out := slices.Clone(drawn)
	for i, first := range out {
		now := func(t *rx.Track) widgets.MenuEntry { return sameEntry(entries(t), drawn, i) }
		out[i].Label = kit.Fn(func(t *rx.Track) string { return now(t).Label.Getter(ctx)(t) })
		out[i].OnSelect = func() {
			if choose := now(rx.Untracked()).OnSelect; choose != nil {
				choose()
			}
		}
		if first.Checked != nil {
			out[i].Checked = func(t *rx.Track) bool { checked := now(t).Checked; return checked != nil && checked(t) }
		}
		if first.Disabled != nil {
			out[i].Disabled = func(t *rx.Track) bool { disabled := now(t).Disabled; return disabled != nil && disabled(t) }
		}
		if len(first.Children) > 0 {
			out[i].Children = liveEntries(ctx, func(t *rx.Track) []widgets.MenuEntry { return now(t).Children })
		}
	}
	return out
}

// sameEntry finds entry i of drawn among the newest ones by its ID. Headings need none, so those
// with the same ID are told apart by their order. Without a match it is the drawn one.
func sameEntry(newest, drawn []widgets.MenuEntry, i int) widgets.MenuEntry {
	same := func(e widgets.MenuEntry) bool { return e.ID == drawn[i].ID }
	nth := 0
	for _, e := range drawn[:i] {
		if same(e) {
			nth++
		}
	}
	for _, e := range newest {
		if !same(e) {
			continue
		}
		if nth == 0 {
			return e
		}
		nth--
	}
	return drawn[i]
}

func entriesShape(entries []widgets.MenuEntry) string { return string(appendEntries(nil, entries)) }

func appendEntries(to []byte, entries []widgets.MenuEntry) []byte {
	for _, e := range entries {
		to = strconv.AppendQuote(append(to, ' '), e.ID)
		to = strconv.AppendQuote(to, string(e.Tone))
		for _, on := range [...]bool{e.Heading, e.Separator, e.Radio, e.Checked != nil, e.Disabled != nil} {
			to = appendBit(to, on)
		}
		to = append(appendEntries(append(to, '('), e.Children), ')')
	}
	return to
}
