// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// staysHere reports whether an href only changes the query of the page it is on, like "?open=food".
func staysHere(href string) bool { return strings.HasPrefix(href, "?") }

// addressOf completes such an href with the path the page is at and with the rest of its query, so
// that opening a record keeps the month and the filters. The router itself reads "?open=food" as
// a query on the home page.
func addressOf(at router.Location, href string) string {
	if !staysHere(href) {
		return href
	}
	if key, ok := canonicalSingleQuery(href[1:]); ok {
		if at.RawQuery == "" {
			return at.Path + href
		}
		if curKey, curOK := canonicalSingleQuery(at.RawQuery); curOK && curKey == key {
			return at.Path + href
		}
	}
	query, _ := url.ParseQuery(at.RawQuery)
	changes, _ := url.ParseQuery(href[1:])
	for name, values := range changes {
		query[name] = values
	}
	return at.Path + "?" + query.Encode()
}

// canonicalSingleQuery reports whether raw is a single canonical "key=value" query pair whose
// url.Values.Encode output is identical to raw.
func canonicalSingleQuery(raw string) (string, bool) {
	eq := strings.IndexByte(raw, '=')
	if eq <= 0 {
		return "", false
	}
	key, val := raw[:eq], raw[eq+1:]
	if !isCanonicalQueryPart(key) || !isCanonicalQueryPart(val) {
		return "", false
	}
	return key, true
}

func isCanonicalQueryPart(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~', c == '+':
		default:
			return false
		}
	}
	return true
}

// goTo follows an href. A record opens over the page it is on, which therefore keeps its scroll
// position, also where the href names that page in full, like "/transactions?open=food".
func goTo(rc *router.Context, href string) {
	at := rc.Location(rx.Untracked())
	to := addressOf(at, href)
	rc.Navigate(to, router.WithScroll(!samePage(at, to)))
}

// samePage reports whether an address names the page a person is at, whatever its query says.
func samePage(at router.Location, to string) bool {
	path, _, _ := strings.Cut(to, "?")
	return path == at.Path
}

// CloseDrawer removes the given query keys (defaulting to OpenKey) from the current address and
// replaces the history entry without scrolling, so closing or cancelling a drawer does not push a
// duplicate entry that makes Back reopen it.
func CloseDrawer(rc *router.Context, keys ...string) {
	if len(keys) == 0 {
		keys = []string{OpenKey}
	}
	at := rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range keys {
		query.Del(key)
	}
	rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}

// link is an anchor whose address follows the page it is on. Unlike router.Link it does not say
// aria-current: a record of this page is not this page.
func link(ctx context.Context, href rx.Getter[string], items ...h.Item) h.Node {
	rc := router.From(ctx)
	return h.A(append(items,
		h.BindAttr("href", func(t *rx.Track) string {
			to := href(t)
			if !staysHere(to) {
				return to
			}
			return addressOf(rc.Location(t), to)
		}),
		h.OnClick(func(e h.Event) {
			to := href(rx.Untracked())
			if e.DefaultPrevented() || !plainPress(e) || !(staysHere(to) || strings.HasPrefix(to, "/")) {
				return
			}
			e.PreventDefault()
			goTo(rc, to)
		}))...)
}

// plainPress reports that a link was pressed to follow it here, and not in a new tab.
func plainPress(e h.Event) bool {
	return e.Button() == 0 && !e.CtrlKey() && !e.MetaKey() && !e.ShiftKey() && !e.AltKey()
}

// opens turns an action whose href stays on the page into one that works: kit.Button would load
// the whole app again.
func opens(ctx context.Context, action widgets.Action) widgets.Action {
	if !staysHere(action.Href) {
		return action
	}
	href, before, rc := action.Href, action.OnClick, router.From(ctx)
	action.Href = ""
	action.OnClick = func() {
		if before != nil {
			before()
		}
		goTo(rc, href)
	}
	return action
}

// SetWord changes what a page shows, in its address. The new address takes the place of the one before, so that
// Back leaves the page instead of walking through every change.
func SetWord(rc *router.Context, key, value string) {
	rc.SetQuery(key, value, router.WithReplace(), router.WithScroll(false))
}
