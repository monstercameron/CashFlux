// SPDX-License-Identifier: MIT

package duplicates

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// drawer shows the group of the transaction in the address: what is known about its entries, and
// what merging them does.
func (s *screen) drawer(ctx context.Context, rc *router.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   rx.At(rc.Query, design.OpenKey),
		Ready: s.data.Ready,
		Close: func() { rc.SetQuery(design.OpenKey, "") },
		Title: func(id string) kit.Text {
			return kit.Fn(func(t *rx.Track) string {
				page, _ := s.data.Get(t)
				for _, g := range slices.Concat(page.Likely, page.Unclear, page.Kept) {
					if slices.ContainsFunc(g.Entries, func(e duplicates.Entry) bool { return e.TransactionID == id }) {
						return nameOf(ctx, g)
					}
				}
				return i18n.T(ctx, "web.duplicates.compare.title")
			})
		},
		Body: s.compare,
	})
}

// choice is what a person decided in the drawer so far.
type choice struct {
	// ticked are the entries that are one payment, their ids joined by line breaks. Nil takes the
	// kernel's suggestion.
	ticked *rx.Signal[*string]
	// right is the transaction id of the entry that is right, by field.
	right map[duplicates.Field]*rx.Signal[string]
	// changed says that somebody else changed the group meanwhile.
	changed *rx.Signal[bool]
}

// asked is what the drawer asks the kernel about.
type asked struct {
	ticked string
	chosen bool
}

// found is a group, or nil when it is settled.
type found struct{ *duplicates.Comparison }

func (s *screen) compare(ctx context.Context, id string, close func()) h.Node {
	c := &choice{ticked: rx.New[*string](nil), right: map[duplicates.Field]*rx.Signal[string]{}, changed: rx.New(false)}
	question := func(t *rx.Track) asked {
		if ticked := c.ticked.Get(t); ticked != nil {
			return asked{ticked: *ticked, chosen: true}
		}
		return asked{}
	}
	data := design.ReadBy(ctx, question, func(ctx context.Context, q asked) (found, error) {
		var ids []string
		if q.chosen { // none ticked is an empty list, not nil
			ids = append([]string{}, strings.Fields(q.ticked)...)
		}
		group, err := s.area.Compare(ctx, id, ids)
		if errors.Is(err, kernel.ErrNotFound) {
			return found{}, nil
		}
		return found{&group}, err
	})
	return design.Load(ctx, design.LoadOpts[found]{
		Data:  data,
		Lines: 6,
		Empty: func(f found) bool { return f.Comparison == nil },
		EmptyView: &widgets.EmptyOpts{
			Compact: true, HeadingLevel: 3, Title: kit.Msg("web.duplicates.settled.title"), Text: kit.Msg("web.duplicates.settled.text"),
			Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.duplicates.settled.do"), Variant: kit.Secondary, OnClick: close}},
		},
		View: func(ctx context.Context, get rx.Getter[found]) h.Node {
			now := func(t *rx.Track) duplicates.Comparison {
				if f := get(t); f.Comparison != nil {
					return *f.Comparison
				}
				return duplicates.Comparison{}
			}
			return s.decision(ctx, now, c, close, data.Reload)
		},
	})
}

func (s *screen) decision(ctx context.Context, now rx.Getter[duplicates.Comparison], c *choice, close, reload func()) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return summary(ctx, now) },
		func(ctx context.Context) h.Node { return warnings(ctx, now, c.changed) },
		func(ctx context.Context) h.Node { return entries(ctx, now, c) },
		func(ctx context.Context) h.Node { return questions(now, c) },
		func(ctx context.Context) h.Node { return carried(now) },
		func(ctx context.Context) h.Node { return s.buttons(now, c, close, reload) },
	}})
}

// summary says why the entries are together and what merging does. It is read out again when the
// ticks change it.
func summary(ctx context.Context, now rx.Getter[duplicates.Comparison]) h.Node {
	text := func(t *rx.Track) []design.Sentence {
		g := now(t)
		out := []design.Sentence{reason(ctx, g.Group, g.Today)}
		if !g.CanEdit {
			return out
		}
		for _, e := range g.Effects {
			out = append(out, effect(ctx, e, g.Today))
		}
		for _, fund := range g.Funds {
			out = append(out, design.Say("web.duplicates.effect.fund", design.Word("fund", fund.Name), design.Figure("amount", design.AmountText(fund.Back), design.Plain)))
		}
		return out
	}
	return h.P(ds.Prose, h.Aria("live", "polite"), h.Aria("atomic", "true"),
		h.Key(func(t *rx.Track) string { return fmt.Sprint(text(t)) }, func(ctx context.Context, _ string) h.Node {
			var parts []h.Item
			for i, sentence := range text(rx.Untracked()) {
				if i > 0 {
					parts = append(parts, h.T(" "))
				}
				parts = append(parts, sentence.Nodes(ctx))
			}
			return h.Fragment(parts...)
		}))
}

// warning is one thing to know before merging.
type warning struct{ key, day, href string }

// warnings are what merging sets off at the accounts, and that the group changed meanwhile.
func warnings(ctx context.Context, now rx.Getter[duplicates.Comparison], changed *rx.Signal[bool]) h.Node {
	list := func(t *rx.Track) []warning {
		var out []warning
		if changed.Get(t) {
			out = append(out, warning{key: "changed"})
		}
		g := now(t)
		if !g.CanEdit {
			return out
		}
		for _, e := range g.Effects {
			account := url.QueryEscape(e.AccountID)
			if !e.Reopens.IsZero() {
				out = append(out, warning{"reopens", design.Day(ctx, e.Reopens, g.Today), "/accounts?match=" + account})
			}
			if !e.SetByHand.IsZero() {
				out = append(out, warning{"byHand", design.Day(ctx, e.SetByHand, g.Today), "/accounts?confirm=" + account})
			}
		}
		return out
	}
	shape := func(t *rx.Track) string { return fmt.Sprint(list(t)) }
	return h.Key(shape, func(ctx context.Context, _ string) h.Node {
		var items []func(context.Context) h.Node
		for _, w := range list(rx.Untracked()) {
			o := widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Msg("web.duplicates."+w.key, i18n.Str("day", w.day)), Live: w.href == ""}
			if w.href != "" {
				o.Actions = []widgets.Action{{ID: w.key, Label: kit.Msg("web.duplicates." + w.key + ".do"), Variant: kit.Secondary, Href: w.href}}
			}
			items = append(items, func(ctx context.Context) h.Node { return widgets.Alert(ctx, o) })
		}
		if len(items) == 0 {
			return h.Fragment()
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: items})
	})
}

// entries lists the entries. From three on a person says which of them are the same payment.
func entries(ctx context.Context, now rx.Getter[duplicates.Comparison], c *choice) h.Node {
	choosing := func(g duplicates.Comparison) bool { return g.CanEdit && len(g.Copies) > 2 }
	title := kit.Fn(func(t *rx.Track) string {
		if choosing(now(t)) {
			return i18n.T(ctx, "web.duplicates.entries.which")
		}
		return i18n.T(ctx, "web.duplicates.entries.title")
	})
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: title, Title: title, Rows: func(t *rx.Track) []design.Row {
		g := now(t)
		rows := make([]design.Row, len(g.Copies))
		for i, entry := range g.Copies {
			number := i18n.Int("number", i+1)
			rows[i] = entryRow(ctx, g, entry, number)
			if choosing(g) {
				rows[i].Tick = &design.Tick{
					Done: slices.Contains(g.Ticked, entry.TransactionID), Label: i18n.T(ctx, "web.duplicates.entry.tick", number),
					Set: func(on bool) { c.tick(g.Ticked, entry.TransactionID, on) },
				}
			}
		}
		return rows
	}})
}

func (c *choice) tick(ticked []string, id string, on bool) {
	ids := slices.DeleteFunc(slices.Clone(ticked), func(other string) bool { return other == id })
	if on {
		ids = append(ids, id)
	}
	joined := strings.Join(ids, "\n")
	c.ticked.Set(&joined)
}

func entryRow(ctx context.Context, g duplicates.Comparison, entry duplicates.Copy, number i18n.Arg) design.Row {
	row := design.Row{
		ID: entry.TransactionID, Title: i18n.T(ctx, "web.duplicates.entry", number), Href: "/transactions?open=" + url.QueryEscape(entry.TransactionID),
		Facts: []design.Fact{{Text: source(ctx, entry)}},
	}
	if !g.LastDay.Equal(g.Day) {
		row.Facts = append(row.Facts, design.Fact{Text: design.Day(ctx, entry.Day, g.Today)})
	}
	if entry.Transfer && g.To == "" {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.duplicates.entry.transfer")})
	}
	if !entry.Statement.IsZero() {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.duplicates.ticked", i18n.Str("day", design.Day(ctx, entry.Statement, g.Today)))})
	}
	return row
}
