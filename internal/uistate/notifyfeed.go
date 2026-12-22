// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/notificationview"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

// notifyBrowserKey holds "1" when the person wants notifications of the browser.
const notifyBrowserKey = "cashflux:notify:browser"

// FeedItem is one stored alert. Pages use internal/kernel/notifications instead.
type FeedItem = notifyfeed.Item

// UseNotifyFilter is the severity chosen on the Notifications page ("" for all). It is
// remembered while the app is open.
func UseNotifyFilter() state.Atom[string] { return state.UseAtom("notify:filter", "") }

// UseNotifyMemberFilter is the member chosen on the Notifications page ("" for everyone).
func UseNotifyMemberFilter() state.Atom[string] { return state.UseAtom("notify:member", "") }

// NotifyFeed gives the dashboard's catch-up card the stored alerts until it reads them from the
// kernel.
type NotifyFeed struct{ items []FeedItem }

// Get returns the alerts, newest first.
func (f NotifyFeed) Get() []FeedItem { return f.items }

// UseNotifyFeed returns the stored alerts and redraws the caller when data changes.
func UseNotifyFeed() NotifyFeed {
	_ = UseDataRevision().Get()
	var items []FeedItem
	if err := json.Unmarshal([]byte(kvGet("cashflux:notify:feed")), &items); err != nil {
		return NotifyFeed{}
	}
	return NotifyFeed{items: items}
}

// VisibleFeed returns the alerts that are not snoozed at now, in Unix seconds.
func VisibleFeed(items []FeedItem, now int64) []FeedItem { return notificationview.Visible(items, now) }

// NewSinceLastSeen returns the alerts raised after lastSeen, in Unix seconds.
func NewSinceLastSeen(items []FeedItem, lastSeen int64) []FeedItem {
	var out []FeedItem
	for _, item := range items {
		if item.At > lastSeen {
			out = append(out, item)
		}
	}
	return out
}

// LoadNotifyLastSeen returns when the alerts were last looked at, in Unix seconds, or zero.
func LoadNotifyLastSeen() int64 {
	seconds, err := strconv.ParseInt(KVGet("cashflux:notify:lastSeen"), 10, 64)
	if err != nil {
		return 0
	}
	return seconds
}

// BrowserNotifyEnabled reports whether the person wants notifications of the browser.
func BrowserNotifyEnabled() bool { return SettingKVGet(notifyBrowserKey) == "1" }

// SetBrowserNotifyEnabled stores whether the person wants notifications of the browser.
func SetBrowserNotifyEnabled(on bool) {
	val := "0"
	if on {
		val = "1"
	}
	SettingKVSet(notifyBrowserKey, val)
}

// ResolveText returns a text in the person's language, or as it was written when its key is
// unknown.
func ResolveText(t copytext.Text) string {
	return t.Resolve(func(key string, args ...any) string {
		if got := T(key, args...); got != "" && got != key {
			return got
		}
		return t.Fallback
	})
}
