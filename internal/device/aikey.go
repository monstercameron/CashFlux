// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// keyRecord is the only place where the key of the AI service is kept, and only when the person asked
// for that. The app from before the new interface uses the same one, so the choice made there counts here,
// and the other way round. A Drawer that is locked with a passcode encrypts it.
const keyRecord = "cashflux:cred:openai"

// What Drawer.Get returns when it cannot hand out a value.
var (
	// ErrLocked means that nothing can be read until somebody enters the passcode.
	ErrLocked = errors.New("device: the device is locked")
	// ErrUnreadableKey means that the kept key does not open, while everything else does. Set still replaces
	// or deletes it.
	ErrUnreadableKey = errors.New("device: the kept key of the AI service cannot be read")
)

// keptKey returns the record of the key, and an empty one without a key. One that does not open is
// ErrUnreadableKey, whether the Drawer or this package found that out. raw is what the Drawer holds.
func (d *Device) keptKey() (record aicred.Credential, raw string, err error) {
	raw, err = d.options.Drawer.Get(keyRecord)
	if err != nil {
		return record, "", fmt.Errorf("read the key of the AI service: %w", err)
	}
	if raw == "" {
		return record, "", nil
	}
	if record, err = aicred.Parse([]byte(raw)); err != nil || record.Key == "" {
		return aicred.Credential{}, raw, ErrUnreadableKey
	}
	return record, raw, nil
}

// ai returns what is known about the service, with its key: the one of this window, or the kept one. AI
// is only on when there is a key and it belongs to the address that somebody turned AI on for. A kept key
// that does not open counts as none, and stays until somebody enters another one or removes it.
func (d *Device) ai() (aiState, error) {
	now, err := d.state()
	if err != nil {
		return aiState{}, err
	}
	if typed := d.inWindow(now); typed != nil {
		return *typed, nil
	}
	ai := now.AI
	kept, _, err := d.keptKey()
	switch {
	case errors.Is(err, ErrUnreadableKey):
		ai = ai.withoutKey()
		ai.Unreadable = true
		return ai, nil
	case err != nil:
		return aiState{}, err
	case kept.Key == "":
		return ai.withoutKey(), nil
	}
	if kept.Address == "" || !aiprovider.SameService(kept.Address, serviceOf(ai)) {
		// Nobody has turned AI on for this address, so nothing goes there yet. A record of earlier versions
		// names none: their key went to the address in the household's settings.
		address := kept.Address
		if address == "" {
			address = d.app.Settings().OpenAIBaseURL
		}
		ai = aiState{Mode: ai.Mode, Address: shortAddress(address)}
	}
	if ai.Untested = !ai.Tested; ai.Untested {
		ai.Mode = ai.withoutKey().Mode
	}
	ai.Key, ai.Remember = kept.Key, true
	return ai, nil
}

// inWindow returns typed, unless everything on the device was deleted since then, here or in another window.
func (d *Device) inWindow(now state) *aiState {
	if d.typed != nil && !d.typedSince.Equal(now.Since) {
		d.typed = nil
	}
	return d.typed
}

// withoutKey returns what is left of ai when its key is gone.
func (ai aiState) withoutKey() aiState {
	ai.Key, ai.Remember, ai.Unreadable, ai.Models, ai.Untested, ai.Tested = "", false, false, nil, false, false
	if ai.Mode == settings.AIKey {
		ai.Mode = settings.AIOff
	}
	return ai
}

// shortAddress is empty for the address of OpenAI, as a person leaves it.
func shortAddress(address string) string {
	if full, err := aiprovider.Address(address); err == nil {
		if standard, err := aiprovider.Address(""); err == nil && full == standard {
			return ""
		}
	}
	return strings.TrimSpace(address)
}

// setAI saves a change of what is known about the service.
func (d *Device) setAI(change func(*aiState)) error {
	now, err := d.ai()
	if err != nil {
		return err
	}
	change(&now)
	return d.keepAI(now)
}

// changeAI saves a change to what was read before a request. When somebody changed it in the meantime,
// such as turned AI off, that stays and it fails with kernel.ErrConflict.
func (d *Device) changeAI(before aiState, change func(*aiState)) error {
	now, err := d.ai()
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(now, before) {
		return kernel.ErrConflict
	}
	change(&now)
	return d.keepAI(now)
}

// keepAI saves ai. A key that nobody asked to remember stays in this window: the device then holds neither
// the key nor that it was in use, and the record of the key before it is deleted in the same write.
func (d *Device) keepAI(ai aiState) error {
	now, err := d.state()
	if err != nil {
		return err
	}
	_, before, err := d.keptKey()
	unreadable := errors.Is(err, ErrUnreadableKey)
	if err != nil && !unreadable {
		return err
	}
	record := ""
	var typed *aiState
	switch {
	case ai.Key != "" && ai.Remember:
		now.AI = ai
		now.AI.Tested = !ai.Untested
		if record, err = recordOf(ai); err != nil {
			return err
		}
	case ai.Key != "":
		now.AI, typed = ai.withoutKey(), &ai
		if now.Since.IsZero() {
			now.Since = d.app.ClockNow()
		}
	default:
		now.AI = ai.withoutKey()
	}
	values := map[string]string{stateKey: encode(now)}
	if !ai.Unreadable && (unreadable || record != before) {
		values[keyRecord] = record
	}
	if err := d.save(values); err != nil {
		return err
	}
	d.typed, d.typedSince = typed, now.Since
	return nil
}

func recordOf(ai aiState) (string, error) {
	address, err := aiprovider.Address(ai.Address)
	if err != nil {
		return "", invalid("address", settings.ProblemAddress)
	}
	record, err := aicred.New(ai.Key, "", true)
	if err != nil {
		return "", fmt.Errorf("remember the key of the AI service: %w", err)
	}
	record.Address = address
	raw, err := aicred.Marshal(record)
	if err != nil {
		return "", fmt.Errorf("remember the key of the AI service: %w", err)
	}
	return string(raw), nil
}

// RememberKey is that of settings.AIDevice.
func (d *Device) RememberKey(ctx context.Context, on bool) error {
	return d.do(ctx, "rememberKey", func() error {
		now, err := d.ai()
		if err != nil {
			return err
		}
		if now.Key == "" {
			return invalid("key", settings.ProblemNoKey)
		}
		now.Remember = on
		return d.keepAI(now)
	})
}

// SignOut leaves the sync account and removes any AI key kept on this device or held in an open window.
func (d *Device) SignOut(ctx context.Context) (settings.Exit, error) {
	if d.options.Sync == nil {
		return d.Sync.SignOut(ctx)
	}
	hasKey, err := ask(d, func() (bool, error) {
		now, err := d.state()
		if err != nil {
			return false, err
		}
		_, before, err := d.keptKey()
		unreadable := errors.Is(err, ErrUnreadableKey)
		if err != nil && !unreadable {
			return false, err
		}
		ai := now.AI
		if typed := d.inWindow(now); typed != nil {
			ai = *typed
		}
		clean := ai.withoutKey()
		return before != "" || unreadable || d.typed != nil || d.typedJev != nil || !now.Since.IsZero() || !reflect.DeepEqual(now.AI, clean), nil
	})
	if err != nil {
		return settings.Exit{}, err
	}
	sync, err := d.syncStatus(ctx)
	if err != nil {
		return settings.Exit{}, err
	}
	out := settings.Exit{Deleted: true, Told: true}
	if sync.Account != "" || !hasKey {
		if out, err = d.Sync.SignOut(ctx); err != nil {
			return settings.Exit{}, err
		}
	}
	return out, d.do(ctx, "signOut", func() error {
		now, err := d.state()
		if err != nil {
			return err
		}
		ai := now.AI
		if typed := d.inWindow(now); typed != nil {
			ai = *typed
		}
		_, before, err := d.keptKey()
		unreadable := errors.Is(err, ErrUnreadableKey)
		if err != nil && !unreadable {
			return err
		}
		clean := ai.withoutKey()
		if before == "" && !unreadable && d.typed == nil && d.typedJev == nil && now.Since.IsZero() && reflect.DeepEqual(now.AI, clean) {
			return nil
		}
		now.AI = clean
		now.Since = time.Time{}
		values := map[string]string{stateKey: encode(now)}
		if unreadable || before != "" {
			values[keyRecord] = ""
		}
		if err := d.save(values); err != nil {
			return err
		}
		d.typed, d.typedSince = nil, time.Time{}
		d.typedJev, d.typedJevSince = nil, time.Time{}
		return nil
	})
}
