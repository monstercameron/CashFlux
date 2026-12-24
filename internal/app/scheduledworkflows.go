// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"log/slog"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// runDueScheduledWorkflowsOnBoot does the work whose day has come since the app last ran: workflows
// on a schedule and those that wait for a bill, what workflows left to do, sinking funds and the
// monthly transfers.
func runDueScheduledWorkflowsOnBoot() {
	app := appstate.Default
	if app == nil || bootFinancialJobsPaused() {
		return
	}
	runDueWorkflows(app)

	runMonthlyTransfers()
}

// runDueWorkflows carries out what is due and any errand the app was closed on. A person who may not
// change records leaves both to the next one.
func runDueWorkflows(app *appstate.App) {
	host, err := uistate.Kernel()
	if err == nil {
		_, err = host.OldWorkflows.RunDue(context.Background())
	}
	if err == nil {
		err = apphost.Automations(app, host).DoErrands(context.Background())
	}
	if err != nil && !errors.Is(err, kernel.ErrForbidden) {
		slog.Error("boot: due workflows", "err", err)
	}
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
