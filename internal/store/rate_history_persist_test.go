// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func TestRateHistorySurvivesSQLiteExportImportAndSync(t *testing.T) {
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	dec1 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	acct := domain.Account{
		ID: "home", Name: "Home", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-300_000_00, "USD"), InterestRateAPR: domain.APR(6),
	}.WithRateChange(7, dec1)
	if err := s.PutAccount(acct); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.GetAccount("home")
	if err != nil || !ok || len(got.RateHistory) != 2 {
		t.Fatalf("SQLite round-trip: ok=%v history=%+v err=%v", ok, got.RateHistory, err)
	}
	if r, _ := got.RateAPROn(time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)); r != 6 {
		t.Fatalf("Nov rate = %v, want 6", r)
	}
	if r, _ := got.RateAPROn(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)); r != 7 {
		t.Fatalf("Dec rate = %v, want 7", r)
	}

	snap, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Export(snap)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(imported.Accounts) != 1 || len(imported.Accounts[0].RateHistory) != 2 {
		t.Fatalf("export/import round-trip: %+v", imported.Accounts)
	}

	// Sync round-trip: ListRecords -> RecordChange -> ReplayChanges into a second store.
	recs, _, err := s.ListRecords(context.Background(), "accounts")
	if err != nil || len(recs) != 1 {
		t.Fatalf("ListRecords: len=%d err=%v", len(recs), err)
	}
	peer, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if err := peer.ReplayChanges([]RecordChange{{Table: "accounts", ID: recs[0].ID, After: recs[0].Data}}); err != nil {
		t.Fatalf("ReplayChanges: %v", err)
	}
	synced, ok, err := peer.GetAccount("home")
	if err != nil || !ok || len(synced.RateHistory) != 2 {
		t.Fatalf("sync round-trip: ok=%v history=%+v err=%v", ok, synced.RateHistory, err)
	}
	if r, _ := synced.RateAPROn(time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)); r != 6 {
		t.Fatalf("synced Nov rate = %v, want 6", r)
	}
	if r, _ := synced.RateAPROn(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)); r != 7 {
		t.Fatalf("synced Dec rate = %v, want 7", r)
	}
}

func TestOlderFileWithoutRateHistoryLoadsSameFigures(t *testing.T) {
	// An older exported dataset with no rateHistory field on the loan account.
	const olderJSON = `{
		"version": 3,
		"household": {"id": "hh", "name": "Home", "baseCurrency": "USD"},
		"accounts": [{
			"id": "home", "name": "Home", "ownerId": "shared", "scope": "shared",
			"class": "liability", "type": "loan", "currency": "USD",
			"openingBalance": {"amount": -30000000, "currency": "USD"},
			"interestRateApr": 6,
			"minPayment": {"amount": 180000, "currency": "USD"},
			"dueDayOfMonth": 5
		}]
	}`
	loaded, err := Import([]byte(olderJSON))
	if err != nil {
		t.Fatalf("Import older dataset: %v", err)
	}
	if len(loaded.Accounts) != 1 || len(loaded.Accounts[0].RateHistory) != 0 {
		t.Fatalf("loaded accounts = %+v", loaded.Accounts)
	}
	acct := loaded.Accounts[0]
	wantAcct := domain.Account{
		ID: "home", Name: "Home", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-300_000_00, "USD"), InterestRateAPR: domain.APR(6),
		MinPayment: money.New(1_800_00, "USD"), DueDayOfMonth: 5,
	}
	first := time.Date(2026, 2, 5, 0, 0, 0, 0, time.UTC)
	gotTerms, gotSum, err := repay.OfSummary(acct, -300_000_00, 0, repay.Open{Due: first, Day: 5})
	if err != nil {
		t.Fatal(err)
	}
	wantTerms, wantSum, err := repay.OfSummary(wantAcct, -300_000_00, 0, repay.Open{Due: first, Day: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotTerms, wantTerms) || gotSum != wantSum {
		t.Fatalf("older file payoff differs:\ngot:  %+v %+v\nwant: %+v %+v", gotTerms, gotSum, wantTerms, wantSum)
	}
	gotInt, err := repay.NewBook(acct, nil, first).Interest(domain.Transaction{Date: first})
	if err != nil || gotInt != 1_500_00 {
		t.Fatalf("older file interest = %d, %v; want 150000", gotInt, err)
	}
}

func TestSavedRateHistoryWithoutInitialEntryHasNoRateBeforeStart(t *testing.T) {
	// A record saved with a dated rateHistory and no initial zero-From entry (created when an
	// unrated loan gained a rate on a later day) must report no rate before that day after
	// SQLite persistence, JSON export/import, and sync replay.
	const savedJSON = `{
		"version": 3,
		"household": {"id": "hh", "name": "Home", "baseCurrency": "USD"},
		"accounts": [{
			"id": "loan", "name": "Auto Loan", "ownerId": "shared", "scope": "shared",
			"class": "liability", "type": "loan", "currency": "USD",
			"openingBalance": {"amount": -1000000, "currency": "USD"},
			"interestRateApr": 7,
			"rateHistory": [{"from": "2026-06-01T00:00:00Z", "apr": 7}]
		}]
	}`
	loaded, err := Import([]byte(savedJSON))
	if err != nil {
		t.Fatalf("Import saved record: %v", err)
	}
	acct := loaded.Accounts[0]
	aprBefore, okBefore := acct.RateAPROn(time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC))
	if okBefore || aprBefore != 0 {
		t.Fatalf("imported RateAPROn(2026-04-10) = (%v, %v), want (0, false)", aprBefore, okBefore)
	}
	if aprOn, okOn := acct.RateAPROn(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); !okOn || aprOn != 7 {
		t.Fatalf("imported RateAPROn(2026-06-01) = (%v, %v), want (7, true)", aprOn, okOn)
	}
	if gotInt, err := repay.NewBook(acct, nil, time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)).Interest(
		domain.Transaction{Date: time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)},
	); err != nil || gotInt != 0 {
		t.Fatalf("interest before RateFrom = (%d, %v), want (0, nil)", gotInt, err)
	}

	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.PutAccount(acct); err != nil {
		t.Fatal(err)
	}
	recs, _, err := s.ListRecords(context.Background(), "accounts")
	if err != nil || len(recs) != 1 {
		t.Fatalf("ListRecords: len=%d err=%v", len(recs), err)
	}
	peer, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if err := peer.ReplayChanges([]RecordChange{{Table: "accounts", ID: recs[0].ID, After: recs[0].Data}}); err != nil {
		t.Fatalf("ReplayChanges: %v", err)
	}
	synced, ok, err := peer.GetAccount("loan")
	if err != nil || !ok {
		t.Fatalf("GetAccount: ok=%v err=%v", ok, err)
	}
	if r, has := synced.RateAPROn(time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)); has || r != 0 {
		t.Fatalf("synced RateAPROn(2026-04-10) = (%v, %v), want (0, false)", r, has)
	}
	if r, has := synced.RateAPROn(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); !has || r != 7 {
		t.Fatalf("synced RateAPROn(2026-06-01) = (%v, %v), want (7, true)", r, has)
	}
}
