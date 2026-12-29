// SPDX-License-Identifier: MIT

// Package txncsv writes transactions as a CSV file that spreadsheets open and CashFlux reads back
// without loss.
package txncsv

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Marker stands in every row of a file that Write made. MarkerV1 is that of files from before splits
// were in them.
const (
	Marker   = "cashflux-csv-v2"
	MarkerV1 = "cashflux-csv-v1"
)

// columns are the columns of the file in their order. Other tools read them by position, so a new one
// goes to the end.
var columns = []string{
	"id", "date", "account_id", "payee", "desc", "category_id",
	"amount", "currency", "transfer_account_id", "cleared", "tags", "member_id", "source",
	"transfer_group_id", "cashflux_export", "member_ids",
	"splits", "cleared_at", "legacy_member_id", "source_doc_id", "attachments", "custom",
	"reviewed", "exclude_from_reports", "balance_checkpoint_at", "note", "holding_id", "goal_id",
	"bill_account_id", "subscription_name", "money_back",
}

// nameColumns follow when names are given.
var nameColumns = []string{"account_name", "category_name", "category_path", "transfer_account_name"}

// plain are the columns that the app writes itself. In every other one is text, which a spreadsheet
// must not take for a formula.
var plain = map[string]bool{
	"date": true, "amount": true, "cleared": true, "cleared_at": true, "reviewed": true,
	"exclude_from_reports": true, "balance_checkpoint_at": true, "money_back": true,
}

// Names are the names a file has next to the ids of accounts and categories.
type Names struct {
	Accounts      map[string]string
	Categories    map[string]string
	CategoryPaths map[string]string
}

// Write returns the file. The columns for names are there when any are given. units are the
// decimals that the household counts each currency in.
func Write(txns []domain.Transaction, names Names, units currency.Units) ([]byte, error) {
	header := columns
	named := len(names.Accounts)+len(names.Categories)+len(names.CategoryPaths) > 0
	if named {
		header = append(append([]string(nil), columns...), nameColumns...)
	}
	rows := [][]string{header}
	for _, t := range txns {
		row, err := rowOf(t, units)
		if err != nil {
			return nil, err
		}
		if named {
			row = append(row, names.Accounts[t.AccountID], names.Categories[t.CategoryID],
				names.CategoryPaths[t.CategoryID], names.Accounts[t.TransferAccountID])
		}
		for i, name := range header {
			if !plain[name] {
				row[i] = csvsafe.Guard(row[i])
			}
		}
		rows = append(rows, row)
	}
	return csvsafe.File(rows)
}

// rowOf returns what stands in the columns for a transaction.
func rowOf(t domain.Transaction, units currency.Units) ([]string, error) {
	lists := map[string]any{"splits": t.Splits, "owners": t.MemberIDs, "tags": t.Tags, "attachments": t.Attachments, "custom": t.Custom}
	written := make(map[string]string, len(lists))
	for name, value := range lists {
		data, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("txncsv: transaction %s %s: %w", t.ID, name, err)
		}
		written[name] = string(data)
	}
	owner := "" // for programs that know one owner only
	if owners := t.Owners(); len(owners) > 0 {
		owner = owners[0]
	}
	return []string{
		t.ID, day(t.Date), t.AccountID, t.Payee, t.Desc, t.CategoryID,
		units.Plain(t.Amount), t.Amount.Currency,
		t.TransferAccountID, strconv.FormatBool(t.Cleared), written["tags"], owner, string(t.Source),
		t.TransferGroupID, Marker, written["owners"],
		written["splits"], moment(t.ClearedAt), t.MemberID, t.SourceDocID, written["attachments"], written["custom"],
		strconv.FormatBool(t.Reviewed), strconv.FormatBool(t.ExcludeFromReports), moment(t.BalanceCheckpointAt),
		t.Note, t.HoldingID, t.GoalID,
		t.BillAccountID, t.SubscriptionName, strconv.FormatBool(t.MoneyBack),
	}, nil
}

// day writes nothing for a transaction without a day: read back, 0001-01-01 is refused as mistyped.
func day(on time.Time) string {
	if on.IsZero() {
		return ""
	}
	return dateutil.FormatDate(on)
}

func moment(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.Format(time.RFC3339Nano)
}
