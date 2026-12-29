// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Attention is one thing that needs a decision, with the action that settles it.
type Attention struct {
	ID          string
	Tone        Tone // Watch or Bad
	Text        Sentence
	Action      widgets.Action // without a Label there is no button
	ActionLabel kit.Text       // optional record-specific aria-label for Action
}

// Opening is what a page says first.
type Opening struct {
	// Answer is one sentence with one figure, set large, and what else has to be said about it in
	// sentences after it, set like text. See "The page" in the design language.
	Answer []Sentence
	// Links are quiet links under the answer.
	Links []widgets.Action
	// Attention holds at most three entries, worst first.
	Attention []Attention
	// More is the way to everything else that waits, a link in the last line under Attention: "21 more
	// things to look at". Without Attention it is not shown.
	More *widgets.Action
	// Pending marks an answer still being worked out so opening temporarily reserves space for a
	// typical settled answer. Once false, the reservation is removed so short answers leave no hole.
	Pending bool
	// Notes is how many lines of smaller text usually follow the first sentence. Pending keeps room for
	// them as well, so that the filters below the answer of a wide page stay where they are.
	Notes int
	// Subject names what the answer is about, without its month. When it changes,
	// answerRoom forgets the height held from the previous answer.
	Subject string
}

const (
	maxAttention          = 3
	leadFontSize          = "clamp(1.5rem, 1.1rem + 1.8vw, 2.25rem)"
	leadLineHeight        = "1.25"
	leadHeadPendingHeight = "calc(2 * " + leadLineHeight + " * " + leadFontSize + ")"
	leadPendingHeight     = "calc(2 * " + leadLineHeight + " * " + leadFontSize + " + var(--notes, var(--fw-space-md) + var(--fw-space-lg)))"
	// On a phone the first sentence takes three lines and usually stands alone.
	leadPhonePendingHeight = "calc(3 * " + leadLineHeight + " * " + leadFontSize + " + var(--notes, 0px))"
	phoneLead              = "(max-width: 30rem)"
	// leadControlOffset centres one control-high tool against the first line of the opening answer.
	leadControlOffset = "max(0px, (" + leadLineHeight + " * " + leadFontSize + " - var(--fw-control-icon)) / 2)"
)

var (
	openingStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-md)"),
			css.AttrSel(`[data-pending="true"]`, css.Decls("min-block-size: "+leadPendingHeight+"; align-content: start"),
				css.Media(phoneLead, css.Decls("min-block-size: "+leadPhonePendingHeight))))
	}}
	// leadGroupStyle holds the opening answer and its quiet links as one top-left block on desktop.
	leadGroupStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-sm); align-content: start"),
			css.AttrSel(`[data-pending="true"]`, css.Decls("min-block-size: calc("+leadHeadPendingHeight+" + var(--notes, 0px))")))
	}}
	answerStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-sm); border-radius: var(--fw-radius-sm)"), ds.FocusRing)
	}}
	// Two lines at 1280 px and three at 360 px, for a sentence of up to about 75 letters.
	leadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; max-width: 40ch; min-width: 0; overflow-wrap: break-word; font-family: var(--fw-font-display); font-size: " + leadFontSize + "; font-weight: var(--fw-weight-regular); line-height: " + leadLineHeight + "; text-wrap: balance; color: var(--fw-fg)"))
	}}
	leadNoteStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; max-width: 70ch; min-width: 0; overflow-wrap: break-word; font-size: var(--fw-text-lg); line-height: var(--fw-leading-normal); text-wrap: pretty; color: var(--fw-fg-soft)"))
	}}
	linksStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; gap: var(--fw-space-2xs) var(--fw-space-md)"))
	}}
	linkStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; min-block-size: var(--fw-space-lg); margin: 0; padding: 0; border: none; border-radius: var(--fw-radius-sm); background: none; font: inherit; font-size: var(--fw-text-base); text-align: start; color: var(--fw-fg-soft); text-decoration: underline; text-decoration-color: var(--fw-border-strong); text-underline-offset: var(--fw-size-underline-offset); cursor: pointer"),
			css.Disabled(css.Decls("opacity: 0.5; text-decoration: none; cursor: default")),
			css.AttrSel(`[aria-disabled="true"]`, css.Decls("opacity: 0.5; text-decoration: none; cursor: default")),
			css.Media("(hover: hover)", css.Hover(css.Decls("color: var(--fw-blue); text-decoration-color: currentColor"))), ds.FocusRing, ds.Touch())
	}}
	attentionStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("container-type: inline-size; overflow: hidden; margin: 0; padding: 0; list-style: none; background: var(--fw-surface); border: var(--fw-line-subtle); border-radius: var(--fw-radius-md)"))
	}}
	// On narrow containers the button moves under the text while the mark stays beside the first line.
	attentionLineStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-2xs) var(--fw-space-sm); margin-block-start: calc(-1 * var(--fw-border-width)); padding: var(--fw-space-xs) var(--fw-space-md); border-block-start: var(--fw-line-subtle); border-inline-start: var(--fw-border-width-accent) solid var(--fw-amber)"),
			css.AttrSel(`[data-tone="bad"]`, css.Decls("border-inline-start-color: var(--fw-signal)")),
			css.Container("(max-width: 24rem)", css.Decls("grid-template-columns: auto minmax(0, 1fr)")))
	}}
	attentionMarkStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("display: inline-flex; flex: none; align-self: start; margin-block-start: 0.125rem"))...)
	}}
	attentionMoreStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding: var(--fw-space-xs) var(--fw-space-md); border-block-start: var(--fw-line-subtle); border-inline-start: var(--fw-border-width-accent) solid transparent"))
	}}
	attentionTextStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; overflow-wrap: anywhere"))
	}}
	attentionActionStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("justify-self: end"),
			css.Container("(max-width: 24rem)", css.Decls("grid-column: 2; justify-self: start")))
	}}
)

func hasLead(o Opening) bool {
	return len(o.Answer)+len(o.Links) > 0 || o.Pending
}

func pendingAttr(now rx.Getter[Opening]) h.Item {
	return h.BindAttr("data-pending", func(t *rx.Track) string { return strconv.FormatBool(now(t).Pending) })
}

// notesRoom is the height of the smaller text below the first sentence, with the gap above it. Without
// Notes it has no value, and each style has a room of its own for that.
func notesRoom(now rx.Getter[Opening]) h.Item {
	return css.BindProp("--notes", func(t *rx.Track) string {
		if lines := now(t).Notes; lines > 0 {
			return fmt.Sprintf("calc(var(--fw-space-sm) + %d * var(--fw-text-lg) * var(--fw-leading-normal))", lines)
		}
		return "initial"
	})
}

func openingAnswer(ctx context.Context, now rx.Getter[Opening]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(now(t).Answer) > 0 }, func(ctx context.Context) h.Node {
		return answer(ctx, func(t *rx.Track) []Sentence { return now(t).Answer })
	})
}

func openingLinks(ctx context.Context, now rx.Getter[Opening]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(now(t).Links) > 0 }, func(context.Context) h.Node {
		return h.Div(linksStyle.Sheet(), h.Data("links", ""), onScreen(), textLinks(func(t *rx.Track) []widgets.Action { return now(t).Links }))
	})
}

// openingHeadLead draws only the opening answer (or loading reservation) for the top row of a
// unified desktop header; links sit in the sub-row beside the scope filter.
func openingHeadLead(ctx context.Context, now rx.Getter[Opening], room rx.Getter[float64], extra ...h.Item) h.Node {
	return h.If(leadShown(now, room), func(ctx context.Context) h.Node {
		items := append([]h.Item{leadGroupStyle.Sheet(), h.Data("lead", ""), pendingAttr(now), notesRoom(now)}, extra...)
		return h.Div(append(items, openingAnswer(ctx, now))...)
	})
}

// leadShown says whether the part of the answer is there. It stays while it keeps room, also in the moment in which a
// page has no answer between two.
func leadShown(now rx.Getter[Opening], room rx.Getter[float64]) rx.Getter[bool] {
	return func(t *rx.Track) bool { return len(now(t).Answer) > 0 || now(t).Pending || room(t) > 0 }
}

// openingAttention draws only the attention list below a unified desktop page header.
func openingAttention(ctx context.Context, now rx.Getter[Opening]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(now(t).Attention) > 0 }, func(ctx context.Context) h.Node {
		return h.Ul(attentionStyle.Sheet(), kit.Msg("web.attention").Attr(ctx, "aria-label"), attentions(func(t *rx.Track) []Attention {
			all := now(t).Attention
			return all[:min(maxAttention, len(all))]
		}), h.If(func(t *rx.Track) bool { return now(t).More != nil }, func(context.Context) h.Node {
			return h.Li(attentionMoreStyle.Sheet(), onScreen(), textLinks(func(t *rx.Track) []widgets.Action {
				if more := now(t).More; more != nil {
					return []widgets.Action{*more}
				}
				return nil
			}))
		}))
	})
}

// memoOpening caches the Opening value across the parts that read it (lead, pending, links,
// attention) so a page's Opening getter runs once per change instead of once per sub-binding.
func memoOpening(ctx context.Context, get rx.Getter[*Opening]) rx.Getter[*Opening] {
	language := Tongue(ctx)
	return rx.NewMemoEqual(ctx, func(a, b *Opening) bool { return a == b }, func(t *rx.Track) *Opening {
		language(t)
		return get(t)
	}).Get
}

// opening draws the parts there are. Each is drawn again only when it changes, so that a change
// elsewhere does not take the focus from its buttons.
func opening(ctx context.Context, get rx.Getter[*Opening]) h.Node {
	now := func(t *rx.Track) Opening { return newest(get(t)) }
	return h.If(func(t *rx.Track) bool {
		o := now(t)
		return hasLead(o) || len(o.Attention) > 0
	}, func(ctx context.Context) h.Node {
		return h.Div(openingStyle.Sheet(), pendingAttr(now), notesRoom(now),
			openingAnswer(ctx, now),
			openingLinks(ctx, now),
			openingAttention(ctx, now))
	})
}

// answer is read out when it changes. The first one is not: the person has just come to the page
// and is reading it.
func answer(ctx context.Context, sentences rx.Getter[[]Sentence]) h.Node {
	live, language := rx.New("off"), Tongue(ctx)
	rx.AfterCommit(ctx, func() { live.Set("polite") })
	return h.Div(answerStyle.Sheet(), h.ID(kit.Common{}.ElementID(ctx, "answer")), h.TabIndex(-1), h.Data("answer", ""), h.Aria("atomic", "true"), h.BindAttr("aria-live", live.Get),
		h.Key(func(t *rx.Track) string { return language(t) + fmt.Sprint(sentences(t)) }, func(ctx context.Context, _ string) h.Node {
			said := sentences(rx.Untracked())
			if len(said) == 0 {
				return h.Fragment()
			}
			lead := h.P(leadStyle.Sheet(), said[0].counting(ctx))
			if len(said) == 1 {
				return lead
			}
			var note []h.Item
			for _, s := range said[1:] {
				note = append(note, h.T(" "), s.Nodes(ctx))
			}
			return h.Fragment(lead, h.P(append(note, leadNoteStyle.Sheet())...))
		}))
}

// textLinks draws actions as links in a line of text.
func textLinks(actions rx.Getter[[]widgets.Action]) h.Node {
	return h.Key(func(t *rx.Track) string {
		var shape strings.Builder
		for _, a := range actions(t) {
			shape.WriteString(actionShape(a) + " ")
		}
		return shape.String()
	}, func(ctx context.Context, _ string) h.Node {
		var links []h.Item
		for i := range actions(rx.Untracked()) {
			links = append(links, textLink(ctx, func(t *rx.Track) widgets.Action { return at(actions(t), i) }))
		}
		return h.Fragment(links...)
	})
}

// textLink is an action drawn as a link. One without an address is a button all the same.
func textLink(ctx context.Context, action rx.Getter[widgets.Action]) h.Node {
	first := action(rx.Untracked())
	isDisabled := func(t *rx.Track) bool {
		d := action(t).Disabled
		return d != nil && d(t)
	}
	items := []h.Item{linkStyle.Sheet(), h.Text(func(t *rx.Track) string { return action(t).Label.Getter(ctx)(t) }),
		h.OnClick(func(e h.Event) {
			if isDisabled(rx.Untracked()) {
				e.PreventDefault()
				return
			}
			if click := action(rx.Untracked()).OnClick; click != nil {
				click()
			}
		})}
	items = append(items, first.Attrs...)
	if first.Href == "" {
		if first.Disabled != nil {
			items = append(items, h.BindBoolAttr("disabled", isDisabled))
		}
		return h.Button(append(items, h.Type("button"), h.Data("text-link", ""))...)
	}
	if first.Disabled != nil {
		items = append(items, h.BindAttr("aria-disabled", said(isDisabled)), h.BindAttr("tabindex", func(t *rx.Track) string {
			if isDisabled(t) {
				return "-1"
			}
			return ""
		}))
	}
	return link(ctx, func(t *rx.Track) string { return action(t).Href }, items...)
}

func attentions(entries rx.Getter[[]Attention]) h.Node {
	return h.ForSlice(entries, func(a Attention) string { return a.ID }, func(a, b Attention) bool { return reflect.DeepEqual(a, b) },
		func(_ context.Context, item rx.Read[Attention], _ rx.Read[int]) h.Node {
			return h.Li(h.Key(func(t *rx.Track) string {
				a := item.Get(t)
				return fmt.Sprint(a.Tone, a.Action.Label.Zero(), a.ActionLabel.Zero(), actionShape(a.Action))
			}, func(ctx context.Context, _ string) h.Node {
				return attention(ctx, item)
			}))
		})
}

// linked is the sentence with its links, and with its figures set like the words around them.
func (s Sentence) linked(ctx context.Context) h.Item {
	return s.nodes(ctx, func(p Part) h.Node {
		if p.Href == "" {
			return h.T(p.Text)
		}
		return p.node(ctx)
	})
}

// attention is one line: what is the matter, and at its end the button that settles it, if there is one.
func attention(ctx context.Context, item rx.Read[Attention]) h.Node {
	first, language := item.Peek(), Tongue(ctx)
	line := []h.Item{attentionLineStyle.Sheet(), h.ID(first.ID), h.Attr("data-tone", string(first.Tone)),
		h.Span(attentionMarkStyle.Sheet(), h.Attr("data-tone", string(first.Tone)), IconWarning.Draw(ctx)),
		h.Span(attentionTextStyle.Sheet(), h.Key(func(t *rx.Track) string { return language(t) + fmt.Sprint(item.Get(t).Text) }, func(ctx context.Context, _ string) h.Node {
			return h.Span(item.Get(rx.Untracked()).Text.linked(ctx))
		}))}
	if first.Action.Label.Zero() {
		return h.Div(line...)
	}
	action := first.Action
	action.Variant = kit.Secondary
	if action.ID == first.ID {
		action.ID += "-do" // the line has the name itself
	}
	action.Label = kit.Fn(func(t *rx.Track) string { return item.Get(t).Action.Label.Getter(ctx)(t) })
	action = opens(ctx, action)
	action.OnClick = func() {
		if click := opens(ctx, item.Peek().Action).OnClick; click != nil {
			click()
		}
	}
	if first.ActionLabel.Zero() {
		return h.Div(append(line, h.Div(attentionActionStyle.Sheet(), onScreen(), smallButton(ctx, action)))...)
	}
	btn := kit.ButtonOpts{
		Common: kit.Common{ID: action.ID, Size: kit.SizeSm, Disabled: action.Disabled, Attrs: action.Attrs},
		Label:  action.Label, Icon: action.Icon, Leading: action.Leading, Variant: action.Variant, Href: action.Href, Busy: action.Busy, OnClick: action.OnClick,
	}
	btn.AriaLabel = kit.Fn(func(t *rx.Track) string {
		if label := item.Get(t).ActionLabel; !label.Zero() {
			return label.Getter(ctx)(t)
		}
		return item.Get(t).Action.Label.Getter(ctx)(t)
	})
	return h.Div(append(line, h.Div(attentionActionStyle.Sheet(), onScreen(), Button(ctx, btn)))...)
}
