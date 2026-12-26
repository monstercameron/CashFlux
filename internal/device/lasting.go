// SPDX-License-Identifier: MIT

package device

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// AskLasting is that of settings.Files.
func (d *Device) AskLasting(ctx context.Context) (settings.Permission, error) {
	if d.options.Lasting == nil {
		return settings.PermissionNone, nil
	}
	got, err := d.options.Lasting(ctx, true) // a person may take a while to answer, so nothing waits for it
	if err != nil {
		return got, err
	}
	return got, d.do(ctx, "askLasting", func() error { return d.setState(func(s *state) { s.Asked = true }) })
}

// LastingLater notes that the person was offered to ask and does not want to. It is not offered again.
func (d *Device) LastingLater(ctx context.Context) error {
	return d.do(ctx, "lastingLater", func() error { return d.setState(func(s *state) { s.Asked = true }) })
}

// LastingDue reports whether to offer it: not on the sample household, the browser has not agreed,
// and nobody was asked before.
func (d *Device) LastingDue(ctx context.Context) bool {
	if raw, ok := d.app.GetKV(sampleKey); ok && raw == "1" {
		return false
	}
	now, err := ask(d, d.state)
	if err != nil || now.Asked {
		return false
	}
	return d.lasting(ctx, now) == settings.PermissionOff
}

// lasting is what the browser says now. It can agree by itself later, and take it back.
func (d *Device) lasting(ctx context.Context, now state) settings.Permission {
	if d.options.Lasting == nil {
		return settings.PermissionNone
	}
	got, err := d.options.Lasting(ctx, false)
	switch {
	case err != nil:
		return settings.PermissionNone
	case got == settings.PermissionOff && now.Asked:
		return settings.PermissionRefused
	}
	return got
}
