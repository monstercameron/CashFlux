// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// runDueScheduledWorkflowsOnBoot runs every enabled scheduled workflow whose
// NextRun has passed as of boot time, advances each schedule, and forces an
// immediate re-save so the advanced NextRun survives a reload.
func runDueScheduledWorkflowsOnBoot() {
	app := appstate.Default
	if app == nil || bootFinancialJobsPaused() {
		return
	}
	now := time.Now()
	n, err := app.RunDueScheduledWorkflows(now)
	if err != nil {
		app.Log().Error("boot run of due scheduled workflows failed", "err", err)
		return
	}
	if n > 0 {
		app.Log().Info("ran due scheduled workflows on boot", "count", n)
		if resaveDataset != nil {
			resaveDataset()
		}
	}

	nf, err := app.RunDueFundAccruals(now)
	if err != nil {
		app.Log().Error("boot run of sinking-fund accruals failed", "err", err)
		return
	}
	if nf > 0 {
		app.Log().Info("auto-accrued sinking funds on boot", "count", nf)
		if resaveDataset != nil {
			resaveDataset()
		}
	}

	runMonthlyTransfers()
}

// runMonthlyTransfers moves the surplus and last month's round-ups, each at most once a month. A
// person who may not change records starts no transfer. Any other reason why one did not run is shown.
func runMonthlyTransfers() {
	host, err := uistate.Kernel()
	if err != nil {
		slog.Error("boot: monthly transfers", "err", err)
		return
	}
	for _, run := range []struct {
		move        func(context.Context, string) (accounts.AutomaticMove, error)
		description string
	}{
		{host.Accounts.RunMonthlySweep, "workflows.sweepTransfer"},
		{host.Accounts.RunMonthlyRoundUp, "workflows.roundUpTransfer"},
	} {
		moved, err := run.move(context.Background(), uistate.T(run.description))
		switch {
		case errors.Is(err, kernel.ErrForbidden):
		case err != nil:
			slog.Error("boot: monthly transfer", "err", err)
			uistate.PostNotice(uistate.KernelProblem(err), true)
		case moved.Changed() && resaveDataset != nil:
			resaveDataset()
		}
	}
}

// fireBillDueTriggerOnBoot fires bill-due workflows once on startup if any
// recurring item is currently on or past its due date.
func fireBillDueTriggerOnBoot() {
	app := appstate.Default
	if app == nil || bootFinancialJobsPaused() {
		return
	}
	app.FireBillDueTrigger(time.Now())
}
