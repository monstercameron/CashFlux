// SPDX-License-Identifier: MIT

//go:build js && wasm

package signinstore_test

import (
	"context"
	"errors"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/signinstore"
)

func TestReadDoesNotHangWhenIDBOpenStalls(t *testing.T) {
	global := js.Global()
	origIDB := global.Get("indexedDB")
	t.Cleanup(func() { global.Set("indexedDB", origIDB) })
	global.Set("indexedDB", global.Get("Function").New("return {open:()=>({})}").Invoke())

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := signinstore.NewKeeper().Read(ctx)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("signinstore.Read hung forever when indexedDB.open never settled")
	}
}
