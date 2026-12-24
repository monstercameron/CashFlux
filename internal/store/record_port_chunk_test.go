// SPDX-License-Identifier: MIT

package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestListRecordsPageMatchesListRecords(t *testing.T) {
	s := newStore(t)
	ds := SampleDataset()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	var extra []domain.Transaction
	for i := range 17 {
		extra = append(extra, domain.Transaction{
			ID: fmt.Sprintf("pg-%03d", i), AccountID: ds.Accounts[0].ID,
			Date: today.AddDate(0, 0, -i), Desc: "Item", Amount: money.New(-100, ds.Accounts[0].Currency),
		})
	}
	ds.Transactions = extra
	if err := s.Load(ds); err != nil {
		t.Fatal(err)
	}

	want, wantCursor, err := s.ListRecords(t.Context(), "transactions")
	if err != nil {
		t.Fatal(err)
	}
	var got []RawRecord
	after := ""
	pages := 0
	for {
		page, cursor, more, err := s.ListRecordsPage(t.Context(), "transactions", after, 5)
		if err != nil {
			t.Fatal(err)
		}
		if cursor != wantCursor {
			t.Fatalf("page %d cursor=%d, want %d", pages, cursor, wantCursor)
		}
		got = append(got, page...)
		pages++
		if !more {
			break
		}
		after = page[len(page)-1].ID
	}
	if len(got) != len(want) || pages != 4 {
		t.Fatalf("got %d records in %d pages, want %d in 4", len(got), pages, len(want))
	}
	for i := range want {
		if got[i].ID != want[i].ID || string(got[i].Data) != string(want[i].Data) {
			t.Fatalf("row %d mismatch: got=%q want=%q", i, got[i].ID, want[i].ID)
		}
	}
}
