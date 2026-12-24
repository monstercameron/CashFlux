// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"os"
	"strings"
	"testing"
)

func TestWidgetCanvasStorageKeepsPendingValuesWithoutBridge(t *testing.T) {
	raw, err := os.ReadFile("../../web/widget-canvas.js")
	if err != nil {
		t.Fatal(err)
	}
	shim := string(raw)
	for _, want := range []string{
		"window.__wbPendingStorage",
		"window.__wbStorageMemory",
		"Canvas changes are waiting to save.",
		"cashfluxDataSet",
		"cashfluxStoreSet",
	} {
		if !strings.Contains(shim, want) {
			t.Errorf("widget drag shim is missing %q", want)
		}
	}
	if strings.Contains(shim, "localStorage.setItem(") || strings.Contains(shim, "sessionStorage.setItem(") {
		t.Fatal("widget drag shim writes around encrypted browserstore")
	}
}
