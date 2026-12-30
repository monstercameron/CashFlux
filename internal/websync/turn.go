// SPDX-License-Identifier: MIT

package websync

import (
	"context"
	"time"
)

// turn is had by one at a time. It is a channel and not a sync.Mutex, so that waiting for it can end.
type turn chan struct{}

func newTurn() turn { return make(turn, 1) }

func (t turn) Lock()   { t <- struct{}{} }
func (t turn) Unlock() { <-t }

// takeTurn waits for the turn on behalf of a person who wants something other than syncing. When a sync has not
// finished after answerFor its calls to the server end, because the server may never answer. What was not sent by
// then stays written down as unsent, and the next sync sends it.
func (s *Sync) takeTurn() {
	enough := time.NewTimer(answerFor)
	defer enough.Stop()
	select {
	case s.turn <- struct{}{}:
	case <-enough.C:
		s.mu.Lock()
		s.endCalls()
		s.mu.Unlock()
		s.turn <- struct{}{}
	}
	s.mu.Lock()
	s.callsEnd, s.endCalls = context.WithCancel(s.bgCtx)
	s.mu.Unlock()
}

// limited is ctx for a call to the server, which ends after most or when somebody else has waited long enough.
func (s *Sync) limited(ctx context.Context, most time.Duration) (context.Context, context.CancelFunc) {
	ctx, end := context.WithTimeout(ctx, most)
	s.mu.Lock()
	others := s.callsEnd
	s.mu.Unlock()
	stop := context.AfterFunc(others, end)
	return ctx, func() { stop(); end() }
}
