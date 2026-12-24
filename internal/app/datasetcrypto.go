// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/cryptobox/webbox"
)

// datasetBox closes and opens everything that the passcode of this session protects by itself. Nothing is
// closed without a passcode, and what does not open is kept as it is.
var datasetBox webbox.Box

// subtle is a convenience accessor for crypto.subtle.
func subtle() js.Value { return js.Global().Get("crypto").Get("subtle") }

// cryptoGetRandomValues fills dst with random bytes that nobody can guess.
func cryptoGetRandomValues(dst []byte) error {
	random, err := webbox.Random(len(dst))
	copy(dst, random)
	return err
}

// clearDatasetKeyCache drops every derived key. Called when the lock is enabled, changed, or removed.
func clearDatasetKeyCache() { datasetBox.Forget() }

// deriveKey hands onDone the key for a passcode and a salt in base64.
func deriveKey(passcode, saltB64 string, onDone func(key js.Value, err error)) {
	go func() { onDone(datasetBox.Key(passcode, saltB64)) }()
}

// encryptDataset hands onDone an envelope with plaintext in it. After an error the caller must keep the
// original.
func encryptDataset(plaintext []byte, passcode string, onDone func(env []byte, err error)) {
	go func() { onDone(datasetBox.Close(plaintext, passcode)) }()
}

// decryptDataset hands onDone what is in env. After an error the caller must keep the envelope as it is.
func decryptDataset(env cryptobox.Envelope, passcode string, onDone func(plaintext []byte, err error)) {
	go func() { onDone(datasetBox.OpenEnvelope(env, passcode)) }()
}
