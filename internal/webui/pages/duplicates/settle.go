// SPDX-License-Identifier: MIT

package duplicates

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The keys that decide. They are written on their buttons.
const (
	mergeKey = "M"
	keepKey  = "K"
	skipKey  = "S"
)

// choice is what a person decided about the group on the card so far, apart from the ticks.
type choice struct {
	// right is the transaction id of the entry that is right, by field. A choice makes a new map.
	right *rx.Signal[map[duplicates.Field]string]
	// changed says that somebody else changed the group meanwhile.
	changed *rx.Signal[bool]
}

func optionOf(q duplicates.Question, id string) int {
	return slices.IndexFunc(q.Options, func(o duplicates.Option) bool { return slices.Contains(o.TransactionIDs, id) })
}

// rightFor is the option that is right for a question. A choice that was made counts while an entry
// with that value is still ticked.
func (c *choice) rightFor(t *rx.Track, q duplicates.Question) int {
	if i := optionOf(q, c.right.Get(t)[q.Field]); i >= 0 {
		return i
	}
	return max(optionOf(q, q.Chosen), 0)
}

func (c *choice) choose(field duplicates.Field, id string) {
	right := maps.Clone(c.right.Peek())
	right[field] = id
	c.right.Set(right)
}

func (d *deck) tick(ticked []string, id string, on bool) {
	ids := slices.DeleteFunc(slices.Clone(ticked), func(other string) bool { return other == id })
	if on {
		ids = append(ids, id)
	}
	d.ticked.Set(ticks{group: d.current(rx.Untracked()), ids: strings.Join(ids, "\n"), chosen: true})
}

// pair is the card of one group: why the app thinks these are one payment, the entries side by
// side, what merging does, and the buttons.
func (d *deck) pair(ctx context.Context, common kit.Common) h.Node {
	c := &choice{right: rx.NewEqual(map[duplicates.Field]string{}, maps.Equal), changed: rx.New(false)}
	// The card keeps its group while it gives way to the next one.
	first := d.shown.Peek().Comparison
	id, shown := first.Group.ID, rx.New(first)
	rx.WatchSync(ctx, func(t *rx.Track) {
		if g := d.shown.Get(t).Comparison; g != nil && g.Group.ID == id {
			shown.Set(g)
		}
	})
	now := func(t *rx.Track) duplicates.Comparison { return *shown.Get(t) }
	type ways struct {
		open    bool
		entries int
	}
	return h.Key(func(t *rx.Track) ways { g := now(t); return ways{g.CanEdit && !g.Kept, len(g.Entries)} }, func(ctx context.Context, to ways) h.Node {
		swipes := design.SwipeOpts{Busy: d.busy, Body: func(ctx context.Context) h.Node { return d.panel(ctx, common, now, c) }}
		if to.open {
			swipes.Right = &design.SwipeSide{Word: kit.Msg("web.duplicates.do.merge"), Do: func() { d.merge(now(rx.Untracked()), c) }, Off: func(t *rx.Track) bool { return len(now(t).Ticked) < 2 }}
			swipes.Left = &design.SwipeSide{Word: keepLabel(now(rx.Untracked()).Group), Do: func() { d.keep(now(rx.Untracked()).Group, c) }}
			swipes.Hint = kit.Msg("web.duplicates.swipe")
			if to.entries > 2 {
				swipes.Hint = kit.Msg("web.duplicates.swipe.some")
			}
		}
		return design.Swipe(ctx, swipes)
	})
}

func (d *deck) panel(ctx context.Context, common kit.Common, now rx.Getter[duplicates.Comparison], c *choice) h.Node {
	group, padding := now(rx.Untracked()).Group, widgets.PaddingLg
	if d.phone(rx.Untracked()) {
		padding = widgets.PaddingMd
	}
	place := d.place(ctx, group.ID)
	return design.Panel(ctx, widgets.PanelOpts{
		Common: common, Variant: widgets.PanelRaised, Padding: padding, HeadingLevel: 2,
		Title: kit.Fn(func(t *rx.Track) string { return cardTitle(ctx, now(t).Group) }),
		// On a phone the count stands below the title so long merchant names stay whole at 200 % text.
		Badge: kit.Fn(func(t *rx.Track) string {
			if d.phone(t) {
				return ""
			}
			return place(t)
		}),
		Body: func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
				func(context.Context) h.Node {
					return h.If(func(t *rx.Track) bool { return d.phone(t) && place(t) != "" }, func(ctx context.Context) h.Node {
						return h.P(ds.Muted, h.Text(place))
					})
				},
				func(ctx context.Context) h.Node {
					return sentences(ctx, func(t *rx.Track) []design.Sentence { return reasons(ctx, now(t)) }, false)
				},
				func(context.Context) h.Node { return changedNote(c.changed) },
				func(ctx context.Context) h.Node { return d.tickList(ctx, now) },
				func(ctx context.Context) h.Node { return d.sideBySide(ctx, now, c) },
				func(ctx context.Context) h.Node { return d.outcome(ctx, now) },
				func(context.Context) h.Node { return d.buttons(now, c) },
			}})
		},
	})
}

// sentences renders prose paragraphs; live marks the single dynamic region read out on change.
func sentences(ctx context.Context, get rx.Getter[[]design.Sentence], live bool) h.Node {
	attrs := []h.Item{ds.Prose}
	if live {
		attrs = append(attrs, h.Aria("live", "polite"), h.Aria("atomic", "true"))
	}
	attrs = append(attrs, design.Rewritten(ctx, func(t *rx.Track) string { return fmt.Sprint(get(t)) }, func(ctx context.Context) h.Node {
		var parts []h.Item
		for i, sentence := range get(rx.Untracked()) {
			if i > 0 {
				parts = append(parts, h.T(" "))
			}
			parts = append(parts, sentence.Nodes(ctx))
		}
		return h.Fragment(parts...)
	}))
	return h.P(attrs...)
}

// changedNote says that somebody else changed the group meanwhile.
func changedNote(changed *rx.Signal[bool]) h.Node {
	return h.If(changed.Get, func(ctx context.Context) h.Node {
		return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Msg("web.duplicates.changed")})
	})
}

// warning is one thing that merging sets off at an account.
type warning struct{ key, accountID, account, day, href string }

func warningsOf(ctx context.Context, g duplicates.Comparison) []warning {
	var out []warning
	for _, e := range g.Effects {
		id := url.QueryEscape(e.AccountID)
		if !e.Reopens.IsZero() {
			out = append(out, warning{"reopens", e.AccountID, e.Account, design.Day(ctx, e.Reopens, g.Today), "/accounts?match=" + id})
		}
		if !e.SetByHand.IsZero() {
			out = append(out, warning{"byHand", e.AccountID, e.Account, design.Day(ctx, e.SetByHand, g.Today), "/accounts?confirm=" + id})
		}
	}
	return out
}

func (d *deck) warnings(ctx context.Context, now rx.Getter[duplicates.Comparison]) h.Node {
	shape := func(t *rx.Track) string { return fmt.Sprint(d.phone(t), warningsOf(ctx, now(t))) }
	return h.Key(shape, func(ctx context.Context, _ string) h.Node {
		phone := d.phone(rx.Untracked())
		var items []func(context.Context) h.Node
		for _, w := range warningsOf(ctx, now(rx.Untracked())) {
			actionID := w.key + "-" + w.accountID
			text := kit.Msg("web.duplicates."+w.key, design.Named("account", w.account), i18n.Str("day", w.day))
			label := kit.Msg("web.duplicates." + w.key + ".do")
			if phone {
				// On a phone, putting the link below keeps it from being squeezed beside the notice padding and icon at 200 % text.
				items = append(items, func(ctx context.Context) h.Node {
					return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
						func(ctx context.Context) h.Node {
							return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: text})
						},
						func(ctx context.Context) h.Node {
							return h.Div(kit.Link(ctx, kit.LinkOpts{Common: kit.Common{ID: actionID}, Label: label, Href: w.href, Standalone: true}))
						},
					}})
				})
				continue
			}
			items = append(items, func(ctx context.Context) h.Node {
				return design.Notice(ctx, widgets.AlertOpts{
					Tone: widgets.ToneWarning, Text: text,
					Actions: []widgets.Action{{ID: actionID, Label: label, Variant: kit.Secondary, Href: w.href, Attrs: []h.Item{h.ID(actionID)}}},
				})
			})
		}
		if len(items) == 0 {
			return h.Fragment()
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: items})
	})
}

// outcome says before merging what it does to the balances, what the entry that stays has, and what
// to check at the accounts afterwards.
func (d *deck) outcome(_ context.Context, now rx.Getter[duplicates.Comparison]) h.Node {
	merging := func(t *rx.Track) bool { g := now(t); return g.CanEdit && len(g.Ticked) > 1 }
	return h.If(merging, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.SectionTitle(ctx, kit.Msg("web.duplicates.outcome"))
			},
			func(ctx context.Context) h.Node {
				return sentences(ctx, func(t *rx.Track) []design.Sentence { return outcomes(ctx, now(t)) }, true)
			},
			func(ctx context.Context) h.Node { return d.warnings(ctx, now) },
		}})
	})
}

// buttons decide the group. The likelier answer is the one that stands out.
func (d *deck) buttons(now rx.Getter[duplicates.Comparison], c *choice) h.Node {
	shape := func(t *rx.Track) string {
		g := now(t)
		return fmt.Sprint(d.phone(t), g.CanEdit, g.Likely, g.Kept, len(g.Entries), g.Remembers)
	}
	return h.Key(shape, func(ctx context.Context, _ string) h.Node {
		g, phone := now(rx.Untracked()), d.phone(rx.Untracked())
		hint := func(key string) string {
			if phone {
				return ""
			}
			return key
		}
		more := func(t *rx.Track) bool { return len(d.after(t, g.Group.ID)) > 0 && !g.Kept }
		skip := h.If(more, func(ctx context.Context) h.Node {
			do := func() { d.skip(g.Group.ID) }
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "skip", Attrs: d.key(ctx, skipKey, do)}, Label: kit.Msg("web.duplicates.do.skip"), Variant: kit.Ghost, Shortcut: hint(skipKey), Busy: d.busy, OnClick: do,
			})
		})
		if !g.CanEdit {
			return h.Div(skip)
		}
		few := func(t *rx.Track) bool { return len(now(t).Ticked) < 2 }
		merge := kit.ButtonOpts{
			Common: kit.Common{ID: "merge", Disabled: few}, Label: kit.Msg("web.duplicates.do.merge"), Variant: kit.Secondary, Shortcut: hint(mergeKey), Busy: d.busy,
			OnClick: func() { d.merge(now(rx.Untracked()), c) },
		}
		if len(g.Entries) > 2 {
			merge.Label = kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.duplicates.do.mergeSome", design.Count("count", len(now(t).Ticked)))
			})
		}
		other := kit.ButtonOpts{
			Common: kit.Common{ID: "keep"}, Label: keepLabel(g.Group), Shortcut: hint(keepKey), Busy: d.busy,
			OnClick: func() { d.keep(now(rx.Untracked()).Group, c) },
		}
		switch {
		case g.Kept:
			other.Variant, other.Label, other.Shortcut = kit.Secondary, kit.Msg("web.duplicates.do.ask"), ""
			other.OnClick = func() { d.askAgain(now(rx.Untracked()).Group) }
		case g.Likely:
			merge.Variant, other.Variant = kit.Primary, kit.Secondary
		}
		merge.Attrs = d.key(ctx, mergeKey, merge.OnClick)
		if !g.Kept {
			other.Attrs = d.key(ctx, keepKey, other.OnClick)
		}
		note := h.Fragment()
		if g.Remembers && !g.Kept {
			note = h.P(ds.Muted, remember("web.duplicates.do.remember", g.Group).Node(ctx))
		}
		return h.Div(note,
			h.If(few, func(ctx context.Context) h.Node {
				return h.P(ds.Muted, kit.Msg("web.duplicates.do.mergeFew").Node(ctx))
			}),
			widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return design.Button(ctx, merge) },
				func(ctx context.Context) h.Node { return design.Button(ctx, other) },
				func(context.Context) h.Node { return skip },
			}}))
	})
}

// key makes one letter do what its button does. A key that is held down decides only once, and
// nothing is decided while a card gives way to the next one.
func (d *deck) key(ctx context.Context, letter string, do func()) []h.Item {
	return []h.Item{design.SingleKeyShortcut(ctx, letter, func(e h.Event) {
		if !e.Repeat() && !d.busy(rx.Untracked()) {
			do()
		}
	}, h.SkipEditable())}
}

func keepLabel(g duplicates.Group) kit.Text {
	if len(g.Entries) == 2 {
		return kit.Msg("web.duplicates.do.keep")
	}
	return kit.Msg("web.duplicates.do.keepAll", design.Count("count", len(g.Entries)))
}

// remember is a message with the two names that are not asked about again.
func remember(key string, g duplicates.Group) kit.Text {
	return kit.Msg(key, design.Named("name", g.Name), design.Named("other", g.OtherName))
}

// keep says that the entries of a group are different payments.
func (d *deck) keep(g duplicates.Group, c *choice) {
	done := kit.Msg("web.duplicates.did.keep")
	if g.Remembers {
		done = remember("web.duplicates.did.remember", g)
	}
	d.decide(g.ID, design.RunOpts{
		Do:       func(ctx context.Context) (kernel.Receipt, error) { return d.area.KeepApart(ctx, g.Entries) },
		Done:     done,
		Conflict: d.conflict(c),
	})
}

func (d *deck) merge(g duplicates.Comparison, c *choice) {
	if len(g.Ticked) < 2 {
		return
	}
	m := duplicates.Merge{Group: g.Entries, TickedIDs: g.Ticked, Right: map[duplicates.Field]string{}}
	for _, q := range g.Questions {
		m.Right[q.Field] = q.Options[c.rightFor(rx.Untracked(), q)].TransactionIDs[0]
	}
	message := kit.Msg("web.duplicates.did.merge")
	if len(g.Ticked) < len(g.Entries) {
		message = kit.Msg("web.duplicates.did.mergeRest")
	}
	d.decide(g.Group.ID, design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return d.area.Merge(ctx, m) },
		Done: message, Conflict: d.conflict(c),
	})
}

// conflict shows what changed meanwhile, before anybody decides again.
func (d *deck) conflict(c *choice) func() {
	return func() {
		c.changed.Set(true)
		d.screen.data.Reload()
		d.data.Reload()
	}
}
