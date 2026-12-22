// SPDX-License-Identifier: MIT

// Package extract turns an AI vision model's free-form JSON reply into tidy,
// reviewable transaction rows. Models are inconsistent — a top-level array or an
// object wrapper, amounts as numbers or strings, varied field names, sometimes
// wrapped in a ```json code fence — so parsing is deliberately tolerant. The
// result is intentionally slim (strings only): the UI maps rows to real
// transactions against a chosen account at import time.
//
// Pure Go, no platform dependencies; unit-tested on native Go.
package extract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/staging"
)

// Row is one extracted transaction candidate, before it is mapped to a real
// transaction. Fields are strings (as the user will review/edit them).
type Row struct {
	// ID is the stable draft identity, retained through review edits.
	ID          string
	Date        string
	Description string
	Amount      string
	Category    string
	AccountID   string
	Currency    string
	Status      string
	// Kind optionally overrides how a reviewed credit-card credit row is booked:
	// "" (auto), "repayment" (debt payment with other side unresolved, excluded
	// from income), or "refund" (keep in reports as a refund/credit) (#276).
	Kind string
	// TransferAccountID optionally names the paying/counterpart account for a
	// reviewed card repayment row (#276).
	TransferAccountID string
	// File is the line as the file has it. It stays when the row is edited in the review, so that the
	// next file with the same line is recognized (#617).
	File Line
}

// Line is what identifies a line of a file.
type Line struct{ Date, Description, Amount, Currency, AccountID string }

// Line returns what identifies the row as it is now.
func (r Row) Line() Line {
	return Line{Date: r.Date, Description: r.Description, Amount: r.Amount, Currency: r.Currency, AccountID: r.AccountID}
}

// ParseRows reads a model reply and returns the extracted rows. It accepts a bare
// JSON array, or an object with a transactions/rows/items/data array, optionally
// wrapped in a Markdown code fence. Rows with neither a description nor an amount
// are skipped. An unreadable reply is an error.
func ParseRows(reply string) ([]Row, error) {
	s := stripFence(strings.TrimSpace(reply))

	var list []map[string]any
	if err := decodeNumbers([]byte(s), &list); err != nil {
		// Maybe it's an object wrapping the array under a common key.
		var obj map[string]json.RawMessage
		if err2 := json.Unmarshal([]byte(s), &obj); err2 != nil {
			return nil, fmt.Errorf("extract: could not read the response as JSON: %w", err)
		}
		found := false
		for _, key := range []string{"transactions", "rows", "items", "data", "results"} {
			if v, ok := obj[key]; ok {
				if decodeNumbers(v, &list) == nil {
					found = true
					break
				}
			}
		}
		if !found {
			return nil, errors.New("extract: no transaction list found in the response")
		}
	}

	rows := make([]Row, 0, len(list))
	for _, m := range list {
		r := Row{
			Date:        firstString(m, "date", "Date"),
			Description: firstString(m, "description", "desc", "Description", "merchant", "payee", "name"),
			Category:    firstString(m, "category", "Category"),
			Amount:      amountString(m, "amount", "Amount", "value", "total"),
			AccountID:   firstString(m, "accountId", "account_id", "account"),
			Currency:    strings.ToUpper(firstString(m, "currency", "Currency")),
			Status:      normalizedStatus(statusString(m)),
		}
		if r.Description == "" && r.Amount == "" {
			continue
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func statusString(m map[string]any) string {
	for _, key := range []string{"status", "cleared", "pending", "Status"} {
		if value, ok := m[key]; ok {
			switch v := value.(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					if key == "pending" && normalizedStatus(v) == "cleared" {
						return "pending"
					}
					return v
				}
			case bool:
				if key == "pending" {
					if v {
						return "pending"
					}
					return "cleared"
				}
				return strconv.FormatBool(v)
			}
		}
	}
	return ""
}

// Signature keys a reviewed row by date, normalized amount, merchant, account,
// and currency. Status is omitted because imported transaction status may differ
// from the status stored in the ledger for the same transaction.
func (r Row) Signature() string {
	merchant := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(r.Description)), " "))
	return strings.TrimSpace(r.Date) + "|" + normalizeAmountForCurrency(r.Amount, r.Currency) + "|" + merchant + "|" + strings.TrimSpace(r.AccountID) + "|" + strings.ToUpper(strings.TrimSpace(r.Currency))
}

func normalizedStatus(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "true", "yes", "y", "cleared", "posted", "complete", "completed":
		return "cleared"
	case "false", "no", "n", "pending", "uncleared":
		return "pending"
	default:
		return s
	}
}

// normalizeAmountForCurrency compares amounts without converting money to floats.
func normalizeAmountForCurrency(s, code string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\u2212", "-")
	decimals := currency.Decimals(code)
	if minor, err := staging.ParseAmount(s, decimals); err == nil {
		return money.FormatMinor(minor, decimals)
	}
	return s
}

func decodeNumbers(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("extract: response must contain exactly one JSON value")
	}
	return nil
}

// stripFence removes a leading/trailing Markdown code fence (```json … ```), which
// models often add despite being told not to.
func stripFence(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, "```"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// firstString returns the first key whose value is a non-empty string.
func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

// amountString returns the first amount key coerced to a clean numeric string
// (JSON numbers retain their exact decimal spelling; strings pass through trimmed).
func amountString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok {
			continue
		}
		switch x := v.(type) {
		case json.Number:
			return x.String()
		case string:
			if t := strings.TrimSpace(x); t != "" {
				return t
			}
		}
	}
	return ""
}

// EnsureRowIDs returns a copy with an identity assigned to every new draft row.
// Call once when appending source rows and retain the IDs through edits, paging,
// async suggestions, and restaging. Equal purchases still have different IDs.
func EnsureRowIDs(rows []Row) []Row {
	out := append([]Row(nil), rows...)
	for i := range out {
		if out[i].ID == "" {
			out[i].ID = id.New()
		}
	}
	return out
}
