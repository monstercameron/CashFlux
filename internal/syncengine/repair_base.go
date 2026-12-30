// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

var mainMoneyKeys = sync.OnceValue(func() map[string]bool {
	keys := map[string]bool{
		prefs.StorageKey:       true,
		notify.RuleConfigKey(): true,
	}
	for _, place := range mainmoney.Places() {
		keys[place.Key] = true
	}
	return keys
})

var prefMoneyFields = []string{
	"monthlyIncomeMinor",
	"budgetPaycheckMinMinor",
	"sweepBufferMinor",
}

var alertMoneyRules = []string{
	notify.RuleLarge,
	notify.RuleLowBalance,
	notify.RulePaycheck,
	notify.RuleUnusual,
}

func normCurrencyCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func baseCurrencyChanged(changes []store.RecordChange) bool {
	for _, c := range store.CoalesceChanges(changes) {
		if c.Table != "settings" || c.ID != "app" || len(c.Before) == 0 || len(c.After) == 0 {
			continue
		}
		var before, after store.Settings
		if json.Unmarshal(c.Before, &before) != nil || json.Unmarshal(c.After, &after) != nil {
			continue
		}
		b, a := normCurrencyCode(before.BaseCurrency), normCurrencyCode(after.BaseCurrency)
		if b != "" && a != "" && b != a {
			return true
		}
	}
	return false
}

func touchesMainMoney(changes []store.RecordChange) bool {
	keys := mainMoneyKeys()
	for _, c := range changes {
		switch c.Table {
		case "settings":
			if c.ID == "app" {
				return true
			}
		case "plans", "goals", "sweeps":
			return true
		case valueTable, settingValueTable:
			if keys[c.ID] {
				return true
			}
		}
	}
	return false
}

// baseCurrencyConflict reports whether one side switched the household's base currency while the
// other touched a place or record that stores amounts in the main currency without naming it.
func baseCurrencyConflict(localPending, remoteChanges []store.RecordChange) bool {
	return (baseCurrencyChanged(remoteChanges) && touchesMainMoney(localPending)) ||
		(baseCurrencyChanged(localPending) && touchesMainMoney(remoteChanges))
}

// repairBaseCurrency converts main-currency values and records kept from the non-winning side when
// two datasets with different base currencies are combined. Entities carrying their own Currency
// field (accounts, transactions, budgets, recurring, goal targets/balances) stay untouched.
func repairBaseCurrency(mergedDS *store.Dataset, localDS, serverDS store.Dataset) ([]store.RecordChange, error) {
	toBase := normCurrencyCode(mergedDS.Settings.BaseCurrency)
	localBase := normCurrencyCode(localDS.Settings.BaseCurrency)
	serverBase := normCurrencyCode(serverDS.Settings.BaseCurrency)
	if toBase == "" || localBase == "" || serverBase == "" || localBase == serverBase {
		return nil, nil
	}
	var winning, losing store.Dataset
	switch toBase {
	case serverBase:
		winning, losing = serverDS, localDS
	case localBase:
		winning, losing = localDS, serverDS
	default:
		return nil, nil
	}
	fromBase := normCurrencyCode(losing.Settings.BaseCurrency)
	change := baseCurrencyConverter(toBase, fromBase, winning, losing, mergedDS.Settings.TwoDecimals)

	// Convert preferences and alert thresholds stored in SettingsKV (and legacy KV if present).
	for _, maps := range []struct{ merged, win, lose map[string]string }{
		{mergedDS.SettingsKV, winning.SettingsKV, losing.SettingsKV},
		{mergedDS.KV, winning.KV, losing.KV},
	} {
		if fromLosingValue(maps.merged, maps.win, maps.lose, prefs.StorageKey) {
			after, err := convertPrefMoney(maps.merged[prefs.StorageKey], fromBase, change)
			if err != nil {
				return nil, err
			}
			maps.merged[prefs.StorageKey] = after
		}
		if fromLosingValue(maps.merged, maps.win, maps.lose, notify.RuleConfigKey()) {
			after, err := convertRuleConfigMoney(maps.merged[notify.RuleConfigKey()], fromBase, toBase, change)
			if err != nil {
				return nil, err
			}
			maps.merged[notify.RuleConfigKey()] = after
		}
	}

	// Convert all registered mainmoney.Places().
	for _, place := range mainmoney.Places() {
		mergedMap, winMap, loseMap := mergedDS.KV, winning.KV, losing.KV
		if place.Preserved {
			mergedMap, winMap, loseMap = mergedDS.SettingsKV, winning.SettingsKV, losing.SettingsKV
		}
		if !fromLosingValue(mergedMap, winMap, loseMap, place.Key) {
			continue
		}
		after, err := place.Convert(mergedMap[place.Key], fromBase, toBase, mergedDS.Settings.TwoDecimals, change)
		if err != nil {
			return nil, err
		}
		mergedMap[place.Key] = after
	}

	if mergedDS.Settings.FlexBudget != 0 &&
		mergedDS.Settings.FlexBudget == losing.Settings.FlexBudget &&
		losing.Settings.FlexBudget != winning.Settings.FlexBudget {
		after, err := change(money.New(mergedDS.Settings.FlexBudget, fromBase))
		if err != nil {
			return nil, err
		}
		mergedDS.Settings.FlexBudget = after.Amount
	}

	var repairs []store.RecordChange
	winPlans := make(map[string]domain.Plan, len(winning.Plans))
	for _, p := range winning.Plans {
		winPlans[p.ID] = p
	}
	losePlans := make(map[string]domain.Plan, len(losing.Plans))
	for _, p := range losing.Plans {
		losePlans[p.ID] = p
	}
	for i, p := range mergedDS.Plans {
		wp, okW := winPlans[p.ID]
		lp, okL := losePlans[p.ID]
		if !fromLosingRecord(p, wp, lp, okW, okL) {
			continue
		}
		after, found, err := mainmoney.Plan(p, fromBase, change)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			continue
		}
		beforeRaw, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		afterRaw, err := json.Marshal(after)
		if err != nil {
			return nil, err
		}
		mergedDS.Plans[i] = after
		repairs = append(repairs, store.RecordChange{Table: "plans", ID: p.ID, Before: beforeRaw, After: afterRaw})
	}

	winGoals := make(map[string]domain.Goal, len(winning.Goals))
	for _, g := range winning.Goals {
		winGoals[g.ID] = g
	}
	loseGoals := make(map[string]domain.Goal, len(losing.Goals))
	for _, g := range losing.Goals {
		loseGoals[g.ID] = g
	}
	for i, g := range mergedDS.Goals {
		wg, okW := winGoals[g.ID]
		lg, okL := loseGoals[g.ID]
		if !fromLosingRecord(g, wg, lg, okW, okL) {
			continue
		}
		after, found, err := mainmoney.Goal(g, fromBase, change)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			continue
		}
		beforeRaw, err := json.Marshal(g)
		if err != nil {
			return nil, err
		}
		afterRaw, err := json.Marshal(after)
		if err != nil {
			return nil, err
		}
		mergedDS.Goals[i] = after
		repairs = append(repairs, store.RecordChange{Table: "goals", ID: g.ID, Before: beforeRaw, After: afterRaw})
	}
	return repairs, nil
}

func baseCurrencyConverter(toBase, fromBase string, winning, losing store.Dataset, twoDecimals currency.Units) func(money.Money) (money.Money, error) {
	winRates := winning.Settings.RatesIn(toBase)
	winRates.TwoDecimals = twoDecimals
	loseRates := losing.Settings.RatesIn(fromBase)
	loseRates.TwoDecimals = twoDecimals

	return func(m money.Money) (money.Money, error) {
		src := normCurrencyCode(m.Currency)
		if src == "" {
			src = fromBase
			m.Currency = src
		}
		if src == toBase {
			return m, nil
		}
		var (
			after money.Money
			err   error
		)
		switch {
		case winRates.Has(src):
			after, err = winRates.Convert(m, toBase)
		case loseRates.Has(toBase) && loseRates.Has(src):
			after, err = loseRates.Convert(m, toBase)
		default:
			return money.Money{}, fmt.Errorf("%w: convert %s to %s: %w", ErrCombineUnavailable, src, toBase, currency.ErrUnknownRate)
		}
		if err != nil {
			return money.Money{}, err
		}
		// Keep non-zero amounts non-zero so a small threshold never becomes "unset".
		if m.IsNegative() {
			after.Amount = min(after.Amount, -1)
		} else if m.IsPositive() {
			after.Amount = max(after.Amount, 1)
		}
		return after, nil
	}
}

// baseCurrencyConversionBlocked reports whether combining localDS and serverDS would need to convert
// losing-side main-currency values without an exchange rate between the two base currencies.
func baseCurrencyConversionBlocked(localDS, serverDS store.Dataset, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference) bool {
	if len(localPending) == 0 {
		return false
	}
	localBase := normCurrencyCode(localDS.Settings.BaseCurrency)
	serverBase := normCurrencyCode(serverDS.Settings.BaseCurrency)
	if localBase == "" || serverBase == "" || localBase == serverBase {
		return false
	}
	localTouchedSettings := slices.ContainsFunc(localPending, func(c store.RecordChange) bool {
		return c.Table == "settings" && c.ID == "app"
	})
	settingsCollides := slices.Contains(colliding, RecordKey{Table: "settings", ID: "app"})
	localWins := localTouchedSettings && (prefer == PreferLocal || !settingsCollides)
	winning, losing := serverDS, localDS
	if localWins {
		winning, losing = localDS, serverDS
	}
	toBase := normCurrencyCode(winning.Settings.BaseCurrency)
	fromBase := normCurrencyCode(losing.Settings.BaseCurrency)
	units, err := store.JoinUnits(serverDS, localDS)
	if err != nil {
		return true
	}
	change := baseCurrencyConverter(toBase, fromBase, winning, losing, units)
	collidingSet := make(map[RecordKey]struct{}, len(colliding))
	for _, k := range colliding {
		collidingSet[k] = struct{}{}
	}
	skipped := func(table, id string) bool {
		if localWins || prefer != PreferServer {
			return false
		}
		_, hit := collidingSet[RecordKey{Table: table, ID: id}]
		return hit
	}
	missing := func(err error) bool {
		return errors.Is(err, currency.ErrUnknownRate)
	}
	checkKV := func(table string, win, lose map[string]string) bool {
		if raw, ok := lose[prefs.StorageKey]; ok && !skipped(table, prefs.StorageKey) && raw != win[prefs.StorageKey] {
			if _, err := convertPrefMoney(raw, fromBase, change); missing(err) {
				return true
			}
		}
		if raw, ok := lose[notify.RuleConfigKey()]; ok && !skipped(table, notify.RuleConfigKey()) && raw != win[notify.RuleConfigKey()] {
			if _, err := convertRuleConfigMoney(raw, fromBase, toBase, change); missing(err) {
				return true
			}
		}
		return false
	}
	if checkKV(settingValueTable, winning.SettingsKV, losing.SettingsKV) || checkKV(valueTable, winning.KV, losing.KV) {
		return true
	}
	for _, place := range mainmoney.Places() {
		table, winMap, loseMap := valueTable, winning.KV, losing.KV
		if place.Preserved {
			table, winMap, loseMap = settingValueTable, winning.SettingsKV, losing.SettingsKV
		}
		raw, ok := loseMap[place.Key]
		if !ok || skipped(table, place.Key) || raw == winMap[place.Key] {
			continue
		}
		if _, err := place.Convert(raw, fromBase, toBase, units, change); missing(err) {
			return true
		}
	}
	if !localWins && losing.Settings.FlexBudget != 0 && losing.Settings.FlexBudget != winning.Settings.FlexBudget && !skipped("settings", "app") {
		if _, err := change(money.New(losing.Settings.FlexBudget, fromBase)); missing(err) {
			return true
		}
	}
	winPlans := make(map[string]domain.Plan, len(winning.Plans))
	for _, p := range winning.Plans {
		winPlans[p.ID] = p
	}
	for _, p := range losing.Plans {
		if skipped("plans", p.ID) {
			continue
		}
		if wp, ok := winPlans[p.ID]; ok && !fromLosingRecord(p, wp, p, true, true) {
			continue
		}
		if _, _, err := mainmoney.Plan(p, fromBase, change); missing(err) {
			return true
		}
	}
	winGoals := make(map[string]domain.Goal, len(winning.Goals))
	for _, g := range winning.Goals {
		winGoals[g.ID] = g
	}
	for _, g := range losing.Goals {
		if skipped("goals", g.ID) {
			continue
		}
		if wg, ok := winGoals[g.ID]; ok && !fromLosingRecord(g, wg, g, true, true) {
			continue
		}
		if _, _, err := mainmoney.Goal(g, fromBase, change); missing(err) {
			return true
		}
	}
	return false
}

func fromLosingValue(merged, win, lose map[string]string, key string) bool {
	mv, okM := merged[key]
	if !okM {
		return false
	}
	lv, okL := lose[key]
	if !okL || mv != lv {
		return false
	}
	wv, okW := win[key]
	return !okW || wv != lv
}

func fromLosingRecord[T any](merged, win, lose T, okW, okL bool) bool {
	if !okL {
		return false
	}
	mb, errM := json.Marshal(merged)
	lb, errL := json.Marshal(lose)
	if errM != nil || errL != nil || !bytes.Equal(mb, lb) {
		return false
	}
	if !okW {
		return true
	}
	wb, errW := json.Marshal(win)
	return errW == nil && !bytes.Equal(wb, lb)
}

func convertPrefMoney(raw, fromBase string, change func(money.Money) (money.Money, error)) (string, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return raw, nil
	}
	if _, err := dec.Token(); err != io.EOF || obj == nil {
		return raw, nil
	}
	changed := false
	for _, field := range prefMoneyFields {
		n, ok := obj[field].(json.Number)
		if !ok {
			continue
		}
		minor, err := n.Int64()
		if err != nil || minor <= 0 {
			continue
		}
		after, err := change(money.New(minor, fromBase))
		if err != nil {
			return "", err
		}
		obj[field] = json.Number(strconv.FormatInt(after.Amount, 10))
		changed = true
	}
	if !changed {
		return raw, nil
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(obj); err != nil {
		return "", err
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

func convertRuleConfigMoney(raw, fromBase, toBase string, change func(money.Money) (money.Money, error)) (string, error) {
	rc, err := notify.ParseRuleConfig(raw)
	if err != nil {
		return raw, nil
	}
	changed := false
	for _, ruleID := range alertMoneyRules {
		v := rc.Thresholds[ruleID]
		if v <= 0 {
			continue
		}
		src := fromBase
		if in := normCurrencyCode(rc.LimitIn[ruleID]); in != "" {
			if in == toBase {
				continue
			}
			src = in
		}
		after, err := change(money.New(v, src))
		if err != nil {
			return "", err
		}
		rc.Thresholds[ruleID] = after.Amount
		if rc.LimitIn == nil {
			rc.LimitIn = make(map[string]string)
		}
		rc.LimitIn[ruleID] = toBase
		changed = true
	}
	if !changed {
		return raw, nil
	}
	return notify.MarshalRuleConfig(rc), nil
}
