// SPDX-License-Identifier: MIT

package txntable

import "testing"

func TestColWidthsClampEncodeDecodeAndReset(t *testing.T) {
	w := WithColWidth(nil, "account", 280)
	w = WithColWidth(w, "date", 12)          // clamps up to 84
	w = WithColWidth(w, "description", 9999) // clamps down to 840
	if w["account"] != 280 || w["date"] != 84 || w["description"] != 840 {
		t.Fatalf("unexpected clamped widths: %+v", w)
	}

	raw := EncodeColWidths(w)
	got := DecodeColWidths(raw)
	if len(got) != 3 || got["account"] != 280 || got["date"] != 84 || got["description"] != 840 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	reset := WithoutColWidth(got, "account")
	if _, ok := reset["account"]; ok {
		t.Fatalf("expected account width to be removed: %+v", reset)
	}
	if len(reset) != 2 {
		t.Fatalf("expected 2 remaining widths, got %d", len(reset))
	}

	if bad := DecodeColWidths("{not-json"); bad != nil {
		t.Fatalf("expected nil on invalid JSON, got %+v", bad)
	}
}
