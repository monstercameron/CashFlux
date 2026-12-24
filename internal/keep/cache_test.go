// SPDX-License-Identifier: MIT

package keep

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/saved"
)

type countingDisk struct {
	mu       sync.Mutex
	values   map[string]string
	reads    int
	failRead error
	failPut  error
	onRead   func(name string)
}

func newCountingDisk(initial map[string]string) *countingDisk {
	vals := make(map[string]string, len(initial))
	for k, v := range initial {
		vals[k] = v
	}
	return &countingDisk{values: vals}
}

func (d *countingDisk) Read(_ context.Context, names, _ []string) (Contents, error) {
	d.mu.Lock()
	d.reads++
	if d.failRead != nil {
		err := d.failRead
		d.mu.Unlock()
		return Contents{}, err
	}
	out := Contents{Values: make(map[string]string, len(names)), Errors: map[string]error{}}
	for _, name := range names {
		if v, ok := d.values[name]; ok {
			out.Values[name] = v
		}
	}
	onRead := d.onRead
	d.mu.Unlock()
	if onRead != nil && len(names) == 1 {
		onRead(names[0])
	}
	return out, nil
}

func (d *countingDisk) Write(_ context.Context, values, expected map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failPut != nil {
		return d.failPut
	}
	for k, want := range expected {
		if d.values[k] != want {
			return ErrChanged
		}
	}
	for k, v := range values {
		if v == "" {
			delete(d.values, k)
		} else {
			d.values[k] = v
		}
	}
	return nil
}

func (d *countingDisk) Repair(_ context.Context, values map[string]string, _ Contents, _ []string) error {
	return d.Write(context.Background(), values, nil)
}

func (d *countingDisk) readCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reads
}

func (d *countingDisk) setDirect(k, v string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if v == "" {
		delete(d.values, k)
	} else {
		d.values[k] = v
	}
}

func TestPlaceReadCacheHitsAndEmptyValues(t *testing.T) {
	const pinsKey = "cashflux:member-pins"
	const chosenKey = "cashflux:active-identity"
	disk := newCountingDisk(map[string]string{pinsKey: `{"ana":{"hash":"h1"}}`})
	place := NewPlace(disk, nil)
	place.KeepCached(nil, pinsKey, chosenKey, saved.DatasetKey, saved.AIKey)

	// First read hits disk; subsequent reads come from memory.
	got, err := place.Get(pinsKey)
	if err != nil || got != `{"ana":{"hash":"h1"}}` {
		t.Fatalf("first Get(pins) = %q, %v", got, err)
	}
	got, err = place.Get(pinsKey)
	if err != nil || got != `{"ana":{"hash":"h1"}}` {
		t.Fatalf("second Get(pins) = %q, %v", got, err)
	}
	if disk.readCount() != 1 {
		t.Fatalf("expected 1 disk read for cached key, got %d", disk.readCount())
	}

	// Empty / absent values are also cached so repeated lookups do not re-read disk.
	got, err = place.Get(chosenKey)
	if err != nil || got != "" {
		t.Fatalf("first Get(chosen) = %q, %v", got, err)
	}
	_, err = place.Get(chosenKey)
	if err != nil {
		t.Fatalf("second Get(chosen) err = %v", err)
	}
	if disk.readCount() != 2 {
		t.Fatalf("expected 2 total disk reads after empty key cached, got %d", disk.readCount())
	}

	// AI key is never cached even when passed to KeepCached.
	_, _ = place.Get(saved.AIKey)
	_, _ = place.Get(saved.AIKey)
	if disk.readCount() != 4 {
		t.Fatalf("expected AI key to bypass cache (4 reads), got %d", disk.readCount())
	}
}

func TestPlaceReadCacheInvalidatesOnForgetSetAndErrors(t *testing.T) {
	const pinsKey = "cashflux:member-pins"
	disk := newCountingDisk(map[string]string{pinsKey: `{"ana":{"hash":"v1"}}`})
	place := NewPlace(disk, nil)
	place.open = true
	place.KeepCached(nil, pinsKey)

	if _, err := place.Get(pinsKey); err != nil {
		t.Fatalf("initial Get: %v", err)
	}

	// Cross-tab update: Forget forces a fresh read.
	disk.setDirect(pinsKey, `{"ana":{"hash":"v2"}}`)
	place.Forget(pinsKey)
	got, err := place.Get(pinsKey)
	if err != nil || got != `{"ana":{"hash":"v2"}}` {
		t.Fatalf("Get after Forget = %q, %v; want v2", got, err)
	}

	// Local Set updates cache after commit.
	if err := place.Set(map[string]string{pinsKey: `{"ana":{"hash":"v3"}}`}); err != nil {
		t.Fatalf("Set v3: %v", err)
	}
	before := disk.readCount()
	got, err = place.Get(pinsKey)
	if err != nil || got != `{"ana":{"hash":"v3"}}` {
		t.Fatalf("Get after Set = %q, %v; want v3", got, err)
	}
	if disk.readCount() != before {
		t.Fatalf("Get after Set should hit cache (reads %d -> %d)", before, disk.readCount())
	}

	// Failed Set drops cache instead of leaving v3 behind.
	disk.failPut = ErrRefused
	if err := place.Set(map[string]string{pinsKey: `{"ana":{"hash":"v4"}}`}); err == nil {
		t.Fatal("expected Set failure")
	}
	disk.failPut = nil
	disk.setDirect(pinsKey, `{"ana":{"hash":"v5"}}`)
	got, err = place.Get(pinsKey)
	if err != nil || got != `{"ana":{"hash":"v5"}}` {
		t.Fatalf("Get after failed Set = %q, %v; want v5", got, err)
	}
}

func TestPlaceReadCacheRejectsStaleInFlightFill(t *testing.T) {
	const pinsKey = "cashflux:member-pins"
	disk := newCountingDisk(map[string]string{pinsKey: `{"ana":{"hash":"old"}}`})
	place := NewPlace(disk, nil)
	place.KeepCached(nil, pinsKey)

	// Simulate another window updating the key and calling Forget while Get is reading disk.
	fired := false
	disk.onRead = func(name string) {
		if name == pinsKey && !fired {
			fired = true
			disk.setDirect(pinsKey, `{"ana":{"hash":"new"}}`)
			place.Forget(pinsKey)
		}
	}

	got, err := place.Get(pinsKey)
	if err != nil || got != `{"ana":{"hash":"old"}}` {
		t.Fatalf("in-flight Get = %q, %v", got, err)
	}
	// The stale result must NOT have been cached.
	got, err = place.Get(pinsKey)
	if err != nil || got != `{"ana":{"hash":"new"}}` {
		t.Fatalf("Get after in-flight Forget = %q, %v; want new", got, err)
	}
	if disk.readCount() != 2 {
		t.Fatalf("expected 2 disk reads (stale fill rejected), got %d", disk.readCount())
	}
}

func TestPlaceReadCacheFailsClosedWhenBypassed(t *testing.T) {
	const pinsKey = "cashflux:member-pins"
	disk := newCountingDisk(map[string]string{pinsKey: `{"ana":{"hash":"v1"}}`})
	place := NewPlace(disk, nil)
	locked := false
	place.KeepCached(func(string) bool { return locked }, pinsKey)

	if got, err := place.Get(pinsKey); err != nil || got != `{"ana":{"hash":"v1"}}` {
		t.Fatalf("initial Get = %q, %v", got, err)
	}

	// When locked/bypassed, Get must NOT return the cached PINs.
	locked = true
	disk.failRead = ErrLocked
	if _, err := place.Get(pinsKey); !errors.Is(err, ErrLocked) {
		t.Fatalf("Get while bypassed = %v; want ErrLocked", err)
	}

	// After unlocking, a previously cached value is NOT poisoned by the error.
	disk.failRead = nil
	locked = false
	disk.setDirect(pinsKey, `{"ana":{"hash":"v2"}}`)
	place.Forget(pinsKey)
	got, err := place.Get(pinsKey)
	if err != nil || got != `{"ana":{"hash":"v2"}}` {
		t.Fatalf("Get after unlock = %q, %v; want v2", got, err)
	}
}

func TestPlaceReadCacheClearedByCloseAndReplaced(t *testing.T) {
	const pinsKey = "cashflux:member-pins"
	disk := newCountingDisk(map[string]string{pinsKey: `{"ana":{"hash":"v1"}}`})
	place := NewPlace(disk, nil)
	place.KeepCached(nil, pinsKey)

	if _, err := place.Get(pinsKey); err != nil {
		t.Fatalf("initial Get: %v", err)
	}
	disk.setDirect(pinsKey, `{"ana":{"hash":"v2"}}`)
	place.replaced(map[string]string{pinsKey: `{"ana":{"hash":"v2"}}`})
	got, err := place.Get(pinsKey)
	if err != nil || got != `{"ana":{"hash":"v2"}}` {
		t.Fatalf("Get after replaced = %q, %v; want v2", got, err)
	}

	disk.setDirect(pinsKey, `{"ana":{"hash":"v3"}}`)
	place.Close()
	if got, err = place.Get(pinsKey); !errors.Is(err, ErrErased) || got != "" {
		t.Fatalf("Get after Close = %q, %v; want nothing and ErrErased", got, err)
	}
}
