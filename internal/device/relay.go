// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// jevState is what this window knows about Jev. Its key is never written to the device.
type jevState struct {
	On       bool   `json:"-"`
	Key      string `json:"-"`
	Untested bool   `json:"-"`
}

// inUse is the key while Jev may be asked.
func (s jevState) inUse() string {
	if !s.On {
		return ""
	}
	return s.Key
}

// jevInWindow returns typedJev, unless everything on the device was deleted since then, here or in another window.
func (d *Device) jevInWindow(now state) jevState {
	if d.typedJev != nil && !d.typedJevSince.Equal(now.Since) {
		d.typedJev, d.typedJevSince = nil, time.Time{}
	}
	if d.typedJev == nil {
		return jevState{}
	}
	return *d.typedJev
}

func (d *Device) currentJev() (jevState, error) {
	now, err := d.state()
	if err != nil {
		return jevState{}, err
	}
	return d.jevInWindow(now), nil
}

// SetRelay is that of settings.AIDevice.
func (d *Device) SetRelay(ctx context.Context, on bool) error {
	sync, err := d.syncStatus(ctx)
	if err != nil {
		return err
	}
	now, err := ask(d, d.ai)
	if err != nil {
		return err
	}
	if on && now.Address != "" {
		return invalid("relay", settings.ProblemOwnAddress)
	}
	next := now
	if next.Relay = on; possible(next.Mode, sync) == settings.AIKey && !next.Untested {
		if next, err = d.tested(ctx, next); err != nil {
			return err
		}
	}
	return d.do(ctx, "setRelay", func() error {
		return d.changeAI(now, func(s *aiState) { *s = next })
	})
}

// SetJev is that of settings.AIDevice.
func (d *Device) SetJev(ctx context.Context, on bool) error {
	before, err := ask(d, d.currentJev)
	if err != nil {
		return err
	}
	next := before
	if next.On = on; on {
		if next, err = d.testedJev(ctx, next); err != nil {
			return err
		}
	}
	return d.do(ctx, "setJev", func() error { return d.changeJev(before, next) })
}

// SetJevKey is that of settings.AIDevice. The key stays in this window only and is never written to the device.
func (d *Device) SetJevKey(ctx context.Context, key string) error {
	before, err := ask(d, d.currentJev)
	if err != nil {
		return err
	}
	next := jevState{On: before.On, Key: strings.TrimSpace(key), Untested: true}
	switch {
	case next.Key == "":
		return invalid("key", settings.ProblemNoKey)
	case next.On:
		if next, err = d.testedJev(ctx, next); err != nil {
			return err
		}
	}
	return d.do(ctx, "setJevKey", func() error { return d.changeJev(before, next) })
}

// RemoveJevKey is that of settings.AIDevice. state.Since stays, because keys in other windows hang on it.
func (d *Device) RemoveJevKey(ctx context.Context) error {
	return d.do(ctx, "removeJevKey", func() error {
		d.typedJev, d.typedJevSince = nil, time.Time{}
		return nil
	})
}

// testedJev asks Jev about its key.
func (d *Device) testedJev(ctx context.Context, next jevState) (jevState, error) {
	if d.options.AI == nil {
		return next, invalid("", settings.ProblemNotHere)
	}
	if next.Key == "" {
		return next, invalid("jev", settings.ProblemNoKey)
	}
	if err := d.options.AI.TryJev(ctx, next.Key); err != nil {
		return next, reason("key", err)
	}
	next.Untested = false
	return next, nil
}

// changeJev keeps next in this window over what was read before a request, unless somebody changed it in the meantime.
func (d *Device) changeJev(before, next jevState) error {
	now, err := d.state()
	if err != nil {
		return err
	}
	if d.jevInWindow(now) != before {
		return kernel.ErrConflict
	}
	if next.Key != "" && now.Since.IsZero() {
		now.Since = d.app.ClockNow()
		if err := d.save(map[string]string{stateKey: encode(now)}); err != nil {
			return err
		}
	}
	if next.Key == "" {
		d.typedJev, d.typedJevSince = nil, time.Time{}
		return nil
	}
	d.typedJev, d.typedJevSince = &next, now.Since
	return nil
}
