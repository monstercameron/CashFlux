// SPDX-License-Identifier: MIT

package syncrpc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// Sentinel errors returned by Client so callers can distinguish failure modes
// with errors.Is without parsing status text.
var (
	// ErrUnauthenticated indicates a missing, malformed, expired, or unknown token (HTTP 401).
	ErrUnauthenticated = errors.New("syncrpc: not signed in")
	// ErrForbidden indicates the caller is not allowed to perform the operation (HTTP 403).
	ErrForbidden = errors.New("syncrpc: not allowed")
	// ErrNotFound indicates the requested procedure or resource does not exist (HTTP 404).
	ErrNotFound = errors.New("syncrpc: not found")
	// ErrTooLarge indicates the request or payload exceeded the server limit (HTTP 413).
	ErrTooLarge = errors.New("syncrpc: payload too large")
	// ErrRateLimited indicates the server throttled the request (HTTP 429).
	ErrRateLimited = errors.New("syncrpc: rate limited")
	// ErrPreconditionFailed indicates a conflict or failed precondition (HTTP 409 or 412).
	ErrPreconditionFailed = errors.New("syncrpc: precondition failed")
	// ErrUnavailable indicates the server or a required dependency is unavailable (HTTP 503).
	ErrUnavailable = errors.New("syncrpc: service unavailable")
	// ErrUnsealedData indicates the server rejected a write carrying unsealed or empty data.
	ErrUnsealedData = errors.New("syncrpc: server refused unsealed data")
	// ErrStreamLost indicates that a stream broke off without a word from the server.
	ErrStreamLost = errors.New("syncrpc: the stream broke off")
	// ErrOffline aliases syncengine.ErrOffline so syncengine classifies network
	// failures directly as PhaseOffline.
	ErrOffline = syncengine.ErrOffline
)

// classifyError maps RPC status errors and network failures into exported
// sentinel errors while preserving context cancellation and deadlines verbatim.
func classifyError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx != nil && ctx.Err() != nil {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var se *rpc.StatusError
	if errors.As(err, &se) && se != nil {
		return classifyStatusError(se)
	}
	if isNetworkError(err) {
		return fmt.Errorf("%w: %w", ErrOffline, err)
	}
	return err
}

func classifyStatusError(se *rpc.StatusError) error {
	if se.Code == CodeUnsealedData {
		return fmt.Errorf("%w: %w", ErrUnsealedData, se)
	}
	switch se.Status {
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: %w", ErrUnauthenticated, se)
	case http.StatusForbidden:
		return fmt.Errorf("%w: %w", ErrForbidden, se)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %w", ErrNotFound, se)
	case http.StatusRequestEntityTooLarge:
		return fmt.Errorf("%w: %w", ErrTooLarge, se)
	case http.StatusTooManyRequests:
		return fmt.Errorf("%w: %w", ErrRateLimited, se)
	case http.StatusConflict, http.StatusPreconditionFailed:
		return fmt.Errorf("%w: %w", ErrPreconditionFailed, se)
	case http.StatusServiceUnavailable:
		return fmt.Errorf("%w: %w", ErrUnavailable, se)
	default:
		return se
	}
}

func isNetworkError(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	// On js/wasm, Werks fetch rejections arrive as plain errcode errors without
	// wrapping net.Error or *url.Error.
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{
		"failed to fetch",
		"networkerror",
		"network request failed",
		"load failed",
		"connection refused",
		"no such host",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}
