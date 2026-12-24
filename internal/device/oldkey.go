// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// webKey is where earlier versions kept a key for searching the web: in the household, and before that
// beside it. Nothing uses it any more. It stays until a person removes it, and is in no file.
const webKey = "cashflux:websearch-key"

// RemoveOldWebKey is that of settings.AIDevice.
func (d *Device) RemoveOldWebKey(ctx context.Context) error {
	return d.do(ctx, "removeOldWebKey", func() error {
		values, err := d.webKeyIn(true)
		if errors.Is(err, errUnreadable) {
			return invalid("", settings.ProblemDamaged)
		}
		if err != nil {
			return err
		}
		if len(values) > 0 {
			if err := d.save(values); err != nil {
				return err
			}
		}
		if err := errors.Join(d.app.DeleteKV(webKey), d.app.DeleteSettingKV(webKey)); err != nil {
			return fmt.Errorf("remove the old key: %w", err)
		}
		d.webKeyLeft = new(bool)
		return nil
	})
}

// hasWebKey reports whether an old key is left anywhere on the device.
func (d *Device) hasWebKey() (bool, error) {
	if _, there := d.app.GetSettingKV(webKey); there {
		return true, nil
	}
	if _, there := d.app.GetKV(webKey); there {
		return true, nil
	}
	if d.webKeyLeft == nil {
		values, err := d.webKeyIn(false)
		if err != nil && !errors.Is(err, errUnreadable) {
			return false, err
		}
		left := err != nil || len(values) > 0
		d.webKeyLeft = &left
	}
	return *d.webKeyLeft, nil
}

// webKeyIn returns everything the device keeps that holds the key, without it: the key itself, the
// workspaces that are not open, the copies and, when saved is set, what is saved of the open one.
func (d *Device) webKeyIn(saved bool) (map[string]string, error) {
	out := make(map[string]string)
	switch raw, err := d.options.Drawer.Get(webKey); {
	case err != nil:
		return nil, fmt.Errorf("read the old key: %w", err)
	case raw != "":
		out[webKey] = ""
	}
	books, err := d.books()
	if err != nil {
		return nil, err
	}
	copies, err := d.copies()
	if err != nil {
		return nil, err
	}
	var names []string
	if saved {
		names = append(names, datasetKey)
	}
	for _, each := range copies {
		names = append(names, copyPrefix+each.ID)
	}
	for _, book := range books.Workspaces {
		if book.ID != books.ActiveID {
			names = append(names, bookPrefix+book.ID)
		}
	}
	for _, name := range names {
		raw, err := d.options.Drawer.Get(name)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		without := datasetWithoutWebKey
		if strings.HasPrefix(name, bookPrefix) {
			without = bundleWithoutWebKey
		}
		left, err := without(raw)
		if err != nil {
			return nil, err
		}
		if left != raw {
			out[name] = left
		}
	}
	return out, nil
}

var errUnreadable = errors.New("device: something that may hold the old key cannot be read")

// datasetWithoutWebKey returns a saved dataset without the key, and one that does not hold it as it is.
// Everything else in it stays as it was written.
func datasetWithoutWebKey(raw string) (string, error) {
	if !strings.Contains(raw, webKey) {
		return raw, nil
	}
	parts := make(map[string]json.RawMessage)
	if json.Unmarshal([]byte(raw), &parts) != nil {
		return raw, errUnreadable
	}
	found := false
	for _, name := range []string{"appState", "settingsState"} {
		values := make(map[string]json.RawMessage)
		if part, there := parts[name]; !there || json.Unmarshal(part, &values) != nil {
			continue
		}
		if _, there := values[webKey]; there {
			found = true
			delete(values, webKey)
			parts[name] = json.RawMessage(encode(values))
		}
	}
	if !found {
		return raw, nil
	}
	return encode(parts), nil
}

// bundleWithoutWebKey is the same for a workspace that is not open. Earlier versions kept the key beside
// its dataset too.
func bundleWithoutWebKey(raw string) (string, error) {
	if !strings.Contains(raw, webKey) {
		return raw, nil
	}
	bundle := make(map[string]string)
	if json.Unmarshal([]byte(raw), &bundle) != nil {
		return raw, errUnreadable
	}
	_, found := bundle[webKey]
	delete(bundle, webKey)
	left, err := datasetWithoutWebKey(bundle[datasetKey])
	if err != nil {
		return raw, err
	}
	if !found && left == bundle[datasetKey] {
		return raw, nil
	}
	if bundle[datasetKey] = left; left == "" {
		delete(bundle, datasetKey)
	}
	return encode(bundle), nil
}
