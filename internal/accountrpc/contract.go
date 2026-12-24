// SPDX-License-Identifier: MIT

// Package accountrpc defines the shared RPC contract and client for CashFlux's
// AIService, BillingService, own-account export/delete, and device pairing-code
// minting over GoWebFrameWire. Both the native server and the WebAssembly
// browser client import this package directly with no generated code.
package accountrpc

import (
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// Procedure names registered on Registry and served under /_fw/rpc/<name>.
const (
	ProcAISetKey       = "cashflux.v1.AIService.SetKey"
	ProcAIListModels   = "cashflux.v1.AIService.ListModels"
	ProcAIChat         = "cashflux.v1.AIService.Chat"
	ProcAIVision       = "cashflux.v1.AIService.Vision"
	ProcAIChatStream   = "cashflux.v1.AIService.ChatStream"
	ProcAIVisionStream = "cashflux.v1.AIService.VisionStream"

	ProcBillingCreateCheckoutSession = "cashflux.v1.BillingService.CreateCheckoutSession"
	ProcBillingCreatePortalSession   = "cashflux.v1.BillingService.CreatePortalSession"
	ProcBillingGetStatus             = "cashflux.v1.BillingService.GetBillingStatus"

	ProcAccountExport   = "cashflux.v1.AccountService.ExportAccount"
	ProcAccountDelete   = "cashflux.v1.AccountService.DeleteAccount"
	ProcMintPairingCode = "cashflux.v1.AccountService.MintPairingCode"
)

// IdempotencyKeyHeader passes an optional client idempotency key on billing
// checkout and portal calls, matching the HTTP routes.
const IdempotencyKeyHeader = "Idempotency-Key"

// Body limits keep non-image calls small while matching the existing vision
// image URL limit (4 MiB) plus prompt/schema/JSON framing overhead.
const (
	MaxAISetKeyBodyBytes     int64 = 4 << 10
	MaxAIListModelsBodyBytes int64 = 1 << 10
	MaxAIChatBodyBytes       int64 = 4 << 20
	MaxAIVisionBodyBytes     int64 = 5 << 20
	MaxBillingBodyBytes      int64 = 4 << 10
	MaxAccountBodyBytes      int64 = 4 << 10
)

// Registry holds the AIService, BillingService, own-account, and pairing-code
// procedures bound by Wire.
var Registry = rpc.NewRegistry()

// AISetKey stores, replaces, or removes (empty key) the caller's provider key.
var AISetKey = rpc.Action[backendrpc.SetKeyRequest, backendrpc.SetKeyResponse](
	Registry, ProcAISetKey, rpc.WithMaxBodyBytes(MaxAISetKeyBodyBytes),
)

// AIListModels returns allowed/available models for the caller.
var AIListModels = rpc.Query[backendrpc.ListModelsRequest, backendrpc.ListModelsResponse](
	Registry, ProcAIListModels, rpc.WithMaxBodyBytes(MaxAIListModelsBodyBytes), rpc.WithNoDedup(),
)

// AIChat executes a single chat completion through the server AI proxy.
var AIChat = rpc.Action[backendrpc.ChatRequest, backendrpc.Completion](
	Registry, ProcAIChat, rpc.WithMaxBodyBytes(MaxAIChatBodyBytes),
)

// AIVision executes a single vision completion through the server AI proxy.
var AIVision = rpc.Action[backendrpc.VisionRequest, backendrpc.Completion](
	Registry, ProcAIVision, rpc.WithMaxBodyBytes(MaxAIVisionBodyBytes),
)

// AIChatStream streams chat completion fragments ending with a Done chunk.
var AIChatStream = rpc.Stream[backendrpc.ChatRequest, backendrpc.CompletionChunk](
	Registry, ProcAIChatStream, rpc.WithMaxBodyBytes(MaxAIChatBodyBytes),
)

// AIVisionStream streams a vision completion ending with a Done chunk.
var AIVisionStream = rpc.Stream[backendrpc.VisionRequest, backendrpc.CompletionChunk](
	Registry, ProcAIVisionStream, rpc.WithMaxBodyBytes(MaxAIVisionBodyBytes),
)

// BillingCreateCheckoutSession starts a hosted checkout session for the caller.
var BillingCreateCheckoutSession = rpc.Action[backendrpc.CreateCheckoutSessionRequest, backendrpc.CreateCheckoutSessionResponse](
	Registry, ProcBillingCreateCheckoutSession, rpc.WithMaxBodyBytes(MaxBillingBodyBytes),
)

// BillingCreatePortalSession opens a provider billing portal session for the caller.
var BillingCreatePortalSession = rpc.Action[backendrpc.CreatePortalSessionRequest, backendrpc.CreatePortalSessionResponse](
	Registry, ProcBillingCreatePortalSession, rpc.WithMaxBodyBytes(MaxBillingBodyBytes),
)

// BillingGetStatus reports the caller's current subscription status.
var BillingGetStatus = rpc.Query[backendrpc.GetBillingStatusRequest, backendrpc.GetBillingStatusResponse](
	Registry, ProcBillingGetStatus, rpc.WithMaxBodyBytes(MaxBillingBodyBytes), rpc.WithNoDedup(),
)

// AccountExport returns the caller's own server-side account export bundle.
var AccountExport = rpc.Query[backendrpc.ExportAccountRequest, backendrpc.ExportAccountResponse](
	Registry, ProcAccountExport, rpc.WithMaxBodyBytes(MaxAccountBodyBytes), rpc.WithNoDedup(),
)

// AccountDelete permanently deletes the caller's own account.
var AccountDelete = rpc.Action[backendrpc.DeleteOwnAccountRequest, backendrpc.DeleteOwnAccountResponse](
	Registry, ProcAccountDelete, rpc.WithMaxBodyBytes(MaxAccountBodyBytes),
)

// MintPairingCode creates a short-lived single-use device pairing code for the caller.
var MintPairingCode = rpc.Action[backendrpc.MintPairingCodeRequest, backendrpc.MintPairingCodeResponse](
	Registry, ProcMintPairingCode, rpc.WithMaxBodyBytes(MaxAccountBodyBytes),
)
