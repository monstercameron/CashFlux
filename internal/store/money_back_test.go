// SPDX-License-Identifier: MIT

package store

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMoneyBackJSONAndCSVRoundTrip(t *testing.T) {
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	day := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	if err := s.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutCategory(domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense}); err != nil {
		t.Fatal(err)
	}
	mb := domain.Transaction{
		ID: "mb1", AccountID: "chk", Date: day, Payee: "Corner Shop", Desc: "Corner Shop",
		CategoryID: "shop", Amount: money.New(3500, "USD"), MoneyBack: true,
	}
	plain := domain.Transaction{
		ID: "inc1", AccountID: "chk", Date: day, Payee: "Payroll", Desc: "Payroll",
		Amount: money.New(100000, "USD"),
	}
	if err := s.PutTransaction(mb); err != nil {
		t.Fatal(err)
	}
	if err := s.PutTransaction(plain); err != nil {
		t.Fatal(err)
	}

	// Dataset JSON round-trip.
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Export(snap)
	if err != nil {
		t.Fatal(err)
	}
	reimported, err := Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if err := s2.Load(reimported); err != nil {
		t.Fatal(err)
	}
	gotSnap, err := s2.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	gotTxns := gotSnap.Transactions
	byID := map[string]domain.Transaction{}
	for _, tx := range gotTxns {
		byID[tx.ID] = tx
	}
	if !byID["mb1"].MoneyBack {
		t.Fatalf("JSON round-trip lost MoneyBack on mb1")
	}
	if byID["inc1"].MoneyBack {
		t.Fatalf("JSON round-trip set MoneyBack on inc1")
	}

	// CSV round-trip.
	csvBytes, err := TransactionsToCSV([]domain.Transaction{mb, plain}, nil)
	if err != nil {
		t.Fatal(err)
	}
	parsed, skipped, err := TransactionsFromCSVResilient(csvBytes, "USD", nil)
	if err != nil || len(skipped) != 0 || len(parsed) != 2 {
		t.Fatalf("CSV round-trip failed: len=%d skipped=%v err=%v", len(parsed), skipped, err)
	}
	csvByID := map[string]domain.Transaction{}
	for _, tx := range parsed {
		csvByID[tx.ID] = tx
	}
	if !csvByID["mb1"].MoneyBack {
		t.Fatalf("CSV round-trip lost MoneyBack on mb1")
	}
	if csvByID["inc1"].MoneyBack {
		t.Fatalf("CSV round-trip set MoneyBack on inc1")
	}

	// Legacy CSV without money_back column still loads with MoneyBack=false.
	legacyCSV := strings.Join([]string{
		"id,date,account_id,payee,desc,category_id,amount,currency,transfer_account_id,cleared,tags,member_id,source,transfer_group_id,cashflux_export",
		"old1,2026-03-15,chk,Corner Shop,Corner Shop,shop,35.00,USD,,false,[],,manual,,cashflux-csv-v2",
	}, "\n")
	legacyTxns, legacySkipped, err := TransactionsFromCSVResilient([]byte(legacyCSV), "USD", nil)
	if err != nil || len(legacySkipped) != 0 || len(legacyTxns) != 1 {
		t.Fatalf("legacy CSV import failed: len=%d skipped=%v err=%v", len(legacyTxns), legacySkipped, err)
	}
	if legacyTxns[0].MoneyBack {
		t.Fatalf("legacy CSV unexpectedly set MoneyBack=true")
	}
}

// A copy from an older version can have money back under income. Reading it takes the category off and
// remembers it. Reading it once more changes nothing, and neither the copy nor what is right is touched.
func TestReadingACopyTakesIncomeOffMoneyBack(t *testing.T) {
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	payment := func(id, category string, back bool, lines ...domain.CategorySplit) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", Date: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), Payee: id, Desc: id, Amount: usd(100), CategoryID: category, MoneyBack: back, Splits: lines}
	}
	ds := Dataset{SchemaVersion: SchemaVersion,
		Accounts:   []domain.Account{{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}},
		Categories: []domain.Category{{ID: "shop", Name: "Shopping", Kind: domain.KindExpense}, {ID: "sal", Name: "Salary", Kind: domain.KindIncome}},
		Transactions: []domain.Transaction{
			payment("a", "sal", true), payment("b", "shop", true), payment("c", "sal", false),
			payment("d", "", true, domain.CategorySplit{CategoryID: "sal", Amount: usd(60)}, domain.CategorySplit{CategoryID: "shop", Amount: usd(40)}),
		}}
	raw, err := Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if a, b, c, d := got.Transactions[0], got.Transactions[1], got.Transactions[2], got.Transactions[3]; a.CategoryID != "" || b.CategoryID != "shop" || c.CategoryID != "sal" ||
		d.Splits[0].CategoryID != "" || d.Splits[1].CategoryID != "shop" {
		t.Errorf("read: %+v", got.Transactions)
	}
	if len(got.KV) != 2 || got.KV["cashflux:money-back:a"] != `{"category":"sal"}` || got.KV["cashflux:money-back:d"] != `{"lines":["sal",""]}` {
		t.Errorf("remembered: %q", got.KV)
	}
	if ds.Transactions[0].CategoryID != "sal" || ds.Transactions[3].Splits[0].CategoryID != "sal" {
		t.Errorf("the copy itself changed: %+v", ds.Transactions)
	}
	if _, changed := MendMoneyBack(got); len(changed) != 0 {
		t.Errorf("a second time changes %q", changed)
	}
}
