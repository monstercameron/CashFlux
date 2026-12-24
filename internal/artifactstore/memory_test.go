// SPDX-License-Identifier: MIT

package artifactstore

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func TestMemoryFiles(t *testing.T) {
	ctx, files := t.Context(), NewMemoryFiles(time.Now)
	one := kernel.FileContents{ID: "a", MIME: "text/plain", Data: []byte("one")}
	if err := files.Put(ctx, one); err != nil {
		t.Fatal(err)
	}
	one.Data[0] = 'x'
	got, err := files.Get(ctx, "a")
	if err != nil || string(got.Data) != "one" || got.MIME != "text/plain" {
		t.Errorf("got %+v, %v", got, err)
	}
	if err := files.Put(ctx, one); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("other contents under the same id: %v", err)
	}
	held, err := files.Held(ctx)
	if err != nil || len(held) != 1 || held[0].Bytes != 3 || !held[0].Ours {
		t.Fatalf("got %+v, %v", held, err)
	}
	if err := files.Drop(ctx, held); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Get(ctx, "a"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if room, err := files.Room(ctx); err != nil || room != (kernel.FileRoom{}) {
		t.Errorf("got %+v, %v", room, err)
	}
	if err := files.Alone(ctx, func() error { return ErrFull }); !errors.Is(err, ErrFull) {
		t.Errorf("got %v", err)
	}
}
