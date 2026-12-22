// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/notificationview"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

// notifyRun runs a command of the kernel, shows what went wrong and reports whether it worked.
func notifyRun(run func(context.Context, *apphost.Host) error) bool {
	host, err := uistate.Kernel()
	if err == nil {
		err = run(context.Background(), host)
	}
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
	}
	return err == nil
}

func notifyPage(lens notifications.Lens) notifications.Page {
	return notifyQuery(func(ctx context.Context, n notifications.API) (notifications.Page, error) { return n.Page(ctx, lens) })
}

// notifyLens is the tab, the member and the severity the page shows.
func notifyLens() notifications.Lens {
	lens := notifications.Lens{
		MemberID: uistate.UseNotifyMemberFilter().Get(), Severity: notifications.Severity(uistate.UseNotifyFilter().Get()),
	}
	if liveNotifyTab(UseNotifyView().Get()) == notificationview.ViewWatching {
		lens.Tab = notifications.Watching
	}
	return lens
}

// useNotifyDismissed holds what was dismissed last, for the Undo banner.
func useNotifyDismissed() state.Atom[*notifications.Dismissed] {
	return state.UseAtom[*notifications.Dismissed]("notify:dismissed", nil)
}

// dismissAlerts removes alerts and remembers them for Undo.
func dismissAlerts(last state.Atom[*notifications.Dismissed], notice string, dismiss func(context.Context, notifications.API) (notifications.Dismissed, error)) {
	var gone notifications.Dismissed
	if notifyRun(func(ctx context.Context, host *apphost.Host) (err error) {
		gone, err = dismiss(ctx, host.Notifications)
		return err
	}) && gone.Count > 0 {
		last.Set(&gone)
		uistate.PostNotice(notice, false)
	}
}
