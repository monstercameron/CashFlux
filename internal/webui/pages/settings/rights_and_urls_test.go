// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

type viewerChecks struct {
	settings.API
	findings []settings.Finding
}

func (v viewerChecks) Safety(ctx context.Context) (settings.Safety, error) {
	s, err := v.API.Safety(ctx)
	s.CanEdit = false
	s.Findings = len(v.findings)
	return s, err
}

func (v viewerChecks) Checks(context.Context) ([]settings.Finding, error) {
	return v.findings, nil
}

type viewerOldKey struct{ settings.API }

func (viewerOldKey) Service(context.Context) (settings.Service, error) {
	return settings.Service{OldWebKey: true, CanEdit: false}, nil
}

type viewerCurrencies struct {
	settings.API
	all settings.Assumed
}

func (v viewerCurrencies) Currencies(ctx context.Context) (settings.Currencies, error) {
	c, err := v.API.Currencies(ctx)
	c.CanEdit = false
	return c, err
}

func (v viewerCurrencies) Assumed(context.Context) (settings.Assumed, error) {
	return v.all, nil
}

func TestViewerCannotSeeEditControlsInSyncChecksAIAndAssumed(t *testing.T) {
	today := time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC)

	t.Run("sync view hides edit actions and guards edit drawers", func(t *testing.T) {
		st := settings.SyncStatus{
			Today:         today,
			CanEdit:       false,
			State:         settings.SyncConflict,
			On:            true,
			Account:       "ana",
			Server:        "sync.example",
			Household:     "Home",
			Protection:    settings.ProtectionShort,
			ShortPasscode: false,
			Devices: []settings.SyncDevice{
				{ID: "d1", Name: "This browser", This: true, Last: today},
				{ID: "d2", Name: "Phone", This: false, Last: today},
			},
		}
		s, _ := open(t, "/settings?view=cloud", func(f *fake) { f.setStatus(&st) })
		s.WaitFor("view-only notice", has(s, "You can look at this page, but not change it."))
		for _, forbidden := range []string{
			"Choose",
			"Change password",
			"Turn off",
			"Delete copy",
			"Use the passcode of this device",
		} {
			if has(s, forbidden)() {
				t.Errorf("viewer saw edit action %q in:\n%s", forbidden, s.Text())
			}
		}
		// Own account sign-out stays available, while other-device sign-out is hidden.
		if got := len(s.QueryAll(`button`)); got == 0 || !has(s, "Sign out")() {
			t.Errorf("expected viewer's own Sign out action:\n%s", s.Text())
		}
		if len(s.QueryAll(`#sign-out-d2`)) != 0 {
			t.Errorf("viewer saw sign-out button for another device:\n%s", s.Text())
		}

		for _, drawer := range []string{"connect", "conflict", "password"} {
			ds, _ := open(t, "/settings?view=cloud&open="+drawer, func(f *fake) { f.setStatus(&st) })
			ds.WaitFor(drawer+" view-only drawer", has(ds, "You can look at this page, but not change it."))
			if len(ds.QueryAll(`[role="dialog"] input`)) != 0 {
				t.Errorf("viewer saw form inputs in %s drawer:\n%s", drawer, ds.Text())
			}
		}

		off := settings.SyncStatus{Today: today, CanEdit: false, State: settings.SyncOff}
		sOff, _ := open(t, "/settings?view=cloud", func(f *fake) { f.setStatus(&off) })
		sOff.WaitFor("view-only notice", has(sOff, "You can look at this page, but not change it."))
		if has(sOff, "Set up sync")() {
			t.Errorf("viewer saw Set up sync button:\n%s", sOff.Text())
		}
	})

	t.Run("checks hides Renew for viewer", func(t *testing.T) {
		findings := []settings.Finding{{
			ID: "cashflux:prefs",
			Wrong: &settings.Wrong{
				ID:   "cashflux:prefs",
				Kind: settings.WrongSaved,
			},
		}}
		s, _ := open(t, "/settings?view=data&open=check", func(f *fake) {
			f.API = viewerChecks{API: f.API, findings: findings}
		})
		s.WaitFor("checks drawer", has(s, "Check the records"))
		if has(s, "Use the usual choice")() {
			t.Errorf("viewer saw Renew button in checks:\n%s", s.Text())
		}
	})

	t.Run("ai hides Remove old web key for viewer", func(t *testing.T) {
		s, _ := open(t, "/settings?view=ai", func(f *fake) { f.API = viewerOldKey{API: f.API} })
		s.WaitFor("old web key row", has(s, "Your key for searching the web is no longer used."))
		if has(s, "Remove it")() {
			t.Errorf("viewer saw Remove it button:\n%s", s.Text())
		}
		ds, _ := open(t, "/settings?view=ai&open=webKey", func(f *fake) { f.API = viewerOldKey{API: f.API} })
		ds.WaitFor("view-only drawer", has(ds, "You can look at this page, but not change it."))
		if has(ds, "Remove key")() {
			t.Errorf("viewer saw Remove key button in drawer:\n%s", ds.Text())
		}
	})

	t.Run("assumed hides Say the currency for viewer", func(t *testing.T) {
		all := settings.Assumed{
			Currency: "USD",
			Stamp:    "1",
			Amounts: []settings.AssumedAmount{
				{Kind: settings.AssumedBudget, Name: "Food", Amount: money.New(50000, "USD")},
				{Kind: settings.AssumedBill, Name: "Rent", Amount: money.New(-120000, "USD")},
			},
			Readings: []settings.AssumedReading{reading("USD", "USD", true, 50000, -120000)},
		}
		s, _ := open(t, "/settings?view=currencies", func(f *fake) {
			f.API = viewerCurrencies{API: f.API, all: all}
		})
		s.WaitFor("assumed banner", has(s, "Older amounts without a currency"))
		if has(s, "Say the currency")() {
			t.Errorf("viewer saw Say the currency button:\n%s", s.Text())
		}
	})
}

func TestLockMalformedDrawerURLs(t *testing.T) {
	t.Run("unknown open id falls back to section title without raw key", func(t *testing.T) {
		s, _ := open(t, "/settings?view=vault&open=garbage")
		s.WaitFor("gone state", has(s, "This no longer exists"))
		if strings.Contains(s.Text(), "web.settings.") {
			t.Errorf("raw i18n key leaked in lock drawer:\n%s", s.Text())
		}
	})

	t.Run("invalid after minutes shows gone instead of passcode prompt", func(t *testing.T) {
		for _, openID := range []string{"after-999", "after--1"} {
			s, _ := open(t, "/settings?view=vault&open="+openID, func(f *fake) {
				f.lock = &settings.LockStatus{On: true, Minutes: 5}
			})
			s.WaitFor("gone state for "+openID, has(s, "This no longer exists"))
			if has(s, "Present passcode")() {
				t.Errorf("%s opened passcode prompt instead of Gone:\n%s", openID, s.Text())
			}
		}
	})
}
