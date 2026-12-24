// SPDX-License-Identifier: MIT

package keep

import (
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// aiKey returns the record of the AI key with the key in the open. Other versions, and every change of
// the passcode, put the key into an envelope of its own. This app writes it without one, because the
// storage is encrypted as a whole. An envelope closed here could be under a passcode that another window
// is just replacing.
func (p *Place) aiKey(now Contents, err error) (string, error) {
	if err == nil {
		err = now.Errors[saved.AIKey]
	}
	switch {
	case errors.Is(err, ErrLocked):
		return "", fmt.Errorf("%w: %w", device.ErrLocked, err)
	case err != nil && now.Errors[saved.AIKey] != nil && !errors.Is(err, ErrNewer):
		p.lost = true
		return "", fmt.Errorf("%w: %w", device.ErrUnreadableKey, err)
	case err != nil:
		return "", err
	}
	raw := now.Values[saved.AIKey]
	p.others[saved.AIKey], p.lost = raw, false
	record, err := aicred.Parse([]byte(raw))
	if err != nil || record.Envelope == "" {
		return raw, nil // whoever asked says what is wrong with it
	}
	if p.key == nil {
		return "", device.ErrUnreadableKey
	}
	plain, err := p.key.Open([]byte(record.Envelope))
	if errors.Is(err, ErrPasscode) {
		return "", fmt.Errorf("%w: %w", device.ErrLocked, err)
	}
	if err != nil {
		return "", fmt.Errorf("%w: %w", device.ErrUnreadableKey, err)
	}
	record.Key, record.Envelope = string(plain), ""
	out, err := aicred.Marshal(record)
	if err != nil {
		return "", fmt.Errorf("%w: %w", device.ErrUnreadableKey, err)
	}
	return string(out), nil
}
