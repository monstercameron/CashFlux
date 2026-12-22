// SPDX-License-Identifier: MIT

package dashboard

import (
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Where the dashboard remembers things.
const (
	keyTiles          = "cashflux:layout"
	keyOrder          = "cashflux:layout-mode"
	keyFocus          = "cashflux:dash-preset"
	keyHidden         = "cashflux:hidden-widgets"
	keySettings       = "cashflux:widget-config"
	keyDismissals     = "cashflux:freshness-dismissals"
	keyVisitBaseline  = "cashflux:visit:baseline"
	keyVisitLast      = "cashflux:visit:lastOpen"
	keySetupDismissed = "cashflux:onboard-dismissed"
	keyImport         = "cashflux:import-wip"
	keyReviews        = "cashflux:review-resolutions"
)

// surface is the name placements of the dashboard are stored under.
const surface = "dashboard"

// stored reads a remembered value. One that cannot be read counts as never set, so a damaged
// preference cannot take the dashboard away.
func stored[T any](r kernel.Reader, key string) (T, error) {
	return storedIn[T](r, kernel.Values, key)
}

func storedIn[T any](r kernel.Reader, values kernel.Keyspace, key string) (T, error) {
	var value T
	raw, ok, err := kernel.Value(r, values, key)
	if err != nil || !ok || json.Unmarshal([]byte(raw), &value) != nil {
		var none T
		return none, err
	}
	return value, nil
}

func store(tx *kernel.Tx, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("dashboard: encode %s: %w", key, err)
	}
	return kernel.SetValue(tx, kernel.Values, key, string(raw))
}

func invalid(field, code string) error {
	var problems kernel.Problems
	problems.Add(field, code)
	return problems.Err()
}
