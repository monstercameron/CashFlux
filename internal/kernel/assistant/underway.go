// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"sync"

	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// running are the requests that are under way on this device, so that they end when the person takes back
// what they agreed to.
type running struct {
	mu  sync.Mutex
	all map[*underWay]struct{}
	// shown is what the last preview of a conversation or a helper named, by its id.
	shown map[string]preview
}

// preview is what a person saw named: the service, and the kinds of data.
type preview struct {
	service string
	kinds   []string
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

// show notes what a preview of a conversation or a helper named.
func (r *running) show(id, service string, sends []Item) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.shown == nil {
		r.shown = map[string]preview{}
	}
	r.shown[id] = preview{service, kindsOf(sends)}
}

// showed reports whether the last preview of a helper named this service, or there was none.
func (r *running) showed(id, service string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	last, ok := r.shown[id]
	return !ok || last.service == service
}

// told returns the kinds of data that the last preview named for this service.
func (r *running) told(id, service string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if last := r.shown[id]; last.service == service {
		return last.kinds
	}
	return nil
}

// kindsOf are the kinds of data that a consent has to name. The question and the conversation it stands in are what the
// person sees anyway.
func kindsOf(sends []Item) []string {
	var out []string
	for _, item := range sends {
		if item.Kind != ItemQuestion && item.Kind != ItemTalk {
			out = append(out, string(item.Kind))
		}
	}
	return out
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
func (s service) switchedOff(ctx context.Context, asked aidesk.Connection) bool {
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
