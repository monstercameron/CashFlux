// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// saveRate saves what one unit of code is worth, or removes that when rate is zero. day is the day the
// rate is of, and zero for today. A person hears when nothing was saved, and can bring back a rate that
// was removed.
func saveRate(code string, rate money.Rate, day time.Time) {
	host, err := uistate.Kernel()
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
		return
	}
	ctx := context.Background()
	now, err := host.Settings.Currencies(ctx)
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
		return
	}
	old := settings.Rate{Code: code}
	for _, one := range now.Rates {
		if one.Code == code {
			old = one
		}
	}
	if rate.Sign() == 0 {
		if old.Worth == nil && old.Unread == "" {
			return
		}
		receipt, err := host.Settings.RemoveRate(ctx, code, old.Stamp)
		if err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
			return
		}
		uistate.PostKernelUndo(uistate.T("settings.rateRemoved", code), receipt)
		return
	}
	if day.IsZero() || day.After(now.Today) {
		day = now.Today
	}
	draft := settings.RateDraft{Code: code, Worth: rate.Decimal(12), Day: day}
	if _, err := host.Settings.SetRate(ctx, settings.RateEdit{RateDraft: draft, Stamp: old.Stamp}); err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
	}
}
