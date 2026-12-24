// SPDX-License-Identifier: MIT

package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync"
)

// maxAttempts bounds how often a read or a plan starts over because the data moved under it.
const maxAttempts = 5

// View is a read-only Reader pinned to one version.
type View struct {
	ctx     context.Context
	k       *Kernel
	base    Version
	noChunk bool

	mu           sync.Mutex
	loaded       map[string]*tableData
	records      map[recordKey]json.RawMessage
	readTrackers []map[string]struct{}
}

func (v *View) pushReadTracker(t map[string]struct{}) {
	v.mu.Lock()
	v.readTrackers = append(v.readTrackers, t)
	v.mu.Unlock()
}

func (v *View) popReadTracker() {
	v.mu.Lock()
	v.readTrackers = v.readTrackers[:len(v.readTrackers)-1]
	v.mu.Unlock()
}

func (v *View) hasReadTrackers() bool {
	v.mu.Lock()
	has := len(v.readTrackers) > 0
	v.mu.Unlock()
	return has
}

func (v *View) noteRead(table string) {
	v.mu.Lock()
	for _, t := range v.readTrackers {
		t[table] = struct{}{}
	}
	v.mu.Unlock()
}

func (v *View) noteReads(tables []string) {
	v.mu.Lock()
	for _, t := range v.readTrackers {
		for _, name := range tables {
			t[name] = struct{}{}
		}
	}
	v.mu.Unlock()
}

func (v *View) stagedIn(string) []*staged { return nil }

// smallRecordTables are key/settings tables queried repeatedly by nearly every page. Their raw
// bytes are cached per kernel Version (bounded by maxRawCacheBytes) and kept fresh by advance and
// refresh so repeated kernel.Value / kernel.Settings lookups avoid per-key SQLite round trips.
var smallRecordTables = map[string]bool{
	settingsTable:       true,
	Values.table:        true,
	SettingValues.table: true,
}

const maxRawCacheBytes = 256 << 10

// SnapshotVersion returns the dataset version that r reads from. Callers that load a page in
// stages compare this value so sections loaded later can never mix figures from two versions.
func SnapshotVersion(r Reader) Version {
	switch v := r.(type) {
	case *View:
		return v.base
	case *Tx:
		if v.view != nil {
			return v.view.base
		}
	}
	return 0
}
func (v *View) table(name string) (*tableData, error) {
	v.noteRead(name)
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
		records, err := v.listTable(name)
		if err != nil {
			return nil, err
		}
		if existing, hit := v.k.cache.get(name, v.base); hit {
			data = existing
		} else {
			data = newTableData(records, v.k.verify)
			v.k.cache.put(name, v.base, data)
		}
	}
	v.loaded[name] = data
	return data, nil
}

// listChunkSize keeps each cold Transactions read/decode piece under ~50 ms on Pixel 7 4x.
const listChunkSize = 200

// maxChunkAttempts bounds chunked retries under continuous writes; after this
// many stale retries Query reads in one piece so it does not restart forever.
const maxChunkAttempts = 2

type listChunker interface {
	ListPage(ctx context.Context, at Version, table, afterID string, limit int) ([]Record, bool, error)
}

// listTable loads a table; on WASM it reads Transactions in bounded pages pinned
// to v.base so the UI frame paints first and stays touchable between chunks.
func (v *View) listTable(name string) ([]Record, error) {
	if !chunkReadsEnabled || v.noChunk || name != Transactions.table {
		return v.k.storage.List(v.ctx, v.base, name)
	}
	chunker, ok := v.k.storage.(listChunker)
	if !ok {
		return v.k.storage.List(v.ctx, v.base, name)
	}
	return readChunked(v.ctx, chunker, v.base, name, listChunkSize, yieldChunk)
}

// readChunked fetches a table in bounded pages pinned to a single Version.
// If storage reports ErrStale on any piece, nothing is cached and the caller retries.
func readChunked(ctx context.Context, chunker listChunker, at Version, name string, limit int, yield func(context.Context) error) ([]Record, error) {
	if yield != nil {
		if err := yield(ctx); err != nil {
			return nil, err
		}
	}
	var all []Record
	afterID := ""
	for {
		page, more, err := chunker.ListPage(ctx, at, name, afterID, limit)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if !more || len(page) == 0 {
			return all, nil
		}
		afterID = page[len(page)-1].ID
		if yield != nil {
			if err := yield(ctx); err != nil {
				return nil, err
			}
		}
	}
}

func (v *View) record(table, id string) (json.RawMessage, error) {
	v.noteRead(table)
	key := recordKey{table: table, id: id}
	v.mu.Lock()
	if v.records != nil {
		if raw, ok := v.records[key]; ok {
			v.mu.Unlock()
			return raw, nil
		}
	}
	data, ok := v.loaded[table]
	v.mu.Unlock()
	if smallRecordTables[table] {
		if rawMap, hit, err := v.loadRawMap(table); err != nil {
			return nil, err
		} else if hit {
			raw := rawMap[id]
			v.rememberRecord(key, raw)
			return raw, nil
		}
	}
	if !ok {
		data, ok = v.k.cache.get(table, v.base)
	}
	if ok && !data.has(id) {
		v.rememberRecord(key, nil)
		return nil, nil
	}
	raw, err := v.k.storage.Get(v.ctx, v.base, table, id)
	if err != nil {
		return nil, err
	}
	v.rememberRecord(key, raw)
	return raw, nil
}

func (v *View) rememberRecord(key recordKey, raw json.RawMessage) {
	v.mu.Lock()
	if v.records == nil {
		v.records = make(map[recordKey]json.RawMessage)
	}
	v.records[key] = raw
	v.mu.Unlock()
}

// batchRecordReader is optionally implemented by a Storage that can fetch several records of a
// table in one round trip at a pinned version.
type batchRecordReader interface {
	GetMany(ctx context.Context, at Version, table string, ids []string) (map[string]json.RawMessage, error)
}

// prefetchRecords loads any uncached ids of table into v.records in one batched storage call when
// supported by the backing Storage.
func (v *View) prefetchRecords(table string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	br, ok := v.k.storage.(batchRecordReader)
	if !ok {
		return nil
	}
	v.mu.Lock()
	data, loaded := v.loaded[table]
	v.mu.Unlock()
	if smallRecordTables[table] {
		if rawMap, hit, err := v.loadRawMap(table); err != nil {
			return err
		} else if hit {
			for _, id := range ids {
				v.rememberRecord(recordKey{table: table, id: id}, rawMap[id])
			}
			return nil
		}
	}
	if !loaded {
		data, loaded = v.k.cache.get(table, v.base)
	}
	var missing []string
	seen := make(map[string]bool, len(ids))
	v.mu.Lock()
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		key := recordKey{table: table, id: id}
		if v.records != nil {
			if _, hit := v.records[key]; hit {
				continue
			}
		}
		if loaded && !data.has(id) {
			if v.records == nil {
				v.records = make(map[recordKey]json.RawMessage)
			}
			v.records[key] = nil
			continue
		}
		missing = append(missing, id)
	}
	v.mu.Unlock()
	if len(missing) == 0 {
		return nil
	}
	fetched, err := br.GetMany(v.ctx, v.base, table, missing)
	if err != nil {
		return err
	}
	v.mu.Lock()
	if v.records == nil {
		v.records = make(map[recordKey]json.RawMessage)
	}
	for _, id := range missing {
		v.records[recordKey{table: table, id: id}] = fetched[id]
	}
	v.mu.Unlock()
	return nil
}

func (v *View) loadRawMap(table string) (map[string]json.RawMessage, bool, error) {
	if rawMap, state := v.k.cache.getRaw(table, v.base); state == rawHit {
		return rawMap, true, nil
	} else if state == rawTooLarge {
		return nil, false, nil
	}
	if patched, state, err := v.k.cache.refreshRaw(v.ctx, v.k.storage, table, v.base); err != nil {
		return nil, false, err
	} else if state == rawHit {
		return patched, true, nil
	} else if state == rawTooLarge {
		return nil, false, nil
	}
	records, err := v.k.storage.List(v.ctx, v.base, table)
	if err != nil {
		return nil, false, err
	}
	rawMap := make(map[string]json.RawMessage, len(records))
	total := 0
	for _, rec := range records {
		rawMap[rec.ID] = bytes.Clone(rec.Data)
		total += len(rec.Data)
	}
	if total > maxRawCacheBytes {
		v.k.cache.putRawTooLarge(table, v.base)
		// Return this lookup from the records we already listed without pinning them in cache.raw.
		return rawMap, true, nil
	}
	v.k.cache.putRaw(table, v.base, rawMap, total)
	return rawMap, true, nil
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
	for attempt := range maxAttempts {
		view, err := k.view(ctx)
		if err != nil {
			return zero, err
		}
		if attempt >= maxChunkAttempts {
			view.noChunk = true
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
	mu      sync.Mutex
	tables  map[string]cached
	raw     map[string]cachedRaw
	derived map[string]derivedEntry
	seq     uint64
	latest  Version
	useSeq  uint64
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
