// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// PageOpts parameterises Page.
type PageOpts struct {
	Title kit.Text
	// Scope is what the page is looking at: the filters that rule all of it, usually the period and the
	// member. They stand beside the title, away from the buttons that do something.
	Scope func(context.Context) h.Node
	// Main is the page's one primary action. Leave it out when the member may not use it.
	Main *widgets.Action
	// Second is an optional secondary action drawn directly after Main, at most one, for something people
	// look for next to the main action. It follows MainWhen like Main, and on phones stands first in the
	// page's menu instead of beside Main.
	Second *widgets.Action
	// MainWhen shows the main action only while it is true, for example while the member may edit.
	MainWhen rx.Getter[bool]
	// More are the other actions of the page, shown in a menu.
	More []widgets.MenuEntry
	// MoreFn is used instead of More when the menu depends on data.
	MoreFn rx.Getter[[]widgets.MenuEntry]
	OnMore func(id string)
	// Keys are the keys of the page and what they do, such as KeyAdd. They rest while somebody types.
	// A listener that stands in the h.Fragment around a page is lost in the browser
	// (monstercameron/GoWebFrameWerks#241).
	Keys map[string]func()
	// ViewOnly tells a read-only member so, in one line.
	ViewOnly rx.Getter[bool]
	// Opening returns nil until it is known. Nil leaves the opening out for good.
	Opening rx.Getter[*Opening]
	// Step names the step a page of several steps is at, and is empty until it is known. When it
	// changes, the focus goes to the answer.
	Step rx.Getter[string]
	Body func(context.Context) h.Node
	// Tabs are parts of the page that each answer a question of their own, such as cash and retirement.
	// They stand below the title, and Opening stands in the panel of the open one. They take the place of
	// Body. A page with one answer for all of its tabs puts Tabs into its body instead.
	Tabs *widgets.TabsOpts
	// TabsWhen, when set with Tabs, shows Tabs while true and falls back to Body otherwise.
	TabsWhen rx.Getter[bool]
	// Dock stays in sight on a phone, for a page that is longer than the screen and ends with one button.
	// Its button takes the place of Main.
	Dock *DockOpts
	// Drop lets people drop files anywhere on the page.
	Drop *DropOpts
	// Topics makes the page an index beside one of its topics. It takes the place of Body.
	Topics *TopicsOpts
}

// roomyHead is a window with the menu beside the page. There the title stands in the bar of the app, so that
// the scope and the buttons have one line for themselves.
var roomyHead = "(min-width: " + ds.Value("--fw-bp-split") + ")"

var (
	// A column and not a grid: in a grid nothing could stay in sight longer than its own line.
	pageStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; gap: var(--fw-space-lg); padding-block-end: var(--fw-space-lg)"))
	}}
	// The head has two sides. What the page is looking at follows the title, and what can be done stands
	// at the end of the line. All of it is one control high. Two lines in the ink of the area close it, as
	// at the head of a ledger page.
	headStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm) var(--fw-space-md); box-sizing: content-box; min-block-size: var(--fw-control-icon); padding-block-end: var(--fw-space-sm); border-block-end: "+titleLine),
			css.Media(ds.Coarse, css.Decls("min-block-size: max(var(--fw-control-icon), var(--fw-touch-target))")),
			css.Media(ds.BelowMD, css.Decls("column-gap: var(--fw-space-sm)")),
			css.AttrSel(`[data-opening-head="true"]`, css.Decls("box-sizing: border-box; align-items: start; max-inline-size: 100%; min-inline-size: 0; column-gap: var(--fw-space-lg)")),
		)
	}}
	// headLeadStyle gives the opening answer enough width beside the actions before wrapping them below.
	headLeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 1 min(100%, var(--fw-size-panel)); min-width: 0; box-sizing: content-box; min-block-size: var(--held, 0px)"))
	}}
	// headSubRowStyle places scope filters and quiet opening links in one calm row below the answer.
	headSubRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 0 100%; min-width: 0; display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-md)"))
	}}
	// Below the title the scope has a line of its own. Beside it, it breaks before the buttons do.
	scopeStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 1 100%; display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-sm); min-width: 0"), css.Media(roomyHead, css.Decls("flex-basis: var(--fw-size-col-form)")))
	}}
	// Inside headSubRowStyle the scope sits compactly beside the opening links.
	openingScopeStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 0 1 auto; display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-sm); min-width: 0"))
	}}
	actionsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("flex: none; max-width: 100%; display: flex; align-items: center; gap: var(--fw-space-xs); margin-inline-start: auto"),
			css.AttrSel(`[data-unified="true"]`, css.Decls("margin-block-start: "+leadControlOffset)),
		)
	}}
	// A title asks for as much room as two lines of it take. On a phone the buttons go below it when they
	// would leave it less. A line of its own is as high as one with buttons, so that every title is in the
	// same place.
	titleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: baseline; gap: var(--fw-space-xs); flex: 1 1 min(100%, calc(var(--letters, 0) * 0.3em)); min-width: min(100%, min-content); max-width: 100%; overflow-wrap: anywhere; white-space: var(--breaks, normal); margin: 0; padding-block: max(0px, (var(--fw-control-icon) - 1lh) / 2); font-family: var(--fw-font-display); font-size: var(--fw-text-xl); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); color: var(--fw-fg-soft)"), css.Media(roomyHead, css.Decls("flex: 0 1 auto")), ds.FocusRing)
	}}
	// The sign does not make the line higher. On most phones the title needs its room, so that the
	// buttons stay on its line.
	titleSign = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: none; margin-block: -0.25em; translate: 0 0.15em"), css.Media("(max-width: 26rem)", css.Decls("display: none")))
	}}
	noteStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; max-width: 70ch; color: var(--fw-muted)"))
	}}
)

// Page is the frame of every page: title, scope and main action, then the answer, then what needs
// attention, then the body.
func Page(ctx context.Context, o PageOpts) h.Node {
	arrive(ctx)
	trackPageScroll()
	title := o.Title.Getter(ctx)
	rt := Use(ctx)
	pageHold := &h.ElRef{}
	items := []h.Item{
		pageStyle.Sheet(), h.Data("page", ""),
		h.Div(keyHoldStyle.Sheet(), h.Ref(pageHold), h.TabIndex(-1), h.Data("key-hold", ""), h.Aria("hidden", "true")),
		h.OnDocument("keydown", func(e h.Event) {
			if !stopHeldEnter(e, pageHold) && !rt.keyPresses.stops(e, pageHold) {
				rt.keys.onKeyDown(ctx, e)
			}
		}, h.Capture()),
		h.OnDocument("pointerdown", func(h.Event) { rt.keys.disarm() }, h.Capture()),
		rt.presses.listen(pageHold),
	}
	items = append(items, pageShortcuts(ctx, rt, o.Keys, pageHold)...)
	if o.Topics != nil {
		topics := newTopics(ctx, *o.Topics, title)
		title, o.Body = topics.title(ctx), topics.draw
		items = append(items, topics.back(ctx))
		if get := o.Opening; get != nil {
			o.Opening = func(t *rx.Track) *Opening {
				if topics.alone(t) {
					return nil
				}
				return get(t)
			}
		}
	}
	if o.Opening != nil {
		o.Opening = memoOpening(ctx, o.Opening)
	}
	unified := o.Opening != nil && o.Tabs == nil
	roomy := rx.Getter[bool](rx.Const(false))
	if o.Scope != nil || unified {
		roomy = observers.MatchMedia(ctx, roomyHead)
	}
	items = append(items, head.BindTitle(title), pageHead(ctx, o, title, unified, roomy))
	if o.Step != nil {
		items = append(items, leadToStep(ctx, o.Step))
	}
	if o.ViewOnly != nil {
		items = append(items, h.If(o.ViewOnly, func(ctx context.Context) h.Node {
			return h.P(noteStyle.Sheet(), WhyViewOnly(ctx).Node(ctx))
		}))
	}
	if o.Tabs != nil {
		pageTabs(&o)
	}
	if unified {
		now := func(t *rx.Track) Opening { return newest(o.Opening(t)) }
		items = append(items,
			h.If(roomy, func(ctx context.Context) h.Node { return openingAttention(ctx, now) }),
			h.If(func(t *rx.Track) bool { return !roomy(t) }, func(ctx context.Context) h.Node { return opening(ctx, o.Opening) }),
		)
	} else if o.Opening != nil {
		items = append(items, opening(ctx, o.Opening))
	}
	if o.Drop != nil {
		items = append(items, dropFiles(ctx, *o.Drop))
	}
	if o.Body != nil {
		items = append(items, o.Body(ctx))
	}
	if o.Dock != nil {
		items = append(items, dock(ctx, *o.Dock)...)
	}
	return h.Div(items...)
}

// pageShortcuts wires single-key page actions and arms focus hold when KeyAdd navigates to a new drawer.
func pageShortcuts(ctx context.Context, rt *Runtime, keys map[string]func(), hold *h.ElRef) []h.Item {
	var out []h.Item
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		key := key
		fn := keys[key]
		out = append(out, SingleKeyShortcut(ctx, key, func(h.Event) {
			rc := router.From(ctx)
			var before string
			if key == KeyAdd && rc != nil {
				loc := rc.Location(rx.Untracked())
				before = loc.Path + "?" + loc.RawQuery
			}
			fn()
			if key == KeyAdd && rc != nil {
				loc := rc.Location(rx.Untracked())
				if loc.Path+"?"+loc.RawQuery != before {
					rt.keys.arm(ctx, hold)
				}
			}
		}, h.SkipEditable()))
	}
	return out
}

// pageTabs wraps o.Body in the page's tabs, gated by o.TabsWhen when provided.
func pageTabs(o *PageOpts) {
	tabs := tabbed(*o.Tabs, o.Opening)
	if o.TabsWhen == nil {
		o.Body, o.Opening = tabs, nil
		return
	}
	body := o.Body
	o.Opening = nil
	o.Body = func(ctx context.Context) h.Node {
		return h.IfElse(o.TabsWhen, tabs, func(ctx context.Context) h.Node {
			if body == nil {
				return h.Fragment()
			}
			return body(ctx)
		})
	}
}

// tabbed draws the tabs of a page, with the answer in each panel.
func tabbed(o widgets.TabsOpts, get rx.Getter[*Opening]) func(context.Context) h.Node {
	o.Tabs = slices.Clone(o.Tabs)
	for i, tab := range o.Tabs {
		o.Tabs[i].Body = func(ctx context.Context) h.Node {
			items := []h.Item{pageStyle.Sheet()}
			if get != nil {
				items = append(items, opening(ctx, get))
			}
			return h.Div(append(items, tab.Body(ctx))...)
		}
	}
	return func(ctx context.Context) h.Node { return Tabs(ctx, o) }
}

// WhyViewOnly says why somebody can look at a page and not change it: it is their role, or nobody
// knows who they are because that could not be read.
func WhyViewOnly(ctx context.Context) kit.Text {
	runtime := Use(ctx)
	if why := runtime.Kernel.Actor().Refusal(); errors.Is(why, kernel.ErrUnread) {
		return kit.Lit(runtime.Problem(why))
	}
	return kit.Msg("web.viewOnly")
}

// titleRoom is how many letters two lines of a title hold. A single word asks for none: it is never
// narrower than itself, and a guess that is a little too wide would send the buttons to a second line.
func titleRoom(title string) int {
	if !strings.Contains(title, " ") {
		return 0
	}
	return utf8.RuneCountInString(title)
}

// titleBreaks keeps a short title of one word on one line, because "To-do" would break at its hyphen.
func titleBreaks(title string) string {
	if !strings.Contains(title, " ") && utf8.RuneCountInString(title) <= 20 {
		return "nowrap"
	}
	return "normal"
}

// pageSign stands before the title, as before the entry of the page in the menu.
func pageSign(ctx context.Context) h.Node {
	path := visitOf(ctx).path
	if _, ok := signOf(path); !ok || path == "" {
		return h.Fragment()
	}
	return h.Span(titleSign.Sheet(), h.Aria("hidden", "true"), drawSign(ctx, path, glyph.OnLoad))
}

func pageHead(ctx context.Context, o PageOpts, title rx.Getter[string], unified bool, roomy rx.Getter[bool]) h.Node {
	items := []h.Item{headStyle.Sheet(), h.H1(titleStyle.Sheet(), h.ID(kit.Common{}.ElementID(ctx, "title")), h.TabIndex(-1),
		css.BindProp("--letters", func(t *rx.Track) string { return strconv.Itoa(titleRoom(title(t))) }),
		css.BindProp("--breaks", func(t *rx.Track) string { return titleBreaks(title(t)) }), pageSign(ctx), h.Span(h.Data("title-text", ""), h.Text(title)))}
	if unified {
		items = append(items,
			h.BindAttr("data-opening-head", func(t *rx.Track) string { return strconv.FormatBool(roomy(t)) }),
			h.If(roomy, func(ctx context.Context) h.Node { return unifiedHeadParts(ctx, o) }),
			h.If(func(t *rx.Track) bool { return !roomy(t) }, func(ctx context.Context) h.Node { return classicHeadParts(ctx, o, rx.Const(false)) }),
		)
		return h.Header(items...)
	}
	// With little room the title shares its line with the buttons, and the scope comes below them.
	return h.Header(append(items, classicHeadParts(ctx, o, roomy))...)
}

func unifiedHeadParts(ctx context.Context, o PageOpts) h.Node {
	now := func(t *rx.Track) Opening { return newest(o.Opening(t)) }
	lead, room := []h.Item{headLeadStyle.Sheet()}, rx.Const(0.0)
	if o.Scope != nil {
		kept := newAnswerRoom(ctx, now)
		lead, room = append(lead, kept.items()...), kept.room.Get
	}
	items := []h.Item{openingHeadLead(ctx, now, room, lead...)}
	if actions := pageActions(ctx, o); len(actions) > 0 {
		items = append(items, h.Div(append(actions, actionsStyle.Sheet(), h.Data("actions", ""), h.Data("unified", "true"))...))
	}
	if o.Scope != nil {
		items = append(items, h.Div(headSubRowStyle.Sheet(), h.Data("subrow", ""),
			h.Div(openingScopeStyle.Sheet(), h.Data("scope", ""), o.Scope(ctx)),
			openingLinks(ctx, now)))
	} else {
		items = append(items, h.If(func(t *rx.Track) bool { return len(now(t).Links) > 0 }, func(ctx context.Context) h.Node {
			return h.Div(headSubRowStyle.Sheet(), h.Data("subrow", ""), openingLinks(ctx, now))
		}))
	}
	return h.Fragment(items...)
}

func classicHeadParts(ctx context.Context, o PageOpts, beside rx.Getter[bool]) h.Node {
	scope := func(ctx context.Context) h.Node { return h.Div(scopeStyle.Sheet(), h.Data("scope", ""), o.Scope(ctx)) }
	var items []h.Item
	if o.Scope != nil {
		items = append(items, h.If(beside, scope))
	}
	if actions := pageActions(ctx, o); len(actions) > 0 {
		items = append(items, h.Div(append(actions, actionsStyle.Sheet(), h.Data("actions", ""))...))
	}
	if o.Scope != nil {
		items = append(items, h.If(func(t *rx.Track) bool { return !beside(t) }, scope))
	}
	return h.Fragment(items...)
}

// pageActions are the main action, an optional second action, and the menu of the page, which comes last.
func pageActions(ctx context.Context, o PageOpts) []h.Item {
	var items []h.Item
	entries := o.MoreFn
	if entries == nil && len(o.More) > 0 {
		entries = rx.Const(o.More)
	}
	var phone rx.Getter[bool]
	if o.Second != nil {
		phone = observers.MatchMedia(ctx, ds.BelowMD)
		shown := o.MainWhen
		if shown == nil {
			shown = rx.Const(true)
		}
		base, entry := entries, secondEntry(ctx, *o.Second)
		entries = func(t *rx.Track) []widgets.MenuEntry {
			var list []widgets.MenuEntry
			if base != nil {
				list = base(t)
			}
			if !phone(t) || !shown(t) || hasEntry(list, entry.ID) {
				return list
			}
			return append([]widgets.MenuEntry{entry}, list...)
		}
	}
	if o.Main != nil {
		button := func(ctx context.Context) h.Node { return mainButton(ctx, *o.Main) }
		if o.MainWhen != nil {
			items = append(items, h.If(o.MainWhen, button))
		} else {
			items = append(items, button(ctx))
		}
	}
	if o.Second != nil {
		second := *o.Second
		items = append(items, h.If(func(t *rx.Track) bool {
			return !phone(t) && (o.MainWhen == nil || o.MainWhen(t))
		}, func(ctx context.Context) h.Node { return secondButton(ctx, second) }))
	}
	if entries != nil {
		items = append(items, moreMenu(entries, o.OnMore))
	}
	return items
}

func secondButton(ctx context.Context, action widgets.Action) h.Node {
	if action.Variant == kit.Primary {
		action.Variant = kit.Outline
	}
	return mainButton(ctx, action)
}

func secondEntry(ctx context.Context, action widgets.Action) widgets.MenuEntry {
	onSelect := action.OnClick
	if action.Href != "" {
		href, before, rc := action.Href, action.OnClick, router.From(ctx)
		onSelect = func() {
			if before != nil {
				before()
			}
			goTo(rc, href)
		}
	}
	return widgets.MenuEntry{ID: action.ID, Label: action.Label, Disabled: action.Disabled, OnSelect: onSelect}
}

func hasEntry(list []widgets.MenuEntry, id string) bool {
	return id != "" && slices.ContainsFunc(list, func(e widgets.MenuEntry) bool { return e.ID == id })
}

func mainButton(ctx context.Context, action widgets.Action) h.Node {
	action = opens(ctx, action)
	return Button(ctx, kit.ButtonOpts{
		Label: action.Label, Icon: action.Icon, Leading: action.Leading, Variant: action.Variant, Href: action.Href, Busy: action.Busy, OnClick: action.OnClick,
		Common: kit.Common{ID: action.ID, Disabled: action.Disabled, Attrs: append([]h.Item{onScreen()}, action.Attrs...)},
	})
}

// moreMenu is there while it has entries.
func moreMenu(entries rx.Getter[[]widgets.MenuEntry], choose func(id string)) h.Node {
	menu := holdShape(func(t *rx.Track) string { return entriesShape(entries(t)) })
	return h.Key(menu.get, func(ctx context.Context, shape string) h.Node {
		if shape == "" {
			return h.Fragment()
		}
		return Menu(ctx, widgets.MenuOpts{
			Common: kit.Common{Attrs: []h.Item{onScreen()}}, Label: kit.Msg("web.more"), Items: liveEntries(ctx, entries), OnSelect: choose,
			IconOnly: true, Leading: IconDots.Draw, Variant: kit.Outline, Placement: a11y.BottomEnd,
			OnOpenChange: menu.open.Set,
		})
	})
}
