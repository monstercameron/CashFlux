// SPDX-License-Identifier: MIT

package backendauth

import (
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
)

const (
	ModeToken        = "token"
	ModeOAuth        = "oauth"
	ClientAPIVersion = 1
)

// CompatibleVersion checks the server's advertised client range. A newer
// server can still serve this client's v1 RPCs when its minimum is at most 1.
// Historical discovery responses used a "v" prefix; current ones use digits.
func CompatibleVersion(serverVersion, minimumClientVersion string) bool {
	parse := func(value string) (int, bool) {
		value = strings.TrimPrefix(strings.TrimSpace(value), "v")
		n, err := strconv.Atoi(value)
		return n, err == nil && n > 0
	}
	server, serverOK := parse(serverVersion)
	minimum, minimumOK := parse(minimumClientVersion)
	return serverOK && minimumOK && minimum <= ClientAPIVersion && ClientAPIVersion <= server
}

type Discovery struct {
	AuthMode      string
	AuthProviders []string
	// HostedApp reports that this backend also serves the primary CashFlux
	// client at its root. Embeddable sync bridges leave it false.
	HostedApp bool
	// CustomAuthEnabled mirrors VersionResponse.CustomAuthEnabled: whether this
	// backend has AuthServiceServer registered (username/password, pairing-code
	// sign-in) at all. False on a SyncService-only embedding.
	CustomAuthEnabled bool
	// RegistrationOpen mirrors VersionResponse.RegistrationOpen: whether open
	// self-signup (Register) actually works here, vs. a pairing-only
	// embedding where every account must go through admin approval
	// (TODOS.md C454). Only meaningful when CustomAuthEnabled is true.
	RegistrationOpen bool
	// BillingEnabled/PaymentProviders mirror the matching VersionResponse
	// fields — whether this backend has a billing/subscription concept, and
	// which payment providers are actually configured and ready to use.
	BillingEnabled   bool
	PaymentProviders []string
	// Offer is the Cloud price and trial advertised by the server when checkout
	// is available. Clients show only this offer and never invent prices.
	Offer *cloudoffer.Offer
}

func (d Discovery) Normalize() Discovery {
	mode := strings.ToLower(strings.TrimSpace(d.AuthMode))
	switch mode {
	case ModeOAuth, ModeToken:
	default:
		mode = ModeToken
	}
	out := Discovery{AuthMode: mode, HostedApp: d.HostedApp, CustomAuthEnabled: d.CustomAuthEnabled, RegistrationOpen: d.RegistrationOpen, BillingEnabled: d.BillingEnabled}
	if d.Offer != nil {
		offer := d.Offer.Normalize()
		out.Offer = &offer
	}
	seen := map[string]bool{}
	for _, provider := range d.AuthProviders {
		provider = strings.ToLower(strings.TrimSpace(provider))
		if provider == "" || seen[provider] {
			continue
		}
		seen[provider] = true
		out.AuthProviders = append(out.AuthProviders, provider)
	}
	seenPayment := map[string]bool{}
	for _, provider := range d.PaymentProviders {
		provider = strings.ToLower(strings.TrimSpace(provider))
		if provider == "" || seenPayment[provider] {
			continue
		}
		seenPayment[provider] = true
		out.PaymentProviders = append(out.PaymentProviders, provider)
	}
	return out
}

func (d Discovery) UsesToken() bool {
	return d.Normalize().AuthMode == ModeToken
}

func (d Discovery) OAuthProvidersOrFallback(fallback []string) []string {
	d = d.Normalize()
	if d.AuthMode != ModeOAuth {
		return nil
	}
	if len(d.AuthProviders) > 0 {
		return append([]string(nil), d.AuthProviders...)
	}
	out := make([]string, 0, len(fallback))
	seen := map[string]bool{}
	for _, provider := range fallback {
		provider = strings.ToLower(strings.TrimSpace(provider))
		if provider == "" || seen[provider] {
			continue
		}
		seen[provider] = true
		out = append(out, provider)
	}
	return out
}
