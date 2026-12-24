// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

func TestAutosaveRefusesQuarantinedData(t *testing.T) {
	oldQuarantined, oldPending, oldHydrated := datasetQuarantined, quarantinePending, hydrationSucceeded
	oldHadLocal, oldEnvelope := hadLocalDataset, pendingEnvelopeRaw
	t.Cleanup(func() {
		datasetQuarantined, quarantinePending, hydrationSucceeded = oldQuarantined, oldPending, oldHydrated
		hadLocalDataset, pendingEnvelopeRaw = oldHadLocal, oldEnvelope
	})
	hadLocalDataset, pendingEnvelopeRaw = false, ""
	datasetQuarantined, quarantinePending, hydrationSucceeded = true, false, true
	if !autosaveBlocked() {
		t.Fatal("autosave should be blocked while unreadable data is quarantined")
	}
	datasetQuarantined, quarantinePending, hydrationSucceeded = false, true, true
	if !autosaveBlocked() {
		t.Fatal("autosave should be blocked while quarantine write is pending")
	}
	datasetQuarantined, quarantinePending, hydrationSucceeded = false, false, false
	if !autosaveBlocked() {
		t.Fatal("autosave should be blocked until hydration succeeds")
	}
}

func TestBootRestoresExistingQuarantineCopyForBannerAndDownload(t *testing.T) {
	const key = quarantinePrefix + "1720000000"
	const raw = `{"broken":true}`
	browserstore.Set(key, raw)
	t.Cleanup(func() { browserstore.Remove(key) })

	oldRaw, oldAvailable, oldQuarantined := quarantineRaw, quarantineAvailable, datasetQuarantined
	t.Cleanup(func() {
		quarantineRaw, quarantineAvailable, datasetQuarantined = oldRaw, oldAvailable, oldQuarantined
	})
	quarantineRaw, quarantineAvailable, datasetQuarantined = "", false, false

	if !loadQuarantineRecord() {
		t.Fatal("boot did not restore an existing quarantine record")
	}
	if !quarantineAvailable || quarantineRaw != raw {
		t.Fatalf("restored recovery state = available %v, raw %q", quarantineAvailable, quarantineRaw)
	}
	if got := string(quarantinedDownloadBytes()); got != raw {
		t.Fatalf("download bytes = %q, want %q", got, raw)
	}
}

func TestQuarantineUsesExistingCopyForRepeatedBytes(t *testing.T) {
	const key = quarantinePrefix + "1720000001"
	const raw = `{"broken":true}`
	browserstore.Set(key, raw)
	t.Cleanup(func() { browserstore.Remove(key) })

	got, ok := findQuarantineRecord([]byte(raw))
	if !ok || got != key {
		t.Fatalf("findQuarantineRecord = (%q, %v), want existing %q", got, ok, key)
	}
}

func TestQuarantineBannerNotesExactRecoveryDownload(t *testing.T) {
	global := js.Global()
	oldDocument := global.Get("document")
	global.Set("document", newQuarantineTestDocument())
	t.Cleanup(func() { global.Set("document", oldDocument) })

	oldRaw, oldAvailable, oldHidden := quarantineRaw, quarantineAvailable, quarantineBannerHidden
	t.Cleanup(func() {
		quarantineRaw, quarantineAvailable, quarantineBannerHidden = oldRaw, oldAvailable, oldHidden
	})
	const raw = `{"broken":true,"serverUrl":"https://sync.example"}`
	quarantineRaw, quarantineAvailable, quarantineBannerHidden = raw, true, false

	showQuarantineBanner()
	doc := global.Get("document")
	note := doc.Call("getElementById", "cashflux-quarantine-download-note")
	if !note.Truthy() {
		t.Fatal("quarantine banner did not show a note for the recovery download")
	}
	wantNote := uistate.T("datasetQuarantine.downloadNote")
	gotNote := note.Get("textContent").String()
	if gotNote != wantNote || !strings.Contains(strings.ToLower(gotNote), "connection") || !strings.Contains(strings.ToLower(gotNote), "for you only") {
		t.Fatalf("download note = %q, want %q naming connection details and personal use", gotNote, wantNote)
	}
	banner := doc.Call("getElementById", "cashflux-quarantine-banner")
	buttons := banner.Get("children").Index(2).Get("children")
	if got := buttons.Index(0).Get("attributes").Get("aria-describedby").String(); got != "cashflux-quarantine-download-note" {
		t.Fatalf("download button aria-describedby = %q, want cashflux-quarantine-download-note", got)
	}
	if got := string(quarantinedDownloadBytes()); got != raw {
		t.Fatalf("download bytes = %q, want exact %q", got, raw)
	}
}
