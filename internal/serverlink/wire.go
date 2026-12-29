// SPDX-License-Identifier: MIT

package serverlink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"github.com/monstercameron/CashFlux/internal/wireclient"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// WireOption configures a Caller returned by Wire.
type WireOption func(*wireConfig)

type wireConfig struct {
	transport    http.RoundTripper
	deviceIDFn   func() string
	buildVersion string
	allowPlain   bool
}

// WithTransport sets the underlying HTTP RoundTripper used by Wire.
// On js/wasm, requests are still wrapped with stayHere so redirects fail and
// ambient cookies are omitted.
func WithTransport(rt http.RoundTripper) WireOption {
	return func(c *wireConfig) { c.transport = rt }
}

// WithDeviceID supplies the device identifier attached as X-CashFlux-Device-ID
// on RefreshToken calls.
func WithDeviceID(fn func() string) WireOption {
	return func(c *wireConfig) { c.deviceIDFn = fn }
}

// WithBuildVersion sets the X-FW-Build header sent on outgoing RPC calls.
func WithBuildVersion(v string) WireOption {
	return func(c *wireConfig) { c.buildVersion = strings.TrimSpace(v) }
}

// WithAllowPlain permits plain http:// non-loopback endpoints when the caller
// has already checked the user's explicit consent (for example via Link).
func WithAllowPlain(allow bool) WireOption {
	return func(c *wireConfig) { c.allowPlain = allow }
}

// Wire returns a Caller backed by GoWebFrameWire over internal/wireclient and
// the shared contracts of syncrpc, authrpc, and accountrpc. It works on both
// native Go and js/wasm. Methods not listed in the dispatch tables are refused
// locally and never leave the device.
func Wire(options ...WireOption) Caller {
	var cfg wireConfig
	for _, opt := range options {
		if opt != nil {
			opt(&cfg)
		}
	}
	rt := cfg.transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	hc := &http.Client{
		Transport:     wireStayRoundTripper{base: rt},
		CheckRedirect: func(*http.Request, []*http.Request) error { return ErrRedirect },
	}
	return &wireCaller{
		client:       hc,
		deviceIDFn:   cfg.deviceIDFn,
		buildVersion: cfg.buildVersion,
		allowPlain:   cfg.allowPlain,
	}
}

type wireStayRoundTripper struct{ base http.RoundTripper }

func (s wireStayRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	stayHere(clone, false)
	return s.base.RoundTrip(clone)
}

type wireCaller struct {
	client       *http.Client
	deviceIDFn   func() string
	buildVersion string
	allowPlain   bool
}

type plainConsentKey struct{}

// withPlainConsent marks ctx as having passed Link's explicit Server.Plain consent
// check so Wire permits a non-loopback http:// endpoint for this single call.
func withPlainConsent(ctx context.Context) context.Context {
	return context.WithValue(ctx, plainConsentKey{}, true)
}

func hasPlainConsent(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	ok, _ := ctx.Value(plainConsentKey{}).(bool)
	return ok
}

func (w *wireCaller) checkEndpoint(ctx context.Context, endpoint string) error {
	if !safe(connection.Server{Address: endpoint, Plain: w.allowPlain || hasPlainConsent(ctx)}) {
		return ErrUnsafe
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme+"://"+u.Host != endpoint {
		return ErrUnsafe
	}
	return nil
}

func wireToken(token string) string {
	t := strings.TrimSpace(token)
	if t == nobody {
		return ""
	}
	return t
}

func (w *wireCaller) syncClient(endpoint, token string) *syncrpc.Client {
	opts := []syncrpc.ClientOption{syncrpc.WithHTTPClient(w.client)}
	if w.buildVersion != "" {
		opts = append(opts, syncrpc.WithBuildVersion(w.buildVersion))
	}
	return syncrpc.NewClient(endpoint, func() string { return token }, opts...)
}

func (w *wireCaller) authClient(endpoint, token string) *authrpc.Client {
	opts := []authrpc.ClientOption{authrpc.WithHTTPClient(w.client)}
	if w.buildVersion != "" {
		opts = append(opts, authrpc.WithBuildVersion(w.buildVersion))
	}
	if w.deviceIDFn != nil {
		opts = append(opts, authrpc.WithDeviceID(w.deviceIDFn))
	}
	return authrpc.NewClient(endpoint, func() string { return token }, opts...)
}

func (w *wireCaller) accountClient(endpoint, token string) *accountrpc.Client {
	opts := []accountrpc.ClientOption{accountrpc.WithHTTPClient(w.client)}
	if w.buildVersion != "" {
		opts = append(opts, accountrpc.WithBuildVersion(w.buildVersion))
	}
	return accountrpc.NewClient(endpoint, func() string { return token }, opts...)
}

type unaryHandler func(ctx context.Context, w *wireCaller, endpoint, token string, in, out any) error

func typedUnary[C any, In, Out any](
	makeClient func(w *wireCaller, endpoint, token string) C,
	call func(c C, ctx context.Context, in In) (Out, error),
) unaryHandler {
	return func(ctx context.Context, w *wireCaller, endpoint, token string, in, out any) error {
		var req In
		if err := decodeInto(in, &req); err != nil {
			return err
		}
		resp, err := call(makeClient(w, endpoint, token), ctx, req)
		if err != nil {
			return err
		}
		return writeInto(resp, out)
	}
}

func syncUnary[In, Out any](call func(*syncrpc.Client, context.Context, In) (Out, error)) unaryHandler {
	return typedUnary((*wireCaller).syncClient, call)
}

func authUnary[In, Out any](call func(*authrpc.Client, context.Context, In) (Out, error)) unaryHandler {
	return typedUnary((*wireCaller).authClient, call)
}

func accountUnary[In, Out any](call func(*accountrpc.Client, context.Context, In) (Out, error)) unaryHandler {
	return typedUnary((*wireCaller).accountClient, call)
}

// wireUnaryMethods maps every unary gRPC method the new app uses to its typed
// Wire procedure. Plaintext v1 SyncService methods are intentionally absent.
var wireUnaryMethods = map[string]unaryHandler{
	backendrpc.MethodBlobSyncAppendChanges:  syncUnary((*syncrpc.Client).AppendChanges),
	backendrpc.MethodBlobSyncListChanges:    syncUnary((*syncrpc.Client).ListChanges),
	backendrpc.MethodBlobSyncGetKeyring:     syncUnary((*syncrpc.Client).GetKeyring),
	backendrpc.MethodBlobSyncPutKeyring:     syncUnary((*syncrpc.Client).PutKeyring),
	backendrpc.MethodBlobSyncDelete:         syncUnary((*syncrpc.Client).DeleteWorkspace),
	backendrpc.MethodBlobSyncCreatePair:     syncUnary((*syncrpc.Client).CreatePairing),
	backendrpc.MethodBlobSyncClaimPair:      syncUnary((*syncrpc.Client).ClaimPairing),
	backendrpc.MethodBlobSyncListWorkspaces: syncUnary((*syncrpc.Client).ListWorkspaces),
	backendrpc.MethodBlobSyncPutWorkspace:   syncUnary((*syncrpc.Client).PutWorkspace),
	backendrpc.MethodBlobSyncReseal:         syncUnary((*syncrpc.Client).ResealWorkspace),

	backendrpc.MethodAuthEnroll:               authUnary((*authrpc.Client).Enroll),
	backendrpc.MethodAuthRedeemPairingCode:    authUnary((*authrpc.Client).RedeemPairingCode),
	backendrpc.MethodAuthRegister:             authUnary((*authrpc.Client).Register),
	backendrpc.MethodAuthLogin:                authUnary((*authrpc.Client).Login),
	backendrpc.MethodAuthResetPassword:        authUnary((*authrpc.Client).ResetPassword),
	backendrpc.MethodAuthRefreshToken:         authUnary((*authrpc.Client).RefreshToken),
	backendrpc.MethodAuthLogout:               authUnary((*authrpc.Client).Logout),
	backendrpc.MethodAuthListDevices:          authUnary((*authrpc.Client).ListDevices),
	backendrpc.MethodAuthRevokeDevice:         authUnary((*authrpc.Client).RevokeDevice),
	backendrpc.MethodAuthRequestDevicePairing: authUnary((*authrpc.Client).RequestDevicePairing),
	backendrpc.MethodAuthCancelDevicePairing:  authUnary((*authrpc.Client).CancelDevicePairing),
	backendrpc.MethodAuthSetPassword:          authUnary((*authrpc.Client).SetPassword),
	backendrpc.MethodAccountGetEntitlement:    authUnary((*authrpc.Client).GetEntitlement),

	backendrpc.MethodAISetKey:     accountUnary((*accountrpc.Client).SetKey),
	backendrpc.MethodAIListModels: accountUnary((*accountrpc.Client).ListModels),
	backendrpc.MethodAIChat:       accountUnary((*accountrpc.Client).Chat),
	backendrpc.MethodAIVision:     accountUnary((*accountrpc.Client).Vision),
}

type streamHandler func(ctx context.Context, w *wireCaller, endpoint, token string, in any, emit func(json.RawMessage)) error

func typedStream[C any, In, Out any](
	makeClient func(w *wireCaller, endpoint, token string) C,
	run func(c C, ctx context.Context, in In, heard func(Out)) error,
) streamHandler {
	return func(ctx context.Context, w *wireCaller, endpoint, token string, in any, emit func(json.RawMessage)) error {
		var req In
		if err := decodeInto(in, &req); err != nil {
			return err
		}
		return run(makeClient(w, endpoint, token), ctx, req, func(ev Out) {
			if raw, err := json.Marshal(ev); err == nil {
				emit(raw)
			}
		})
	}
}

var wireStreamMethods = map[string]streamHandler{
	backendrpc.MethodBlobSyncWatch:          typedStream((*wireCaller).syncClient, (*syncrpc.Client).Watch),
	backendrpc.MethodAuthWatchPairingStatus: typedStream((*wireCaller).authClient, (*authrpc.Client).WatchPairingStatus),
	backendrpc.MethodAIChatStream:           typedStream((*wireCaller).accountClient, (*accountrpc.Client).ChatStream),
	backendrpc.MethodAIVisionStream:         typedStream((*wireCaller).accountClient, (*accountrpc.Client).VisionStream),
}

func errUnknownMethod() error {
	return &rpcprotocol.Error{Code: "Unimplemented", Message: "method is not supported"}
}

func (w *wireCaller) Invoke(ctx context.Context, endpoint, token, method string, request, response any) error {
	if err := w.checkEndpoint(ctx, endpoint); err != nil {
		return err
	}
	handler, ok := wireUnaryMethods[method]
	if !ok {
		return errUnknownMethod()
	}
	return wireError(ctx, handler(ctx, w, endpoint, wireToken(token), request, response))
}

func (w *wireCaller) InvokeWithBinaryRequest(ctx context.Context, endpoint, token, method string, request, response any, file []byte) error {
	if err := w.checkEndpoint(ctx, endpoint); err != nil {
		return err
	}
	if method != backendrpc.MethodBlobSyncPutSnapshot {
		return errUnknownMethod()
	}
	var req backendrpc.PutSnapshotRequest
	if err := decodeInto(request, &req); err != nil {
		return err
	}
	req.Blob = file
	resp, err := w.syncClient(endpoint, wireToken(token)).PutSnapshot(ctx, req)
	if err != nil {
		return wireError(ctx, err)
	}
	return writeInto(resp, response)
}

func (w *wireCaller) InvokeWithBinaryResponse(ctx context.Context, endpoint, token, method string, request, response any) ([]byte, error) {
	if err := w.checkEndpoint(ctx, endpoint); err != nil {
		return nil, err
	}
	if method != backendrpc.MethodBlobSyncGetSnapshot {
		return nil, errUnknownMethod()
	}
	var req backendrpc.GetSnapshotRequest
	if err := decodeInto(request, &req); err != nil {
		return nil, err
	}
	resp, err := w.syncClient(endpoint, wireToken(token)).GetSnapshot(ctx, req)
	if err != nil {
		return nil, wireError(ctx, err)
	}
	file := resp.Blob
	resp.Blob = nil
	if err := writeInto(resp, response); err != nil {
		return nil, err
	}
	return file, nil
}

func (w *wireCaller) UploadBlob(ctx context.Context, endpoint, token, method string, header, response any, file []byte) error {
	if err := w.checkEndpoint(ctx, endpoint); err != nil {
		return err
	}
	if method != backendrpc.MethodBlobUploadBlob {
		return errUnknownMethod()
	}
	var hdr backendrpc.UploadBlobHeader
	if err := decodeInto(header, &hdr); err != nil {
		return err
	}
	resp, err := w.authClient(endpoint, wireToken(token)).UploadBlob(ctx, hdr.WorkspaceID, hdr.Hash, file)
	if err != nil {
		return wireError(ctx, err)
	}
	return writeInto(resp, response)
}

func (w *wireCaller) DownloadBlob(ctx context.Context, endpoint, token, method string, request any) ([]byte, error) {
	if err := w.checkEndpoint(ctx, endpoint); err != nil {
		return nil, err
	}
	if method != backendrpc.MethodBlobDownloadBlob {
		return nil, errUnknownMethod()
	}
	var req backendrpc.DownloadBlobRequest
	if err := decodeInto(request, &req); err != nil {
		return nil, err
	}
	data, err := w.authClient(endpoint, wireToken(token)).DownloadBlob(ctx, req)
	if err != nil {
		return nil, wireError(ctx, err)
	}
	return data, nil
}

func (w *wireCaller) Stream(ctx context.Context, endpoint, token, method string, request any) (Events, error) {
	if err := w.checkEndpoint(ctx, endpoint); err != nil {
		return nil, err
	}
	handler, ok := wireStreamMethods[method]
	if !ok {
		return nil, errUnknownMethod()
	}
	sctx, cancel := context.WithCancel(ctx)
	ws := &wireStream{
		cancel: cancel,
		items:  make(chan json.RawMessage, 16),
		done:   make(chan struct{}),
	}
	go func() {
		defer close(ws.done)
		err := handler(sctx, w, endpoint, wireToken(token), request, func(raw json.RawMessage) {
			select {
			case ws.items <- raw:
			case <-sctx.Done():
			}
		})
		if err != nil {
			ws.err = wireError(sctx, err)
		} else if sctx.Err() != nil {
			ws.err = sctx.Err()
		} else {
			ws.err = io.EOF
		}
	}()
	return ws, nil
}

type wireStream struct {
	cancel context.CancelFunc
	items  chan json.RawMessage
	done   chan struct{}
	err    error
}

func (s *wireStream) Next(ctx context.Context) (json.RawMessage, error) {
	select {
	case raw := <-s.items:
		return raw, nil
	case <-s.done:
		// Drain any buffered items delivered before the stream closed.
		select {
		case raw := <-s.items:
			return raw, nil
		default:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, s.err
		}
	case <-ctx.Done():
		s.cancel()
		return nil, ctx.Err()
	}
}

func (s *wireStream) Close() { s.cancel() }

func decodeInto[T any](in any, out *T) error {
	if in == nil {
		return nil
	}
	if v, ok := in.(T); ok {
		*out = v
		return nil
	}
	if v, ok := in.(*T); ok && v != nil {
		*out = *v
		return nil
	}
	var raw []byte
	switch v := in.(type) {
	case json.RawMessage:
		raw = v
	case []byte:
		raw = v
	default:
		var err error
		raw, err = json.Marshal(in)
		if err != nil {
			return fmt.Errorf("serverlink: encode call input: %w", err)
		}
	}
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return ErrCall
	}
	return nil
}

func writeInto[T any](val T, out any) error {
	if out == nil {
		return nil
	}
	if dst, ok := out.(*T); ok {
		*dst = val
		return nil
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return ErrAnswer
	}
	if dst, ok := out.(*json.RawMessage); ok {
		*dst = raw
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return ErrAnswer
	}
	return nil
}

func wireError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrRedirect) || errors.Is(err, ErrUnsafe) || errors.Is(err, ErrCall) {
		return err
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, wireclient.ErrStreamLost) {
		return &rpcprotocol.Error{Code: "Unavailable", Message: "the stream broke off", MayHaveApplied: true}
	}
	if errors.Is(err, authrpc.ErrWrongBytes) {
		return &rpcprotocol.Error{Code: "DataLoss", Message: "downloaded bytes do not match their hash"}
	}
	var se *rpc.StatusError
	if errors.As(err, &se) && se != nil {
		return statusToRPCError(se)
	}
	return &rpcprotocol.Error{Code: "Unavailable", Message: "the server did not answer", MayHaveApplied: true}
}

func statusToRPCError(se *rpc.StatusError) *rpcprotocol.Error {
	code := strings.ToLower(strings.TrimSpace(se.Code))
	switch code {
	case "unauthenticated":
		return &rpcprotocol.Error{Code: "Unauthenticated", Message: "authentication required"}
	case "permission_denied":
		return &rpcprotocol.Error{Code: "PermissionDenied", Message: "access denied"}
	case "invalid_argument":
		return &rpcprotocol.Error{Code: "InvalidArgument", Message: "invalid request"}
	case authrpc.CodePasswordTooLong:
		return &rpcprotocol.Error{Code: "InvalidArgument", Message: "the password is too long", Reason: reasonPasswordTooLong}
	case syncrpc.CodeUnsealedData:
		return &rpcprotocol.Error{Code: "InvalidArgument", Message: "payload must be sealed", Reason: syncrpc.CodeUnsealedData}
	case "resource_exhausted":
		return &rpcprotocol.Error{Code: "ResourceExhausted", Message: "limit exceeded"}
	case "failed_precondition":
		return &rpcprotocol.Error{Code: "FailedPrecondition", Message: "precondition failed"}
	case "workspace_deleted":
		return &rpcprotocol.Error{Code: "FailedPrecondition", Message: "workspace has been deleted", Reason: "WORKSPACE_DELETED"}
	case "already_exists":
		return &rpcprotocol.Error{Code: "AlreadyExists", Message: "resource already exists"}
	case "aborted":
		return &rpcprotocol.Error{Code: "Aborted", Message: "request conflicts with current state"}
	case "not_found":
		return &rpcprotocol.Error{Code: "NotFound", Message: "resource not found"}
	case "unimplemented":
		return &rpcprotocol.Error{Code: "Unimplemented", Message: "not implemented"}
	case "unavailable":
		return &rpcprotocol.Error{Code: "Unavailable", Message: "service temporarily unavailable", MayHaveApplied: true}
	case "deadline_exceeded":
		return &rpcprotocol.Error{Code: "DeadlineExceeded", Message: "request timed out", MayHaveApplied: true}
	case "canceled":
		return &rpcprotocol.Error{Code: "Canceled", Message: "request canceled", MayHaveApplied: true}
	case "internal":
		return &rpcprotocol.Error{Code: "Internal", Message: "internal server error"}
	case "billing_lapsed", "admin_suspended":
		return &rpcprotocol.Error{Code: "PermissionDenied", Message: "access denied", Reason: strings.ToUpper(code)}
	}
	return statusCodeFallback(se.Status, se.Code)
}

func statusCodeFallback(status int, rawCode string) *rpcprotocol.Error {
	switch status {
	case http.StatusUnauthorized:
		return &rpcprotocol.Error{Code: "Unauthenticated", Message: "authentication required"}
	case http.StatusForbidden:
		out := &rpcprotocol.Error{Code: "PermissionDenied", Message: "access denied"}
		if rawCode != "" && !strings.EqualFold(rawCode, "request_failed") {
			out.Reason = strings.ToUpper(rawCode)
		}
		return out
	case http.StatusBadRequest:
		return &rpcprotocol.Error{Code: "InvalidArgument", Message: "invalid request"}
	case http.StatusNotFound:
		// A 404 without Wire's JSON "not_found" code means an older server that
		// does not serve /_fw/rpc/ procedures.
		return &rpcprotocol.Error{Code: "Unimplemented", Message: "this server does not support this protocol"}
	case http.StatusConflict:
		return &rpcprotocol.Error{Code: "Aborted", Message: "request conflicts with current state"}
	case http.StatusPreconditionFailed:
		return &rpcprotocol.Error{Code: "FailedPrecondition", Message: "precondition failed"}
	case http.StatusRequestEntityTooLarge, http.StatusTooManyRequests, http.StatusInsufficientStorage:
		return &rpcprotocol.Error{Code: "ResourceExhausted", Message: "limit exceeded"}
	case 499:
		return &rpcprotocol.Error{Code: "Canceled", Message: "request canceled", MayHaveApplied: true}
	case http.StatusNotImplemented:
		return &rpcprotocol.Error{Code: "Unimplemented", Message: "not implemented"}
	case http.StatusServiceUnavailable:
		return &rpcprotocol.Error{Code: "Unavailable", Message: "service temporarily unavailable", MayHaveApplied: true}
	case http.StatusGatewayTimeout:
		return &rpcprotocol.Error{Code: "DeadlineExceeded", Message: "request timed out", MayHaveApplied: true}
	default:
		return &rpcprotocol.Error{Code: "Internal", Message: "internal server error"}
	}
}
