// SPDX-License-Identifier: MIT

package design

import (
	"math"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

const (
	// tooSoon is how quickly a second press follows the first when a person means one: a double click.
	tooSoon = 500 * time.Millisecond
	// sameSpot is how far apart two such presses lie, in pixels.
	sameSpot = 16
)

// presses remembers the last press of a finger or a mouse. The first press can put something else under the finger:
// whoever tapped an account twice stood on the page of its transactions, because the button to it had come there. Such a
// second press does nothing. Pressing the same control again and again works as ever, and so do the keys.
type presses struct {
	mu   sync.Mutex
	at   time.Duration // since the page was opened
	x, y float64
	on   pressed
}

// pressed is what lies under a press.
type pressed interface{ same(other pressed) bool }

// second reports that a press belongs to the one before it and would hit something else. keep remembers it otherwise.
func (p *presses) second(at time.Duration, x, y float64, on pressed, keep bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.on != nil && at-p.at < tooSoon && math.Abs(x-p.x) <= sameSpot && math.Abs(y-p.y) <= sameSpot && !p.on.same(on) {
		return true
	}
	if keep {
		p.at, p.x, p.y, p.on = at, x, y, on
	}
	return false
}

// listen keeps second presses from everything on the page. near is any element of it. A list of choices opens when the
// button of the mouse goes down, so that is looked at too.
func (p *presses) listen(near *h.ElRef) h.Item {
	on := func(event string, keep bool) h.Item {
		return h.OnDocument(event, func(e h.Event) {
			if e.Detail() == 0 { // a key, or a press that another one stands for
				return
			}
			under, at := underPress(near, e.ClientX(), e.ClientY())
			if under != nil && p.second(at, e.ClientX(), e.ClientY(), under, keep) {
				e.PreventDefault()
				e.StopPropagation()
			}
		}, h.Capture())
	}
	return h.Group(on("mousedown", false), on("click", true))
}
