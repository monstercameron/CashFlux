// SPDX-License-Identifier: MIT

package store

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestTransactionFilterPersistsWithoutInvalidatingContentRevision(t *testing.T) {
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	before, content := s.Rev(), s.ContentRev()
	cursor, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetKV("cashflux:tx-filter", "month"); err != nil {
		t.Fatal(err)
	}
	if s.Rev() <= before || s.ContentRev() != content {
		t.Fatal("filter must advance the save revision but not the content revision")
	}
	if value, ok, err := s.GetKV("cashflux:tx-filter"); err != nil || !ok || value != "month" {
		t.Fatal("filter was not persisted")
	}
	target, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.CaptureChanges(cursor, target, 10)
	if err != nil || len(page.Changes) != 1 || page.Changes[0].Table != "appkv" || page.Changes[0].ID != "cashflux:tx-filter" {
		t.Fatalf("filter was not captured for persistence and sync: %+v %v", page.Changes, err)
	}
	if err := s.PutAccount(domain.Account{ID: "account", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	if s.ContentRev() <= content {
		t.Fatal("account change did not invalidate content")
	}
	content = s.ContentRev()
	if err := s.SetKV("other-key", "value"); err != nil {
		t.Fatal(err)
	}
	if s.ContentRev() <= content {
		t.Fatal("unrelated KV change must conservatively invalidate content")
	}
}

func TestTemporaryStoreMutationsDoNotChangeLiveRevisions(t *testing.T) {
	live, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	scratch, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer scratch.Close()
	before, content := live.Rev(), live.ContentRev()
	if err := scratch.Load(Dataset{}); err != nil {
		t.Fatal(err)
	}
	if err := scratch.PutAccount(domain.Account{ID: "temporary", Name: "Temporary"}); err != nil {
		t.Fatal(err)
	}
	if err := scratch.Wipe(); err != nil {
		t.Fatal(err)
	}
	if live.Rev() != before || live.ContentRev() != content {
		t.Fatal("temporary database mutations changed live database revisions")
	}
	if err := live.PutAccount(domain.Account{ID: "live", Name: "Live"}); err != nil {
		t.Fatal(err)
	}
	if live.Rev() <= before || live.ContentRev() <= content {
		t.Fatal("live mutation did not advance live database revisions")
	}
}
