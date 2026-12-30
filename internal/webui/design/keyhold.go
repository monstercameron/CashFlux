// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

const (
	keyHoldTimeout   = 5 * time.Second
	keyCancelTimeout = 2 * time.Second
)

var (
	// keyHoldStyle is an invisible, neutral focus target used while a form drawer is loading after n.
	keyHoldStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: fixed; inline-size: 1px; block-size: 1px; opacity: 0; pointer-events: none; outline: none"))
	}}
	// drawerHoldStyle keeps the neutral drawer body holder free of a stray focus outline while
	// focus waits for the first form field.
	drawerHoldStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("outline: none"))
	}}
)

// listen attaches document keydown and pointerdown listeners while a drawer is open.
func (k *keyHold) listen(ctx context.Context) h.Node {
	return h.Span(
		h.OnDocument("keydown", func(e h.Event) { k.onKeyDown(ctx, e) }, h.Capture()),
		h.OnDocument("pointerdown", func(h.Event) { k.disarm() }, h.Capture()),
	)
}

// keyHold preserves keys typed right after opening a new form (before its fields are ready), keeps
// Space and Enter neutral until the first field receives focus, and honours Escape/Tab pressed in
// that gap.
type keyHold struct {
	mu         sync.Mutex
	active     bool
	cancelled  bool
	tabDir     int
	buf        []rune
	root       *h.ElRef
	stopTimer  func()
	stopCancel func()
}

func (k *keyHold) arm(ctx context.Context, holdEl *h.ElRef) {
	if k == nil {
		return
	}
	// If the shortcut already moved focus straight into an editable control (e.g. Assistant's
	// question box), do not intercept typing.
	if holdEl != nil && holdEl.IsConnected() {
		if body := holdEl.Closest("body"); body != nil && body.IsConnected() {
			if focused := body.Find(":focus"); focused != nil && focused.IsConnected() && focused.Closest("input, textarea, select").IsConnected() {
				return
			}
		}
	}
	k.mu.Lock()
	k.active = true
	k.cancelled = false
	k.tabDir = 0
	k.buf = nil
	k.root = holdEl
	if k.stopTimer != nil {
		k.stopTimer()
		k.stopTimer = nil
	}
	if k.stopCancel != nil {
		k.stopCancel()
		k.stopCancel = nil
	}
	if ctx != nil {
		if _, ok := rx.OwnerFromContext(ctx); ok {
			k.stopTimer = rx.After(ctx, keyHoldTimeout, k.disarm)
		}
	}
	k.mu.Unlock()
	if holdEl != nil && holdEl.IsConnected() {
		holdEl.Focus()
	}
}

func (k *keyHold) armIfIdle(ctx context.Context, root *h.ElRef) {
	if k == nil {
		return
	}
	k.mu.Lock()
	if k.active {
		if root != nil {
			k.root = root
		}
		k.mu.Unlock()
		return
	}
	k.active = true
	k.cancelled = false
	k.tabDir = 0
	k.buf = nil
	k.root = root
	if k.stopTimer != nil {
		k.stopTimer()
		k.stopTimer = nil
	}
	if ctx != nil {
		if _, ok := rx.OwnerFromContext(ctx); ok {
			k.stopTimer = rx.After(ctx, keyHoldTimeout, k.disarm)
		}
	}
	k.mu.Unlock()
}

func (k *keyHold) disarm() {
	if k == nil {
		return
	}
	k.mu.Lock()
	k.active = false
	k.tabDir = 0
	k.buf = nil
	if k.stopTimer != nil {
		k.stopTimer()
		k.stopTimer = nil
	}
	k.mu.Unlock()
}

func (k *keyHold) takeCancelled() bool {
	if k == nil {
		return false
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	was := k.cancelled
	k.cancelled = false
	if k.stopCancel != nil {
		k.stopCancel()
		k.stopCancel = nil
	}
	return was
}

func (k *keyHold) onKeyDown(ctx context.Context, e h.Event) {
	if k == nil || e.DefaultPrevented() {
		return
	}
	k.mu.Lock()
	if !k.active {
		k.mu.Unlock()
		return
	}
	root := k.root
	k.mu.Unlock()

	var body *h.ElRef
	if root != nil && root.IsConnected() {
		body = root.Closest("body")
	}
	// If focus has already reached an editable control inside an open dialog, let keys flow straight
	// to the field and stop intercepting.
	if body != nil && body.IsConnected() {
		if focused := body.Find(":focus"); focused != nil && focused.IsConnected() &&
			focused.Closest(`[role="dialog"]`).IsConnected() &&
			focused.Closest("input, textarea, select").IsConnected() {
			k.disarm()
			return
		}
	}

	key := e.Key()
	switch key {
	case "Escape":
		k.onEscape(ctx, body, e)
		return
	case "Enter":
		e.PreventDefault()
		e.StopPropagation()
		return
	case " ":
		k.mu.Lock()
		if len(k.buf) > 0 {
			k.buf = append(k.buf, ' ')
		}
		k.mu.Unlock()
		e.PreventDefault()
		e.StopPropagation()
		return
	case "Tab":
		dir := 1
		if e.ShiftKey() {
			dir = -1
		}
		k.mu.Lock()
		k.tabDir = dir
		k.mu.Unlock()
		e.PreventDefault()
		e.StopPropagation()
		return
	case "Backspace":
		k.mu.Lock()
		if len(k.buf) > 0 {
			k.buf = k.buf[:len(k.buf)-1]
		}
		k.mu.Unlock()
		e.PreventDefault()
		e.StopPropagation()
		return
	}

	if e.CtrlKey() || e.MetaKey() || e.AltKey() {
		return
	}
	if runes := []rune(key); len(runes) == 1 {
		k.mu.Lock()
		k.buf = append(k.buf, runes[0])
		k.mu.Unlock()
		e.PreventDefault()
		e.StopPropagation()
	}
}

func (k *keyHold) onEscape(ctx context.Context, body *h.ElRef, e h.Event) {
	if body != nil && body.IsConnected() && body.Find(`[role="dialog"]`).IsConnected() {
		k.disarm()
		return // let the dialog's Escape handler close it
	}
	k.mu.Lock()
	k.active = false
	k.cancelled = true
	k.tabDir = 0
	k.buf = nil
	if k.stopTimer != nil {
		k.stopTimer()
		k.stopTimer = nil
	}
	if k.stopCancel != nil {
		k.stopCancel()
		k.stopCancel = nil
	}
	if ctx != nil {
		if _, ok := rx.OwnerFromContext(ctx); ok {
			k.stopCancel = rx.After(ctx, keyCancelTimeout, func() {
				k.mu.Lock()
				k.cancelled = false
				k.stopCancel = nil
				k.mu.Unlock()
			})
		}
	}
	k.mu.Unlock()
	e.PreventDefault()
	e.StopPropagation()
}

// deliver focuses field, replays any keys buffered while the form loaded, and applies any pending
// Tab navigation inside the drawer.
func (k *keyHold) deliver(field *h.ElRef) {
	if field == nil || !field.IsConnected() {
		k.disarm()
		return
	}
	field.Focus()
	if k == nil {
		return
	}
	k.mu.Lock()
	text := string(k.buf)
	tabDir := k.tabDir
	k.active = false
	k.tabDir = 0
	k.buf = nil
	if k.stopTimer != nil {
		k.stopTimer()
		k.stopTimer = nil
	}
	k.mu.Unlock()

	if text != "" {
		field.ReplaceSelection(text)
	}
	if tabDir != 0 {
		if drawer := field.Closest(`[role="dialog"]`); drawer != nil && drawer.IsConnected() {
			all := stops(drawer)
			if len(all) > 1 {
				at := -1
				for i, el := range all {
					if hasFocus(el) {
						at = i
						break
					}
				}
				if at >= 0 {
					next := (at + tabDir + len(all)) % len(all)
					all[next].Focus()
				}
			}
		}
	}
}

// formDrawerWords are ?open= values that open a form or interactive tool rather than a read-only
// record drawer.
var formDrawerWords = map[string]bool{
	OpenNew:        true,
	"adjust":       true,
	"arrange":      true,
	"aside":        true,
	"balances":     true,
	"banks":        true,
	"categories":   true,
	"change":       true,
	"checklist":    true,
	"checklists":   true,
	"classes":      true,
	"close":        true,
	"combine":      true,
	"confirm":      true,
	"dates":        true,
	"day":          true,
	"estimate":     true,
	"everyday":     true,
	"groups":       true,
	"icons":        true,
	"import":       true,
	"import-smart": true,
	"keep":         true,
	"leftovers":    true,
	"line":         true,
	"merge":        true,
	"order":        true,
	"plan":         true,
	"points":       true,
	"round-ups":    true,
	"roundups":     true,
	"rules":        true,
	"saving":       true,
	"settings":     true,
	"spare":        true,
	"taxes":        true,
	"templates":    true,
	"tiles":        true,
	"transfer":     true,
	"transfers":    true,
	"unused":       true,
}

// deferRecordBody reports whether a drawer should wait for AfterFirstPaint before mounting its body.
// Only read-only record drawers wait; form drawers draw immediately with their fields so typed keys
// are never lost and Space cannot hit Close.
func deferRecordBody(id, key string) bool {
	if id != recordID || key == "" {
		return false
	}
	if strings.Contains(key, "=") {
		q, err := url.ParseQuery(key)
		if err != nil {
			return false
		}
		openVal := q.Get(OpenKey)
		if openVal == "" {
			return false // edit=..., pay=..., cover=..., confirm=..., match=..., etc.
		}
		return !formDrawerWords[openVal]
	}
	if verb, val, ok := strings.Cut(key, " "); ok {
		if verb != OpenKey {
			return false // edit ..., pay ..., split ..., categorize ..., step ..., etc.
		}
		return !formDrawerWords[val]
	}
	if formDrawerWords[key] {
		return false
	}
	for _, prefix := range []string{"edit", "send", "file", "account", "add"} {
		if strings.HasPrefix(key, prefix) {
			return false
		}
	}
	return true
}
