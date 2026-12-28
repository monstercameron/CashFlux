// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// asText tells the Render of a field to write its value as text instead of drawing a control. Only
// the field knows that "4.25" is a percentage, or which name belongs to the id of an account.
type asText struct{}

func isReading(ctx context.Context) bool { return ctx.Value(asText{}) != nil }

// reading writes the value of a field for a person to read.
func reading(ctx context.Context, field plainField) h.Node {
	value := field.Binding.Value.Peek()
	switch {
	case field.Kind == widgets.FieldSwitch && value == switchedOn:
		return kit.Msg("web.form.yes").Node(ctx)
	case field.Kind == widgets.FieldSwitch:
		return kit.Msg("web.form.no").Node(ctx)
	case value == "" && !hasOption(field.Options, ""):
		return kit.Msg("web.form.empty").Node(ctx)
	case field.Render != nil:
		return field.Render(context.WithValue(ctx, asText{}, true), widgets.FieldBinding{Value: field.Binding.Value, Label: field.Label})
	case field.Kind == widgets.FieldDate:
		if day, err := parseDay(value); err == nil {
			return h.T(DateText(day, DayFull))
		}
	}
	return h.T(labelOf(ctx, field.Options, value))
}

func hasOption(options []kit.Option, value string) bool {
	return slices.ContainsFunc(options, func(o kit.Option) bool { return o.Value == value })
}

// labelOf returns the name of an option, or the value itself when it is not among them.
func labelOf(ctx context.Context, options []kit.Option, value string) string {
	if i := slices.IndexFunc(options, func(o kit.Option) bool { return o.Value == value }); i >= 0 {
		return options[i].Label.Resolve(ctx)
	}
	return value
}

func labelsOf(ctx context.Context, options []kit.Option, values []string) string {
	names := make([]string, len(values))
	for i, value := range values {
		names[i] = labelOf(ctx, options, value)
	}
	return strings.Join(names, ", ")
}

// withUnit writes a number with its unit: "$12.50", "−$12.50" or "4.25%".
func withUnit(ctx context.Context, before, number string, after kit.Text) string {
	digits, negative := strings.CutPrefix(number, "-")
	if negative {
		before = "\u2212" + before
	}
	return before + digits + after.Resolve(ctx)
}

// pickedText is the name of the chosen option, as soon as the options are there.
func pickedText(ctx context.Context, value string, options func(context.Context) ([]kit.Option, error)) h.Node {
	found := rx.NewResource(ctx, options)
	Loading(ctx, found.IsLoading)
	return h.Text(func(t *rx.Track) string {
		all, loaded := found.Data(t)
		if !loaded && found.Err(t) == nil {
			return ""
		}
		return labelOf(ctx, all, value)
	})
}
