// SPDX-License-Identifier: MIT

package appstate

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/staging"
	"github.com/monstercameron/CashFlux/internal/store"
)

// importTrails returns what earlier imports remember about the lines of their files (#617). One that
// cannot be read is left out and logged: its lines are then compared with the ledger only. What was
// merged since is followed to the transaction that stands for it in the ledger.
func (a *App) importTrails(ledger []domain.Transaction) ([]staging.Trail, error) {
	texts, err := a.store.KVWithPrefix(staging.TrailPrefix)
	if err != nil {
		return nil, fmt.Errorf("read import trails: %w", err)
	}
	gone, err := a.store.KVWithPrefix(importtrail.Name(""))
	if err != nil {
		return nil, fmt.Errorf("read what became of imported transactions: %w", err)
	}
	there := make(map[string]bool, len(ledger))
	for _, t := range ledger {
		there[t.ID] = true
	}
	exists := func(id string) bool { return there[id] }
	kept := func(id string) (importtrail.Gone, bool, error) {
		text := gone[importtrail.Name(id)]
		if text == "" {
			return importtrail.Gone{}, false, nil
		}
		g, err := importtrail.Read(text)
		return g, err == nil, err
	}
	trails := make([]staging.Trail, 0, len(texts))
	for _, name := range slices.Sorted(maps.Keys(texts)) {
		trail, err := staging.ReadTrail(texts[name])
		if err != nil {
			a.log.Error("an import trail could not be read", "name", name, "err", err)
			continue
		}
		for i := range trail {
			if trail[i].Now, _, _, err = importtrail.Follow(trail[i].ID, exists, kept); err != nil {
				a.log.Error("what became of an imported transaction could not be read", "id", trail[i].ID, "err", err)
			}
		}
		trails = append(trails, trail)
	}
	return trails, nil
}

// importTrailChange stores what a batch remembers, together with the batch. booked holds the final
// transactions after same-command workflows (and reciprocal transfer legs), so their prints reflect
// what was actually saved (#621, #617). linkedTrails holds pre-link snapshots for existing payments
// joined as transfer counterparts so take-back restores them byte for byte.
// An import without an id has no history and leaves nothing.
func importTrailChange(batch StagedImport, documentID string, booked []domain.Transaction, linkedTrails []staging.TrailEntry) ([]store.RecordChange, error) {
	trail := batch.Trail()
	if documentID == "" || (len(trail) == 0 && len(booked) == 0 && len(linkedTrails) == 0) {
		return nil, nil
	}
	if len(booked) > 0 {
		prints := make(map[string]string, len(booked))
		for _, t := range booked {
			prints[t.ID] = importtrail.Print(t)
		}
		seen := make(map[string]bool, len(trail))
		for i := range trail {
			seen[trail[i].ID] = true
			if p := prints[trail[i].ID]; p != "" {
				trail[i].Print = p
			}
		}
		// Record prints for reciprocal transfer legs booked alongside the staged rows (#617, #621).
		for _, t := range booked {
			if !seen[t.ID] && t.SourceDocID == documentID {
				trail = append(trail, staging.TrailEntry{ID: t.ID, Print: prints[t.ID]})
			}
		}
	}
	trail = append(trail, linkedTrails...)
	if len(trail) == 0 {
		return nil, nil
	}
	text, err := trail.Text()
	if err != nil {
		return nil, err
	}
	change, err := importChange("appkv", staging.TrailPrefix+documentID, nil, text)
	return []store.RecordChange{change}, err
}

// lineKey is the dedupe.Key of a row as the file has it: with the account and the currency it was
// read for, and the amount with the sign of the file. A line that the person had to correct before it
// could be read at all is known by what they made of it.
func lineKey(row extract.Row, account func(string) (domain.Account, bool), units currency.Units) string {
	for _, line := range []extract.Line{row.File, row.Line()} {
		ac, found := account(line.AccountID)
		if !found {
			continue
		}
		on, err := dateutil.ParseDate(strings.TrimSpace(line.Date))
		if err != nil {
			continue
		}
		minor, err := staging.ParseAmount(line.Amount, units.Decimals(ac.Currency))
		if err != nil {
			continue
		}
		return dedupe.Key(domain.Transaction{AccountID: ac.ID, Date: on, Desc: strings.TrimSpace(line.Description), Amount: money.New(minor, ac.Currency)})
	}
	return ""
}

// importContextOf is what a review depends on. Any change of it makes the review stale.
func (a *App) importContextOf(accounts []domain.Account, rows []domain.Transaction) ([32]byte, error) {
	trails, err := a.store.KVWithPrefix(staging.TrailPrefix)
	if err != nil {
		return [32]byte{}, fmt.Errorf("read import trails: %w", err)
	}
	data, err := json.Marshal(struct {
		Accounts     []domain.Account
		Transactions []domain.Transaction
		Trails       map[string]string
	}{accounts, rows, trails})
	if err != nil {
		return [32]byte{}, fmt.Errorf("encode import context: %w", err)
	}
	return sha256.Sum256(data), nil
}

// duplicateReason says why a line is not imported.
func duplicateReason(row staging.Row) string {
	if row.ReceiptMatchID != "" {
		return "matches scanned receipt already in the ledger"
	}
	if row.Deleted {
		return "imported before and deleted since"
	}
	return "already in the ledger"
}
