// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
)

// answerRoom keeps the switch of the month where it is. In a wide window it stands below the answer, which has one
// line in one month and three in another: the answer keeps the room of the highest one that a person has seen here,
// so that a second press on "Previous month" meets the same button.
type answerRoom struct {
	room *rx.Signal[float64]
	// width and height are what the answer takes now. shown says that it is one, and not the room for one.
	width, height float64
	shown         bool
	subject       string
}

func newAnswerRoom(ctx context.Context, now rx.Getter[Opening]) *answerRoom {
	l := &answerRoom{room: rx.New(0.0)}
	rx.WatchSync(ctx, func(t *rx.Track) {
		cur := now(t)
		l.changes(!cur.Pending, cur.Subject)
	})
	return l
}

// changes hears that another answer comes, before it is drawn.
func (l *answerRoom) changes(shown bool, subject string) {
	if shown && subject != l.subject {
		l.subject = subject
		l.height = 0
		l.room.Set(0)
	} else if l.shown && l.height > l.room.Peek() {
		l.room.Set(l.height)
	}
	l.shown = shown
}

// measured takes the size of the answer. In a window of another width its lines are others.
func (l *answerRoom) measured(width, height float64) {
	if math.Abs(width-l.width) > 1 {
		l.room.Set(0)
	}
	l.width, l.height = width, height
}

func (l *answerRoom) items() []h.Item {
	return []h.Item{
		css.BindProp("--held", func(t *rx.Track) string { return strconv.FormatFloat(l.room.Get(t), 'f', 1, 64) + "px" }),
		h.OnMount(func(ctx context.Context, el *h.ElRef) {
			size := observers.ElementSize(ctx, el)
			rx.WatchSync(ctx, func(t *rx.Track) {
				if now := size(t); now.Width > 0 {
					l.measured(now.Width, now.Height)
				}
			})
		}),
	}
}
