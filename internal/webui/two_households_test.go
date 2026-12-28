// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// slowAccounts lists the accounts late, as a slow computer does: when the style of days has changed once more, or
// after a while.
type slowAccounts struct{ accounts.API }

func (s slowAccounts) Page(ctx context.Context, view accounts.View) (accounts.Page, error) {
	if design.Dates() == prefs.DateEU {
		for start := time.Now(); design.Dates() == prefs.DateEU && time.Since(start) < time.Second/2; {
			time.Sleep(time.Millisecond)
		}
	}
	return s.API.Page(ctx, view)
}

// stepwise does what then says after each change, so that nothing depends on how quick the computer is.
type stepwise struct {
	settings.API
	then func()
}

func (s stepwise) SetLanguage(ctx context.Context, tag string) (kernel.Receipt, error) {
	defer s.then()
	return s.API.SetLanguage(ctx, tag)
}

func (s stepwise) SetDateStyle(ctx context.Context, style settings.DateStyle) (kernel.Receipt, error) {
	defer s.then()
	return s.API.SetDateStyle(ctx, style)
}

// Two households are open in one test, and the first one has not listed its accounts yet when the second one is about
// to change its language. Each writes its days in the style that was chosen.
func TestTwoHouseholdsDoNotWriteInEachOthersStyle(t *testing.T) {
	spoken := design.Language()
	t.Cleanup(func() { design.SetLanguage(spoken) })
	first, second := followed(t, nil), followed(t, nil)
	first.host.Accounts = slowAccounts{first.host.Accounts}
	page := layer{address: "/accounts", page: true}
	var open []*window
	for _, c := range []*lived{first, second} {
		open = append(open, &window{page, c, c.open(t, page.address, "en")})
	}
	first.host.Settings = stepwise{first.host.Settings, func() {
		asked := must[settings.Calendar](t)(first.host.Settings.Calendar(t.Context()))
		for design.Language() != asked.Language || design.Dates() != asked.Dates {
			time.Sleep(time.Millisecond)
			open[0].screen.Flush()
		}
	}}
	second.host.Settings = stepwise{second.host.Settings, func() {
		open[1].screen.settle()
		open[0].screen.settle()
	}}
	for _, c := range []*lived{first, second} {
		c.writesIn(t, "es", prefs.DateEU, open)
	}
	for i, one := range open {
		if one.screen.daysAre(t, one.address, prefs.DateEU) == 0 {
			t.Errorf("window %d shows no day", i)
		}
	}
}
