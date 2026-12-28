// SPDX-License-Identifier: MIT

package routines_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/routines"
)

func outsideOn(context.Context) (settings.Permission, error) { return settings.PermissionOn, nil }

func sampleAlerts(n int) []notifications.Alert {
	out := make([]notifications.Alert, n)
	for i := range n {
		out[i] = notifications.Alert{
			ID:    fmt.Sprintf("alert:%d", i+1),
			Title: copytext.Plain(fmt.Sprintf("Shop %d charged $%d0", i+1, i+1)),
			Body:  copytext.Plain(fmt.Sprintf("Details %d", i+1)),
		}
	}
	return out
}

func TestNotifyOutsideGuards(t *testing.T) {
	alerts := sampleAlerts(2)

	t.Run("skips during quiet hours and when empty without asking device", func(t *testing.T) {
		asked := 0
		var sent []routines.OutsideAlert
		cb := routines.NotifyOutside(routines.OutsideOptions{
			Outside: func(context.Context) (settings.Permission, error) { asked++; return settings.PermissionOn, nil },
			Send:    func(a routines.OutsideAlert) { sent = append(sent, a) },
		})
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
			cb := routines.NotifyOutside(routines.OutsideOptions{
				Outside: func(context.Context) (settings.Permission, error) { return c.perm, c.err },
				Send:    func(a routines.OutsideAlert) { sent = append(sent, a) },
			})
			cb(t.Context(), notifications.Raised{New: alerts})
			if len(sent) != 0 {
				t.Errorf("%s: sent %+v, want none", name, sent)
			}
		}
	})

	t.Run("nil callbacks are safe no-ops", func(t *testing.T) {
		routines.NotifyOutside(routines.OutsideOptions{Send: func(routines.OutsideAlert) { t.Error("unexpected send") }})(t.Context(), notifications.Raised{New: alerts})
		routines.NotifyOutside(routines.OutsideOptions{Outside: outsideOn})(t.Context(), notifications.Raised{New: alerts})
	})
}

func TestNotifyOutsideLockedChecksDirectlyBeforeSend(t *testing.T) {
	alerts := sampleAlerts(2)

	t.Run("already locked skips device check and send", func(t *testing.T) {
		asked, sent := 0, 0
		cb := routines.NotifyOutside(routines.OutsideOptions{
			Outside: func(context.Context) (settings.Permission, error) { asked++; return settings.PermissionOn, nil },
			Locked:  func() bool { return true },
			Send:    func(routines.OutsideAlert) { sent++ },
		})
		cb(t.Context(), notifications.Raised{New: alerts})
		if asked != 0 || sent != 0 {
			t.Fatalf("asked=%d sent=%d, want 0", asked, sent)
		}
	})

	t.Run("lock closes after routine started and before send", func(t *testing.T) {
		locked := false
		var sent []routines.OutsideAlert
		cb := routines.NotifyOutside(routines.OutsideOptions{
			Outside: func(context.Context) (settings.Permission, error) {
				locked = true
				return settings.PermissionOn, nil
			},
			Locked: func() bool { return locked },
			Send:   func(a routines.OutsideAlert) { sent = append(sent, a) },
		})
		cb(t.Context(), notifications.Raised{New: alerts})
		if len(sent) != 0 {
			t.Fatalf("sent %+v after lock closed", sent)
		}
	})

	t.Run("lock closes between alerts stops remaining sends", func(t *testing.T) {
		locked := false
		var sent []routines.OutsideAlert
		cb := routines.NotifyOutside(routines.OutsideOptions{
			Outside: outsideOn,
			Locked:  func() bool { return locked },
			Send: func(a routines.OutsideAlert) {
				sent = append(sent, a)
				locked = true
			},
		})
		cb(t.Context(), notifications.Raised{New: alerts})
		if len(sent) != 1 || sent[0].ID != "alert:1" {
			t.Fatalf("got %+v, want only first alert before lock closed", sent)
		}
	})
}

func TestNotifyOutsidePrivateAndSummaryCap(t *testing.T) {
	translate := func(key string, args ...any) string {
		switch key {
		case "alert.bill.title":
			return "Translated rent"
		case "alert.bill.body":
			return "Translated body"
		case "routines.outside.title":
			return "CashFlux"
		case "routines.outside.one":
			return "You have a new alert in CashFlux"
		case "routines.outside.many":
			return fmt.Sprintf("You have %d new alerts in CashFlux", args...)
		default:
			return key
		}
	}

	t.Run("private mode hides amounts and payees for single and multiple alerts", func(t *testing.T) {
		for name, c := range map[string]struct {
			alerts []notifications.Alert
			priv   func(context.Context) (bool, error)
			want   string
		}{
			"one alert":   {sampleAlerts(1), func(context.Context) (bool, error) { return true, nil }, "You have a new alert in CashFlux"},
			"two alerts":  {sampleAlerts(2), func(context.Context) (bool, error) { return true, nil }, "You have 2 new alerts in CashFlux"},
			"check error": {sampleAlerts(1), func(context.Context) (bool, error) { return false, errors.New("lock unreadable") }, "You have a new alert in CashFlux"},
		} {
			var sent []routines.OutsideAlert
			cb := routines.NotifyOutside(routines.OutsideOptions{
				Outside:   outsideOn,
				Private:   c.priv,
				Translate: translate,
				Send:      func(a routines.OutsideAlert) { sent = append(sent, a) },
			})
			cb(t.Context(), notifications.Raised{New: c.alerts})
			want := []routines.OutsideAlert{{ID: "cashflux:alerts", Title: "CashFlux", Body: c.want}}
			if !reflect.DeepEqual(sent, want) {
				t.Errorf("%s: got %+v, want %+v", name, sent, want)
			}
		}
	})

	t.Run("up to three alerts send individually, above three collapses to one count", func(t *testing.T) {
		var sentThree []routines.OutsideAlert
		cb := routines.NotifyOutside(routines.OutsideOptions{
			Outside:   outsideOn,
			Translate: translate,
			Send:      func(a routines.OutsideAlert) { sentThree = append(sentThree, a) },
		})
		three := []notifications.Alert{
			{ID: "bill:rent", Title: copytext.Of("alert.bill.title", "Rent"), Body: copytext.Of("alert.bill.body", "Due")},
			{ID: "plain:2", Title: copytext.Plain("Plain 2"), Body: copytext.Of("unknown.key", "Fallback 2")},
			{ID: "plain:3", Title: copytext.Plain("Plain 3"), Body: copytext.Plain("Body 3")},
		}
		cb(t.Context(), notifications.Raised{New: three})
		wantThree := []routines.OutsideAlert{
			{ID: "bill:rent", Title: "Translated rent", Body: "Translated body"},
			{ID: "plain:2", Title: "Plain 2", Body: "Fallback 2"},
			{ID: "plain:3", Title: "Plain 3", Body: "Body 3"},
		}
		if !reflect.DeepEqual(sentThree, wantThree) {
			t.Fatalf("three alerts: got %+v, want %+v", sentThree, wantThree)
		}

		var sentFour []routines.OutsideAlert
		cb4 := routines.NotifyOutside(routines.OutsideOptions{
			Outside:   outsideOn,
			Translate: translate,
			Send:      func(a routines.OutsideAlert) { sentFour = append(sentFour, a) },
		})
		cb4(t.Context(), notifications.Raised{New: sampleAlerts(4)})
		wantFour := []routines.OutsideAlert{{ID: "cashflux:alerts", Title: "CashFlux", Body: "You have 4 new alerts in CashFlux"}}
		if !reflect.DeepEqual(sentFour, wantFour) {
			t.Fatalf("four alerts: got %+v, want %+v", sentFour, wantFour)
		}
	})
}

// An alert outside CashFlux has its days as the person who uses the app reads them.
func TestNotifyOutsideWritesDaysForThePerson(t *testing.T) {
	translate := func(key string, args ...any) string {
		return map[string]string{"title": "Late", "body": fmt.Sprintf("Due %s", args...)}[key]
	}
	alert := notifications.Alert{ID: "a", Title: copytext.OfKey("title", "Late"), Body: copytext.OfKey("body", "Due Mar 4, 2026", "2026-03-04")}
	for want, write := range map[string][]kernelcopy.Option{
		"Due Mar 4, 2026": nil,
		"Due 04/03/2026":  {kernelcopy.Days(func(day time.Time) string { return day.Format("02/01/2006") })},
	} {
		var sent []routines.OutsideAlert
		routines.NotifyOutside(routines.OutsideOptions{Outside: outsideOn, Translate: translate, Write: write, Send: func(a routines.OutsideAlert) { sent = append(sent, a) }})(
			t.Context(), notifications.Raised{New: []notifications.Alert{alert}})
		if len(sent) != 1 || sent[0].Body != want {
			t.Errorf("sent %+v, want %q", sent, want)
		}
	}
}
