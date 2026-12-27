// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// Picture is the drawing of a Showpiece. LinePicture, ReasonsPicture and PacePicture make one, and
// ChartPicture takes a chart of Widgets.
type Picture struct {
	// parts are what the drawing can read out, in the order of the arrow keys. Nil: it does that by
	// itself.
	parts rx.Getter[[]PicturePart]
	// begin gets the context of the frame before anything is read, for the words in parts. It may
	// be nil.
	begin func(context.Context)
	// rest is the id of the part that is read out while nobody points at one.
	rest rx.Getter[string]
	draw func(context.Context, *stage) h.Node
	// bare has no line under it that reads out, because the drawing says everything already.
	bare bool
	// still has nothing to point at or to press, for a place that leads to the numbers as a whole.
	still bool
	// list and columns are the words for the table behind a picture that is not about amounts: what
	// opens it, and the titles of name, value and note.
	list    kit.Text
	columns [3]kit.Text
	// stretch lets people choose from one part to another.
	stretch *Stretch
}

// ChartPicture puts a chart of Widgets into a Showpiece. It is drawn in the direction of time, reads
// itself out and brings its own table.
func ChartPicture(chart func(context.Context) h.Node) Picture {
	return Picture{bare: true, draw: func(ctx context.Context, s *stage) h.Node { return Drawn(ctx, s.name, chart) }}
}

// PicturePart is one thing a drawing can read out: "Fri, Dec 25", "$4,120.00", "Car payment
// −$620.00".
type PicturePart struct {
	ID, Name, Value, Note string
	Tone                  Tone
	// whole is the note without anything left out, for the table. Empty: Note is all of it.
	whole string
	// at is its place along the drawing, from 0 to 1.
	at float64
}

// morsel is a stretch of a text. A whole one stays on one line.
type morsel struct {
	at    int
	text  string
	whole bool
}

// morsels sets the words with a minus apart. Browsers may break between a minus and the sign of a
// currency.
func morsels(text string) []morsel {
	var out []morsel
	add := func(part string, whole bool) {
		if part != "" {
			out = append(out, morsel{len(out), part, whole})
		}
	}
	for rest := text; rest != ""; {
		at := strings.IndexRune(rest, '\u2212')
		if at < 0 {
			add(rest, false)
			break
		}
		from := strings.LastIndexByte(rest[:at], ' ') + 1
		to := len(rest)
		if space := strings.IndexByte(rest[at:], ' '); space >= 0 {
			to = at + space
		}
		add(rest[:from], false)
		add(rest[from:to], true)
		rest = rest[to:]
	}
	return out
}

var wholeStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("white-space: nowrap")) }}

// unbroken shows a text and keeps each minus on the line of its amount. The text itself stays as it
// is, for whoever copies it, searches the page or has it read out.
func unbroken(text rx.Getter[string]) h.Node {
	return h.ForSlice(func(t *rx.Track) []morsel { return morsels(text(t)) },
		func(m morsel) string { return strconv.Itoa(m.at) + strconv.FormatBool(m.whole) },
		func(a, z morsel) bool { return a == z },
		func(_ context.Context, item rx.Read[morsel], _ rx.Read[int]) h.Node {
			say := h.Text(func(t *rx.Track) string { return item.Get(t).text })
			if item.Peek().whole {
				return h.Span(wholeStyle.Sheet(), say)
			}
			return h.Span(say)
		})
}

// spoken is a part in one breath.
func (p PicturePart) spoken() string {
	text := p.Name + ": " + p.Value
	if p.Note != "" {
		text += ", " + p.Note
	}
	return text
}

type activePart struct {
	part    PicturePart
	pointed bool
}

// stage is what a drawing gets from the Showpiece around it.
type stage struct {
	name       string // of the showpiece, for what the app remembers
	parts      rx.Getter[[]PicturePart]
	rest       rx.Getter[string]
	activeMemo rx.Getter[activePart]
	worstMemo  rx.Getter[PicturePart]
	// pointed is the id of the part under the pointer, the finger or the arrow keys.
	pointed *rx.Signal[string]
	label   rx.Getter[string]
	choose  func(id string) // nil when the parts lead nowhere
	// linked says whether the link under the drawing opens a part. Nil: there is no such link.
	linked  func(id string) bool
	stretch *stretching // nil when no stretch can be chosen
	still   bool        // see Picture
	// finger is true when a finger touched the drawing last. A click does not say what it came from
	// (monstercameron/GoWebFrameWerks#239).
	finger bool
}

// once works out the parts and the resting one a single time for everything on the stage that reads them,
// and again when their data or the language changes. Without it every day of a month asked for all days.
func (s *stage) once(ctx context.Context) *stage {
	parts, rest, language := s.parts, s.rest, i18n.Locale(ctx)
	s.parts = rx.NewMemoEqual(ctx, slices.Equal[[]PicturePart], func(t *rx.Track) []PicturePart {
		language(t) // the words of a part follow it without saying so
		return parts(t)
	}).Get
	s.rest = rx.NewMemo(ctx, rest).Get
	s.activeMemo = rx.NewMemo(ctx, func(t *rx.Track) activePart {
		part, pointed := s.computeActive(t)
		return activePart{part: part, pointed: pointed}
	}).Get
	s.worstMemo = rx.NewMemo(ctx, func(t *rx.Track) PicturePart { return longestPart(s.parts(t)) }).Get
	return s
}

// active returns the part that is read out now, and whether somebody points at it.
func (s *stage) active(t *rx.Track) (part PicturePart, pointed bool) {
	if s.activeMemo != nil && s.stretch == nil {
		now := s.activeMemo(t)
		return now.part, now.pointed
	}
	return s.computeActive(t)
}

func (s *stage) computeActive(t *rx.Track) (part PicturePart, pointed bool) {
	id := s.pointed.Get(t)
	if s.stretch != nil {
		if whole, chosen := s.stretch.part(t); chosen && (id == "" || s.stretch.held != "") {
			return whole, false
		}
	}
	parts := s.parts(t)
	if id != "" {
		if i := slices.IndexFunc(parts, func(p PicturePart) bool { return p.ID == id }); i >= 0 {
			return parts[i], true
		}
	}
	if want := s.rest(t); want != "" {
		if i := slices.IndexFunc(parts, func(p PicturePart) bool { return p.ID == want }); i >= 0 {
			return parts[i], want == id
		}
	}
	return PicturePart{}, false
}

var readerStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("position: absolute; inset: 0; border-radius: var(--fw-radius-sm); touch-action: pan-y; cursor: crosshair"), ds.FocusRing)
}}

// reader lies over a drawing and finds the part a person points at. To a screen reader and to the
// keyboard it is a slider along the drawing, which says each part.
func (s *stage) reader() h.Node {
	return s.readerBy(func(e h.Event, r h.Rect) string {
		return nearestPart(s.parts(rx.Untracked()), e.OffsetX()/r.Width)
	})
}

// readerBy is reader for a drawing that is not read from left to right. find says which part lies
// under the pointer, on a surface of this size.
func (s *stage) readerBy(find func(h.Event, h.Rect) string) h.Node {
	if s.still {
		return h.Span(ds.SrOnly, h.Text(func(t *rx.Track) string { now, _ := s.active(t); return now.spoken() }))
	}
	surface := &h.ElRef{}
	point := func(e h.Event) {
		if r := surface.BoundingRect(); r.Width > 0 && len(s.parts(rx.Untracked())) > 0 {
			s.pointed.Set(find(e, r))
		}
	}
	extra := h.Group()
	if s.stretch != nil {
		extra = s.stretch.listen(point)
	}
	return h.Div(readerStyle.Sheet(), h.Ref(surface), extra, h.Role("slider"), h.TabIndex(0), h.BindAttr("aria-label", s.label),
		h.Aria("valuemin", "1"), h.BindAttr("aria-valuemax", func(t *rx.Track) string { return strconv.Itoa(max(len(s.parts(t)), 1)) }),
		h.BindAttr("aria-valuenow", func(t *rx.Track) string {
			now, _ := s.active(t)
			return strconv.Itoa(max(slices.IndexFunc(s.parts(t), func(p PicturePart) bool { return p.ID == now.ID }), 0) + 1)
		}),
		h.BindAttr("aria-valuetext", func(t *rx.Track) string {
			if now, _ := s.active(t); now.ID != "" {
				return now.spoken()
			}
			return ""
		}),
		h.OnPointerMove(point), h.OnPointerDown(func(e h.Event) {
			s.finger = e.PointerType() == "touch"
			point(e)
		}),
		h.OnClick(func(h.Event) {
			// A finger only points. The link under the picture opens what it pointed at.
			if now, pointed := s.active(rx.Untracked()); s.choose != nil && s.stretch == nil && pointed && !s.finger {
				s.choose(now.ID)
			}
		}),
		h.OnPointerLeave(func(e h.Event) {
			// A finger leaves by letting go. What it pointed at stays to be read.
			if e.PointerType() != "touch" {
				s.pointed.Set("")
			}
		}),
		h.OnBlur(func(h.Event) {
			// The focus may be on its way to the link that opens the part, by a tap or with Tab.
			if s.linked == nil || !s.linked(s.pointed.Peek()) {
				s.pointed.Set("")
			}
		}),
		h.OnKeyDown(s.steer))
}

// strides are the keys that go through a picture, and by how many parts.
var strides = map[string]int{"ArrowRight": 1, "ArrowUp": 1, "ArrowLeft": -1, "ArrowDown": -1, "PageUp": 7, "PageDown": -7, "Home": -math.MaxInt32, "End": math.MaxInt32}

// steer is what the keys do in a picture.
func (s *stage) steer(e h.Event) {
	by, known := strides[e.Key()]
	switch {
	case e.Key() == "Escape" && s.stretch != nil && s.stretch.clear():
	case e.Key() == "Escape" && s.pointed.Peek() != "":
		s.pointed.Set("")
	case e.Key() == "Enter" && s.choose != nil:
		now, _ := s.active(rx.Untracked())
		s.choose(now.ID)
	case !known || e.CtrlKey() || e.MetaKey() || e.AltKey():
		return
	case s.stretch != nil:
		s.stretch.walk(e.ShiftKey(), func() { s.step(by) })
	default:
		s.step(by)
	}
	e.PreventDefault()
}

// step points at the part that is so many parts away from the one read out.
func (s *stage) step(by int) {
	parts := s.parts(rx.Untracked())
	if len(parts) == 0 {
		return
	}
	now, _ := s.active(rx.Untracked())
	i := slices.IndexFunc(parts, func(p PicturePart) bool { return p.ID == now.ID })
	if i < 0 {
		i = len(parts) - 1
	}
	s.pointed.Set(parts[min(max(i+by, 0), len(parts)-1)].ID)
}

func nearestPart(parts []PicturePart, at float64) string {
	best := parts[0]
	for _, p := range parts[1:] {
		if math.Abs(p.at-at) < math.Abs(best.at-at) {
			best = p
		}
	}
	return best.ID
}

// ruling returns the amounts at which a drawing gets a line across, like the rules of ledger paper:
// two to four round numbers between low and high.
func ruling(low, high float64) []float64 {
	span := high - low
	if !(span > 0) || math.IsInf(span, 0) {
		return nil
	}
	unit := 1.0
	for unit*10 <= span {
		unit *= 10
	}
	for unit > span {
		unit /= 10
	}
	step := unit * 10
	for _, times := range []float64{5, 2.5, 2, 1, 0.5, 0.25, 0.2} {
		if span/(unit*times) > 4 {
			break
		}
		step = unit * times
	}
	first := int(low / step)
	if float64(first)*step < low {
		first++
	}
	var out []float64
	for i := first; float64(i)*step <= high; i++ {
		out = append(out, float64(i)*step)
	}
	return out
}
