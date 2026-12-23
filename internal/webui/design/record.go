// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"reflect"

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
	// Close closes the drawer the record is in.
	Close func()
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
	recordEndStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("display: flex; justify-content: flex-end")) }}
)

// Record is a record to read, inside a Drawer: its answer, what needs attention, what can be done
// with it, then its sections, and at the end a way out for whoever has read that far.
func Record(ctx context.Context, o RecordOpts) h.Node {
	items := []h.Item{recordStyle.Sheet(), h.Data("record", ""), h.Div(openingStyle.Sheet(), recordAnswer(o.Answer), recordAttention(o.Attention), recordActions(ctx, o))}
	for _, section := range o.Sections {
		items = append(items, recordSection(ctx, section))
	}
	if o.Close != nil {
		items = append(items, h.Div(recordEndStyle.Sheet(), kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "record-close"}, Label: kit.Msg("web.gone.close"), Variant: kit.Ghost, OnClick: o.Close,
		})))
	}
	return h.Div(items...)
}

// recordAnswer is read out when it changes, for example after a payment.
func recordAnswer(answer rx.Getter[[]Sentence]) h.Node {
	if answer == nil {
		return h.Fragment()
	}
	return h.P(recordAnswerStyle.Sheet(), h.Data("answer", ""), h.Aria("live", "polite"), h.Aria("atomic", "true"),
		h.Key(func(t *rx.Track) string { return fmt.Sprint(answer(t)) }, func(ctx context.Context, _ string) h.Node {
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

func recordAttention(entries rx.Getter[[]Attention]) h.Node {
	if entries == nil {
		return h.Fragment()
	}
	return h.If(func(t *rx.Track) bool { return len(entries(t)) > 0 }, func(ctx context.Context) h.Node {
		return h.Ul(attentionStyle.Sheet(), kit.Msg("web.attention").Attr(ctx, "aria-label"),
			h.ForSlice(entries, func(a Attention) string { return a.ID }, func(a, b Attention) bool { return reflect.DeepEqual(a, b) },
				func(_ context.Context, item rx.Read[Attention], _ rx.Read[int]) h.Node {
					return h.Li(h.Key(func(t *rx.Track) string { return fmt.Sprint(item.Get(t).Tone, item.Get(t).Text) }, func(ctx context.Context, _ string) h.Node {
						a := item.Peek()
						tone := widgets.ToneWarning
						if a.Tone == Bad {
							tone = widgets.ToneDanger
						}
						a.Action.Variant = kit.Secondary
						return Notice(ctx, widgets.AlertOpts{
							Common: kit.Common{ID: a.ID}, Tone: tone, Text: kit.Lit(a.Text.String(ctx)), Actions: []widgets.Action{opens(ctx, a.Action)},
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
	if len(o.More) > 0 {
		buttons = append(buttons, widgets.Menu(ctx, widgets.MenuOpts{Label: kit.Msg("web.more"), Items: o.More, OnSelect: o.OnMore, Variant: kit.Ghost}))
	}
	if len(buttons) == 0 {
		return h.Fragment()
	}
	return h.Div(append([]h.Item{filterRowStyle.Sheet()}, buttons...)...)
}

// recordButton is an action of a page as a button. Its href may stay on the page.
func recordButton(ctx context.Context, action widgets.Action, variant kit.Variant) h.Node {
	action = opens(ctx, action)
	return kit.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: action.ID, Disabled: action.Disabled, Attrs: action.Attrs},
		Label:  action.Label, Icon: action.Icon, Href: action.Href, Variant: variant, OnClick: action.OnClick,
	})
}

func recordSection(ctx context.Context, section Section) h.Node {
	draw := func(ctx context.Context) h.Node {
		return h.Section(sectionStyle.Sheet(), SectionTitle(ctx, section.Title), section.Body(ctx))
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
