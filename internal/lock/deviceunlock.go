// SPDX-License-Identifier: MIT

package lock

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// DeviceUnlock is the device's own lock, such as a fingerprint, face or PIN (WebAuthn PRF).
// It has no browser code here; internal/lock/browserlock implements it for browsers.
type DeviceUnlock interface {
	// Available reports whether this device supports passkey PRF unlock.
	Available(ctx context.Context) bool
	// Registered reports whether a passkey wrap is stored on the key of this device, and returns
	// its public credential ID and PRF salt. Readable even while the storage is locked.
	Registered() (credID, prfSalt []byte, ok bool)
	// Register prompts the authenticator to create a passkey and returns its credential ID,
	// 32-byte PRF salt, and 32-byte PRF output.
	Register(ctx context.Context) (credID, prfSalt, prf32 []byte, err error)
	// Authenticate prompts the authenticator with credID and prfSalt and returns the 32-byte PRF output.
	Authenticate(ctx context.Context, credID, prfSalt []byte) (prf32 []byte, err error)
	// Store wraps the storage key under the passkey (credID, prfSalt, prf32).
	Store(ctx context.Context, credID, prfSalt, prf32 []byte) error
	// Remove deletes the passkey wrap from the storage key.
	Remove(ctx context.Context) error
	// Unlock opens the storage key with the passkey PRF output. Returns ErrWrong when it does not open.
	Unlock(ctx context.Context, credID, prf32 []byte) error
}

// deviceUnlockOn reports whether both the storage key passkey wrap and its protected metadata records are present.
func (l *Lock) deviceUnlockOn() (bool, error) {
	if l.o.DeviceUnlock == nil {
		return false, nil
	}
	if _, _, ok := l.o.DeviceUnlock.Registered(); !ok {
		return false, nil
	}
	for _, key := range []string{saved.DeviceUnlockKey, saved.DeviceUnlockSaltKey, saved.DeviceUnlockVaultKey} {
		val, err := l.o.Place.Get(key)
		if err != nil {
			return false, err
		}
		if val == "" {
			return false, nil
		}
	}
	return true, nil
}

// SetDeviceUnlock implements settings.Lock.
func (l *Lock) SetDeviceUnlock(ctx context.Context, on bool) error {
	if l.o.DeviceUnlock == nil {
		return invalid("", settings.ProblemDeviceUnlock)
	}
	l.turn.Lock()
	defer l.turn.Unlock()
	c, err := l.config()
	if err != nil {
		return err
	}
	if !l.on(c) {
		return invalid("", settings.ProblemNoLock)
	}
	if !on {
		if err := l.o.Place.Set(map[string]string{
			saved.DeviceUnlockKey: "", saved.DeviceUnlockSaltKey: "", saved.DeviceUnlockVaultKey: "",
		}); err != nil {
			return named(err)
		}
		if err := l.o.DeviceUnlock.Remove(ctx); err != nil {
			return named(err)
		}
		l.told(ctx, "lock.deviceUnlock")
		return nil
	}
	if !l.o.DeviceUnlock.Available(ctx) {
		return invalid("", settings.ProblemDeviceUnlock)
	}
	passcode := l.used()
	if passcode == "" {
		return invalid("", settings.ProblemDeviceUnlock)
	}
	// Read any prior values so keep.Place allows overwriting them.
	for _, key := range []string{saved.DeviceUnlockKey, saved.DeviceUnlockSaltKey, saved.DeviceUnlockVaultKey} {
		if _, err := l.o.Place.Get(key); err != nil {
			return named(err)
		}
	}
	credID, prfSalt, prf32, err := l.o.DeviceUnlock.Register(ctx)
	if err != nil || len(credID) == 0 || len(prfSalt) == 0 || len(prf32) != 32 {
		clear(prf32)
		return invalid("", settings.ProblemDeviceUnlock)
	}
	defer clear(prf32)
	if l.used() != passcode {
		return invalid("", settings.ProblemDeviceUnlock)
	}
	vaultJSON, err := sealPasscodeVault(passcode, prf32)
	if err != nil {
		return fmt.Errorf("lock: wrap passcode for device unlock: %w", err)
	}
	if err := l.o.Place.Set(map[string]string{
		saved.DeviceUnlockKey:      base64.StdEncoding.EncodeToString(credID),
		saved.DeviceUnlockSaltKey:  base64.StdEncoding.EncodeToString(prfSalt),
		saved.DeviceUnlockVaultKey: string(vaultJSON),
	}); err != nil {
		return named(err)
	}
	if err := l.o.DeviceUnlock.Store(ctx, credID, prfSalt, prf32); err != nil {
		_ = l.o.Place.Set(map[string]string{
			saved.DeviceUnlockKey: "", saved.DeviceUnlockSaltKey: "", saved.DeviceUnlockVaultKey: "",
		})
		return named(err)
	}
	l.told(ctx, "lock.deviceUnlock")
	return nil
}

// CanDeviceUnlock reports whether the device's own lock can open CashFlux right now from the lock screen.
// Works both after a page reload and while staying in the same page.
func (l *Lock) CanDeviceUnlock(ctx context.Context) bool {
	if l.o.DeviceUnlock == nil || !l.o.Vault.On() {
		return false
	}
	if _, _, ok := l.o.DeviceUnlock.Registered(); !ok {
		return false
	}
	return l.o.DeviceUnlock.Available(ctx)
}

// UnlockWithDevice opens CashFlux using the device's own lock (WebAuthn PRF). On any failure, the storage
// remains locked and ProblemDeviceUnlock is returned so the person can still unlock with their passcode.
func (l *Lock) UnlockWithDevice(ctx context.Context) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	if !l.Locked() {
		return nil
	}
	if l.o.DeviceUnlock == nil {
		return invalid("", settings.ProblemDeviceUnlock)
	}
	credID, prfSalt, ok := l.o.DeviceUnlock.Registered()
	if !ok {
		return invalid("", settings.ProblemDeviceUnlock)
	}
	prf32, err := l.o.DeviceUnlock.Authenticate(ctx, credID, prfSalt)
	if err != nil || len(prf32) != 32 {
		clear(prf32)
		return invalid("", settings.ProblemDeviceUnlock)
	}
	defer clear(prf32)
	if l.o.Vault.Locked() {
		err := l.o.DeviceUnlock.Unlock(ctx, credID, prf32)
		if errors.Is(err, ErrWrong) {
			return invalid("", settings.ProblemDeviceUnlock)
		}
		if err != nil {
			return err
		}
	}
	passcode := ""
	if l.o.Vault.On() {
		vaultRaw, err := l.o.Place.Get(saved.DeviceUnlockVaultKey)
		if err != nil || vaultRaw == "" {
			_ = l.o.Vault.Lock(ctx)
			return invalid("", settings.ProblemDeviceUnlock)
		}
		passcode, err = openPasscodeVault([]byte(vaultRaw), prf32)
		if err != nil || passcode == "" {
			_ = l.o.Vault.Lock(ctx)
			return invalid("", settings.ProblemDeviceUnlock)
		}
	}
	l.keep(applock.Tries{})
	l.mu.Lock()
	l.passcode, l.early, l.seen = passcode, "", l.o.Now()
	l.mu.Unlock()
	if err := l.o.Keeper.Try(ctx); errors.Is(err, keep.ErrPasscode) {
		_ = l.o.Vault.Lock(ctx)
		l.use("")
		return invalid("", settings.ProblemDeviceUnlock)
	}
	_ = l.o.Keeper.Elsewhere(ctx)
	l.setUnsaved(false)
	l.ask(false)
	return nil
}

// prfVault matches internal/app/vaultfmt.go v1 so both apps read the same wrapped-passcode JSON.
type prfVault struct {
	V      int    `json:"v"`
	IV     string `json:"iv"`
	Cipher string `json:"cipher"`
}

const prfVaultVersion = 1

func sealPasscodeVault(passcode string, prf32 []byte) ([]byte, error) {
	if len(prf32) != 32 {
		return nil, fmt.Errorf("prf vault: key must be 32 bytes, got %d", len(prf32))
	}
	block, err := aes.NewCipher(prf32)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, iv, []byte(passcode), nil)
	return json.Marshal(prfVault{
		V:      prfVaultVersion,
		IV:     base64.StdEncoding.EncodeToString(iv),
		Cipher: base64.StdEncoding.EncodeToString(sealed),
	})
}

func openPasscodeVault(data, prf32 []byte) (string, error) {
	if len(prf32) != 32 {
		return "", fmt.Errorf("prf vault: key must be 32 bytes, got %d", len(prf32))
	}
	var v prfVault
	if err := json.Unmarshal(data, &v); err != nil {
		return "", fmt.Errorf("prf vault: parse: %w", err)
	}
	if v.V != prfVaultVersion || v.IV == "" || v.Cipher == "" {
		return "", errors.New("prf vault: invalid envelope")
	}
	iv, err := base64.StdEncoding.DecodeString(v.IV)
	if err != nil {
		return "", fmt.Errorf("prf vault: bad iv: %w", err)
	}
	sealed, err := base64.StdEncoding.DecodeString(v.Cipher)
	if err != nil {
		return "", fmt.Errorf("prf vault: bad cipher: %w", err)
	}
	block, err := aes.NewCipher(prf32)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(iv) != gcm.NonceSize() {
		return "", errors.New("prf vault: bad iv length")
	}
	plain, err := gcm.Open(nil, iv, sealed, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
