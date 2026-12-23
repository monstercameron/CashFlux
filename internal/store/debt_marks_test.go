// SPDX-License-Identifier: MIT

package store

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Everything that saves a transaction on a converted debt says that it has the one sign. What a sync
// brings in is left as it came, so that the conversion can look at it.
func TestEntriesOfAConvertedDebtAreMarked(t *testing.T) {
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: money.New(-1, "USD"), LiabilitySign: domain.LiabilityNegativeOwed, DebtRepair: &domain.DebtRepair{At: day, Copy: "c"}}
	entry := func(id, account string) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: account, Date: day, Desc: id, Amount: money.New(-1, "USD")}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.PutTransaction(entry("early", "card")))
	must(s.PutAccount(card))
	must(s.PutTransaction(entry("one", "card")))
	must(s.PutTransaction(entry("bank", "checking")))
	must(s.PutTransactionsAtomic([]domain.Transaction{entry("many", "card")}))
	if _, err := s.PutTransferBatchAtomic("op", []domain.Transaction{entry("transfer", "card")}); err != nil {
		t.Fatal(err)
	}
	must(s.PutImportBatch([]domain.Transaction{entry("file", "card")}, domain.Document{}))
	must(s.ReplayChanges([]RecordChange{{Table: "transactions", ID: "synced", After: []byte(`{"id":"synced","accountId":"card","amount":{"amount":1,"currency":"USD"}}`)}}))
	edited := entry("early", "card")
	edited.Desc = "another word"
	must(s.PutTransaction(edited))
	must(s.PutBalanceSnapshot(domain.BalanceSnapshot{ID: "s", AccountID: "card"}))

	rows, err := s.ListTransactions()
	must(err)
	for _, row := range rows {
		want := row.ID != "bank" && row.ID != "synced" && row.ID != "early"
		if got := row.DebtMark.Of(row.ID) && row.DebtMark.Read == domain.DebtNew; got != want {
			t.Errorf("%s: marked %v, want %v", row.ID, got, want)
		}
	}
	snapshots, err := s.ListBalanceSnapshots("card")
	must(err)
	if len(snapshots) != 1 || !snapshots[0].DebtMark.Of("s") {
		t.Errorf("snapshots = %+v", snapshots)
	}

	// What a conversion noted on an entry is about the debt it was on.
	moved := entry("moved", "card")
	moved.DebtMark = &domain.DebtMark{ID: "moved", Read: domain.DebtKept, Was: -1, CoveredBy: "fix"}
	must(s.PutTransaction(moved))
	moved.AccountID = "checking"
	must(s.PutTransaction(moved))
	if got, _, err := s.GetTransaction("moved"); err != nil || got.DebtMark.Read != domain.DebtNew || got.DebtMark.CoveredBy != "" {
		t.Errorf("an entry on another account: %+v, %v", got.DebtMark, err)
	}

	card.DebtRepair, card.Name = nil, "Renamed by code that does not know about conversions"
	must(s.PutAccount(card))
	if got, _, err := s.GetAccount("card"); err != nil || got.DebtRepair == nil {
		t.Errorf("the conversion is forgotten: %+v, %v", got, err)
	}
}

// A copy that wraps a dataset must never open as an empty household, whatever schema version it has.
func TestImportRefusesRecoveryCopies(t *testing.T) {
	for _, raw := range []string{
		`{"schemaVersion":3,"cashfluxRecordCheckpoint":1,"dataset":{}}`,
		`{"schemaVersion":3,"cashfluxRecordRecovery":"v1"}`,
		`{"schemaVersion":3,"cashfluxRecoveryCopies":"v1"}`,
	} {
		if _, err := Import([]byte(raw)); !errors.Is(err, ErrRecoveryCopy) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if _, err := Import([]byte(`{"schemaVersion":2}`)); err != nil {
		t.Errorf("a file of the previous version: %v", err)
	}
}
