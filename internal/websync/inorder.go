// SPDX-License-Identifier: MIT

package websync

import "sync"

// InOrder runs what it is given one after the other, away from whoever gives it. A browser's own
// callback must not wait: Notify… reads saved data, and the browser cannot hand that over before the
// callback has ended. The order stays, so "offline" can never be heard after the "online" that ended it.
// The zero value is ready.
type InOrder struct {
	mu      sync.Mutex
	waiting []func()
	running bool
}

// Do puts work at the end of the row and returns at once.
func (o *InOrder) Do(work func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.waiting = append(o.waiting, work)
	if !o.running {
		o.running = true
		go o.run()
	}
}

func (o *InOrder) run() {
	for {
		o.mu.Lock()
		if len(o.waiting) == 0 {
			o.waiting, o.running = nil, false
			o.mu.Unlock()
			return
		}
		next := o.waiting[0]
		o.waiting = o.waiting[1:]
		o.mu.Unlock()
		next()
	}
}
