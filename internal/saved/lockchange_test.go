// SPDX-License-Identifier: MIT

package saved_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

const (
	oldCode = "old-passcode"
	newCode = "new-passcode"
)

// closeWith and openWith stand for the encryption with a passcode.
func closeWith(code string) func([]byte) ([]byte, error) {
	return func(plain []byte) ([]byte, error) {
		return append([]byte(cryptobox.EnvelopeMarker+code+":"), plain...), nil
	}
}

func openWith(code string) func([]byte) ([]byte, error) {
	return func(raw []byte) ([]byte, error) {
		plain, ok := bytes.CutPrefix(raw, []byte(cryptobox.EnvelopeMarker+code+":"))
		if !ok {
			return nil, errors.New("wrong passcode")
		}
		return plain, nil
	}
}

func closedText(code, plain string) string {
	raw, _ := closeWith(code)([]byte(plain))
	return string(raw)
}

func newCodes() saved.Passcodes {
	return saved.Passcodes{Open: openWith(oldCode), Close: closeWith(newCode)}
}

func lockOf(code string) applock.Config {
	if code == "" {
		return applock.Config{}
	}
	return applock.Config{}.WithPasscode(code, "salt", 5, "")
}

func aiKey(t *testing.T, key, envelope string) string {
	t.Helper()
	record, err := aicred.New(key, envelope, true)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := aicred.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

const oneSignIn = `{"checking":{"username":"sam","password":"secret"}}`

// locked is what lies on a device with a passcode, sign-ins and a key of the AI service.
func locked(t *testing.T) map[string]string {
	return map[string]string{
		saved.LockKey:         `{"enabled":true}`,
		saved.SignInsKey:      base64.StdEncoding.EncodeToString([]byte(closedText(oldCode, oneSignIn))),
		saved.AIKey:           aiKey(t, "", closedText(oldCode, "sk-1")),
		saved.DeviceUnlockKey: "finger", saved.DeviceUnlockSaltKey: "salt", saved.DeviceUnlockVaultKey: "vault",
		saved.DatasetKey: "checkpoint", saved.HeadKey: "head", saved.GenerationKey: "first",
		saved.OwnerKey: "home", saved.WorkspacesKey: "list",
	}
}

func change(t *testing.T, code string, now map[string]string, drop bool) *saved.LockChange {
	t.Helper()
	c, err := saved.NewLockChange(code, lockOf(code), now, "household", "second", newCodes(), drop)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func stored(t *testing.T, c *saved.LockChange) string {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestANewPasscodeTakesEverythingAlong(t *testing.T) {
	now := locked(t)
	c := change(t, newCode, now, false)
	if !maps.Equal(c.Expected, locked(t)) {
		t.Errorf("it compares %v", c.Expected)
	}
	raw, err := base64.StdEncoding.DecodeString(c.Values[saved.SignInsKey])
	if err != nil || string(raw) != closedText(newCode, oneSignIn) {
		t.Errorf("sign-ins: %s, %v", raw, err)
	}
	key, err := aicred.Parse([]byte(c.Values[saved.AIKey]))
	if err != nil || key.Key != "" || key.Envelope != closedText(newCode, "sk-1") || !key.Remember {
		t.Errorf("the key of the AI service: %+v, %v", key, err)
	}
	for name, want := range map[string]string{
		saved.DatasetKey: "household", saved.HeadKey: "", saved.GenerationKey: "second", saved.OwnerKey: "home", saved.WorkspacesKey: "list",
		saved.DeviceUnlockKey: "", saved.DeviceUnlockSaltKey: "", saved.DeviceUnlockVaultKey: "",
	} {
		if got, there := c.Values[name]; !there || got != want {
			t.Errorf("%s: %q, %v", name, got, there)
		}
	}
	var lock applock.Config
	if err := json.Unmarshal([]byte(c.Values[saved.LockKey]), &lock); err != nil || !lock.Verify(newCode) {
		t.Errorf("the lock does not know the new passcode: %v", err)
	}
}

func TestWithoutAPasscodeTheKeyOfTheAIServiceIsOpen(t *testing.T) {
	c := change(t, "", locked(t), true)
	if c.Values[saved.SignInsKey] != "" {
		t.Error("the sign-ins stay, although nothing can open them")
	}
	key, err := aicred.Parse([]byte(c.Values[saved.AIKey]))
	if err != nil || key.Key != "sk-1" || key.Envelope != "" {
		t.Errorf("%+v, %v", key, err)
	}
	if got := c.Values[saved.DatasetKey]; got != "household" {
		t.Errorf("the household is %q", got)
	}
}

func TestAFirstPasscode(t *testing.T) {
	now := locked(t)
	now[saved.SignInsKey], now[saved.AIKey] = "", aiKey(t, "sk-1", "")
	c := change(t, newCode, now, false)
	if key, err := aicred.Parse([]byte(c.Values[saved.AIKey])); err != nil || key.Envelope != closedText(newCode, "sk-1") {
		t.Errorf("%+v, %v", key, err)
	}
	now[saved.AIKey] = ""
	if c := change(t, newCode, now, false); c.Values[saved.SignInsKey] != "" || c.Values[saved.AIKey] != "" {
		t.Error("something came from nothing")
	}
}

// Early versions encrypted the household itself with the passcode. It stays like that.
func TestAHouseholdThatThePasscodeClosesItself(t *testing.T) {
	now := locked(t)
	now[saved.DatasetKey] = closedText(oldCode, "household")
	if got := change(t, newCode, now, false).Values[saved.DatasetKey]; got != closedText(newCode, "household") {
		t.Errorf("%q", got)
	}
	if got := change(t, "", now, true).Values[saved.DatasetKey]; got != "household" {
		t.Errorf("without a passcode %q", got)
	}
}

func TestAChangeThatCannotBePrepared(t *testing.T) {
	encode := func(plain string) string { return base64.StdEncoding.EncodeToString([]byte(plain)) }
	for name, test := range map[string]struct {
		spoil   func(now map[string]string)
		signIns bool
		wantErr error
	}{
		"sign-ins that are no text":      {func(now map[string]string) { now[saved.SignInsKey] = "%" }, true, saved.ErrSignIns},
		"sign-ins of another passcode":   {func(now map[string]string) { now[saved.SignInsKey] = encode(closedText("other", oneSignIn)) }, true, saved.ErrSignIns},
		"sign-ins that are none":         {func(now map[string]string) { now[saved.SignInsKey] = encode(closedText(oldCode, "[]")) }, true, saved.ErrSignIns},
		"an AI key that is none":         {func(now map[string]string) { now[saved.AIKey] = "{" }, false, saved.ErrAIKey},
		"an AI key of another passcode":  {func(now map[string]string) { now[saved.AIKey] = aiKey(t, "", closedText("other", "sk-1")) }, false, saved.ErrAIKey},
		"nothing in the AI key's record": {func(now map[string]string) { now[saved.AIKey] = aiKey(t, "", closedText(oldCode, "")) }, false, saved.ErrAIKey},
	} {
		t.Run(name, func(t *testing.T) {
			now := locked(t)
			test.spoil(now)
			code := newCode
			if !test.signIns {
				code = "" // then an empty key shows, which could still be closed
			}
			_, err := saved.NewLockChange(code, lockOf(code), now, "household", "second", newCodes(), !test.signIns)
			if !errors.Is(err, test.wantErr) {
				t.Errorf("got %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestNothingIsPreparedWhenClosingFails(t *testing.T) {
	broken := errors.New("no random numbers")
	codes := newCodes()
	codes.Close = func([]byte) ([]byte, error) { return nil, broken }
	for _, only := range []string{saved.SignInsKey, saved.AIKey, saved.DatasetKey} {
		now := map[string]string{only: locked(t)[only]}
		if only == saved.DatasetKey {
			now[only] = closedText(oldCode, "household")
		}
		if _, err := saved.NewLockChange(newCode, lockOf(newCode), now, "household", "second", codes, false); !errors.Is(err, broken) {
			t.Errorf("%s: %v", only, err)
		}
	}
}

func TestAChangeThatHasBegunIsReadAndFinished(t *testing.T) {
	for _, code := range []string{newCode, ""} {
		raw := stored(t, change(t, code, locked(t), code == ""))
		c, old, err := saved.ReadLockChange(raw)
		if err != nil || old || c.Passcode != code {
			t.Fatalf("%v, %v, %v", c, old, err)
		}
		values, expected := c.Finish(raw)
		if values[saved.LockChangeKey] != "" || expected[saved.LockChangeKey] != raw || len(values) != 12 || len(expected) != 12 {
			t.Errorf("it writes %d and compares %d names", len(values), len(expected))
		}
	}
}

func TestADamagedChangeIsRefused(t *testing.T) {
	good := func() *saved.LockChange { return change(t, newCode, locked(t), false) }
	for name, spoil := range map[string]func(*saved.LockChange){
		"no settings of the lock":      func(c *saved.LockChange) { delete(c.Values, saved.LockKey) },
		"a passcode without a lock":    func(c *saved.LockChange) { c.Values[saved.LockKey] = "{}" },
		"another passcode":             func(c *saved.LockChange) { c.Passcode = "another" },
		"no sign-ins":                  func(c *saved.LockChange) { delete(c.Values, saved.SignInsKey) },
		"no household":                 func(c *saved.LockChange) { delete(c.Values, saved.DatasetKey) },
		"nothing to compare":           func(c *saved.LockChange) { delete(c.Expected, saved.AIKey) },
		"no generation":                func(c *saved.LockChange) { delete(c.Values, saved.GenerationKey) },
		"an empty generation":          func(c *saved.LockChange) { c.Values[saved.GenerationKey] = "" },
		"a head":                       func(c *saved.LockChange) { c.Values[saved.HeadKey] = "head" },
		"no owner to compare":          func(c *saved.LockChange) { delete(c.Expected, saved.OwnerKey) },
		"a name that is none of these": func(c *saved.LockChange) { c.Values["cashflux:other"] = "" },
	} {
		c := good()
		spoil(c)
		if _, _, err := saved.ReadLockChange(stored(t, c)); err == nil {
			t.Errorf("%s: it is accepted", name)
		} else if strings.Contains(err.Error(), newCode) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: the error tells a secret", name)
		}
	}
	for _, raw := range []string{"{", "null", "{}"} {
		if _, _, err := saved.ReadLockChange(raw); err == nil {
			t.Errorf("%s is accepted", raw)
		}
	}
}

// Versions before the journal compared the lock and the checkpoint only.
func TestAChangeOfAnEarlyVersion(t *testing.T) {
	c := change(t, newCode, locked(t), false)
	for _, name := range []string{saved.HeadKey, saved.GenerationKey, saved.OwnerKey, saved.WorkspacesKey} {
		delete(c.Values, name)
		delete(c.Expected, name)
	}
	raw := stored(t, c)
	c, old, err := saved.ReadLockChange(raw)
	if err != nil || !old {
		t.Fatalf("%v, %v", old, err)
	}
	if err := c.Renew("head", "first"); err == nil {
		t.Error("it drops what was changed after its checkpoint")
	}
	if err := c.Renew("", "first"); err != nil {
		t.Fatal(err)
	}
	if head, there := c.Values[saved.HeadKey]; head != "" || !there || c.Expected[saved.GenerationKey] != "first" {
		t.Errorf("%v against %v", c.Values, c.Expected)
	}
}

func TestAnEmptySignIn(t *testing.T) {
	if !(saved.SignIn{UpdatedAt: "2026-05-04"}).IsEmpty() || (saved.SignIn{Notes: "the PIN of the phone"}).IsEmpty() {
		t.Error("only what somebody typed counts")
	}
}

// A key stays with the service it was entered for, whatever address is set later.
func TestAPasscodeChangeKeepsTheAddressOfTheAIKey(t *testing.T) {
	const entered, other = "https://ai.home.example/v1", "https://ai.elsewhere.example/v1"
	for name, test := range map[string]struct {
		code, plain, envelope string
	}{
		"another passcode": {newCode, "", closedText(oldCode, "sk-1")},
		"a first passcode": {newCode, "sk-1", ""},
		"no passcode":      {"", "", closedText(oldCode, "sk-1")},
	} {
		t.Run(name, func(t *testing.T) {
			record, err := aicred.New(test.plain, test.envelope, true)
			if err != nil {
				t.Fatal(err)
			}
			record.Address = entered
			raw, err := aicred.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			now := locked(t)
			now[saved.AIKey] = string(raw)
			after, err := aicred.Parse([]byte(change(t, test.code, now, true).Values[saved.AIKey]))
			if err != nil {
				t.Fatal(err)
			}
			// The next start, with another address in Settings.
			address := after.Address
			if address == "" {
				address = other // as for the records of early versions
			}
			var keys aicred.Addresses
			keys.Entered("sk-1", address)
			if !keys.Fits("sk-1", entered) || keys.Fits("sk-1", other) {
				t.Errorf("the key now belongs to %q", address)
			}
		})
	}
}

// Another window has saved the household since. That stays, and everything else gets the new passcode.
func TestAChangeIsFinishedAroundANewerHousehold(t *testing.T) {
	c := change(t, newCode, locked(t), false)
	raw := stored(t, c)
	values, expected, ok := c.FinishAround(raw)
	if !ok || len(values) != 7 || len(expected) != 7 || expected[saved.LockChangeKey] != raw || values[saved.SignInsKey] != c.Values[saved.SignInsKey] {
		t.Errorf("%v against %v, %v", values, expected, ok)
	}
	for _, name := range []string{saved.DatasetKey, saved.HeadKey, saved.GenerationKey} {
		if _, there := values[name]; there {
			t.Errorf("it replaces %s", name)
		}
	}
	now := locked(t)
	now[saved.DatasetKey] = closedText(oldCode, "household")
	if _, _, ok := change(t, newCode, now, false).FinishAround(raw); ok {
		t.Error("a household closed with the old passcode is left behind")
	}
}

func TestNewer(t *testing.T) {
	this, later := `{"schemaVersion":`+strconv.Itoa(store.SchemaVersion)+`}`, `{"schemaVersion":`+strconv.Itoa(store.SchemaVersion+1)+`}`
	for raw, want := range map[string]bool{
		this: false, later: true, saved.Checkpoint([]byte(this), "g"): false, saved.Checkpoint([]byte(later), "g"): true,
		`{"schemaVersion":9,"cashfluxRecordCheckpoint":1,"dataset":` + this + `}`: true, "": false, "damaged": false,
	} {
		if got := saved.Newer(raw); got != want {
			t.Errorf("Newer(%s) = %v", raw, got)
		}
	}
}

func TestParkedWorkspacesGoWithThePasscode(t *testing.T) {
	encodeBundle := func(ds string) string {
		raw, err := json.Marshal(map[string]string{saved.DatasetKey: ds, "cashflux:prefs": `{"theme":"dark"}`})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	const boatKey = saved.ParkedPrefix + "boat"
	const carKey = saved.ParkedPrefix + "car"

	now := locked(t)
	now[boatKey] = encodeBundle(closedText(oldCode, `{"boat":1}`))
	now[carKey] = encodeBundle(`{"car":2}`)

	// Changing the passcode re-closes early-version parked bundles and leaves plain ones untouched.
	c := change(t, newCode, now, false)
	if _, touched := c.Values[carKey]; touched {
		t.Error("plain parked workspace was rewritten needlessly")
	}
	if _, compared := c.Expected[carKey]; compared {
		t.Error("plain parked workspace was added to Expected")
	}
	var gotBoat map[string]string
	if err := json.Unmarshal([]byte(c.Values[boatKey]), &gotBoat); err != nil {
		t.Fatal(err)
	}
	if gotBoat[saved.DatasetKey] != closedText(newCode, `{"boat":1}`) || gotBoat["cashflux:prefs"] != `{"theme":"dark"}` {
		t.Errorf("re-closed parked bundle = %+v", gotBoat)
	}
	if c.Expected[boatKey] != now[boatKey] {
		t.Error("parked bundle Expected did not match original")
	}
	raw := stored(t, c)
	if read, old, err := saved.ReadLockChange(raw); err != nil || old || read.Values[boatKey] != c.Values[boatKey] {
		t.Fatalf("ReadLockChange with parked workspace = %v, %v, %v", read, old, err)
	}
	around, compared, ok := c.FinishAround(raw)
	if !ok || around[boatKey] != c.Values[boatKey] || compared[boatKey] != now[boatKey] {
		t.Errorf("FinishAround dropped parked workspace: ok=%v vals=%v", ok, around)
	}

	// Removing the lock opens the early-version parked bundle.
	opened := change(t, "", now, true)
	var openBoat map[string]string
	if err := json.Unmarshal([]byte(opened.Values[boatKey]), &openBoat); err != nil {
		t.Fatal(err)
	}
	if openBoat[saved.DatasetKey] != `{"boat":1}` {
		t.Errorf("opened parked dataset = %q", openBoat[saved.DatasetKey])
	}

	// An unopenable parked envelope refuses the change with ErrParked.
	bad := locked(t)
	bad[boatKey] = encodeBundle(closedText("other", `{"boat":1}`))
	if _, err := saved.NewLockChange(newCode, lockOf(newCode), bad, "household", "second", newCodes(), false); !errors.Is(err, saved.ErrParked) {
		t.Errorf("unopenable parked bundle err = %v, want ErrParked", err)
	}

	// ReadLockChange rejects malformed or unmatched parked keys.
	broken := change(t, newCode, now, false)
	delete(broken.Expected, boatKey)
	if _, _, err := saved.ReadLockChange(stored(t, broken)); err == nil {
		t.Error("ReadLockChange accepted parked key missing from Expected")
	}
	emptyID := change(t, newCode, locked(t), false)
	emptyID.Values[saved.ParkedPrefix] = "{}"
	emptyID.Expected[saved.ParkedPrefix] = "{}"
	if _, _, err := saved.ReadLockChange(stored(t, emptyID)); err == nil {
		t.Error("ReadLockChange accepted empty parked workspace ID")
	}
}
