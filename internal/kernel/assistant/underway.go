// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// running are the requests that are under way on this device, so that they end when the person takes back
// what they agreed to.
type running struct {
	mu  sync.Mutex
	all map[*underWay]struct{}
	// shown is the service that the last preview of a helper named, by the id of the helper.
	shown map[string]string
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

// show notes which service a preview of a helper named.
func (r *running) show(id, service string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.shown == nil {
		r.shown = map[string]string{}
	}
	r.shown[id] = service
}

// showed reports whether the last preview of a helper named this service, or there was none.
func (r *running) showed(id, service string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	last, ok := r.shown[id]
	return !ok || last == service
}

// identity stands for the service that gets what is sent: for its address, and whether the household's
// server is in between. It is empty while there is none, and the address cannot be read from it.
func (c Connection) identity() string {
	if c.Address == "" || c.State == Off || c.State == NoService {
		return ""
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%t %s", c.ByServer, c.Address))
	return hex.EncodeToString(sum[:16])
}

// allowed is what a service may see of a conversation. What was agreed for another one, or without naming one,
// does not count.
func allowed(c domain.Conversation, service string) Share {
	if service == "" || c.Service != service {
		return Nothing
	}
	return Share(c.Share)
}

// moved reports whether a conversation was allowed for another service than the one of the settings.
func moved(c domain.Conversation, service string) bool {
	return service != "" && Share(c.Share) != Nothing && c.Service != service
}

// consent returns the service that may see share from now on. had is what was agreed for the service was.
// The person agrees to the service that the last preview named, so nothing is added when the settings changed
// since, and seen is false. Less is always allowed.
func consent(seen bool, had, share Share, was, service string) (string, error) {
	more := !covers(had, share)
	switch {
	case !seen && share != Nothing && (more || share == had):
		return was, kernel.ErrConflict
	case service == "" && more:
		return "", nil // nobody could say who would get it
	case service != "" && seen:
		return service, nil
	}
	return was, nil
}

// switchedOff reports whether the service that was asked is not the one of the settings any more, or
// whether nobody can tell.
func (s service) switchedOff(ctx context.Context, asked Connection) bool {
	now, err := s.connection(ctx)
	return err != nil || now.State == Off || now.State == NoService || now.Address != asked.Address
}

// withdrawn reports whether somebody took back what a request was allowed to send to a service. It may have
// been on another device, where the request was not stopped. c is the conversation as it is now.
func withdrawn(b *books, p prepared, c domain.Conversation, service string) (bool, error) {
	if left := covers(allowed(c, service), p.share); p.helper == "" || !left {
		return !left, nil
	}
	h, err := b.helper(p.helper)
	if errors.Is(err, kernel.ErrNotFound) {
		return true, nil
	}
	return !h.on() || !covers(h.share, p.share) || h.service != service, err
}
