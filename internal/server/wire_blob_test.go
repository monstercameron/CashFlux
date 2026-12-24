// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc/grpccodec"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
	"google.golang.org/grpc"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestBlobWireSealedRoundTripBetweenTwoDevicesAndBlindAtRest(t *testing.T) {
	cfg := Config{
		RegistrationOpen: true,
		BlobMaxBytes:     64 << 10,
		AppOrigin:        "*",
	}
	_, srv, st, dbPath := newAuthWireTestServer(t, cfg, timing{})
	ctx := context.Background()
	anon := authrpc.NewClient(srv.URL, nil)

	devA, err := anon.Register(ctx, backendrpc.RegisterRequest{
		Username: "blob-owner", Password: "correct-horse-battery", DeviceLabel: "Device A",
	})
	if err != nil {
		t.Fatal(err)
	}
	devB, err := anon.Login(ctx, backendrpc.LoginRequest{
		Username: "blob-owner", Password: "correct-horse-battery", DeviceLabel: "Device B",
	})
	if err != nil {
		t.Fatal(err)
	}
	userID := localUserID("blob-owner")
	if err := st.PutWorkspace(Workspace{ID: "ws-att", UserID: userID, Name: "Attachments", UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}

	clientA := authrpc.NewClient(srv.URL, func() string { return devA.AccessToken })
	clientB := authrpc.NewClient(srv.URL, func() string { return devB.AccessToken })

	const secretMarker = "ATTACHMENT_SECRET_RECEIPT_88421"
	enc := sealedBlob(t, secretMarker)
	// Seal using a real AES-GCM ciphertext so the marker is never inside the blob.
	c := newTestEnvelopeCipher(t)
	enc, err = c.Encrypt(ctx, []byte(secretMarker))
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256Hex(enc)

	up, err := clientA.UploadBlob(ctx, "ws-att", hash, enc)
	if err != nil || up.Hash != hash || up.Size != int64(len(enc)) {
		t.Fatalf("UploadBlob = (%+v, %v)", up, err)
	}
	got, err := clientB.DownloadBlob(ctx, backendrpc.DownloadBlobRequest{WorkspaceID: "ws-att", Hash: hash})
	if err != nil || !bytes.Equal(got, enc) {
		t.Fatalf("DownloadBlob len=%d err=%v, want %d", len(got), err, len(enc))
	}
	plain, err := c.Decrypt(ctx, got)
	if err != nil || string(plain) != secretMarker {
		t.Fatalf("Decrypt = (%q, %v)", plain, err)
	}

	// Scan DB and blob files on disk: readable marker must never appear.
	if err := st.CheckpointWAL(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dbPath, dbPath + "-wal"} {
		data, rErr := os.ReadFile(p)
		if os.IsNotExist(rErr) {
			continue
		}
		if rErr != nil {
			t.Fatal(rErr)
		}
		if bytes.Contains(data, []byte(secretMarker)) {
			t.Fatalf("database %s leaked attachment marker", filepath.Base(p))
		}
	}
	_ = filepath.WalkDir(blobRoot(cfg), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, rErr := os.ReadFile(path)
		if rErr != nil {
			return rErr
		}
		if bytes.Contains(data, []byte(secretMarker)) {
			t.Fatalf("blob file %s leaked attachment marker", path)
		}
		return nil
	})
	if !cryptobox.IsSealed(enc) {
		t.Fatal("encrypted attachment is not a sealed cryptobox envelope")
	}

	// Cross-transport: download over /grpc retrieves what was uploaded over Wire.
	conn, err := syncbridge.Dial(ctx, syncbridge.Config{ServerURL: srv.URL, Token: devB.AccessToken})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "DownloadBlob", ServerStreams: true}, backendrpc.MethodBlobDownloadBlob, grpccodec.CallOptions()...)
	if err != nil {
		t.Fatalf("/grpc NewStream DownloadBlob: %v", err)
	}
	if err := stream.SendMsg(backendrpc.DownloadBlobRequest{WorkspaceID: "ws-att", Hash: hash}); err != nil {
		t.Fatalf("/grpc SendMsg DownloadBlob: %v", err)
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatalf("/grpc CloseSend DownloadBlob: %v", err)
	}
	var grpcData []byte
	for {
		var ch backendrpc.DownloadBlobChunk
		if rErr := stream.RecvMsg(&ch); rErr != nil {
			break
		}
		grpcData = append(grpcData, ch.Data...)
	}
	if !bytes.Equal(grpcData, enc) {
		t.Fatalf("/grpc DownloadBlob len=%d, want %d", len(grpcData), len(enc))
	}
}

func TestBlobWireRefusesUnsealedAndEnforcesRulesAndLimits(t *testing.T) {
	cfg := Config{
		Billing:         true,
		SessionKey:      "0123456789abcdef0123456789abcdef",
		BlobMaxBytes:    512,
		StorageMaxBytes: 400,
		AppOrigin:       "https://app.example.test",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	now := time.Now().UTC()
	for _, id := range []string{"b-owner", "b-other", "b-viewer"} {
		seedTestWorkspace(t, st, id, "ws-"+id)
		if err := st.PutSubscription(Subscription{
			UserID: id, Provider: "stripe", ProviderCustomer: "c-" + id,
			ProviderSubscription: "s-" + id, Plan: "cloud", Status: "active",
			CurrentPeriodEnd: now.Add(time.Hour), UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetUserRole("b-viewer", RoleViewer); err != nil {
		t.Fatal(err)
	}

	ownerTok := mintTestSession(t, cfg, "b-owner", time.Minute)
	otherTok := mintTestSession(t, cfg, "b-other", time.Minute)
	viewerTok := mintTestSession(t, cfg, "b-viewer", time.Minute)
	owner := authrpc.NewClient(srv.URL, func() string { return ownerTok })
	other := authrpc.NewClient(srv.URL, func() string { return otherTok })
	viewer := authrpc.NewClient(srv.URL, func() string { return viewerTok })
	anon := authrpc.NewClient(srv.URL, nil)
	ctx := context.Background()

	// Preflight and foreign origin on UploadBlob and DownloadBlob.
	for _, proc := range []string{authrpc.ProcUploadBlob, authrpc.ProcDownloadBlob} {
		preReq, _ := http.NewRequest(http.MethodOptions, srv.URL+"/_fw/rpc/"+proc, nil)
		preReq.Header.Set("Origin", "https://app.example.test")
		preResp, err := http.DefaultClient.Do(preReq)
		if err != nil {
			t.Fatal(err)
		}
		preResp.Body.Close()
		if preResp.StatusCode != http.StatusNoContent {
			t.Fatalf("%s preflight = %d, want 204", proc, preResp.StatusCode)
		}
		forResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+proc, `{}`, "https://evil.example.test", ownerTok)
		forResp.Body.Close()
		if forResp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign origin = %d, want 403", proc, forResp.StatusCode)
		}
	}

	valid := sealedBlob(t, "ok")
	validHash := sha256Hex(valid)

	// Unsealed payloads refused to the last byte.
	for name, bad := range map[string][]byte{
		"empty":         nil,
		"plaintext":     []byte("receipt for rent $1200"),
		"json":          []byte(`{"amount":1200}`),
		"extra field":   []byte(strings.TrimSuffix(string(valid), "}") + `,"leak":"x"}`),
		"trailing byte": append(append([]byte(nil), valid...), ' '),
		"bad prefix":    append([]byte("BAD!"), valid[4:]...),
	} {
		if _, err := owner.UploadBlob(ctx, "ws-b-owner", sha256Hex(bad), bad); !errors.Is(err, authrpc.ErrUnsealedData) {
			t.Errorf("%s UploadBlob err = %v, want ErrUnsealedData", name, err)
		}
	}

	// Auth, viewer, hash mismatch, size limit, and quota checks.
	if _, err := anon.UploadBlob(ctx, "ws-b-owner", validHash, valid); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("anon UploadBlob = %v, want ErrUnauthenticated", err)
	}
	if _, err := viewer.UploadBlob(ctx, "ws-b-viewer", validHash, valid); !errors.Is(err, authrpc.ErrForbidden) {
		t.Fatalf("viewer UploadBlob = %v, want ErrForbidden", err)
	}
	if _, err := owner.UploadBlob(ctx, "ws-b-owner", strings.Repeat("0", 64), valid); err == nil || !strings.Contains(err.Error(), "invalid_argument") {
		t.Fatalf("hash mismatch UploadBlob = %v, want invalid_argument", err)
	}
	tooBig := sealedBlob(t, strings.Repeat("Z", 600))
	if _, err := owner.UploadBlob(ctx, "ws-b-owner", sha256Hex(tooBig), tooBig); !errors.Is(err, authrpc.ErrTooLarge) {
		t.Fatalf("oversized UploadBlob = %v, want ErrTooLarge", err)
	}

	// Valid upload succeeds; tenant isolation blocks other user; quota blocks exceeding StorageMaxBytes.
	if _, err := owner.UploadBlob(ctx, "ws-b-owner", validHash, valid); err != nil {
		t.Fatalf("valid UploadBlob: %v", err)
	}
	if _, err := other.DownloadBlob(ctx, backendrpc.DownloadBlobRequest{WorkspaceID: "ws-b-other", Hash: validHash}); !errors.Is(err, authrpc.ErrNotFound) {
		t.Fatalf("cross-tenant DownloadBlob = %v, want ErrNotFound", err)
	}
	if _, err := other.DownloadBlob(ctx, backendrpc.DownloadBlobRequest{WorkspaceID: "ws-b-owner", Hash: validHash}); !errors.Is(err, authrpc.ErrNotFound) {
		t.Fatalf("other user using owner workspace = %v, want ErrNotFound", err)
	}
	second := sealedBlob(t, strings.Repeat("Q", 250))
	if _, err := owner.UploadBlob(ctx, "ws-b-owner", sha256Hex(second), second); !errors.Is(err, authrpc.ErrStorageQuota) {
		t.Fatalf("over-quota UploadBlob = %v, want ErrStorageQuota", err)
	}
}
