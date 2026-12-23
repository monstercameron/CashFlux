// SPDX-License-Identifier: MIT

package syncengine

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/store"
)

// page is a book whose entry is one text. closed makes the next Replace fail, as when the app is closed.
type page struct {
	text           string
	unread, closed bool
	forgetting     func()
}

func (p *page) book() *UnsentBook {
	return &UnsentBook{
		Read: func(conflictcheckpoint.Scope) (string, error) {
			if p.unread {
				return "", errors.New("cannot be read")
			}
			return p.text, nil
		},
		Replace: func(_ conflictcheckpoint.Scope, old, next string) error {
			if p.closed || old != p.text {
				return errors.New("not written")
			}
			p.text = next
			return nil
		},
		Household: func(conflictcheckpoint.Scope) ([]byte, error) {
			if p.forgetting != nil {
				p.forgetting()
			}
			return []byte(`{"settings":{}}`), nil
		},
	}
}

func (p *page) add(b *UnsentBook, changes []store.RecordChange, whole bool) {
	release := b.Add(bookScope, changes, whole, func(text string) { p.text = text })
	release()
	release() // a second time does nothing
}

var bookScope = conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}

func bookEngine(t *testing.T) (*Engine, *memStateStore) {
	t.Helper()
	state := newMemStateStore()
	e, err := New(Config{Scope: bookScope, DeviceID: "dev-a"}, newMemBlobSyncServer(), &fakeCipher{}, newSQLiteLocalAdapter(t), state)
	if err != nil {
		t.Fatal(err)
	}
	return e, state
}

func waitingIDs(t *testing.T, state *memStateStore) map[string]BatchKind {
	t.Helper()
	outbox, err := state.LoadOutbox()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]BatchKind{}
	for _, entry := range outbox {
		ids[entry.ChangeID] = entry.Kind
	}
	if len(ids) != len(outbox) {
		t.Errorf("%d changes wait under %d ids", len(outbox), len(ids))
	}
	return ids
}

func TestAChangeLeavesTheBookOnlyWhenItWaitsInTheOutbox(t *testing.T) {
	p := &page{}
	b := p.book()
	e, state := bookEngine(t)
	p.add(b, nil, false)
	if p.text != "" || b.Waits(bookScope) {
		t.Fatalf("nothing changed, and %s is unsent", p.text)
	}
	p.add(b, []store.RecordChange{edit("a", 1)}, false)
	p.add(b, []store.RecordChange{edit("b", 1)}, false)

	p.closed = true
	if err := b.Move(e, bookScope); err == nil || !b.Waits(bookScope) {
		t.Fatalf("the changes are forgotten, and nobody wrote that down (%v)", err)
	}
	first := waitingIDs(t, state)
	p.closed = false
	if err := b.Move(e, bookScope); err != nil || b.Waits(bookScope) {
		t.Fatalf("still unsent: %s (%v)", p.text, err)
	}
	again := waitingIDs(t, state)
	if len(first) != 2 || len(again) != 2 {
		t.Fatalf("%d changes wait, then %d, want 2 both times", len(first), len(again))
	}
	for id := range first {
		if _, same := again[id]; !same {
			t.Errorf("%s has another id after the second try", id)
		}
	}
}

// Somebody saves an edit while the changes before it go to the outbox.
func TestAChangeAddedDuringTheMoveIsMovedAsWell(t *testing.T) {
	p := &page{}
	b := p.book()
	e, state := bookEngine(t)
	p.add(b, nil, true)
	p.forgetting = func() {
		p.forgetting = nil
		p.add(b, nil, true)
	}
	before := ReadUnsent(p.text).Batches[0].ID
	if err := b.Move(e, bookScope); err != nil || p.text != "" {
		t.Fatalf("still unsent: %s (%v)", p.text, err)
	}
	ids := waitingIDs(t, state)
	last := ""
	for id, kind := range ids {
		if kind != BatchKindSnapshot {
			t.Errorf("%s is a %s", id, kind)
		}
		if id != before {
			last = id
		}
	}
	if last == "" {
		t.Errorf("the edit during the move does not wait: %v", ids)
	}
}

// When the entry cannot be read, nobody knows what the others are missing.
func TestABookThatCannotBeReadSendsEverything(t *testing.T) {
	p := &page{text: "x", unread: true}
	b := p.book()
	e, _ := bookEngine(t)
	if !b.Waits(bookScope) {
		t.Error("nothing waits, though nobody can tell")
	}
	if err := b.Move(e, bookScope); err == nil {
		t.Error("moved what could not be read")
	}
	p.add(b, []store.RecordChange{edit("a", 1)}, false)
	if u := ReadUnsent(p.text); len(u.Batches) != 1 || !u.Batches[0].Whole {
		t.Errorf("unsent is %s", p.text)
	}
}

func TestOnlyAHouseholdWithAnOwnerHasAnEntry(t *testing.T) {
	b := (&page{}).book()
	if got, ok := b.Scope("ws-1", `{"serverId":"srv-1","userId":"acct-1"}`); !ok || !got.Same(bookScope) {
		t.Errorf("the entry is %+v, %v", got, ok)
	}
	for _, raw := range []string{"", "{}", `{"serverId":"srv-1"}`, "broken"} {
		if got, ok := b.Scope("ws-1", raw); ok {
			t.Errorf("%q has the entry %+v", raw, got)
		}
	}
}
