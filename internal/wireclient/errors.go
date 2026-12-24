// SPDX-License-Identifier: MIT

// Package wireclient holds the transport, SSE decoding, and error-classification
// helpers shared by CashFlux's typed Werks/Wire RPC clients (syncrpc, authrpc).
package wireclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// CodeUnsealedData is the canonical RPC error code returned when a write call
// carries an empty blob or bytes that are not a sealed envelope.
const CodeUnsealedData = "unsealed_data"

// Sentinel errors returned by typed RPC clients so callers can distinguish
// failure modes with errors.Is without parsing status text.
var (
	// ErrUnauthenticated indicates a missing, malformed, expired, or unknown credential (HTTP 401).
	ErrUnauthenticated = errors.New("wireclient: not signed in")
	// ErrForbidden indicates the caller is not allowed to perform the operation (HTTP 403).
	ErrForbidden = errors.New("wireclient: not allowed")
	// ErrNotFound indicates the requested procedure or resource does not exist (HTTP 404).
	ErrNotFound = errors.New("wireclient: not found")
	// ErrTooLarge indicates the request or payload exceeded the server limit (HTTP 413).
	ErrTooLarge = errors.New("wireclient: payload too large")
	// ErrStorageQuota indicates the account's storage quota was exceeded (HTTP 507).
	ErrStorageQuota = errors.New("wireclient: storage quota exceeded")
	// ErrRateLimited indicates the server throttled the request (HTTP 429).
	ErrRateLimited = errors.New("wireclient: rate limited")
	// ErrPreconditionFailed indicates a conflict or failed precondition (HTTP 409 or 412).
	ErrPreconditionFailed = errors.New("wireclient: precondition failed")
	// ErrUnavailable indicates the server or a required dependency is unavailable (HTTP 503).
	ErrUnavailable = errors.New("wireclient: service unavailable")
	// ErrUnimplemented indicates the endpoint is disabled or not implemented (HTTP 501).
	ErrUnimplemented = errors.New("wireclient: not implemented")
	// ErrUnsealedData indicates the server rejected a write carrying unsealed or empty data.
	ErrUnsealedData = errors.New("wireclient: server refused unsealed data")
	// ErrStreamLost indicates that a stream broke off without an explicit end event.
	ErrStreamLost = errors.New("wireclient: the stream broke off")
)

// ClassifyError maps RPC status errors and network failures into sentinel
// errors while preserving context cancellation and deadlines verbatim. When a
// network error occurs and offlineErr is non-nil, the returned error wraps
// offlineErr.
func ClassifyError(ctx context.Context, err error, offlineErr error) error {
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
		return ClassifyStatusError(se)
	}
	if offlineErr != nil && IsNetworkError(err) {
		return fmt.Errorf("%w: %w", offlineErr, err)
	}
	return err
}

// ClassifyStatusError maps an *rpc.StatusError into one of the package
// sentinel errors based on its code and HTTP status.
func ClassifyStatusError(se *rpc.StatusError) error {
	if se == nil {
		return nil
	}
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
	case http.StatusInsufficientStorage:
		return fmt.Errorf("%w: %w", ErrStorageQuota, se)
	case http.StatusTooManyRequests:
		return fmt.Errorf("%w: %w", ErrRateLimited, se)
	case http.StatusConflict, http.StatusPreconditionFailed:
		return fmt.Errorf("%w: %w", ErrPreconditionFailed, se)
	case http.StatusNotImplemented:
		return fmt.Errorf("%w: %w", ErrUnimplemented, se)
	case http.StatusServiceUnavailable:
		return fmt.Errorf("%w: %w", ErrUnavailable, se)
	default:
		return se
	}
}

// IsNetworkError reports whether err represents a transport or connectivity
// failure on either native Go or js/wasm.
func IsNetworkError(err error) bool {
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
