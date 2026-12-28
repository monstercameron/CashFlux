// SPDX-License-Identifier: MIT

package duplicates

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// deck shows one group at a time. A decision brings the next one, and Undo brings the last one back.
type deck struct {
	*screen
	rc   *router.Context
	data *design.Data[found]
	// phone says that the window is as narrow as that of a phone.
	phone rx.Getter[bool]
	// shown is the group on the card. It stays until the next one is there.
	shown *rx.Signal[found]
	// ticked are the entries a person chose from three or more.
	ticked *rx.Signal[ticks]
	// leaving is the group that is being decided. What becomes of it is not shown.
	leaving *rx.Signal[string]
	// decided is the group that was decided last. When it waits again, somebody took that back.
	decided *rx.Signal[string]
	// along are the groups that went with it, joined by line breaks: keeping two names apart settles every
	// group with both. They are still in the list until that is read again.
	along *rx.Signal[string]
	// back says that the card comes from where the last one went.
	back *rx.Signal[bool]
	// finished counts how often the last group was decided.
	finished *rx.Signal[int]
	// first is the card the page began with, and moved is set with the next one.
	first string
	moved bool
}

// another reports whether a card follows a different one. Only then it slides in and takes the focus: the first
// one stands still, however often the page draws it.
func (d *deck) another(id string) bool {
	if d.first == "" {
		d.first = id
	}
	d.moved = d.moved || id != "" && id != d.first
	return d.moved
}

// ticks are the entries of one group that are the same payment, their ids joined by line breaks.
type ticks struct {
	group, ids string
	chosen     bool
}

// asked is what the card asks the kernel about.
type asked struct {
	id    string
	ticks ticks
}

// found is the group of an entry, or none when it is settled.
type found struct {
	id string
	*duplicates.Comparison
}

func newDeck(ctx context.Context, s *screen, rc *router.Context) *deck {
	d := &deck{screen: s, rc: rc, phone: observers.MatchMedia(ctx, ds.BelowMD), shown: rx.New(found{}), ticked: rx.New(ticks{}), leaving: rx.New(""), decided: rx.New(""), along: rx.New(""), back: rx.New(false), finished: rx.New(0)}
	question := func(t *rx.Track) asked {
		q := asked{id: d.current(t)}
		if chosen := d.ticked.Get(t); chosen.group == q.id {
			q.ticks = chosen
		}
		return q
	}
	d.data = design.ReadBy(ctx, question, func(ctx context.Context, q asked) (found, error) {
		if q.id == "" {
			return found{}, nil
		}
		var ids []string
		if q.ticks.chosen { // none ticked is an empty list, not nil
			ids = append([]string{}, strings.Fields(q.ticks.ids)...)
		}
		group, err := s.area.Compare(ctx, q.id, ids)
		if errors.Is(err, kernel.ErrNotFound) {
			return found{id: q.id}, nil
		}
		return found{q.id, &group}, err
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now, ok := d.data.Get(t); ok && now.id != "" && now.id != d.leaving.Peek() {
			d.leaving.Set("")
			d.shown.Set(now)
		}
	})
	d.watchUndo(ctx)
	return d
}

// watchUndo shows the last group again when its decision is taken back.
func (d *deck) watchUndo(ctx context.Context) {
	was, gone := "", false
	rx.WatchSync(ctx, func(t *rx.Track) {
		id := d.decided.Get(t)
		page, _ := d.screen.data.Get(t)
		if id != was {
			was, gone = id, false
		}
		switch waits := slices.ContainsFunc(waiting(page), func(g duplicates.Group) bool { return isOf(g, id) }); {
		case id == "":
		case !waits:
			gone = true
			d.along.Set("")
		case gone:
			d.decided.Set("")
			d.back.Set(true)
			d.show(id)
		}
	})
}

// waiting are the groups to decide, in the order of the list.
func waiting(page duplicates.Page) []duplicates.Group {
	return slices.Concat(page.Likely, page.Unclear)
}

// current is an entry of the group to show: the one in the address, or else the first that waits.
func (d *deck) current(t *rx.Track) string {
	if open := d.rc.Query(t, design.OpenKey); open != "" {
		return open
	}
	page, _ := d.screen.data.Get(t)
	settled := append(strings.Fields(d.along.Get(t)), d.decided.Get(t)) // the list has them until it is read again
	for _, g := range waiting(page) {
		if !slices.Contains(settled, g.ID) {
			return g.ID
		}
	}
	return ""
}

// after are the other groups that wait, first the one that follows, and from the top again at the end.
func (d *deck) after(t *rx.Track, id string) []string {
	page, _ := d.screen.data.Get(t)
	all := waiting(page)
	at := slices.IndexFunc(all, func(g duplicates.Group) bool { return isOf(g, id) })
	if at < 0 {
		return nil
	}
	var ids []string
	for _, g := range slices.Concat(all[at+1:], all[:at]) {
		ids = append(ids, g.ID)
	}
	return ids
}

// step changes once nothing is left to decide. The focus then goes to the answer.
func (d *deck) step(t *rx.Track) string { return strconv.Itoa(d.finished.Get(t)) }

func (d *deck) show(id string) {
	d.rc.SetQuery(design.OpenKey, id, router.WithReplace(), router.WithScroll(false))
}

// skip leaves a group for later.
func (d *deck) skip(id string) {
	if next := d.after(rx.Untracked(), id); len(next) > 0 {
		d.back.Set(false)
		d.show(next[0])
	}
}

// ready reports that the first card has loaded (or failed) so the list below it on narrow screens
// mounts once the card already holds its final height.
func (d *deck) ready(t *rx.Track) bool {
	return d.shown.Get(t).id != "" || d.data.Err(t) != nil
}

// busy holds the card still while a decision is on its way, and until the next group is there, so
// that no press meant for one group decides another.
func (d *deck) busy(t *rx.Track) bool { return d.run.IsBusy(t) || d.shown.Get(t).id != d.current(t) }

// decide runs a decision about the group with this id and goes on to the next one that still waits.
func (d *deck) decide(id string, o design.RunOpts) {
	if d.busy(rx.Untracked()) {
		return
	}
	next, along, do := d.after(rx.Untracked(), id), []string(nil), o.Do
	last := !slices.ContainsFunc(waiting(d.screen.data.Peek()), func(g duplicates.Group) bool { return g.ID != id })
	view := duplicates.View{DocumentID: d.document(rx.Untracked())}
	d.leaving.Set(d.current(rx.Untracked()))
	o.Do = func(ctx context.Context) (kernel.Receipt, error) {
		receipt, err := do(ctx)
		if err != nil {
			d.leaving.Set("")
			return receipt, err
		}
		// The decision may have settled others as well. When this can't be read, the page has them for a moment.
		if page, err := d.area.Page(ctx, view); err == nil {
			left := waiting(page)
			waits := func(id string) bool {
				return slices.ContainsFunc(left, func(g duplicates.Group) bool { return isOf(g, id) })
			}
			for _, other := range next {
				if !waits(other) {
					along = append(along, other)
				}
			}
			next = slices.DeleteFunc(next, func(other string) bool { return !waits(other) })
			last = len(left) == 0
		}
		return receipt, nil
	}
	o.Then = func(receipt kernel.Receipt) {
		d.back.Set(false)
		d.along.Set(strings.Join(along, "\n"))
		d.decided.Set(id)
		d.show(strings.Join(next[:min(len(next), 1)], ""))
		d.leaving.Set("")
		if last {
			d.finished.Set(d.finished.Peek() + 1)
		}
		d.reload(receipt)
	}
	d.run.Run(o)
}

// askAgain puts a group that was kept as separate back, and shows it.
func (d *deck) askAgain(g duplicates.Group) {
	d.run.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return d.area.AskAgain(ctx, g.ID) },
		Done: kit.Msg("web.duplicates.did.ask"),
		Then: func(receipt kernel.Receipt) {
			d.show(g.ID)
			d.reload(receipt)
		},
	})
}

// reload reads everything again. A commit does that by itself, but made-up records have none.
func (d *deck) reload(receipt kernel.Receipt) {
	if !receipt.Changed() {
		d.screen.data.Reload()
		d.data.Reload()
	}
}

// card is the group to decide. Another one slides in and takes the focus.
func (d *deck) card(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[found]{Data: d.data, Lines: 8, View: func(context.Context, rx.Getter[found]) h.Node {
		return h.Key(d.onCard, func(ctx context.Context, id string) h.Node {
			common := kit.Common{ID: "pair", Attrs: []h.Item{h.TabIndex(-1)}}
			if d.another(id) {
				common.Motion.Preset = kit.MotionLeft
				if d.back.Peek() {
					common.Motion.Preset = kit.MotionRight
				}
				common.Attrs = append(common.Attrs, h.OnMount(func(ctx context.Context, card *h.ElRef) {
					rx.AfterCommit(ctx, func() { // the list gives the focus back to its row until then
						card.Focus()
						// The focus alone can leave the name of a high card behind the bar at the top.
						card.Closest("[data-swipe]").ScrollIntoView(h.ScrollOpts{Block: "start"})
					})
				}))
			}
			switch now := d.shown.Peek(); {
			case id == "":
				return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 8})
			case now.Comparison == nil:
				return d.settled(ctx, common)
			}
			return d.pair(ctx, common)
		})
	}})
}

// onCard tells the groups apart: entries of the same one do not change the card.
func (d *deck) onCard(t *rx.Track) string {
	now := d.shown.Get(t)
	if now.Comparison == nil {
		return now.id
	}
	return "group " + now.Group.ID
}

// settled is shown for an address whose group was decided elsewhere.
func (d *deck) settled(ctx context.Context, common kit.Common) h.Node {
	return design.Panel(ctx, widgets.PanelOpts{Common: common, Variant: widgets.PanelRaised, Body: func(ctx context.Context) h.Node {
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Compact: true, HeadingLevel: 2, Title: kit.Msg("web.duplicates.settled.title"), Text: kit.Msg("web.duplicates.settled.text"),
			Actions: []widgets.Action{{ID: "go-on", Label: kit.Msg("web.duplicates.settled.do"), Variant: kit.Secondary, OnClick: func() { d.show("") }}},
		})
	}})
}

// place says how far one is: "2 of 8". It is empty for a group that does not wait.
func (d *deck) place(ctx context.Context, id string) rx.Getter[string] {
	return func(t *rx.Track) string {
		page, _ := d.screen.data.Get(t)
		all := waiting(page)
		at := slices.IndexFunc(all, func(g duplicates.Group) bool { return g.ID == id })
		if at < 0 {
			return ""
		}
		return i18n.T(ctx, "web.duplicates.place", i18n.Int("number", at+1), design.Count("count", len(all)))
	}
}
