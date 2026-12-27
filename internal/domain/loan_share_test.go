// SPDX-License-Identifier: MIT

package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestShareSourceRoundTripAndLegacyDefault(t *testing.T) {
	var legacy Transaction
	if err := json.Unmarshal([]byte(`{"id":"loan-interest-car-2026-05","accountId":"car"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.ShareSource != ShareByApp {
		t.Errorf("legacy ShareSource = %q, want %q", legacy.ShareSource, ShareByApp)
	}

	rawApp, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawApp), "shareSource") {
		t.Errorf("ShareByApp should be omitted from JSON: %s", rawApp)
	}

	corrected := Transaction{ID: "loan-interest-car-2026-05", AccountID: "car", ShareSource: ShareByPerson}
	rawPerson, err := json.Marshal(corrected)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawPerson), `"shareSource":"person"`) {
		t.Errorf("ShareByPerson missing from JSON: %s", rawPerson)
	}
	var decoded Transaction
	if err := json.Unmarshal(rawPerson, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ShareSource != ShareByPerson {
		t.Errorf("decoded ShareSource = %q, want %q", decoded.ShareSource, ShareByPerson)
	}
}
