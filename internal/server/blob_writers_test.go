// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// countedBody says how much of an upload the server read.
type countedBody struct {
	io.Reader
	read int
}

func (b *countedBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.read += n
	return n, err
}

// A file goes into a workspace that is there, from somebody who may write in it, by either way in.
func TestWhoUploadsFiles(t *testing.T) {
	data := sealTestBlob(t, []byte("a receipt"))
	hash := hashOf(data)
	for _, test := range []struct {
		name, role string
		deleted    bool
		http       int
		grpc       codes.Code
	}{
		{"a member", RoleMember, false, http.StatusOK, codes.OK},
		{"an owner", RoleOwner, false, http.StatusOK, codes.OK},
		{"a viewer", RoleViewer, false, http.StatusForbidden, codes.PermissionDenied},
		{"a member, deleted workspace", RoleMember, true, http.StatusPreconditionFailed, codes.FailedPrecondition},
		{"a viewer, deleted workspace", RoleViewer, true, http.StatusForbidden, codes.PermissionDenied},
	} {
		t.Run(test.name, func(t *testing.T) {
			prepare := func() (*Store, Config) {
				store := openTestStore(t)
				seedTestWorkspace(t, store, "u1", "home")
				if err := store.SetUserRole("u1", test.role); err != nil {
					t.Fatal(err)
				}
				if test.deleted {
					if ok, err := store.SoftDeleteWorkspace("u1", "home", time.Now().UTC(), "device"); err != nil || !ok {
						t.Fatalf("delete the workspace: %v, %v", ok, err)
					}
				}
				return store, Config{AuthMode: "oauth", SessionKey: "blob-writers-test-key", DataDir: t.TempDir(), Metrics: NewMetrics()}
			}
			linked := func(store *Store) bool {
				ok, err := store.UserWorkspaceBlob("u1", "home", hash)
				if err != nil {
					t.Fatal(err)
				}
				return ok
			}

			store, cfg := prepare()
			token, err := issueSessionToken(cfg, "u1", "access", sessionAccessTTL, time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			body := &countedBody{Reader: bytes.NewReader(data)}
			req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+hash+"?workspaceId=home", body)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "text/plain")
			w := httptest.NewRecorder()
			NewMux(cfg, store).ServeHTTP(w, req)
			if w.Code != test.http {
				t.Errorf("over HTTP: %d %s, want %d", w.Code, w.Body, test.http)
			}
			if test.http != http.StatusOK && body.read != 0 {
				t.Errorf("a refused upload was read, %d bytes", body.read)
			}
			if linked(store) != (test.http == http.StatusOK) {
				t.Error("over HTTP: the file is in the workspace, or missing from it")
			}

			store, cfg = prepare()
			stream := &fakeUploadStream{ctx: uploadCtx("u1"), in: chunkedUpload(hash, "home", int64(len(data)), "text/plain", data, 4)}
			if err := newBlobService(store, cfg).UploadBlob(stream); status.Code(err) != test.grpc {
				t.Errorf("over gRPC: %v, want %v", err, test.grpc)
			}
			if linked(store) != (test.grpc == codes.OK) {
				t.Error("over gRPC: the file is in the workspace, or missing from it")
			}
		})
	}
}
