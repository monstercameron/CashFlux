// SPDX-License-Identifier: MIT

package shell

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/search"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type findCache struct {
	mu      sync.Mutex
	has     bool
	version uint64
	names   []search.Named
}

var findCaches sync.Map // map[any]*findCache, keyed by *kernel.Kernel (or *design.Runtime)

func findCacheFor(rt *design.Runtime) *findCache {
	var key any = rt
	if rt != nil && rt.Kernel != nil {
		key = rt.Kernel
	}
	if v, ok := findCaches.Load(key); ok {
		return v.(*findCache)
	}
	v, _ := findCaches.LoadOrStore(key, &findCache{})
	return v.(*findCache)
}

// finder is the search over everything: pages, what one can add, settings and the records by name. A key
// and a button in the top bar open it.
type finder struct {
	rc   *router.Context
	area search.API // nil without the area
	own  *design.Data[pages.List]
	look *design.Data[chosen]

	now *rx.Signal[*lookup] // nil until it is opened for the first time
}

// lookup is one time of searching.
type lookup struct {
	open  *rx.Signal[bool]
	typed atomic.Value // the string that somebody typed last
}

func newFinder(ctx context.Context, area search.API, own *design.Data[pages.List], look *design.Data[chosen]) *finder {
	return &finder{rc: router.From(ctx), area: area, own: own, look: look, now: rx.New[*lookup](nil)}
}

func (f *finder) isOpen() bool {
	now := f.now.Peek()
	return now != nil && now.open.Peek()
}

func (f *finder) close() {
	if now := f.now.Peek(); now != nil {
		now.open.Set(false)
	}
}

// toggle closes the search with the key that opened it.
func (f *finder) toggle() {
	if f.isOpen() {
		f.close()
		return
	}
	f.now.Set(&lookup{open: rx.New(true)})
}

// button says the key where there is room for it.
func (f *finder) button(ctx context.Context, room rx.Getter[bool]) h.Node {
	return h.IfElse(room, func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "find"}, Label: kit.Msg("web.find"), Variant: kit.Outline, Leading: design.SearchSign, Shortcut: design.KeyFind, OnClick: f.toggle,
		})
	}, func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "find", AriaLabel: kit.Msg("web.find")}, IconOnly: true, Variant: kit.Ghost, Leading: design.SearchSign, OnClick: f.toggle,
		})
	})
}

// window is the list. It is mounted only once opened, and made anew each time because it keeps the entries it began with.
func (f *finder) window(ctx context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return f.now.Get(t) != nil }, func(context.Context) h.Node {
		return h.Key(f.now.Get, func(ctx context.Context, now *lookup) h.Node {
			entries, elsewhere := f.entries(ctx, now), strings.ToLower(i18n.T(ctx, "web.find.elsewhere"))
			return widgets.CommandPalette(ctx, widgets.CommandOpts{
				Common: kit.Common{ID: "find-window", AriaLabel: kit.Msg("web.find")}, Open: now.open, ListHeight: widgets.PopupHeightTall,
				Placeholder: kit.Msg("web.find.hint"), Empty: kit.Msg("web.find.none"), Commands: entries,
				Match: func(entry widgets.Command, _, query string) bool {
					// Whoever picks an entry leaves its label in the field.
					if query != elsewhere {
						now.typed.Store(query)
					}
					if query == "" {
						return strings.HasPrefix(entry.ID, atOnce)
					}
					return entry.ID == elsewhereID || search.Match(entry.Label.Resolve(ctx), entry.Group.Resolve(ctx)+" "+entry.Keywords, query)
				},
			})
		})
	})
}

const (
	atOnce      = "at-once-" // begins the ID of what is listed before somebody types
	elsewhereID = "elsewhere"
)

// entries are what can be found, the most general first: the list has no other order.
func (f *finder) entries(ctx context.Context, now *lookup) []widgets.Command {
	look, _ := f.look.Get(rx.Untracked())
	out := f.places(ctx, look)
	if design.Use(ctx).Kernel.Allows(kernel.EditRecords) {
		for _, a := range additions {
			if !look.hides(pageAt(pathOf(a.to))) {
				out = append(out, f.entry(atOnce+"add-"+a.id, kit.Msg("web.find.add."+a.id), "web.find.action", a.to))
			}
		}
	}
	out = append(out, f.records(ctx, look)...)
	for _, id := range settingsViews {
		entry := f.entry("setting-"+id, kit.Msg("web.find.setting."+id), "web.nav.settings", "/settings?view="+id)
		entry.Keywords = i18n.T(ctx, "web.find.words."+id)
		out = append(out, entry)
	}
	out = append(out, f.entry("keys", kit.Msg("web.key.help"), "web.nav.help", "/help?view=keys"))
	if look.hides("transactions") {
		return out
	}
	return append(out, widgets.Command{ID: elsewhereID, Label: kit.Msg("web.find.elsewhere"), OnRun: func() {
		typed, _ := now.typed.Load().(string)
		f.rc.Navigate("/transactions?" + url.Values{"months": {"all"}, design.SearchKey: {typed}}.Encode())
	}})
}

func (f *finder) entry(id string, label kit.Text, group, to string) widgets.Command {
	return widgets.Command{ID: id, Label: label, Group: kit.Msg(group), OnRun: func() { f.rc.Navigate(to) }}
}

// places are the pages the menu shows, and the ones that are reached from another page.
func (f *finder) places(ctx context.Context, look chosen) []widgets.Command {
	list, _ := f.own.Get(rx.Untracked())
	var out []widgets.Command
	add := func(id string, label kit.Text, to string) {
		entry := f.entry(atOnce+"page-"+id, label, "web.find.page", to)
		if slices.Contains(alsoCalled, id) {
			entry.Keywords = i18n.T(ctx, "web.find.words."+id)
		}
		out = append(out, entry)
	}
	for _, group := range withOwn(look.shown(navGroups(nil)), list, nil) {
		for _, item := range group.Items {
			add(item.ID, item.Label, item.Href)
		}
	}
	for _, id := range []string{"notifications", "duplicates", "plans"} {
		add(id, kit.Msg("web.nav."+id), "/"+id)
	}
	return out
}

func (f *finder) loadNames(ctx context.Context) []search.Named {
	if f.area == nil {
		return nil
	}
	rt := design.Use(ctx)
	cache := findCacheFor(rt)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	ver := rt.Commits.Peek()
	if cache.has && cache.version == ver {
		return cache.names
	}
	names, err := f.area.Names(ctx)
	if err != nil {
		return nil
	}
	cache.has, cache.version, cache.names = true, ver, names
	return names
}

func (f *finder) records(ctx context.Context, look chosen) []widgets.Command {
	names := f.loadNames(ctx)
	if len(names) == 0 {
		return nil
	}
	out := make([]widgets.Command, 0, len(names))
	for _, n := range names {
		page, ok := pagesOf[n.Kind]
		if !ok || look.hides(pageAt(page)) {
			continue
		}
		group := "web.find.kind." + string(n.Kind)
		entry := f.entry(string(n.Kind)+"-"+n.ID, kit.Lit(n.Name), group, page+"?"+url.Values{design.OpenKey: {n.ID}}.Encode())
		if n.Closed {
			entry.Group = kit.Msg("web.find.closed", i18n.Str("kind", i18n.T(ctx, group)))
		}
		out = append(out, entry)
	}
	return out
}

func pathOf(address string) string {
	path, _, _ := strings.Cut(address, "?")
	return path
}

// pagesOf says where a record opens.
var pagesOf = map[search.Kind]string{
	search.Account: "/accounts", search.Budget: "/budgets", search.Goal: "/goals", search.Bill: "/recurring",
	search.Task: "/todo", search.Event: "/events", search.Category: "/categories",
}

// additions are what somebody can start from anywhere, the most frequent first.
var additions = []struct{ id, to string }{
	{"transaction", "/transactions?open=new"}, {"transfer", "/accounts?open=transfer"}, {"bill", "/recurring?open=new"},
	{"task", "/todo?open=new"}, {"budget", "/budgets?open=new"}, {"goal", "/goals?open=new"}, {"account", "/accounts?open=new"},
	{"event", "/events?open=new"}, {"category", "/categories?open=new"}, {"rule", "/rules?open=new"},
}

// settingsViews are the sections of the settings.
var settingsViews = []string{"currencies", "calendar", "fields", "appearance", "alerts", "ai", "data", "cloud", "vault", "workspaces", "erase"}

// alsoCalled are the pages people look for with other words. The message "web.find.words.<id>" has them.
var alsoCalled = []string{
	"accounts", "transactions", "recurring", "todo", "household", "budgets", "goals", "allocate", "debt", "planning", "events", "reports", "networth", "investments", "health",
	"plan", "assistant", "rules", "documents", "artifacts", "studio", "activity", "notifications", "duplicates", "plans",
}
