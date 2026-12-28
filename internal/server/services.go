// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// serverServices groups the service instances shared by HTTP and Wire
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

// pairingOnlyAuthServer wraps an authServiceServer and disables open Register
// when cfg.RegistrationOpen is false. Login stays enabled.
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

// authUserForToken resolves a bearer token to the account it authenticates.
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
	now := time.Now().UTC()
	if claims, ok := verifySessionClaims(cfg, token, "access", now); ok {
		if store != nil {
			if deleted, err := store.AccountDeleted(claims.Sub); err != nil || deleted {
				return AuthUser{}, false
			}
			refreshArrived(store, claims, now)
		}
		return AuthUser{ID: claims.Sub, Token: token}, true
	}
	return AuthUser{}, false
}

// TokenForDisplay returns the auto-generated access token when one was created.
func (c Config) TokenForDisplay() string {
	if c.GeneratedToken {
		return c.Token
	}
	return ""
}

// matchesStaticToken reports whether token matches the configured static server token.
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
