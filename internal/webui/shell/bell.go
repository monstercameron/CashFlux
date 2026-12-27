// SPDX-License-Identifier: MIT

package shell

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const alertsAddress = "/notifications"

// The list scrolls inside the panel, so that the way to all alerts stays in sight.
var bellListStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("max-block-size: min(var(--fw-size-panel), var(--fw-size-sheet)); overflow-y: auto; overscroll-behavior: contain; scrollbar-width: thin"))
}}

// bell is the button for the alerts in the top bar, with how many are new. It opens a panel with the
// newest ones and the way to the page that has them all.
type bell struct {
	area  notifications.API
	visit func(context.Context, func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error)
	rc    *router.Context
	data  *design.Data[notifications.Bell]
	seen  *design.Command
	open  *rx.Signal[bool]
}

// bellCache remembers the last bell read for a runtime across shell remounts.
type bellCache struct {
	mu      sync.Mutex
	has     bool
	version bellVersion
	at      time.Time
	value   notifications.Bell
}

// bellVersion says which commits a bell has seen: those of the household and those of only alerts.
type bellVersion struct{ commits, alerts uint64 }

func bellVersionOf(rt *design.Runtime) bellVersion {
	seen := bellVersion{commits: rt.Commits.Peek()}
	if rt.Alerts != nil {
		seen.alerts = rt.Alerts.Peek()
	}
	return seen
}

var bellCaches sync.Map // map[any]*bellCache, keyed by *kernel.Kernel (or *design.Runtime when Kernel is nil)

func bellCacheFor(rt *design.Runtime) *bellCache {
	var key any = rt
	if rt != nil && rt.Kernel != nil {
		key = rt.Kernel
	}
	if v, ok := bellCaches.Load(key); ok {
		return v.(*bellCache)
	}
	v, _ := bellCaches.LoadOrStore(key, &bellCache{})
	return v.(*bellCache)
}

func newBell(ctx context.Context, area notifications.API) *bell {
	rt := design.Use(ctx)
	b := &bell{area: area, visit: rt.Visit, rc: router.From(ctx), open: rx.New(false)}
	if area != nil {
		look := looking(rt, area)
		b.data = design.ReadAlertsBy(ctx, rx.Const(struct{}{}), func(ctx context.Context, _ struct{}) (notifications.Bell, error) { return look(ctx) })
		b.seen = design.NewCommand(ctx)
	}
	return b
}

// looking reads the bell, reusing the result across page changes while no commit has landed and the
// clock has not moved past a minute. Checking for new alerts belongs to the routines.
func looking(rt *design.Runtime, area notifications.API) func(context.Context) (notifications.Bell, error) {
	cache := bellCacheFor(rt)
	return func(ctx context.Context) (notifications.Bell, error) {
		if err := ctx.Err(); err != nil {
			return notifications.Bell{}, err
		}
		cache.mu.Lock()
		defer cache.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return notifications.Bell{}, err
		}
		now := bellNow(rt)
		ver := bellVersionOf(rt)
		if cache.has && cache.version == ver && sameBellWindow(cache.at, now) {
			return cache.value, nil
		}
		got, err := area.Bell(ctx)
		if err != nil {
			return notifications.Bell{}, err
		}
		cache.has, cache.version, cache.at, cache.value = true, ver, now, got
		return got, nil
	}
}

func bellNow(rt *design.Runtime) time.Time {
	if rt != nil && rt.Kernel != nil {
		return rt.Kernel.Now()
	}
	return time.Time{}
}

func sameBellWindow(was, now time.Time) bool {
	if was.Equal(now) {
		return true
	}
	return !now.Before(was) && now.Sub(was) < time.Minute
}

// button is a plain link to the page when there is no list to show.
func (b *bell) button(ctx context.Context) h.Node {
	here := h.BindAttr("data-here", func(t *rx.Track) string {
		if b.rc.Location(t).Path == alertsAddress {
			return "true"
		}
		return "false"
	})
	common := kit.Common{ID: "notifications", AriaLabel: kit.Msg("web.nav.notifications")}
	if b.area == nil {
		common.Attrs = []h.Item{here}
		return design.Button(ctx, kit.ButtonOpts{Common: common, IconOnly: true, Variant: kit.Ghost, Leading: design.BellSign, Href: alertsAddress})
	}
	common.AriaLabel = b.name(ctx)
	return widgets.Popover(ctx, widgets.PopoverOpts{
		Common: common, Open: b.open, Title: kit.Msg("web.nav.notifications"), Placement: a11y.BottomEnd, PanelWidth: widgets.PopoverWidthLg,
		Trigger: func(ctx context.Context, attrs []h.Item) h.Node {
			return widgets.Badge(ctx, widgets.BadgeOpts{
				Common: kit.Common{Size: kit.SizeSm}, Count: b.fresh, Max: 9, HideZero: true, Variant: widgets.BadgeSolid, Tone: widgets.ToneDanger,
				Anchor: func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{AriaLabel: b.name(ctx), Attrs: append(attrs, here)}, IconOnly: true, Variant: kit.Ghost, Leading: design.BellSign,
					})
				},
			})
		},
		Body: b.list, OnOpenChange: b.looked,
	})
}

func (b *bell) fresh(t *rx.Track) int {
	now, _ := b.data.Get(t)
	return now.New
}

// name says how many alerts are new, because the number on the bell is only for the eye.
func (b *bell) name(ctx context.Context) kit.Text {
	language := i18n.Locale(ctx)
	return kit.Fn(func(t *rx.Track) string {
		language(t)
		if fresh := b.fresh(t); fresh > 0 {
			return i18n.Plural(ctx, "web.bell.new", float64(fresh), design.Count("count", fresh))
		}
		return i18n.T(ctx, "web.nav.notifications")
	})
}

// looked notes that somebody has seen the alerts, once they close the list. The number on the bell goes then.
func (b *bell) looked(open bool) {
	if !open && b.fresh(rx.Untracked()) > 0 {
		b.seen.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
			if b.visit != nil {
				return b.visit(ctx, func(ctx context.Context) (kernel.Receipt, error) { return b.area.Visit(ctx) })
			}
			return b.area.Visit(ctx)
		}})
	}
}

func (b *bell) list(ctx context.Context) h.Node {
	return h.Fragment(
		h.Div(bellListStyle.Sheet(), design.Load(ctx, design.LoadOpts[notifications.Bell]{
			Data: b.data, Empty: func(now notifications.Bell) bool { return len(now.Latest) == 0 },
			EmptyView: &widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.bell.empty"), Text: kit.Msg("web.bell.empty.text")},
			View: func(ctx context.Context, now rx.Getter[notifications.Bell]) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.bell.latest"), Plain: true, Rows: func(t *rx.Track) []design.Row {
					rows := make([]design.Row, 0, len(now(t).Latest))
					for _, alert := range now(t).Latest {
						rows = append(rows, b.row(ctx, alert))
					}
					return rows
				}})
			},
		})),
		design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "all-notifications"}, Label: kit.Msg("web.bell.all"), Variant: kit.Outline, Href: alertsAddress, OnClick: func() { b.open.Set(false) },
		}),
	)
}

// row leads to the alert on its page, where the buttons are that settle it.
func (b *bell) row(ctx context.Context, alert notifications.Alert) design.Row {
	out := design.Row{ID: "bell-" + alert.ID, Title: words(ctx, alert.Title), Href: alertsAddress + "?" + design.OpenKey + "=" + url.QueryEscape(alert.ID)}
	if alert.Severity == notifications.Critical {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.bell.urgent"), Tone: design.Bad})
	}
	if body := strings.TrimSuffix(words(ctx, alert.Body), "."); body != "" {
		out.Facts = append(out.Facts, design.Fact{Text: body})
	}
	out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.bell.noticed", i18n.Str("day", b.day(ctx, alert.RaisedAt)))})
	return out
}

// day writes the day of a moment, on the clock of the household. Days are midnights in UTC.
func (b *bell) day(ctx context.Context, at time.Time) string {
	k := design.Use(ctx).Kernel
	year, month, day := at.In(k.Now().Location()).Date() // moment: when the app noticed it
	return design.Day(ctx, time.Date(year, month, day, 0, 0, 0, 0, time.UTC), k.Today())
}

// words writes a text of the kernel. One of an older version has no key, only its words.
func words(ctx context.Context, text notifications.Text) string {
	if text.Key == "" {
		return text.String()
	}
	return design.Use(ctx).Notices([]kernel.Notice{{Code: text.Key, Args: text.Args}})
}
