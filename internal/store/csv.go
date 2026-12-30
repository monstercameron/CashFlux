// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"encoding/csv"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/textdecode"
	"github.com/monstercameron/CashFlux/internal/txncsv"
)

// CSVExportNames supplies human-readable names alongside internal IDs when
// exporting filtered or selected transactions to CSV (#208).
type CSVExportNames = txncsv.Names

// TransactionsToCSV serializes transactions to CSV with a header row. Amounts
// are written as plain decimals in the transaction's currency. units are the decimals that the household counts
// each currency in, as in all that follows.
func TransactionsToCSV(txns []domain.Transaction, units currency.Units) ([]byte, error) {
	return txncsv.Write(txns, CSVExportNames{}, units)
}

// TransactionsToCSVWithNames is TransactionsToCSV with columns for the names of
// accounts and categories at the end (#208).
func TransactionsToCSVWithNames(txns []domain.Transaction, names CSVExportNames, units currency.Units) ([]byte, error) {
	return txncsv.Write(txns, names, units)
}

// csvReader accepts UTF-8 CSV exported by CashFlux and common bank downloads.
// The delimiter is selected from the header line so quoted data rows are parsed
// by encoding/csv without guessing based on their contents.
func csvReader(data []byte) *csv.Reader {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	if header, _, err := bytes.Cut(data, []byte("\n")); err {
		if bytes.Count(header, []byte(";")) > bytes.Count(header, []byte(",")) {
			reader.Comma = ';'
		}
	}
	return reader
}

// CSVRowError records a single row that could not be parsed during a resilient
// CSV import. Line is the 1-based CSV line number (header = 1).
type CSVRowError struct {
	Line   int
	Reason string
	// Source retains editable source values even when the row could not parse.
	Source CSVSourceRow
}

// CSVSourceRow retains raw values for correction in the shared import draft.
type CSVSourceRow struct {
	Date, Description, Amount, Currency, Account string
}

// TransactionsFromCSVResilient parses transactions from CSV without aborting on
// per-row problems. Structural failures (unreadable CSV, missing or empty file)
// are returned as err. Per-row problems (missing amount, bad number, bad date)
// are collected in skipped so the caller can report them without losing the
// valid rows. The semantics of column matching, id generation, and currency
// defaulting are identical to TransactionsFromCSV.
func TransactionsFromCSVResilient(data []byte, defaultCurrency string, units currency.Units) (txns []domain.Transaction, skipped []CSVRowError, err error) {
	return TransactionsFromCSVResilientForAccounts(data, defaultCurrency, "", nil, units)
}

// CSVAccount supplies the identity and currency needed to parse rows for an account.
type CSVAccount struct {
	ID       string
	Name     string
	Currency string
	Archived bool
}

// TransactionsFromCSVResilientForAccounts parses amounts using the currency of
// the resolved account. It preserves row failures for the import preflight.
func TransactionsFromCSVResilientForAccounts(data []byte, defaultCurrency, fallbackAccountID string, accountCurrencies map[string]string, units currency.Units) (txns []domain.Transaction, skipped []CSVRowError, err error) {
	var accounts []CSVAccount
	if accountCurrencies != nil {
		accounts = make([]CSVAccount, 0, len(accountCurrencies))
	}
	for accountID, curr := range accountCurrencies {
		accounts = append(accounts, CSVAccount{ID: accountID, Currency: curr})
	}
	return TransactionsFromCSVResilientForAccountList(data, defaultCurrency, fallbackAccountID, accounts, units)
}

// TransactionsFromCSVResilientForAccountList parses CSV amounts using each row's
// explicit currency or its resolved account currency before converting to minor units.
// Account names are resolved case-insensitively; blank account cells use fallbackAccountID.
// Unknown explicit accounts and currency mismatches are row errors.
func TransactionsFromCSVResilientForAccountList(data []byte, defaultCurrency, fallbackAccountID string, accounts []CSVAccount, units currency.Units) (txns []domain.Transaction, skipped []CSVRowError, err error) {
	decoded, err := textdecode.Decode(data)
	if err != nil {
		return nil, nil, fmt.Errorf("store: decode CSV: %w", err)
	}
	records, err := csvReader([]byte(decoded)).ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("store: csv read: %w", err)
	}
	if len(records) == 0 {
		return nil, nil, nil
	}
	table := newCSVTable(records, accounts, units)
	table.currency, table.account = defaultCurrency, fallbackAccountID
	txns = make([]domain.Transaction, 0, len(table.rows))
	for i, row := range table.rows {
		txn, err := table.transaction(row)
		if err != nil {
			skipped = append(skipped, CSVRowError{Line: i + 2, Reason: err.Error(), Source: row.source()})
			continue
		}
		txns = append(txns, txn)
	}
	return txns, skipped, nil
}

// TransactionsFromCSV parses transactions from CSV. Columns are matched by their
// header name (case-insensitive), so column order and extra columns are
// tolerated. Rows missing an id get a fresh one. Only amount is required: when a
// row has no currency column/value, defaultCurrency is used (the caller passes
// the base currency), so the documented `date,payee,amount,account` shape works
// without an explicit currency column (C27). The account/category/member columns
// are read from either the export's `*_id` headers or the friendly `account`/
// `category`/`member` names; values given as names are resolved to ids by the
// caller (appstate), which has the entity lists.
// TransactionsFromCSV is the fail-fast compatibility wrapper around the resilient parser.
func TransactionsFromCSV(data []byte, defaultCurrency string, units currency.Units) ([]domain.Transaction, error) {
	txns, skipped, err := TransactionsFromCSVResilient(data, defaultCurrency, units)
	if err != nil {
		return nil, err
	}
	if len(skipped) > 0 {
		return nil, fmt.Errorf("store: csv line %d: %s", skipped[0].Line, skipped[0].Reason)
	}
	return txns, nil
}
