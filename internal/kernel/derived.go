// SPDX-License-Identifier: MIT

package kernel

import "slices"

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

// Cached returns a worked-out answer for name and key from the kernel's single version cache when
// it is still valid, otherwise runs build and keeps the result.
//
// Rules for callers:
//   - build must be a pure function of r, key, the active Actor, and the tables listed in deps.
//   - deps must list every table that build reads, including SettingsTable, SettingValues.Table(),
//     and Values.Table().
//   - key must include every non-table input that can change the answer (for example, the calendar
//     day or view options).
//   - copyVal must return a detached copy of T whenever T contains slices, maps, or pointers so
//     that mutating the returned value cannot alter what is kept. Pass nil only for plain value
//     types with no shared references.
//   - Cached keeps at most 64 entries across the whole Kernel, evicting the least recently used
//     entry when adding another. Each name holds at most one entry (a new key or Actor replaces it).
//   - Inside kernel.Do (on a *Tx), the cache is never read or written; build always runs directly.
//   - Every entry is cleared on cmd.Whole (loading/ending the sample household, restoring a backup,
//     or replacing the household) and whenever a commit version does not move forward (next <= base).
//     Entries whose deps contain a changed or dropped table are dropped immediately, and an entry
//     is never reused for a different Actor.
//   - An answer whose build ran while a commit, drop, actor change, or storage version change
//     occurred is returned to its caller for that View snapshot, but is never kept in the cache.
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
	actor := v.k.Actor()
	v.k.cache.mu.Lock()
	if entry, found := v.k.cache.derived[name]; found && entry.version == v.base && entry.key == key && entry.actor == actor {
		v.k.cache.useSeq++
		entry.lastUsed = v.k.cache.useSeq
		v.k.cache.derived[name] = entry
		val := clone(entry.value.(T))
		v.k.cache.mu.Unlock()
		return val, nil
	}
	startSeq := v.k.cache.seq
	v.k.cache.mu.Unlock()

	val, err := build()
	if err != nil {
		return val, err
	}
	// Do not keep an answer computed while storage moved underneath this View.
	curVer, verErr := v.k.storage.Version(v.ctx)
	if verErr != nil || curVer != v.base {
		return val, nil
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
			value:    clone(val),
		}
	}
	v.k.cache.mu.Unlock()
	return val, nil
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
