// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// afterPrefix opens the drawer that asks for the passcode before CashFlux locks later. The minutes follow.
const afterPrefix = "after-"

func (p *page) lockControls(ctx context.Context, now rx.Getter[settings.LockStatus]) h.Node {
	shown := func(t *rx.Track) string { // while the drawer is open, what it is about
		if wanted, ok := strings.CutPrefix(p.rc.Query(t, design.OpenKey), afterPrefix); ok {
			if m, err := strconv.Atoi(wanted); err == nil && slices.Contains(settings.LockMinutes(), m) {
				return wanted
			}
		}
		return strconv.Itoa(now(t).Minutes)
	}
	choices := func(ctx context.Context, _ *rx.Track) []kit.Option {
		var out []kit.Option
		for _, minutes := range settings.LockMinutes() {
			label := kit.Lit(message(ctx, "lock.minutes", minutes))
			if minutes == 0 {
				label = kit.Msg("web.settings.lock.closing")
			}
			out = append(out, kit.Option{Value: strconv.Itoa(minutes), Label: label})
		}
		return out
	}
	minutes := control{
		key: "lock.after",
		reading: func(ctx context.Context, t *rx.Track) string {
			for _, option := range choices(ctx, t) {
				if option.Value == shown(t) {
					return option.Label.Getter(ctx)(t)
				}
			}
			return shown(t)
		},
		draw: func(ctx context.Context, common kit.Common) h.Node {
			value := rx.New(shown(rx.Untracked()))
			run := design.NewCommand(ctx)
			rx.WatchSync(ctx, func(t *rx.Track) {
				cur := shown(t)
				if !run.IsBusy(t) {
					value.Set(cur)
				}
			})
			return kit.Select(ctx, kit.SelectOpts{
				Common: common, Value: value,
				OnChange: func(want string) {
					m, err := strconv.Atoi(want)
					if err != nil {
						return
					}
					if settings.LocksLater(now(rx.Untracked()).Minutes, m) {
						p.open(afterPrefix + want)()
						return
					}
					value.Set(want)
					run.Queue(design.RunOpts{
						Do: func(ctx context.Context) (kernel.Receipt, error) {
							return kernel.Receipt{}, p.area.SetLockMinutes(ctx, m, "")
						},
						Then: func(kernel.Receipt) { p.refresh() },
						Invalid: func(problems []kernel.Problem) {
							if slices.ContainsFunc(problems, func(pr kernel.Problem) bool { return pr.Code == settings.ProblemPasscode }) {
								p.open(afterPrefix + want)()
								return
							}
							value.Set(shown(rx.Untracked()))
							why := p.app.Problem(&kernel.InvalidError{Problems: problems})
							p.app.Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit(why), Duration: messageFor})
						},
					})
				},
				OptionsFn: func(t *rx.Track) []kit.Option { return choices(ctx, t) },
			})
		},
	}
	unlock := p.flag("lock.device", func(t *rx.Track) bool { return now(t).DeviceUnlock }, ofDevice(p.area.SetDeviceUnlock)).
		helped().while(func(t *rx.Track) bool { return now(t).CanDeviceUnlock })
	return controls(ctx, kit.Text{}, minutes, unlock)
}

// lockLater asks for the passcode, because CashFlux then stays open for longer.
func (p *page) lockLater(ctx context.Context, wanted string, close func()) h.Node {
	minutes, err := strconv.Atoi(wanted)
	if err != nil || !slices.Contains(settings.LockMinutes(), minutes) {
		return design.Gone(ctx, close)
	}
	return ask(ctx, p, question[codeDraft]{
		text: []kit.Text{kit.Msg("web.settings.lock.after.text")}, fields: codeField,
		save: kit.Msg("web.settings.lock.after.save"), done: kit.Msg("web.settings.lock.after.saved"), close: close,
		do: func(ctx context.Context, d codeDraft) error { return p.area.SetLockMinutes(ctx, minutes, d.Passcode) },
	})
}
