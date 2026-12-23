// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"github.com/monstercameron/CashFlux/internal/backendauth"
	"github.com/monstercameron/CashFlux/internal/screens"
	"github.com/monstercameron/CashFlux/internal/uistate"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// The screens registry cannot import this package, so the Plans page gets its answer at boot.
func init() { screens.CloudBilling = usePlansBilling }

// usePlansBilling asks the server that this app is connected to. An app without one asks nobody.
func usePlansBilling() backendauth.BillingView {
	pr := uistate.UsePrefs().Get().Normalize()
	connected, token := !pr.BackendDisabled, effectiveServerToken(pr)
	offered := useCheckout(pr.ServerURL, connected)
	status := useBillingStatus(pr.ServerURL, token, connected)
	return backendauth.BillingFor(offered.CanCheckout(), connected && token != "", status.Status)
}

type checkoutAnswer struct {
	endpoint string
	value    backendauth.Discovery
}

// useCheckout asks the server what it offers while ask is set. It is empty until the server
// answered, when it does not answer, and for any other server than the one that answered.
func useCheckout(endpoint string, ask bool) backendauth.Discovery {
	answer := uic.UseState(checkoutAnswer{})
	mounted := useMounted()
	uic.UseEffect(func() func() {
		if ask {
			set := func(d backendauth.Discovery) {
				if mounted.Get() {
					answer.Set(checkoutAnswer{endpoint, d})
				}
			}
			testBackendConnection(endpoint, set, func(string) { set(backendauth.Discovery{}) })
		}
		return nil
	}, endpoint, ask)
	if got := answer.Get(); ask && got.endpoint == endpoint {
		return got.value
	}
	return backendauth.Discovery{}
}

type statusAnswer struct {
	key   string
	value billingStatus
}

// useBillingStatus is the subscription of the account that token belongs to. It is empty until the
// server answered, and never the answer about another account.
func useBillingStatus(endpoint, token string, ask bool) billingStatus {
	answer := uic.UseState(statusAnswer{})
	mounted := useMounted()
	key := endpoint + "\x00" + token
	uic.UseEffect(func() func() {
		if ask {
			fetchBillingStatus(endpoint, token, func(bs billingStatus) {
				if mounted.Get() {
					answer.Set(statusAnswer{key, bs})
				}
			})
		}
		return nil
	}, key, ask)
	if got := answer.Get(); ask && got.key == key {
		return got.value
	}
	return billingStatus{}
}

// useMounted tells an answer that comes late whether its component is still there.
func useMounted() uic.Ref[bool] {
	mounted := uic.UseRef(true)
	uic.UseEffect(func() func() {
		mounted.Set(true)
		return func() { mounted.Set(false) }
	}, true)
	return mounted
}
