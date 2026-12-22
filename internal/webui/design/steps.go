// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// steps is what a person did in a form so far, to go back and forward in.
type steps[T any] struct {
	model *validate.TypedForm[T]
	equal func(a, b T) bool
	made  *rx.Signal[[]T]
	at    *rx.Signal[int]
}

func newSteps[T any](model *validate.TypedForm[T], equal func(a, b T) bool) *steps[T] {
	return &steps[T]{model: model, equal: equal, made: rx.NewEqual([]T{model.Peek()}, nil), at: rx.New(0)}
}

// keep makes a step of what changed since the last one. What was undone before is then gone.
func (s *steps[T]) keep() {
	now, made, at := s.model.Peek(), s.made.Peek(), s.at.Peek()
	if s.equal(now, made[at]) {
		return
	}
	s.made.Set(append(made[:at+1:at+1], now))
	s.at.Set(at + 1)
}

func (s *steps[T]) move(by int) {
	s.keep()
	made, at := s.made.Peek(), s.at.Peek()+by
	if at < 0 || at >= len(made) {
		return
	}
	s.model.Store().Set(made[at])
	s.at.Set(at)
}

func (s *steps[T]) buttons(ctx context.Context) h.Node {
	button := func(id, label string, by int, can rx.Getter[bool]) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: id, Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { return !can(t) }},
			Label:  kit.Msg(label), Variant: kit.Ghost, OnClick: func() { s.move(by) },
		})
	}
	// Something typed in the field that has the focus is not a step yet, but can be undone.
	typed := func(t *rx.Track) bool { return !s.equal(s.model.Value(t), at(s.made.Get(t), s.at.Get(t))) }
	return h.Div(buttonsStyle.Sheet(),
		button("form-undo", "web.form.undo", -1, func(t *rx.Track) bool { return typed(t) || s.at.Get(t) > 0 }),
		button("form-redo", "web.form.redo", 1, func(t *rx.Track) bool { return !typed(t) && s.at.Get(t) < len(s.made.Get(t))-1 }))
}
