// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// notifySettle is how long the data has to rest before the alerts are checked against it, so a
// burst of changes is checked once and no check runs inside a change.
const notifySettle = 250 * time.Millisecond

// notifySchedule holds the check that waits. Raising the epoch cancels it.
var notifySchedule struct {
	epoch uint64
	timer *time.Timer
	// app, revision and day are what the last finished check looked at.
	app      *appstate.App
	revision uint64
	day      int
}

// notifySliceObserve and notifyCheckObserve tell tests that a check starts and how long it took.
var (
	notifySliceObserve func()
	notifyCheckObserve func(time.Duration)
)

// runNotifyCatchUp brings the alerts in step with the household's data, soon but not now.
func runNotifyCatchUp() {
	app := appstate.Default
	if app == nil || bootFinancialJobsPaused() || notifyUpToDate(app) {
		return
	}
	notifySchedule.epoch++
	epoch, workspace := notifySchedule.epoch, recordWorkspace()
	stopNotifyTimer()
	current := func() bool {
		return epoch == notifySchedule.epoch && appstate.Default == app && recordWorkspace() == workspace && !bootFinancialJobsPaused()
	}
	notifySchedule.timer = time.AfterFunc(notifySettle, func() {
		if !current() {
			return
		}
		if notifySliceObserve != nil {
			notifySliceObserve()
		}
		// Nobody is told about a change before it is saved.
		whenSaved(app, func() {
			if current() {
				repairDebts()
				checkAlerts(app)
			}
		})
	})
}

// whenSaved runs then once everything up to now is saved, if the same household is still open.
func whenSaved(app *appstate.App, then func()) {
	app.RequestDurable(func(result appstate.DurableResult) {
		if result.Err == nil && appstate.Default == app {
			then()
		}
	})
}

func notifyUpToDate(app *appstate.App) bool {
	return notifySchedule.app == app && notifySchedule.revision == app.Rev() && notifySchedule.day == time.Now().YearDay()
}

func stopNotifyTimer() {
	if notifySchedule.timer != nil {
		notifySchedule.timer.Stop()
	}
}

// checkAlerts runs the check, tells the person what is new and comes back after midnight, when
// what is due tomorrow is due today.
func checkAlerts(app *appstate.App) {
	failed := func(err error) { app.Log().Warn("the alerts could not be checked", "err", err) }
	host, err := uistate.Kernel()
	if err != nil {
		failed(err)
		return
	}
	now := time.Now()
	raised, err := host.Notifications.Check(context.Background())
	if notifyCheckObserve != nil {
		notifyCheckObserve(time.Since(now))
	}
	if err != nil {
		failed(err)
		uistate.PostNotice(uistate.T("notify.catchUpError"), true)
		return
	}
	notifySchedule.app, notifySchedule.revision, notifySchedule.day = app, app.Rev(), now.YearDay()
	notifySchedule.timer = time.AfterFunc(untilNextDay(now), runNotifyCatchUp)
	announceAlerts(raised)
}

// untilNextDay is how long to wait until the next day has begun, which in some places is at one in the
// night the clocks go forward. The seconds make sure that it is not still the day before.
func untilNextDay(now time.Time) time.Duration {
	return dateutil.DayBegins(now, 1).Add(5 * time.Second).Sub(now)
}

// announceAlerts shows one toast for the new alerts and, outside quiet hours, the browser's own
// notifications. The toast gives way to one that offers to undo something: the bell counts the
// alerts anyway.
func announceAlerts(raised notifications.Raised) {
	if len(raised.New) == 0 {
		return
	}
	if !raised.Quiet {
		postBrowserNotifications(raised.New)
	}
	if uistate.UndoOffered() {
		return
	}
	text := uistate.ResolveText(raised.New[0].Title)
	if len(raised.New) > 1 {
		text = uistate.T("notify.summary", len(raised.New))
	}
	uistate.PostNotice(text, false)
}

// postBrowserNotifications shows alerts as notifications of the browser, when the person wants
// them and the browser allows them.
func postBrowserNotifications(alerts []notifications.Alert) {
	if !uistate.BrowserNotifyEnabled() {
		return
	}
	browser := js.Global().Get("Notification")
	if !browser.Truthy() {
		return
	}
	post := func() {
		for _, a := range alerts {
			browser.New(uistate.ResolveText(a.Title), map[string]any{"body": uistate.ResolveText(a.Body), "tag": a.ID})
		}
	}
	switch browser.Get("permission").String() {
	case "granted":
		post()
	case "denied":
		return
	default:
		var cb js.Func
		cb = js.FuncOf(func(_ js.Value, args []js.Value) any {
			cb.Release()
			if len(args) > 0 && args[0].String() == "granted" {
				post()
			}
			return nil
		})
		browser.Call("requestPermission").Call("then", cb)
	}
}
