// SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/receiptmatch"
	"github.com/monstercameron/CashFlux/internal/staging"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/validate"
)

// importTransferNearDays matches the kernel's window (internal/kernel/documents nearDays).
const importTransferNearDays = 5

// planImportTransfers ensures every imported row marked as a transfer books both
// sides atomically or links to an existing opposite transaction in the counterpart
// account (#617). It validates the target account and currency first so neither
// side is ever written alone.
func (a *App) planImportTransfers(prepared []domain.Transaction, docID string) (extra []domain.Transaction, changes []store.RecordChange, err error) {
	hasTransfer := false
	for i := range prepared {
		if prepared[i].IsTransfer() {
			hasTransfer = true
			break
		}
	}
	if !hasTransfer {
		return nil, nil, nil
	}
	accounts := a.Accounts()
	acctByID := make(map[string]domain.Account, len(accounts))
	for _, ac := range accounts {
		acctByID[ac.ID] = ac
	}
	existing, err := a.store.ListTransactions()
	if err != nil {
		return nil, nil, fmt.Errorf("plan import transfers: read ledger: %w", err)
	}
	claimed := map[string]bool{}
	for i := range prepared {
		tx := &prepared[i]
		if !tx.IsTransfer() {
			continue
		}
		fromAcc, okFrom := acctByID[tx.AccountID]
		toAcc, okTo := acctByID[tx.TransferAccountID]
		if !okFrom || !okTo || toAcc.ID == fromAcc.ID || toAcc.Archived {
			return nil, nil, fmt.Errorf("transfer target account %q is unavailable", tx.TransferAccountID)
		}
		if fromAcc.Currency != toAcc.Currency {
			return nil, nil, fmt.Errorf("transfer currency %s does not match target account currency %s", fromAcc.Currency, toAcc.Currency)
		}
		flow, ferr := money.Mul(tx.Amount.Amount, fromAcc.InflowSign())
		if ferr != nil {
			return nil, nil, fmt.Errorf("transfer amount overflow: %w", ferr)
		}
		oppFlow, ferr := money.Neg(flow)
		if ferr != nil {
			return nil, nil, fmt.Errorf("transfer amount overflow: %w", ferr)
		}
		groupID := "import-xfer-" + tx.ID
		partnerIdx := findOppositeTransferCandidate(existing, claimed, toAcc, oppFlow, fromAcc.Currency, tx.Date)
		if partnerIdx >= 0 {
			before := existing[partnerIdx]
			after := before
			after.TransferAccountID = fromAcc.ID
			after.TransferGroupID = groupID
			after.CategoryID = ""
			tx.TransferGroupID = groupID
			claimed[before.ID] = true
			ch, cerr := importChange("transactions", after.ID, before, after)
			if cerr != nil {
				return nil, nil, cerr
			}
			changes = append(changes, ch)
			continue
		}
		otherMinor, ferr := money.Mul(oppFlow, toAcc.InflowSign())
		if ferr != nil {
			return nil, nil, fmt.Errorf("transfer counterpart amount overflow: %w", ferr)
		}
		tx.TransferGroupID = groupID
		other := domain.Transaction{
			ID:                tx.ID + ":other",
			AccountID:         toAcc.ID,
			TransferAccountID: fromAcc.ID,
			TransferGroupID:   groupID,
			Date:              tx.Date,
			Desc:              tx.Desc,
			Payee:             fromAcc.Name,
			Amount:            money.New(otherMinor, toAcc.Currency),
			Source:            tx.Source,
			SourceDocID:       docID,
			Reviewed:          true,
		}
		if issues := validate.ValidateTransaction(other, accounts...); !issues.OK() {
			return nil, nil, fmt.Errorf("transfer counterpart invalid: %w", issues)
		}
		extra = append(extra, other)
	}
	return extra, changes, nil
}

func findOppositeTransferCandidate(existing []domain.Transaction, claimed map[string]bool, toAcc domain.Account, oppFlow int64, currency string, when time.Time) int {
	bestIdx, bestDays := -1, importTransferNearDays+1
	for i := range existing {
		t := existing[i]
		if claimed[t.ID] || t.AccountID != toAcc.ID || t.IsTransfer() || t.IsBalanceCheckpoint() || t.HasSplits() {
			continue
		}
		if t.Amount.Currency != currency {
			continue
		}
		flow, err := money.Mul(t.Amount.Amount, toAcc.InflowSign())
		if err != nil || flow != oppFlow {
			continue
		}
		days := int(when.Truncate(24*time.Hour).Sub(t.Date.Truncate(24*time.Hour)) / (24 * time.Hour))
		if days < 0 {
			days = -days
		}
		if days <= importTransferNearDays && days < bestDays {
			bestIdx, bestDays = i, days
		}
	}
	return bestIdx
}

// markReceiptMatches checks staged New expense rows against existing scanned
// receipts in the ledger using receiptmatch.Match (the same rule the kernel uses)
// so a receipt and its later bank line are not silently counted twice (#617).
// Rows listed in allowSeparate were explicitly confirmed by the user as distinct.
func markReceiptMatches(batch *staging.Batch, existing []domain.Transaction, accounts []domain.Account, allowSeparate map[string]bool) {
	acctByID := make(map[string]domain.Account, len(accounts))
	for _, ac := range accounts {
		acctByID[ac.ID] = ac
	}
	// Strip splits on scanned receipt copies so receiptmatch.Match can score them
	// with its exact currency, amount, and 5-day window rule.
	receipts := make([]domain.Transaction, 0)
	for _, t := range existing {
		if t.Source != domain.TxnSourceScanned || !t.HasSplits() || t.IsTransfer() || t.IsBalanceCheckpoint() {
			continue
		}
		ac, ok := acctByID[t.AccountID]
		if !ok {
			continue
		}
		flow, err := money.Mul(t.Amount.Amount, ac.InflowSign())
		if err != nil || flow >= 0 {
			continue
		}
		cp := t
		cp.Splits = nil
		cp.Amount = money.New(flow, t.Amount.Currency)
		receipts = append(receipts, cp)
	}
	if len(receipts) == 0 {
		return
	}
	claimed := map[string]bool{}
	changed := false
	for i := range batch.Rows {
		row := &batch.Rows[i]
		if row.Verdict != staging.New || allowSeparate[row.ID] || row.Transaction.IsTransfer() {
			continue
		}
		ac, ok := acctByID[row.AccountID]
		if !ok {
			continue
		}
		flow, err := money.Mul(row.Transaction.Amount.Amount, ac.InflowSign())
		if err != nil || flow >= 0 {
			continue
		}
		positive, err := money.Neg(flow)
		if err != nil {
			continue
		}
		sameAcct := slices.DeleteFunc(slices.Clone(receipts), func(t domain.Transaction) bool {
			return t.AccountID != row.AccountID || claimed[t.ID]
		})
		if len(sameAcct) == 0 {
			continue
		}
		merchant := strings.TrimSpace(row.Transaction.Payee)
		if merchant == "" {
			merchant = row.Transaction.Desc
		}
		cands := receiptmatch.Match(money.New(positive, row.Currency), merchant, row.Date, sameAcct, receiptmatch.DefaultWindowDays)
		if len(cands) == 0 {
			continue
		}
		hit := cands[0].Txn
		claimed[hit.ID] = true
		row.Verdict = staging.Duplicate
		row.MatchID = hit.ID
		row.ReceiptMatchID = hit.ID
		row.ReceiptMatchDesc = hit.Desc
		changed = true
	}
	if changed {
		var c staging.Counts
		for _, r := range batch.Rows {
			c.Total++
			switch r.Verdict {
			case staging.Duplicate:
				c.Duplicate++
				if r.Deleted {
					c.Deleted++
				}
			case staging.RepeatedInFile:
				c.RepeatedInFile++
			case staging.Unusable:
				c.Unusable++
			default:
				c.New++
			}
		}
		batch.Counts = c
	}
}
