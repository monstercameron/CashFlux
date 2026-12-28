// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"errors"
	"time"
)

const (
	// answerFor is how long a person waits for the answer to a sign-in, a new password or a renewal.
	answerFor = 15 * time.Second
	// lateFor is how long after its beginning such an answer still counts.
	lateFor = 2 * time.Minute
)

// errSilent: there is no answer yet, and one that comes still counts.
var errSilent = errors.New("connection: the server has not answered yet")

// attempt is a sign-in or a new password on its way.
type attempt struct {
	stop context.CancelFunc
	over chan struct{}
}

// within does what a person waits for, and fails with errSilent after answerFor. What was begun then goes on, so that
// an answer that is only late is not lost. The next attempt ends the one before it.
func (s *service) within(ctx context.Context, do func(context.Context) (State, error)) (State, error) {
	waits, enough := context.WithTimeout(ctx, answerFor)
	defer enough()
	if before := s.giveUp(); before != nil {
		select {
		case <-before.over:
		case <-waits.Done(): // it still tells the server that its sign-in ends
			return State{}, errSilent
		}
	}
	work, stop := context.WithTimeout(ctx, lateFor)
	mine := &attempt{stop: stop, over: make(chan struct{})}
	s.mu.Lock()
	s.waiting = mine
	s.mu.Unlock()
	var state State
	var err error
	go func() {
		defer close(mine.over)
		defer stop()
		state, err = do(work)
	}()
	select {
	case <-mine.over:
		return state, err
	case <-waits.Done():
	}
	if ctx.Err() == nil {
		return State{}, errSilent
	}
	<-mine.over // nobody waits any more, and do has heard it too
	return state, err
}

// giveUp ends the attempt that is on its way, and returns it.
func (s *service) giveUp() *attempt {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting != nil {
		s.waiting.stop()
	}
	return s.waiting
}
