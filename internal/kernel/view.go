// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

// maxAttempts bounds how often a read or a plan starts over because the data moved under it.
const maxAttempts = 5

// View is a read-only Reader pinned to one version.
type View struct {
	ctx  context.Context
	k    *Kernel
	base Version

	mu     sync.Mutex
	loaded map[string]*tableData
}

func (v *View) stagedIn(string) []*staged { return nil }

func (v *View) table(name string) (*tableData, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if data, ok := v.loaded[name]; ok {
		return data, nil
	}
	data, ok := v.k.cache.get(name, v.base)
	if !ok {
		if patched, pOK, err := v.k.cache.refresh(v.ctx, v.k.storage, name, v.base); err != nil {
			return nil, err
		} else if pOK {
			data, ok = patched, true
		}
	}
	if !ok {
		records, err := v.k.storage.List(v.ctx, v.base, name)
		if err != nil {
			return nil, err
		}
		data = newTableData(records, v.k.verify)
		v.k.cache.put(name, v.base, data)
	}
	v.loaded[name] = data
	return data, nil
}

func (v *View) record(table, id string) (json.RawMessage, error) {
	v.mu.Lock()
	data, ok := v.loaded[table]
	v.mu.Unlock()
	if !ok {
		data, ok = v.k.cache.get(table, v.base)
	}
	if ok && !data.has(id) {
		return nil, nil
	}
	return v.k.storage.Get(v.ctx, v.base, table, id)
}

// checkUnchanged reports a cached record that the reader's code altered in place.
func (v *View) checkUnchanged() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	for name, data := range v.loaded {
		data.mu.Lock()
		check := data.check
		data.mu.Unlock()
		if check == nil {
			continue
		}
		if err := check(); err != nil {
			v.k.cache.drop(name)
			return err
		}
	}
	return nil
}

// Query runs read against one consistent view of the dataset and returns its result. If the data
// changes while read is still loading, it starts over on the new version, so read must depend
// only on the Reader and its input.
func Query[T any](ctx context.Context, k *Kernel, read func(Reader) (T, error)) (T, error) {
	var zero T
	for range maxAttempts {
		view, err := k.view(ctx)
		if err != nil {
			return zero, err
		}
		result, err := guard(k, "query", func() (T, error) { return read(view) })
		if errors.Is(err, ErrStale) {
			continue
		}
		if err == nil {
			err = view.checkUnchanged()
		}
		if err != nil {
			return zero, err
		}
		return result, nil
	}
	return zero, ErrBusy
}

func (k *Kernel) view(ctx context.Context) (*View, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	base, err := k.storage.Version(ctx)
	if err != nil {
		return nil, err
	}
	return &View{ctx: ctx, k: k, base: base, loaded: make(map[string]*tableData)}, nil
}

// cache keeps the most recent form of each table, so an unchanged table is read and decoded once.
type cache struct {
	mu     sync.Mutex
	tables map[string]cached
}

type cached struct {
	version Version
	data    *tableData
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

func (c *cache) drop(table string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.tables, table)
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
	cur, ok := c.tables[table]
	return cur.data, ok && cur.version == at, nil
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
}
