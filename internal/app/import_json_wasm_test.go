// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

type blockingPutBlobStore struct {
	onPut func(id, mime string, data []byte) error
}

func (b *blockingPutBlobStore) Put(id, mime string, data []byte) error {
	if b.onPut != nil {
		return b.onPut(id, mime, data)
	}
	return nil
}
func (b *blockingPutBlobStore) Get(id string) (string, []byte, bool, error) {
	return "", nil, false, nil
}
func (b *blockingPutBlobStore) Delete(id string) error { return nil }
func (b *blockingPutBlobStore) Usage() (int64, error)  { return 0, nil }

func TestImportJSONRunsBlobsWriteOffClickCallback(t *testing.T) {
	prevApp := appstate.Default
	t.Cleanup(func() { appstate.Default = prevApp })

	// Build a valid JSON backup containing one binary artifact so ImportJSONWithBlobs calls blobs.Put.
	src, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("src appstate.New: %v", err)
	}
	t.Cleanup(func() { _ = src.Store().Close() })
	if err := src.PutArtifact(domain.Artifact{
		ID:        "art-import-1",
		Name:      "receipt.png",
		Kind:      artifacts.KindImage,
		MIME:      "image/png",
		Bytes:     []byte{137, 80, 78, 71},
		Size:      4,
		CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("PutArtifact: %v", err)
	}
	exported, err := src.ExportJSON()
	if err != nil {
		t.Fatalf("ExportJSON: %v", err)
	}

	dst, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("dst appstate.New: %v", err)
	}
	t.Cleanup(func() { _ = dst.Store().Close() })
	appstate.Default = dst

	putStarted := make(chan struct{}, 1)
	putRelease := make(chan struct{})
	var blockedSync atomic.Bool
	dst.SetBlobStore(&blockingPutBlobStore{
		onPut: func(id, mime string, data []byte) error {
			select {
			case putStarted <- struct{}{}:
			default:
			}
			select {
			case <-putRelease:
			case <-time.After(1500 * time.Millisecond):
				blockedSync.Store(true)
			}
			return nil
		},
	})

	changed := make(chan struct{}, 1)
	notified := make(chan string, 1)
	importJSONConfirmed(dst, activeWorkspaceID(), exported, func() {
		changed <- struct{}{}
	}, func(msg string, bad bool) {
		if bad {
			notified <- "ERR:" + msg
		} else {
			notified <- msg
		}
	})

	if blockedSync.Load() {
		t.Fatal("importJSONConfirmed called blobs.Put synchronously on the click callback; this deadlocks IndexedDB in WASM")
	}

	select {
	case <-putStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected ImportJSONWithBlobs to call blobs.Put in a goroutine")
	}
	close(putRelease)

	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("expected onChange after async import completed")
	}
	select {
	case msg := <-notified:
		if msg != uistate.T("settings.importedData") {
			t.Fatalf("notify = %q, want %q", msg, uistate.T("settings.importedData"))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected importedData notice after async import completed")
	}
}
