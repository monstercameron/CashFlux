// SPDX-License-Identifier: MIT

package importai

import "testing"

func TestDecodeStatementExtractionWithBalances_275(t *testing.T) {
	payload := `{"opening_balance":"1000.00","closing_balance":"1142.50","interest_charged":"18.50","transactions":[{"date":"2026-11-05","description":"Grocery Market","amount":"-124.00","category":"Groceries","account_id":"","currency":"USD"}]}`
	rows, bal, err := DecodeStatementExtraction(payload)
	if err != nil {
		t.Fatalf("DecodeStatementExtraction: %v", err)
	}
	if len(rows) != 1 || rows[0].Description != "Grocery Market" {
		t.Fatalf("rows = %+v, want 1 row", rows)
	}
	if bal.OpeningBalance != "1000.00" || bal.ClosingBalance != "1142.50" || bal.InterestCharged != "18.50" {
		t.Fatalf("balances = %+v", bal)
	}

	// Legacy payload without balance fields still decodes cleanly.
	legacy := `{"transactions":[{"date":"2026-11-05","description":"Coffee","amount":"-5.00","category":"","account_id":"","currency":"USD"}]}`
	rows2, bal2, err := DecodeStatementExtraction(legacy)
	if err != nil {
		t.Fatalf("legacy DecodeStatementExtraction: %v", err)
	}
	if len(rows2) != 1 || bal2 != (StatementBalances{}) {
		t.Fatalf("legacy got rows=%d bal=%+v", len(rows2), bal2)
	}
}
