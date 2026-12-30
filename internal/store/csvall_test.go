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
		"README.txt", "accounts.csv", "categories.csv", "transactions.csv", "txn_links.csv", "budgets.csv",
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

func TestExportAllCSVAccountsMetadataAndTxnLinks(t *testing.T) {
	ds := Dataset{
		SchemaVersion: SchemaVersion,
		Settings:      Settings{BaseCurrency: "USD"},
		Accounts: []domain.Account{
			{
				ID: "a-chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
				Currency: "USD", OpeningBalance: money.New(1000_00, "USD"),
			},
			{
				ID: "a-loan", Name: "Auto Loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
				Currency: "USD", OpeningBalance: money.New(-18000_00, "USD"),
				InterestRateAPR: domain.APR(5.25), TermMonths: 60,
			},
			{
				ID: "a-promo", Name: "Promo Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
				Currency: "USD", OpeningBalance: money.New(500_00, "USD"),
				LiabilitySign: domain.LiabilityPositiveOwed, InterestRateAPR: domain.APR(0),
			},
		},
		TxnLinks: []domain.TxnLink{
			{ID: "lnk-3", Kind: domain.TxnLinkEventTxn, TxnIDs: []string{"t9"}, EventID: "ev-trip"},
			{ID: "lnk-1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"t1", "t2"}},
			{ID: "lnk-2", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"t3", "t4", "t5"}},
		},
	}

	files := readExportZIP(t, ds)

	readme := string(files["README.txt"])
	if !strings.Contains(readme, "spreadsheet extract") || !strings.Contains(readme, ".cfbak") {
		t.Errorf("README.txt missing extract/backup note:\n%s", readme)
	}

	acctRows := readCSVFile(t, files["accounts.csv"])
	if got := acctRows[0][17:]; strings.Join(got, ",") != "sign_convention,interest_rate_apr,term_months" {
		t.Fatalf("accounts.csv trailing headers = %v", got)
	}
	wantAccts := [][]string{
		{"", "", ""},
		{"negative_owed", "5.25", "60"},
		{"positive_owed", "0", ""},
	}
	for i, want := range wantAccts {
		if got := acctRows[i+1][17:]; strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("account row %d metadata = %v, want %v", i+1, got, want)
		}
	}

	linkRows := readCSVFile(t, files["txn_links.csv"])
	wantLinks := [][]string{
		{"id", "kind", "txn_ids", "event_id"},
		{"lnk-1", "refund-pair", "t1;t2", ""},
		{"lnk-2", "order-group", "t3;t4;t5", ""},
		{"lnk-3", "event-member", "t9", "ev-trip"},
	}
	if len(linkRows) != len(wantLinks) {
		t.Fatalf("txn_links.csv rows = %d, want %d: %v", len(linkRows), len(wantLinks), linkRows)
	}
	for i, want := range wantLinks {
		if strings.Join(linkRows[i], "|") != strings.Join(want, "|") {
			t.Errorf("txn_links.csv row %d = %v, want %v", i, linkRows[i], want)
		}
	}
}

func TestExportAllCSVFormulaInjectionEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "leading_space_equals", in: "  =SUM(A1:A2)", want: "'  =SUM(A1:A2)"},
		{name: "bom_equals", in: "\ufeff=1+1", want: "'\ufeff=1+1"},
		{name: "cr_before_formula", in: "memo\r=1+1", want: "'memo\r=1+1"},
		{name: "lf_before_formula", in: "memo\n=1+1", want: "'memo\n=1+1"},
		{name: "crlf_space_plus", in: "memo\r\n  +1+1", want: "'memo\n  +1+1"},
		{name: "leading_plus", in: "+cmd|' /C calc'!A0", want: "'+cmd|' /C calc'!A0"},
		{name: "leading_minus_expr", in: "-1+1", want: "'-1+1"},
		{name: "leading_at", in: "@SUM(1+1)", want: "'@SUM(1+1)"},
		{name: "leading_tab", in: "\t=1+1", want: "'\t=1+1"},
		{name: "plain_multiline", in: "line1\nline2", want: "line1\nline2"},
	}
	var accts []domain.Account
	for i, tc := range cases {
		accts = append(accts, domain.Account{
			ID: "a" + string(rune('a'+i)), Name: tc.name, Notes: tc.in,
			Type: domain.TypeChecking, Class: domain.ClassAsset,
			Currency: "USD", OpeningBalance: money.New(-45_25, "USD"),
		})
	}
	ds := Dataset{
		SchemaVersion: SchemaVersion,
		Settings:      Settings{BaseCurrency: "USD"},
		Accounts:      accts,
	}

	files := readExportZIP(t, ds)
	rows := readCSVFile(t, files["accounts.csv"])
	if len(rows) != len(cases)+1 {
		t.Fatalf("accounts.csv rows = %d, want %d", len(rows), len(cases)+1)
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rows[i+1][16]; got != tc.want {
				t.Errorf("notes = %q, want %q", got, tc.want)
			}
			if got := rows[i+1][5]; got != "-45.25" {
				t.Errorf("opening_balance = %q, want unescaped -45.25", got)
			}
		})
	}
}

func readExportZIP(t *testing.T, ds Dataset) map[string][]byte {
	t.Helper()
	raw, err := ExportAllCSV(ds)
	if err != nil {
		t.Fatalf("ExportAllCSV: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	files := make(map[string][]byte, len(zr.File))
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
	return files
}

func readCSVFile(t *testing.T, raw []byte) [][]string {
	t.Helper()
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}))).ReadAll()
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	return rows
}

func mustRate(t *testing.T, s string) money.Rate {
	t.Helper()
	r, err := money.ParseRate(s)
	if err != nil {
		t.Fatalf("ParseRate(%q): %v", s, err)
	}
	return r
}
