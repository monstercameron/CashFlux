// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
)

func TestDeleteCloudCopyRPCDeletesV2AndV1OrFailsLoudly(t *testing.T) {
	t.Run("deletes v2 then v1", func(t *testing.T) {
		var calls []string
		err := deleteCloudCopyRPC(context.Background(), "ws-1", "dev-1", func(_ context.Context, method string, req any, _ any) error {
			calls = append(calls, method)
			switch method {
			case backendrpc.MethodBlobSyncDelete:
				r, ok := req.(backendrpc.BlobSyncDeleteWorkspaceRequest)
				if !ok || r.Workspace != "ws-1" {
					t.Fatalf("unexpected v2 delete req: %#v", req)
				}
			case backendrpc.MethodSyncDeleteWorkspace:
				r, ok := req.(backendrpc.DeleteWorkspaceRequest)
				if !ok || r.ID != "ws-1" || r.DeviceID != "dev-1" {
					t.Fatalf("unexpected v1 delete req: %#v", req)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{backendrpc.MethodBlobSyncDelete, backendrpc.MethodSyncDeleteWorkspace}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls=%v, want %v", calls, want)
		}
	})

	t.Run("v2 error fails without calling v1", func(t *testing.T) {
		var calls []string
		boom := &rpcprotocol.Error{Code: "Internal", Message: "boom"}
		err := deleteCloudCopyRPC(context.Background(), "ws-1", "dev-1", func(_ context.Context, method string, _ any, _ any) error {
			calls = append(calls, method)
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("err=%v, want wrapping %v", err, boom)
		}
		want := []string{backendrpc.MethodBlobSyncDelete}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls=%v, want %v", calls, want)
		}
	})

	t.Run("v2 Unimplemented falls back to v1", func(t *testing.T) {
		var calls []string
		err := deleteCloudCopyRPC(context.Background(), "ws-1", "dev-1", func(_ context.Context, method string, _ any, _ any) error {
			calls = append(calls, method)
			if method == backendrpc.MethodBlobSyncDelete {
				return &rpcprotocol.Error{Code: "Unimplemented", Message: "not supported"}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{backendrpc.MethodBlobSyncDelete, backendrpc.MethodSyncDeleteWorkspace}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls=%v, want %v", calls, want)
		}
	})

	t.Run("v2 Unimplemented and v1 failure returns error", func(t *testing.T) {
		v1Err := &rpcprotocol.Error{Code: "Unavailable", Message: "offline"}
		err := deleteCloudCopyRPC(context.Background(), "ws-1", "dev-1", func(_ context.Context, method string, _ any, _ any) error {
			if method == backendrpc.MethodBlobSyncDelete {
				return &rpcprotocol.Error{Code: "unimplemented", Message: "old server"}
			}
			return v1Err
		})
		if !errors.Is(err, v1Err) {
			t.Fatalf("err=%v, want wrapping %v", err, v1Err)
		}
	})

	t.Run("v2 success and v1 failure returns error", func(t *testing.T) {
		v1Err := errors.New("network dropped")
		err := deleteCloudCopyRPC(context.Background(), "ws-1", "dev-1", func(_ context.Context, method string, _ any, _ any) error {
			if method == backendrpc.MethodSyncDeleteWorkspace {
				return v1Err
			}
			return nil
		})
		if !errors.Is(err, v1Err) {
			t.Fatalf("err=%v, want wrapping %v", err, v1Err)
		}
	})
}
