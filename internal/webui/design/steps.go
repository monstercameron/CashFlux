// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// steps is what a person did in a form so far, to go back and forward in.
type steps struct {
	draft
	made *rx.Signal[[]any]
	at   *rx.Signal[int]
}

func newSteps(d draft) *steps {
	return &steps{draft: d, made: rx.NewEqual([]any{d.peek()}, nil), at: rx.New(0)}
}

// keep makes a step of what changed since the last one. What was undone before is then gone.
func (s *steps) keep() {
	now, made, at := s.peek(), s.made.Peek(), s.at.Peek()
	if s.same(now, made[at]) {
		return
	}
	s.made.Set(append(made[:at+1:at+1], now))
	s.at.Set(at + 1)
}

func (s *steps) move(by int) {
	s.keep()
	made, at := s.made.Peek(), s.at.Peek()+by
	if at < 0 || at >= len(made) {
		return
	}
	s.put(made[at])
	s.at.Set(at)
}

// typed says that something in the field with the focus is not a step yet. It can be undone too.
func (s *steps) typed(t *rx.Track) bool {
	s.changed(t)
	return !s.same(s.peek(), s.made.Get(t)[s.at.Get(t)])
}

// canMove says whether there is a step back, or forward.
func (s *steps) canMove(t *rx.Track, by int) bool {
	if by < 0 {
		return s.typed(t) || s.at.Get(t) > 0
	}
	return !s.typed(t) && s.at.Get(t) < len(s.made.Get(t))-1
}

// takes says whether a key moves. While somebody types in a field, the browser takes back what they
// typed there.
func (s *steps) takes(by int, inField bool) bool {
	return s.canMove(rx.Untracked(), by) && !(inField && s.typed(rx.Untracked()))
}

// keys moves with Ctrl+Z, and with Ctrl+Shift+Z or Ctrl+Y, on a Mac with the Command key.
func (s *steps) keys(e h.Event) {
	if (!e.CtrlKey() && !e.MetaKey()) || e.AltKey() || e.IsComposing() {
		return
	}
	by := 0
	switch key := strings.ToLower(e.Key()); {
	case key == "z" && !e.ShiftKey():
		by = -1
	case key == "z", key == "y" && !e.ShiftKey():
		by = 1
	default:
		return
	}
	if s.takes(by, e.TargetEditable()) {
		s.move(by)
		e.PreventDefault()
	}
}

func (s *steps) buttons(ctx context.Context) h.Node {
	button := func(id, label, keys string, by int) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: id, Size: kit.SizeSm, Attrs: []h.Item{h.Aria("keyshortcuts", keys)}, Disabled: func(t *rx.Track) bool { return !s.canMove(t, by) }},
			Label:  kit.Msg(label), Variant: kit.Ghost, OnClick: func() { s.move(by) },
		})
	}
	return h.Div(buttonsStyle.Sheet(),
		button("form-undo", "web.form.undo", "Control+Z Meta+Z", -1),
		button("form-redo", "web.form.redo", "Control+Shift+Z Control+Y Meta+Shift+Z", 1))
}
