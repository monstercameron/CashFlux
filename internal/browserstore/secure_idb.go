//go:build js && wasm

package browserstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/idbwait"
)

// idbRecords never consults the plaintext cache. Every read waits for completion;
// every mutation does its comparison and write in the same strict transaction.
type idbRecords struct{}

func (idbRecords) Read(key string) (value string, present bool, err error) {
	err = recordTransactionActive(context.Background(), false, func(tx js.Value, retain func(js.Func), _ func(error), active func() bool) {
		req := tx.Call("objectStore", idbStoreName).Call("get", key)
		fn := js.FuncOf(func(js.Value, []js.Value) any {
			if !active() {
				return nil
			}
			v := req.Get("result")
			present = v.Type() == js.TypeString
			if present {
				value = v.String()
			}
			return nil
		})
		retain(fn)
		req.Set("onsuccess", fn)
	})
	if err != nil {
		return "", false, err
	}
	return value, present, nil
}

func (idbRecords) Keys() (keys []string, err error) {
	err = recordTransactionActive(context.Background(), false, func(tx js.Value, retain func(js.Func), _ func(error), active func() bool) {
		req := tx.Call("objectStore", idbStoreName).Call("getAllKeys")
		fn := js.FuncOf(func(js.Value, []js.Value) any {
			if !active() {
				return nil
			}
			v := req.Get("result")
			for i := 0; i < v.Length(); i++ {
				keys = append(keys, v.Index(i).String())
			}
			return nil
		})
		retain(fn)
		req.Set("onsuccess", fn)
	})
	if err != nil {
		return nil, err
	}
	return keys, nil
}

// ReadAll loads the active string records in a single readonly IndexedDB
// transaction, avoiding thousands of per-key transactions during boot migration
// and authenticated cache hydration. Recovery copies can be large and many, and
// boot needs only their names: they come back with an empty value.
func (idbRecords) ReadAll() (records map[string]string, err error) {
	records = map[string]string{}
	err = recordTransactionActive(context.Background(), false, func(tx js.Value, retain func(js.Func), fail func(error), active func() bool) {
		req := tx.Call("objectStore", idbStoreName).Call("getAllKeys")
		fn := js.FuncOf(func(js.Value, []js.Value) any {
			if !active() {
				return nil
			}
			defer func() {
				if r := recover(); r != nil {
					fail(jsPanicError("list protected records", r))
					abortTx(tx)
				}
			}()
			names := req.Get("result")
			var activeKeys []string
			for i := 0; i < names.Length(); i++ {
				key := names.Index(i).String()
				if recoveryValueKey(strings.TrimPrefix(key, atrest.MigrationPrefix)) {
					records[key] = ""
					continue
				}
				activeKeys = append(activeKeys, key)
			}
			readRecordRequests(tx, activeKeys, retain, fail, func(key string, value js.Value) bool {
				if !active() {
					return false
				}
				if value.Type() == js.TypeString {
					records[key] = value.String()
				}
				return true
			})
			return nil
		})
		retain(fn)
		req.Set("onsuccess", fn)
	})
	if err != nil {
		return nil, err
	}
	return records, nil
}

func (idbRecords) Replace(key, value string, expected *string) error {
	return mutateRecord(key, &value, expected)
}

func (idbRecords) Delete(key string, expected *string) error { return mutateRecord(key, nil, expected) }

func mutateRecord(key string, value, expected *string) error {
	return recordTransactionActive(context.Background(), true, func(tx js.Value, retain func(js.Func), fail func(error), active func() bool) {
		os := tx.Call("objectStore", idbStoreName)
		req := os.Call("get", key)
		fn := js.FuncOf(func(js.Value, []js.Value) any {
			defer func() {
				if r := recover(); r != nil {
					fail(jsPanicError("conditional record write", r))
					abortTx(tx)
				}
			}()
			if !active() {
				abortTx(tx)
				return nil
			}
			v := req.Get("result")
			present := !v.IsUndefined() && !v.IsNull()
			if (expected == nil && present) || (expected != nil && (!present || v.Type() != js.TypeString || v.String() != *expected)) {
				fail(atrest.ErrRecordChanged)
				abortTx(tx)
				return nil
			}
			if value == nil {
				os.Call("delete", key)
			} else {
				os.Call("put", *value, key)
			}
			return nil
		})
		retain(fn)
		req.Set("onsuccess", fn)
	})
}

// abortTx aborts tx without panicking when the browser already finished or aborted it.
func abortTx(tx js.Value) {
	if !tx.Truthy() {
		return
	}
	defer func() { _ = recover() }()
	tx.Call("abort")
}

// transactionWaitLimit bounds missing browser completion events, including a
// transaction queued behind a stalled writer in another tab.
var transactionWaitLimit = 30 * time.Second

func recordTransaction(write bool, issue func(js.Value, func(js.Func), func(error))) error {
	return recordTransactionContext(context.Background(), write, issue)
}

func recordTransactionContext(ctx context.Context, write bool, issue func(js.Value, func(js.Func), func(error))) error {
	return recordTransactionActive(ctx, write, func(tx js.Value, retain func(js.Func), fail func(error), _ func() bool) {
		issue(tx, retain, fail)
	})
}

func recordTransactionActive(ctx context.Context, write bool, issue func(js.Value, func(js.Func), func(error), func() bool)) error {
	ctx, cancel := context.WithTimeout(ctx, transactionWaitLimit)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	mu.Lock()
	conn, closed, dur := db, dbClosed, durable
	mu.Unlock()
	if closed || (!conn.Truthy() && dur) {
		var err error
		if conn, err = reopenDB(ctx); err != nil {
			return err
		}
	}
	if !conn.Truthy() {
		return errors.New("IndexedDB is unavailable; write was not persisted")
	}
	err := runRecordTransaction(ctx, conn, write, issue)
	if err != nil && isClosingDBError(err) {
		fresh, reopenErr := reopenDB(ctx)
		if reopenErr != nil {
			return reopenErr
		}
		err = runRecordTransaction(ctx, fresh, write, issue)
	}
	return err
}

func isClosingDBError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "InvalidStateError")
}

func runRecordTransaction(ctx context.Context, conn js.Value, write bool, issue func(js.Value, func(js.Func), func(error), func() bool)) error {
	mode, durability := "readonly", ""
	if write {
		mode, durability = "readwrite", "strict"
	}
	return idbwait.Transaction(ctx, idbwait.TxOpts{
		DB:               conn,
		Store:            idbStoreName,
		Mode:             mode,
		Durability:       durability,
		WaitCommit:       false,
		FailOnErrorEvent: true,
		OnTimeout: func(err error) {
			// An unknown write outcome must never grant autosave authority. A late complete is
			// NOT an acknowledgement; the page stays paused until it reopens storage.
			if write {
				mu.Lock()
				secureInitErr = err
				mu.Unlock()
			}
			slog.Error("protected storage transaction paused", "write", write, "error", err)
		},
		MapError: func(cause js.Value, recovered any, event string) error {
			if recovered != nil {
				return jsPanicError("IndexedDB record transaction", recovered)
			}
			if cause.Truthy() {
				if name := cause.Get("name"); name.Type() == js.TypeString && name.String() != "" {
					return fmt.Errorf("IndexedDB transaction %s: %s", event, name.String())
				}
			}
			return fmt.Errorf("IndexedDB transaction %s", event)
		},
	}, func(tx *idbwait.Tx) {
		issue(tx.Raw, tx.Retain, tx.Fail, tx.Claim)
	})
}
