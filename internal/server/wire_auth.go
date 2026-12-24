// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWire/wire"
)

const (
	maxWatchPairingPerIP    = 4
	maxWatchPairingPerCode  = 2
	maxWatchPairingLifetime = PendingDeviceTTL + time.Minute
	blobUploadReadChunkSize = 64 << 10
)

func authRPCProcedureOptions(cfg Config, store *Store, svc serverServices) []wire.Option {
	var opts []wire.Option
	opts = registerAuthUnary(opts, authrpc.Enroll, backendrpc.MethodAuthEnroll, cfg, store, svc.auth.Enroll)
	opts = registerAuthUnary(opts, authrpc.RedeemPairingCode, backendrpc.MethodAuthRedeemPairingCode, cfg, store, svc.auth.RedeemPairingCode)
	opts = registerAuthUnary(opts, authrpc.Register, backendrpc.MethodAuthRegister, cfg, store, svc.auth.Register)
	opts = registerAuthUnary(opts, authrpc.Login, backendrpc.MethodAuthLogin, cfg, store, svc.auth.Login)
	opts = registerAuthUnary(opts, authrpc.ResetPassword, backendrpc.MethodAuthResetPassword, cfg, store, svc.auth.ResetPassword)
	opts = registerAuthUnary(opts, authrpc.RefreshToken, backendrpc.MethodAuthRefreshToken, cfg, store, func(ctx context.Context, req backendrpc.RefreshTokenRequest) (backendrpc.TokenPairResponse, error) {
		deviceID := rpc.RequestHeader(ctx, authrpc.DeviceIDHeader)
		return svc.rawAuth.refreshTokenWithBinding(ctx, req, refreshBindingFromDeviceID(deviceID), "wire")
	})
	opts = registerAuthUnary(opts, authrpc.Logout, backendrpc.MethodAuthLogout, cfg, store, svc.auth.Logout)
	opts = registerAuthUnary(opts, authrpc.ListDevices, backendrpc.MethodAuthListDevices, cfg, store, func(ctx context.Context, req backendrpc.ListDevicesRequest) (backendrpc.ListDevicesResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.ListDevicesResponse{}, err
		}
		resp, err := svc.auth.ListDevices(ctx, req)
		if err != nil {
			return backendrpc.ListDevicesResponse{}, mapGRPCError(ctx, err)
		}
		return resp, nil
	})
	opts = registerAuthUnary(opts, authrpc.RevokeDevice, backendrpc.MethodAuthRevokeDevice, cfg, store, func(ctx context.Context, req backendrpc.RevokeDeviceRequest) (backendrpc.RevokeDeviceResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.RevokeDeviceResponse{}, err
		}
		if err := validateNames(req.FamilyID); err != nil {
			return backendrpc.RevokeDeviceResponse{}, err
		}
		resp, err := svc.auth.RevokeDevice(ctx, req)
		if err != nil {
			return backendrpc.RevokeDeviceResponse{}, mapGRPCError(ctx, err)
		}
		return resp, nil
	})
	opts = registerAuthUnary(opts, authrpc.RequestDevicePairing, backendrpc.MethodAuthRequestDevicePairing, cfg, store, svc.auth.RequestDevicePairing)
	opts = registerAuthUnary(opts, authrpc.CancelDevicePairing, backendrpc.MethodAuthCancelDevicePairing, cfg, store, func(ctx context.Context, req backendrpc.CancelDevicePairingRequest) (backendrpc.CancelDevicePairingResponse, error) {
		if err := validateNames(req.DeviceID); err != nil {
			return backendrpc.CancelDevicePairingResponse{}, err
		}
		resp, err := svc.auth.CancelDevicePairing(ctx, req)
		if err != nil {
			return backendrpc.CancelDevicePairingResponse{}, mapGRPCError(ctx, err)
		}
		return resp, nil
	})
	opts = registerAuthUnary(opts, authrpc.SetPassword, backendrpc.MethodAuthSetPassword, cfg, store, func(ctx context.Context, req backendrpc.SetPasswordRequest) (backendrpc.SetPasswordResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.SetPasswordResponse{}, err
		}
		resp, err := svc.auth.SetPassword(ctx, req)
		if err != nil {
			return backendrpc.SetPasswordResponse{}, mapGRPCError(ctx, err)
		}
		return resp, nil
	})
	opts = registerAuthUnary(opts, authrpc.GetEntitlement, backendrpc.MethodAccountGetEntitlement, cfg, store, func(ctx context.Context, req backendrpc.GetEntitlementRequest) (backendrpc.GetEntitlementResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.GetEntitlementResponse{}, err
		}
		resp, err := svc.account.GetEntitlement(ctx, req)
		if err != nil {
			return backendrpc.GetEntitlementResponse{}, mapGRPCError(ctx, err)
		}
		return resp, nil
	})
	opts = append(opts, wire.WithUpload(authrpc.UploadBlob, uploadBlobWireHandler(svc.blob), blobSyncAdmission(cfg, store, backendrpc.MethodBlobUploadBlob)))
	opts = append(opts, wire.WithStream(authrpc.DownloadBlob, downloadBlobWireHandler(svc.blob), blobSyncAdmission(cfg, store, backendrpc.MethodBlobDownloadBlob)))
	return opts
}

// registerAuthUnary derives public vs protected registration directly from
// authInterceptorSkipMethods so no procedure can become public by mistake.
func registerAuthUnary[In, Out any](
	opts []wire.Option,
	proc wire.Unary[In, Out],
	grpcMethod string,
	cfg Config,
	store *Store,
	handler func(context.Context, In) (Out, error),
) []wire.Option {
	wrapped := func(ctx context.Context, req In) (Out, error) {
		resp, err := handler(ctx, req)
		if err != nil {
			var se *rpc.StatusError
			if errors.As(err, &se) {
				return resp, err
			}
			return resp, mapGRPCError(ctx, err)
		}
		return resp, nil
	}
	if skipsAuthAndEntitlement(grpcMethod) {
		return append(opts, wire.WithPublicProcedure(proc, wrapped))
	}
	return append(opts, wire.WithProcedure(proc, wrapped, blobSyncAdmission(cfg, store, grpcMethod)))
}

func uploadBlobWireHandler(svc *blobServer) func(context.Context, rpc.UploadedFile) (backendrpc.UploadBlobResponse, error) {
	return func(ctx context.Context, file rpc.UploadedFile) (backendrpc.UploadBlobResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.UploadBlobResponse{}, err
		}
		if file.Body != nil {
			defer file.Body.Close()
		}
		workspaceID := strings.TrimSpace(file.Fields[authrpc.UploadFieldWorkspaceID])
		if err := validateNames(workspaceID); err != nil {
			return backendrpc.UploadBlobResponse{}, err
		}
		var declaredSize int64
		if raw := strings.TrimSpace(file.Fields[authrpc.UploadFieldDeclaredSize]); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return backendrpc.UploadBlobResponse{}, rpc.Error(http.StatusBadRequest, "invalid_argument", "invalid declared size")
			}
			declaredSize = parsed
		}
		header := backendrpc.UploadBlobHeader{
			Hash:              file.Fields[authrpc.UploadFieldHash],
			DeclaredSizeBytes: declaredSize,
			WorkspaceID:       workspaceID,
		}
		buf := make([]byte, blobUploadReadChunkSize)
		resp, err := svc.uploadBlobStream(ctx, header, func() ([]byte, error) {
			if file.Body == nil {
				return nil, io.EOF
			}
			n, rErr := file.Body.Read(buf)
			if n > 0 {
				return buf[:n], nil
			}
			return nil, rErr
		}, true)
		if err != nil {
			if errors.Is(err, errBlobUnsealed) {
				return backendrpc.UploadBlobResponse{}, rpc.Error(http.StatusBadRequest, authrpc.CodeUnsealedData, "payload must be a sealed cryptobox envelope")
			}
			return backendrpc.UploadBlobResponse{}, mapGRPCError(ctx, err)
		}
		auditFromContext(ctx, svc.store, "blob.put", "blob", resp.Hash)
		return resp, nil
	}
}

func downloadBlobWireHandler(svc *blobServer) func(context.Context, backendrpc.DownloadBlobRequest, *rpc.StreamWriter[backendrpc.DownloadBlobChunk]) error {
	return func(ctx context.Context, req backendrpc.DownloadBlobRequest, w *rpc.StreamWriter[backendrpc.DownloadBlobChunk]) error {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return err
		}
		if err := validateNames(req.WorkspaceID); err != nil {
			return err
		}
		if err := svc.downloadBlobStream(ctx, req, func(data []byte) error {
			return w.Send(backendrpc.DownloadBlobChunk{Data: data})
		}); err != nil {
			return mapGRPCError(ctx, err)
		}
		return nil
	}
}

type watchPairingSlots struct {
	mu      sync.Mutex
	perIP   map[string]int
	perCode map[string]int
}

func newWatchPairingSlots() *watchPairingSlots {
	return &watchPairingSlots{
		perIP:   make(map[string]int),
		perCode: make(map[string]int),
	}
}

func (s *watchPairingSlots) acquire(ip, code string) (func(), bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.perIP[ip] >= maxWatchPairingPerIP || s.perCode[code] >= maxWatchPairingPerCode {
		return nil, false
	}
	s.perIP[ip]++
	s.perCode[code]++
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.perIP[ip] <= 1 {
				delete(s.perIP, ip)
			} else {
				s.perIP[ip]--
			}
			if s.perCode[code] <= 1 {
				delete(s.perCode, code)
			} else {
				s.perCode[code]--
			}
		})
	}, true
}

func watchPairingPublicHandler(cfg Config, rawAuth *authServer, stop *stopSignal, watchPing time.Duration, times timing) http.Handler {
	slots := newWatchPairingSlots()
	poll := times.watchPairingPoll
	if poll <= 0 {
		poll = time.Second
	}
	maxLife := times.watchPairingMaxLife
	if maxLife <= 0 {
		maxLife = maxWatchPairingLifetime
	}
	var stopCh <-chan struct{}
	if stop != nil {
		stopCh = stop.sent
	}
	binding := rpc.NewBinding(authrpc.PublicStreamRegistry)
	rpc.HandleStream(binding, authrpc.WatchPairingStatus, func(ctx context.Context, req backendrpc.WatchPairingStatusRequest, w *rpc.StreamWriter[backendrpc.PairingStatusEvent]) error {
		code := strings.TrimSpace(req.DeviceID)
		if err := validateNames(code); err != nil {
			return err
		}
		if code == "" {
			return rpc.Error(http.StatusBadRequest, "invalid_argument", "invalid request")
		}
		ip := clientAddressFromContext(ctx)
		if ip == "" {
			ip = "unknown"
		}
		release, ok := slots.acquire(ip, code)
		if !ok {
			setRetryAfter(ctx, 1)
			return rpc.Error(http.StatusTooManyRequests, "resource_exhausted", "rate limit exceeded")
		}
		defer release()
		lifeCtx, cancel := context.WithTimeout(ctx, maxLife)
		defer cancel()
		err := rawAuth.watchPairingStatus(lifeCtx, req, stopCh, poll, func(ev backendrpc.PairingStatusEvent) error {
			return w.Send(ev)
		})
		if err != nil {
			return mapGRPCError(ctx, err)
		}
		return nil
	})
	binding.Activate()
	var rpcOpts []rpc.HTTPHandlerOption
	if appOrigin := strings.TrimSpace(cfg.AppOrigin); appOrigin != "" && appOrigin != "*" {
		rpcOpts = append(rpcOpts, rpc.WithTrustedOrigins(appOrigin))
	}
	if watchPing > 0 {
		rpcOpts = append(rpcOpts, rpc.WithPingInterval(watchPing))
	}
	return binding.HTTPHandler(rpcOpts...)
}

type wireMount struct {
	server *wire.Server
	reg    *rpc.Registry
}

func combinedRPCHandler(cfg Config, syncWire *wire.Server, mounts []wireMount, rawAuth *authServer, stop *stopSignal, watchPing time.Duration, times timing) http.Handler {
	syncInner := wireRPCHandler(cfg, syncWire, watchPing)
	var watchPairingInner http.Handler
	if rawAuth != nil {
		watchPairingInner = watchPairingPublicHandler(cfg, rawAuth, stop, watchPing, times)
	}
	routes := make(map[string]http.Handler)
	for _, m := range mounts {
		if m.server == nil || m.reg == nil {
			continue
		}
		wrapped := m.server.Wrap(wireRPCHandler(cfg, m.server, watchPing))
		for _, name := range m.reg.RPCNames() {
			routes[name] = wrapped
		}
	}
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
		if origin := r.Header.Get("Origin"); origin != "" && needsOriginBridge(origin, cfg) {
			r = r.Clone(r.Context())
			r.Header.Del("Origin")
			r.Header.Del("Sec-Fetch-Site")
		}
		name := strings.TrimPrefix(r.URL.Path, "/_fw/rpc/")
		if name == authrpc.ProcWatchPairingStatus && watchPairingInner != nil {
			watchPairingInner.ServeHTTP(pw, r)
			return
		}
		if h, ok := routes[name]; ok {
			h.ServeHTTP(pw, r)
			return
		}
		syncInner.ServeHTTP(pw, r)
	})
}

func wireRPCHandler(cfg Config, wireServer *wire.Server, watchPing time.Duration) http.Handler {
	var rpcOpts []rpc.HTTPHandlerOption
	if appOrigin := strings.TrimSpace(cfg.AppOrigin); appOrigin != "" && appOrigin != "*" {
		rpcOpts = append(rpcOpts, rpc.WithTrustedOrigins(appOrigin))
	}
	if watchPing > 0 {
		rpcOpts = append(rpcOpts, rpc.WithPingInterval(watchPing))
	}
	return wireServer.Binding().HTTPHandler(rpcOpts...)
}
