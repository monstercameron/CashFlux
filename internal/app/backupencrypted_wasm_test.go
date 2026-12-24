// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// The three questions for the passphrase of a backup hide what is typed, and the browser does not offer
// it again.
func TestThePassphraseOfABackupIsHidden(t *testing.T) {
	_, view, dialog := baseFixture(t)
	asks := func(question string) *uistate.DialogRequest {
		t.Helper()
		request := dialog()
		if request == nil || request.Message != uistate.T(question) {
			t.Fatalf("%s: asked %+v", question, request)
		}
		found := false
		for _, field := range view.AllByTag("input") {
			if field.Attr("id") != dialogInputID {
				continue
			}
			found = true
			if kind, offers := field.Attr("type"), field.Attr("autocomplete"); kind != "password" || offers != "off" {
				t.Errorf("%s: the field is type=%q, autocomplete=%q", question, kind, offers)
			}
		}
		if !found {
			t.Errorf("%s: there is no field", question)
		}
		return request
	}

	backupEverythingEncrypted()
	asks("backup.passphrasePrompt").OnResult(true, "a long passphrase")
	asks("backup.passphraseConfirm").OnResult(true, "another passphrase")

	openBackup(cryptobox.Marshal(cryptobox.Envelope{V: cryptobox.CurrentVersion, Alg: cryptobox.AlgAESGCM, Salt: "00", IV: "00", Cipher: "00"}))
	asks("backup.unlockPrompt").OnResult(false, "")
}
