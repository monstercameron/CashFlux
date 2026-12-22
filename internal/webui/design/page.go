// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Attention is one thing that needs a decision, with the action that settles it.
type Attention struct {
	ID     string
	Tone   Tone // Watch or Bad
	Text   Sentence
	Action widgets.Action
}

// Opening is what a page says first.
type Opening struct {
	// Answer is one or two sentences. See "The page" in the design language.
	Answer []Sentence
	// Attention holds at most three entries, worst first.
	Attention []Attention
}

// PageOpts parameterises Page.
type PageOpts struct {
	Title kit.Text
	// Scope is the one filter that rules the whole page, usually the period.
	Scope func(context.Context) h.Node
	// Main is the page's one primary action. Leave it out when the member may not use it.
	Main *widgets.Action
	// MainWhen shows the main action only while it is true, for example while the member may edit.
	MainWhen rx.Getter[bool]
	// More are the other actions of the page, shown in a menu.
	More   []widgets.MenuEntry
	OnMore func(id string)
	// ViewOnly tells a read-only member so, in one line.
	ViewOnly rx.Getter[bool]
	// Opening returns nil until it is known. Nil leaves the opening out for good.
	Opening rx.Getter[*Opening]
	Body    func(context.Context) h.Node
}

var (
	pageStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg); padding-block-end: var(--fw-space-lg)"))
	}}
	headStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm) var(--fw-space-md)"))
	}}
	titleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; margin-inline-end: auto; font-family: var(--fw-font-display); font-size: var(--fw-text-xl); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); color: var(--fw-fg-soft)"))
	}}
	answerStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; max-width: 34ch; font-family: var(--fw-font-display); font-size: clamp(1.625rem, 1.1rem + 2.2vw, 2.5rem); font-weight: var(--fw-weight-regular); line-height: 1.25; text-wrap: pretty; color: var(--fw-fg)"))
	}}
	noteStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; max-width: 70ch; color: var(--fw-muted)"))
	}}
	attentionStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-xs); margin: 0; padding: 0; list-style: none"))
	}}
)

// Page is the frame of every page: title, scope and main action, then the answer, then what needs
// attention, then the body.
func Page(ctx context.Context, o PageOpts) h.Node {
	title := o.Title.Getter(ctx)
	items := []h.Item{pageStyle.Sheet(), head.BindTitle(title), h.Data("page", ""), pageHead(ctx, o, title)}
	if o.ViewOnly != nil {
		items = append(items, h.If(o.ViewOnly, func(ctx context.Context) h.Node {
			return h.P(noteStyle.Sheet(), kit.Msg("web.viewOnly").Node(ctx))
		}))
	}
	if o.Opening != nil {
		items = append(items, h.Key(o.Opening, opening))
	}
	if o.Body != nil {
		items = append(items, o.Body(ctx))
	}
	return h.Div(items...)
}

func pageHead(ctx context.Context, o PageOpts, title rx.Getter[string]) h.Node {
	items := []h.Item{headStyle.Sheet(), h.H1(titleStyle.Sheet(), h.Text(title))}
	if o.Scope != nil {
		items = append(items, o.Scope(ctx))
	}
	if len(o.More) > 0 {
		items = append(items, widgets.Menu(ctx, widgets.MenuOpts{
			Label: kit.Msg("web.more"), Items: o.More, OnSelect: o.OnMore, Variant: kit.Ghost,
		}))
	}
	if o.Main != nil {
		button := func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{
				Label: o.Main.Label, Icon: o.Main.Icon, Variant: o.Main.Variant, OnClick: o.Main.OnClick,
				Common: kit.Common{ID: o.Main.ID, Disabled: o.Main.Disabled, Attrs: o.Main.Attrs},
			})
		}
		if o.MainWhen != nil {
			items = append(items, h.If(o.MainWhen, button))
		} else {
			items = append(items, button(ctx))
		}
	}
	return h.Header(items...)
}

func opening(ctx context.Context, o *Opening) h.Node {
	if o == nil {
		return h.Fragment()
	}
	items := []h.Item{openingStyle.Sheet()}
	if len(o.Answer) > 0 {
		sentences := []h.Item{answerStyle.Sheet(), h.Data("answer", "")}
		for i, s := range o.Answer {
			if i > 0 {
				sentences = append(sentences, h.T(" "))
			}
			sentences = append(sentences, s.Nodes(ctx))
		}
		items = append(items, h.P(sentences...))
	}
	if len(o.Attention) > 0 {
		list := []h.Item{attentionStyle.Sheet(), kit.Msg("web.attention").Attr(ctx, "aria-label")}
		for _, a := range o.Attention[:min(3, len(o.Attention))] {
			list = append(list, h.Li(attention(ctx, a)))
		}
		items = append(items, h.Ul(list...))
	}
	return h.Div(items...)
}

var openingStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-md)"))
}}

func attention(ctx context.Context, a Attention) h.Node {
	tone := widgets.ToneWarning
	if a.Tone == Bad {
		tone = widgets.ToneDanger
	}
	action := a.Action
	action.Variant = kit.Secondary
	return widgets.Alert(ctx, widgets.AlertOpts{
		Common: kit.Common{ID: a.ID}, Tone: tone, Text: kit.Lit(a.Text.String(ctx)), Actions: []widgets.Action{action},
	})
}
