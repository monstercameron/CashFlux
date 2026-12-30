// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ncruces/go-sqlite3"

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

// Working out a question takes SQLite longer than answering it for a small page, so the pages of a long
// table are one question.
func TestTheNextPagesAreOneStatement(t *testing.T) {
	s := newStore(t)
	ds := SampleDataset()
	if err := s.Load(ds); err != nil {
		t.Fatal(err)
	}
	after, more, pages := "", true, 0
	var kept *sqlite3.Stmt
	for more {
		page, _, further, err := s.ListRecordsPage(t.Context(), "transactions", after, 50)
		if err != nil {
			t.Fatal(err)
		}
		if after, more = page[len(page)-1].ID, further; !more {
			break
		}
		if pages++; pages == 2 {
			kept = s.page.Stmt
		}
		if pages < 2 {
			continue
		}
		if s.page.Stmt != kept || kept == nil {
			t.Fatalf("page %d has a statement of its own", pages)
		}
		if again := kept.Status(sqlite3.STMTSTATUS_REPREPARE, false); again != 0 {
			t.Fatalf("until page %d the statement was prepared again %d times", pages, again)
		}
	}
	if pages < 5 {
		t.Fatalf("only %d pages were read", pages)
	}
	if s.page.Stmt != nil {
		t.Error("the statement is kept after the last page")
	}
}

// A reader may stop in the middle, and somebody may write between two pages.
func TestAPageLeftOpenIsClosedWithTheStore(t *testing.T) {
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	ds := SampleDataset()
	if err := s.Load(ds); err != nil {
		t.Fatal(err)
	}
	first, _, _, err := s.ListRecordsPage(t.Context(), "transactions", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	after := first[4].ID
	next, _, _, err := s.ListRecordsPage(t.Context(), "transactions", after, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteTransaction(next[0].ID); err != nil {
		t.Fatal(err)
	}
	again, _, _, err := s.ListRecordsPage(t.Context(), "transactions", after, 5)
	if err != nil {
		t.Fatal(err)
	}
	if again[0].ID != next[1].ID || string(again[0].Data) != string(next[1].Data) {
		t.Errorf("after the change the page begins with %s, want %s", again[0].ID, next[1].ID)
	}
	if other, _, _, err := s.ListRecordsPage(t.Context(), "categories", "a", 2); err != nil || len(other) != 2 {
		t.Errorf("a page of another table has %d records, %v", len(other), err)
	}
	if s.page.Stmt == nil {
		t.Fatal("nothing is left open")
	}
	if err := s.Close(); err != nil {
		t.Errorf("Close = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Errorf("a second Close = %v", err)
	}
}

func TestScanRecordsAndCountMatchListRecords(t *testing.T) {
	s := newStore(t)
	ds := SampleDataset()
	if err := s.Load(ds); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"transactions", "accounts", "settings"} {
		want, wantCursor, err := s.ListRecords(t.Context(), table)
		if err != nil {
			t.Fatalf("%s ListRecords: %v", table, err)
		}
		count, countCursor, err := s.CountRecords(t.Context(), table)
		if err != nil || count != len(want) || countCursor != wantCursor {
			t.Fatalf("%s CountRecords = (%d, %d, %v), want (%d, %d, nil)", table, count, countCursor, err, len(want), wantCursor)
		}
		var got []RawRecord
		scanCursor, err := s.ScanRecords(t.Context(), table, func(id string, data []byte) error {
			got = append(got, RawRecord{ID: id, Data: append([]byte(nil), data...)})
			return nil
		})
		if err != nil || scanCursor != wantCursor || len(got) != len(want) {
			t.Fatalf("%s ScanRecords = (%d rows, cursor=%d, err=%v), want (%d, %d, nil)", table, len(got), scanCursor, err, len(want), wantCursor)
		}
		for i := range want {
			if got[i].ID != want[i].ID || string(got[i].Data) != string(want[i].Data) {
				t.Fatalf("%s row %d mismatch", table, i)
			}
		}
	}
}

// FuzzScanRecordsParityWithSQL compares the direct sqlite3 statement readers (ScanRecords,
// ScanRecordsPage, CountRecords) against database/sql appendRecords across empty, damaged,
// enormous, and older records in both regular tables and settings (credential redaction).
func FuzzScanRecordsParityWithSQL(f *testing.F) {
	f.Add("t1", `{"id":"t1","desc":"ok","amount":{"Amount":-100,"Currency":"USD"}}`, false)
	f.Add("t2", ``, false)
	f.Add("t3", `{not valid json`, false)
	f.Add("t4", `{"id":"t4","desc":"`+strings.Repeat("é", 4096)+`"}`, false)
	f.Add("global", `{"baseCurrency":"USD","openaiApiKey":"sk-secret","syncToken":"tok"}`, true)
	f.Add("global", `{broken settings`, true)
	f.Add("id\x00with\nctrl", `{"id":"a","memberId":"legacy"}`, false)
	f.Add("", `{"id":"","desc":"empty-key"}`, false)
	s, err := NewMemory()
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { _ = s.Close() })
	var mu sync.Mutex
	f.Fuzz(func(t *testing.T, id, payload string, isSettings bool) {
		if len(id) > 256 || len(payload) > 128<<10 {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		ctx := t.Context()
		tableName := "transactions"
		if isSettings {
			tableName = "settings"
		}
		table, err := s.recordTable(tableName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, "DELETE FROM "+table.name); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO "+table.name+" ("+table.key+","+table.value+") VALUES (?, ?)", id, payload); err != nil {
			t.Fatal(err)
		}
		if !isSettings {
			if _, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO "+table.name+" ("+table.key+","+table.value+") VALUES (?, ?)", id+"-z", `{"id":"z"}`); err != nil {
				t.Fatal(err)
			}
		}
		var want []RawRecord
		var wantErr error
		err = s.reading(ctx, func(conn *sql.Conn, _ uint64) error {
			want, wantErr = appendRecords(ctx, conn, table.name, nil, "SELECT "+table.key+","+table.value+" FROM "+table.name+" ORDER BY "+table.key)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		var got []RawRecord
		_, scanErr := s.ScanRecords(ctx, tableName, func(rid string, data []byte) error {
			got = append(got, RawRecord{ID: rid, Data: bytes.Clone(data)})
			return nil
		})
		if (scanErr != nil) != (wantErr != nil) {
			t.Fatalf("ScanRecords err mismatch: got=%v want=%v (id=%q)", scanErr, wantErr, id)
		}
		if wantErr == nil {
			if len(got) != len(want) {
				t.Fatalf("ScanRecords count=%d want=%d", len(got), len(want))
			}
			for i := range want {
				if got[i].ID != want[i].ID || !bytes.Equal(got[i].Data, want[i].Data) {
					t.Fatalf("ScanRecords row %d mismatch: got=(%q,%q) want=(%q,%q)", i, got[i].ID, got[i].Data, want[i].ID, want[i].Data)
				}
			}
		}
		// Compare paged ScanRecordsPage (limit=2) with ScanRecords.
		var paged []RawRecord
		after := ""
		var pageErr error
		for {
			var last string
			var more bool
			last, _, more, pageErr = s.ScanRecordsPage(ctx, tableName, after, 2, func(rid string, data []byte) error {
				paged = append(paged, RawRecord{ID: rid, Data: bytes.Clone(data)})
				return nil
			})
			if pageErr != nil || !more {
				break
			}
			after = last
		}
		if (pageErr != nil) != (wantErr != nil) {
			t.Fatalf("ScanRecordsPage err mismatch: got=%v want=%v", pageErr, wantErr)
		}
		if wantErr == nil {
			if len(paged) != len(want) {
				t.Fatalf("ScanRecordsPage count=%d want=%d", len(paged), len(want))
			}
			for i := range want {
				if paged[i].ID != want[i].ID || !bytes.Equal(paged[i].Data, want[i].Data) {
					t.Fatalf("ScanRecordsPage row %d mismatch", i)
				}
			}
		}
	})
}
