// SPDX-License-Identifier: MIT

package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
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

	// lost is why a part could not be read that has to be read for any answer: see tell.
	lost atomic.Pointer[error]
}

// tell notes that a read failed because the data moved on or the reader left, and returns err. Whoever asked
// for the part may take it for one that nobody knows, and answer all the same. With a hole in it such an answer
// is wrong, so Query, Cached and the commands ask outcome and not only the code that read.
func (v *View) tell(err error) error {
	if errors.Is(err, ErrStale) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		v.lost.CompareAndSwap(nil, &err)
	}
	return err
}

// outcome is the error of code that read from v and returned err: what tell noted comes first.
func (v *View) outcome(err error) error {
	if lost := v.lost.Load(); lost != nil {
		return *lost
	}
	return err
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

// Turn lets the browser draw and answer a tap when it has waited for a while. A query that works out
// several long things calls it between them, or the page stands still until all of them are done. When
// a record changes meanwhile, the query starts over as after every read. In a command it does nothing,
// because everything else waits for a command. The error is that of a reader who left.
func Turn(r Reader) error {
	if v, ok := r.(*View); ok && !v.noChunk {
		return v.yield(v.ctx)
	}
	return nil
}

func (v *View) yield(ctx context.Context) error { return v.tell(yieldChunk(ctx, v.k.giveTurn)) }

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
	data, err := v.load(name)
	if err != nil {
		return nil, v.tell(err)
	}
	v.loaded[name] = data
	return data, nil
}

// load takes a table from the cache or reads it. Several parts of a page ask for the same table at the
// same time, and a long table is read in pieces: the first one reads it, and the others wait for that.
// A command never waits, because everything else waits for a command.
func (v *View) load(name string) (*tableData, error) {
	for {
		if data, ok := v.k.cache.get(name, v.base); ok {
			return data, nil
		}
		if data, ok, err := v.k.cache.refresh(v.ctx, v.k.storage, name, v.base); err != nil || ok {
			return data, err
		}
		if v.noChunk {
			return v.read(name)
		}
		mine := flight{name, v.base}
		others := v.k.cache.takeOff(mine)
		if others == nil {
			defer v.k.cache.land(mine)
			return v.read(name)
		}
		if err := wait(v.ctx, others); err != nil {
			return nil, err
		}
	}
}

// read reads a table from storage and keeps it in the cache.
func (v *View) read(name string) (*tableData, error) {
	records, err := v.listTable(name)
	if err != nil {
		return nil, err
	}
	if existing, ok := v.k.cache.get(name, v.base); ok {
		return existing, nil
	}
	data := newTableData(records, v.k.verify)
	v.k.cache.put(name, v.base, data)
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
	return readChunked(v.ctx, chunker, v.base, name, listChunkSize, v.yield)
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
			return nil, v.tell(err)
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
		return nil, v.tell(err)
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
			return v.tell(err)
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
		return v.tell(err)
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
// only on the Reader and its input. Inside a Together, Query reads the staged records of the
// running transaction so sequential steps see each other's changes. Inside a command's Plan, Query
// is refused with ErrInternal because the plan must read from tx directly.
func Query[T any](ctx context.Context, k *Kernel, read func(Reader) (T, error)) (T, error) {
	var zero T
	if s := seriesOf(ctx, k); s != nil {
		return querySeries(s, read)
	}
	if ctx.Value(insideKey{}) != nil {
		return zero, fmt.Errorf("%w: query was started inside a command plan", ErrInternal)
	}
	for attempt := range maxAttempts {
		view, err := k.view(ctx)
		if err != nil {
			return zero, err
		}
		if attempt >= maxChunkAttempts {
			view.noChunk = true
		}
		result, err := guard(k, "query", func() (T, error) { return read(view) })
		if err = view.outcome(err); errors.Is(err, ErrStale) {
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
