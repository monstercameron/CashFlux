// SPDX-License-Identifier: MIT

package backendrpc

import "github.com/monstercameron/CashFlux/internal/cloudoffer"

// MethodBillingCreateCheckoutSession is the BillingService.CreateCheckoutSession
// full method name (TODOS.md C440 — replaces the REST createBillingSession call
// from internal/app/backend.go). It must stay in lockstep with the generated
// backendrpcpb.BillingService_CreateCheckoutSession_FullMethodName constant;
// proto_contract_test.go asserts the correspondence.
const MethodBillingCreateCheckoutSession = "/cashflux.v1.BillingService/CreateCheckoutSession"

// CreateCheckoutSessionRequest asks the server to start a hosted checkout
// session with a payment provider for the given plan. Offer, when present,
// carries the prices and trial length shown to the caller so the server refuses
// checkout if they no longer match its configured offer.
type CreateCheckoutSessionRequest struct {
	Plan     string           `json:"plan"`
	Provider string           `json:"provider,omitempty"`
	Offer    *cloudoffer.Wire `json:"offer,omitempty"`
}

// CreateCheckoutSessionResponse carries the URL the client redirects the
// browser to via window.location — the one network hop this migration cannot
// move onto gRPC (see proto/README.md and TODOS.md C442).
type CreateCheckoutSessionResponse struct {
	CheckoutURL string `json:"checkoutUrl"`
}

// CreatePortalSessionRequest asks the server for a provider-hosted manage or
// cancel billing portal session URL for the caller's existing subscription.
type CreatePortalSessionRequest struct{}

// CreatePortalSessionResponse carries the portal redirect URL returned by the
// payment provider that owns the caller's subscription.
type CreatePortalSessionResponse struct {
	PortalURL string `json:"portalUrl"`
}

// GetBillingStatusRequest asks for the caller's current subscription status.
type GetBillingStatusRequest struct{}

// GetBillingStatusResponse mirrors the HTTP GET /v1/billing/status payload.
type GetBillingStatusResponse struct {
	Status           string `json:"status"`
	Plan             string `json:"plan,omitempty"`
	CurrentPeriodEnd string `json:"currentPeriodEnd,omitempty"`
	TrialEnd         string `json:"trialEnd,omitempty"`
	Active           bool   `json:"active"`
}
