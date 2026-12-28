// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWire/identity"
	"github.com/monstercameron/GoWebFrameWire/wire"
)

// authOnlyAdmission requires a verified bearer session from tokenAuthenticator
// while skipping the cloud-entitlement check. This matches the existing HTTP
// rules for billing (so lapsed users can renew/manage/check status), account
// export/deletion, and pairing-code minting; each handler still applies its
// own suspension and ownership checks.
func authOnlyAdmission() wire.Admission {
	return func(_ context.Context, p identity.Principal) identity.Outcome {
		if strings.TrimSpace(p.Subject) == "" {
			return identity.Unauthenticated()
		}
		return identity.Allow()
	}
}

func accountRPCProcedureOptions(cfg Config, store *Store, svc serverServices) []wire.Option {
	billing := svc.billing
	if billing == nil {
		billing = newBillingService(store, cfg)
	}
	admit := authOnlyAdmission()
	return []wire.Option{
		wire.WithProcedure(accountrpc.BillingCreateCheckoutSession, wireBillingCheckoutHandler(store, billing), admit),
		wire.WithProcedure(accountrpc.BillingCreatePortalSession, wireBillingPortalHandler(store, billing), admit),
		wire.WithProcedure(accountrpc.BillingGetStatus, wireBillingStatusHandler(billing), admit),
		wire.WithProcedure(accountrpc.AccountExport, wireAccountExportHandler(store), admit),
		wire.WithProcedure(accountrpc.AccountDelete, wireAccountDeleteHandler(cfg, store), admit),
		wire.WithProcedure(accountrpc.MintPairingCode, wireMintPairingCodeHandler(cfg, store, svc.authLimiter), admit),
	}
}

func wireBillingCheckoutHandler(store *Store, billing *billingServer) func(context.Context, backendrpc.CreateCheckoutSessionRequest) (backendrpc.CreateCheckoutSessionResponse, error) {
	return func(ctx context.Context, req backendrpc.CreateCheckoutSessionRequest) (backendrpc.CreateCheckoutSessionResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.CreateCheckoutSessionResponse{}, err
		}
		user, _ := AuthUserFromContext(ctx)
		if berr := billing.checkShownOffer(req.Offer); berr != nil {
			return backendrpc.CreateCheckoutSessionResponse{}, wireBillingError(berr)
		}
		provider, trialDays, berr := billing.prepareCheckout(ctx, user.ID, req.Provider, req.Plan, true)
		if berr != nil {
			return backendrpc.CreateCheckoutSessionResponse{}, wireBillingError(berr)
		}
		route := "/_fw/rpc/" + accountrpc.ProcBillingCreateCheckoutSession
		key := strings.TrimSpace(rpc.RequestHeader(ctx, accountrpc.IdempotencyKeyHeader))
		requestHash := billingCheckoutRequestHash(user.ID, provider.Name(), req.Plan, req.Offer)
		if raw, replayed, rerr := lookupWireIdempotency(store, user.ID, route, key, requestHash); rerr != nil {
			return backendrpc.CreateCheckoutSessionResponse{}, rerr
		} else if replayed {
			var cached backendrpc.CreateCheckoutSessionResponse
			if json.Unmarshal(raw, &cached) == nil {
				return cached, nil
			}
		}
		sessionURL, berr := billing.runCheckout(ctx, provider, user.ID, req.Plan, trialDays)
		if berr != nil {
			return backendrpc.CreateCheckoutSessionResponse{}, wireBillingError(berr)
		}
		resp := backendrpc.CreateCheckoutSessionResponse{CheckoutURL: sessionURL}
		if err := saveWireIdempotency(store, user.ID, route, key, requestHash, resp); err != nil {
			return backendrpc.CreateCheckoutSessionResponse{}, err
		}
		return resp, nil
	}
}

func wireBillingPortalHandler(store *Store, billing *billingServer) func(context.Context, backendrpc.CreatePortalSessionRequest) (backendrpc.CreatePortalSessionResponse, error) {
	return func(ctx context.Context, _ backendrpc.CreatePortalSessionRequest) (backendrpc.CreatePortalSessionResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.CreatePortalSessionResponse{}, err
		}
		user, _ := AuthUserFromContext(ctx)
		provider, sub, berr := billing.preparePortal(user.ID)
		if berr != nil {
			return backendrpc.CreatePortalSessionResponse{}, wireBillingError(berr)
		}
		route := "/_fw/rpc/" + accountrpc.ProcBillingCreatePortalSession
		key := strings.TrimSpace(rpc.RequestHeader(ctx, accountrpc.IdempotencyKeyHeader))
		requestHash := billingRequestHash("portal", user.ID, provider.Name(), sub.ProviderCustomer)
		if raw, replayed, rerr := lookupWireIdempotency(store, user.ID, route, key, requestHash); rerr != nil {
			return backendrpc.CreatePortalSessionResponse{}, rerr
		} else if replayed {
			var cached backendrpc.CreatePortalSessionResponse
			if json.Unmarshal(raw, &cached) == nil {
				return cached, nil
			}
		}
		sessionURL, berr := billing.runPortal(ctx, provider, sub)
		if berr != nil {
			return backendrpc.CreatePortalSessionResponse{}, wireBillingError(berr)
		}
		resp := backendrpc.CreatePortalSessionResponse{PortalURL: sessionURL}
		if err := saveWireIdempotency(store, user.ID, route, key, requestHash, resp); err != nil {
			return backendrpc.CreatePortalSessionResponse{}, err
		}
		return resp, nil
	}
}

func wireBillingStatusHandler(billing *billingServer) func(context.Context, backendrpc.GetBillingStatusRequest) (backendrpc.GetBillingStatusResponse, error) {
	return func(ctx context.Context, _ backendrpc.GetBillingStatusRequest) (backendrpc.GetBillingStatusResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.GetBillingStatusResponse{}, err
		}
		user, _ := AuthUserFromContext(ctx)
		resp, berr := billing.getBillingStatus(user.ID)
		if berr != nil {
			return backendrpc.GetBillingStatusResponse{}, wireBillingError(berr)
		}
		return resp, nil
	}
}

func wireAccountExportHandler(store *Store) func(context.Context, backendrpc.ExportAccountRequest) (backendrpc.ExportAccountResponse, error) {
	return func(ctx context.Context, _ backendrpc.ExportAccountRequest) (backendrpc.ExportAccountResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.ExportAccountResponse{}, err
		}
		if store == nil {
			return backendrpc.ExportAccountResponse{}, rpc.Error(http.StatusPreconditionFailed, "failed_precondition", "precondition failed")
		}
		user, _ := AuthUserFromContext(ctx)
		export, found, err := store.ExportAccount(user.ID, timeNowUTC())
		if err != nil {
			return backendrpc.ExportAccountResponse{}, rpc.Error(http.StatusInternalServerError, "internal", "internal server error")
		}
		if !found {
			return backendrpc.ExportAccountResponse{}, rpc.Error(http.StatusNotFound, "not_found", "resource not found")
		}
		auditFromContext(ctx, store, "account.export", "user", user.ID)
		return exportToRPCResponse(export), nil
	}
}

func wireAccountDeleteHandler(cfg Config, store *Store) func(context.Context, backendrpc.DeleteOwnAccountRequest) (backendrpc.DeleteOwnAccountResponse, error) {
	return func(ctx context.Context, _ backendrpc.DeleteOwnAccountRequest) (backendrpc.DeleteOwnAccountResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.DeleteOwnAccountResponse{}, err
		}
		if store == nil {
			return backendrpc.DeleteOwnAccountResponse{}, rpc.Error(http.StatusPreconditionFailed, "failed_precondition", "precondition failed")
		}
		user, _ := AuthUserFromContext(ctx)
		deleted, err := deleteOwnAccountAndSweep(cfg, store, user.ID, func() {
			auditFromContext(ctx, store, "account.delete", "user", user.ID)
		})
		if err != nil {
			return backendrpc.DeleteOwnAccountResponse{}, wireOwnerOrDeleteError(err)
		}
		if !deleted {
			return backendrpc.DeleteOwnAccountResponse{}, rpc.Error(http.StatusNotFound, "not_found", "resource not found")
		}
		return backendrpc.DeleteOwnAccountResponse{Deleted: true}, nil
	}
}

func wireMintPairingCodeHandler(_ Config, store *Store, limiter *fixedWindowLimiter) func(context.Context, backendrpc.MintPairingCodeRequest) (backendrpc.MintPairingCodeResponse, error) {
	return func(ctx context.Context, _ backendrpc.MintPairingCodeRequest) (backendrpc.MintPairingCodeResponse, error) {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return backendrpc.MintPairingCodeResponse{}, err
		}
		if store == nil {
			return backendrpc.MintPairingCodeResponse{}, rpc.Error(http.StatusPreconditionFailed, "failed_precondition", "precondition failed")
		}
		if limiter != nil {
			ip := clientAddressFromContext(ctx)
			if ip == "" {
				ip = "unknown"
			}
			if !limiter.allow(ip, time.Now()) {
				setRetryAfter(ctx, 60)
				return backendrpc.MintPairingCodeResponse{}, rpc.Error(http.StatusTooManyRequests, "resource_exhausted", "rate limit exceeded")
			}
		}
		user, _ := AuthUserFromContext(ctx)
		code, expiresAt, err := mintOwnPairingCode(store, user.ID, timeNowUTC())
		if errors.Is(err, errAccountSuspended) {
			return backendrpc.MintPairingCodeResponse{}, rpc.Error(http.StatusForbidden, "permission_denied", "access denied")
		}
		if err != nil {
			return backendrpc.MintPairingCodeResponse{}, rpc.Error(http.StatusInternalServerError, "internal", "internal server error")
		}
		auditFromContext(ctx, store, "auth.pairing.mint", "user", user.ID)
		return backendrpc.MintPairingCodeResponse{Code: code, ExpiresAt: formatTime(expiresAt)}, nil
	}
}

// wireBillingError returns fixed generic status messages so provider error text
// (which could carry keys or personal data) never crosses Wire.
func wireBillingError(berr *billingOpError) error {
	switch berr.reason {
	case ErrorReasonInvalidArgument:
		return rpc.Error(http.StatusBadRequest, "invalid_argument", "invalid request")
	case ErrorReasonPermissionDenied:
		return rpc.Error(http.StatusForbidden, "permission_denied", "access denied")
	case ErrorReasonFailedPrecondition:
		return rpc.Error(http.StatusPreconditionFailed, "failed_precondition", "precondition failed")
	case ErrorReasonUpstreamUnavailable:
		return rpc.Error(http.StatusServiceUnavailable, "unavailable", "service temporarily unavailable")
	default:
		return rpc.Error(http.StatusInternalServerError, "internal", "internal server error")
	}
}

func wireOwnerOrDeleteError(err error) error {
	switch {
	case errors.Is(err, errOwnerOnly):
		return rpc.Error(http.StatusForbidden, "permission_denied", "only an owner can change an owner account")
	case errors.Is(err, errLastOwner):
		return rpc.Error(http.StatusPreconditionFailed, "failed_precondition", "this is the last active owner; make another account an owner first")
	case errors.Is(err, errOwnerNeedsSignIn):
		return rpc.Error(http.StatusPreconditionFailed, "failed_precondition", "this account needs a password or a linked sign-in service before it can be made an owner")
	default:
		return rpc.Error(http.StatusInternalServerError, "internal", "internal server error")
	}
}

func lookupWireIdempotency(store *Store, userID, route, key, requestHash string) ([]byte, bool, error) {
	if key == "" {
		return nil, false, nil
	}
	if len(key) > maxIdempotencyKeyLength {
		return nil, false, rpc.Error(http.StatusBadRequest, "invalid_argument", "invalid request")
	}
	result, ok, err := store.GetIdempotencyResult(userID, route, key)
	if err != nil {
		return nil, false, rpc.Error(http.StatusInternalServerError, "internal", "internal server error")
	}
	if !ok {
		return nil, false, nil
	}
	if result.RequestHash != requestHash {
		return nil, false, rpc.Error(http.StatusBadRequest, "invalid_argument", "invalid request")
	}
	return result.ResponseBody, true, nil
}

func saveWireIdempotency(store *Store, userID, route, key, requestHash string, resp any) error {
	if key == "" || len(key) > maxIdempotencyKeyLength {
		return nil
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return rpc.Error(http.StatusInternalServerError, "internal", "internal server error")
	}
	if err := store.PutIdempotencyResult(IdempotencyResult{
		UserID:       userID,
		Route:        route,
		Key:          key,
		RequestHash:  requestHash,
		ResponseBody: data,
		CreatedAt:    timeNowUTC(),
	}); err != nil {
		return rpc.Error(http.StatusInternalServerError, "internal", "internal server error")
	}
	return nil
}

func exportToRPCResponse(export AccountExport) backendrpc.ExportAccountResponse {
	out := backendrpc.ExportAccountResponse{
		ExportedAt: export.ExportedAt,
		User: backendrpc.ExportUser{
			ID:        export.User.ID,
			Provider:  export.User.Provider,
			Subject:   export.User.Subject,
			Email:     export.User.Email,
			Username:  export.User.Username,
			Role:      export.User.Role,
			CreatedAt: export.User.CreatedAt,
		},
		Sealed:          export.Sealed,
		AIKeyProviders:  export.AIKeyProviders,
		RefreshSessions: export.RefreshSessions,
	}
	if export.Subscription != nil {
		s := *export.Subscription
		out.Subscription = &backendrpc.ExportSubscription{
			UserID:               s.UserID,
			Provider:             s.Provider,
			ProviderCustomer:     s.ProviderCustomer,
			ProviderSubscription: s.ProviderSubscription,
			Status:               s.Status,
			Plan:                 s.Plan,
			CurrentPeriodEnd:     s.CurrentPeriodEnd,
			TrialEnd:             s.TrialEnd,
			UpdatedAt:            s.UpdatedAt,
			LastEventAt:          s.LastEventAt,
		}
	}
	for _, ws := range export.Workspaces {
		out.Workspaces = append(out.Workspaces, backendrpc.ExportWorkspace{
			ID: ws.ID, UserID: ws.UserID, Name: ws.Name, Color: ws.Color,
			Sort: ws.Sort, Deleted: ws.Deleted, Version: ws.Version,
			UpdatedAt: ws.UpdatedAt, DeviceID: ws.DeviceID,
		})
	}
	for _, sn := range export.Snapshots {
		out.Snapshots = append(out.Snapshots, backendrpc.ExportSnapshot{
			UserID: sn.UserID, WorkspaceID: sn.WorkspaceID, Dataset: sn.Dataset,
			Version: sn.Version, UpdatedAt: sn.UpdatedAt,
		})
	}
	for _, b := range export.Blobs {
		out.Blobs = append(out.Blobs, backendrpc.ExportBlob{
			Hash: b.Hash, Size: b.Size, Mime: b.Mime, Name: b.Name, CreatedAt: b.CreatedAt,
		})
	}
	for _, u := range export.Usage {
		out.Usage = append(out.Usage, backendrpc.ExportUsage{
			UserID: u.UserID, Day: u.Day, Requests: u.Requests, Tokens: u.Tokens,
			EstimatedCostNanoUSD: u.EstimatedCostNanoUSD, CostIncomplete: u.CostIncomplete,
		})
	}
	for _, ev := range export.AuditEvents {
		out.AuditEvents = append(out.AuditEvents, backendrpc.ExportAuditEvent{
			ID: ev.ID, Timestamp: ev.Timestamp, ActorID: ev.ActorID, Action: ev.Action,
			TargetType: ev.TargetType, TargetID: ev.TargetID, IP: ev.IP,
			RequestID: ev.RequestID, PreviousHash: ev.PreviousHash, Hash: ev.Hash,
		})
	}
	return out
}
