// SPDX-License-Identifier: MIT

package kernel

import "slices"

// SettingsTable is the storage table that holds the single household settings record.
const SettingsTable = settingsTable

// Table returns the storage table the keyspace lives in.
func (ks Keyspace) Table() string { return ks.table }

type derivedEntry struct {
	version Version
	key     string
	deps    []string
	value   any
}

// Cached returns the cached value for name and key at r's version when valid, otherwise runs
// build and stores its result in the kernel's version cache. An entry stays valid across commits
// that touch none of the tables in deps. Calls on a *Tx always run build directly.
func Cached[T any](r Reader, name, key string, deps []string, build func() (T, error)) (T, error) {
	v, ok := r.(*View)
	if !ok {
		return build()
	}
	v.k.cache.mu.Lock()
	if entry, found := v.k.cache.derived[name]; found && entry.version == v.base && entry.key == key {
		val := entry.value.(T)
		v.k.cache.mu.Unlock()
		return val, nil
	}
	v.k.cache.mu.Unlock()

	val, err := build()
	if err != nil {
		return val, err
	}
	v.k.cache.mu.Lock()
	if v.k.cache.derived == nil {
		v.k.cache.derived = make(map[string]derivedEntry)
	}
	if cur, exists := v.k.cache.derived[name]; !exists || cur.version <= v.base {
		v.k.cache.derived[name] = derivedEntry{
			version: v.base,
			key:     key,
			deps:    slices.Clone(deps),
			value:   val,
		}
	}
	v.k.cache.mu.Unlock()
	return val, nil
}

func (c *cache) advanceDerivedLocked(base, next Version, grouped map[string][]Change) {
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
	for name, entry := range c.derived {
		if slices.Contains(entry.deps, table) {
			delete(c.derived, name)
		}
	}
}
