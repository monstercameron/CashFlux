// SPDX-License-Identifier: MIT

package backendauth

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
)

// CanCheckout reports whether the server says that somebody can subscribe on it
// and gave a valid offer to display. A server that was not asked, did not
// answer, has nobody to pay through, or sent no offer cannot.
func (d Discovery) CanCheckout() bool {
	return d.BillingEnabled && len(d.Normalize().PaymentProviders) > 0 && d.Offer != nil && d.Offer.Valid()
}

// BillingView is what a page about CashFlux Cloud shows.
type BillingView struct {
	// Subscribed: this account has Cloud now.
	Subscribed bool
	// Manage: there is, or may be, a subscription to look after.
	Manage bool
	// Offer: prices, the trial and the way to subscribe may be shown.
	Offer bool
	// Closed: say that Cloud is not open for subscriptions.
	Closed bool
	// Terms holds the server-advertised prices and trial when Offer is true.
	Terms cloudoffer.Offer
}

// BillingFor is the one rule for every page that names a price: only a server that can take the
// payment may offer one, and whoever has a subscription keeps the way to it in any case. status is
// what /v1/billing/status says about the signed-in account, or "" when that is not known.
func BillingFor(canCheckout, signedIn bool, status string) BillingView {
	if !signedIn {
		return BillingView{Offer: canCheckout, Closed: !canCheckout}
	}
	switch status {
	case "trialing", "active", "past_due":
		return BillingView{Subscribed: true, Manage: true}
	case "":
		return BillingView{Manage: true, Offer: canCheckout}
	case "none", "disabled":
		return BillingView{Offer: canCheckout, Closed: !canCheckout}
	}
	return BillingView{Manage: true, Offer: canCheckout, Closed: !canCheckout}
}

// Billing is BillingFor with what this server offers. The empty Discovery, of a server that was not
// asked or did not answer, offers nothing.
func (d Discovery) Billing(signedIn bool, status string) BillingView {
	v := BillingFor(d.CanCheckout(), signedIn, status)
	if v.Offer && d.Offer != nil {
		v.Terms = d.Offer.Normalize()
	}
	return v
}

// PayWith is PaymentProvider among the providers of this server.
func (d Discovery) PayWith(selected string) string {
	return PaymentProvider(selected, d.PaymentProviders)
}

// PaymentProvider is the provider to pay through: the selected one when the server offers it, and
// otherwise the first that it offers.
func PaymentProvider(selected string, offered []string) string {
	selected = strings.ToLower(strings.TrimSpace(selected))
	switch {
	case len(offered) == 0:
		return ""
	case slices.Contains(offered, selected):
		return selected
	}
	return offered[0]
}
