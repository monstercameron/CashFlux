// SPDX-License-Identifier: MIT

package importai

import (
	"encoding/json"
	"strings"

	"github.com/monstercameron/CashFlux/internal/extract"
)

// StatementBalances carries the optional summary figures printed on a bank or
// credit-card statement so the review step can verify whether extracted rows
// account for the full balance movement (#275). Empty strings mean the figure
// was not present on the document.
type StatementBalances struct {
	OpeningBalance  string `json:"opening_balance,omitempty"`
	ClosingBalance  string `json:"closing_balance,omitempty"`
	InterestCharged string `json:"interest_charged,omitempty"`
}

// DecodeStatementExtraction decodes a statement extraction payload, returning
// both the extracted transaction rows and any statement summary balances (#275).
// Payloads without summary balance fields still decode cleanly with empty
// StatementBalances.
func DecodeStatementExtraction(raw string) ([]extract.Row, StatementBalances, error) {
	var envelope struct {
		OpeningBalance  string `json:"opening_balance"`
		ClosingBalance  string `json:"closing_balance"`
		InterestCharged string `json:"interest_charged"`
		Transactions    []struct {
			Date        string `json:"date"`
			Description string `json:"description"`
			Amount      string `json:"amount"`
			Category    string `json:"category"`
			AccountID   string `json:"account_id"`
			Currency    string `json:"currency"`
		} `json:"transactions"`
	}
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&envelope); err != nil {
		// Fall back to standard DecodeExtraction for legacy payloads.
		rows, ferr := DecodeExtraction(raw)
		return rows, StatementBalances{}, ferr
	}
	rows := make([]extract.Row, 0, len(envelope.Transactions))
	for _, item := range envelope.Transactions {
		r := extract.Row{
			Date:        strings.TrimSpace(item.Date),
			Description: strings.TrimSpace(item.Description),
			Amount:      strings.TrimSpace(item.Amount),
			Category:    strings.TrimSpace(item.Category),
			AccountID:   strings.TrimSpace(item.AccountID),
			Currency:    strings.ToUpper(strings.TrimSpace(item.Currency)),
		}
		if r.Description == "" && r.Amount == "" {
			continue
		}
		rows = append(rows, r)
	}
	bal := StatementBalances{
		OpeningBalance:  strings.TrimSpace(envelope.OpeningBalance),
		ClosingBalance:  strings.TrimSpace(envelope.ClosingBalance),
		InterestCharged: strings.TrimSpace(envelope.InterestCharged),
	}
	return rows, bal, nil
}
