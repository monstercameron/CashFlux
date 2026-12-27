// SPDX-License-Identifier: MIT

//go:build js && wasm

package kernel

import (
	"context"
	"errors"
	"runtime"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// idle is how long Go has left the time to JavaScript so far.
func idle() float64 {
	runtime.GC() // the figure is as old as the last collection
	sample := []metrics.Sample{{Name: "/cpu/classes/idle:cpu-seconds"}}
	metrics.Read(sample)
	return sample[0].Value.Float64()
}

// TestALongReadLeavesTheBrowserTime works like a long read does. With a pause of 0 between the pieces Go
// never went idle, and the browser waited for the whole read.
func TestALongReadLeavesTheBrowserTime(t *testing.T) {
	const pieces = 10
	before := idle()
	for range pieces {
		for began := time.Now(); time.Since(began) < turnEvery; {
		}
		if err := yieldChunk(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := idle()-before, 0.005; got < want {
		t.Errorf("the browser had %.4f s between %d pieces, want at least %.4f s", got, pieces, want)
	}

	// Pieces that are done before the next turn is due follow each other at once.
	began := time.Now()
	for range 1000 {
		if err := yieldChunk(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(began); took > 20*turnEvery {
		t.Errorf("1000 short pieces took %s", took)
	}

	gone, leave := context.WithCancel(t.Context())
	leave()
	if err := yieldChunk(gone); !errors.Is(err, context.Canceled) {
		t.Errorf("a reader who left goes on: %v", err)
	}
}

// TestAChangeDuringATurnIsNeverMixedIn changes every record again and again while others read them, with a
// turn between all pieces that are read and decoded. A read has the records of one moment, and none is older
// than the last change that was over before it began.
func TestAChangeDuringATurnIsNeverMixedIn(t *testing.T) {
	const records, changes = 5 * listChunkSize, 12
	st := newChunkMemStorage(1, numbered(records))
	st.onPage = func(int, *chunkMemStorage) { nextTurn.Reset(0) }
	k := newChunkKernel(t, st)
	var over atomic.Int64 // the number of the last change that is over
	over.Store(1)
	number := func(one domain.Transaction) int64 {
		n, err := strconv.ParseInt(strings.TrimPrefix(one.Desc, "v"), 10, 64)
		if err != nil {
			t.Error(err)
		}
		return n
	}
	changed := make(chan struct{})
	go func() {
		defer close(changed)
		for n := int64(2); n < 2+changes; n++ {
			time.Sleep(3 * time.Millisecond)
			_, err := k.Do(t.Context(), Command{Name: "test.all", Needs: EditRecords, Plan: func(tx *Tx) error {
				for _, row := range numbered(records) {
					if err := Put(tx, Transactions, domain.Transaction{ID: row.ID, Desc: "v" + strconv.FormatInt(n, 10)}); err != nil {
						return err
					}
				}
				return nil
			}})
			if err != nil {
				t.Error(err)
				return
			}
			over.Store(n)
			k.cache.mu.Lock()
			clear(k.cache.tables) // so that the next reader reads and decodes everything again
			k.cache.mu.Unlock()
		}
	}()
	reads, during := 0, 0
	for done := false; !done; reads++ {
		select {
		case <-changed:
			done = true // and read once more
		default:
		}
		time.Sleep(time.Millisecond) // the changes go on, also while everything is remembered
		began := over.Load()
		nextTurn.Reset(0)
		all, err := readAll(t.Context(), k)
		if err != nil || len(all) != records {
			t.Fatalf("%d records, %v", len(all), err)
		}
		if over.Load() != began {
			during++
		}
		first := number(all[0])
		if first < began {
			t.Errorf("read change %d after change %d was over", first, began)
		}
		for _, one := range all {
			if number(one) != first {
				t.Fatalf("one read has change %d and change %d", first, number(one))
			}
		}
	}
	if during == 0 {
		t.Error("no change came during a read, so this shows nothing")
	}
	t.Logf("%d reads, %d with a change meanwhile, %d pages", reads, during, st.listPage)
}
