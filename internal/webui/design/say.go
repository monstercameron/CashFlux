// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"
	"strings"
	"unicode"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// Tone says what a figure means. It is always backed by the words around it.
type Tone string

// The tones of a figure. Spending as such is Plain: it is not an error.
const (
	Plain Tone = ""
	Good  Tone = "good"
	Watch Tone = "watch"
	Bad   Tone = "bad"
)

// Part is a value inside a sentence. Strong parts are the ones the sentence is about.
type Part struct {
	Name   string
	Text   string
	Strong bool
	Tone   Tone
	Href   string // where the part leads, or nothing
}

// Figure is the value a sentence is about, set in bold.
func Figure(name, text string, tone Tone) Part {
	return Part{Name: name, Text: text, Strong: true, Tone: tone}
}

// Word is an ordinary value inside a sentence, such as a name or a day.
func Word(name, text string) Part { return Part{Name: name, Text: Isolated(text)} }

// Named is the name of a record for a message that is not a Sentence. The name may be in any script.
func Named(name, text string) i18n.Arg { return i18n.Str(name, Isolated(text)) }

// Isolated keeps a name in Hebrew or Arabic from turning around what stands beside it: "عمل: $2,500" was drawn
// with the amount before the name and its sign at the wrong end. So does a mark for the direction that nobody sees and
// that comes along with copied text. The marks around the name cannot be seen.
// A list whose names are isolated already stays as it is, but nothing in it stays open.
func Isolated(text string) string {
	const isolate, end = "\u2068", "\u2069"
	depth, wrap := 0, false
	for _, r := range text {
		switch {
		case r >= '\u2066' && r <= '\u2068':
			if depth == 0 && r != '\u2068' {
				wrap = true
			}
			depth++
		case r == '\u2069':
			if depth == 0 {
				wrap = true
			} else {
				depth--
			}
		case depth == 0 && bidiTurns(r):
			wrap = true
		}
	}
	if !wrap {
		if depth == 0 {
			return text
		}
		return text + strings.Repeat(end, depth)
	}
	var b strings.Builder
	b.Grow(len(text) + len(isolate) + len(end))
	b.WriteString(isolate)
	depth = 1
	for _, r := range text {
		switch {
		case r >= '\u2066' && r <= '\u2068':
			depth++
			b.WriteRune(r)
		case r == '\u2069':
			if depth == 1 {
				b.WriteString(isolate)
			} else {
				depth--
			}
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString(strings.Repeat(end, depth))
	return b.String()
}

func bidiTurns(r rune) bool {
	return r == '\u200f' || r == '\u061c' || r >= '\u202a' && r <= '\u202e' || r == '\u2066' || r == '\u2067' ||
		unicode.In(r, unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana, unicode.Nko)
}

// Link is a part that leads somewhere, such as "Goals" in "Choose its account on {place}.". href is as in
// a Row.
func Link(name, text, href string) Part { return Part{Name: name, Text: Isolated(text), Href: href} }

// Sentence is a message from the catalogue with values in it. Translators see one whole
// sentence, "You can spend {amount} until {day}.", and may reorder the values.
type Sentence struct {
	Key string
	// Count picks the plural form when Plural is set.
	Count  int
	Plural bool
	Parts  []Part
}

// Say returns a Sentence.
func Say(key string, parts ...Part) Sentence { return Sentence{Key: key, Parts: parts} }

// SayCount returns a Sentence whose wording depends on a number, available as {count}.
func SayCount(key string, count int, parts ...Part) Sentence {
	return Sentence{Key: key, Count: count, Plural: true, Parts: parts}
}

// Written is a sentence a person wrote, which has no message in the catalogue. Its words are Word
// parts and the values in it Figure parts; their names do not matter.
func Written(parts ...Part) Sentence { return Sentence{Parts: parts} }

// Marks around a value's position. They cannot be typed, so no message contains them.
const markOpen, markClose = "\x02", "\x03"

func (s Sentence) resolve(ctx context.Context, value func(i int, p Part) string) string {
	if s.Key == "" {
		var written strings.Builder
		for i, part := range s.Parts {
			written.WriteString(value(i, part))
		}
		return written.String()
	}
	args := make([]i18n.Arg, 0, len(s.Parts)+1)
	for i, part := range s.Parts {
		args = append(args, i18n.Str(part.Name, value(i, part)))
	}
	if s.Plural {
		args = append(args, Count("count", s.Count))
		return i18n.Plural(ctx, s.Key, float64(s.Count), args...)
	}
	return i18n.T(ctx, s.Key, args...)
}

// String returns the sentence as plain text, for titles and announcements.
func (s Sentence) String(ctx context.Context) string {
	return s.resolve(ctx, func(_ int, p Part) string { return p.Text })
}

// An amount stays in one piece. A day or a name breaks between its words, like the words around it: with
// large letters on a phone "Mar 22, 2027" is wider than the page.
var strongStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("font-weight: var(--fw-weight-bold); font-variant-numeric: lining-nums; white-space: nowrap"),
		css.AttrSel(`[data-words="true"]`, css.Decls("white-space: normal; overflow-wrap: anywhere")),
		css.AttrSel(`[data-tone="good"]`, css.Decls("color: var(--fw-emerald)")),
		css.AttrSel(`[data-tone="watch"]`, css.Decls("color: var(--fw-amber)")),
		css.AttrSel(`[data-tone="bad"]`, css.Decls("color: var(--fw-signal)")))
}}

// wordLink is a link among words. It breaks like them, and a finger can miss it by a little.
var wordLink = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("border-radius: var(--fw-radius-sm); color: var(--fw-blue); text-decoration: underline; text-underline-offset: var(--fw-size-underline-offset)"),
		css.Media(ds.Coarse, css.Decls("padding-block: 0.6em")), ds.FocusRing)
}}

// Nodes returns the sentence with its figures set in bold and its links.
func (s Sentence) Nodes(ctx context.Context) h.Item {
	return s.nodes(ctx, func(p Part) h.Node { return p.node(ctx) })
}

// counting is Nodes for the answer of a page: its figures count to their value.
func (s Sentence) counting(ctx context.Context) h.Item {
	return s.nodes(ctx, func(p Part) h.Node {
		if !p.Strong || p.words() || !counts(p.Text) {
			return p.node(ctx)
		}
		return p.strong(rolling(ctx, "answer "+p.Name, p.Text))
	})
}

func (s Sentence) nodes(ctx context.Context, draw func(Part) h.Node) h.Item {
	text := s.resolve(ctx, func(i int, _ Part) string { return markOpen + strconv.Itoa(i) + markClose })
	var out []h.Item
	for text != "" {
		before, rest, found := strings.Cut(text, markOpen)
		if before != "" {
			out = append(out, h.T(before))
		}
		if !found {
			break
		}
		index, after, _ := strings.Cut(rest, markClose)
		if i, err := strconv.Atoi(index); err == nil && i < len(s.Parts) {
			out = append(out, draw(s.Parts[i]))
		}
		text = after
	}
	return h.Group(out...)
}

func (p Part) node(ctx context.Context) h.Node {
	if p.Href != "" {
		return link(ctx, rx.Const(p.Href), wordLink.Sheet(), h.T(p.Text))
	}
	if !p.Strong {
		return h.T(p.Text)
	}
	return p.strong(h.T(p.Text))
}

func (p Part) strong(text h.Node) h.Node {
	return h.Strong(strongStyle.Sheet(), h.Attr("data-tone", string(p.Tone)), h.Data("words", boolText(p.words())), text)
}

// words tells a day or a name of several words from an amount.
func (p Part) words() bool {
	return strings.Contains(p.Text, " ") && strings.ContainsFunc(p.Text, unicode.IsLower)
}
