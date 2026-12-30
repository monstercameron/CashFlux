// SPDX-License-Identifier: MIT

package syncengine_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

func mustParseRate(t *testing.T, s string) money.Rate {
	t.Helper()
	r, err := money.ParseRate(s)
	if err != nil {
		t.Fatalf("ParseRate(%q): %v", s, err)
	}
	return r
}

func seedUSDSettingsHousehold(t *testing.T) store.Dataset {
	t.Helper()
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := store.Settings{
		BaseCurrency: "USD",
		FXRates: map[string]money.Rate{
			"EUR": mustParseRate(t, "1.25"),
			"JPY": mustParseRate(t, "0.0066"),
			"CHF": mustParseRate(t, "1.12"),
		},
		FXUpdatedAt: map[string]time.Time{
			"EUR": time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
			"JPY": time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
			"CHF": time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		},
	}
	if err := db.PutSettings(s); err != nil {
		t.Fatal(err)
	}
	ds, err := db.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func TestBaseCurrencyChangeWithConcurrentMainMoneyEdit(t *testing.T) {
	t.Run("USD_to_EUR", func(t *testing.T) {
		base := seedUSDSettingsHousehold(t)

		// Device A switches base currency USD -> EUR (1 EUR = 1.25 USD, so 1 USD = 0.80 EUR).
		dbA, err := store.NewMemory()
		if err != nil {
			t.Fatal(err)
		}
		defer dbA.Close()
		if err := dbA.Load(base); err != nil {
			t.Fatal(err)
		}
		curA, err := dbA.ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		sA, err := dbA.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		sA.BaseCurrency = "EUR"
		sA.FXRates = map[string]money.Rate{
			"USD": mustParseRate(t, "0.8"),
			"JPY": mustParseRate(t, "0.00528"),
			"CHF": mustParseRate(t, "0.896"),
		}
		if err := dbA.PutSettings(sA); err != nil {
			t.Fatal(err)
		}
		_, changesA, err := dbA.ChangesSince(curA)
		if err != nil {
			t.Fatal(err)
		}
		dsA, err := dbA.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		jsonA, err := store.Export(dsA)
		if err != nil {
			t.Fatal(err)
		}

		// Device B stays in USD and sets main-currency amounts offline.
		dbB, err := store.NewMemory()
		if err != nil {
			t.Fatal(err)
		}
		defer dbB.Close()
		if err := dbB.Load(base); err != nil {
			t.Fatal(err)
		}
		curB, err := dbB.ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		p := prefs.Default()
		p.MonthlyIncomeMinor = 400000 // $4,000.00 USD -> €3,200.00 EUR
		pRaw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := dbB.SetSettingKV(prefs.StorageKey, string(pRaw)); err != nil {
			t.Fatal(err)
		}
		rc := notify.DefaultRuleConfig()
		rc.Thresholds[notify.RuleLarge] = 50000 // $500.00 USD -> €400.00 EUR
		rc.LimitIn = map[string]string{notify.RuleLarge: "USD"}
		if err := dbB.SetSettingKV(notify.RuleConfigKey(), notify.MarshalRuleConfig(rc)); err != nil {
			t.Fatal(err)
		}
		if err := dbB.PutPlan(domain.Plan{
			ID:            "plan-laptop",
			Name:          "New Laptop",
			HorizonMonths: 12,
			StartBalance:  250000, // $2,500.00 USD -> €2,000.00 EUR
			From:          time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatal(err)
		}
		_, changesB, err := dbB.ChangesSince(curB)
		if err != nil {
			t.Fatal(err)
		}
		dsB, err := dbB.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		jsonB, err := store.Export(dsB)
		if err != nil {
			t.Fatal(err)
		}

		// Both directions of ReconcileBatches must report a conflict with settings/app.
		resRemoteSwitch := syncengine.ReconcileBatches(changesB, false, []syncengine.ChangeBatch{{
			Kind:    syncengine.BatchKindRecords,
			Changes: changesA,
		}})
		if !resRemoteSwitch.HasConflict {
			t.Fatalf("remote SetBase + local mainmoney edit: expected conflict, got none")
		}
		if !hasKey(resRemoteSwitch.CollidingKeys, syncengine.RecordKey{Table: "settings", ID: "app"}) {
			t.Fatalf("remote SetBase colliding keys = %v, want settings/app", resRemoteSwitch.CollidingKeys)
		}

		resLocalSwitch := syncengine.ReconcileBatches(changesA, false, []syncengine.ChangeBatch{{
			Kind:    syncengine.BatchKindRecords,
			Changes: changesB,
		}})
		if !resLocalSwitch.HasConflict {
			t.Fatalf("local SetBase + remote mainmoney edit: expected conflict, got none")
		}
		if !hasKey(resLocalSwitch.CollidingKeys, syncengine.RecordKey{Table: "settings", ID: "app"}) {
			t.Fatalf("local SetBase colliding keys = %v, want settings/app", resLocalSwitch.CollidingKeys)
		}

		// Combine when server switched USD->EUR and local edited mainmoney (both PreferLocal and PreferServer).
		for _, pref := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			mergedJSON, _, err := syncengine.MergeDatasets(jsonB, jsonA, changesB, resRemoteSwitch.CollidingKeys, pref)
			if err != nil {
				t.Fatalf("MergeDatasets(server=EUR, %s): %v", pref, err)
			}
			merged, err := store.Import(mergedJSON)
			if err != nil {
				t.Fatal(err)
			}
			if merged.Settings.BaseCurrency != "EUR" {
				t.Fatalf("pref=%s: BaseCurrency = %s, want EUR", pref, merged.Settings.BaseCurrency)
			}
			var gotPrefs prefs.Prefs
			if err := json.Unmarshal([]byte(merged.SettingsKV[prefs.StorageKey]), &gotPrefs); err != nil {
				t.Fatal(err)
			}
			gotRC := notify.UnmarshalRuleConfig(merged.SettingsKV[notify.RuleConfigKey()])
			if gotPrefs.MonthlyIncomeMinor != 320000 {
				t.Fatalf("pref=%s: MonthlyIncomeMinor = %d, want 320000", pref, gotPrefs.MonthlyIncomeMinor)
			}
			if gotRC.Thresholds[notify.RuleLarge] != 40000 || gotRC.LimitIn[notify.RuleLarge] != "EUR" {
				t.Fatalf("pref=%s: RuleLarge = %d LimitIn=%q, want 40000/EUR", pref, gotRC.Thresholds[notify.RuleLarge], gotRC.LimitIn[notify.RuleLarge])
			}
			if len(merged.Plans) != 1 || merged.Plans[0].StartBalance != 200000 {
				t.Fatalf("pref=%s: Plan = %+v, want StartBalance=200000", pref, merged.Plans)
			}
		}

		// Combine when local switched USD->EUR and server edited mainmoney.
		mergedLocalWinsJSON, _, err := syncengine.MergeDatasets(jsonA, jsonB, changesA, resLocalSwitch.CollidingKeys, syncengine.PreferLocal)
		if err != nil {
			t.Fatalf("MergeDatasets(local=EUR, PreferLocal): %v", err)
		}
		mergedLocalWins, err := store.Import(mergedLocalWinsJSON)
		if err != nil {
			t.Fatal(err)
		}
		var gotPrefs prefs.Prefs
		if err := json.Unmarshal([]byte(mergedLocalWins.SettingsKV[prefs.StorageKey]), &gotPrefs); err != nil {
			t.Fatal(err)
		}
		gotRC := notify.UnmarshalRuleConfig(mergedLocalWins.SettingsKV[notify.RuleConfigKey()])
		if gotPrefs.MonthlyIncomeMinor != 320000 || gotRC.Thresholds[notify.RuleLarge] != 40000 || gotRC.LimitIn[notify.RuleLarge] != "EUR" || mergedLocalWins.Plans[0].StartBalance != 200000 {
			t.Fatalf("local=EUR PreferLocal: income=%d rule=%d/%q plan=%d, want 320000 40000/EUR 200000",
				gotPrefs.MonthlyIncomeMinor, gotRC.Thresholds[notify.RuleLarge], gotRC.LimitIn[notify.RuleLarge], mergedLocalWins.Plans[0].StartBalance)
		}

		mergedServerWinsJSON, _, err := syncengine.MergeDatasets(jsonA, jsonB, changesA, resLocalSwitch.CollidingKeys, syncengine.PreferServer)
		if err != nil {
			t.Fatalf("MergeDatasets(local=EUR, PreferServer): %v", err)
		}
		mergedServerWins, err := store.Import(mergedServerWinsJSON)
		if err != nil {
			t.Fatal(err)
		}
		if mergedServerWins.Settings.BaseCurrency != "USD" {
			t.Fatalf("local=EUR PreferServer: BaseCurrency = %s, want USD", mergedServerWins.Settings.BaseCurrency)
		}
		var srvPrefs prefs.Prefs
		if err := json.Unmarshal([]byte(mergedServerWins.SettingsKV[prefs.StorageKey]), &srvPrefs); err != nil {
			t.Fatal(err)
		}
		srvRC := notify.UnmarshalRuleConfig(mergedServerWins.SettingsKV[notify.RuleConfigKey()])
		if srvPrefs.MonthlyIncomeMinor != 400000 || srvRC.Thresholds[notify.RuleLarge] != 50000 || srvRC.LimitIn[notify.RuleLarge] != "USD" || mergedServerWins.Plans[0].StartBalance != 250000 {
			t.Fatalf("local=EUR PreferServer: income=%d rule=%d/%q plan=%d, want 400000 50000/USD 250000",
				srvPrefs.MonthlyIncomeMinor, srvRC.Thresholds[notify.RuleLarge], srvRC.LimitIn[notify.RuleLarge], mergedServerWins.Plans[0].StartBalance)
		}
	})

	t.Run("USD_to_JPY_no_legacy_doubt", func(t *testing.T) {
		base := seedUSDSettingsHousehold(t)

		dbA, _ := store.NewMemory()
		defer dbA.Close()
		_ = dbA.Load(base)
		curA, _ := dbA.ChangeCursor()
		sA, _ := dbA.GetSettings()
		sA.BaseCurrency = "JPY"
		sA.FXRates = map[string]money.Rate{
			"USD": mustParseRate(t, "151.5152"),
			"EUR": mustParseRate(t, "189.3939"),
			"CHF": mustParseRate(t, "169.697"),
		}
		_ = dbA.PutSettings(sA)
		_, changesA, _ := dbA.ChangesSince(curA)
		dsA, _ := dbA.Snapshot()
		jsonA, _ := store.Export(dsA)

		dbB, _ := store.NewMemory()
		defer dbB.Close()
		_ = dbB.Load(base)
		curB, _ := dbB.ChangeCursor()
		rc := notify.DefaultRuleConfig()
		rc.Thresholds[notify.RuleLarge] = 50000 // $500.00 USD -> ¥75,758 JPY
		rc.LimitIn = map[string]string{notify.RuleLarge: "USD"}
		_ = dbB.SetSettingKV(notify.RuleConfigKey(), notify.MarshalRuleConfig(rc))
		_, changesB, _ := dbB.ChangesSince(curB)
		dsB, _ := dbB.Snapshot()
		jsonB, _ := store.Export(dsB)

		res := syncengine.ReconcileBatches(changesB, false, []syncengine.ChangeBatch{{
			Kind:    syncengine.BatchKindRecords,
			Changes: changesA,
		}})
		if !res.HasConflict {
			t.Fatalf("USD->JPY SetBase + RuleLarge edit: expected conflict, got none")
		}

		for _, pref := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			mergedJSON, _, err := syncengine.MergeDatasets(jsonB, jsonA, changesB, res.CollidingKeys, pref)
			if err != nil {
				t.Fatalf("MergeDatasets(JPY, %s): %v", pref, err)
			}
			merged, err := store.Import(mergedJSON)
			if err != nil {
				t.Fatal(err)
			}
			gotRC := notify.UnmarshalRuleConfig(merged.SettingsKV[notify.RuleConfigKey()])
			_, savedMinor, doubt := notify.AlertLimitDisplay(notify.RuleLarge, merged.Settings.BaseCurrency, merged.Settings.TwoDecimals, gotRC)
			if savedMinor != 75758 || gotRC.LimitIn[notify.RuleLarge] != "JPY" || doubt != nil {
				t.Fatalf("pref=%s: Base=%s savedMinor=%d LimitIn=%q doubt=%v, want 75758/JPY/nil",
					pref, merged.Settings.BaseCurrency, savedMinor, gotRC.LimitIn[notify.RuleLarge], doubt)
			}
		}
	})
}

func hasKey(keys []syncengine.RecordKey, want syncengine.RecordKey) bool {
	for _, k := range keys {
		if k == want {
			return true
		}
	}
	return false
}

func TestNoFXRateBetweenBaseCurrenciesBlocksCombine(t *testing.T) {
	dbBase, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbBase.Close()
	if err := dbBase.PutSettings(store.Settings{BaseCurrency: "USD"}); err != nil {
		t.Fatal(err)
	}
	base, err := dbBase.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Device A switches USD -> EUR with no USD rate.
	dbA, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbA.Close()
	if err := dbA.Load(base); err != nil {
		t.Fatal(err)
	}
	curA, err := dbA.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := dbA.PutSettings(store.Settings{BaseCurrency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	_, changesA, err := dbA.ChangesSince(curA)
	if err != nil {
		t.Fatal(err)
	}
	dsA, err := dbA.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	jsonA, err := store.Export(dsA)
	if err != nil {
		t.Fatal(err)
	}

	// Device B edits MonthlyIncomeMinor in USD with no EUR rate.
	dbB, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbB.Close()
	if err := dbB.Load(base); err != nil {
		t.Fatal(err)
	}
	curB, err := dbB.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	p := prefs.Default()
	p.MonthlyIncomeMinor = 400000
	pRaw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := dbB.SetSettingKV(prefs.StorageKey, string(pRaw)); err != nil {
		t.Fatal(err)
	}
	_, changesB, err := dbB.ChangesSince(curB)
	if err != nil {
		t.Fatal(err)
	}
	dsB, err := dbB.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	jsonB, err := store.Export(dsB)
	if err != nil {
		t.Fatal(err)
	}

	res := syncengine.ReconcileBatches(changesB, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: changesA}})
	if !res.HasConflict {
		t.Fatal("expected conflict")
	}
	refTime := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	for _, pref := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
		preview := syncengine.PreviewCombineDatasetsAt(dsB, dsA, changesB, res.CollidingKeys, pref, refTime)
		if !preview.Blocked {
			t.Errorf("pref=%s: PreviewCombineDatasetsAt.Blocked = false, want true", pref)
		}
		_, _, err := syncengine.MergeDatasets(jsonB, jsonA, changesB, res.CollidingKeys, pref)
		if !errors.Is(err, syncengine.ErrCombineUnavailable) {
			t.Errorf("pref=%s: MergeDatasets err = %v, want ErrCombineUnavailable", pref, err)
		}
		if !errors.Is(err, currency.ErrUnknownRate) {
			t.Errorf("pref=%s: MergeDatasets err = %v, want currency.ErrUnknownRate", pref, err)
		}
	}

	// Symmetric direction: local switched USD->EUR, server edited mainmoney, PreferLocal.
	resRev := syncengine.ReconcileBatches(changesA, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: changesB}})
	if !resRev.HasConflict {
		t.Fatal("expected reverse conflict")
	}
	previewRev := syncengine.PreviewCombineDatasetsAt(dsA, dsB, changesA, resRev.CollidingKeys, syncengine.PreferLocal, refTime)
	if !previewRev.Blocked {
		t.Errorf("reverse PreferLocal: PreviewCombineDatasetsAt.Blocked = false, want true")
	}
	_, _, err = syncengine.MergeDatasets(jsonA, jsonB, changesA, resRev.CollidingKeys, syncengine.PreferLocal)
	if !errors.Is(err, syncengine.ErrCombineUnavailable) {
		t.Errorf("reverse PreferLocal: MergeDatasets err = %v, want ErrCombineUnavailable", err)
	}
}
