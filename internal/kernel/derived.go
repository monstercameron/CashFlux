// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// SettingsTable is the storage table that holds the single household settings record.
const SettingsTable = settingsTable

// Table returns the storage table the keyspace lives in.
func (ks Keyspace) Table() string { return ks.table }

// maxDerivedEntries bounds how many worked-out answers the kernel keeps at once. When full, the
// least recently used entry is dropped.
const maxDerivedEntries = 64

type derivedEntry struct {
	version  Version
	key      string
	actor    Actor
	deps     []string
	lastUsed uint64
	value    any
}

// building is one answer that a reader is working out.
type building struct {
	name, key string
	actor     Actor
	version   Version
}

// CheckedCall reports the tables read during a kernel.Cached call compared with its declared deps.
type CheckedCall struct {
	Name     string
	Hit      bool
	Read     []string
	Declared []string
	Missing  []string
}

type depsRecorderKey struct{}

type depsRecorder struct {
	mu    sync.Mutex
	calls []CheckedCall
}

func recorderFrom(ctx context.Context) *depsRecorder {
	rec, _ := ctx.Value(depsRecorderKey{}).(*depsRecorder)
	return rec
}

func (r *depsRecorder) add(call CheckedCall) {
	r.mu.Lock()
	r.calls = append(r.calls, call)
	r.mu.Unlock()
}

// CheckCachedDeps runs read in a Query while recording every storage table read inside each
// kernel.Cached build (including indirect reads, lazy History reads, settings/rates, and deps of
// warm nested Cached hits). It returns an error if any Cached build reads a table missing from its
// declared deps.
func CheckCachedDeps[T any](ctx context.Context, k *Kernel, read func(Reader) (T, error)) (T, []CheckedCall, error) {
	rec := &depsRecorder{}
	ctx = context.WithValue(ctx, depsRecorderKey{}, rec)
	val, err := Query(ctx, k, read)
	rec.mu.Lock()
	calls := slices.Clone(rec.calls)
	rec.mu.Unlock()
	return val, calls, err
}

// Cached returns a worked-out answer for name and key from the kernel's single version cache when
// it is still valid, otherwise runs build and keeps the result.
//
// Rules for callers:
//   - build must be a pure function of r, key, the active Actor, and the tables listed in deps.
//     Load every table read inside build (do not close over pre-read records) so CheckCachedDeps
//     and VerifyReads can confirm the declared list.
//   - deps must list every table that build reads, including SettingsTable, SettingValues.Table(),
//     Values.Table(), and any lazily read table such as History.
//   - key must include every non-table input that can change the answer: the calendar day
//     (dateutil.CalendarDayUTC(now).Format(time.DateOnly), covering midnight and time-zone shifts
//     across midnight), any chosen month or period, view options, and any UI/privacy flag (such as
//     hidden amounts) if one is ever passed into build. Do not bake language/number formatting into
//     a cached kernel answer without including it in key or SettingValues in deps.
//   - copyVal must return a detached copy of T whenever T contains slices, maps, or pointers so
//     that mutating the returned value cannot alter what is kept. Pass nil only for plain value
//     types with no shared references.
//   - Cached keeps at most 64 entries across the whole Kernel, evicting the least recently used
//     entry when adding another. Each name holds at most one entry (a new key or Actor replaces it).
//   - Inside kernel.Do (on a *Tx), the cache is never read or written; build always runs directly.
//   - Every entry is cleared on cmd.Whole (loading/ending the sample household, restoring a backup,
//     or replacing the household) and whenever a commit version does not move forward (next <= base).
//     Entries whose deps contain a changed or dropped table are dropped immediately, and an entry
//     is never reused for a different Actor (including MemberID, Role, and Unread/locked state).
//   - Readers who ask for an answer that is being worked out for the same version and Actor wait for it.
//     So build must not ask for its own name and key again.
//   - An answer whose build ran while a commit, drop, actor change, or storage version change
//     occurred is returned to its caller for that View snapshot, but is never kept in the cache.
//   - When the reader leaves or the data moves on while build runs, Cached returns that error and keeps
//     nothing, also when build says that all went well.
//   - Every package calling Cached must have a test using CheckCachedDeps (enforced by
//     TestEveryCachedCallerHasDepsCheck).
func Cached[T any](r Reader, name, key string, deps []string, copyVal func(T) T, build func() (T, error)) (T, error) {
	clone := func(v T) T {
		if copyVal == nil {
			return v
		}
		return copyVal(v)
	}
	v, ok := r.(*View)
	if !ok {
		return build()
	}
	rec := recorderFrom(v.ctx)
	mine := building{name: name, key: key, actor: v.k.Actor(), version: v.base}
	entry, kept, startSeq, err := v.keptOrBegin(mine)
	if err != nil {
		var zero T
		return zero, err
	}
	if kept {
		v.noteReads(entry.deps)
		if rec != nil {
			rec.add(CheckedCall{
				Name:     name,
				Hit:      true,
				Read:     sortedUnique(entry.deps),
				Declared: sortedUnique(deps),
			})
		}
		return clone(entry.value.(T)), nil
	}
	defer v.endBuild(mine)

	track := v.k.verify || rec != nil || v.hasReadTrackers()
	var reads map[string]struct{}
	if track {
		reads = make(map[string]struct{})
		v.pushReadTracker(reads)
	}
	val, err := func() (T, error) {
		if track {
			defer v.popReadTracker()
		}
		return build()
	}()
	var readList []string
	if track {
		readList = slices.Sorted(maps.Keys(reads))
		v.noteReads(readList)
	}
	if err == nil {
		err = v.outcome(v.ctx.Err()) // build may have taken a part that was not read for one that is not there
	}
	if err != nil {
		return val, err
	}
	if track {
		missing := undeclaredDeps(readList, deps)
		if rec != nil {
			rec.add(CheckedCall{
				Name:     name,
				Read:     readList,
				Declared: sortedUnique(deps),
				Missing:  missing,
			})
		}
		if len(missing) > 0 && (v.k.verify || rec != nil) {
			var zero T
			return zero, fmt.Errorf("%w: cached %q read undeclared table(s) %v", ErrInternal, name, missing)
		}
	}
	v.putDerived(name, key, mine.actor, startSeq, deps, clone(val))
	return val, nil
}

// keptOrBegin returns the answer that is kept for b, waiting for a reader who is working it out. When
// there is none, the caller works it out and calls endBuild; seq is what the cache was at then. What is
// kept never changes, so it may be copied without the lock.
func (v *View) keptOrBegin(b building) (entry derivedEntry, kept bool, seq uint64, err error) {
	c := &v.k.cache
	for {
		c.mu.Lock()
		if entry, found := c.derived[b.name]; found && entry.version == b.version && entry.key == b.key && entry.actor == b.actor {
			c.useSeq++
			entry.lastUsed = c.useSeq
			c.derived[b.name] = entry
			c.mu.Unlock()
			return entry, true, 0, nil
		}
		others, busy := c.builds[b]
		if !busy {
			break
		}
		c.mu.Unlock()
		if err := wait(v.ctx, others); err != nil {
			return derivedEntry{}, false, 0, err
		}
	}
	defer c.mu.Unlock()
	if c.builds == nil {
		c.builds = make(map[building]chan struct{})
	}
	c.builds[b] = make(chan struct{})
	return derivedEntry{}, false, c.seq, nil
}

// endBuild lets the readers go on who wait for b, whether there is an answer now or not.
func (v *View) endBuild(b building) {
	c := &v.k.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	close(c.builds[b])
	delete(c.builds, b)
}

func (v *View) putDerived(name, key string, actor Actor, startSeq uint64, deps []string, stored any) {
	// Do not keep an answer computed while storage moved underneath this View.
	curVer, verErr := v.k.storage.Version(v.ctx)
	if verErr != nil || curVer != v.base {
		return
	}
	v.k.cache.mu.Lock()
	if v.k.cache.seq == startSeq && v.base >= v.k.cache.latest && v.k.Actor() == actor {
		if v.k.cache.derived == nil {
			v.k.cache.derived = make(map[string]derivedEntry)
		}
		if _, exists := v.k.cache.derived[name]; !exists && len(v.k.cache.derived) >= maxDerivedEntries {
			evictOldestDerivedLocked(v.k.cache.derived)
		}
		v.k.cache.useSeq++
		v.k.cache.derived[name] = derivedEntry{
			version:  v.base,
			key:      key,
			actor:    actor,
			deps:     slices.Clone(deps),
			lastUsed: v.k.cache.useSeq,
			value:    stored,
		}
	}
	v.k.cache.mu.Unlock()
}

func sortedUnique(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

func undeclaredDeps(read, declared []string) []string {
	var missing []string
	for _, table := range read {
		if !slices.Contains(declared, table) {
			missing = append(missing, table)
		}
	}
	return missing
}

func evictOldestDerivedLocked(entries map[string]derivedEntry) {
	var oldestName string
	var oldestUse uint64
	first := true
	for name, entry := range entries {
		if first || entry.lastUsed < oldestUse {
			oldestName, oldestUse, first = name, entry.lastUsed, false
		}
	}
	if !first {
		delete(entries, oldestName)
	}
}

func (c *cache) clearDerived() {
	c.mu.Lock()
	c.seq++
	clear(c.derived)
	c.mu.Unlock()
}

func (c *cache) advanceDerivedLocked(base, next Version, grouped map[string][]Change) {
	c.seq++
	if next <= base {
		clear(c.derived)
		c.latest = next
		return
	}
	if next > c.latest {
		c.latest = next
	}
	for name, entry := range c.derived {
		if entry.version != base {
			delete(c.derived, name)
			continue
		}
		stale := false
		for _, dep := range entry.deps {
			if len(grouped[dep]) > 0 {
				stale = true
				break
			}
		}
		if stale {
			delete(c.derived, name)
			continue
		}
		entry.version = next
		c.derived[name] = entry
	}
}

func (c *cache) dropDerivedLocked(table string) {
	c.seq++
	for name, entry := range c.derived {
		if slices.Contains(entry.deps, table) {
			delete(c.derived, name)
		}
	}
}
