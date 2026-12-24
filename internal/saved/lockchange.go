// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
)

// The names of what depends on the passcode, besides the household.
const (
	LockKey    = "cashflux:applock"
	SignInsKey = "cashflux:credvault"
	AIKey      = "cashflux:cred:openai"
	// These three let the device's own lock, such as a fingerprint, stand in for the passcode.
	DeviceUnlockKey      = "cashflux:webauthn-credid"
	DeviceUnlockSaltKey  = "cashflux:webauthn-salt"
	DeviceUnlockVaultKey = "cashflux:webauthn-vault"
	// LockChangeKey has a LockChange that has begun and is not finished.
	LockChangeKey = "cashflux:applock-transition"
)

// LockNames are the names of what a LockChange replaces besides the household.
func LockNames() []string {
	return []string{LockKey, SignInsKey, AIKey, DeviceUnlockKey, DeviceUnlockSaltKey, DeviceUnlockVaultKey}
}

// lockHousehold are the names of the household that a LockChange compares besides its checkpoint.
var lockHousehold = []string{HeadKey, GenerationKey, OwnerKey, WorkspacesKey}

// ErrSignIns means that the saved sign-ins cannot be read.
var ErrSignIns = errors.New("credential vault: unreadable data")

// ErrAIKey means that the saved AI key cannot be read.
var ErrAIKey = errors.New("ai key: unreadable data")

// ErrParked means that another workspace's saved bundle cannot be opened.
var ErrParked = errors.New("parked workspace: unreadable data")

// SignIn is how to sign in at the bank of an account. Every field may be empty.
type SignIn struct {
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	LoginURL  string `json:"loginUrl,omitempty"`
	Notes     string `json:"notes,omitempty"` // e.g. security-question answers, phone PIN
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// IsEmpty reports whether the sign-in carries no data, so that it can be dropped.
func (s SignIn) IsEmpty() bool {
	return s.Username == "" && s.Password == "" && s.LoginURL == "" && s.Notes == ""
}

// Passcodes open and close what a passcode protects by itself, inside the encryption of the device.
type Passcodes struct {
	// Open undoes the encryption with the passcode until now.
	Open func(raw []byte) ([]byte, error)
	// Close encrypts with the new passcode.
	Close func(plain []byte) ([]byte, error)
}

// LockChange is a new passcode, or none, with everything that changes with it. The key of the device's
// storage changes in one transaction and the records in another. The LockChange is stored before both,
// so that a start after a crash in between finishes it. It is only ever stored encrypted.
type LockChange struct {
	Passcode string            `json:"passcode"`
	Values   map[string]string `json:"values"`
	Expected map[string]string `json:"expected"`
}

// NewLockChange prepares the change to passcode, or to none. now has what lies on the device under
// LockNames, the DatasetKey, the four other names of the household, and any parked workspaces under
// ParkedPrefix, and dataset is the whole household. ErrSignIns means that the sign-ins cannot be read
// (dropSignIns gives them up); ErrAIKey means that the saved AI key cannot be read; ErrParked means
// that a parked workspace closed by an earlier version cannot be opened.
func NewLockChange(passcode string, lock applock.Config, now map[string]string, dataset, generation string, codes Passcodes, dropSignIns bool) (*LockChange, error) {
	raw, err := json.Marshal(lock)
	if err != nil {
		return nil, fmt.Errorf("prepare App Lock settings: %w", err)
	}
	expected := make(map[string]string, 11)
	for _, name := range append(append(LockNames(), DatasetKey), lockHousehold...) {
		if v, ok := now[name]; ok {
			expected[name] = v
		}
	}
	c := &LockChange{Passcode: passcode, Expected: expected, Values: map[string]string{
		LockKey: string(raw), DatasetKey: dataset, HeadKey: "", GenerationKey: generation, SignInsKey: "",
		OwnerKey: now[OwnerKey], WorkspacesKey: now[WorkspacesKey],
		// What the device's own lock opens is the passcode until now.
		DeviceUnlockKey: "", DeviceUnlockSaltKey: "", DeviceUnlockVaultKey: "",
	}}
	if raw := now[SignInsKey]; raw != "" && !dropSignIns {
		if c.Values[SignInsKey], err = reclose(raw, codes); err != nil {
			return nil, err
		}
	}
	if cryptobox.IsEnvelope([]byte(now[DatasetKey])) && passcode != "" {
		closed, err := codes.Close([]byte(dataset))
		if err != nil {
			return nil, err
		}
		c.Values[DatasetKey] = string(closed)
	}
	if c.Values[AIKey], err = recloseAIKey(now[AIKey], passcode != "", codes); err != nil {
		return nil, err
	}
	if err := recloseParkedAll(now, passcode, codes, c); err != nil {
		return nil, err
	}
	return c, nil
}

// recloseParkedAll re-closes (or opens when removing the lock) any parked workspace whose stored
// dataset is an early-version passcode envelope.
func recloseParkedAll(now map[string]string, passcode string, codes Passcodes, c *LockChange) error {
	var parked []string
	for name, val := range now {
		if id, ok := strings.CutPrefix(name, ParkedPrefix); ok && id != "" && val != "" {
			parked = append(parked, name)
		}
	}
	slices.Sort(parked)
	for _, name := range parked {
		updated, changed, err := recloseParked(name, now[name], passcode, codes)
		if err != nil {
			return err
		}
		if changed {
			c.Values[name], c.Expected[name] = updated, now[name]
		}
	}
	return nil
}

func recloseParked(name, raw, passcode string, codes Passcodes) (string, bool, error) {
	var bundle map[string]string
	if err := json.Unmarshal([]byte(raw), &bundle); err != nil {
		if cryptobox.IsEnvelope([]byte(raw)) || strings.Contains(raw, cryptobox.EnvelopeMarker) {
			return "", false, fmt.Errorf("%w (%s): invalid bundle", ErrParked, name)
		}
		return "", false, nil
	}
	ds := bundle[DatasetKey]
	if !cryptobox.IsEnvelope([]byte(ds)) {
		return "", false, nil
	}
	plain, err := codes.Open([]byte(ds))
	if err != nil {
		return "", false, fmt.Errorf("%w (%s): %v", ErrParked, name, err)
	}
	if passcode != "" {
		closed, err := codes.Close(plain)
		if err != nil {
			return "", false, err
		}
		bundle[DatasetKey] = string(closed)
	} else {
		bundle[DatasetKey] = string(plain)
	}
	encoded, err := json.Marshal(bundle)
	if err != nil {
		return "", false, fmt.Errorf("prepare workspace %s: %w", name, err)
	}
	return string(encoded), true, nil
}

// reclose returns the sign-ins under the new passcode.
func reclose(raw string, codes Passcodes) (string, error) {
	encoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", fmt.Errorf("%w: invalid base64", ErrSignIns)
	}
	plain, err := codes.Open(encoded)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrSignIns, err)
	}
	var signIns map[string]SignIn
	if err := json.Unmarshal(plain, &signIns); err != nil {
		return "", fmt.Errorf("%w: invalid contents", ErrSignIns)
	}
	closed, err := codes.Close(plain)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(closed), nil
}

// recloseAIKey returns the key of the AI service under the new passcode, or as it is without one. The
// record still says which address the key was entered for.
func recloseAIKey(raw string, closes bool, codes Passcodes) (string, error) {
	if raw == "" {
		return "", nil
	}
	record, err := aicred.Parse([]byte(raw))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrAIKey, err)
	}
	key, envelope := record.Key, ""
	if record.Envelope != "" {
		plain, err := codes.Open([]byte(record.Envelope))
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrAIKey, err)
		}
		key = string(plain)
	}
	if closes {
		closed, err := codes.Close([]byte(key))
		if err != nil {
			return "", err
		}
		key, envelope = "", string(closed)
	}
	next, err := aicred.New(key, envelope, record.Remember)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrAIKey, err)
	}
	next.Address = record.Address
	encoded, err := aicred.Marshal(next)
	return string(encoded), err
}

// ReadLockChange reads a LockChange that has begun. A damaged one is refused, because the key alone would
// change without its records. old means that an early version wrote it, which knew no journal: it needs
// Renew before it is finished.
func ReadLockChange(raw string) (c *LockChange, old bool, err error) {
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return nil, false, fmt.Errorf("read pending App Lock change: %w", err)
	}
	if c == nil {
		return nil, false, errors.New("pending App Lock data is incomplete")
	}
	var lock applock.Config
	if err := json.Unmarshal([]byte(c.Values[LockKey]), &lock); err != nil || lock.Enabled != (c.Passcode != "") {
		return nil, false, errors.New("pending App Lock settings are inconsistent")
	}
	if lock.Enabled && !lock.Verify(c.Passcode) {
		return nil, false, errors.New("pending App Lock passcode does not match its settings")
	}
	for _, name := range append(LockNames(), DatasetKey) {
		if _, ok := c.Values[name]; !ok {
			return nil, false, errors.New("pending App Lock data is incomplete")
		}
		if _, ok := c.Expected[name]; !ok {
			return nil, false, errors.New("pending App Lock preconditions are incomplete")
		}
	}
	if len(c.Values) == 7 && len(c.Expected) == 7 {
		return c, true, nil
	}
	for _, name := range []string{HeadKey, GenerationKey} {
		if _, ok := c.Values[name]; !ok {
			return nil, false, errors.New("pending App Lock checkpoint is incomplete")
		}
	}
	for _, name := range lockHousehold {
		if _, ok := c.Expected[name]; !ok {
			return nil, false, errors.New("pending App Lock checkpoint preconditions are incomplete")
		}
	}
	if len(c.Values) != len(c.Expected) || c.Values[HeadKey] != "" || c.Values[GenerationKey] == "" {
		return nil, false, errors.New("pending App Lock data has unexpected records")
	}
	base := make(map[string]bool, 11)
	for _, name := range append(append(LockNames(), DatasetKey), lockHousehold...) {
		base[name] = true
	}
	for name := range c.Values {
		if base[name] {
			continue
		}
		id, ok := strings.CutPrefix(name, ParkedPrefix)
		if !ok || id == "" {
			return nil, false, errors.New("pending App Lock data has unexpected records")
		}
		if _, ok := c.Expected[name]; !ok {
			return nil, false, errors.New("pending App Lock preconditions are incomplete")
		}
	}
	return c, false, nil
}

// Renew lets a LockChange of an early version replace the household whose head and generation lie on the
// device. It then only lacks a generation of its own. With a journal it is refused: its checkpoint would
// drop what was changed after it.
func (c *LockChange) Renew(head, generation string) error {
	if head != "" {
		return errors.New("the older App Lock change needs dataset recovery")
	}
	c.Values[HeadKey] = ""
	c.Expected[HeadKey], c.Expected[GenerationKey] = "", generation
	return nil
}

// Finish returns what is written once the key has changed, and what has to be on the device still. raw is
// the LockChange as it is stored, which goes in the same transaction.
func (c *LockChange) Finish(raw string) (values, expected map[string]string) {
	c.Values[LockChangeKey], c.Expected[LockChangeKey] = "", raw
	return c.Values, c.Expected
}

// FinishAround is Finish without the household, for when that has been saved again since the LockChange was
// prepared: the passcode does not close it, so it can stay as it is. It returns false when the household is
// one that the passcode does close, as early versions did.
func (c *LockChange) FinishAround(raw string) (values, expected map[string]string, ok bool) {
	if cryptobox.IsEnvelope([]byte(c.Expected[DatasetKey])) {
		return nil, nil, false
	}
	values, expected = map[string]string{LockChangeKey: ""}, map[string]string{LockChangeKey: raw}
	for _, name := range LockNames() {
		values[name], expected[name] = c.Values[name], c.Expected[name]
	}
	for name, val := range c.Values {
		if strings.HasPrefix(name, ParkedPrefix) {
			values[name], expected[name] = val, c.Expected[name]
		}
	}
	return values, expected, true
}
