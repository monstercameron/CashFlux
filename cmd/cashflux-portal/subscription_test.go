// SPDX-License-Identifier: MIT

package main

import (
	"testing"
)

func TestBuildPortalSubViewStates(t *testing.T) {
	open := meBilling{Enabled: true, PaymentProviders: []string{"stripe"}}
	closed := meBilling{Enabled: true}

	cases := []struct {
		name           string
		sub            meSubscription
		billing        meBilling
		wantManage     bool
		wantSubscribe  bool
		wantNotOpen    bool
		wantSubLabel   string
		wantTrialUsed  bool
		wantPeriodPref string
	}{
		{
			name:          "none with open checkout",
			sub:           meSubscription{Status: "none"},
			billing:       open,
			wantSubscribe: true,
			wantSubLabel:  "Subscribe",
		},
		{
			name:        "none with closed checkout",
			sub:         meSubscription{Status: "none"},
			billing:     closed,
			wantNotOpen: true,
		},
		{
			name:    "disabled billing",
			sub:     meSubscription{Status: "disabled", Active: true},
			billing: meBilling{Enabled: false},
		},
		{
			name:           "trialing",
			sub:            meSubscription{Status: "trialing", Provider: "stripe", TrialEnd: "2026-07-01T00:00:00Z", Active: true},
			billing:        open,
			wantManage:     true,
			wantTrialUsed:  true,
			wantPeriodPref: "Trial ends: ",
		},
		{
			name:           "active",
			sub:            meSubscription{Status: "active", Provider: "stripe", CurrentPeriodEnd: "2026-07-01T00:00:00Z", Active: true},
			billing:        closed,
			wantManage:     true,
			wantPeriodPref: "Renews: ",
		},
		{
			name:       "past_due still active",
			sub:        meSubscription{Status: "past_due", Provider: "stripe", CurrentPeriodEnd: "2026-07-01T00:00:00Z", Active: true},
			billing:    open,
			wantManage: true,
		},
		{
			name:       "past_due after period end still offers manage",
			sub:        meSubscription{Status: "past_due", Provider: "stripe", CurrentPeriodEnd: "2026-06-01T00:00:00Z", Active: false},
			billing:    open,
			wantManage: true,
		},
		{
			name:           "canceled still within paid period offers manage only",
			sub:            meSubscription{Status: "canceled", Provider: "stripe", CurrentPeriodEnd: "2026-07-01T00:00:00Z", Active: true},
			billing:        open,
			wantManage:     true,
			wantPeriodPref: "Ends: ",
		},
		{
			name:           "canceled ended after trial offers resubscribe and manage",
			sub:            meSubscription{Status: "canceled", Provider: "stripe", TrialEnd: "2026-06-01T00:00:00Z", CurrentPeriodEnd: "2026-06-01T00:00:00Z", Active: false},
			billing:        open,
			wantManage:     true,
			wantSubscribe:  true,
			wantSubLabel:   "Resubscribe",
			wantTrialUsed:  true,
			wantPeriodPref: "Ended: ",
		},
		{
			name:         "canceled ended with closed checkout shows not open",
			sub:          meSubscription{Status: "canceled", Provider: "stripe", Active: false},
			billing:      closed,
			wantManage:   true,
			wantNotOpen:  true,
			wantSubLabel: "Resubscribe",
		},
		{
			name:          "revoked offers resubscribe",
			sub:           meSubscription{Status: "revoked", TrialEnd: "2026-06-01T00:00:00Z", Active: false},
			billing:       open,
			wantSubscribe: true,
			wantSubLabel:  "Resubscribe",
			wantTrialUsed: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildPortalSubView(tc.sub, tc.billing)
			if got.ShowManage != tc.wantManage || got.ShowSubscribe != tc.wantSubscribe || got.ShowNotOpen != tc.wantNotOpen {
				t.Fatalf("flags = %+v, want manage=%v subscribe=%v notOpen=%v", got, tc.wantManage, tc.wantSubscribe, tc.wantNotOpen)
			}
			if tc.wantSubLabel != "" && got.SubscribeLabel != tc.wantSubLabel {
				t.Fatalf("SubscribeLabel = %q, want %q", got.SubscribeLabel, tc.wantSubLabel)
			}
			if got.TrialUsed != tc.wantTrialUsed {
				t.Fatalf("TrialUsed = %v, want %v", got.TrialUsed, tc.wantTrialUsed)
			}
			if tc.wantPeriodPref != "" && (len(got.PeriodLabel) < len(tc.wantPeriodPref) || got.PeriodLabel[:len(tc.wantPeriodPref)] != tc.wantPeriodPref) {
				t.Fatalf("PeriodLabel = %q, want prefix %q", got.PeriodLabel, tc.wantPeriodPref)
			}
		})
	}
}

func TestResolvePortalProviderAndErrorMessage(t *testing.T) {
	if got := resolvePortalProvider("stripe", []string{"paypal"}); got != "paypal" {
		t.Fatalf("got %q, want paypal", got)
	}
	if got := resolvePortalProvider("paypal", []string{"stripe", "paypal"}); got != "paypal" {
		t.Fatalf("got %q, want paypal", got)
	}
	if got := portalBillingErrorMessage(412, []byte(`{"error":{"message":"cloud subscription is already active"}}`)); got != "cloud subscription is already active" {
		t.Fatalf("got %q", got)
	}
	if got := portalBillingErrorMessage(500, []byte(`not json`)); got != "Billing request failed (HTTP 500)." {
		t.Fatalf("got %q", got)
	}
}
