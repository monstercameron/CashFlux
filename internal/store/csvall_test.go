// SPDX-License-Identifier: MIT

package store

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func TestExportAllCSVWritesEveryTableWithFormulaGuardAndDeterminism(t *testing.T) {
	day := time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC)
	ds := Dataset{
		SchemaVersion: SchemaVersion,
		Settings: Settings{
			BaseCurrency:      "USD",
			BudgetMethodology: "zero-based",
			FXRates:           map[string]money.Rate{"EUR": mustRate(t, "1.08")},
		},
		Members:    []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
		Accounts:   []domain.Account{{ID: "a1", Name: "=SUM(A1:A2)", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(1234_56, "USD")}},
		Categories: []domain.Category{{ID: "c1", Name: "Food", Kind: domain.KindExpense}, {ID: "c2", Name: "Groceries", Kind: domain.KindExpense, ParentID: "c1"}},
		Transactions: []domain.Transaction{{
			ID: "t1", AccountID: "a1", Date: day, Payee: "+1+1", Desc: "Market", CategoryID: "c2",
			Amount: money.New(-45_25, "USD"),
		}},
		Budgets:          []domain.Budget{{ID: "b1", Name: "Food", CategoryID: "c1", Period: domain.PeriodMonthly, Limit: money.New(600_00, "USD")}},
		Goals:            []domain.Goal{{ID: "g1", Name: "Emergency", TargetAmount: money.New(5000_00, "USD"), CurrentAmount: money.New(1000_00, "USD")}},
		Recurring:        []domain.Recurring{{ID: "r1", Label: "Rent", Amount: money.New(-1500_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day}},
		BalanceSnapshots: []domain.BalanceSnapshot{{ID: "s1", AccountID: "a1", BalanceMinor: 1234_56, Currency: "USD", AsOf: day}},
		Tasks:            []domain.Task{{ID: "tk1", Title: "Review bills", Status: domain.StatusOpen, Due: day}},
		Rules:            []rules.Rule{{ID: "rl1", Match: "market", SetCategoryID: "c2"}},
		Institutions:     []domain.Institution{{ID: "i1", Name: "First Credit Union"}},
	}

	raw1, err := ExportAllCSV(ds)
	if err != nil {
		t.Fatalf("ExportAllCSV failed: %v", err)
	}
	raw2, err := ExportAllCSV(ds)
	if err != nil {
		t.Fatalf("second ExportAllCSV failed: %v", err)
	}
	if !bytes.Equal(raw1, raw2) {
		t.Fatal("ExportAllCSV is not deterministic")
	}

	zr, err := zip.NewReader(bytes.NewReader(raw1), int64(len(raw1)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		files[f.Name] = b
	}
	for _, want := range []string{
		"README.txt", "accounts.csv", "categories.csv", "transactions.csv", "budgets.csv",
		"goals.csv", "recurring.csv", "balance_snapshots.csv", "holdings.csv", "realized_sales.csv",
		"tasks.csv", "members.csv", "events.csv", "rules.csv", "institutions.csv",
		"shared_expenses.csv", "settlements.csv", "earmarks.csv", "documents.csv", "settings.csv",
	} {
		if _, ok := files[want]; !ok {
			t.Errorf("missing %s in ZIP archive", want)
		}
	}

	// Formula guard on account name ("=SUM(A1:A2)") and transaction payee ("+1+1").
	acctRows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(files["accounts.csv"], []byte{0xef, 0xbb, 0xbf}))).ReadAll()
	if err != nil || len(acctRows) != 2 {
		t.Fatalf("accounts.csv rows=%d err=%v", len(acctRows), err)
	}
	if acctRows[1][1] != "'=SUM(A1:A2)" {
		t.Errorf("account formula cell = %q, want \"'=SUM(A1:A2)\"", acctRows[1][1])
	}
	if acctRows[1][5] != "1234.56" {
		t.Errorf("account opening_balance = %q, want 1234.56", acctRows[1][5])
	}
	// Transactions CSV includes category path ("Food / Groceries") and formula guard.
	txnText := string(files["transactions.csv"])
	if !strings.Contains(txnText, "Food / Groceries") || !strings.Contains(txnText, "'+1+1") {
		t.Errorf("transactions.csv missing category path or formula guard: %s", txnText)
	}
	// Settings CSV includes base currency and FX rate.
	if !strings.Contains(string(files["settings.csv"]), "fx_rate.EUR") {
		t.Errorf("settings.csv missing fx_rate.EUR: %s", string(files["settings.csv"]))
	}
}

func mustRate(t *testing.T, s string) money.Rate {
	t.Helper()
	r, err := money.ParseRate(s)
	if err != nil {
		t.Fatalf("ParseRate(%q): %v", s, err)
	}
	return r
}
