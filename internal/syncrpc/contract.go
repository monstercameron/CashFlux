// SPDX-License-Identifier: MIT

// Package syncrpc defines the shared blind-sync RPC contract and client for
// CashFlux's v2 BlobSync transport. Both the native server and the WebAssembly
// browser client import this package directly with no generated code.
package syncrpc

import (
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/wireclient"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// Procedure names registered on Registry and served under /_fw/rpc/<name>.
// Dot-separated names match the Werks procedure-name grammar while keeping a
// direct one-to-one mapping to cashflux.v2.BlobSync methods.
const (
	ProcAppendChanges   = "cashflux.v2.BlobSync.AppendChanges"
	ProcListChanges     = "cashflux.v2.BlobSync.ListChanges"
	ProcPutSnapshot     = "cashflux.v2.BlobSync.PutSnapshot"
	ProcGetSnapshot     = "cashflux.v2.BlobSync.GetSnapshot"
	ProcWatch           = "cashflux.v2.BlobSync.Watch"
	ProcGetKeyring      = "cashflux.v2.BlobSync.GetKeyring"
	ProcPutKeyring      = "cashflux.v2.BlobSync.PutKeyring"
	ProcDeleteWorkspace = "cashflux.v2.BlobSync.DeleteWorkspace"
	ProcCreatePairing   = "cashflux.v2.BlobSync.CreatePairing"
	ProcClaimPairing    = "cashflux.v2.BlobSync.ClaimPairing"
	ProcListWorkspaces  = "cashflux.v2.BlobSync.ListWorkspaces"
	ProcPutWorkspace    = "cashflux.v2.BlobSync.PutWorkspace"
	ProcResealWorkspace = "cashflux.v2.BlobSync.ResealWorkspace"
)

// CodeUnsealedData is the canonical RPC error code returned when a write call
// carries an empty blob or bytes that are not a cryptobox envelope.
const CodeUnsealedData = wireclient.CodeUnsealedData

// Sealed payload ceilings matching the server defaults in internal/server/config.go.
// JSON encodes []byte fields with standard base64, expanding raw sealed bytes
// to ceil(n/3)*4 bytes (~33.3% larger). Every HTTP request body limit below is
// derived from Base64EncodedBytes plus explicit JSON framing overhead.
const (
	// MaxChangeBlobBytes is the default sealed byte limit for a single change blob (1 MiB).
	MaxChangeBlobBytes int64 = 1 << 20
	// MaxSnapshotBlobBytes is the default sealed byte limit for a snapshot blob (32 MiB).
	MaxSnapshotBlobBytes int64 = 32 << 20

	// appendEnvelopeOverheadBytes reserves space for JSON framing, workspace id,
	// optional expectedHead, and change/device id metadata in a batch append.
	appendEnvelopeOverheadBytes int64 = 256 << 10
	// snapshotEnvelopeOverheadBytes reserves space for JSON framing, workspace id,
	// and coversSeq in a PutSnapshot request.
	snapshotEnvelopeOverheadBytes int64 = 64 << 10

	// MaxListChangesBodyBytes bounds ListChanges JSON input (workspace, cursor, limit).
	MaxListChangesBodyBytes int64 = 64 << 10
	// MaxGetSnapshotBodyBytes bounds GetSnapshot JSON input (workspace).
	MaxGetSnapshotBodyBytes int64 = 16 << 10
	// MaxWatchBodyBytes bounds Watch JSON input (workspace, cursor).
	MaxWatchBodyBytes int64 = 16 << 10
	// MaxKeyringBlobBytes is the default byte limit for a keyring blob (1 MiB),
	// matching BlobSyncChangeMaxBytes and keyring.MaxKeyringSize.
	MaxKeyringBlobBytes int64 = 1 << 20
	// MaxPairingBlobBytes is the default sealed byte limit for a pairing envelope (64 KiB).
	MaxPairingBlobBytes int64 = 64 << 10
	// keyringEnvelopeOverheadBytes reserves space for JSON framing, workspace id,
	// and expectedVersion in PutKeyring.
	keyringEnvelopeOverheadBytes int64 = 64 << 10
	// pairingEnvelopeOverheadBytes reserves space for JSON framing, id, and
	// ttlSeconds in CreatePairing.
	pairingEnvelopeOverheadBytes int64 = 16 << 10
	// MaxGetKeyringBodyBytes bounds GetKeyring JSON input (workspace).
	MaxGetKeyringBodyBytes int64 = 16 << 10
	// MaxDeleteWorkspaceBodyBytes bounds DeleteWorkspace JSON input (workspace).
	MaxDeleteWorkspaceBodyBytes int64 = 16 << 10
	// MaxClaimPairingBodyBytes bounds ClaimPairing JSON input (pairing id).
	MaxClaimPairingBodyBytes int64 = 16 << 10
	// MaxWorkspaceLabelBytes is the ceiling for a sealed workspace label envelope.
	MaxWorkspaceLabelBytes int64 = 4 << 10
	// MaxListWorkspacesBodyBytes bounds ListWorkspaces JSON input (includeDeleted).
	MaxListWorkspacesBodyBytes int64 = 4 << 10
	// workspaceLabelOverheadBytes reserves space for JSON framing, id, deleted, and deviceId.
	workspaceLabelOverheadBytes int64 = 4 << 10
)

// Base64EncodedBytes returns the exact length of standard base64 encoding for
// n raw bytes: ceil(n/3) * 4. Non-positive values return 0.
func Base64EncodedBytes(n int64) int64 {
	return wireclient.Base64EncodedBytes(n)
}

// MaxAppendBodyBytes is the HTTP body limit for AppendChanges. Conditional
// snapshot appends (req.Snapshot == true) carry a single blob up to
// MaxSnapshotBlobBytes, so the limit accommodates its base64 form plus framing.
var MaxAppendBodyBytes = Base64EncodedBytes(MaxSnapshotBlobBytes) + appendEnvelopeOverheadBytes

// MaxPutSnapshotBodyBytes is the HTTP body limit for PutSnapshot, derived from
// the base64-encoded size of MaxSnapshotBlobBytes plus JSON framing overhead.
var MaxPutSnapshotBodyBytes = Base64EncodedBytes(MaxSnapshotBlobBytes) + snapshotEnvelopeOverheadBytes

// MaxPutKeyringBodyBytes is the HTTP body limit for PutKeyring, derived from
// the base64-encoded size of MaxKeyringBlobBytes plus JSON framing overhead.
var MaxPutKeyringBodyBytes = Base64EncodedBytes(MaxKeyringBlobBytes) + keyringEnvelopeOverheadBytes

// MaxCreatePairingBodyBytes is the HTTP body limit for CreatePairing, derived
// from the base64-encoded size of MaxPairingBlobBytes plus JSON framing overhead.
var MaxCreatePairingBodyBytes = Base64EncodedBytes(MaxPairingBlobBytes) + pairingEnvelopeOverheadBytes

// MaxPutWorkspaceBodyBytes is the HTTP body limit for PutWorkspace, derived
// from the base64-encoded size of MaxWorkspaceLabelBytes plus JSON framing overhead.
var MaxPutWorkspaceBodyBytes = Base64EncodedBytes(MaxWorkspaceLabelBytes) + workspaceLabelOverheadBytes

// MaxResealChangesBytes is how much the changes of one ResealWorkspace may have together. A device hands in the
// newest that fit, and the rest is in the snapshot.
const MaxResealChangesBytes int64 = 8 << 20

// MaxResealBodyBytes is the HTTP body limit for ResealWorkspace: a snapshot, the changes and their framing.
var MaxResealBodyBytes = Base64EncodedBytes(MaxSnapshotBlobBytes+MaxResealChangesBytes) + appendEnvelopeOverheadBytes

// Registry is the single shared RPC contract registry for blind sync.
// Servers bind it privately via wire.WithRegistry; clients call the typed
// procedures below directly. Neither mutates Registry after initialization.
var Registry = rpc.NewRegistry()

// AppendChanges appends one batch of sealed change envelopes to a workspace log.
var AppendChanges = rpc.Action[backendrpc.AppendChangesRequest, backendrpc.AppendChangesResponse](
	Registry,
	ProcAppendChanges,
	rpc.WithMaxBodyBytes(MaxAppendBodyBytes),
)

// PutSnapshot stores a sealed workspace snapshot covering a log sequence.
var PutSnapshot = rpc.Action[backendrpc.PutSnapshotRequest, backendrpc.PutSnapshotResponse](
	Registry,
	ProcPutSnapshot,
	rpc.WithMaxBodyBytes(MaxPutSnapshotBodyBytes),
)

// ListChanges reads a page of sealed changes after a sequence cursor.
// AllowGET is intentionally omitted so calls always use POST, keeping workspace
// identifiers and cursors out of URLs and preventing browser or proxy caching.
var ListChanges = rpc.Query[backendrpc.ListChangesRequest, backendrpc.ListChangesResponse](
	Registry,
	ProcListChanges,
	rpc.WithMaxBodyBytes(MaxListChangesBodyBytes),
	rpc.WithNoDedup(),
)

// GetSnapshot fetches the newest sealed snapshot for a workspace.
// AllowGET is intentionally omitted so calls always use POST and are never
// cached by browsers or proxies.
var GetSnapshot = rpc.Query[backendrpc.GetSnapshotRequest, backendrpc.GetSnapshotResponse](
	Registry,
	ProcGetSnapshot,
	rpc.WithMaxBodyBytes(MaxGetSnapshotBodyBytes),
	rpc.WithNoDedup(),
)

// Watch subscribes to workspace head-advance events (workspace id and head
// number only). It carries authentication in the Authorization header, never
// in the URL.
var Watch = rpc.Stream[backendrpc.WatchRequest, backendrpc.WatchEvent](
	Registry,
	ProcWatch,
	rpc.WithMaxBodyBytes(MaxWatchBodyBytes),
)

// GetKeyring fetches a workspace's v2 keyring blob. AllowGET is omitted so
// calls always use POST and are never cached.
var GetKeyring = rpc.Query[backendrpc.GetKeyringRequest, backendrpc.GetKeyringResponse](
	Registry,
	ProcGetKeyring,
	rpc.WithMaxBodyBytes(MaxGetKeyringBodyBytes),
	rpc.WithNoDedup(),
)

// PutKeyring conditionally replaces a workspace's v2 keyring blob using its
// expected version (compare-and-swap).
var PutKeyring = rpc.Action[backendrpc.PutKeyringRequest, backendrpc.PutKeyringResponse](
	Registry,
	ProcPutKeyring,
	rpc.WithMaxBodyBytes(MaxPutKeyringBodyBytes),
)

// DeleteWorkspace tombstones a workspace log so subsequent writes are refused.
var DeleteWorkspace = rpc.Action[backendrpc.BlobSyncDeleteWorkspaceRequest, backendrpc.BlobSyncDeleteWorkspaceResponse](
	Registry,
	ProcDeleteWorkspace,
	rpc.WithMaxBodyBytes(MaxDeleteWorkspaceBodyBytes),
)

// CreatePairing stores a sealed pairing envelope with a bounded lifetime.
var CreatePairing = rpc.Action[backendrpc.CreatePairingRequest, backendrpc.CreatePairingResponse](
	Registry,
	ProcCreatePairing,
	rpc.WithMaxBodyBytes(MaxCreatePairingBodyBytes),
)

// ClaimPairing consumes a pairing envelope belonging to the authenticated account.
var ClaimPairing = rpc.Action[backendrpc.ClaimPairingRequest, backendrpc.ClaimPairingResponse](
	Registry,
	ProcClaimPairing,
	rpc.WithMaxBodyBytes(MaxClaimPairingBodyBytes),
)

// ListWorkspaces lists the authenticated caller's workspaces with sealed labels.
// Legacy rows without a sealed label carry their previous readable name in OldName.
// AllowGET is omitted so calls always use POST and are never cached.
var ListWorkspaces = rpc.Query[backendrpc.ListSealedWorkspacesRequest, backendrpc.ListSealedWorkspacesResponse](
	Registry,
	ProcListWorkspaces,
	rpc.WithMaxBodyBytes(MaxListWorkspacesBodyBytes),
	rpc.WithNoDedup(),
)

// PutWorkspace creates or updates a workspace using a sealed label envelope only.
var PutWorkspace = rpc.Action[backendrpc.PutSealedWorkspaceRequest, backendrpc.PutSealedWorkspaceResponse](
	Registry,
	ProcPutWorkspace,
	rpc.WithMaxBodyBytes(MaxPutWorkspaceBodyBytes),
)

// ResealWorkspace replaces everything of a workspace with the same sealed with another passcode.
var ResealWorkspace = rpc.Action[backendrpc.ResealWorkspaceRequest, backendrpc.ResealWorkspaceResponse](
	Registry,
	ProcResealWorkspace,
	rpc.WithMaxBodyBytes(MaxResealBodyBytes),
)
