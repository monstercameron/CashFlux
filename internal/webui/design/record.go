// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"reflect"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Section is a part of a record under its own heading.
type Section struct {
	Title kit.Text
	// Note is optional quiet text shown beside Title, such as a total or average.
	Note rx.Getter[string]
	// Action is an optional quiet button or link at the right end of the heading's line.
	Action *widgets.Action
	// When shows the section only while it is true, so that no heading stands over nothing. Nil
	// shows it always.
	When rx.Getter[bool]
	Body func(context.Context) h.Node
}

// RecordOpts parameterises Record.
type RecordOpts struct {
	// Answer is what one wants to know about the record, in one or two sentences.
	Answer    rx.Getter[[]Sentence]
	Attention rx.Getter[[]Attention]
	Main      *widgets.Action
	Actions   []widgets.Action
	// More are the rarer actions, in a menu.
	More     []widgets.MenuEntry
	OnMore   func(id string)
	Sections []Section
}

var (
	recordStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg)"))
	}}
	recordAnswerStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; font-family: var(--fw-font-display); font-size: var(--fw-text-lg); font-weight: var(--fw-weight-regular); line-height: var(--fw-leading-normal); text-wrap: pretty; color: var(--fw-fg)"))
	}}
	sectionStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs); border-block-start: var(--fw-line-subtle); padding-block-start: var(--fw-space-md)"))
	}}
	sectionTitleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; font-size: var(--fw-text-base); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); color: var(--fw-fg-soft)"))
	}}
	sectionHeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: var(--fw-space-2xs) var(--fw-space-md)"))
	}}
	sectionTitleGroupStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--fw-space-2xs) var(--fw-space-sm); min-width: 0"))
	}}
	sectionNoteStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-size: var(--fw-text-md); font-weight: var(--fw-weight-regular); color: var(--fw-muted); font-variant-numeric: tabular-nums lining-nums"))
	}}
	sectionActionStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: none"), wordsAtEdge)
	}}
)

// Record is a record to read, inside a Drawer: its answer, what needs attention, what can be done
// with it, then its sections. The drawer keeps its own button to close in sight.
func Record(ctx context.Context, o RecordOpts) h.Node {
	items := []h.Item{recordStyle.Sheet(), h.Data("record", ""), h.Div(openingStyle.Sheet(), recordAnswer(ctx, o.Answer), recordAttention(ctx, o.Attention), recordActions(ctx, o))}
	for _, section := range o.Sections {
		items = append(items, recordSection(ctx, section))
	}
	return h.Div(items...)
}

// RecordAnswer draws the opening sentence of a drawer panel in the shared size and face.
func RecordAnswer(ctx context.Context, answer rx.Getter[[]Sentence]) h.Node {
	return recordAnswer(ctx, answer)
}

// recordAnswer is read out when it changes, for example after a payment.
func recordAnswer(ctx context.Context, answer rx.Getter[[]Sentence]) h.Node {
	if answer == nil {
		return h.Fragment()
	}
	language := Tongue(ctx)
	return h.P(recordAnswerStyle.Sheet(), h.Data("answer", ""), h.Aria("live", "polite"), h.Aria("atomic", "true"),
		h.Key(func(t *rx.Track) string { return language(t) + fmt.Sprint(answer(t)) }, func(ctx context.Context, _ string) h.Node {
			var parts []h.Item
			for i, sentence := range answer(rx.Untracked()) {
				if i > 0 {
					parts = append(parts, h.T(" "))
				}
				parts = append(parts, sentence.Nodes(ctx))
			}
			return h.Fragment(parts...)
		}))
}

func recordAttention(ctx context.Context, entries rx.Getter[[]Attention]) h.Node {
	if entries == nil {
		return h.Fragment()
	}
	language := Tongue(ctx)
	return h.If(func(t *rx.Track) bool { return len(entries(t)) > 0 }, func(ctx context.Context) h.Node {
		return h.Ul(attentionStyle.Sheet(), kit.Msg("web.attention").Attr(ctx, "aria-label"),
			h.ForSlice(entries, func(a Attention) string { return a.ID }, func(a, b Attention) bool { return reflect.DeepEqual(a, b) },
				func(_ context.Context, item rx.Read[Attention], _ rx.Read[int]) h.Node {
					return h.Li(h.Key(func(t *rx.Track) string { return language(t) + fmt.Sprint(item.Get(t).Tone, item.Get(t).Text) }, func(ctx context.Context, _ string) h.Node {
						a := item.Peek()
						tone := widgets.ToneWarning
						if a.Tone == Bad {
							tone = widgets.ToneDanger
						}
						var actions []widgets.Action
						if !a.Action.Label.Zero() {
							a.Action.Variant = kit.Secondary
							actions = []widgets.Action{opens(ctx, a.Action)}
						}
						return Notice(ctx, widgets.AlertOpts{
							Common: kit.Common{ID: a.ID}, Tone: tone, Text: kit.Lit(a.Text.String(ctx)), Actions: actions,
						})
					}))
				}))
	})
}

func recordActions(ctx context.Context, o RecordOpts) h.Node {
	var buttons []h.Item
	if o.Main != nil {
		buttons = append(buttons, recordButton(ctx, *o.Main, o.Main.Variant))
	}
	for _, action := range o.Actions {
		buttons = append(buttons, recordButton(ctx, action, kit.Outline))
	}
	if len(o.More) == 1 && len(buttons) == 0 && !o.More[0].Separator && !o.More[0].Label.Zero() {
		item := o.More[0]
		onClick := item.OnSelect
		if onClick == nil && o.OnMore != nil {
			id := item.ID
			onClick = func() { o.OnMore(id) }
		}
		buttons = append(buttons, recordButton(ctx, widgets.Action{
			ID: item.ID, Label: item.Label, Icon: item.Icon, Disabled: item.Disabled, OnClick: onClick,
		}, kit.Outline))
	} else if len(o.More) > 0 {
		more := Menu(ctx, widgets.MenuOpts{Label: kit.Msg("web.more"), Items: o.More, OnSelect: o.OnMore, Variant: kit.Ghost, Placement: a11y.BottomEnd})
		if last := len(buttons) - 1; last >= 0 {
			buttons[last] = withMore(buttons[last], more)
		} else {
			buttons = append(buttons, more)
		}
	}
	if len(buttons) == 0 {
		return h.Fragment()
	}
	return buttonRow(buttons...)
}

// recordButton is an action of a page as a button. Its href may stay on the page.
func recordButton(ctx context.Context, action widgets.Action, variant kit.Variant) h.Node {
	action = opens(ctx, action)
	return Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: action.ID, Disabled: action.Disabled, Attrs: action.Attrs},
		Label:  action.Label, Icon: action.Icon, Href: action.Href, Variant: variant, OnClick: action.OnClick,
	})
}

func recordSection(ctx context.Context, section Section) h.Node {
	draw := func(ctx context.Context) h.Node {
		head := SectionTitle(ctx, section.Title)
		if section.Note != nil || section.Action != nil {
			titleNode := head
			if section.Note != nil {
				note := h.If(func(t *rx.Track) bool { return section.Note(t) != "" }, func(context.Context) h.Node {
					return h.Span(sectionNoteStyle.Sheet(), h.Text(section.Note))
				})
				titleNode = h.Div(sectionTitleGroupStyle.Sheet(), head, note)
			}
			items := []h.Item{sectionHeadStyle.Sheet(), h.Data("section-head", ""), titleNode}
			if section.Action != nil {
				items = append(items, optionalAction(rx.Const(section.Action), nil, sectionActionStyle.Sheet()))
			}
			head = h.Div(items...)
		}
		return h.Section(sectionStyle.Sheet(), head, section.Body(ctx))
	}
	if section.When == nil {
		return draw(ctx)
	}
	return h.If(section.When, draw)
}

// SectionTitle is the title of a part of a drawer that has no frame of its own.
func SectionTitle(ctx context.Context, title kit.Text) h.Node {
	return h.H3(sectionTitleStyle.Sheet(), title.Node(ctx))
}
