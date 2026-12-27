// SPDX-License-Identifier: MIT

package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"sync"
)

// cache keeps the most recent form of each table, so an unchanged table is read and decoded once.
type cache struct {
	mu      sync.Mutex
	tables  map[string]cached
	raw     map[string]cachedRaw
	derived map[string]derivedEntry
	seq     uint64
	latest  Version
	useSeq  uint64
	flights map[flight]chan struct{}
	builds  map[building]chan struct{} // see Cached
}

// flight is one table that a reader is reading from storage.
type flight struct {
	table   string
	version Version
}

// takeOff says that the caller reads the table now. When somebody already does, it returns what closes
// when they are done, and the caller looks into the cache again after that.
func (c *cache) takeOff(f flight) (others <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if done, busy := c.flights[f]; busy {
		return done
	}
	if c.flights == nil {
		c.flights = make(map[flight]chan struct{})
	}
	c.flights[f] = make(chan struct{})
	return nil
}

// land ends what takeOff began, whether the table was read or not.
func (c *cache) land(f flight) {
	c.mu.Lock()
	defer c.mu.Unlock()
	close(c.flights[f])
	delete(c.flights, f)
}

// wait returns when done closes, or with an error when ctx ends before.
func wait(ctx context.Context, done <-chan struct{}) error {
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type cached struct {
	version Version
	data    *tableData
}

type rawState uint8

const (
	rawMiss rawState = iota
	rawHit
	rawTooLarge
)

type cachedRaw struct {
	version  Version
	records  map[string]json.RawMessage
	bytes    int
	tooLarge bool
}

func (c *cache) get(table string, at Version) (*tableData, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.tables[table]
	return entry.data, ok && entry.version == at
}

func (c *cache) put(table string, at Version, data *tableData) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.tables[table]; !ok || entry.version <= at {
		c.tables[table] = cached{version: at, data: data}
	}
}

func (c *cache) getRaw(table string, at Version) (map[string]json.RawMessage, rawState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.raw[table]
	if !ok || entry.version != at {
		return nil, rawMiss
	}
	if entry.tooLarge {
		return nil, rawTooLarge
	}
	return entry.records, rawHit
}

func (c *cache) putRaw(table string, at Version, records map[string]json.RawMessage, bytes int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.raw[table]; !ok || entry.version <= at {
		c.raw[table] = cachedRaw{version: at, records: records, bytes: bytes}
	}
}

func (c *cache) putRawTooLarge(table string, at Version) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.raw[table]; !ok || entry.version <= at {
		c.raw[table] = cachedRaw{version: at, tooLarge: true}
	}
}

func (c *cache) drop(table string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.tables, table)
	delete(c.raw, table)
	c.dropDerivedLocked(table)
}

const maxPatchChanges = 128

// changeReader is optionally implemented by a Storage that can supply record transitions between
// two versions so cached tables decode only changed records instead of reloading completely.
type changeReader interface {
	Changes(ctx context.Context, from, at Version, limit int) ([]Change, bool, error)
}

func groupChanges(changes []Change) map[string][]Change {
	grouped := make(map[string][]Change)
	for _, change := range changes {
		grouped[change.Table] = append(grouped[change.Table], change)
	}
	return grouped
}

func (c *cache) refresh(ctx context.Context, store Storage, table string, at Version) (*tableData, bool, error) {
	cr, ok := store.(changeReader)
	if !ok {
		return nil, false, nil
	}
	c.mu.Lock()
	entry, found := c.tables[table]
	c.mu.Unlock()
	if !found || entry.version >= at || !entry.data.patchable() {
		return nil, false, nil
	}
	from := entry.version
	changes, ok, err := cr.Changes(ctx, from, at, maxPatchChanges)
	if err != nil || !ok {
		return nil, false, err
	}
	grouped := groupChanges(changes)
	c.mu.Lock()
	defer c.mu.Unlock()
	for name, cur := range c.tables {
		if cur.version != from {
			continue
		}
		if patched, ok := cur.data.applyChanges(grouped[name]); ok {
			c.tables[name] = cached{version: at, data: patched}
		} else {
			delete(c.tables, name)
		}
	}
	c.applyRawLocked(from, at, grouped)
	c.advanceDerivedLocked(from, at, grouped)
	cur, ok := c.tables[table]
	return cur.data, ok && cur.version == at, nil
}

func (c *cache) refreshRaw(ctx context.Context, store Storage, table string, at Version) (map[string]json.RawMessage, rawState, error) {
	cr, ok := store.(changeReader)
	if !ok {
		return nil, rawMiss, nil
	}
	c.mu.Lock()
	entry, found := c.raw[table]
	c.mu.Unlock()
	if !found || entry.version >= at {
		return nil, rawMiss, nil
	}
	from := entry.version
	changes, ok, err := cr.Changes(ctx, from, at, maxPatchChanges)
	if err != nil {
		return nil, rawMiss, err
	}
	if !ok {
		c.mu.Lock()
		if cur, exists := c.raw[table]; exists && cur.version == from {
			delete(c.raw, table)
		}
		c.mu.Unlock()
		return nil, rawMiss, nil
	}
	grouped := groupChanges(changes)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.applyRawLocked(from, at, grouped)
	cur, ok := c.raw[table]
	if !ok || cur.version != at {
		return nil, rawMiss, nil
	}
	if cur.tooLarge {
		return nil, rawTooLarge, nil
	}
	return cur.records, rawHit, nil
}

// mayShrink reports whether any change removes or shortens a record, allowing a previously
// oversized raw cache table to be retried on the next lookup.
func mayShrink(changes []Change) bool {
	for _, ch := range changes {
		if ch.After == nil || (ch.Before != nil && len(ch.After) < len(ch.Before)) {
			return true
		}
	}
	return false
}

func (c *cache) applyRawLocked(base, next Version, grouped map[string][]Change) {
	for table, entry := range c.raw {
		if entry.version != base {
			if len(grouped[table]) > 0 {
				delete(c.raw, table)
			}
			continue
		}
		tableChanges := grouped[table]
		if len(tableChanges) == 0 {
			entry.version = next
			c.raw[table] = entry
			continue
		}
		if entry.tooLarge {
			if mayShrink(tableChanges) {
				delete(c.raw, table)
				continue
			}
			entry.version = next
			c.raw[table] = entry
			continue
		}
		updated := maps.Clone(entry.records)
		size := entry.bytes
		for _, ch := range tableChanges {
			if old, existed := updated[ch.ID]; existed {
				size -= len(old)
			}
			if ch.After == nil {
				delete(updated, ch.ID)
			} else {
				cloned := bytes.Clone(ch.After)
				updated[ch.ID] = cloned
				size += len(cloned)
			}
		}
		if size > maxRawCacheBytes {
			c.raw[table] = cachedRaw{version: next, tooLarge: true}
			continue
		}
		c.raw[table] = cachedRaw{version: next, records: updated, bytes: size}
	}
}

// advance moves the tables a commit did not touch from its base version to its new version, and
// incrementally patches touched decoded tables when possible. The commit was accepted at base, so
// nothing else can have changed them in between.
func (c *cache) advance(base, next Version, changes []Change) {
	grouped := groupChanges(changes)
	c.mu.Lock()
	defer c.mu.Unlock()
	for table, entry := range c.tables {
		if entry.version != base {
			if _, touched := grouped[table]; touched {
				delete(c.tables, table)
			}
			continue
		}
		tableChanges := grouped[table]
		if len(tableChanges) == 0 {
			entry.version = next
			c.tables[table] = entry
			continue
		}
		if patched, ok := entry.data.applyChanges(tableChanges); ok {
			c.tables[table] = cached{version: next, data: patched}
		} else {
			delete(c.tables, table)
		}
	}
	c.applyRawLocked(base, next, grouped)
	c.advanceDerivedLocked(base, next, grouped)
}
