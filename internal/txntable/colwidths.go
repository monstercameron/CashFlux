// SPDX-License-Identifier: MIT

package txntable

import "encoding/json"

// ColWidths stores user-resized column widths (in CSS pixels) keyed by stable
// column identifier ("date", "description", "category", "account", "member",
// "amount", "balance", "source"). Missing keys fall back to CSS defaults.
type ColWidths map[string]int

type colWidthBounds struct {
	min, max int
}

var colBounds = map[string]colWidthBounds{
	"date":        {min: 84, max: 240},
	"description": {min: 160, max: 840},
	"category":    {min: 110, max: 380},
	"account":     {min: 110, max: 440},
	"member":      {min: 68, max: 220},
	"amount":      {min: 90, max: 240},
	"balance":     {min: 90, max: 240},
	"source":      {min: 80, max: 240},
}

// ClampColWidth bounds px to the usable range for colKey so a column can never
// be collapsed into an unusable sliver or stretched off-screen.
func ClampColWidth(colKey string, px int) int {
	b, ok := colBounds[colKey]
	if !ok {
		b = colWidthBounds{min: 72, max: 600}
	}
	if px < b.min {
		return b.min
	}
	if px > b.max {
		return b.max
	}
	return px
}

// WithColWidth returns a copy of w with colKey set to a clamped width in px.
func WithColWidth(w ColWidths, colKey string, px int) ColWidths {
	out := make(ColWidths, len(w)+1)
	for k, v := range w {
		out[k] = v
	}
	out[colKey] = ClampColWidth(colKey, px)
	return out
}

// WithoutColWidth returns a copy of w with colKey removed so it reverts to its
// default CSS width.
func WithoutColWidth(w ColWidths, colKey string) ColWidths {
	if _, exists := w[colKey]; !exists {
		return w
	}
	out := make(ColWidths, len(w))
	for k, v := range w {
		if k != colKey {
			out[k] = v
		}
	}
	return out
}

// EncodeColWidths serializes w as compact JSON for persistence.
func EncodeColWidths(w ColWidths) string {
	if len(w) == 0 {
		return ""
	}
	b, err := json.Marshal(w)
	if err != nil {
		return ""
	}
	return string(b)
}

// DecodeColWidths parses a persisted JSON map, clamping every entry and
// ignoring malformed input gracefully.
func DecodeColWidths(raw string) ColWidths {
	if raw == "" {
		return nil
	}
	var parsed map[string]int
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil
	}
	if len(parsed) == 0 {
		return nil
	}
	out := make(ColWidths, len(parsed))
	for k, v := range parsed {
		if k == "" || v <= 0 {
			continue
		}
		out[k] = ClampColWidth(k, v)
	}
	return out
}
