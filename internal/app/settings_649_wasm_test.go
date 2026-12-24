// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settingsinput"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestMonthlyIncomeInputAcrossDecimals(t *testing.T) {
	for _, tc := range []struct {
		name            string
		base            string
		decimals        int
		initial         int64
		wantShown       string
		wantPlaceholder string
		wantSummary     string
		badInput        string
		goodInput       string
		wantSaved       int64
	}{
		{"jpy", "JPY", 0, 300000, "300000", "0", "300,000 / month", "3000.00", "450000", 450000},
		{"usd", "USD", 2, 525075, "5250.75", "0.00", "5,250.75 / month", "4 000", "6100.25", 610025},
		{"kwd", "KWD", 3, 1250500, "1250.500", "0.000", "1,250.500 / month", "1250.5001", "1500.125", 1500125},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pr := prefs.Default()
			pr.MonthlyIncomeMinor = tc.initial
			var calls []int64
			f := render.New(t)
			t.Cleanup(f.Cleanup)
			f.Render(Body(uic.CreateElement(func() uic.Node {
				return settingsPreferencesPane(settingsRightProps{
					Pr:       pr,
					Base:     tc.base,
					Symbol:   currency.Symbol(tc.base),
					Decimals: tc.decimals,
					OnMonthlyIncome: func(v string) string {
						amt, errKey := settingsinput.ParseMonthlyIncome(v, tc.base, nil)
						if errKey != "" {
							return uistate.T(errKey)
						}
						calls = append(calls, amt)
						return ""
					},
				})
			})))
			f.Stabilize()

			input := findAppTestID(f, "input", "monthly-income-input")
			if input == nil {
				t.Fatal("monthly-income-input missing")
			}
			if got := input.Attr("data-cf-value"); got != tc.wantShown {
				t.Fatalf("shown value = %q, want %q", got, tc.wantShown)
			}
			if got := input.Attr("placeholder"); got != tc.wantPlaceholder {
				t.Fatalf("placeholder = %q, want %q", got, tc.wantPlaceholder)
			}
			if !strings.Contains(f.Text(), tc.wantSummary) {
				t.Fatalf("summary missing %q in %q", tc.wantSummary, f.Text())
			}

			// Verify the field does not wire OnInput (commits only on Change / leaving the field).
			if got := input.Attr("oninput"); got != "" {
				t.Fatalf("unexpected oninput attribute: %q", got)
			}

			// Committing invalid input or zero refuses it and shows an alert.
			input.Change(tc.badInput)
			f.Stabilize()
			if len(calls) != 0 {
				t.Fatalf("invalid input %q saved: %v", tc.badInput, calls)
			}
			if errEl := findAppTestID(f, "p", "monthly-income-error"); errEl == nil || errEl.Attr("role") != "alert" {
				t.Fatalf("expected role=alert error for %q", tc.badInput)
			}

			input.Change("0")
			f.Stabilize()
			if len(calls) != 0 {
				t.Fatalf("zero input saved: %v", calls)
			}
			if errEl := findAppTestID(f, "p", "monthly-income-error"); errEl == nil || !strings.Contains(errEl.Text(), "blank") {
				t.Fatalf("expected zero hint, got %v", errEl)
			}

			// Valid input commits exact minor units and clears error.
			input.Change(tc.goodInput)
			f.Stabilize()
			if len(calls) != 1 || calls[0] != tc.wantSaved {
				t.Fatalf("saved calls = %v, want [%d]", calls, tc.wantSaved)
			}
			if findAppTestID(f, "p", "monthly-income-error") != nil {
				t.Fatal("error did not clear after valid save")
			}

			// Blank clears to 0 (estimate from income).
			input.Change("")
			f.Stabilize()
			if len(calls) != 2 || calls[1] != 0 {
				t.Fatalf("blank clear calls = %v, want [%d 0]", calls, tc.wantSaved)
			}
		})
	}
}

func TestAlertLimitsInOldSettingsFormAcrossDecimals(t *testing.T) {
	for _, tc := range []struct {
		name           string
		base           string
		wantSym        string
		initialCfg     string
		wantShown      string
		wantDoubt      string
		badInput       string
		goodInput      string
		wantSavedMinor int64
	}{
		{
			name:           "jpy legacy doubt then save",
			base:           "JPY",
			wantSym:        "¥",
			initialCfg:     `{"enabled":{},"thresholds":{"default-large":5000000}}`,
			wantShown:      "5000000",
			wantDoubt:      "¥50,000",
			badInput:       "3000.5",
			goodInput:      "3000",
			wantSavedMinor: 3000,
		},
		{
			name:           "usd exact cents",
			base:           "USD",
			wantSym:        "$",
			initialCfg:     `{"enabled":{},"thresholds":{}}`,
			wantShown:      "500.00",
			badInput:       "12.345",
			goodInput:      "125.50",
			wantSavedMinor: 12550,
		},
		{
			name:           "kwd legacy doubt then save",
			base:           "KWD",
			wantSym:        "KWD",
			initialCfg:     `{"enabled":{},"thresholds":{"default-large":50000}}`,
			wantShown:      "50.000",
			wantDoubt:      "KWD500.000",
			badInput:       "12.3456",
			goodInput:      "12.345",
			wantSavedMinor: 12345,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := commandUndoFixture(t)
			s := a.Settings()
			s.BaseCurrency = tc.base
			if err := a.PutSettings(s); err != nil {
				t.Fatal(err)
			}
			if err := a.SetSettingKV(notify.RuleConfigKey(), tc.initialCfg); err != nil {
				t.Fatal(err)
			}

			f := render.New(t)
			t.Cleanup(f.Cleanup)
			f.Render(Body(uic.CreateElement(func() uic.Node {
				return settingsAlertsPane(settingsLeftProps{Base: tc.base})
			})))
			f.Stabilize()

			input := findAppTestID(f, "input", "alert-limit-default-large")
			if input == nil {
				t.Fatal("alert-limit-default-large input missing")
			}
			if got := input.Attr("data-cf-value"); got != tc.wantShown {
				t.Fatalf("shown limit = %q, want %q", got, tc.wantShown)
			}
			if got := input.Attr("aria-label"); !strings.Contains(got, "("+tc.wantSym+")") {
				t.Fatalf("aria-label %q missing currency symbol %q", got, tc.wantSym)
			}
			if unusual := findAppTestID(f, "input", "alert-limit-default-unusual"); unusual == nil {
				t.Fatal("alert-limit-default-unusual input missing")
			}
			doubtEl := findAppTestID(f, "p", "alert-limit-doubt-default-large")
			if tc.wantDoubt != "" {
				if doubtEl == nil || !strings.Contains(doubtEl.Text(), tc.wantDoubt) {
					t.Fatalf("expected doubt containing %q, got %v", tc.wantDoubt, doubtEl)
				}
			} else if doubtEl != nil {
				t.Fatalf("unexpected doubt message: %q", doubtEl.Text())
			}

			// Zero is refused with a hint to use the switch.
			input.Change("0")
			f.Stabilize()
			if errEl := findAppTestID(f, "p", "alert-limit-error-default-large"); errEl == nil || !strings.Contains(errEl.Text(), "switch") {
				t.Fatalf("expected switch hint for 0, got %v", errEl)
			}

			// Wrong precision is refused without overwriting what is saved.
			input.Change(tc.badInput)
			f.Stabilize()
			if findAppTestID(f, "p", "alert-limit-error-default-large") == nil {
				t.Fatalf("expected error for %q", tc.badInput)
			}

			// Valid input saves through the kernel with LimitIn set and clears doubt.
			input.Change(tc.goodInput)
			f.Stabilize()
			cfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
			if got := cfg.Thresholds[notify.RuleLarge]; got != tc.wantSavedMinor {
				t.Fatalf("saved threshold = %d, want %d", got, tc.wantSavedMinor)
			}
			if got := cfg.LimitIn[notify.RuleLarge]; got != tc.base {
				t.Fatalf("saved LimitIn = %q, want %q", got, tc.base)
			}
			if findAppTestID(f, "p", "alert-limit-doubt-default-large") != nil {
				t.Fatal("doubt note stayed after saving")
			}
			if findAppTestID(f, "p", "alert-limit-error-default-large") != nil {
				t.Fatal("error stayed after valid save")
			}
		})
	}

	// Confirming the exact same doubtful amount saves LimitIn and clears doubt without changing the value.
	t.Run("jpy confirm same doubtful amount", func(t *testing.T) {
		a, _ := commandUndoFixture(t)
		s := a.Settings()
		s.BaseCurrency = "JPY"
		if err := a.PutSettings(s); err != nil {
			t.Fatal(err)
		}
		if err := a.SetSettingKV(notify.RuleConfigKey(), `{"enabled":{},"thresholds":{"default-large":5000000}}`); err != nil {
			t.Fatal(err)
		}
		f := render.New(t)
		t.Cleanup(f.Cleanup)
		f.Render(Body(uic.CreateElement(func() uic.Node {
			return settingsAlertsPane(settingsLeftProps{Base: "JPY"})
		})))
		f.Stabilize()
		if findAppTestID(f, "p", "alert-limit-doubt-default-large") == nil {
			t.Fatal("expected initial doubt note")
		}
		findAppTestID(f, "input", "alert-limit-default-large").Change("5000000")
		f.Stabilize()
		cfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
		if cfg.Thresholds[notify.RuleLarge] != 5000000 || cfg.LimitIn[notify.RuleLarge] != "JPY" {
			t.Fatalf("got threshold %d in %q, want 5000000 in JPY", cfg.Thresholds[notify.RuleLarge], cfg.LimitIn[notify.RuleLarge])
		}
		if findAppTestID(f, "p", "alert-limit-doubt-default-large") != nil {
			t.Fatal("doubt note stayed after confirming amount")
		}
	})
}

func TestOldSettingsChangingBaseCurrencyJPYAndKWD(t *testing.T) {
	a, f, dialog := baseFixture(t)
	s := a.Settings()
	s.FXRates = currency.Quotes(map[string]float64{"JPY": 0.01, "KWD": 3.25})
	if err := a.PutSettings(s); err != nil {
		t.Fatal(err)
	}
	if err := a.SetSettingKV(notify.RuleConfigKey(), `{"enabled":{},"thresholds":{"default-large":50000},"limitIn":{"default-large":"USD"}}`); err != nil {
		t.Fatal(err)
	}

	// USD -> JPY: $4,000.00 -> ¥400,000 and $500.00 -> ¥50,000.
	changeBaseCurrency("USD", "JPY", func() {})
	asked := dialog()
	if asked == nil {
		t.Fatal("expected confirmation dialog for JPY")
	}
	lines := strings.Join(asked.Lines, "\n")
	for _, want := range []string{"¥400,000", "¥50,000"} {
		if !strings.Contains(lines, want) {
			t.Errorf("JPY preview missing %q:\n%s", want, lines)
		}
	}
	asked.OnResult(true, "")
	f.Stabilize()
	if got := uistate.CurrentPrefs().MonthlyIncomeMinor; got != 400000 {
		t.Errorf("JPY income = %d, want 400000", got)
	}
	cfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
	if cfg.Thresholds[notify.RuleLarge] != 50000 || cfg.LimitIn[notify.RuleLarge] != "JPY" {
		t.Errorf("JPY alert limit = %d in %q, want 50000 in JPY", cfg.Thresholds[notify.RuleLarge], cfg.LimitIn[notify.RuleLarge])
	}

	// JPY -> KWD: 1 KWD = 325 JPY. ¥400,000 -> KWD1,230.769, ¥50,000 -> KWD153.846.
	changeBaseCurrency("JPY", "KWD", func() {})
	asked = dialog()
	if asked == nil {
		t.Fatal("expected confirmation dialog for KWD")
	}
	asked.OnResult(true, "")
	f.Stabilize()
	if got := uistate.CurrentPrefs().MonthlyIncomeMinor; got != 1230769 {
		t.Errorf("KWD income = %d, want 1230769", got)
	}
	cfg = notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
	if cfg.Thresholds[notify.RuleLarge] != 153846 || cfg.LimitIn[notify.RuleLarge] != "KWD" {
		t.Errorf("KWD alert limit = %d in %q, want 153846 in KWD", cfg.Thresholds[notify.RuleLarge], cfg.LimitIn[notify.RuleLarge])
	}
}
