// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/web/scheduler"
)

// giveTurn returns after the browser had time to draw and to answer a tap. A timer alone does not give it
// that: Go runs one that is due before it goes back to the browser, and after a piece of work that took
// longer than the timer every timer is due. It is a variable for the tests.
var giveTurn = scheduler.Yield

// pacer runs the next piece of a longer work after a delay and a turn of the browser.
type pacer struct {
	mu   sync.Mutex
	next *time.Timer
}

// after runs step once, unless something is planned already, ctx ends or stop is called before.
func (p *pacer) after(ctx context.Context, delay time.Duration, step func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.next != nil || ctx.Err() != nil {
		return
	}
	var mine *time.Timer
	mine = time.AfterFunc(delay, func() {
		// Not with ctx: what is mounted by a tap has one that belongs to the tap, and that may not wait.
		_ = giveTurn(context.Background())
		p.mu.Lock()
		current := p.next == mine
		if current {
			p.next = nil
		}
		p.mu.Unlock()
		if current && ctx.Err() == nil {
			step()
		}
	})
	p.next = mine
}

// stop forgets what is planned.
func (p *pacer) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.next != nil {
		p.next.Stop()
		p.next = nil
	}
}
