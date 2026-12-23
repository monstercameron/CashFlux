package store

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTransactionsToCSVWithNamesIncludesReadableColumnsAndRoundTrips208(t *testing.T) {
	txns := []domain.Transaction{
		{
			ID:         "tx1",
			AccountID:  "acct-uuid-1234",
			Date:       time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC),
			Payee:      "Employer",
			Desc:       "November Paycheck",
			CategoryID: "cat-uuid-5678",
			Amount:     money.New(470000, "USD"),
		},
	}
	names := CSVExportNames{
		Accounts:      map[string]string{"acct-uuid-1234": "QA Everyday"},
		Categories:    map[string]string{"cat-uuid-5678": "QA Pay income"},
		CategoryPaths: map[string]string{"cat-uuid-5678": "Income / QA Pay income"},
	}
	raw, err := TransactionsToCSVWithNames(txns, names, nil)
	if err != nil {
		t.Fatalf("TransactionsToCSVWithNames: %v", err)
	}
	text := string(raw)
	for _, want := range []string{"account_name", "category_name", "category_path", "QA Everyday", "QA Pay income", "Income / QA Pay income"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in CSV output:\n%s", want, text)
		}
	}
	parsed, err := TransactionsFromCSV(raw, "USD", nil)
	if err != nil {
		t.Fatalf("round-trip TransactionsFromCSV: %v", err)
	}
	if len(parsed) != 1 || parsed[0].AccountID != "acct-uuid-1234" || parsed[0].CategoryID != "cat-uuid-5678" {
		t.Fatalf("round-trip mismatch: %+v", parsed)
	}
}
