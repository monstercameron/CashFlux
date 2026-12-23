// SPDX-License-Identifier: MIT

package ofx

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/amountmath"
)

// Row is one normalized OFX transaction. Amount is signed minor units.
type Row struct {
	Date        time.Time
	Description string
	Amount      int64 // signed minor units, credit positive, debit negative
	FITID       string
	AccountID   string // source BANKACCTFROM/CCACCTFROM ACCTID when present (#161)
}

// RowError identifies an OFX transaction that could not be normalized.
// Index is one-based and follows the transaction order in the source file.
type RowError struct {
	Index int
	Err   string
}

// Result contains valid transactions, distinct source account IDs, optional
// statement window / ledger closing balance metadata (#171), and errors for
// rejected transactions.
type Result struct {
	Rows                []Row
	Accounts            []string
	Errors              []RowError
	StatementStart      time.Time
	StatementEnd        time.Time
	HasClosingBalance   bool
	ClosingBalanceMinor int64
	ClosingBalanceAsOf  time.Time
}

// Parse parses OFX 1.x (SGML) or OFX 2.x (XML) content from r.
// Decimals is the minor-unit precision (e.g. 2 for USD/GBP).
func Parse(r io.Reader, decimals int) ([]Row, error) {
	result, err := ParseDetailed(r, decimals)
	if err != nil {
		return nil, err
	}
	if len(result.Errors) != 0 {
		return result.Rows, fmt.Errorf("ofx: %d transaction(s) could not be parsed; first error: transaction %d: %s", len(result.Errors), result.Errors[0].Index, result.Errors[0].Err)
	}
	return result.Rows, nil
}

// ParseDetailed parses OFX and returns valid rows together with per-transaction
// errors. Invalid amounts are rejected instead of being rounded or replaced by zero.
func ParseDetailed(r io.Reader, decimals int) (Result, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return Result{}, fmt.Errorf("ofx: read input: %w", err)
	}
	statements, err := Read(string(data))
	if err != nil {
		return Result{}, err
	}
	var result Result
	for _, s := range statements {
		if s.Cut {
			// Who calls this has no way to ask whether that is all right.
			return Result{}, ErrDamaged
		}
		if s.AccountID != "" {
			result.Accounts = append(result.Accounts, s.AccountID)
		}
	}
	// One import goes into one account, so two of them are never mixed (#161).
	if len(result.Accounts) > 1 {
		return Result{Accounts: result.Accounts}, fmt.Errorf("ofx: statement contains %d separate accounts (%s); import one account at a time so transactions are not booked into the wrong account", len(result.Accounts), strings.Join(result.Accounts, ", "))
	}
	for _, s := range statements {
		result.add(s, decimals)
	}
	return result, nil
}

func (r *Result) add(s Statement, decimals int) {
	if d, err := ParseDay(s.Start); err == nil && (r.StatementStart.IsZero() || d.Before(r.StatementStart)) {
		r.StatementStart = d
	}
	if d, err := ParseDay(s.End); err == nil && d.After(r.StatementEnd) {
		r.StatementEnd = d
	}
	if amount, err := ParseAmount(s.Balance, decimals); err == nil {
		r.HasClosingBalance, r.ClosingBalanceMinor = true, amount
		r.ClosingBalanceAsOf, _ = ParseDay(s.BalanceDay)
	}
	for _, t := range s.Transactions {
		index := len(r.Rows) + len(r.Errors) + 1
		day, err := ParseDay(t.Posted)
		if err != nil {
			r.Errors = append(r.Errors, RowError{Index: index, Err: fmt.Sprintf("invalid DTPOSTED %q: %v", t.Posted, err)})
			continue
		}
		amount, err := ParseAmount(t.Amount, decimals)
		if err != nil {
			r.Errors = append(r.Errors, RowError{Index: index, Err: fmt.Sprintf("invalid TRNAMT %q: %v", t.Amount, err)})
			continue
		}
		r.Rows = append(r.Rows, Row{Date: day, Description: t.Text(), Amount: amount, FITID: t.ID, AccountID: s.AccountID})
	}
}

// Text returns what the transaction is about.
func (t Transaction) Text() string {
	if t.Name != "" {
		return t.Name
	}
	return t.Memo
}

// ParseDay returns the calendar day of an OFX time such as 20260615, 20260615120000 or
// 20260615120000.000[-5:EST]. It is the day as the bank wrote it, whatever the time and its zone.
func ParseDay(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if len(s) < 8 {
		return time.Time{}, fmt.Errorf("ofx: cannot parse date %q", s)
	}
	day, err := time.Parse("20060102", s[:8])
	if err != nil || strings.Trim(s[8:], "0123456789.[]:+-ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz/_ ") != "" {
		return time.Time{}, fmt.Errorf("ofx: cannot parse date %q", s)
	}
	return day, nil
}

// ParseAmount reads an OFX amount as signed minor units. The standard has no separators of thousands
// and allows a point or a comma as the decimal mark.
func ParseAmount(s string, decimals int) (int64, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, ".") && strings.Count(s, ",") == 1 {
		s = strings.Replace(s, ",", ".", 1)
	}
	return amountmath.Read(s, decimals, amountmath.Separators{Decimal: '.'})
}
