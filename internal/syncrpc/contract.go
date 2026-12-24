// SPDX-License-Identifier: MIT

// Package syncrpc defines the shared blind-sync RPC contract and client for
// CashFlux's v2 BlobSync transport. Both the native server and the WebAssembly
// browser client import this package directly with no generated code.
package syncrpc

import (
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// Procedure names registered on Registry and served under /_fw/rpc/<name>.
// Dot-separated names match the Werks procedure-name grammar while keeping a
// direct one-to-one mapping to cashflux.v2.BlobSync methods.
const (
	ProcAppendChanges = "cashflux.v2.BlobSync.AppendChanges"
	ProcListChanges   = "cashflux.v2.BlobSync.ListChanges"
	ProcPutSnapshot   = "cashflux.v2.BlobSync.PutSnapshot"
	ProcGetSnapshot   = "cashflux.v2.BlobSync.GetSnapshot"
)

// CodeUnsealedData is the canonical RPC error code returned when a write call
// carries an empty blob or bytes that are not a cryptobox envelope.
const CodeUnsealedData = "unsealed_data"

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
)

// Base64EncodedBytes returns the exact length of standard base64 encoding for
// n raw bytes: ceil(n/3) * 4. Non-positive values return 0.
func Base64EncodedBytes(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return ((n + 2) / 3) * 4
}

// MaxAppendBodyBytes is the HTTP body limit for AppendChanges. Conditional
// snapshot appends (req.Snapshot == true) carry a single blob up to
// MaxSnapshotBlobBytes, so the limit accommodates its base64 form plus framing.
var MaxAppendBodyBytes = Base64EncodedBytes(MaxSnapshotBlobBytes) + appendEnvelopeOverheadBytes

// MaxPutSnapshotBodyBytes is the HTTP body limit for PutSnapshot, derived from
// the base64-encoded size of MaxSnapshotBlobBytes plus JSON framing overhead.
var MaxPutSnapshotBodyBytes = Base64EncodedBytes(MaxSnapshotBlobBytes) + snapshotEnvelopeOverheadBytes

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
