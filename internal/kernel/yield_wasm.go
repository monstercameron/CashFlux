// SPDX-License-Identifier: MIT

//go:build js && wasm

package kernel

import (
	"context"
	"sync"
	"time"
)

// Long work goes on for turnEvery and then leaves the browser at least turnPause to draw and to answer a
// tap.
//
// The pause must not be 0. Go runs a timer that is due before it asks whether anything is left to do, so
// it never goes back to the browser for one, and the whole work is a single pause.
const (
	turnEvery = 30 * time.Millisecond
	turnPause = time.Millisecond
)

// turns hands the browser its turns. Go goes back to the browser only when nothing is left to do, so
// everybody who does long work stops together. If one stopped while another went on, the pause would be
// over before the other stops, and the browser would wait for both.
type turns struct {
	mu    sync.Mutex
	due   *time.Timer   // fires when the browser is due for a turn
	over  chan struct{} // closes when the turn is over, and is nil when the browser has none
	pause *time.Timer   // ends the turn when nobody hands it over, and is nil otherwise
}

var browser = turns{due: time.NewTimer(0)}

// yieldChunk gives the browser a turn when it is due for one, or waits with those who do already.
// give hands the turn over, and is Config.GiveTurn.
func yieldChunk(ctx context.Context, give func(context.Context) error) error {
	return browser.turn(ctx, give)
}

func (b *turns) turn(ctx context.Context, give func(context.Context) error) error {
	b.mu.Lock()
	if b.over == nil {
		select {
		case <-b.due.C:
			b.begin(give)
		default:
			b.mu.Unlock()
			return ctx.Err()
		}
	} else if b.pause != nil {
		b.pause.Reset(turnPause) // it begins when the last one stops
	}
	over := b.over
	b.mu.Unlock()
	return wait(ctx, over)
}

func (b *turns) begin(give func(context.Context) error) {
	b.over, b.pause = make(chan struct{}), nil
	if give == nil {
		b.pause = time.AfterFunc(turnPause, b.end)
		return
	}
	go func() {
		// Not with the context of a reader: the turn is everybody's, and goes on when one of them leaves. An
		// error means that the browser cannot give one, and then nobody waits for it.
		_ = give(context.Background())
		b.end()
	}()
}

// end lets everybody go on. It can run twice for one turn, when somebody stopped just as it was over.
func (b *turns) end() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.over == nil {
		return
	}
	close(b.over)
	b.over = nil
	b.due.Reset(turnEvery)
}

const chunkReadsEnabled = true
