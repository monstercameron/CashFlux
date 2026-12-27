// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
)

func sealTestBlob(t *testing.T, plain []byte) []byte {
	t.Helper()
	key := bytes.Repeat([]byte{0x42}, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("cipher.NewGCM: %v", err)
	}
	iv := []byte("test-iv-12by")
	ct := gcm.Seal(nil, iv, plain, nil)
	out := cryptobox.Marshal(cryptobox.Envelope{
		V:      cryptobox.CurrentVersion,
		Alg:    cryptobox.AlgAESGCM,
		Salt:   base64.StdEncoding.EncodeToString([]byte("test-salt-16byte")),
		IV:     base64.StdEncoding.EncodeToString(iv),
		Cipher: base64.StdEncoding.EncodeToString(ct),
	})
	if !cryptobox.IsSealed(out) {
		t.Fatal("constructed test envelope is not sealed")
	}
	return out
}

func TestHTTPPutBlobRequiresSealedAndStripsMetadata(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.December, 27, 15, 0, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutWorkspace(Workspace{ID: "w1", UserID: user.ID, Name: "Home", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace: %v", err)
	}
	cfg := Config{
		AuthMode:     "token",
		Token:        "dev-token",
		DataDir:      t.TempDir(),
		BlobMaxBytes: 4096,
		Metrics:      NewMetrics(),
	}
	h := NewMux(cfg, store)

	// Unsealed bytes must be refused and never stored or linked.
	plain := []byte("plain household receipt")
	plainHash := blobHash(plain)
	req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+plainHash+"?workspaceId=w1", bytes.NewReader(plain))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "image/png")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("unsealed PUT status = %d body %q, want 400", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonInvalidArgument)
	if _, ok, err := store.GetBlob(plainHash); err != nil || ok {
		t.Fatalf("unsealed blob was persisted: ok=%v err=%v", ok, err)
	}

	// Sealed bytes must be accepted, keeping neither declared MIME nor name.
	sealed := sealTestBlob(t, plain)
	sealedHash := blobHash(sealed)
	req = httptest.NewRequest(http.MethodPut, "/v1/blobs/"+sealedHash+"?workspaceId=w1", bytes.NewReader(sealed))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("Content-Disposition", `attachment; filename="tax-return.pdf"`)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("sealed PUT status = %d body %q, want 200", rr.Code, rr.Body.String())
	}
	var resp BlobResponse
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Hash != sealedHash || resp.Size != int64(len(sealed)) || resp.Mime != "application/octet-stream" {
		t.Fatalf("sealed PUT response = %+v, want octet-stream", resp)
	}
	stored, ok, err := store.GetBlob(sealedHash)
	if err != nil || !ok {
		t.Fatalf("GetBlob sealed: ok=%v err=%v", ok, err)
	}
	if stored.Mime != "application/octet-stream" || stored.Name != "" {
		t.Fatalf("stored sealed metadata = mime %q name %q, want application/octet-stream and empty name", stored.Mime, stored.Name)
	}

	// Already-stored blobs (including pre-existing legacy blobs) must remain readable via HEAD and GET.
	legacy := []byte("legacy stored receipt")
	legacyBlob, err := store.PutLinkedBlobContext(context.Background(), blobRoot(cfg), legacy, "image/png", "old.png", cfg.BlobMaxBytes, user.ID, "w1")
	if err != nil {
		t.Fatalf("seed legacy blob: %v", err)
	}
	req = httptest.NewRequest(http.MethodHead, "/v1/blobs/"+legacyBlob.Hash+"?workspaceId=w1", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("HEAD legacy blob = %d content-type %q", rr.Code, rr.Header().Get("Content-Type"))
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/blobs/"+legacyBlob.Hash+"?workspaceId=w1", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !bytes.Equal(rr.Body.Bytes(), legacy) {
		t.Fatalf("GET legacy blob = %d body %q", rr.Code, rr.Body.String())
	}
}
