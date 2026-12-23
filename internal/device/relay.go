// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// jevState is what the device keeps about Jev. The fields are as in aiState.
type jevState struct {
	On       bool   `json:"on,omitempty"`
	Key      string `json:"key,omitempty"`
	Untested bool   `json:"untested,omitempty"`
}

// inUse is the key while Jev may be asked.
func (s jevState) inUse() string {
	if !s.On {
		return ""
	}
	return s.Key
}

// SetRelay is that of settings.AIDevice.
func (d *Device) SetRelay(ctx context.Context, on bool) error {
	sync, err := d.syncStatus(ctx)
	if err != nil {
		return err
	}
	now, err := ask(d, d.state)
	if err != nil {
		return err
	}
	if on && now.AI.Address != "" {
		return invalid("relay", settings.ProblemOwnAddress)
	}
	next := now.AI
	if next.Relay = on; possible(next.Mode, sync) == settings.AIKey && !next.Untested {
		if next, err = d.tested(ctx, next); err != nil {
			return err
		}
	}
	return d.do(ctx, "setRelay", func() error {
		return d.changeAI(now.AI, func(s *aiState) { *s = next })
	})
}

// SetJev is that of settings.AIDevice.
func (d *Device) SetJev(ctx context.Context, on bool) error {
	now, err := ask(d, d.state)
	if err != nil {
		return err
	}
	next := now.Jev
	if next.On = on; on {
		if next, err = d.testedJev(ctx, next); err != nil {
			return err
		}
	}
	return d.do(ctx, "setJev", func() error { return d.changeJev(now.Jev, next) })
}

// SetJevKey is that of settings.AIDevice.
func (d *Device) SetJevKey(ctx context.Context, key string) error {
	now, err := ask(d, d.state)
	if err != nil {
		return err
	}
	next := jevState{On: now.Jev.On, Key: strings.TrimSpace(key), Untested: true}
	switch {
	case next.Key == "":
		return invalid("key", settings.ProblemNoKey)
	case next.On:
		if next, err = d.testedJev(ctx, next); err != nil {
			return err
		}
	}
	return d.do(ctx, "setJevKey", func() error { return d.changeJev(now.Jev, next) })
}

// RemoveJevKey is that of settings.AIDevice.
func (d *Device) RemoveJevKey(ctx context.Context) error {
	return d.do(ctx, "removeJevKey", func() error {
		return d.setState(func(s *state) { s.Jev = jevState{} })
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

// changeJev saves next over what was read before a request, unless somebody changed it in the meantime.
func (d *Device) changeJev(before, next jevState) error {
	now, err := d.state()
	if err != nil {
		return err
	}
	if now.Jev != before {
		return kernel.ErrConflict
	}
	return d.setState(func(s *state) { s.Jev = next })
}
