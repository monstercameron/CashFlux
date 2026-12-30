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
	"sync"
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
		if err := yieldChunk(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := idle()-before, 0.005; got < want {
		t.Errorf("the browser had %.4f s between %d pieces, want at least %.4f s", got, pieces, want)
	}

	// Pieces that are done before the next turn is due follow each other at once.
	began := time.Now()
	for range 1000 {
		if err := yieldChunk(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(began); took > 20*turnEvery {
		t.Errorf("1000 short pieces took %s", took)
	}

	gone, leave := context.WithCancel(t.Context())
	leave()
	if err := yieldChunk(gone, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("a reader who left goes on: %v", err)
	}
}

// dueNow makes the browser due for a turn.
func (b *turns) dueNow() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.due.Reset(0)
}

// TestTwoLongReadsStopTogether has two work at once, the way several parts of a page do. When one of them
// stops, the other may end the piece it is at, and then stops too. If it went on, Go would never go back to
// the browser, which would wait for all of it.
func TestTwoLongReadsStopTogether(t *testing.T) {
	const pieces = 10
	during := map[chan struct{}]int{} // how many pieces began in each turn of the browser
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() {
			for range pieces {
				browser.mu.Lock()
				if browser.over != nil {
					during[browser.over]++
				}
				browser.mu.Unlock()
				for began := time.Now(); time.Since(began) < turnEvery; {
				}
				if err := yieldChunk(t.Context(), nil); err != nil {
					t.Error(err)
				}
			}
		})
	}
	both.Wait()
	for _, n := range during {
		if n > 1 {
			t.Errorf("%d pieces began in one turn of the browser, want at most the one of the other reader", n)
		}
	}
}

// TestTheAppHandsTheTurnOver has the app say when the browser had its turn. Whoever stops waits for that and
// for no timer, and a reader who left neither waits nor ends the turn of the others.
func TestTheAppHandsTheTurnOver(t *testing.T) {
	browser.dueNow()
	had, asked := make(chan struct{}), make(chan struct{})
	give := func(context.Context) error {
		close(asked)
		<-had
		return nil
	}
	gone, leave := context.WithCancel(t.Context())
	left, stayed := make(chan error, 1), make(chan error, 1)
	go func() { left <- yieldChunk(gone, give) }()
	<-asked
	go func() { stayed <- yieldChunk(t.Context(), give) }()
	leave()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Errorf("the reader who left got %v", err)
	}
	select {
	case err := <-stayed:
		t.Fatalf("went on before the browser had its turn: %v", err)
	case <-time.After(20 * turnPause):
	}
	close(had)
	if err := <-stayed; err != nil {
		t.Fatal(err)
	}
}

// TestALongAnswerLeavesTheBrowserTime works several long things out in one query, with a Turn between them.
func TestALongAnswerLeavesTheBrowserTime(t *testing.T) {
	const parts = 10
	k := newChunkKernel(t, newChunkMemStorage(1, numbered(1)))
	before := idle()
	if _, err := Query(t.Context(), k, func(r Reader) (int, error) {
		for range parts {
			for began := time.Now(); time.Since(began) < turnEvery; {
			}
			if err := Turn(r); err != nil {
				return 0, err
			}
		}
		return parts, nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := idle()-before, 0.005; got < want {
		t.Errorf("the browser had %.4f s between %d parts, want at least %.4f s", got, parts, want)
	}
}

// TestAChangeDuringATurnIsNeverMixedIn changes every record again and again while others read them, with a
// turn between all pieces that are read and decoded. A read has the records of one moment, and none is older
// than the last change that was over before it began.
func TestAChangeDuringATurnIsNeverMixedIn(t *testing.T) {
	const records, changes = 5 * listChunkSize, 12
	st := newChunkMemStorage(1, numbered(records))
	st.onPage = func(int, *chunkMemStorage) { browser.dueNow() }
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
		browser.dueNow()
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
