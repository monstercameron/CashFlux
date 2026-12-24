// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/GoGRPCBridge/pkg/grpctunnel"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/status"
)

// syncTransferLog records each sync RPC that crosses the wire so an operator can confirm transfers
// happen and, for a workspace push, see the payload size and whether it arrived as client-side
// ciphertext (a cryptobox envelope) or as plaintext JSON. It writes to stderr in the same key="value"
// style as the tunnel's own logs.
var syncTransferLog = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

// atRest classifies a pushed dataset: a cryptobox envelope means the server stores ciphertext only
// (zero-knowledge); anything else is readable by the server.
func atRest(dataset []byte) string {
	if len(dataset) == 0 {
		return "none"
	}
	if cryptobox.IsEnvelope(dataset) {
		return "ciphertext(encrypted)"
	}
	return "PLAINTEXT(not-encrypted)"
}

// syncTransferInterceptor logs every sync RPC after it runs: the method, the authenticated user, and
// — for PutWorkspace — the workspace, byte count, and encryption status of the dataset.
func syncTransferInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		attrs := []any{"event", "sync_transfer", "method", info.FullMethod, "dur_ms", time.Since(start).Milliseconds()}
		if u, ok := AuthUserFromContext(ctx); ok {
			attrs = append(attrs, "user", u.ID)
		}
		if pr, ok := req.(backendrpc.PutWorkspaceRequest); ok {
			attrs = append(attrs, "workspace", pr.Workspace.ID, "dataset_bytes", len(pr.Dataset), "at_rest", atRest(pr.Dataset))
		}
		if err != nil {
			attrs = append(attrs, "error", err.Error())
			syncTransferLog.Error("sync rpc", attrs...)
		} else {
			syncTransferLog.Info("sync rpc", attrs...)
		}
		return resp, err
	}
}

// grpcMaxMessageBytes returns the gRPC send/receive ceiling. Because CashFlux's
// JSON gRPC codec base64-encodes binary snapshots (+33% expansion), the default
// gRPC limit (4 MiB) previously rejected snapshots above ~3 MiB even when
// GRPCReadLimitBytes and BlobSyncSnapshotMaxBytes allowed 16–32 MiB.
func grpcMaxMessageBytes(cfg Config) int {
	limit := int(cfg.GRPCReadLimitBytes)
	if limit < 48<<20 {
		limit = 48 << 20
	}
	return limit
}

// serverServices groups the service instances shared by /grpc, HTTP, and Wire
// so limits, watch streams, rate limiters, and caches count together across
// all transports.
type serverServices struct {
	blobSync    *BlobSyncService
	auth        authServiceServer
	rawAuth     *authServer
	account     *accountServer
	blob        *blobServer
	ai          *AIService
	billing     *billingServer
	authLimiter *fixedWindowLimiter
}

func newServerServices(store *Store, cfg Config) serverServices {
	rawAuth := newAuthService(store, cfg)
	var authLimiter *fixedWindowLimiter
	if cfg.AuthRateLimitPerMinute > 0 {
		authLimiter = newFixedWindowLimiter(cfg.AuthRateLimitPerMinute)
	}
	return serverServices{
		blobSync:    NewBlobSyncService(store, cfg),
		auth:        wrapRegistrationPolicy(rawAuth, cfg),
		rawAuth:     rawAuth,
		account:     newAccountService(store, cfg),
		blob:        newBlobService(store, cfg),
		ai:          newAIService(store, cfg),
		billing:     newBillingService(store, cfg),
		authLimiter: authLimiter,
	}
}

// NewGRPCBridgeHandler builds the gRPC-over-WebSocket handler with every service.
func NewGRPCBridgeHandler(cfg Config, stores ...*Store) http.Handler {
	var store *Store
	if len(stores) > 0 {
		store = stores[0]
	}
	return newGRPCBridgeHandlerWithServices(cfg, store, newServerServices(store, cfg))
}

// newGRPCBridgeHandler takes the blind sync service from outside. The Wire calls
// use the same one, so that a device that watches over the old connection hears
// of a change that came in over the new one, and both count against one limit.
func newGRPCBridgeHandler(cfg Config, store *Store, blobSync *BlobSyncService) http.Handler {
	svc := newServerServices(store, cfg)
	if blobSync != nil {
		svc.blobSync = blobSync
	}
	return newGRPCBridgeHandlerWithServices(cfg, store, svc)
}

func newGRPCBridgeHandlerWithServices(cfg Config, store *Store, svc serverServices) http.Handler {
	// Fill in a server-generated session-signing key when the operator configured
	// none, so signing can never fall back to a credential the clients hold.
	// A failure here is not fatal: the deployment keeps serving, and
	// sessionSigningSecret returns nothing, so session issue fails closed rather
	// than silently signing with something guessable.
	if resolved, err := ResolveSessionKey(cfg, store); err == nil {
		cfg = resolved
	} else if cfg.Logger != nil {
		cfg.Logger.Error("session signing key unavailable; sessions cannot be issued", "err", err)
	}
	maxMsg := grpcMaxMessageBytes(cfg)
	grpcServer := grpc.NewServer(
		grpc.MaxRecvMsgSize(maxMsg),
		grpc.MaxSendMsgSize(maxMsg),
		grpc.ChainUnaryInterceptor(RequestIDUnaryInterceptor(), AuthUnaryInterceptor(grpcTokenValidator(cfg, store)), LoggingUnaryInterceptor(cfg.Logger, cfg.Metrics), CloudEntitlementUnaryInterceptor(cfg, store)),
		grpc.ChainStreamInterceptor(RequestIDStreamInterceptor(), AuthStreamInterceptor(grpcTokenValidator(cfg, store)), LoggingStreamInterceptor(cfg.Logger, cfg.Metrics), CloudEntitlementStreamInterceptor(cfg, store)),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             20 * time.Second,
			PermitWithoutStream: false,
		}),
	)
	RegisterSyncServiceServer(grpcServer, NewSyncServiceWithLimits(store, cfg.GRPCMaxStreamsPerUser, cfg.Metrics))
	RegisterBlobSyncServiceServer(grpcServer, svc.blobSync)
	RegisterAIServiceServer(grpcServer, svc.ai)
	RegisterAuthServiceServer(grpcServer, svc.auth)
	RegisterAccountServiceServer(grpcServer, svc.account)
	RegisterBillingServiceServer(grpcServer, svc.billing)
	RegisterBlobServiceServer(grpcServer, svc.blob)
	readLimit := cfg.GRPCReadLimitBytes
	if readLimit <= 0 {
		readLimit = int64(maxMsg)
	}
	return grpctunnel.Wrap(grpcServer,
		grpctunnel.WithOriginCheck(func(r *http.Request) bool { return grpcBridgeOriginAllowed(r, cfg) }),
		grpctunnel.WithReadLimitBytes(readLimit),
		grpctunnel.WithKeepalive(cfg.GRPCKeepaliveInterval, cfg.GRPCIdleTimeout),
		grpctunnel.WithMaxActiveConnections(cfg.GRPCMaxActiveConnections),
		grpctunnel.WithMaxConnectionsPerClient(cfg.GRPCMaxConnectionsPerClient),
		grpctunnel.WithMaxUpgradesPerClientPerMinute(cfg.GRPCMaxUpgradesPerClientPerMinute),
	)
}

// NewSyncBridgeHandler builds a GoGRPCBridge WebSocket handler that exposes ONLY the data-sync
// gRPC service (SyncService) — no AIService, no HTTP site. It is the embeddable slice of the
// server for hosts that want just the encrypted workspace-sync engine over gRPC-over-WebSocket,
// reusing the same auth (token), request-ID, logging, entitlement, and keepalive machinery as the
// full bridge so an existing CashFlux frontend syncs against it unchanged.
func NewSyncBridgeHandler(cfg Config, stores ...*Store) http.Handler {
	var store *Store
	if len(stores) > 0 {
		store = stores[0]
	}
	// Fill in a server-generated session-signing key when the operator configured
	// none, so signing can never fall back to a credential the clients hold.
	// A failure here is not fatal: the deployment keeps serving, and
	// sessionSigningSecret returns nothing, so session issue fails closed rather
	// than silently signing with something guessable.
	if resolved, err := ResolveSessionKey(cfg, store); err == nil {
		cfg = resolved
	} else if cfg.Logger != nil {
		cfg.Logger.Error("session signing key unavailable; sessions cannot be issued", "err", err)
	}
	maxMsg := grpcMaxMessageBytes(cfg)
	grpcServer := grpc.NewServer(
		grpc.MaxRecvMsgSize(maxMsg),
		grpc.MaxSendMsgSize(maxMsg),
		grpc.ChainUnaryInterceptor(RequestIDUnaryInterceptor(), AuthUnaryInterceptor(grpcTokenValidator(cfg, store)), syncTransferInterceptor(), LoggingUnaryInterceptor(cfg.Logger, cfg.Metrics), CloudEntitlementUnaryInterceptor(cfg, store)),
		grpc.ChainStreamInterceptor(RequestIDStreamInterceptor(), AuthStreamInterceptor(grpcTokenValidator(cfg, store)), LoggingStreamInterceptor(cfg.Logger, cfg.Metrics), CloudEntitlementStreamInterceptor(cfg, store)),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             20 * time.Second,
			PermitWithoutStream: false,
		}),
	)
	RegisterSyncServiceServer(grpcServer, NewSyncServiceWithLimits(store, cfg.GRPCMaxStreamsPerUser, cfg.Metrics))
	RegisterBlobSyncServiceServer(grpcServer, NewBlobSyncService(store, cfg))
	const customAuthEnabled = false // SyncService + BlobSync only — no AuthServiceServer registered on this bridge
	readLimit := cfg.GRPCReadLimitBytes
	if readLimit <= 0 {
		readLimit = int64(maxMsg)
	}
	tunnel := grpctunnel.Wrap(grpcServer,
		grpctunnel.WithOriginCheck(func(r *http.Request) bool { return grpcBridgeOriginAllowed(r, cfg) }),
		grpctunnel.WithReadLimitBytes(readLimit),
		grpctunnel.WithKeepalive(cfg.GRPCKeepaliveInterval, cfg.GRPCIdleTimeout),
		grpctunnel.WithMaxActiveConnections(cfg.GRPCMaxActiveConnections),
		grpctunnel.WithMaxConnectionsPerClient(cfg.GRPCMaxConnectionsPerClient),
		grpctunnel.WithMaxUpgradesPerClientPerMinute(cfg.GRPCMaxUpgradesPerClientPerMinute),
	)
	// The sync engine's contract is the /grpc tunnel plus the /v1/version discovery handshake: the
	// frontend GETs /v1/version to confirm the backend is reachable and learn its auth mode before it
	// will connect. /v1/me supplies the authenticated identity required to scope sync writes. Billing
	// stays disabled on this bridge, with no portal/OAuth/blob HTTP surface.
	mux := http.NewServeMux()
	mux.Handle("/grpc", tunnel)
	mux.HandleFunc("OPTIONS /v1/version", handleCORSPreflight(cfg))
	mux.HandleFunc("OPTIONS /v1/me", handleCORSPreflight(cfg))
	mux.HandleFunc("GET /v1/me", handleBridgeMe(cfg, store))
	mux.HandleFunc("GET /v1/version", func(w http.ResponseWriter, r *http.Request) {
		if !writeCORS(w, r, cfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		writeJSON(w, VersionResponse{
			APIVersion:          APIVersion,
			MinClientAPIVersion: MinClientAPIVersion,
			AuthMode:            cfg.AuthMode,
			BillingEnabled:      cfg.Billing,
			AuthProviders:       cfg.OAuthProviderNames(),
			PaymentProviders:    cfg.ConfiguredPaymentProviders(),
			Offer:               cfg.AdvertisedCloudOffer(),
			CustomAuthEnabled:   customAuthEnabled,
		})
	})
	return mux
}

// pairingOnlyAuthServer wraps an AuthServiceServer and disables Register
// (open username/password self-signup) permanently: NewSyncAndAuthBridgeHandler's
// embedding is a single-owner, invite-only deployment — every account
// creation must go through admin approval (RequestDevicePairing +
// the admin console's approve action, TODOS.md C454), never open self-signup.
// Login stays enabled: once a device completes the pairing bootstrap and
// calls SetPassword, Login is exactly how every subsequent visit signs back
// in — disabling it would make SetPassword pointless.
type pairingOnlyAuthServer struct {
	authServiceServer
}

func (pairingOnlyAuthServer) Register(context.Context, backendrpc.RegisterRequest) (backendrpc.TokenPairResponse, error) {
	return backendrpc.TokenPairResponse{}, status.Error(codes.Unimplemented, "open self-service enrollment is not available on this server")
}

func wrapRegistrationPolicy(service authServiceServer, cfg Config) authServiceServer {
	if cfg.RegistrationOpen {
		return service
	}
	return pairingOnlyAuthServer{service}
}

func authServiceForRegistrationPolicy(store *Store, cfg Config) authServiceServer {
	return wrapRegistrationPolicy(newAuthService(store, cfg), cfg)
}

// NewSyncAndAuthBridgeHandler builds a GoGRPCBridge WebSocket handler exposing
// SyncService + AuthService + BlobService — no AIService, no
// AccountService/BillingService, no HTTP site. It is the embeddable slice for
// a host that wants the full per-person sync engine (admin-approved device
// pairing, device sessions, artifact transfer) with NO billing/tier concept:
// every enrolled account gets full access, gated only by admin approval at
// account creation and by cfg's ordinary storage caps thereafter (see
// pkg/embed.NewSyncAndAuthBridge). AuthService's Register (open
// username/password self-signup) is deliberately disabled — see
// pairingOnlyAuthServer.
//
// The CloudEntitlement interceptors stay in the chain even though this
// deployment has no billing: with cfg.Billing == false, IsCloudActive is a
// no-op past the suspension check (see entitlements.go), so keeping them costs
// nothing and gives the operator a working moderation lever — suspend a
// user's row and their Sync/Blob calls start failing — for free. AuthService's
// pre-auth methods are already exempt from both checks via
// authInterceptorSkipMethods.
func NewSyncAndAuthBridgeHandler(cfg Config, stores ...*Store) http.Handler {
	var store *Store
	if len(stores) > 0 {
		store = stores[0]
	}
	// Fill in a server-generated session-signing key when the operator configured
	// none, so signing can never fall back to a credential the clients hold.
	// A failure here is not fatal: the deployment keeps serving, and
	// sessionSigningSecret returns nothing, so session issue fails closed rather
	// than silently signing with something guessable.
	if resolved, err := ResolveSessionKey(cfg, store); err == nil {
		cfg = resolved
	} else if cfg.Logger != nil {
		cfg.Logger.Error("session signing key unavailable; sessions cannot be issued", "err", err)
	}
	maxMsg := grpcMaxMessageBytes(cfg)
	grpcServer := grpc.NewServer(
		grpc.MaxRecvMsgSize(maxMsg),
		grpc.MaxSendMsgSize(maxMsg),
		grpc.ChainUnaryInterceptor(RequestIDUnaryInterceptor(), AuthUnaryInterceptor(grpcTokenValidator(cfg, store)), syncTransferInterceptor(), LoggingUnaryInterceptor(cfg.Logger, cfg.Metrics), CloudEntitlementUnaryInterceptor(cfg, store)),
		grpc.ChainStreamInterceptor(RequestIDStreamInterceptor(), AuthStreamInterceptor(grpcTokenValidator(cfg, store)), LoggingStreamInterceptor(cfg.Logger, cfg.Metrics), CloudEntitlementStreamInterceptor(cfg, store)),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             20 * time.Second,
			PermitWithoutStream: false,
		}),
	)
	RegisterSyncServiceServer(grpcServer, NewSyncServiceWithLimits(store, cfg.GRPCMaxStreamsPerUser, cfg.Metrics))
	RegisterBlobSyncServiceServer(grpcServer, NewBlobSyncService(store, cfg))
	RegisterAuthServiceServer(grpcServer, pairingOnlyAuthServer{newAuthService(store, cfg)})
	RegisterBlobServiceServer(grpcServer, newBlobService(store, cfg))
	readLimit := cfg.GRPCReadLimitBytes
	if readLimit <= 0 {
		readLimit = int64(maxMsg)
	}
	tunnel := grpctunnel.Wrap(grpcServer,
		grpctunnel.WithOriginCheck(func(r *http.Request) bool { return grpcBridgeOriginAllowed(r, cfg) }),
		grpctunnel.WithReadLimitBytes(readLimit),
		grpctunnel.WithKeepalive(cfg.GRPCKeepaliveInterval, cfg.GRPCIdleTimeout),
		grpctunnel.WithMaxActiveConnections(cfg.GRPCMaxActiveConnections),
		grpctunnel.WithMaxConnectionsPerClient(cfg.GRPCMaxConnectionsPerClient),
		grpctunnel.WithMaxUpgradesPerClientPerMinute(cfg.GRPCMaxUpgradesPerClientPerMinute),
	)
	// Same discovery contract as NewSyncBridgeHandler: the /grpc tunnel plus
	// /v1/version so the frontend can confirm reachability and auth mode
	// before connecting, and /v1/me so it can bind queued writes to the
	// authenticated account. Billing is disabled on this bridge.
	mux := http.NewServeMux()
	mux.Handle("/grpc", tunnel)
	mux.HandleFunc("OPTIONS /v1/version", handleCORSPreflight(cfg))
	mux.HandleFunc("OPTIONS /v1/me", handleCORSPreflight(cfg))
	mux.HandleFunc("GET /v1/me", handleBridgeMe(cfg, store))
	mux.HandleFunc("GET /v1/version", func(w http.ResponseWriter, r *http.Request) {
		if !writeCORS(w, r, cfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		writeJSON(w, VersionResponse{
			APIVersion:          APIVersion,
			MinClientAPIVersion: MinClientAPIVersion,
			AuthMode:            cfg.AuthMode,
			BillingEnabled:      cfg.Billing,
			AuthProviders:       cfg.OAuthProviderNames(),
			PaymentProviders:    cfg.ConfiguredPaymentProviders(),
			Offer:               cfg.AdvertisedCloudOffer(),
			CustomAuthEnabled:   true,  // AuthServiceServer (pairing-only) is registered on this bridge
			RegistrationOpen:    false, // Register is blocked — see pairingOnlyAuthServer
		})
	})
	return mux
}

// handleBridgeMe shares the full server's identity and CORS behavior without
// exposing billing from an embedded sync bridge. When no store is available,
// identity is still resolved from the bearer token and only the user ID is
// returned.
func handleBridgeMe(cfg Config, store *Store) http.HandlerFunc {
	meCfg := cfg
	meCfg.Billing = false
	if store != nil {
		return handleMe(meCfg, store)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !writeCORS(w, r, meCfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		user, ok := httpBearerUser(r, meCfg, nil)
		if !ok {
			writeErrorJSON(w, ErrorReasonUnauthenticated, "missing bearer token")
			return
		}
		writeJSON(w, struct {
			UserID string `json:"userId"`
		}{UserID: user.ID})
	}
}

// grpcBridgeOriginAllowed keeps an explicitly configured cross-origin client
// working while also allowing a client served by this very server. The latter
// is the hosted-app path and mirrors writeCORS's same-request-origin rule.
func grpcBridgeOriginAllowed(r *http.Request, cfg Config) bool {
	if r == nil {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	return allowedOrigin(origin, cfg.AppOrigin) || sameRequestOrigin(origin, r, cfg)
}

func grpcTokenValidator(cfg Config, store *Store) TokenValidator {
	return func(_ context.Context, token string) (AuthUser, error) {
		user, ok := authUserForToken(strings.TrimSpace(token), cfg, store)
		if !ok {
			return AuthUser{}, http.ErrNoCookie
		}
		return user, nil
	}
}

// authUserForToken resolves a bearer token to the account it authenticates.
//
// store is consulted only on the session-JWT branch, and only to ask whether
// that account has been deleted. A session token stays cryptographically valid
// for its full 15-minute life no matter what happens to the account behind it,
// so without this a credential minted before a deletion keeps authenticating
// afterwards. A nil store skips the check rather than failing closed, because
// several constructors legitimately build a token-only bridge with no store.
func authUserForToken(token string, cfg Config, store *Store) (AuthUser, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return AuthUser{}, false
	}
	expected := strings.TrimSpace(cfg.Token)
	if expected != "" && subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1 {
		return authUserFromToken(token), true
	}
	expectedHash := strings.TrimSpace(cfg.TokenSHA256)
	if expectedHash != "" {
		sum := sha256.Sum256([]byte(token))
		got := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(got), []byte(expectedHash)) == 1 {
			return authUserFromToken(token), true
		}
	}
	// A signed session-JWT access token is checked regardless of cfg.AuthMode.
	// This used to be gated on AuthMode=="oauth" (third-party OAuth "cloud"
	// sign-in, the only source of these JWTs when that gate was written), but
	// AuthService (TODOS.md C418) mints the exact same JWT shape for "Custom
	// Sync" password/pairing enrollment, whose entire premise is working
	// against a plain self-hosted server with AuthMode=="token" and NO OAuth
	// provider configured — that's what "a fixed, built-in server endpoint"
	// (C419) means. Leaving the oauth-only gate in place made a self-hosted
	// Custom Sync session look "signed in" (Register/Login/RedeemPairingCode/
	// RefreshToken are all interceptor-exempt, see authinterceptor_skip.go)
	// while every OTHER authenticated call it needs — ListDevices,
	// AccountService.GetEntitlement, and the SyncService/BlobService calls
	// that are the actual point of syncing — was silently rejected
	// Unauthenticated, eventually degrading to local-only (C427) with no
	// visible error. This check is purely additive: it only ever matches a
	// token that already failed the static cfg.Token/TokenSHA256 comparison
	// above AND verifies against cfg.SessionKey (falling back to MasterKey,
	// same as every other session-signing call site), so a self-host
	// deployment that never issues any AuthService session has nothing new to
	// accept.
	if userID, ok := verifySessionToken(cfg, token, "access", time.Now().UTC()); ok {
		if store != nil {
			if deleted, err := store.AccountDeleted(userID); err != nil || deleted {
				// Err on the side of refusing: a lookup failure here means we
				// cannot say whether this account still exists, and honouring a
				// credential we cannot check is the failure mode this guards.
				return AuthUser{}, false
			}
		}
		return AuthUser{ID: userID, Token: token}, true
	}
	return AuthUser{}, false
}

func (c Config) TokenForDisplay() string {
	if c.GeneratedToken {
		return c.Token
	}
	return ""
}

// matchesStaticToken reports whether token is the configured static server token
// (plaintext CASHFLUX_SERVER_TOKEN or its sha256 CASHFLUX_SERVER_TOKEN_SHA256).
// In self-host token mode, possessing this token IS operator authority — so
// operator-only surfaces (audit, metrics) accept it without also requiring the
// token's synthetic id to be listed in AdminUserIDs. Constant-time throughout.
func (c Config) matchesStaticToken(token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	if expected := strings.TrimSpace(c.Token); expected != "" &&
		subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1 {
		return true
	}
	if expectedHash := strings.TrimSpace(c.TokenSHA256); expectedHash != "" {
		sum := sha256.Sum256([]byte(token))
		if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(expectedHash)) == 1 {
			return true
		}
	}
	return false
}
