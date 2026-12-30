// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Fold puts the fields few people need behind a heading. It is open from the start when one of
// them has a value other than the usual one, and opens by itself when one of them is refused, so
// that nothing that matters is out of sight.
//
// A heading of Widgets folds too (Field.Fold). This one looks as the design has it, with the arrow
// before the words, and does not close over a field that is refused.
func Fold[T any](label kit.Text, fields ...widgets.FormField[T]) []widgets.FormField[T] {
	return FoldOpen(label, slices.ContainsFunc(fields, filledIn[T]), fields...)
}

// FoldOpen is Fold for fields that the kernel fills in itself, so that a value does not say that
// somebody chose it. The page says whether it starts open. It still opens when a field is refused.
func FoldOpen[T any](label kit.Text, from bool, fields ...widgets.FormField[T]) []widgets.FormField[T] {
	open := rx.New(from)
	refused := func(t *rx.Track) bool {
		wrong := false
		for _, field := range fields { // all of them, so that every one is followed
			wrong = field.Binding.Error != nil && field.Binding.Error(t) != "" || wrong
		}
		return wrong
	}
	// Opened once, it stays open: it must not close under the person who corrects the last field.
	heading := widgets.Field{Name: "fold." + fields[0].Name, Label: label, Span: -1, Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
		foldIn(ctx, "fold."+fields[0].Name, open)
		rx.WatchSync(ctx, func(t *rx.Track) {
			if refused(t) {
				open.Set(true)
			}
		})
		return foldHeading(ctx, label, open, func() { open.Set(!open.Peek() || refused(rx.Untracked())) })
	}}
	out := []widgets.FormField[T]{{Field: heading}}
	for _, field := range fields {
		hidden := field.Hidden
		field.Hidden = func(t *rx.Track, values func(string) string) bool {
			return !open.Get(t) && !refused(t) || hidden != nil && hidden(t, values)
		}
		out = append(out, field)
	}
	return out
}

// filledIn reports a value that somebody chose. The first of several options is the usual one.
func filledIn[T any](field widgets.FormField[T]) bool {
	if field.Binding.Value == nil {
		return false
	}
	value := field.Binding.Value.Peek()
	return value != "" && (len(field.Options) == 0 || value != field.Options[0].Value)
}

var foldStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("border-block-start: var(--fw-line-subtle); padding-block-start: var(--fw-space-sm)"))
}}

// foldButtonStyle hangs the button's own padding out, so that it lines up with the labels. With a
// contrast theme it has no frame, which would hang out as well and be cut off by the drawer.
var foldButtonStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("margin-inline-start: calc(-1 * var(--fw-space-md))"), css.Media(forced, css.Decls("border-color: Canvas")))
}}

const (
	iconBefore Icon = "m15 5-7 7 7 7"
	iconClosed Icon = "m9 5 7 7-7 7"
	iconOpen   Icon = "m5 9 7 7 7-7"
)

func foldHeading(ctx context.Context, label kit.Text, open *rx.Signal[bool], toggle func()) h.Node {
	return h.Div(foldStyle.Sheet(), Button(ctx, kit.ButtonOpts{
		Common: kit.Common{Attrs: []h.Item{foldButtonStyle.Sheet(), h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(open.Get(t)) })}},
		Label:  label, Variant: kit.Ghost, OnClick: toggle,
		Leading: func(context.Context) h.Node {
			return h.Key(open.Get, func(ctx context.Context, open bool) h.Node {
				if open {
					return iconOpen.Draw(ctx)
				}
				return iconClosed.Draw(ctx)
			})
		},
	}))
}
