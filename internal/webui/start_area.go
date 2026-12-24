// SPDX-License-Identifier: MIT

package webui

import (
	"context"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	home "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
)

// startArea answers Home for somebody who has nothing in it yet.
type startArea struct{ setupArea }

// newStart is nil without the areas a new household is set up with.
func newStart(host *apphost.Host, kept bool) home.Start {
	if area, ok := newSetupArea(host, kept).(setupArea); ok {
		return startArea{area}
	}
	return nil
}

// Putting a whole household in place holds up the browser. These are how long it has before that: to
// show the page, and to show that a button was pressed.
const (
	drawn   = 300 * time.Millisecond
	pressed = 50 * time.Millisecond
)

// pause lets the browser draw what has changed.
func pause(ctx context.Context, wait time.Duration) error {
	select {
	case <-time.After(wait):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Example loads the example into a household of its own, in memory, asks for its Home and forgets it.
// So the figures are those of the example and are worked out like everybody's.
func (a startArea) Example(ctx context.Context) (dashboard.Page, error) {
	if err := pause(ctx, drawn); err != nil {
		return dashboard.Page{}, err
	}
	host, forget, err := apphost.OpenExample()
	if err != nil {
		return dashboard.Page{}, fmt.Errorf("webui: open the example: %w", err)
	}
	defer forget()
	return host.Dashboard.Page(ctx, dashboard.View{})
}

func (a startArea) OpenExample(ctx context.Context) (kernel.Receipt, error) {
	if err := pause(ctx, pressed); err != nil {
		return kernel.Receipt{}, err
	}
	return a.LoadSample(ctx)
}

// StartOwn is the way out of the example again.
func (a setupArea) StartOwn(ctx context.Context, mark string) (kernel.Receipt, error) {
	if err := pause(ctx, pressed); err != nil {
		return kernel.Receipt{}, err
	}
	return a.API.StartOwn(ctx, mark)
}

func (a startArea) IsExample(ctx context.Context) (bool, error) {
	page, err := a.API.Page(ctx, setup.View{})
	return page.Sample, err
}
