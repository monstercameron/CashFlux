// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserlock

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/webauthn"
)

// DeviceUnlock implements lock.DeviceUnlock using the browser's WebAuthn PRF API and browserstore's
// passkey wrap.
type DeviceUnlock struct{}

var _ lock.DeviceUnlock = DeviceUnlock{}

func rpID() string {
	loc := js.Global().Get("location")
	if loc.Truthy() {
		if host := loc.Get("hostname"); host.Type() == js.TypeString && host.String() != "" {
			return host.String()
		}
	}
	return "localhost"
}

// Available implements lock.DeviceUnlock.
func (DeviceUnlock) Available(ctx context.Context) bool {
	ch := make(chan bool, 1)
	webauthn.Available(func(ok bool) { ch <- ok })
	select {
	case ok := <-ch:
		return ok
	case <-ctx.Done():
		return false
	}
}

// Registered implements lock.DeviceUnlock.
func (DeviceUnlock) Registered() (credID, prfSalt []byte, ok bool) {
	return atrest.PasskeyWrap(browserstore.SecureKeyState())
}

// Register implements lock.DeviceUnlock.
func (DeviceUnlock) Register(ctx context.Context) (credID, prfSalt, prf32 []byte, err error) {
	prfSalt = make([]byte, 32)
	if _, err = rand.Read(prfSalt); err != nil {
		return nil, nil, nil, fmt.Errorf("browserlock: prf salt: %w", err)
	}
	userIDBuf := make([]byte, 16)
	if _, err = rand.Read(userIDBuf); err != nil {
		return nil, nil, nil, fmt.Errorf("browserlock: user id: %w", err)
	}
	userID := base64.URLEncoding.EncodeToString(userIDBuf)
	rp := rpID()

	type bytesResult struct {
		data []byte
		err  error
	}
	regCh := make(chan bytesResult, 1)
	webauthn.Register(rp, userID, "CashFlux User", func(id []byte, err error) {
		regCh <- bytesResult{data: id, err: err}
	})
	select {
	case res := <-regCh:
		if res.err != nil {
			return nil, nil, nil, res.err
		}
		credID = res.data
	case <-ctx.Done():
		return nil, nil, nil, ctx.Err()
	}

	prfCh := make(chan bytesResult, 1)
	webauthn.GetPRF(rp, credID, prfSalt, func(out []byte, err error) {
		prfCh <- bytesResult{data: out, err: err}
	})
	select {
	case res := <-prfCh:
		if res.err != nil {
			return nil, nil, nil, res.err
		}
		return credID, prfSalt, res.data, nil
	case <-ctx.Done():
		return nil, nil, nil, ctx.Err()
	}
}

// Authenticate implements lock.DeviceUnlock.
func (DeviceUnlock) Authenticate(ctx context.Context, credID, prfSalt []byte) ([]byte, error) {
	type bytesResult struct {
		data []byte
		err  error
	}
	ch := make(chan bytesResult, 1)
	webauthn.GetPRF(rpID(), credID, prfSalt, func(out []byte, err error) {
		ch <- bytesResult{data: out, err: err}
	})
	select {
	case res := <-ch:
		return res.data, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Store implements lock.DeviceUnlock.
func (DeviceUnlock) Store(_ context.Context, credID, prfSalt, prf32 []byte) error {
	return wait(func(done func(error)) {
		browserstore.SetPasskeySecure(credID, prfSalt, prf32, done)
	})
}

// Remove implements lock.DeviceUnlock.
func (DeviceUnlock) Remove(_ context.Context) error {
	return wait(browserstore.RemovePasskeySecure)
}

// Unlock implements lock.DeviceUnlock.
func (DeviceUnlock) Unlock(_ context.Context, credID, prf32 []byte) error {
	err := browserstore.UnlockPasskeySecure(credID, prf32)
	if errors.Is(err, atrest.ErrKeyStateChanged) {
		if err := browserstore.ReopenSecure(); err != nil || !browserstore.AsksPasscode() {
			return err
		}
		err = browserstore.UnlockPasskeySecure(credID, prf32)
	}
	if errors.Is(err, keyring.ErrUnwrapFailed) || errors.Is(err, keyring.ErrAuthenticationFailed) || errors.Is(err, keyring.ErrWrapNotFound) {
		return errors.Join(lock.ErrWrong, err)
	}
	return err
}
