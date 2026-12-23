// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"
)

// placeKept is how long the place of something that left is remembered. What comes later than that is no
// longer seen as the same thing.
const placeKept = 400 * time.Millisecond

// Grown lets one thing grow out of another that has just left the page: a tile that opens in the
// workbench, a photo that opens large. It is an item of both, with the same key. Closing goes the same way
// back. Without motion the one simply takes the place of the other.
func Grown(ctx context.Context, key string) h.Item {
	m, ok := rx.Use(ctx, motionsKey)
	if !ok || key == "" {
		return h.Group()
	}
	return h.Group(
		h.OnMount(func(ctx context.Context, el *h.ElRef) {
			// What it grows from leaves in the same commit, before or after this.
			rx.AfterCommit(ctx, func() {
				from, left := m.takePlace(key)
				if !left || !m.moves(el) {
					return
				}
				if frames := growing(from, el.BoundingRect()); frames != nil {
					newMover(ctx, el).play(movement{time: changeTime, ease: easeOut, frames: frames}, nil)
				}
			})
		}),
		h.OnUnmount(func(el *h.ElRef) {
			if m.moves(el) {
				m.keepPlace(key, el.BoundingRect())
			}
		}))
}

// growing are the frames from one place to another, or nil when they are the same.
func growing(from, to h.Rect) []graphics.Keyframe {
	if from == to || to.Width <= 0 || to.Height <= 0 {
		return nil
	}
	share := func(a, b float64) string { return strconv.FormatFloat(a/b, 'f', 4, 64) }
	across := from.Left + from.Width/2 - to.Left - to.Width/2
	down := from.Top + from.Height/2 - to.Top - to.Height/2
	return []graphics.Keyframe{
		{"translate": px(across) + " " + px(down), "scale": share(from.Width, to.Width) + " " + share(from.Height, to.Height), "opacity": "0.4"},
		{"translate": "0 0", "scale": "1 1", "opacity": "1"},
	}
}

// keptPlace is where something stood when it left.
type keptPlace struct{ rect h.Rect }

func (m *motions) keepPlace(key string, rect h.Rect) {
	kept := &keptPlace{rect: rect}
	m.mu.Lock()
	m.places[key] = kept
	m.mu.Unlock()
	rx.After(m.app, placeKept, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.places[key] == kept {
			delete(m.places, key)
		}
	})
}

// takePlace returns where something stood that left a moment ago. Only one thing can grow from there.
func (m *motions) takePlace(key string) (h.Rect, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept, found := m.places[key]
	if !found {
		return h.Rect{}, false
	}
	delete(m.places, key)
	return kept.rect, true
}
