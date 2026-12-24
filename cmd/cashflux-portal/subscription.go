// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type meSubscription struct {
	Status           string `json:"status"`
	Plan             string `json:"plan,omitempty"`
	Provider         string `json:"provider,omitempty"`
	CurrentPeriodEnd string `json:"currentPeriodEnd,omitempty"`
	TrialEnd         string `json:"trialEnd,omitempty"`
	Active           bool   `json:"active"`
}

type meBilling struct {
	Enabled          bool     `json:"enabled"`
	PaymentProviders []string `json:"paymentProviders,omitempty"`
}

type portalSubView struct {
	StatusLabel    string
	PeriodLabel    string
	ShowManage     bool
	ShowSubscribe  bool
	ShowNotOpen    bool
	SubscribeLabel string
	TrialUsed      bool
}

// canStartPortalCheckout matches backendauth.Discovery.CanCheckout.
func canStartPortalCheckout(billing meBilling) bool {
	return billing.Enabled && len(billing.PaymentProviders) > 0
}

// resolvePortalProvider returns the chosen provider when offered, or the first
// offered provider otherwise.
func resolvePortalProvider(selected string, offered []string) string {
	selected = strings.ToLower(strings.TrimSpace(selected))
	if len(offered) == 0 {
		return ""
	}
	if slices.Contains(offered, selected) {
		return selected
	}
	return offered[0]
}

// buildPortalSubView chooses subscription controls by status:
// none or ended -> subscribe (with Manage kept for past invoices when a provider exists);
// trialing, active, past_due, or canceled with remaining paid time -> manage.
func buildPortalSubView(sub meSubscription, billing meBilling) portalSubView {
	status := strings.ToLower(strings.TrimSpace(sub.Status))
	canCheckout := canStartPortalCheckout(billing)
	label := map[string]string{
		"active":   "Active",
		"trialing": "Free trial",
		"past_due": "Payment past due",
		"canceled": "Canceled",
		"revoked":  "Ended",
		"none":     "No subscription",
		"disabled": "Local (no billing)",
	}[status]
	if label == "" {
		label = sub.Status
	}
	out := portalSubView{
		StatusLabel:    label,
		SubscribeLabel: "Subscribe",
		TrialUsed:      strings.TrimSpace(sub.TrialEnd) != "",
	}
	switch status {
	case "disabled":
		return out
	case "trialing":
		out.ShowManage = true
		if strings.TrimSpace(sub.TrialEnd) != "" {
			out.PeriodLabel = "Trial ends: " + sub.TrialEnd
		} else if strings.TrimSpace(sub.CurrentPeriodEnd) != "" {
			out.PeriodLabel = "Renews: " + sub.CurrentPeriodEnd
		}
	case "active":
		out.ShowManage = true
		if strings.TrimSpace(sub.CurrentPeriodEnd) != "" {
			out.PeriodLabel = "Renews: " + sub.CurrentPeriodEnd
		}
	case "past_due":
		// Keep Manage available even past CurrentPeriodEnd so the customer can fix payment or cancel.
		out.ShowManage = true
		if strings.TrimSpace(sub.CurrentPeriodEnd) != "" {
			out.PeriodLabel = "Period ended: " + sub.CurrentPeriodEnd
		}
	case "canceled":
		if sub.Active {
			out.ShowManage = true
			if strings.TrimSpace(sub.CurrentPeriodEnd) != "" {
				out.PeriodLabel = "Ends: " + sub.CurrentPeriodEnd
			}
			return out
		}
		if strings.TrimSpace(sub.CurrentPeriodEnd) != "" {
			out.PeriodLabel = "Ended: " + sub.CurrentPeriodEnd
		}
		out.ShowManage = strings.TrimSpace(sub.Provider) != ""
		out.ShowSubscribe = canCheckout
		out.ShowNotOpen = billing.Enabled && !canCheckout
		out.SubscribeLabel = "Resubscribe"
	case "revoked":
		out.ShowSubscribe = canCheckout
		out.ShowNotOpen = billing.Enabled && !canCheckout
		out.SubscribeLabel = "Resubscribe"
	default:
		out.ShowSubscribe = canCheckout
		out.ShowNotOpen = billing.Enabled && !canCheckout
	}
	return out
}

// portalBillingErrorMessage returns the server's plain error message when
// present, falling back to the HTTP status code.
func portalBillingErrorMessage(status int, body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		if msg := strings.TrimSpace(parsed.Error.Message); msg != "" {
			return msg
		}
		if msg := strings.TrimSpace(parsed.Message); msg != "" {
			return msg
		}
	}
	return fmt.Sprintf("Billing request failed (HTTP %d).", status)
}
