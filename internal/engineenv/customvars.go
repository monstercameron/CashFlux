// SPDX-License-Identifier: MIT

package engineenv

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// addCustomFieldVars folds each NUMBER custom field into the surface as
// cf_<entity>_<key>, summed over that entity's collection (NOT scaled — values are
// taken as-is). Transaction fields are period-scoped; account/goal fields exclude
// archived.
func addCustomFieldVars(out map[string]float64, d Data, start, end time.Time) {
	for _, def := range d.CustomDefs {
		name := CustomFieldVar(def)
		if name == "" {
			continue
		}
		var total float64
		add := func(custom map[string]any) {
			if v, ok := numFrom(custom, def.Key); ok {
				total += v
			}
		}
		switch def.EntityType {
		case "transaction":
			for _, t := range d.Transactions {
				if dateutil.InRange(t.Date, start, end) {
					add(t.Custom)
				}
			}
		case "account":
			for _, a := range d.Accounts {
				if !a.Archived {
					add(a.Custom)
				}
			}
		case "budget":
			for _, b := range d.Budgets {
				add(b.Custom)
			}
		case "goal":
			for _, g := range d.Goals {
				if !g.Archived {
					add(g.Custom)
				}
			}
		case "member":
			for _, m := range d.Members {
				add(m.Custom)
			}
		case "task":
			for _, t := range d.Tasks {
				add(t.Custom)
			}
		}
		out[name] = total
	}
}

// CustomFieldVar returns the engine variable name a numeric custom-field definition
// produces (cf_<entity>_<key>), or "" if the def is not a numeric field the surface
// folds in. Lets callers map a Def back to its metric without re-deriving the scheme.
func CustomFieldVar(def customfields.Def) string {
	if def.Type != customfields.TypeNumber {
		return ""
	}
	short := entityTypeShort(def.EntityType)
	if short == "" {
		return ""
	}
	return "cf_" + short + "_" + def.Key
}

// CustomFieldNames returns the cf_* variable names the given defs produce, in
// definition order — for the binding editor's reference list.
func CustomFieldNames(defs []customfields.Def) []string {
	var out []string
	for _, def := range defs {
		if name := CustomFieldVar(def); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// entityTypeShort maps a custom-field EntityType to the cf_ namespace segment.
func entityTypeShort(entityType string) string {
	switch entityType {
	case "transaction":
		return "txn"
	case "account":
		return "acct"
	case "budget":
		return "budget"
	case "goal":
		return "goal"
	case "member":
		return "member"
	case "task":
		return "task"
	}
	return ""
}

// numFrom reads a numeric value for key from a custom map. Store-loaded JSON
// numbers arrive as float64; ints are accepted too. Non-numeric values are skipped.
func numFrom(custom map[string]any, key string) (float64, bool) {
	v, ok := custom[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}
