// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWire/wire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// stopSignal tells every stream of news at once that it has to end.
type stopSignal struct {
	sent chan struct{} // is closed when it is time
	once sync.Once
}

func newStopSignal() *stopSignal { return &stopSignal{sent: make(chan struct{})} }

// send may be called more than once, and on nil.
func (s *stopSignal) send() {
	if s != nil {
		s.once.Do(func() { close(s.sent) })
	}
}

func syncRPCStreamOptions(cfg Config, store *Store, svc *BlobSyncService, stop *stopSignal) []wire.Option {
	checkAccess := watchAccessCheck(cfg, store)
	return []wire.Option{
		wire.WithStream(syncrpc.Watch, func(ctx context.Context, req backendrpc.WatchRequest, w *rpc.StreamWriter[backendrpc.WatchEvent]) error {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return err
			}
			if err := validateNames(req.Workspace); err != nil {
				return err
			}
			if err := svc.watchLoop(ctx, req, stop.sent, checkAccess, w.Send); err != nil {
				return mapGRPCError(ctx, err)
			}
			return nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncWatch)),
	}
}

// watchAccessCheck asks again what the authenticator and admission asked when the stream began.
func watchAccessCheck(cfg Config, store *Store) func(context.Context, AuthUser) error {
	return func(ctx context.Context, u AuthUser) error {
		token, _ := bearerTokenFromHeader(http.Header{"Authorization": {rpc.RequestHeader(ctx, "Authorization")}})
		if !cfg.matchesStaticToken(token) {
			if _, open, err := openSignIn(cfg, store, token, time.Now().UTC()); err != nil {
				return status.Error(codes.Internal, "sign-in check failed")
			} else if !open {
				return status.Error(codes.Unauthenticated, "the sign-in has ended")
			}
		}
		if skipsEntitlementCheck(backendrpc.MethodBlobSyncWatch) {
			return nil
		}
		active, err := IsCloudActive(ctx, cfg, store, u)
		if err != nil {
			return err
		}
		if active {
			return nil
		}
		return status.Error(codes.PermissionDenied, "cloud entitlement is not active")
	}
}

// handleWatchPreflightOrForeignOrigin wraps handleStreamPreflightOrForeignOrigin
// for the blind-sync Watch stream path.
func handleWatchPreflightOrForeignOrigin(w http.ResponseWriter, r *http.Request, cfg Config) bool {
	return handleStreamPreflightOrForeignOrigin(w, r, cfg, "/_fw/rpc/"+syncrpc.ProcWatch)
}

// handleStreamPreflightOrForeignOrigin runs before Wire's earlyRPC stream/upload
// admission because earlyRPC runs Protect on every HTTP method matching a
// registered stream or upload path (including CORS OPTIONS preflight without a
// token).
func handleStreamPreflightOrForeignOrigin(w http.ResponseWriter, r *http.Request, cfg Config, paths ...string) bool {
	if !slices.Contains(paths, r.URL.Path) {
		return false
	}
	if !writeCORS(w, r, cfg) {
		w.Header().Set("Cache-Control", "private, no-store")
		writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
		return true
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Header.Get("Origin") != "" {
			w.Header().Set("Access-Control-Allow-Headers", syncRPCAllowHeaders)
			w.Header().Set("Access-Control-Allow-Methods", syncRPCAllowMethods)
			w.Header().Set("Access-Control-Expose-Headers", syncRPCExposeHeaders)
		}
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}
