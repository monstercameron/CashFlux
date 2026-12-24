// SPDX-License-Identifier: MIT

package backendrpc

import (
	"os"
	"strings"
	"testing"

	backendrpcpb "github.com/monstercameron/CashFlux/internal/backendrpc/pb/cashflux/v1"
)

func TestProtoContractCoversBackendRPCMethods(t *testing.T) {
	data, err := os.ReadFile("../../proto/cashflux/v1/cashflux.proto")
	if err != nil {
		t.Fatalf("read backend proto: %v", err)
	}
	proto := string(data)
	for _, want := range []string{
		"service SyncService",
		"rpc ListWorkspaces",
		"rpc GetWorkspace",
		"rpc PutWorkspace",
		"rpc DeleteWorkspace",
		"rpc WatchWorkspaces",
		"service AIService",
		"rpc SetKey",
		"rpc ListModels",
		"rpc Chat",
		"rpc Vision",
		"rpc ChatStream",
		"rpc VisionStream",
		"service AuthService",
		"rpc Enroll",
		"rpc RedeemPairingCode",
		"rpc Register",
		"rpc Login",
		"rpc ResetPassword",
		"rpc RefreshToken",
		"rpc Logout",
		"rpc ListDevices",
		"rpc RevokeDevice",
		"service AccountService",
		"rpc GetEntitlement",
		"service BillingService",
		"rpc CreateCheckoutSession",
		"service BlobService",
		"rpc UploadBlob",
		"rpc DownloadBlob",
	} {
		if !strings.Contains(proto, want) {
			t.Fatalf("backend proto missing %q", want)
		}
	}
}

func TestProtoContractKeepsDatasetOpaque(t *testing.T) {
	data, err := os.ReadFile("../../proto/cashflux/v1/cashflux.proto")
	if err != nil {
		t.Fatalf("read backend proto: %v", err)
	}
	proto := string(data)
	for _, want := range []string{
		"message DatasetEnvelope",
		"bytes gzipped_json = 2;",
		"message BlobRef",
		"bytes dataset = 2;",
	} {
		if !strings.Contains(proto, want) {
			t.Fatalf("backend proto missing %q", want)
		}
	}
	for _, entity := range []string{
		"message Account",
		"message Transaction",
		"message Budget",
		"message Document",
	} {
		if strings.Contains(proto, entity) {
			t.Fatalf("backend proto should not re-model client entity %q", entity)
		}
	}
}

func TestGeneratedProtoMethodNamesMatchBridgeConstants(t *testing.T) {
	for _, tc := range []struct {
		name      string
		manual    string
		generated string
	}{
		{name: "sync list", manual: MethodSyncListWorkspaces, generated: backendrpcpb.SyncService_ListWorkspaces_FullMethodName},
		{name: "sync get", manual: MethodSyncGetWorkspace, generated: backendrpcpb.SyncService_GetWorkspace_FullMethodName},
		{name: "sync put", manual: MethodSyncPutWorkspace, generated: backendrpcpb.SyncService_PutWorkspace_FullMethodName},
		{name: "sync delete", manual: MethodSyncDeleteWorkspace, generated: backendrpcpb.SyncService_DeleteWorkspace_FullMethodName},
		{name: "sync watch", manual: MethodSyncWatchWorkspaces, generated: backendrpcpb.SyncService_WatchWorkspaces_FullMethodName},
		{name: "ai set key", manual: MethodAISetKey, generated: backendrpcpb.AIService_SetKey_FullMethodName},
		{name: "ai list models", manual: MethodAIListModels, generated: backendrpcpb.AIService_ListModels_FullMethodName},
		{name: "ai chat", manual: MethodAIChat, generated: backendrpcpb.AIService_Chat_FullMethodName},
		{name: "ai vision", manual: MethodAIVision, generated: backendrpcpb.AIService_Vision_FullMethodName},
		{name: "ai chat stream", manual: MethodAIChatStream, generated: backendrpcpb.AIService_ChatStream_FullMethodName},
		{name: "ai vision stream", manual: MethodAIVisionStream, generated: backendrpcpb.AIService_VisionStream_FullMethodName},
		{name: "auth enroll", manual: MethodAuthEnroll, generated: backendrpcpb.AuthService_Enroll_FullMethodName},
		{name: "auth redeem pairing code", manual: MethodAuthRedeemPairingCode, generated: backendrpcpb.AuthService_RedeemPairingCode_FullMethodName},
		{name: "auth register", manual: MethodAuthRegister, generated: backendrpcpb.AuthService_Register_FullMethodName},
		{name: "auth login", manual: MethodAuthLogin, generated: backendrpcpb.AuthService_Login_FullMethodName},
		{name: "auth reset password", manual: MethodAuthResetPassword, generated: backendrpcpb.AuthService_ResetPassword_FullMethodName},
		{name: "auth refresh token", manual: MethodAuthRefreshToken, generated: backendrpcpb.AuthService_RefreshToken_FullMethodName},
		{name: "auth logout", manual: MethodAuthLogout, generated: backendrpcpb.AuthService_Logout_FullMethodName},
		{name: "auth list devices", manual: MethodAuthListDevices, generated: backendrpcpb.AuthService_ListDevices_FullMethodName},
		{name: "auth revoke device", manual: MethodAuthRevokeDevice, generated: backendrpcpb.AuthService_RevokeDevice_FullMethodName},
		{name: "account get entitlement", manual: MethodAccountGetEntitlement, generated: backendrpcpb.AccountService_GetEntitlement_FullMethodName},
		{name: "billing create checkout session", manual: MethodBillingCreateCheckoutSession, generated: backendrpcpb.BillingService_CreateCheckoutSession_FullMethodName},
		{name: "blob upload", manual: MethodBlobUploadBlob, generated: backendrpcpb.BlobService_UploadBlob_FullMethodName},
		{name: "blob download", manual: MethodBlobDownloadBlob, generated: backendrpcpb.BlobService_DownloadBlob_FullMethodName},
	} {
		if tc.manual != tc.generated {
			t.Fatalf("%s method = %q, generated %q", tc.name, tc.manual, tc.generated)
		}
	}
}

func TestJSONCodecIgnoresUnknownAndRejectsTrailingFields(t *testing.T) {
	codec := JSONCodec{}
	var req GetWorkspaceRequest
	if err := codec.Unmarshal([]byte(`{"id":"w1"}`), &req); err != nil {
		t.Fatalf("valid JSON decode: %v", err)
	}
	if req.ID != "w1" {
		t.Fatalf("decoded request = %+v", req)
	}
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{name: "trailing object", raw: `{"id":"w1"} {"id":"w2"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got GetWorkspaceRequest
			if err := codec.Unmarshal([]byte(tc.raw), &got); err == nil {
				t.Fatalf("Unmarshal(%s) succeeded, want error", tc.raw)
			}
		})
	}
	var future GetWorkspaceRequest
	if err := codec.Unmarshal([]byte(`{"id":"w2","futureField":true}`), &future); err != nil || future.ID != "w2" {
		t.Fatalf("unknown-field decode = %+v/%v, want id w2 and no error", future, err)
	}
}

func TestPutWorkspaceRequestTracksExplicitZeroBaseVersion(t *testing.T) {
	codec := JSONCodec{}
	var modern PutWorkspaceRequest
	if err := codec.Unmarshal([]byte(`{"workspace":{"id":"w1","name":"Home"},"baseVersion":0,"future":true}`), &modern); err != nil {
		t.Fatalf("decode modern request: %v", err)
	}
	if !modern.BaseVersionSet || modern.BaseVersion != 0 {
		t.Fatalf("modern base version = %d/%v, want explicit zero", modern.BaseVersion, modern.BaseVersionSet)
	}
	var legacy PutWorkspaceRequest
	if err := codec.Unmarshal([]byte(`{"workspace":{"id":"w1","name":"Home"}}`), &legacy); err != nil {
		t.Fatalf("decode legacy request: %v", err)
	}
	if legacy.BaseVersionSet {
		t.Fatal("legacy request without baseVersion marked as versioned")
	}
	encoded, err := codec.Marshal(PutWorkspaceRequest{Workspace: Workspace{ID: "w1", Name: "Home"}})
	if err != nil {
		t.Fatalf("marshal modern request: %v", err)
	}
	if !strings.Contains(string(encoded), `"baseVersion":0`) {
		t.Fatalf("zero baseVersion was omitted: %s", encoded)
	}
}

func TestAppendChangesRequestPreservesExplicitZeroExpectedHead(t *testing.T) {
	codec := JSONCodec{}
	var legacy AppendChangesRequest
	if err := codec.Unmarshal([]byte(`{"workspace":"w1","changes":[]}`), &legacy); err != nil {
		t.Fatalf("decode legacy AppendChangesRequest: %v", err)
	}
	if legacy.ExpectedHead != nil {
		t.Fatalf("legacy expectedHead = %v, want nil", *legacy.ExpectedHead)
	}
	zero := int64(0)
	encoded, err := codec.Marshal(AppendChangesRequest{Workspace: "w1", ExpectedHead: &zero})
	if err != nil {
		t.Fatalf("marshal zero expectedHead: %v", err)
	}
	if !strings.Contains(string(encoded), `"expectedHead":0`) {
		t.Fatalf("zero expectedHead was omitted: %s", encoded)
	}
	var decoded AppendChangesRequest
	if err := codec.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode zero expectedHead: %v", err)
	}
	if decoded.ExpectedHead == nil || *decoded.ExpectedHead != 0 {
		t.Fatalf("decoded expectedHead = %v, want non-nil 0", decoded.ExpectedHead)
	}
}
