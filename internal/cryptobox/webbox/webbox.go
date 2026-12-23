// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package webbox closes and opens the envelopes of internal/cryptobox with the browser's own
// cryptography. The key that is derived from a passcode never leaves the browser, so nothing here or in
// a log can show it.
//
// The functions wait for the browser. Call them from a goroutine, never from inside a JavaScript
// callback, where the browser could not answer.
package webbox

import (
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
)

var (
	// ErrUnavailable means that this page has no cryptography, as over plain http.
	ErrUnavailable = errors.New("webbox: the browser offers no cryptography here")
	// ErrOpen means that the passcode is not the one, or that somebody has changed the envelope.
	ErrOpen = errors.New("webbox: the envelope does not open with this passcode")
)

// Box closes and opens envelopes. Deriving a key takes a noticeable time on purpose, so a Box remembers
// the keys it has derived until Forget. The zero value is ready.
type Box struct {
	mu   sync.Mutex
	keys map[[2]string]js.Value // by salt and passcode: the salt alone would find the key of an old passcode
	salt string
}

// Forget drops the keys. Call it when the passcode changes and when the app is locked.
func (b *Box) Forget() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.keys, b.salt = nil, ""
}

// Close returns an envelope with plain in it.
func (b *Box) Close(plain []byte, passcode string) ([]byte, error) {
	salt, err := b.session()
	if err != nil {
		return nil, err
	}
	key, err := b.Key(passcode, salt)
	if err != nil {
		return nil, err
	}
	iv, err := Random(12) // a new one for every envelope, so that the salt may stay
	if err != nil {
		return nil, err
	}
	closed, err := wait(subtle().Call("encrypt", map[string]any{"name": "AES-GCM", "iv": array(iv)}, key, array(plain)))
	if err != nil {
		return nil, fmt.Errorf("webbox: encrypt: %w", err)
	}
	encode := base64.StdEncoding.EncodeToString
	return cryptobox.Marshal(cryptobox.Envelope{V: cryptobox.CurrentVersion, Alg: cryptobox.AlgAESGCM, Salt: salt, IV: encode(iv), Cipher: encode(bytes(closed))}), nil
}

// Open returns what is in an envelope.
func (b *Box) Open(closed []byte, passcode string) ([]byte, error) {
	env, ok := cryptobox.Parse(closed)
	if !ok {
		return nil, fmt.Errorf("%w: it is damaged", ErrOpen)
	}
	return b.OpenEnvelope(env, passcode)
}

// OpenEnvelope is Open for an envelope that has been parsed.
func (b *Box) OpenEnvelope(env cryptobox.Envelope, passcode string) ([]byte, error) {
	iv, err := base64.StdEncoding.DecodeString(env.IV)
	if err != nil {
		return nil, fmt.Errorf("%w: bad iv: %w", ErrOpen, err)
	}
	cipher, err := base64.StdEncoding.DecodeString(env.Cipher)
	if err != nil {
		return nil, fmt.Errorf("%w: bad cipher: %w", ErrOpen, err)
	}
	key, err := b.Key(passcode, env.Salt)
	if err != nil {
		return nil, err
	}
	plain, err := wait(subtle().Call("decrypt", map[string]any{"name": "AES-GCM", "iv": array(iv)}, key, array(cipher)))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOpen, err)
	}
	return bytes(plain), nil
}

// session returns the salt for the envelopes of this session.
func (b *Box) session() (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.salt == "" {
		salt, err := Random(16)
		if err != nil {
			return "", err
		}
		b.salt = base64.StdEncoding.EncodeToString(salt)
	}
	return b.salt, nil
}

// Key returns the key for a passcode and a salt in base64. It cannot be read, only used.
func (b *Box) Key(passcode, salt string) (js.Value, error) {
	of := [2]string{salt, passcode}
	b.mu.Lock()
	key, ok := b.keys[of]
	b.mu.Unlock()
	if ok {
		return key, nil
	}
	raw, err := base64.StdEncoding.DecodeString(salt)
	if err != nil {
		return js.Undefined(), fmt.Errorf("webbox: bad salt: %w", err)
	}
	if !subtle().Truthy() {
		return js.Undefined(), ErrUnavailable
	}
	base, err := wait(subtle().Call("importKey", "raw", array([]byte(passcode)), map[string]any{"name": "PBKDF2"}, false, []any{"deriveKey"}))
	if err != nil {
		return js.Undefined(), fmt.Errorf("webbox: take the passcode: %w", err)
	}
	key, err = wait(subtle().Call("deriveKey",
		map[string]any{"name": "PBKDF2", "hash": "SHA-256", "salt": array(raw), "iterations": cryptobox.PBKDF2Iterations},
		base, map[string]any{"name": "AES-GCM", "length": 256}, false, []any{"encrypt", "decrypt"}))
	if err != nil {
		return js.Undefined(), fmt.Errorf("webbox: derive a key: %w", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.keys == nil {
		b.keys = make(map[[2]string]js.Value)
	}
	b.keys[of] = key
	return key, nil
}

// Random returns n random bytes that nobody can guess.
func Random(n int) ([]byte, error) {
	crypto := js.Global().Get("crypto")
	if !crypto.Truthy() {
		return nil, ErrUnavailable
	}
	filled := js.Global().Get("Uint8Array").New(n)
	crypto.Call("getRandomValues", filled)
	out := make([]byte, n)
	js.CopyBytesToGo(out, filled)
	return out, nil
}

func subtle() js.Value {
	crypto := js.Global().Get("crypto")
	if !crypto.Truthy() {
		return js.Undefined()
	}
	return crypto.Get("subtle")
}

func array(raw []byte) js.Value {
	out := js.Global().Get("Uint8Array").New(len(raw))
	js.CopyBytesToJS(out, raw)
	return out
}

func bytes(buffer js.Value) []byte {
	view := js.Global().Get("Uint8Array").New(buffer)
	out := make([]byte, view.Length())
	js.CopyBytesToGo(out, view)
	return out
}

// wait returns what a promise becomes.
func wait(promise js.Value) (js.Value, error) {
	type answer struct {
		value js.Value
		err   error
	}
	answers := make(chan answer, 1)
	done := js.FuncOf(func(_ js.Value, args []js.Value) any { answers <- answer{value: first(args)}; return nil })
	failed := js.FuncOf(func(_ js.Value, args []js.Value) any {
		answers <- answer{err: errors.New(js.Global().Get("String").Invoke(first(args)).String())}
		return nil
	})
	defer done.Release()
	defer failed.Release()
	promise.Call("then", done, failed)
	got := <-answers
	return got.value, got.err
}

func first(args []js.Value) js.Value {
	if len(args) == 0 {
		return js.Undefined()
	}
	return args[0]
}
