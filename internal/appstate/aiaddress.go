// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/store"
)

// The address of the AI service belongs to this device, like the key that is sent there. A household from
// a file, a backup or another device therefore never brings its own.

// DatasetWithAIAddress returns data, a saved household from a file, with address in place of the address
// of the AI service that it has.
func DatasetWithAIAddress(data []byte, address string) ([]byte, error) {
	ds, err := store.Import(data)
	if err != nil {
		return nil, fmt.Errorf("appstate: read household: %w", err)
	}
	if ds.Settings.OpenAIBaseURL == address {
		return data, nil
	}
	ds.Settings.OpenAIBaseURL = address
	return store.Export(ds)
}

// ChangesWithAIAddress returns changes, which came from another device, with address in place of the
// address of the AI service that they have. It leaves changes itself as it is.
func ChangesWithAIAddress(changes []store.RecordChange, address string) ([]store.RecordChange, error) {
	out := append([]store.RecordChange(nil), changes...)
	for i, c := range out {
		if c.Table != "settings" || c.After == nil {
			continue
		}
		var settings store.Settings
		if err := json.Unmarshal(c.After, &settings); err != nil {
			return nil, fmt.Errorf("appstate: read changed settings: %w", err)
		}
		if settings.OpenAIBaseURL == address {
			continue
		}
		settings.OpenAIBaseURL = address
		after, err := json.Marshal(settings)
		if err != nil {
			return nil, fmt.Errorf("appstate: write changed settings: %w", err)
		}
		out[i].After = after
	}
	return out, nil
}
