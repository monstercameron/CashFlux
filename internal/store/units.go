// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
)

// Until version 3 of a saved household, the app did not know most currencies and kept their amounts with
// two decimals, those without any and those with three as well (currency.OnceTwoDecimals). A household
// from then goes on in the same way, because nothing else keeps its saved amounts right:
// Settings.TwoDecimals names those currencies. Records that come in from elsewhere are read by the units
// they were written with. When the household counts the same currency in others, they are refused.

// ErrOtherDecimals means that two sides count the amounts of the same currency with different decimals,
// so that a record of one would be worth something else in the other.
var ErrOtherDecimals = errors.New("the amounts of a currency are saved with a different number of decimals, so the two cannot be put together")

func otherDecimals(codes []string) error {
	return fmt.Errorf("%w: %s", ErrOtherDecimals, strings.Join(codes, ", "))
}

// noAmounts are the names under which currencies stand that say nothing of an amount: a rate is worth the
// same however the amounts are counted.
var noAmounts = map[string]bool{"fxRates": true, "pastRates": true, "fxUpdatedAt": true, "twoDecimals": true}

// OnceTwoIn returns the currencies in saved records that the app once kept with two decimals. It finds a
// code that stands by itself as a value or as a name, also in a JSON text inside a text. It rather takes
// one too many: a currency that is kept with two decimals for no reason is still counted right.
func OnceTwoIn(saved ...json.RawMessage) currency.Units {
	var found currency.Units
	for _, raw := range saved {
		var value any
		if json.Unmarshal(raw, &value) == nil {
			found = appendCodes(found, value)
		}
	}
	return found.With()
}

// OnceTwoAmong is OnceTwoIn for what changed records become. Settings also bring the currencies that they
// say are kept with two decimals, whether or not an amount in them is among the changes.
func OnceTwoAmong(changes []RecordChange) currency.Units {
	var found currency.Units
	for _, c := range changes {
		found = append(found, OnceTwoIn(c.After)...)
		var next Settings
		if c.Table == "settings" && json.Unmarshal(c.After, &next) == nil {
			found = append(found, next.TwoDecimals...)
		}
	}
	return found.With()
}

func appendCodes(found currency.Units, value any) currency.Units {
	switch value := value.(type) {
	case []any:
		for _, each := range value {
			found = appendCodes(found, each)
		}
	case map[string]any:
		// The history keeps a changed field as its name and its two values.
		if field, _ := value["k"].(string); noAmounts[field] {
			return found
		}
		for name, each := range value {
			if !noAmounts[name] {
				found = appendCodes(appendCodes(found, name), each)
			}
		}
	case string:
		text := strings.TrimSpace(value)
		if len(text) == 3 {
			return append(found, text)
		}
		var inside any
		if text != "" && strings.ContainsRune("{[\"", rune(text[0])) && json.Unmarshal([]byte(text), &inside) == nil {
			found = appendCodes(found, inside)
		}
	}
	return found
}

// WrittenBefore reports whether an exported household is from a version before the present one.
func WrittenBefore(data []byte) bool { return versionOf(data) < SchemaVersion }

// JournalUnits returns the units of the records that follow an exported household in its journal. They
// are from the same version as it (saved.Base.Wrapped).
func JournalUnits(data []byte, units currency.Units) currency.Units {
	if versionOf(data) < unitsVersion {
		return currency.OnceTwoDecimals()
	}
	return units
}

// JoinUnits returns the units of a household that is put together from two. A currency that one of them
// keeps with two decimals and the other uses with its own is ErrOtherDecimals.
func JoinUnits(a, b Dataset) (currency.Units, error) {
	for _, side := range []struct {
		ds    Dataset
		other currency.Units
	}{{a, b.Settings.TwoDecimals}, {b, a.Settings.TwoDecimals}} {
		if len(side.other.Differ(side.ds.Settings.TwoDecimals)) == 0 {
			continue
		}
		raw, err := json.Marshal(side.ds)
		if err != nil {
			return nil, fmt.Errorf("store: compare the decimals: %w", err)
		}
		if codes := clash(OnceTwoIn(raw), side.ds.Settings.TwoDecimals, side.other); len(codes) > 0 {
			return nil, otherDecimals(codes)
		}
	}
	return a.Settings.TwoDecimals.With(b.Settings.TwoDecimals...), nil
}

// clash returns the used currencies that a household counts with their own decimals and other with two.
func clash(used, own, other currency.Units) []string {
	var out []string
	for _, code := range used {
		if slices.Contains(other, code) && !slices.Contains(own, code) {
			out = append(out, code)
		}
	}
	return out
}

// ReplayFrom is ReplayChanges for the records of another device or an earlier version. units are those
// they were written with. A currency that this household does not use yet is taken over with them. One that
// it counts otherwise is ErrOtherDecimals, and nothing is written.
func (s *SQLiteStore) ReplayFrom(changes []RecordChange, units currency.Units) error {
	_, err := s.commitChanges(context.Background(), changes, replayOptions{foreign: true, units: units})
	return err
}

// ReplayFromAt is ReplayFrom gated on the store's change cursor still equalling base inside the same
// write transaction. It fails with ErrStaleCommit without writing if any commit intervened, and
// otherwise returns the exact in-transaction change cursor after the replay.
func (s *SQLiteStore) ReplayFromAt(changes []RecordChange, units currency.Units, base uint64) (uint64, error) {
	return s.commitChanges(context.Background(), changes, replayOptions{atCursor: true, base: base, foreign: true, units: units})
}

// meet returns the currencies that the household begins to keep with two decimals because changes, which
// were written with units, bring their first amounts.
func meet(ctx context.Context, tx *sql.Tx, changes []RecordChange, units currency.Units) (currency.Units, error) {
	settings, err := savedSettings(tx)
	if err != nil {
		return nil, err
	}
	own := settings.TwoDecimals
	theirs := OnceTwoAmong(changes)
	if codes := clash(theirs, units, own); len(codes) > 0 {
		return nil, otherDecimals(codes)
	}
	first := clash(theirs, own, units)
	if len(first) == 0 {
		return nil, nil
	}
	here, err := savedRecords(ctx, tx)
	if err != nil {
		return nil, err
	}
	if codes := clash(OnceTwoIn(here...), own, first); len(codes) > 0 {
		return nil, otherDecimals(codes)
	}
	return first, nil
}

func savedRecords(ctx context.Context, tx *sql.Tx) ([]json.RawMessage, error) {
	var out []json.RawMessage
	for _, table := range recordTables() {
		if table.name == "debt_payment_link_txns" {
			continue // it holds two ids
		}
		if err := func() error {
			rows, err := tx.QueryContext(ctx, "SELECT "+table.value+" FROM "+table.name)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var text string
				if err := rows.Scan(&text); err != nil {
					return err
				}
				out = append(out, json.RawMessage(text))
			}
			return rows.Err()
		}(); err != nil {
			return nil, fmt.Errorf("store: read %s: %w", table.name, err)
		}
	}
	return out, nil
}

// savedSettings reads the settings as they are in the store, with the credentials of this device.
func savedSettings(db rowQuerier) (Settings, error) {
	var raw string
	var saved Settings
	err := db.QueryRow("SELECT data FROM settings WHERE id = 'app'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Settings{}, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &saved)
	}
	if err != nil {
		return Settings{}, fmt.Errorf("store: read the settings: %w", err)
	}
	return saved, nil
}

// keepTwo notes in the settings that the household counts more currencies with two decimals.
func keepTwo(tx *sql.Tx, more currency.Units) error {
	if len(more) == 0 {
		return nil
	}
	saved, err := savedSettings(tx)
	if err != nil {
		return err
	}
	saved.TwoDecimals = saved.TwoDecimals.With(more...)
	raw, err := json.Marshal(saved)
	if err == nil {
		_, err = tx.Exec("INSERT INTO settings(id,data) VALUES('app',?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", string(raw))
	}
	if err != nil {
		return fmt.Errorf("store: note the decimals of a currency: %w", err)
	}
	return nil
}

// FollowUnits calls follow with the units of the household now, and again each time that they may have
// changed. The running app shows amounts by those of the household it has open (currency.Show). Nothing
// that only reads a second household, for a file or a comparison, follows its units.
func (s *SQLiteStore) FollowUnits(follow func(currency.Units)) {
	s.unitsFollower.Store(&follow)
	s.tellUnits()
}

func (s *SQLiteStore) tellUnits() {
	follow := s.unitsFollower.Load()
	if follow == nil {
		return
	}
	// Settings that cannot be read are reported by whoever needs them. Until then the units stay.
	if saved, err := savedSettings(s.db); err == nil {
		(*follow)(saved.TwoDecimals)
	}
}
