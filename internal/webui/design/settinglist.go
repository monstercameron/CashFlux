// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Setting is one line of a SettingList: what it is at the left, and at the right the control that
// changes it, or how it is now with a way to change it. In a narrow list the right side comes below.
type Setting struct {
	ID          string
	Label, Help kit.Text
	// Control draws the control. It has to name itself for screen readers, with the same words as
	// Label, as kit.Common.AriaLabel.
	Control func(context.Context) h.Node
	// Reading and Action are used instead of Control: "US dollar", "Change".
	Reading rx.Getter[string]
	Action  *widgets.Action
	// Wide puts the control below the words, on a line of its own.
	Wide bool
	// When shows the setting only while it is true. Nil: always.
	When rx.Getter[bool]
}

var (
	settingsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("container-type: inline-size; margin: 0; padding: 0; list-style: none"))
	}}
	settingStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs) var(--fw-space-md); padding-block: var(--fw-space-sm); border-block-start: var(--fw-line-subtle)"),
			css.Container("(min-width: 32rem)", css.Decls("grid-template-columns: minmax(0, 1fr) minmax(0, max-content); align-items: center")),
			css.AttrSel(`[data-wide="true"]`, css.Decls("grid-template-columns: minmax(0, 1fr)")))
	}}
	settingTextStyle  = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("display: grid; gap: var(--fw-space-2xs); min-width: 0")) }}
	settingLabelStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-weight: var(--fw-weight-semibold); overflow-wrap: anywhere"))
	}}
	settingHelpStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("max-width: 60ch; font-size: var(--fw-text-md); color: var(--fw-muted)"))
	}}
	settingEndStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-xs) var(--fw-space-md); min-width: 0"),
			css.Container("(min-width: 32rem)", css.Decls("justify-content: flex-end")))
	}}
)

// SettingList is a panel of settings. Without a title it has none.
func SettingList(ctx context.Context, title kit.Text, settings ...Setting) h.Node {
	return SettingListAt(ctx, 3, title, settings...)
}

// SettingListAt is SettingList with an explicit heading level for its panel title.
func SettingListAt(ctx context.Context, level int, title kit.Text, settings ...Setting) h.Node {
	return Panel(ctx, widgets.PanelOpts{Title: title, HeadingLevel: level, Body: func(ctx context.Context) h.Node {
		list := []h.Item{settingsStyle.Sheet()}
		for _, s := range settings {
			when := s.When
			if when == nil {
				when = rx.Const(true)
			}
			list = append(list, h.If(when, func(ctx context.Context) h.Node { return setting(ctx, s) }))
		}
		return h.Ul(list...)
	}})
}

func setting(ctx context.Context, s Setting) h.Node {
	label := a11y.UseID(ctx, "setting")
	text := []h.Item{settingTextStyle.Sheet(), h.Span(settingLabelStyle.Sheet(), h.ID(label), s.Label.Node(ctx))}
	if !s.Help.Zero() {
		text = append(text, h.Span(settingHelpStyle.Sheet(), s.Help.Node(ctx)))
	}
	end := []h.Item{settingEndStyle.Sheet()}
	if s.Control != nil {
		end = append(end, s.Control(ctx))
	}
	if s.Reading != nil {
		end = append(end, h.Span(h.Text(s.Reading)))
	}
	if s.Action != nil {
		// "Change" alone does not say what: the name of the setting follows it.
		action := opens(ctx, *s.Action)
		action.Attrs = append([]h.Item{h.Aria("describedby", label)}, action.Attrs...)
		end = append(end, smallButton(ctx, action))
	}
	return h.Li(settingStyle.Sheet(), h.Data("setting", s.ID), h.Data("wide", strconv.FormatBool(s.Wide)), h.Div(text...), h.Div(end...))
}

func smallButton(ctx context.Context, action widgets.Action) h.Node {
	return Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: action.ID, Size: kit.SizeSm, Disabled: action.Disabled, Attrs: action.Attrs},
		Label:  action.Label, Icon: action.Icon, Leading: action.Leading, Variant: action.Variant, Href: action.Href, Busy: action.Busy, OnClick: action.OnClick,
	})
}
