// SPDX-License-Identifier: MIT

package design

import (
	"cmp"
	"context"
	"slices"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// ShowpieceOpts parameterises Showpiece.
type ShowpieceOpts struct {
	// ID is the name of the picture on its page, such as "cash".
	ID string
	// Title is the message of the picture: "Friday leaves the least", not "Cash forecast".
	Title kit.Text
	// Longest is the longest that Title gets while the Control moves. It keeps that much room, so that a
	// shorter one does not move the slider under the finger. Unset the title has the room it needs.
	Longest rx.Getter[string]
	// TitleTells is set when the title says the note of the part at rest already, such as its share. The line
	// beside it leaves that note out then.
	TitleTells bool
	// Note are quiet lines under the picture, such as an account that is left out because its
	// exchange rate is missing.
	Note    rx.Getter[[]Sentence]
	Picture Picture

	// Choose gets the id of the part somebody opens, and ChooseLabel names that: "Open the day".
	// CanChoose leaves out the parts that lead nowhere; nil means all of them do.
	Choose      func(id string)
	ChooseLabel kit.Text
	CanChoose   func(id string) bool
	// Pointed is the id of the part under the pointer or the focus, "" for none. Give the same
	// signal to a list, and a row and its part light each other up. Nil: the picture keeps it.
	Pointed *rx.Signal[string]
	// Control stands between the title and the picture, such as a WhatIf. What the picture reads out then
	// stands below it.
	Control func(context.Context) h.Node

	// Empty is shown instead of the picture while there is nothing to draw.
	Empty   *widgets.EmptyOpts
	IsEmpty rx.Getter[bool]
	// Quiet is for a picture that is not the main one of its page: without a sheet of its own, in a
	// tile or a drawer, and lower.
	Quiet bool
	// Slim is for a picture above a long list that people come for: lower, and with what stands below it on
	// one line.
	Slim bool
	// Waits dims the picture while new figures are on their way.
	Waits rx.Getter[bool]
}

var (
	// A name in one long word breaks in the lines around the picture, because what stands beyond the edge is cut off.
	pieceStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--piece-inset: var(--fw-space-md); container-type: inline-size; min-width: 0; overflow-wrap: anywhere; background: var(--fw-surface-elev); border-radius: var(--fw-radius-lg); box-shadow: var(--fw-shadow-md); overflow: clip"))
	}}
	quietStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--piece-inset: 0px; --piece-end: 0.5rem; --piece-read: 1.375rem; --piece-height: clamp(9rem, 32cqi, 15rem); --piece-title: var(--fw-text-base); --piece-face: inherit; container-type: inline-size; min-width: 0; overflow-wrap: anywhere"))
	}}
	slimStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--piece-gap: var(--fw-space-xs); --piece-read: 1.75rem; --strip-height: 4.5rem; --strip-low: 2.5rem"))
	}}
	slimFoot = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: var(--fw-space-2xs) var(--fw-space-md)"))
	}}
	pieceBody = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--piece-gap, var(--fw-space-md)); padding: var(--fw-space-md) var(--piece-inset)"))
	}}
	pieceHead = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-start; gap: var(--fw-space-xs) var(--fw-space-lg)"),
			css.Container("(min-width: 40rem)", css.Decls("flex-wrap: nowrap")))
	}}
	pieceTitle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 1 100%; min-width: 0; margin: 0; font-family: var(--piece-face, var(--fw-font-display)); font-size: var(--piece-title, var(--fw-text-lg)); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); text-wrap: balance; color: var(--fw-fg)"),
			css.Container("(min-width: 40rem)", css.Decls("flex: 1 1 0")))
	}}
	// The title lies over the longest one it can become, which nobody sees or hears.
	pieceRoom    = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("display: grid")) }}
	pieceNow     = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("grid-area: 1 / 1")) }}
	pieceLongest = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("grid-area: 1 / 1; visibility: hidden")) }}
	// readRoomStyle keeps the readout in a fixed slot whose position never depends on text length, and
	// overlays a hidden worst-case copy in grid cell 1/1 so the readout height never shifts on hover.
	readRoomStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 0 100%; min-width: 0; display: grid; grid-template-columns: minmax(0, 1fr)"),
			css.Container("(min-width: 40rem)", css.Decls("flex: 0 0 var(--read-width, 54%)")),
			css.AttrSel(`[data-below="true"]`, css.Decls("flex: none; width: 100%")))
	}}
	// The line that reads out has its place from the start, so that nothing jumps when it speaks.
	readStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-area: 1 / 1; display: flex; flex-wrap: wrap; justify-content: flex-start; align-content: flex-start; align-items: baseline; gap: var(--fw-space-2xs) var(--fw-space-sm); min-height: var(--piece-read, 2.75rem); line-height: var(--fw-leading-tight)"),
			css.Container("(min-width: 40rem)", css.Decls("justify-content: var(--read-side, flex-end); text-align: var(--read-text, end)")),
			css.AttrSel(`[data-below="true"]`, css.Container("(min-width: 40rem)", css.Decls("justify-content: flex-start; text-align: start"))))
	}}
	readGhostStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("visibility: hidden; pointer-events: none; user-select: none"))
	}}
	underLinkStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-block-size: var(--fw-control-icon-sm)"),
			css.AttrSel(`[data-hidden="true"]`, css.Decls("visibility: hidden; pointer-events: none")))
	}}
	// Each of the three goes to the next line whole before it breaks. An amount has no place to break at,
	// and a value that is a name breaks between its words.
	readName  = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("flex: none; max-width: 100%; color: var(--fw-muted)")) }}
	readValue = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("flex: none; max-width: 100%; font-size: var(--fw-text-lg); font-weight: var(--fw-weight-semibold); font-variant-numeric: tabular-nums lining-nums"))...)
	}}
	readNote = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: none; max-width: 100%; font-size: var(--fw-text-sm); color: var(--fw-muted)"))
	}}
	stageStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0"), css.AttrSel(`[aria-busy="true"]`, css.Decls("opacity: 0.55")),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("opacity var(--fw-duration-base) var(--fw-ease)")))
	}}
	// Prebuilt sheets for Showpiece's "Show the numbers" table so opening the disclosure avoids
	// widgets.Table's per-cell css.MergeSheets and finalizeSheet work.
	numTableWrap = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("overflow: auto; max-block-size: 24rem; min-width: 0"),
			css.FocusVisible(css.Decls("outline: 2px solid var(--fw-focus); outline-offset: 2px; border-radius: var(--fw-radius-sm)")))
	}}
	numTableStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("width: 100%; border-collapse: collapse; font-size: var(--fw-text-sm); line-height: var(--fw-leading-normal); color: var(--fw-fg)"))
	}}
	numTableHead = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: sticky; top: 0; z-index: 1; background: var(--fw-surface-elev); border-block-end: 1px solid var(--fw-border); padding: var(--fw-space-2xs) var(--fw-space-xs); text-align: start; font-weight: var(--fw-weight-semibold); color: var(--fw-muted); white-space: nowrap"))
	}}
	numTableHeadNum = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: sticky; top: 0; z-index: 1; background: var(--fw-surface-elev); border-block-end: 1px solid var(--fw-border); padding: var(--fw-space-2xs) var(--fw-space-xs); text-align: end; font-weight: var(--fw-weight-semibold); color: var(--fw-muted); white-space: nowrap"))
	}}
	numTableRow = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("border-block-end: var(--fw-line-subtle)"))
	}}
	numTableKey = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding: var(--fw-space-2xs) var(--fw-space-xs); text-align: start; font-weight: var(--fw-weight-normal); overflow-wrap: break-word"))
	}}
	numTableVal = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-inline-size: 0; padding: var(--fw-space-2xs) var(--fw-space-xs); text-align: start; white-space: normal; overflow-wrap: break-word"))
	}}
	numTableValNum = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding: var(--fw-space-2xs) var(--fw-space-xs); text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums lining-nums"))
	}}
)

// Showpiece is the frame of a page's living picture: its message, the drawing, a line that reads
// out the part somebody points at, and the numbers behind it as a table. Pointer, finger and arrow
// keys do the same.
func Showpiece(ctx context.Context, o ShowpieceOpts) h.Node {
	id := kit.Common{}.ElementID(ctx, "piece-"+o.ID)
	if o.Picture.begin != nil {
		o.Picture.begin(ctx)
	}
	s := &stage{name: o.ID, parts: o.Picture.parts, rest: o.Picture.rest, pointed: o.Pointed, label: o.Title.Getter(ctx), choose: o.chooser(), still: o.Picture.still, titled: o.TitleTells}
	if s.pointed == nil {
		s.pointed = rx.New("")
	}
	if o.Choose != nil && !o.Picture.bare {
		s.linked = o.leads
	}
	if s.parts == nil {
		s.parts = rx.Const([]PicturePart(nil))
	}
	if s.rest == nil {
		s.rest = rx.Const("")
	}
	s.once(ctx)
	if o.Picture.stretch != nil {
		s.stretches(ctx, *o.Picture.stretch)
	}
	level := h.H2
	if o.Quiet {
		level = h.H3
	}
	reads := h.Fragment()
	if !o.Picture.bare {
		reads = h.If(func(t *rx.Track) bool { return !o.empty(t) }, func(ctx context.Context) h.Node { return s.reads(o.Control != nil) })
	}
	head := []h.Item{pieceHead.Sheet(), level(pieceTitle.Sheet(), h.ID(id), o.title(ctx))}
	if o.Control == nil {
		head = append(head, reads)
	}
	items := []h.Item{pieceBody.Sheet(), h.Div(head...)}
	if o.Control != nil {
		// What is read out can take another line while a slider moves, and must not move the slider.
		items = append(items, o.Control(ctx), reads)
	}
	hold := newLeadHold(ctx, o, s)
	items = append(items, h.IfElse(o.empty, func(ctx context.Context) h.Node { return EmptyState(ctx, *o.Empty) }, func(ctx context.Context) h.Node {
		if o.Slim {
			return h.Fragment(o.drawing(ctx, s), h.Div(slimFoot.Sheet(), h.Data("piece-foot", ""), o.under(ctx, s, hold)))
		}
		return h.Fragment(o.drawing(ctx, s), o.under(ctx, s, hold))
	}))
	sheet := h.Group(pieceStyle.Sheet())
	switch {
	case o.Quiet:
		sheet = h.Group(quietStyle.Sheet())
	case o.Slim:
		sheet = h.Group(pieceStyle.Sheet(), slimStyle.Sheet())
	}
	return h.Section(sheet, hold.sectionAttrs(), h.Aria("labelledby", id), h.Data("showpiece", o.ID), h.Div(items...))
}

// title is the title, with the room of the longest one behind it.
func (o ShowpieceOpts) title(ctx context.Context) h.Node {
	if o.Longest == nil {
		return o.Title.Node(ctx)
	}
	return h.Span(pieceRoom.Sheet(), h.Span(pieceNow.Sheet(), o.Title.Node(ctx)), h.Span(pieceLongest.Sheet(), h.Aria("hidden", "true"), h.Text(o.Longest)))
}

func (o ShowpieceOpts) empty(t *rx.Track) bool {
	return o.Empty != nil && o.IsEmpty != nil && o.IsEmpty(t)
}

// chooser opens a part, unless it leads nowhere.
func (o ShowpieceOpts) chooser() func(id string) {
	if o.Choose == nil {
		return nil
	}
	return func(id string) {
		if o.leads(id) {
			o.Choose(id)
		}
	}
}

// leads says whether a part can be opened.
func (o ShowpieceOpts) leads(id string) bool {
	return id != "" && (o.CanChoose == nil || o.CanChoose(id))
}

func (o ShowpieceOpts) drawing(ctx context.Context, s *stage) h.Node {
	items := []h.Item{stageStyle.Sheet()}
	if o.Waits != nil {
		items = append(items, h.BindAttr("aria-busy", func(t *rx.Track) string { return boolText(o.Waits(t)) }))
	}
	return h.Div(append(items, o.Picture.draw(ctx, s))...)
}

// leadHold remembers the last pointed openable part while the pointer travels from the drawing down
// to the link below it, so moving the mouse toward "Open this step" never makes it vanish mid-trip.
type leadHold struct {
	o         ShowpieceOpts
	s         *stage
	last      *rx.Signal[string]
	inSection bool
	restored  bool
}

func newLeadHold(ctx context.Context, o ShowpieceOpts, s *stage) *leadHold {
	lh := &leadHold{o: o, s: s, last: rx.New("")}
	if o.Choose != nil && !o.Picture.bare {
		rx.WatchSync(ctx, func(t *rx.Track) {
			id := s.pointed.Get(t)
			switch {
			case id == "":
				if !lh.inSection {
					lh.last.Set("")
				}
			case o.leads(id):
				lh.last.Set(id)
			default:
				lh.last.Set("")
			}
		})
	}
	return lh
}

func (lh *leadHold) sectionAttrs() h.Item {
	if lh.o.Choose == nil || lh.o.Picture.bare {
		return h.Group()
	}
	return h.Group(
		h.OnPointerEnter(func(e h.Event) {
			if e.PointerType() != "touch" {
				lh.inSection = true
			}
		}),
		h.OnPointerLeave(func(e h.Event) {
			if e.PointerType() != "touch" {
				lh.inSection = false
				lh.last.Set("")
				if lh.restored {
					lh.restored = false
					lh.s.pointed.Set("")
				}
			}
		}),
		h.OnKeyDown(func(e h.Event) {
			if e.Key() == "Escape" {
				lh.last.Set("")
				lh.restored = false
			}
		}),
	)
}

func (lh *leadHold) target(t *rx.Track) string {
	now, _ := lh.s.active(t)
	if lh.o.leads(now.ID) {
		return now.ID
	}
	if held := lh.last.Get(t); lh.o.leads(held) {
		return held
	}
	return ""
}

// under is what stands below the picture: the way into the part that is read out, the notes, and
// the numbers.
func (o ShowpieceOpts) under(ctx context.Context, s *stage, hold *leadHold) h.Node {
	var items []h.Item
	if s.stretch != nil {
		items = append(items, s.stretch.hint(ctx))
	}
	if o.Choose != nil && !o.Picture.bare {
		hasLead := func(t *rx.Track) bool {
			if hold.target(t) != "" || (o.Waits != nil && o.Waits(t)) {
				return true
			}
			return slices.ContainsFunc(s.parts(t), func(p PicturePart) bool { return o.leads(p.ID) })
		}
		items = append(items, h.If(hasLead, func(ctx context.Context) h.Node {
			hidden := func(t *rx.Track) bool { return hold.target(t) == "" }
			return h.Div(underLinkStyle.Sheet(),
				h.BindAttr("data-hidden", func(t *rx.Track) string { return boolText(hidden(t)) }),
				h.BindAttr("aria-hidden", func(t *rx.Track) string {
					if hidden(t) {
						return "true"
					}
					return ""
				}),
				h.OnPointerEnter(func(e h.Event) {
					if e.PointerType() != "touch" {
						if held := hold.last.Peek(); held != "" && s.pointed.Peek() == "" {
							hold.restored = true
							s.pointed.Set(held)
						}
					}
				}),
				h.OnPointerLeave(func(e h.Event) {
					if e.PointerType() != "touch" && hold.restored {
						hold.restored = false
						s.pointed.Set("")
					}
				}),
				textLinks(rx.Const([]widgets.Action{{
					ID: "open-" + o.ID, Label: o.ChooseLabel,
					Attrs: []h.Item{h.BindAttr("tabindex", func(t *rx.Track) string {
						if hidden(t) {
							return "-1"
						}
						return ""
					})},
					OnClick: func() {
						if id := hold.target(rx.Untracked()); id != "" {
							s.choose(id)
						}
					},
				}})))
		}))
	}
	if o.Note != nil {
		items = append(items, h.If(func(t *rx.Track) bool { return len(o.Note(t)) > 0 }, func(ctx context.Context) h.Node { return says(ctx, noteStyle.Sheet(), o.Note) }))
	}
	if o.Picture.parts != nil && !o.Picture.still {
		items = append(items, kit.Disclosure(ctx, kit.DisclosureOpts{
			Common: kit.Common{ID: "numbers-" + o.ID, Size: kit.SizeSm}, Summary: firstOf(o.Picture.list, kit.Msg("web.picture.numbers")), Quiet: true, Mount: kit.DisclosureDisposeOnClose,
			Body: func(ctx context.Context) h.Node { return s.table(ctx, o.Picture.columns) },
		}))
	}
	return h.Fragment(items...)
}

// longestPart combines the longest Name, Value and Note across parts so a hidden copy reserves
// enough height for every hovered point without jumping.
func longestPart(parts []PicturePart) PicturePart {
	var worst PicturePart
	var maxN, maxV, maxD int
	for _, p := range parts {
		if n := utf8.RuneCountInString(p.Name); n > maxN {
			worst.Name, maxN = p.Name, n
		}
		if n := utf8.RuneCountInString(p.Value); n > maxV {
			worst.Value, maxV = p.Value, n
		}
		if n := utf8.RuneCountInString(p.Note); n > maxD {
			worst.Note, maxD = p.Note, n
		}
	}
	return worst
}

// readout says the part under the pointer, or the one the picture is about.
func (s *stage) readout() h.Node { return s.reads(false) }

// reads is readout beside the title, or below a control.
func (s *stage) reads(below bool) h.Node {
	now := func(t *rx.Track) PicturePart { part, _ := s.active(t); return part }
	note := func(t *rx.Track) string {
		if part := now(t); !s.titled || part.ID != s.rest(t) {
			return part.Note
		}
		return ""
	}
	worst := s.worstMemo
	if worst == nil {
		worst = func(t *rx.Track) PicturePart { return longestPart(s.parts(t)) }
	}
	belowText := boolText(below)
	return h.Div(readRoomStyle.Sheet(), h.Data("below", belowText),
		h.Div(readStyle.Sheet(), h.Data("reads", ""), h.Data("below", belowText),
			h.Span(readName.Sheet(), unbroken(func(t *rx.Track) string { return now(t).Name })),
			h.Span(readValue.Sheet(), toneAttr(func(t *rx.Track) Tone { return now(t).Tone }), unbroken(func(t *rx.Track) string { return now(t).Value })),
			h.Span(readNote.Sheet(), unbroken(note))),
		h.Div(readStyle.Sheet(), readGhostStyle.Sheet(), h.Data("below", belowText), h.Data("reads-reserve", ""), h.Aria("hidden", "true"),
			h.Span(readName.Sheet(), unbroken(func(t *rx.Track) string { return worst(t).Name })),
			h.Span(readValue.Sheet(), unbroken(func(t *rx.Track) string { return worst(t).Value })),
			h.Span(readNote.Sheet(), unbroken(func(t *rx.Track) string { return worst(t).Note }))))
}

// table holds the numbers of the drawing, for whoever wants to read or copy them.
// It uses prebuilt static sheets instead of widgets.Table to keep opening the disclosure fast.
func (s *stage) table(ctx context.Context, titles [3]kit.Text) h.Node {
	rows := rx.NewEqual([]PicturePart(nil), slices.Equal[[]PicturePart])
	rx.WatchSync(ctx, func(t *rx.Track) { rows.Set(s.parts(t)) })
	hasNote := func(t *rx.Track) bool {
		return slices.ContainsFunc(rows.Get(t), func(p PicturePart) bool { return p.Note != "" })
	}
	numeric := titles[1].Zero()
	nameHead := firstOf(titles[0], kit.Msg("web.picture.what"))
	valHead := firstOf(titles[1], kit.Msg("web.picture.amount"))
	noteHead := firstOf(titles[2], kit.Msg("web.picture.note"))
	valHeadSheet := &numTableHead
	valCellSheet := &numTableVal
	if numeric {
		valHeadSheet = &numTableHeadNum
		valCellSheet = &numTableValNum
	}
	head := h.Thead(h.Tr(
		h.Th(numTableHead.Sheet(), h.Attr("scope", "col"), nameHead.Node(ctx)),
		h.Th(valHeadSheet.Sheet(), h.Attr("scope", "col"), valHead.Node(ctx)),
		h.If(hasNote, func(ctx context.Context) h.Node {
			return h.Th(numTableHead.Sheet(), h.Attr("scope", "col"), noteHead.Node(ctx))
		}),
	))
	body := h.Tbody(h.ForSlice(rows.Get, func(p PicturePart) string { return p.ID }, func(a, b PicturePart) bool { return a == b },
		func(_ context.Context, item rx.Read[PicturePart], _ rx.Read[int]) h.Node {
			return h.Tr(numTableRow.Sheet(),
				h.Th(numTableKey.Sheet(), h.Attr("scope", "row"), h.Text(func(t *rx.Track) string { return item.Get(t).Name })),
				h.Td(valCellSheet.Sheet(), h.Text(func(t *rx.Track) string { return item.Get(t).Value })),
				h.If(hasNote, func(context.Context) h.Node {
					return h.Td(numTableVal.Sheet(), h.Text(func(t *rx.Track) string {
						p := item.Get(t)
						return cmp.Or(p.whole, p.Note)
					}))
				}),
			)
		}))
	return h.Div(numTableWrap.Sheet(), h.Attr("role", "region"), h.Attr("tabindex", "0"), h.BindAttr("aria-label", s.label),
		h.Table(numTableStyle.Sheet(), h.BindAttr("aria-label", s.label), head, body))
}
