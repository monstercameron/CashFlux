// SPDX-License-Identifier: MIT

package routines

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
)

// maxOutsideAlerts is the most individual browser notifications sent from one check; above this,
// one summary notification states how many alerts arrived.
const maxOutsideAlerts = 3

// OutsideAlert is one alert ready to be shown by the host outside CashFlux.
type OutsideAlert struct {
	ID    string
	Title string
	Body  string
}

// OutsideOptions configures how new alerts are forwarded outside CashFlux.
type OutsideOptions struct {
	// Outside reports whether alerts outside CashFlux are switched on for this device.
	Outside func(context.Context) (settings.Permission, error)
	// Locked reports whether the app lock is currently closed. Checked again right before each
	// send so a routine that began just before the lock closed never shows household content.
	Locked func() bool
	// Private reports whether notification content must stay neutral (for example when an app lock
	// is set up or amounts are hidden on this device). An error fails closed to neutral text.
	Private func(context.Context) (bool, error)
	// Translate looks up catalog copy keys.
	Translate func(key string, args ...any) string
	// Write is how days and months are written for the person who uses the app. None writes them in English.
	Write []kernelcopy.Option
	// Send delivers one notification to the host.
	Send func(OutsideAlert)
}

// NotifyOutside returns a Raised callback that forwards new alerts outside CashFlux when quiet
// hours are off, the app is unlocked, and the device opt-in (Outside) is settings.PermissionOn.
// When Private is true (or fails), or when more than three new alerts arrive at once, it sends one
// neutral notification without amounts or payees.
func NotifyOutside(o OutsideOptions) func(context.Context, notifications.Raised) {
	return func(ctx context.Context, raised notifications.Raised) {
		if o.Send == nil || o.Outside == nil || raised.Quiet || len(raised.New) == 0 {
			return
		}
		if o.Locked != nil && o.Locked() {
			return
		}
		perm, err := o.Outside(ctx)
		if err != nil || perm != settings.PermissionOn {
			return
		}
		private := false
		if o.Private != nil {
			p, err := o.Private(ctx)
			private = err != nil || p
		}
		if private || len(raised.New) > maxOutsideAlerts {
			if o.Locked != nil && o.Locked() {
				return
			}
			o.Send(summaryOutsideAlert(len(raised.New), o.Translate))
			return
		}
		for _, alert := range raised.New {
			if o.Locked != nil && o.Locked() {
				return
			}
			o.Send(OutsideAlert{
				ID:    alert.ID,
				Title: kernelcopy.KeptText(alert.Title, o.Translate, o.Write...),
				Body:  kernelcopy.KeptText(alert.Body, o.Translate, o.Write...),
			})
		}
	}
}

func summaryOutsideAlert(count int, translate func(key string, args ...any) string) OutsideAlert {
	body := copytext.Of("routines.outside.one", "You have a new alert in CashFlux").Resolve(translate)
	if count > 1 {
		body = copytext.Of("routines.outside.many", "You have %d new alerts in CashFlux", count).Resolve(translate)
	}
	return OutsideAlert{
		ID:    "cashflux:alerts",
		Title: copytext.Of("routines.outside.title", "CashFlux").Resolve(translate),
		Body:  body,
	}
}
