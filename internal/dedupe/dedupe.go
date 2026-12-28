// SPDX-License-Identifier: MIT

// Package dedupe finds likely-duplicate transactions — the same charge imported
// or entered twice, a common mess after a CSV import. It is a pure read over the
// transactions (no store, no syscall/js) and is unit-tested on native Go; the UI
// surfaces the groups it returns.
package dedupe

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Group is a set of transaction IDs that look like duplicates of one another —
// same account, same calendar date, same signed amount and currency, and the
// same normalized description.
type Group struct {
	Date        string // the shared calendar date (YYYY-MM-DD)
	Description string // the shared (original-cased) description
	Amount      int64  // the shared signed amount, minor units
	Currency    string
	// AccountID is the account every member sits on. Part of the identity, not
	// decoration: the same subscription charged to two different cards on the
	// same day is two real payments, and merging them deletes one (C688).
	AccountID string
	IDs       []string // the duplicate transactions' ids (2 or more), sorted
}

// Key is the full duplicate-detection key for a transaction: its account, its
// calendar date, its signed amount + currency, and its case-insensitively-
// trimmed description. Two transactions sharing a Key are an accidental double
// entry; two sharing only a Signature may be two real payments on two accounts.
//
// It is the single source of truth for BOTH the after-the-fact grouping
// (FindDuplicates) and the importer's skip-if-already-present check, so the two
// can no longer disagree about the same rows (C688).
//
// It is not the whole key. Use Key for that — the account is part of a
// transaction's identity, and this function is exported only because callers
// that have already scoped themselves to one account (the importer's per-account
// seen-set) still want the cheaper half.
//
// Its doc used to claim it was "the single source of truth used both by
// FindDuplicates and by the CSV importer". That was false in the way that
// matters: the importer prefixed the account id and FindDuplicates did not, so
// the review screen grouped rows the importer would never have called duplicates
// (C688).
func Key(t domain.Transaction) string {
	return t.AccountID + "|" + Signature(t)
}

// Signature is the within-account half of Key.
func Signature(t domain.Transaction) string {
	day := t.Date.Format("2006-01-02")
	return day + "|" + strconv.FormatInt(t.Amount.Amount, 10) + "|" + strings.ToUpper(t.Amount.Currency) + "|" + payeeOf(t)
}

// payeeOf returns whom a transaction was with, without regard to case and extra spaces. The
// description stands in for a payee that is missing.
func payeeOf(t domain.Transaction) string {
	merchant := t.Payee
	if strings.TrimSpace(merchant) == "" {
		merchant = t.Desc
	}
	return strings.ToLower(strings.Join(strings.Fields(merchant), " "))
}

// AmbiguityKey groups rows with equal date, signed amount, currency, and account
// while deliberately ignoring merchant and status, for review-only warnings.
func AmbiguityKey(t domain.Transaction) string {
	return t.AccountID + "|" + t.Date.Format("2006-01-02") + "|" + strconv.FormatInt(t.Amount.Amount, 10) + "|" + strings.ToUpper(t.Amount.Currency)
}

// ConsumeExisting reports whether one occurrence of key can be matched to an
// existing row, consuming exactly one such occurrence when it can. Callers use
// this while walking incoming rows in file order: the first N incoming rows
// match the N existing rows, and every later occurrence is new.
func ConsumeExisting(remaining map[string]int, key string) bool {
	if remaining[key] <= 0 {
		return false
	}
	remaining[key]--
	return true
}

// FindDuplicates groups transactions that share the same ACCOUNT, calendar date,
// signed amount + currency, and case-insensitively-trimmed description — the
// signature of an accidental double entry. Transfers are excluded (their paired
// legs are not duplicates). Only groups of two or more are returned, ordered by
// date then description for a stable display; the ids within each group are
// sorted.
//
// C688: the account used to be left out, while the importer's identical-looking
// check included it. A subscription billed to two cards on the same day — an
// OpenRouter or FAL charge split across a personal and a business card is exactly
// the shape — was therefore offered on the duplicates screen with a Merge button,
// and merging it deletes a real payment from the other account. Grouping is the
// input to a destructive action, so it has to be the stricter of the two rules,
// not the looser.
func FindDuplicates(txns []domain.Transaction) []Group {
	type bucket struct {
		date, desc, cur, acct string
		amount                int64
		ids                   []string
	}
	buckets := map[string]*bucket{}
	for _, t := range txns {
		if t.IsTransfer() {
			continue
		}
		day := t.Date.Format("2006-01-02")
		key := Key(t)
		b := buckets[key]
		if b == nil {
			b = &bucket{date: day, desc: strings.TrimSpace(t.Desc), cur: t.Amount.Currency,
				acct: t.AccountID, amount: t.Amount.Amount}
			buckets[key] = b
		}
		b.ids = append(b.ids, t.ID)
	}

	var out []Group
	for _, b := range buckets {
		if len(b.ids) < 2 {
			continue
		}
		ids := append([]string(nil), b.ids...)
		sort.Strings(ids)
		out = append(out, Group{Date: b.date, Description: b.desc, Amount: b.amount, Currency: b.cur, AccountID: b.acct, IDs: ids})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date > out[j].Date // newest first
		}
		return out[i].Description < out[j].Description
	})
	return out
}

// ReorderSurvivor selects survivorID (falling back to ids[0] when absent) and
// returns it alongside the remaining IDs in original order (#56).
func ReorderSurvivor(ids []string, survivorID string) (string, []string) {
	if len(ids) == 0 {
		return "", nil
	}
	chosen := ids[0]
	for _, id := range ids {
		if id == survivorID {
			chosen = id
			break
		}
	}
	others := make([]string, 0, len(ids)-1)
	for _, id := range ids {
		if id != chosen {
			others = append(others, id)
		}
	}
	return chosen, others
}

// ConflictingFields lists field names where both survivor and at least one
// removed duplicate have differing non-empty values (so merging asks which one is
// right) (#56).
func ConflictingFields(survivor domain.Transaction, others []domain.Transaction) []string {
	var out []string
	check := func(name, keep string, get func(domain.Transaction) string) {
		if strings.TrimSpace(keep) == "" {
			return
		}
		for _, o := range others {
			v := strings.TrimSpace(get(o))
			if v != "" && v != strings.TrimSpace(keep) {
				out = append(out, name)
				return
			}
		}
	}
	check("category", survivor.CategoryID, func(t domain.Transaction) string { return t.CategoryID })
	check("payee", survivor.Payee, func(t domain.Transaction) string { return t.Payee })
	check("description", survivor.Desc, func(t domain.Transaction) string { return t.Desc })
	check("note", survivor.Note, func(t domain.Transaction) string { return t.Note })
	check("bill link", survivor.BillAccountID, func(t domain.Transaction) string { return t.BillAccountID })
	check("subscription", survivor.SubscriptionName, func(t domain.Transaction) string { return t.SubscriptionName })
	return out
}

// Count returns how many transactions across all groups are duplicates beyond the
// first in each group — i.e. how many entries you could remove. It's the headline
// "N possible duplicates" figure.
func Count(groups []Group) int {
	n := 0
	for _, g := range groups {
		n += len(g.IDs) - 1
	}
	return n
}

// CountIncomingDuplicates returns how many rows in incoming would be skipped as
// duplicates if imported into an account that already contains existing. For a
// key with N existing rows, only the first N matching incoming rows are skipped;
// subsequent same-file occurrences are imported as distinct rows.
//
// accountID is the fallback account used for incoming rows whose AccountID is
// blank; it should match the fallbackAccountID passed to ImportTransactionsCSV.
func CountIncomingDuplicates(incoming []domain.Transaction, existing []domain.Transaction, accountID string) int {
	remaining := make(map[string]int, len(existing))
	for _, t := range existing {
		remaining[Key(t)]++
	}
	dupes := 0
	for _, t := range incoming {
		acct := t.AccountID
		if acct == "" {
			acct = accountID
		}
		sig := acct + "|" + Signature(t)
		if ConsumeExisting(remaining, sig) {
			dupes++
		}
	}
	return dupes
}

// ReadKey takes a Key apart again. The text has no capitals and no extra spaces. ok is false for
// anything that is no Key.
func ReadKey(key string) (accountID string, day time.Time, amount int64, text string, ok bool) {
	parts := strings.SplitN(key, "|", 5)
	if len(parts) < 5 {
		return "", time.Time{}, 0, "", false
	}
	day, dayErr := time.Parse(time.DateOnly, parts[1])
	amount, amountErr := strconv.ParseInt(parts[2], 10, 64)
	return parts[0], day, amount, parts[4], dayErr == nil && amountErr == nil
}
