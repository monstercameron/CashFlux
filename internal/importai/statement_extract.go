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

// PDFExtractionSchemaForCategories returns the strict JSON Schema for PDF
// statement extraction. In addition to the transactions array, it asks the
// model to capture the statement's opening balance, closing balance, and
// current-period interest charged (empty string if absent) so the review step
// can detect omitted rows such as a posted interest charge (#275).
func PDFExtractionSchemaForCategories(categories []string) []byte {
	allowed := uniqueTrimmed(categories)
	catProp := map[string]any{"type": "string"}
	if len(allowed) > 0 && len(allowed) <= 200 {
		enum := make([]json.RawMessage, 0, len(allowed)+1)
		enum = append(enum, json.RawMessage(`""`))
		for _, category := range allowed {
			b, _ := json.Marshal(category)
			enum = append(enum, b)
		}
		catProp = map[string]any{"type": "string", "enum": enum}
	}
	b, err := json.Marshal(struct {
		Type       string         `json:"type"`
		Additional bool           `json:"additionalProperties"`
		Properties map[string]any `json:"properties"`
		Required   []string       `json:"required"`
	}{
		Type:       "object",
		Additional: false,
		Properties: map[string]any{
			"opening_balance":  map[string]any{"type": "string"},
			"closing_balance":  map[string]any{"type": "string"},
			"interest_charged": map[string]any{"type": "string"},
			"transactions": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"date":        map[string]any{"type": "string"},
						"description": map[string]any{"type": "string"},
						"amount":      map[string]any{"type": "string"},
						"category":    map[string]any(catProp),
						"account_id":  map[string]any{"type": "string"},
						"currency":    map[string]any{"type": "string"},
					},
					"required": []string{"date", "description", "amount", "category", "account_id", "currency"},
				},
			},
		},
		Required: []string{"opening_balance", "closing_balance", "interest_charged", "transactions"},
	})
	if err != nil {
		return ExtractionSchemaForCategories(categories)
	}
	return b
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
