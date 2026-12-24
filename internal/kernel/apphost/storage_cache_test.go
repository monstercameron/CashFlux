// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestRawCacheUndoRedoReplaceAndPriorView(t *testing.T) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.LoadSample(); err != nil {
		t.Fatal(err)
	}
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	k := host.Kernel

	readState := func(r kernel.Reader) (currency, val, other string, ok bool, err error) {
		s, err := kernel.Settings(r)
		if err != nil {
			return "", "", "", false, err
		}
		val, ok, err = kernel.Value(r, kernel.Values, "test:key")
		if err != nil {
			return "", "", "", false, err
		}
		other, _, err = kernel.Value(r, kernel.Values, "test:other")
		return s.BaseCurrency, val, other, ok, err
	}

	// Warm the raw cache on the real SQLiteStore.
	baseReceipt, err := k.Do(ctx, kernel.Command{Name: "test.base", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"}); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, "test:key", "before")
	}})
	if err != nil {
		t.Fatal(err)
	}
	_ = baseReceipt

	// Change settings and appkv, then verify immediate read, Undo, and Redo.
	receipt, err := k.Do(ctx, kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR"}); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, "test:key", "after")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.Query(ctx, k, func(r kernel.Reader) (struct{}, error) {
		cur, val, _, ok, err := readState(r)
		if err != nil || cur != "EUR" || !ok || val != "after" {
			t.Fatalf("after change: cur=%q val=%q ok=%v err=%v", cur, val, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	undoReceipt, err := k.Undo(ctx, receipt)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if _, err := kernel.Query(ctx, k, func(r kernel.Reader) (struct{}, error) {
		cur, val, _, ok, err := readState(r)
		if err != nil || cur != "USD" || !ok || val != "before" {
			t.Fatalf("after undo: cur=%q val=%q ok=%v err=%v", cur, val, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := k.Undo(ctx, undoReceipt); err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if _, err := kernel.Query(ctx, k, func(r kernel.Reader) (struct{}, error) {
		cur, val, _, ok, err := readState(r)
		if err != nil || cur != "EUR" || !ok || val != "after" {
			t.Fatalf("after redo: cur=%q val=%q ok=%v err=%v", cur, val, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Open a View before replacing the whole household (import / restore / first sync) via SQLiteStore.Load.
	// It must either stay consistently on its own version ("EUR"/"after"/"") or retry cleanly onto the new
	// version ("GBP"/"replaced"/"yes"), never mixing old and new values.
	entered := make(chan struct{})
	proceed := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := kernel.Query(ctx, k, func(r kernel.Reader) (struct{}, error) {
			cur1, val1, _, _, err := readState(r)
			if err != nil {
				return struct{}{}, err
			}
			select {
			case <-entered:
			default:
				close(entered)
			}
			<-proceed
			cur2, val2, other2, _, err := readState(r)
			if err != nil {
				return struct{}{}, err
			}
			if cur1 != cur2 || val1 != val2 {
				t.Errorf("view mixed versions: first=(%q,%q) second=(%q,%q)", cur1, val1, cur2, val2)
			}
			if (cur2 == "EUR" && other2 != "") || (cur2 == "GBP" && other2 != "yes") {
				t.Errorf("view saw inconsistent test:other: cur=%q other=%q", cur2, other2)
			}
			return struct{}{}, nil
		})
		done <- err
	}()
	<-entered

	// Replace the entire household directly in SQLiteStore (simulating import/restore/first sync).
	replacement := store.Dataset{
		Settings: settings.Settings{BaseCurrency: "GBP"},
		KV: map[string]string{
			"test:key":   "replaced",
			"test:other": "yes",
		},
	}
	if err := app.Store().Load(replacement); err != nil {
		t.Fatalf("Store.Load: %v", err)
	}
	close(proceed)
	if err := <-done; err != nil {
		t.Fatalf("prior View query: %v", err)
	}

	// Any new Query immediately reads the replaced household's settings and appkv values.
	if _, err := kernel.Query(ctx, k, func(r kernel.Reader) (struct{}, error) {
		cur, val, other, ok, err := readState(r)
		if err != nil || cur != "GBP" || !ok || val != "replaced" || other != "yes" {
			t.Fatalf("after Store.Load: cur=%q val=%q other=%q ok=%v err=%v", cur, val, other, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Also verify a Tx opened before an outside write fails/retries cleanly instead of committing stale state.
	txEntered := make(chan struct{})
	txProceed := make(chan struct{})
	txDone := make(chan error, 1)
	attempt := 0
	go func() {
		_, err := k.Do(ctx, kernel.Command{Name: "test.race", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			attempt++
			if attempt == 1 {
				close(txEntered)
				<-txProceed
			}
			return kernel.SetValue(tx, kernel.Values, "test:tx", "ok")
		}})
		txDone <- err
	}()
	<-txEntered
	if err := app.Store().SetKV("test:outside", "new"); err != nil {
		t.Fatalf("SetKV: %v", err)
	}
	close(txProceed)
	if err := <-txDone; err != nil {
		t.Fatalf("Tx after outside write: %v", err)
	}
	if attempt < 2 {
		t.Fatalf("expected Tx to retry after outside write, got %d attempt(s)", attempt)
	}
	if _, err := kernel.Query(ctx, k, func(r kernel.Reader) (struct{}, error) {
		out, ok, err := kernel.Value(r, kernel.Values, "test:outside")
		if err != nil || !ok || out != "new" {
			t.Fatalf("after outside SetKV: %q ok=%v err=%v", out, ok, err)
		}
		txv, ok, err := kernel.Value(r, kernel.Values, "test:tx")
		if err != nil || !ok || txv != "ok" {
			t.Fatalf("after retried Tx: %q ok=%v err=%v", txv, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}
