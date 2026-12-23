// SPDX-License-Identifier: MIT

package routines_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/routines"
)

func TestNotifyOutside(t *testing.T) {
	alerts := []notifications.Alert{
		{ID: "bill:rent", Title: copytext.Of("alert.bill.title", "Rent is due"), Body: copytext.Of("alert.bill.body", "Due tomorrow")},
		{ID: "plain:1", Title: copytext.Plain("Plain title"), Body: copytext.Of("unknown.key", "Fallback body")},
	}
	translate := func(key string, _ ...any) string {
		switch key {
		case "alert.bill.title":
			return "Translated rent"
		case "alert.bill.body":
			return "Translated body"
		default:
			return key
		}
	}

	t.Run("skips during quiet hours and when empty without asking device", func(t *testing.T) {
		asked := 0
		var sent []routines.OutsideAlert
		cb := routines.NotifyOutside(
			func(context.Context) (settings.Permission, error) { asked++; return settings.PermissionOn, nil },
			translate,
			func(a routines.OutsideAlert) { sent = append(sent, a) },
		)
		cb(t.Context(), notifications.Raised{New: alerts, Quiet: true})
		cb(t.Context(), notifications.Raised{})
		if asked != 0 || len(sent) != 0 {
			t.Fatalf("asked=%d sent=%+v, want none", asked, sent)
		}
	})

	t.Run("skips when outside is not on or errors", func(t *testing.T) {
		for name, c := range map[string]struct {
			perm settings.Permission
			err  error
		}{
			"off":     {perm: settings.PermissionOff},
			"refused": {perm: settings.PermissionRefused},
			"none":    {perm: settings.PermissionNone},
			"error":   {perm: settings.PermissionOn, err: errors.New("unreadable")},
		} {
			var sent []routines.OutsideAlert
			cb := routines.NotifyOutside(
				func(context.Context) (settings.Permission, error) { return c.perm, c.err },
				translate,
				func(a routines.OutsideAlert) { sent = append(sent, a) },
			)
			cb(t.Context(), notifications.Raised{New: alerts})
			if len(sent) != 0 {
				t.Errorf("%s: sent %+v, want none", name, sent)
			}
		}
	})

	t.Run("nil callbacks are safe no-ops", func(t *testing.T) {
		routines.NotifyOutside(nil, translate, func(routines.OutsideAlert) { t.Error("unexpected send") })(t.Context(), notifications.Raised{New: alerts})
		routines.NotifyOutside(func(context.Context) (settings.Permission, error) { return settings.PermissionOn, nil }, translate, nil)(t.Context(), notifications.Raised{New: alerts})
	})

	t.Run("resolves copy and sends each alert when on and not quiet", func(t *testing.T) {
		var sent []routines.OutsideAlert
		cb := routines.NotifyOutside(
			func(context.Context) (settings.Permission, error) { return settings.PermissionOn, nil },
			translate,
			func(a routines.OutsideAlert) { sent = append(sent, a) },
		)
		cb(t.Context(), notifications.Raised{New: alerts})
		want := []routines.OutsideAlert{
			{ID: "bill:rent", Title: "Translated rent", Body: "Translated body"},
			{ID: "plain:1", Title: "Plain title", Body: "Fallback body"},
		}
		if !reflect.DeepEqual(sent, want) {
			t.Fatalf("got %+v, want %+v", sent, want)
		}
	})
}
