// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/adminrpc"
	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"github.com/monstercameron/GoWebFrameWerks/fwerr"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWire/identity"
	"github.com/monstercameron/GoWebFrameWire/wire"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	wireAuthIssuer     = "cashflux-server"
	wireAuthAudience   = "cashflux-sync"
	wireStaticTokenTTL = time.Minute

	defaultDrainTimeout      = 10 * time.Second
	defaultCheckpointTimeout = 5 * time.Second

	// syncRPCAllowHeaders matches the exact headers sent by the Werks browser
	// client (rpc/transport_wasm.go, rpc/version_mismatch.go) plus Bearer auth,
	// refresh-token device binding, and billing idempotency keys.
	syncRPCAllowHeaders  = "Authorization, Content-Type, X-FW-Build, X-FW-Correlation-ID, " + authrpc.DeviceIDHeader + ", " + accountrpc.IdempotencyKeyHeader
	syncRPCAllowMethods  = "POST, OPTIONS"
	syncRPCExposeHeaders = "X-FW-Build, X-FW-Reload-Max, X-FW-Revalidate, Retry-After"
)

// Frame is the Wire server of the process, and what tells its streams of news
// that the process is about to stop. Wire has no hook for that: it would wait
// for them as it does for any request. extra holds additional Wire servers
// because Wire v0.5.0's WithRegistry accepts only one registry per server.
type Frame struct {
	*wire.Server
	extra []*wire.Server
	news  *stopSignal
	blobs *BlobSyncService
}

// Draining reports whether any Wire server in the frame has begun draining.
func (f *Frame) Draining() bool {
	if f == nil {
		return false
	}
	if f.Server.Draining() {
		return true
	}
	for _, s := range f.extra {
		if s != nil && s.Draining() {
			return true
		}
	}
	return false
}

// BeginDrain withdraws readiness and closes admission on every Wire server.
func (f *Frame) BeginDrain(ctx context.Context) error {
	if f == nil {
		return nil
	}
	errs := []error{f.Server.BeginDrain(ctx)}
	for _, s := range f.extra {
		if s != nil {
			errs = append(errs, s.BeginDrain(ctx))
		}
	}
	return errors.Join(errs...)
}

// Shutdown drains and stops every Wire server.
func (f *Frame) Shutdown(ctx context.Context) error {
	if f == nil {
		return nil
	}
	errs := []error{f.Server.Shutdown(ctx)}
	for _, s := range f.extra {
		if s != nil {
			errs = append(errs, s.Shutdown(ctx))
		}
	}
	return errors.Join(errs...)
}

// timing is what tests make shorter. Zero values are what a real server uses.
type timing struct {
	drainDelay          time.Duration // between "not ready" and "takes in nothing new"
	ping                time.Duration // on a quiet stream of news
	recheck             time.Duration // whether a watcher may still watch
	watchPairingPoll    time.Duration // WatchPairingStatus poll interval
	watchPairingMaxLife time.Duration // WatchPairingStatus max stream lifetime
}

// NewServer constructs the Wire server pair for the process and wraps the
// backend HTTP mux with it while preserving NewMux's signature and middleware
// order. Live/health probes stay 204 during drain; /readyz reports 503.
func NewServer(cfg Config, store *Store) (*Frame, http.Handler, error) {
	return newServer(cfg, store, timing{})
}

func newServer(cfg Config, store *Store, times timing) (*Frame, http.Handler, error) {
	if resolved, err := ResolveSessionKey(cfg, store); err == nil {
		cfg = resolved
	} else if cfg.Logger != nil {
		cfg.Logger.Error("session signing key unavailable; sessions cannot be issued", "err", err)
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	svc := newServerServices(store, cfg)
	svc.blobSync.watchRecheckInterval = times.recheck
	news := newStopSignal()
	baseOpts := func(reg *rpc.Registry) []wire.Option {
		opts := []wire.Option{
			wire.WithLogger(logger),
			// The mux's requestLogMiddlewareSampled already logs every HTTP request once.
			// Keeping WithLogger without completion records ensures panics are still
			// recorded with type and stack only (never the panic value).
			wire.WithAccessLog(wire.AccessLog{Skip: func(*http.Request, int) bool { return true }}),
			wire.WithRPCMetrics(rpc.NewMetricsRegistry()),
			wire.WithAuthenticator(wireAuthAudience, tokenAuthenticator{cfg: cfg, store: store}),
			wire.WithErrorMapper(grpcErrorMapper{}),
			wire.WithRegistry(reg),
		}
		if times.drainDelay > 0 {
			opts = append(opts, wire.WithDrainDelay(times.drainDelay))
		}
		return opts
	}
	opts := baseOpts(syncrpc.Registry)
	opts = append(opts, syncRPCProcedureOptions(cfg, store, svc.blobSync)...)
	opts = append(opts, syncRPCStreamOptions(cfg, store, svc.blobSync, news)...)
	opts = append(opts, syncRPCKeyAndPairingOptions(cfg, store, svc.blobSync)...)
	wireServer, err := wire.New(opts...)
	if err != nil {
		return nil, nil, err
	}
	authOpts := baseOpts(authrpc.Registry)
	authOpts = append(authOpts, authRPCProcedureOptions(cfg, store, svc)...)
	authWire, err := wire.New(authOpts...)
	if err != nil {
		return nil, nil, err
	}
	accountOpts := baseOpts(accountrpc.Registry)
	accountOpts = append(accountOpts, aiRPCProcedureOptions(cfg, store, svc.ai, news)...)
	accountOpts = append(accountOpts, accountRPCProcedureOptions(cfg, store, svc)...)
	accountWire, err := wire.New(accountOpts...)
	if err != nil {
		return nil, nil, err
	}
	adminOpts := baseOpts(adminrpc.Registry)
	adminOpts = append(adminOpts, adminRPCProcedureOptions(cfg, store)...)
	adminWire, err := wire.New(adminOpts...)
	if err != nil {
		return nil, nil, err
	}
	mounts := []wireMount{
		{server: authWire, reg: authrpc.Registry},
		{server: accountWire, reg: accountrpc.Registry},
		{server: adminWire, reg: adminrpc.Registry},
	}
	mux := newMuxWithServices(cfg, store, svc, wireServer, mounts, news, times.ping, times)
	wrapped := wireServer.Wrap(mux)
	streamPaths := []string{
		"/_fw/rpc/" + syncrpc.ProcWatch,
		"/_fw/rpc/" + authrpc.ProcUploadBlob,
		"/_fw/rpc/" + authrpc.ProcDownloadBlob,
		"/_fw/rpc/" + authrpc.ProcWatchPairingStatus,
		"/_fw/rpc/" + accountrpc.ProcAIChatStream,
		"/_fw/rpc/" + accountrpc.ProcAIVisionStream,
	}
	frame := &Frame{Server: wireServer, extra: []*wire.Server{authWire, accountWire, adminWire}, news: news, blobs: svc.blobSync}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A /grpc socket stays open for as long as an old client runs, so it is
		// not a request to wait for: tracked, it would hold up every stop until
		// the deadline. It ends with the process, as it always has.
		socket := r.URL.Path == "/grpc" && !frame.Draining()
		if socket || frame.Draining() && isLivenessProbe(r) {
			mux.ServeHTTP(w, r)
			return
		}
		if !frame.Draining() && handleStreamPreflightOrForeignOrigin(w, r, cfg, streamPaths...) {
			return
		}
		wrapped.ServeHTTP(w, r)
	})
	return frame, handler, nil
}

func isLivenessProbe(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	return r.URL.Path == "/livez" || r.URL.Path == "/healthz"
}

// Shutdown ends the streams of news, drains frame (withdrawing readiness
// first), shuts down both srv and frame under one shared deadline, and always checkpoints the
// store WAL under its own deadline — even when draining hit its deadline
// (for example because of a hijacked /grpc WebSocket).
func Shutdown(srv *http.Server, frame *Frame, store *Store, drainTimeout, checkpointTimeout time.Duration, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	if drainTimeout <= 0 {
		drainTimeout = defaultDrainTimeout
	}
	if checkpointTimeout <= 0 {
		checkpointTimeout = defaultCheckpointTimeout
	}
	var errs []error
	drainCtx, drainCancel := context.WithTimeout(context.Background(), drainTimeout)
	defer drainCancel()

	if frame != nil {
		frame.news.send()
		if err := frame.BeginDrain(drainCtx); err != nil && !isDeadlineError(err) {
			errs = append(errs, err)
		}
	}

	var wg sync.WaitGroup
	var errMu sync.Mutex
	recordDrainErr := func(name string, err error) {
		if err == nil {
			return
		}
		if isDeadlineError(err) {
			logger.Warn("shutdown deadline reached; active connections cancelled", "component", name, "error", err)
			return
		}
		errMu.Lock()
		errs = append(errs, err)
		errMu.Unlock()
	}
	if srv != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := srv.Shutdown(drainCtx)
			if isDeadlineError(err) {
				_ = srv.Close()
			}
			recordDrainErr("http", err)
		}()
	}
	if frame != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recordDrainErr("wire", frame.Shutdown(drainCtx))
		}()
	}
	wg.Wait()

	if store != nil {
		cpCtx, cpCancel := context.WithTimeout(context.Background(), checkpointTimeout)
		defer cpCancel()
		if err := store.CheckpointWAL(cpCtx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func isDeadlineError(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

type tokenAuthenticator struct {
	cfg   Config
	store *Store
}

func (a tokenAuthenticator) Authenticate(_ context.Context, cred identity.Credential, audience string) (identity.Principal, identity.Outcome) {
	if audience != wireAuthAudience {
		return identity.Principal{}, identity.Unauthenticated()
	}
	token, ok := bearerTokenFromHeader(cred.Header())
	if !ok {
		return identity.Principal{}, identity.Unauthenticated()
	}
	now := time.Now().UTC()
	var (
		userID    string
		expiresAt time.Time
		open      bool
		err       error
	)
	if a.cfg.matchesStaticToken(token) {
		var deleted bool
		userID, expiresAt = authUserFromToken(token).ID, now.Add(wireStaticTokenTTL)
		deleted, err = a.store.AccountDeleted(userID)
		open = !deleted
	} else {
		var claims sessionClaims
		claims, open, err = openSignIn(a.cfg, a.store, token, now)
		userID, expiresAt = claims.Sub, time.Unix(claims.Exp, 0).UTC()
	}
	switch {
	case err != nil: // the store did not answer, which says nothing about the caller
		return identity.Principal{}, identity.Unavailable()
	case !open:
		return identity.Principal{}, identity.Unauthenticated()
	}
	return identity.Principal{
		Subject:   userID,
		Tenant:    userID,
		Issuer:    wireAuthIssuer,
		Audience:  wireAuthAudience,
		ExpiresAt: expiresAt,
	}, identity.Allow()
}

func bearerTokenFromHeader(header http.Header) (string, bool) {
	fields := strings.Fields(header.Get("Authorization"))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "bearer") {
		return "", false
	}
	tok := strings.TrimSpace(fields[1])
	if tok == "" {
		return "", false
	}
	return tok, true
}

func blobSyncAdmission(cfg Config, store *Store, grpcMethod string) wire.Admission {
	return func(ctx context.Context, p identity.Principal) identity.Outcome {
		if skipsEntitlementCheck(grpcMethod) {
			return identity.Allow()
		}
		if store == nil || strings.TrimSpace(p.Subject) == "" {
			return identity.Unavailable()
		}
		active, err := IsCloudActive(ctx, cfg, store, AuthUser{ID: p.Subject})
		if err != nil {
			if status.Code(err) == codes.Unauthenticated {
				return identity.Unauthenticated()
			}
			return identity.Unavailable()
		}
		if active {
			return identity.Allow()
		}
		code := fwerr.Code(ErrorReasonBillingLapsed)
		if suspended, sErr := store.IsUserSuspended(p.Subject); sErr == nil && suspended {
			code = fwerr.Code(ErrorReasonAdminSuspended)
		}
		return identity.Deny(code)
	}
}

func syncRPCProcedureOptions(cfg Config, store *Store, svc *BlobSyncService) []wire.Option {
	return []wire.Option{
		wire.WithProcedure(syncrpc.AppendChanges, func(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.AppendChangesResponse{}, err
			}
			if err := validateSealedChanges(req); err != nil {
				return backendrpc.AppendChangesResponse{}, err
			}
			resp, err := svc.AppendChanges(ctx, req)
			if err != nil {
				return backendrpc.AppendChangesResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncAppendChanges)),
		wire.WithProcedure(syncrpc.ListChanges, func(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.ListChangesResponse{}, err
			}
			resp, err := svc.ListChanges(ctx, req)
			if err != nil {
				return backendrpc.ListChangesResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncListChanges)),
		wire.WithProcedure(syncrpc.PutSnapshot, func(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.PutSnapshotResponse{}, err
			}
			if err := validateNames(req.Workspace); err != nil {
				return backendrpc.PutSnapshotResponse{}, err
			}
			if err := validateSealedBlob(req.Blob); err != nil {
				return backendrpc.PutSnapshotResponse{}, err
			}
			resp, err := svc.PutSnapshot(ctx, req)
			if err != nil {
				return backendrpc.PutSnapshotResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncPutSnapshot)),
		wire.WithProcedure(syncrpc.GetSnapshot, func(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.GetSnapshotResponse{}, err
			}
			resp, err := svc.GetSnapshot(ctx, req)
			if err != nil {
				return backendrpc.GetSnapshotResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncGetSnapshot)),
	}
}

func attachVerifiedAuthUser(ctx context.Context) (context.Context, error) {
	p, ok := identity.From(ctx)
	if !ok || strings.TrimSpace(p.Subject) == "" {
		return nil, rpc.Error(http.StatusUnauthorized, "unauthenticated", "authentication required")
	}
	return ContextWithAuthUser(ctx, AuthUser{ID: p.Subject}), nil
}

// maxNameBytes bounds the ids that the server stores as they are. They are made
// by programs and short; without a bound they would be a way past the seal.
const maxNameBytes = 200

func validateNames(names ...string) error {
	for _, name := range names {
		if len(name) > maxNameBytes {
			return rpc.Error(http.StatusBadRequest, "invalid_argument", "an id is too long")
		}
	}
	return nil
}

func validateSealedChanges(req backendrpc.AppendChangesRequest) error {
	if err := validateNames(req.Workspace); err != nil {
		return err
	}
	for _, c := range req.Changes {
		if err := validateNames(c.ChangeID, c.DeviceID); err != nil {
			return err
		}
		if err := validateSealedBlob(c.Blob); err != nil {
			return err
		}
	}
	return nil
}

func validateSealedBlob(blob []byte) error {
	if !cryptobox.IsSealed(blob) {
		return rpc.Error(http.StatusBadRequest, syncrpc.CodeUnsealedData, "payload must be a sealed cryptobox envelope")
	}
	return nil
}

type grpcErrorMapper struct{}

func (grpcErrorMapper) Map(ctx context.Context, err error) *rpc.StatusError {
	if err == nil {
		return nil
	}
	if _, ok := status.FromError(err); !ok {
		return nil
	}
	return statusErrorForGRPC(ctx, err)
}

func mapGRPCError(ctx context.Context, err error) error { return statusErrorForGRPC(ctx, err) }

func statusErrorForGRPC(ctx context.Context, err error) *rpc.StatusError {
	st, ok := status.FromError(err)
	if !ok {
		return &rpc.StatusError{Status: http.StatusInternalServerError, Code: "internal", Message: "internal server error"}
	}
	switch st.Code() {
	case codes.Unauthenticated:
		return &rpc.StatusError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "authentication required"}
	case codes.PermissionDenied:
		return &rpc.StatusError{Status: http.StatusForbidden, Code: "permission_denied", Message: "access denied"}
	case codes.InvalidArgument:
		for _, detail := range st.Details() {
			if info, ok := detail.(*errdetails.ErrorInfo); ok && ErrorReason(info.Reason) == ErrorReasonPasswordTooLong {
				return &rpc.StatusError{Status: http.StatusBadRequest, Code: authrpc.CodePasswordTooLong, Message: st.Message()}
			}
		}
		return &rpc.StatusError{Status: http.StatusBadRequest, Code: "invalid_argument", Message: "invalid request"}
	case codes.ResourceExhausted:
		return mapResourceExhausted(ctx, st)
	case codes.FailedPrecondition:
		for _, detail := range st.Details() {
			if info, ok := detail.(*errdetails.ErrorInfo); ok && ErrorReason(info.Reason) == ErrorReasonWorkspaceDeleted {
				return &rpc.StatusError{Status: http.StatusPreconditionFailed, Code: "workspace_deleted", Message: "workspace has been deleted"}
			}
		}
		if strings.Contains(strings.ToLower(st.Message()), "workspace has been deleted") {
			return &rpc.StatusError{Status: http.StatusPreconditionFailed, Code: "workspace_deleted", Message: "workspace has been deleted"}
		}
		return &rpc.StatusError{Status: http.StatusPreconditionFailed, Code: "failed_precondition", Message: "precondition failed"}
	case codes.AlreadyExists:
		return &rpc.StatusError{Status: http.StatusConflict, Code: "already_exists", Message: "resource already exists"}
	case codes.Aborted:
		return &rpc.StatusError{Status: http.StatusConflict, Code: "aborted", Message: "request conflicts with current state"}
	case codes.NotFound:
		return &rpc.StatusError{Status: http.StatusNotFound, Code: "not_found", Message: "resource not found"}
	case codes.Unavailable:
		return &rpc.StatusError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "service temporarily unavailable"}
	case codes.DeadlineExceeded:
		return &rpc.StatusError{Status: http.StatusGatewayTimeout, Code: "deadline_exceeded", Message: "request timed out"}
	case codes.Canceled:
		return &rpc.StatusError{Status: 499, Code: "canceled", Message: "request canceled"}
	case codes.Unimplemented:
		return &rpc.StatusError{Status: http.StatusNotImplemented, Code: "unimplemented", Message: "not implemented"}
	default:
		return &rpc.StatusError{Status: http.StatusInternalServerError, Code: "internal", Message: "internal server error"}
	}
}

func mapResourceExhausted(ctx context.Context, st *status.Status) *rpc.StatusError {
	msg := strings.ToLower(st.Message())
	for _, detail := range st.Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok {
			switch ErrorReason(info.Reason) {
			case ErrorReasonPayloadTooLarge:
				return &rpc.StatusError{Status: http.StatusRequestEntityTooLarge, Code: "resource_exhausted", Message: "payload exceeds size limit"}
			case ErrorReasonRateLimited:
				setRetryAfter(ctx, retrySecondsFromStatus(st))
				return &rpc.StatusError{Status: http.StatusTooManyRequests, Code: "resource_exhausted", Message: "rate limit exceeded"}
			}
		}
	}
	if strings.Contains(msg, "quota") {
		return &rpc.StatusError{Status: http.StatusInsufficientStorage, Code: "resource_exhausted", Message: "storage quota exceeded"}
	}
	if strings.Contains(msg, "size") || strings.Contains(msg, "exceeds") || strings.Contains(msg, "too large") {
		return &rpc.StatusError{Status: http.StatusRequestEntityTooLarge, Code: "resource_exhausted", Message: "payload exceeds size limit"}
	}
	setRetryAfter(ctx, retrySecondsFromStatus(st))
	return &rpc.StatusError{Status: http.StatusTooManyRequests, Code: "resource_exhausted", Message: "rate limit exceeded"}
}

func retrySecondsFromStatus(st *status.Status) int {
	for _, detail := range st.Details() {
		if retry, ok := detail.(*errdetails.RetryInfo); ok && retry.RetryDelay != nil {
			d := retry.RetryDelay.AsDuration()
			if d > 0 {
				return max(1, int(math.Ceil(d.Seconds())))
			}
		}
	}
	return 1
}

func setRetryAfter(ctx context.Context, seconds int) {
	if seconds < 1 {
		seconds = 1
	}
	_ = rpc.ResponseHeader(ctx, "Retry-After", strconv.Itoa(seconds))
}

func syncRPCHandler(cfg Config, wireServer *wire.Server, watchPing time.Duration) http.Handler {
	var rpcOpts []rpc.HTTPHandlerOption
	if appOrigin := strings.TrimSpace(cfg.AppOrigin); appOrigin != "" && appOrigin != "*" {
		rpcOpts = append(rpcOpts, rpc.WithTrustedOrigins(appOrigin))
	}
	if watchPing > 0 {
		rpcOpts = append(rpcOpts, rpc.WithPingInterval(watchPing))
	}
	inner := wireServer.Binding().HTTPHandler(rpcOpts...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pw := &privateNoStoreWriter{ResponseWriter: w}
		// Reject the leading-slash alias (/_fw/rpc//<name>) that Werks HTTPHandler accepts.
		if strings.HasPrefix(r.URL.Path, "/_fw/rpc//") {
			pw.Header().Set("Content-Type", "application/json")
			pw.WriteHeader(http.StatusNotFound)
			_, _ = pw.Write([]byte(`{"status":404,"code":"not_found","message":"rpc procedure not found"}`))
			return
		}
		if !writeCORS(pw, r, cfg) {
			writeErrorJSON(pw, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			pw.Header().Set("Access-Control-Allow-Headers", syncRPCAllowHeaders)
			pw.Header().Set("Access-Control-Allow-Methods", syncRPCAllowMethods)
			pw.Header().Set("Access-Control-Expose-Headers", syncRPCExposeHeaders)
		}
		if r.Method == http.MethodOptions {
			pw.WriteHeader(http.StatusNoContent)
			return
		}
		// When writeCORS approved a cross-origin loopback alias or wildcard mode,
		// clear Origin so Werks's exact-match CrossOriginProtection does not
		// disagree with CashFlux's origin policy (foreign origins were already
		// rejected with 403 above). Sec-Fetch-Site stays intact when Origin is empty.
		if origin := r.Header.Get("Origin"); origin != "" && needsOriginBridge(origin, cfg) {
			r = r.Clone(r.Context())
			r.Header.Del("Origin")
			r.Header.Del("Sec-Fetch-Site")
		}
		inner.ServeHTTP(pw, r)
	})
}

func needsOriginBridge(origin string, cfg Config) bool {
	configured := strings.TrimSpace(cfg.AppOrigin)
	if configured == "*" {
		return true
	}
	return configured != "" && origin != configured && sameLoopbackOrigin(origin, configured)
}

type privateNoStoreWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (w *privateNoStoreWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.wroteHeader = true
		w.ResponseWriter.Header().Set("Cache-Control", "private, no-store")
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *privateNoStoreWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *privateNoStoreWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
