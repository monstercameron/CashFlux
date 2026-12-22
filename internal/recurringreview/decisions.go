// SPDX-License-Identifier: MIT

package recurringreview

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/recurdiscover"
)

// DecisionsKey is where Decisions are stored among the settings.
const DecisionsKey = "cashflux:rhythm-detect-pins"

// Decisions are what people decided about patterns that were found.
type Decisions struct {
	// Suppressed are the signatures of patterns that somebody said do not repeat.
	Suppressed []string `json:"suppressed,omitempty"`
	// NeverMerge and ForceMerge are pairs of signatures that are not the same, or are.
	NeverMerge [][2]string `json:"neverMerge,omitempty"`
	ForceMerge [][2]string `json:"forceMerge,omitempty"`
	// SuppressedNames are the names people saw when they decided. Older decisions have none.
	SuppressedNames map[string]string `json:"suppressedNames,omitempty"`
}

// Dismissed is one pattern somebody said does not repeat.
type Dismissed struct{ Signature, Name string }

// ParseDecisions reads stored decisions. raw is empty when there are none.
func ParseDecisions(raw string) (Decisions, error) {
	var d Decisions
	if raw == "" {
		return d, nil
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return Decisions{}, fmt.Errorf("recurringreview: read decisions: %w", err)
	}
	return d, nil
}

// Encode returns decisions in their stored form.
func (d Decisions) Encode() (string, error) {
	raw, err := json.Marshal(d)
	return string(raw), err
}

// Pins returns decisions in the form the search reads.
func (d Decisions) Pins() recurdiscover.Pins {
	suppressed := make(map[string]bool, len(d.Suppressed))
	for _, s := range d.Suppressed {
		suppressed[s] = true
	}
	return recurdiscover.Pins{Suppressed: suppressed, NeverMerge: d.NeverMerge, ForceMerge: d.ForceMerge}
}

// Dismiss returns decisions that also leave out a pattern. Doing it again updates the name.
func (d Decisions) Dismiss(signature, name string) Decisions {
	if signature == "" {
		return d
	}
	if !slices.Contains(d.Suppressed, signature) {
		d.Suppressed = append(slices.Clone(d.Suppressed), signature)
	}
	if name != "" {
		names := map[string]string{signature: name}
		for s, n := range d.SuppressedNames {
			if s != signature {
				names[s] = n
			}
		}
		d.SuppressedNames = names
	}
	return d
}

// Restore returns decisions that let a pattern be found again.
func (d Decisions) Restore(signature string) Decisions {
	d.Suppressed = slices.DeleteFunc(slices.Clone(d.Suppressed), func(s string) bool { return s == signature })
	names := map[string]string{}
	for s, n := range d.SuppressedNames {
		if s != signature {
			names[s] = n
		}
	}
	d.SuppressedNames = names
	return d
}

// Dismissed lists the patterns left out, in the order in which that was decided. One without a
// name shows its signature, which is what the bank prints.
func (d Decisions) Dismissed() []Dismissed {
	out := make([]Dismissed, len(d.Suppressed))
	for i, s := range d.Suppressed {
		out[i] = Dismissed{Signature: s, Name: s}
		if name := d.SuppressedNames[s]; name != "" {
			out[i].Name = name
		}
	}
	return out
}
