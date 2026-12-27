// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// RegisterBillingServiceServer registers the hand-rolled BillingService
// ServiceDesc against s, following the same JSON-codec pattern as
// SyncService/AIService/AuthService.
func RegisterBillingServiceServer(s grpc.ServiceRegistrar, srv BillingServiceServer) {
	s.RegisterService(&grpc.ServiceDesc{
		ServiceName: "cashflux.v1.BillingService",
		HandlerType: (*BillingServiceServer)(nil),
		Methods: []grpc.MethodDesc{
			{MethodName: "CreateCheckoutSession", Handler: billingCreateCheckoutSessionHandler},
		},
		Metadata: "cashflux/v1/cashflux.proto",
	}, srv)
}

// BillingServiceServer is the server-side contract for BillingService
// (TODOS.md C440 — replaces the REST createBillingSession call from
// internal/app/backend.go).
type BillingServiceServer interface {
	CreateCheckoutSession(context.Context, backendrpc.CreateCheckoutSessionRequest) (backendrpc.CreateCheckoutSessionResponse, error)
}

// billingServer implements BillingServiceServer by porting the existing
// REST createBillingSession logic (billing_http.go's handleBillingCheckout)
// onto this RPC shape. It deliberately does NOT retire the REST route in
// this change — see docs/CUSTOM_SYNC_TRANSPORT.md.
type billingServer struct {
	store *Store
	cfg   Config
}

func newBillingService(store *Store, cfg Config) *billingServer {
	return &billingServer{store: store, cfg: cfg}
}

// CreateCheckoutSession starts a hosted checkout session with a payment
// provider and returns the URL the client redirects the browser to
// (TODOS.md C440). req.Plan carries the same interval value the REST route's
// "interval" query/body field does ("annual" | "monthly", empty = annual);
// req.Provider carries the same optional ?provider= value (empty = stripe).
func (s *billingServer) CreateCheckoutSession(ctx context.Context, req backendrpc.CreateCheckoutSessionRequest) (backendrpc.CreateCheckoutSessionResponse, error) {
	user, ok := AuthUserFromContext(ctx)
	if !ok {
		return backendrpc.CreateCheckoutSessionResponse{}, status.Error(codes.Unauthenticated, "authenticated user is required")
	}
	if berr := s.checkShownOffer(req.Offer); berr != nil {
		return backendrpc.CreateCheckoutSessionResponse{}, berr.asGRPC()
	}
	provider, trialDays, err := s.prepareCheckout(ctx, user.ID, req.Provider, req.Plan, false)
	if err != nil {
		return backendrpc.CreateCheckoutSessionResponse{}, err.asGRPC()
	}
	sessionURL, err := s.runCheckout(ctx, provider, user.ID, req.Plan, trialDays)
	if err != nil {
		return backendrpc.CreateCheckoutSessionResponse{}, err.asGRPC()
	}
	return backendrpc.CreateCheckoutSessionResponse{CheckoutURL: sessionURL}, nil
}

type billingOpError struct {
	reason  ErrorReason
	message string
	grpcErr error
}

func (e *billingOpError) Error() string { return e.message }

func (e *billingOpError) asGRPC() error {
	if e.grpcErr != nil {
		return e.grpcErr
	}
	code := codes.Internal
	if row, ok := LookupErrorTaxonomy(e.reason); ok {
		code = row.GRPC
	}
	return status.Error(code, e.message)
}

func (s *billingServer) checkShownOffer(shown *cloudoffer.Wire) *billingOpError {
	if shown == nil {
		return nil
	}
	offer := shown.ToOffer()
	if !offer.Valid() || !offer.Equal(s.cfg.EffectiveCloudOffer()) {
		return &billingOpError{
			reason:  ErrorReasonFailedPrecondition,
			message: "the price or trial has changed; reload the page to see the current offer",
		}
	}
	return nil
}

func (s *billingServer) prepareCheckout(ctx context.Context, userID, providerName, interval string, checkSuspended bool) (PaymentProvider, int, *billingOpError) {
	if !s.cfg.Billing {
		return nil, 0, &billingOpError{reason: ErrorReasonFailedPrecondition, message: "billing is disabled"}
	}
	if s.store == nil {
		return nil, 0, &billingOpError{reason: ErrorReasonFailedPrecondition, message: "store is not configured"}
	}
	if checkSuspended {
		suspended, err := s.store.IsUserSuspended(userID)
		if err != nil {
			return nil, 0, &billingOpError{reason: ErrorReasonInternal, message: "suspension check failed"}
		}
		if suspended {
			return nil, 0, &billingOpError{reason: ErrorReasonPermissionDenied, message: "account is suspended"}
		}
	}
	provider, ok := paymentProvider(strings.TrimSpace(providerName))
	if !ok {
		return nil, 0, &billingOpError{reason: ErrorReasonInvalidArgument, message: "unknown payment provider"}
	}
	if !provider.Configured(s.cfg) {
		return nil, 0, &billingOpError{reason: ErrorReasonFailedPrecondition, message: "payment provider is not configured"}
	}
	if err := ensureBillingOffer(ctx, s.cfg, provider.Name()); err != nil {
		if errors.Is(err, errBillingOfferUnavailable) {
			return nil, 0, &billingOpError{reason: ErrorReasonUpstreamUnavailable, message: err.Error()}
		}
		return nil, 0, &billingOpError{reason: ErrorReasonFailedPrecondition, message: err.Error()}
	}
	// Validate the interval up front, matching handleBillingCheckout's contract:
	// a bad Stripe interval is a clean invalid-argument before any allow-check
	// or upstream call.
	if _, _, err := stripePriceForIntervalValue(s.cfg, interval); err != nil && provider.Name() == "stripe" && strings.Contains(err.Error(), "interval is invalid") {
		return nil, 0, &billingOpError{reason: ErrorReasonInvalidArgument, message: "billing interval is invalid"}
	}
	allowed, reason, err := checkoutAllowed(s.store, userID)
	if err != nil {
		return nil, 0, &billingOpError{reason: ErrorReasonInternal, message: "subscription lookup failed"}
	}
	if !allowed {
		return nil, 0, &billingOpError{reason: ErrorReasonFailedPrecondition, message: reason, grpcErr: RichBillingLapsedError(reason)}
	}
	offer := s.cfg.EffectiveCloudOffer()
	trialDays, err := checkoutTrialDays(s.store, userID, offer)
	if err != nil {
		return nil, 0, &billingOpError{reason: ErrorReasonInternal, message: "subscription lookup failed"}
	}
	if provider.Name() == "paypal" && trialDays == 0 && offer.TrialDays > 0 {
		return nil, 0, &billingOpError{
			reason:  ErrorReasonFailedPrecondition,
			message: "PayPal cannot start a returning subscription without a trial; pay by card instead",
		}
	}
	return provider, trialDays, nil
}

func (s *billingServer) runCheckout(ctx context.Context, provider PaymentProvider, userID, interval string, trialDays int) (string, *billingOpError) {
	sessionURL, _, err := provider.Checkout(ctx, s.cfg, userID, interval, trialDays)
	if err != nil {
		if isBillingConfigError(err) {
			return "", &billingOpError{reason: ErrorReasonInvalidArgument, message: err.Error()}
		}
		return "", &billingOpError{reason: ErrorReasonUpstreamUnavailable, message: whyNoAnswer(err, saysNotBought, "checkout session failed")}
	}
	return sessionURL, nil
}

func (s *billingServer) preparePortal(userID string) (PaymentProvider, Subscription, *billingOpError) {
	if s.store == nil {
		return nil, Subscription{}, &billingOpError{reason: ErrorReasonFailedPrecondition, message: "store is not configured"}
	}
	if !s.cfg.Billing {
		return nil, Subscription{}, &billingOpError{reason: ErrorReasonFailedPrecondition, message: "billing is disabled"}
	}
	suspended, err := s.store.IsUserSuspended(userID)
	if err != nil {
		return nil, Subscription{}, &billingOpError{reason: ErrorReasonInternal, message: "suspension check failed"}
	}
	sub, ok, err := s.store.GetSubscription(userID)
	if err != nil {
		return nil, Subscription{}, &billingOpError{reason: ErrorReasonInternal, message: "subscription lookup failed"}
	}
	if suspended {
		// A suspended account may still open the billing portal to cancel a
		// running paid subscription, and is refused otherwise.
		if !ok || strings.TrimSpace(sub.ProviderCustomer) == "" || !subscriptionIsRunning(sub) {
			return nil, Subscription{}, &billingOpError{reason: ErrorReasonPermissionDenied, message: "account is suspended"}
		}
	} else if !ok || strings.TrimSpace(sub.ProviderCustomer) == "" {
		return nil, Subscription{}, &billingOpError{reason: ErrorReasonFailedPrecondition, message: "no active subscription to manage"}
	}
	// The manage/cancel surface belongs to whichever provider owns the existing
	// subscription, not a request param.
	provider, ok := paymentProvider(sub.Provider)
	if !ok || !provider.Configured(s.cfg) {
		return nil, Subscription{}, &billingOpError{reason: ErrorReasonFailedPrecondition, message: "payment provider is not configured"}
	}
	return provider, sub, nil
}

func (s *billingServer) runPortal(ctx context.Context, provider PaymentProvider, sub Subscription) (string, *billingOpError) {
	sessionURL, err := provider.Portal(ctx, s.cfg, sub)
	if err != nil {
		return "", &billingOpError{reason: ErrorReasonUpstreamUnavailable, message: whyNoAnswer(err, saysNotBought, "portal session failed")}
	}
	return sessionURL, nil
}

func (s *billingServer) getBillingStatus(userID string) (backendrpc.GetBillingStatusResponse, *billingOpError) {
	suspended := false
	if s.store != nil {
		var err error
		suspended, err = s.store.IsUserSuspended(userID)
		if err != nil {
			return backendrpc.GetBillingStatusResponse{}, &billingOpError{reason: ErrorReasonInternal, message: "suspension check failed"}
		}
	}
	if !s.cfg.Billing || s.store == nil {
		return backendrpc.GetBillingStatusResponse{Status: "disabled", Active: !suspended}, nil
	}
	sub, found, err := s.store.GetSubscription(userID)
	if err != nil {
		return backendrpc.GetBillingStatusResponse{}, &billingOpError{reason: ErrorReasonInternal, message: "subscription lookup failed"}
	}
	if !found {
		return backendrpc.GetBillingStatusResponse{Status: "none"}, nil
	}
	resp := backendrpc.GetBillingStatusResponse{
		Status: sub.Status,
		Plan:   sub.Plan,
		Active: !suspended && subscriptionCloudActive(sub, timeNowUTC()),
	}
	if !sub.CurrentPeriodEnd.IsZero() {
		resp.CurrentPeriodEnd = sub.CurrentPeriodEnd.UTC().Format(time.RFC3339)
	}
	if !sub.TrialEnd.IsZero() {
		resp.TrialEnd = sub.TrialEnd.UTC().Format(time.RFC3339)
	}
	return resp, nil
}

func billingCreateCheckoutSessionHandler(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	var in backendrpc.CreateCheckoutSessionRequest
	if err := dec(&in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(BillingServiceServer).CreateCheckoutSession(ctx, in)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: backendrpc.MethodBillingCreateCheckoutSession}
	handler := func(ctx context.Context, req any) (any, error) {
		return srv.(BillingServiceServer).CreateCheckoutSession(ctx, req.(backendrpc.CreateCheckoutSessionRequest))
	}
	return interceptor(ctx, in, info, handler)
}
