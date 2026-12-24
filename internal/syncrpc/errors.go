// SPDX-License-Identifier: MIT

package syncrpc

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/wireclient"
)

// Sentinel errors returned by Client so callers can distinguish failure modes
// with errors.Is without parsing status text.
var (
	// ErrUnauthenticated indicates a missing, malformed, expired, or unknown token (HTTP 401).
	ErrUnauthenticated = wireclient.ErrUnauthenticated
	// ErrForbidden indicates the caller is not allowed to perform the operation (HTTP 403).
	ErrForbidden = wireclient.ErrForbidden
	// ErrNotFound indicates the requested procedure or resource does not exist (HTTP 404).
	ErrNotFound = wireclient.ErrNotFound
	// ErrTooLarge indicates the request or payload exceeded the server limit (HTTP 413).
	ErrTooLarge = wireclient.ErrTooLarge
	// ErrRateLimited indicates the server throttled the request (HTTP 429).
	ErrRateLimited = wireclient.ErrRateLimited
	// ErrPreconditionFailed indicates a conflict or failed precondition (HTTP 409 or 412).
	ErrPreconditionFailed = wireclient.ErrPreconditionFailed
	// ErrUnavailable indicates the server or a required dependency is unavailable (HTTP 503).
	ErrUnavailable = wireclient.ErrUnavailable
	// ErrUnsealedData indicates the server rejected a write carrying unsealed or empty data.
	ErrUnsealedData = wireclient.ErrUnsealedData
	// ErrStreamLost indicates that a stream broke off without a word from the server.
	ErrStreamLost = wireclient.ErrStreamLost
	// ErrOffline aliases syncengine.ErrOffline so syncengine classifies network
	// failures directly as PhaseOffline.
	ErrOffline = syncengine.ErrOffline
)

func classifyError(ctx context.Context, err error) error {
	return wireclient.ClassifyError(ctx, err, ErrOffline)
}
