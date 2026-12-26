// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Switch is for a record that is on or off, at the right edge of its row and in place of Actions.
// Label names it. Like a Tick it shows what the data says.
type Switch struct {
	On    bool
	Label string
	Set   func(on bool)
}

func rowSwitch(ctx context.Context, item rx.Read[Row]) h.Node {
	now := func(t *rx.Track) Switch { return newest(item.Get(t).Switch) }
	on, change := follow(ctx, func(t *rx.Track) bool { return now(t).On }, func(want bool) {
		if set := now(rx.Untracked()).Set; set != nil {
			set(want)
		}
	})
	return kit.Switch(ctx, kit.SwitchOpts{
		Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Fn(func(t *rx.Track) string { return now(t).Label }), Attrs: []h.Item{h.Data(controlKey, "switch")}},
		On:     on, OnChange: change,
	})
}

// follow makes a control show what the data says. A press asks for the change, and when that is
// refused the control has not moved.
func follow(ctx context.Context, now rx.Getter[bool], ask func(want bool)) (shown *rx.Signal[bool], change func(bool)) {
	shown = rx.New(now(rx.Untracked()))
	rx.WatchSync(ctx, func(t *rx.Track) { shown.Set(now(t)) })
	return shown, func(want bool) {
		shown.Set(now(rx.Untracked()))
		ask(want)
	}
}

// RowKeys are letters that do something to the record whose title has the focus, for the title
// links of a DataTable. Rows has RowsOpts.Keys. Say in the help of the page which ones there are.
func RowKeys(ctx context.Context, id string, keys map[string]func(id string)) h.Item {
	enabled := SingleKeysEnabled(ctx)
	return h.OnKeyDown(func(e h.Event) {
		if !enabled(rx.Untracked()) {
			return
		}
		pressKey(e, id, keys)
	})
}

// pressKey reports whether e was one of the letters. With a modifier it belongs to the browser.
func pressKey(e h.Event, id string, keys map[string]func(id string)) bool {
	do := keys[e.Key()]
	if do == nil || e.CtrlKey() || e.MetaKey() || e.AltKey() || e.Repeat() {
		return false
	}
	e.PreventDefault()
	e.StopPropagation() // the same letter may do something to the whole page
	do(id)
	return true
}
