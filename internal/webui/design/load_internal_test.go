// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

func TestReadWrongTypePanics(t *testing.T) {
	r := &rawData{last: rx.New(&rawBox{value: "not-an-int"})}
	d := &Data[int]{raw: r}
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on wrong dynamic type in Data[int].Get")
		}
	}()
	_, _ = d.Get(rx.Untracked())
}

func TestReadCleanupReleasesAnswer(t *testing.T) {
	base, owner := rx.NewRootContext(context.Background())
	commits := NewCommits()
	ctx := Provide(base, &Runtime{Commits: commits.Version()})
	d := Read(ctx, func(context.Context) ([]byte, error) {
		return make([]byte, 1024), nil
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if d.Ready(rx.Untracked()) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !d.Ready(rx.Untracked()) {
		t.Fatal("data did not become ready before dispose")
	}
	owner.Dispose()
	if d.Ready(rx.Untracked()) {
		t.Fatal("expected Ready() == false after owner.Dispose()")
	}
	if d.raw.last.Peek() != nil {
		t.Fatal("expected raw.last to be nil after owner.Dispose()")
	}
	if box, _ := d.raw.resource.Data(rx.Untracked()); box != nil {
		t.Fatal("expected raw.resource payload to be nil after owner.Dispose()")
	}
}
