// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// slowStorage stops every List until the test lets it go on.
type slowStorage struct {
	*chunkMemStorage
	begun chan struct{}
	goOn  chan struct{}
}

func (s *slowStorage) List(ctx context.Context, at Version, table string) ([]Record, error) {
	s.begun <- struct{}{}
	select {
	case <-s.goOn:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.chunkMemStorage.List(ctx, at, table)
}

// ListPage is taken away, so that the test decides how the table is read.
func (s *slowStorage) ListPage() {}

func numbered(n int) []Record {
	rows := make([]Record, n)
	for i := range rows {
		id := fmt.Sprintf("t%03d", i)
		rows[i] = Record{ID: id, Data: json.RawMessage(fmt.Sprintf(`{"id":%q,"desc":"v1"}`, id))}
	}
	return rows
}

func readAll(ctx context.Context, k *Kernel) ([]domain.Transaction, error) {
	return Query(ctx, k, func(r Reader) ([]domain.Transaction, error) { return List(r, Transactions) })
}

// TestATableIsReadOnceForAllWhoAskTogether opens many parts of a page at once.
func TestATableIsReadOnceForAllWhoAskTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &slowStorage{newChunkMemStorage(1, numbered(20)), make(chan struct{}), make(chan struct{})}
		k := newChunkKernel(t, st)
		var all sync.WaitGroup
		for range 8 {
			all.Go(func() {
				got, err := readAll(t.Context(), k)
				if err != nil || len(got) != 20 {
					t.Errorf("%d transactions, %v", len(got), err)
				}
			})
		}
		<-st.begun
		synctest.Wait() // everybody else waits now, and nobody else began to read
		st.goOn <- struct{}{}
		all.Wait()
		if st.listAll != 1 {
			t.Errorf("the table was read %d times", st.listAll)
		}
		if len(k.cache.flights) != 0 {
			t.Errorf("%d reads never ended", len(k.cache.flights))
		}
	})
}

// TestAReaderWhoLeavesDoesNotTakeTheOthersAlong cancels the one who reads while another waits.
func TestAReaderWhoLeavesDoesNotTakeTheOthersAlong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &slowStorage{newChunkMemStorage(1, numbered(3)), make(chan struct{}), make(chan struct{})}
		k := newChunkKernel(t, st)
		ctx, leave := context.WithCancel(t.Context())
		first, second := make(chan error, 1), make(chan error, 1)
		go func() { _, err := readAll(ctx, k); first <- err }()
		<-st.begun
		go func() {
			got, err := readAll(t.Context(), k)
			if err == nil && len(got) != 3 {
				err = fmt.Errorf("%d transactions", len(got))
			}
			second <- err
		}()
		synctest.Wait()
		leave()
		if err := <-first; !errors.Is(err, context.Canceled) {
			t.Errorf("the one who left got %v", err)
		}
		<-st.begun // the second one reads by itself now
		st.goOn <- struct{}{}
		if err := <-second; err != nil {
			t.Error(err)
		}

		// One who waits can leave as well.
		st.bump("v2")
		go func() { _, err := readAll(t.Context(), k); first <- err }()
		<-st.begun
		ctx, leave = context.WithCancel(t.Context())
		go func() { _, err := readAll(ctx, k); second <- err }()
		synctest.Wait()
		leave()
		if err := <-second; !errors.Is(err, context.Canceled) {
			t.Errorf("the one who stopped waiting got %v", err)
		}
		st.goOn <- struct{}{}
		if err := <-first; err != nil {
			t.Error(err)
		}
	})
}

// TestWhoWaitsNeverGetsAnOldTable writes behind the back of the one who reads.
func TestWhoWaitsNeverGetsAnOldTable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &slowStorage{newChunkMemStorage(1, numbered(3)), make(chan struct{}), make(chan struct{})}
		k := newChunkKernel(t, st)
		var all sync.WaitGroup
		for range 4 {
			all.Go(func() {
				got, err := readAll(t.Context(), k)
				if err != nil {
					t.Error(err)
				}
				for _, one := range got {
					if one.Desc != "sync" {
						t.Errorf("%s says %q", one.ID, one.Desc)
					}
				}
			})
		}
		<-st.begun
		synctest.Wait()
		st.bump("sync") // another device sent something
		done := make(chan struct{})
		go func() {
			for {
				select {
				case st.goOn <- struct{}{}:
				case <-st.begun:
				case <-done:
					return
				}
			}
		}()
		all.Wait()
		close(done)
	})
}

// TestACommandNeverWaitsForAReader runs a command while somebody reads the same table in pieces. Both
// orders matter: the table is being read, and it is being decoded.
func TestACommandNeverWaitsForAReader(t *testing.T) {
	st := newChunkMemStorage(1, numbered(3))
	k := newChunkKernel(t, st)
	if others := k.cache.takeOff(flight{"transactions", 1}); others != nil {
		t.Fatal("somebody reads already")
	}
	write := func(desc string) error {
		_, err := k.Do(t.Context(), Command{Name: "test.write", Needs: EditRecords, Plan: func(tx *Tx) error {
			all, err := List(tx, Transactions)
			if err != nil {
				return err
			}
			all[0].Desc = desc
			return Put(tx, Transactions, all[0])
		}})
		return err
	}
	if err := write("one"); err != nil {
		t.Fatal(err)
	}
	k.cache.land(flight{"transactions", 1})

	k.cache.drop("transactions")
	view, err := k.view(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	data, err := view.table("transactions")
	if err != nil {
		t.Fatal(err)
	}
	data.decoding = make(chan struct{})
	if err := write("two"); err != nil {
		t.Fatal(err)
	}
	close(data.decoding)
	data.decoding = nil
	if got, err := readAll(t.Context(), k); err != nil || got[0].Desc != "two" {
		t.Errorf("%v, %v", got, err)
	}
}

// TestAnAnswerIsWorkedOutOnceForAllWhoAskTogether asks for the same cached answer from many parts of a
// page, for another key at the same time, and again after a change and as another member.
func TestAnAnswerIsWorkedOutOnceForAllWhoAskTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newChunkMemStorage(1, numbered(5))
		who := &someone{actor: Actor{MemberID: "a", Role: domain.RoleOwner}}
		k, err := New(Config{Storage: st, Clock: chunkClock{}, Identity: who})
		if err != nil {
			t.Fatal(err)
		}
		var built atomic.Int32
		begun, goOn := make(chan struct{}), make(chan struct{})
		ask := func(ctx context.Context, key string) (string, error) {
			return Query(ctx, k, func(r Reader) (string, error) {
				return Cached(r, "test.words", key, []string{Transactions.table}, nil, func() (string, error) {
					built.Add(1)
					begun <- struct{}{}
					select {
					case <-goOn:
					case <-ctx.Done():
						return "", ctx.Err()
					}
					all, err := List(r, Transactions)
					if err != nil {
						return "", err
					}
					return key + " " + all[0].Desc + " " + k.Actor().MemberID, nil
				})
			})
		}
		together := func(want string) {
			t.Helper()
			before := built.Load()
			var all sync.WaitGroup
			for range 6 {
				all.Go(func() {
					if got, err := ask(t.Context(), "k"); err != nil || got != want {
						t.Errorf("got %q (%v), want %q", got, err, want)
					}
				})
			}
			<-begun
			synctest.Wait()
			goOn <- struct{}{}
			all.Wait()
			if n := built.Load() - before; n != 1 {
				t.Errorf("worked out %d times for %q", n, want)
			}
		}
		together("k v1 a")
		st.bump("v2")
		together("k v2 a")
		who.actor.MemberID = "b"
		together("k v2 b")

		// Another key does not wait, and one who gives up leaves the work to the next.
		st.bump("v3")
		ctx, leave := context.WithCancel(t.Context())
		first, second := make(chan error, 1), make(chan string, 1)
		go func() { _, err := ask(ctx, "k"); first <- err }()
		<-begun
		go func() { got, _ := ask(t.Context(), "k"); second <- got }()
		other := make(chan string, 1)
		go func() { got, _ := ask(t.Context(), "other"); other <- got }()
		<-begun
		synctest.Wait()
		leave()
		if err := <-first; !errors.Is(err, context.Canceled) {
			t.Errorf("the one who left got %v", err)
		}
		<-begun
		goOn <- struct{}{}
		goOn <- struct{}{}
		if a, b := <-second, <-other; a != "k v3 b" || b != "other v3 b" {
			t.Errorf("got %q and %q", a, b)
		}
		if len(k.cache.builds) != 0 {
			t.Errorf("%d answers never came", len(k.cache.builds))
		}
	})
}

type someone struct{ actor Actor }

func (s *someone) Actor() Actor { return s.actor }

// TestAskingWhetherThereIsAnyKeepsTheRecords shows that a table is decoded once, and that the kept
// records follow a change, an undo and a write from outside.
func TestAskingWhetherThereIsAnyKeepsTheRecords(t *testing.T) {
	st := newChunkMemStorage(1, numbered(3))
	k := newChunkKernel(t, st)
	ask := func() bool {
		t.Helper()
		got, err := Query(t.Context(), k, func(r Reader) (bool, error) { return HasAny(r, Transactions) })
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if !ask() {
		t.Fatal("there are three")
	}
	if data, ok := k.cache.get("transactions", 1); !ok || data.decoded == nil {
		t.Error("the records were decoded and thrown away")
	}
	if got, err := readAll(t.Context(), k); err != nil || len(got) != 3 || st.listAll+st.listPage != 1 {
		t.Errorf("%d transactions after %d reads, %v", len(got), st.listAll+st.listPage, err)
	}
	receipt, err := k.Do(t.Context(), Command{Name: "test.clear", Needs: EditRecords, Plan: func(tx *Tx) error {
		all, err := List(tx, Transactions)
		if err != nil {
			return err
		}
		for _, one := range all {
			if _, err := Delete(tx, Transactions, one.ID); err != nil {
				return err
			}
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := readAll(t.Context(), k); err != nil || len(got) != 0 || ask() {
		t.Errorf("%d transactions after a removal, %v", len(got), err)
	}
	if _, err := k.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if !ask() {
		t.Error("the undo was not noticed")
	}
}
