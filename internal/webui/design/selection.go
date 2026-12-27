// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Selection is what a person has chosen in a list, to do one thing to all of it. It starts with its
// Button or with Space on a title, and SelectionBar says what can be done.
type Selection struct {
	ctx context.Context
	all rx.Getter[[]string]
	ids *rx.Signal[[]string]
	on  *rx.Signal[bool]
	// Says is what the chosen records come to, such as "$395.63 spent". It follows the count in the
	// SelectionBar. Nil, or empty while it is worked out, says nothing.
	Says rx.Getter[string]
	// anchor is the record a range starts at. extend says that Shift is held.
	anchor guarded[string]
	extend guarded[bool]
	// button is the one that says Select. back gives the focus to where selecting began, and
	// reports whether that is still there.
	button *h.ElRef
	back   guarded[func() bool]
	// list is the list that can be selected in, or nil for a table.
	list guarded[*h.ElRef]
}

// NewSelection returns a Selection that ends with the part of the page at ctx. all are the ids of
// the records that match, shown or not, in the order of the list. One that no longer matches leaves
// the selection.
func NewSelection(ctx context.Context, all rx.Getter[[]string]) *Selection {
	s := &Selection{ctx: ctx, all: all, ids: rx.NewEqual([]string(nil), slices.Equal[[]string]), on: rx.New(false), button: &h.ElRef{}}
	rx.WatchSync(ctx, func(t *rx.Track) {
		cur := s.ids.Get(t)
		if len(cur) == 0 {
			return
		}
		matching := setOf(all(t))
		s.ids.Set(slices.DeleteFunc(slices.Clone(cur), func(id string) bool { return !matching[id] }))
	})
	return s
}

// IDs are the chosen records.
func (s *Selection) IDs(t *rx.Track) []string { return s.ids.Get(t) }

// Signal is for DataTableOpts.Selected. A table always shows its boxes, and the first one that is
// ticked brings the bar.
func (s *Selection) Signal() *rx.Signal[[]string] { return s.ids }

// Button starts selecting, and ends it when pressed again. It is there while there are records.
func (s *Selection) Button(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return len(s.all(t)) > 0 }, func(ctx context.Context) h.Node {
		return Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: a11y.UseID(ctx, "select"), Attrs: []h.Item{h.Ref(s.button)}}, Label: kit.Msg("web.select"), Leading: signFor(ctx, kit.Msg("web.select")), Variant: kit.Outline, Pressed: s.active,
			OnClick: func() {
				if s.active(rx.Untracked()) {
					s.End()
				} else {
					s.Start()
				}
			},
		})
	})
}

// active reports that the list shows its boxes, or that a table has a ticked one.
func (s *Selection) active(t *rx.Track) bool { return s.on.Get(t) || len(s.ids.Get(t)) > 0 }

// Start shows the boxes, for a page that has "Select" in its menu instead of the Button.
func (s *Selection) Start() { s.start(nil) }

// start begins with nothing or with one record.
func (s *Selection) start(back func() bool, ids ...string) {
	s.back.set(back)
	s.anchor.set(at(ids, 0))
	rx.Batch(s.ctx, func() { s.ids.Set(ids); s.on.Set(true) })
}

// End stops selecting and gives the focus back to where it began. That was gone at once when it was
// an entry of a menu: then the first record of the list gets it.
func (s *Selection) End() {
	rx.Batch(s.ctx, func() { s.ids.Set(nil); s.on.Set(false) })
	rx.AfterCommit(s.ctx, func() {
		if back := s.back.get(); back != nil && back() {
			return
		}
		if s.button.IsConnected() {
			s.button.Focus()
		} else if titles := s.list.get().FindAll("[data-row] [data-" + walkKey + "]"); len(titles) > 0 {
			titles[0].Focus()
		}
	})
}

// put adds records to the selection or takes them out.
func (s *Selection) put(ids []string, chosen bool) {
	these := setOf(ids)
	now := slices.DeleteFunc(slices.Clone(s.ids.Peek()), func(id string) bool { return these[id] })
	if chosen {
		now = append(now, ids...)
	}
	s.ids.Set(now)
}

// pick is a press on one record. With Shift it reaches from the last one to this one.
func (s *Selection) pick(id string, chosen bool) {
	ids := []string{id}
	if from, to := s.index(s.anchor.get()), s.index(id); s.extend.get() && from >= 0 && to >= 0 {
		ids = s.all(rx.Untracked())[min(from, to) : max(from, to)+1]
	}
	s.put(ids, chosen)
	s.anchor.set(id)
}

// stretch moves the end of a range to the next record, and lets go of one when it moves back.
func (s *Selection) stretch(from, to string) {
	if s.anchor.get() == "" {
		s.anchor.set(from)
	}
	anchor := s.index(s.anchor.get())
	if abs(s.index(to)-anchor) < abs(s.index(from)-anchor) {
		s.put([]string{from}, false)
		return
	}
	s.put([]string{from, to}, true)
}

func (s *Selection) index(id string) int { return slices.Index(s.all(rx.Untracked()), id) }

// setOf makes looking for one of many ids quick. A list can match thousands of records.
func setOf(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

func abs(n int) int { return max(n, -n) }

// chosen says whether all of ids, or only some, are in the selection.
func (s *Selection) chosen(t *rx.Track, ids []string) (all, some bool) {
	now, count := s.ids.Get(t), 0
	if len(ids) == 1 {
		return slices.Contains(now, ids[0]), false
	}
	in := setOf(now)
	for _, id := range ids {
		if in[id] {
			count++
		}
	}
	return count > 0 && count == len(ids), count > 0 && count < len(ids)
}
