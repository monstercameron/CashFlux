// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/contradict"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/smartengine"
)

// TestSmartSurfacesShareOneSessionPerContext proves every surface asks the same
// engine session within one context, each answer still equals a fresh engine
// run, and a data write or another app gets a new session.
func TestSmartSurfacesShareOneSessionPerContext(t *testing.T) {
	smartResultsCache.Clear()
	app := primarySmartApp(t, "Cafe")
	other := primarySmartApp(t, "Other")
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

	session := smartSessionAt(app, time.Monday, now)
	if smartSessionAt(app, time.Monday, now.Add(30*time.Second)) != session {
		t.Fatal("same context built a second engine session")
	}

	fresh := buildSmartInputRawAt(app, time.Monday, now)
	settings := smart.Settings{}
	got, err := preparedSmartInsightsAt(app, time.Monday, settings, "", "en", now)
	if err != nil {
		t.Fatal(err)
	}
	if want := smartengine.Run(fresh, settings); !reflect.DeepEqual(got, want) {
		t.Fatal("prepared all-pages result differs from a fresh engine run")
	}
	gotPage, err := preparedSmartInsightsAt(app, time.Monday, settings, smart.PageTransactions, "en", now)
	if err != nil {
		t.Fatal(err)
	}
	if want := smartengine.RunPage(fresh, settings, smart.PageTransactions); !reflect.DeepEqual(gotPage, want) {
		t.Fatal("prepared page result differs from a fresh engine run")
	}
	if want := smartengine.RunAnomalies(fresh); !reflect.DeepEqual(session.RunAnomalies(), want) {
		t.Fatal("anomaly pass differs from a fresh engine run")
	}
	if smartSessionAt(app, time.Monday, now) != session {
		t.Fatal("asking from another surface replaced the shared session")
	}

	if smartSessionAt(other, time.Monday, now) == session {
		t.Fatal("another app reused this app's engine session")
	}
	txn := app.Transactions()[0]
	txn.Desc = "Changed"
	if err := app.PutTransaction(txn); err != nil {
		t.Fatal(err)
	}
	if smartSessionAt(app, time.Monday, now) == session {
		t.Fatal("a data write reused the stale engine session")
	}
	if smartSessionCache.Len() != 1 {
		t.Fatal("session cache retained obsolete contexts")
	}
}

// TestContradictionCheckMemoizedPerRevision pins the strip's cache contract:
// one Check per revision, equal to a fresh Check, refreshed by a data write.
func TestContradictionCheckMemoizedPerRevision(t *testing.T) {
	app := primarySmartApp(t, "Cafe")
	check := func() []contradict.Finding {
		return contradict.Check(contradict.Data{Accounts: app.Accounts(), Transactions: app.Transactions(), Holdings: app.Holdings(), Budgets: app.Budgets(), Tasks: app.Tasks(), Goals: app.Goals(), Categories: app.Categories()})
	}
	runs := 0
	compute := func() []contradict.Finding { runs++; return check() }
	first := memoByRev(contradictionsCache, revKey(app), compute)
	second := memoByRev(contradictionsCache, revKey(app), compute)
	if runs != 1 || !reflect.DeepEqual(first, second) || !reflect.DeepEqual(first, check()) {
		t.Fatalf("contradiction check was not shared within a revision: runs=%d", runs)
	}
	txn := app.Transactions()[0]
	txn.Desc = "Changed"
	if err := app.PutTransaction(txn); err != nil {
		t.Fatal(err)
	}
	third := memoByRev(contradictionsCache, revKey(app), compute)
	if runs != 2 || !reflect.DeepEqual(third, check()) {
		t.Fatalf("a data write reused stale contradictions: runs=%d", runs)
	}
}
