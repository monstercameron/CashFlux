// SPDX-License-Identifier: MIT

package keep

import (
	"sync"

	"github.com/monstercameron/CashFlux/internal/saved"
)

// readCache remembers small non-household records that are read on every kernel
// call (such as member PINs and the active member). It is strictly opt-in via
// KeepCached, used only when the caller also drops entries on cross-tab changes
// and supplies a bypass check for locked or unreadable storage.
//
// Lock order: Place.mu may be held while taking cache.mu, never the reverse.
type readCache struct {
	mu     sync.Mutex
	keys   map[string]bool
	values map[string]string
	gen    uint64
	bypass func(name string) bool
}

// KeepCached enables in-memory caching of the named non-household keys. Call it
// only after registering cross-tab invalidation watchers that call Forget.
// bypass must report true whenever storage is locked or unreadable so reads fail
// closed instead of returning a cached value. The household dataset and the AI
// key are always ignored.
func (p *Place) KeepCached(bypass func(name string) bool, names ...string) {
	p.cache.configure(bypass, names...)
}

// Forget removes names from the read cache so the next Get reads from the disk.
// It is safe to call from a browser callback because it never waits for disk I/O
// or for Place.mu.
func (p *Place) Forget(names ...string) {
	p.cache.forget(names...)
}

func (c *readCache) configure(bypass func(name string) bool, names ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.keys == nil {
		c.keys = make(map[string]bool, len(names))
	}
	if c.values == nil {
		c.values = make(map[string]string, len(names))
	}
	c.bypass = bypass
	for _, name := range names {
		if name == "" || name == saved.DatasetKey || name == saved.AIKey {
			continue
		}
		c.keys[name] = true
	}
	c.gen++
}

func (c *readCache) lookup(name string) (string, bool) {
	c.mu.Lock()
	if !c.keys[name] {
		c.mu.Unlock()
		return "", false
	}
	bypass := c.bypass
	value, ok := c.values[name]
	c.mu.Unlock()
	// Run bypass outside c.mu in case it inspects storage state under another lock.
	if bypass != nil && bypass(name) {
		return "", false
	}
	return value, ok
}

func (c *readCache) token(name string) (uint64, bool) {
	c.mu.Lock()
	if !c.keys[name] {
		c.mu.Unlock()
		return 0, false
	}
	gen, bypass := c.gen, c.bypass
	c.mu.Unlock()
	if bypass != nil && bypass(name) {
		return 0, false
	}
	return gen, true
}

func (c *readCache) store(name string, gen uint64, value string) {
	c.mu.Lock()
	bypass := c.bypass
	ok := c.keys[name] && c.gen == gen
	c.mu.Unlock()
	if !ok || (bypass != nil && bypass(name)) {
		return
	}
	c.mu.Lock()
	if c.keys[name] && c.gen == gen {
		c.values[name] = value
	}
	c.mu.Unlock()
}

func (c *readCache) forget(names ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.keys) == 0 {
		return
	}
	dropped := false
	for _, name := range names {
		if c.keys[name] {
			delete(c.values, name)
			dropped = true
		}
	}
	if dropped {
		c.gen++
	}
}

func (c *readCache) forgetMap(values map[string]string) (uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.keys) == 0 {
		return 0, false
	}
	dropped := false
	for name := range values {
		if c.keys[name] {
			delete(c.values, name)
			dropped = true
		}
	}
	if dropped {
		c.gen++
	}
	return c.gen, dropped
}

func (c *readCache) replace(values map[string]string, gen uint64) {
	c.mu.Lock()
	bypass := c.bypass
	same := c.gen == gen
	var names []string
	if same {
		for name := range values {
			if c.keys[name] {
				names = append(names, name)
			}
		}
	}
	c.mu.Unlock()
	if !same || len(names) == 0 {
		return
	}
	for _, name := range names {
		if bypass != nil && bypass(name) {
			continue
		}
		c.mu.Lock()
		if c.keys[name] && c.gen == gen {
			c.values[name] = values[name]
		}
		c.mu.Unlock()
	}
}

func (c *readCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.values)
	c.gen++
}
