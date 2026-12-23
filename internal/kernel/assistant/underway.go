// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"sync"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// running are the requests that are under way on this device, so that they end when the person takes back
// what they agreed to.
type running struct {
	mu  sync.Mutex
	all map[*underWay]struct{}
}

// underWay is one request: for which conversation, of which helper if it is one, and what it sends.
type underWay struct {
	conversation, helper string
	share                Share
	stop                 context.CancelFunc
}

// begin is called before a request is allowed, so that there is no moment in which taking the consent back
// misses it. end is called when it is over.
func (r *running) begin(ctx context.Context) (asking context.Context, one *underWay, end func()) {
	asking, stop := context.WithCancel(ctx)
	one = &underWay{stop: stop}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.all == nil {
		r.all = map[*underWay]struct{}{}
	}
	r.all[one] = struct{}{}
	return asking, one, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.all, one)
		stop()
	}
}

// allowed notes what a request is for and what it sends.
func (r *running) allowed(one *underWay, conversation, helper string, share Share) {
	r.mu.Lock()
	defer r.mu.Unlock()
	one.conversation, one.helper, one.share = conversation, helper, share
}

// withdraw ends the requests for a conversation or of a helper that send more than share.
func (r *running) withdraw(id string, share Share) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for one := range r.all {
		if id != "" && (one.conversation == id || one.helper == id) && !covers(share, one.share) {
			one.stop()
		}
	}
}

// switchedOff reports whether the service that was asked is not the one of the settings any more, or
// whether nobody can tell.
func (s service) switchedOff(ctx context.Context, asked Connection) bool {
	now, err := s.connection(ctx)
	return err != nil || now.State == Off || now.State == NoService || now.Address != asked.Address
}

// withdrawn reports whether somebody took back what a request was allowed to send. It may have been on
// another device, where the request was not stopped. share is what the conversation allows now.
func withdrawn(b *books, p prepared, share Share) (bool, error) {
	if p.helper == "" || !covers(share, p.share) {
		return !covers(share, p.share), nil
	}
	h, err := b.helper(p.helper)
	if errors.Is(err, kernel.ErrNotFound) {
		return true, nil
	}
	return !h.on() || !covers(h.share, p.share), err
}
