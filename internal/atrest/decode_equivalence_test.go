// SPDX-License-Identifier: MIT

package atrest

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keyring"
)

// legacyIsSealed and legacyDecode are the pre-optimisation implementations,
// kept verbatim as oracles: the single-parse paths must classify, reject and
// open every stored value exactly as they did.
func legacyIsSealed(value string) bool {
	var header struct {
		Format string `json:"format"`
	}
	if json.Valid([]byte(value)) {
		return json.Unmarshal([]byte(value), &header) == nil && strings.HasPrefix(header.Format, EnvelopeFormat)
	}
	return damagedEnvelopeMarker.MatchString(value)
}

func legacyDecode(s Storage, key, value string) (string, error) {
	if Classify(key) == ShouldNotPersist {
		return "", ErrPersistenceForbidden
	}
	if Classify(key) == MayStayPlain {
		return value, nil
	}
	if !legacyIsSealed(value) {
		return "", ErrPlaintextRecord
	}
	e, err := DecodeStored([]byte(value))
	if err != nil {
		return "", err
	}
	if e.Kind != StoredEnvelope {
		return "", ErrInvalidEnvelope
	}
	if s.Cipher == nil {
		return "", ErrLocked
	}
	plain, err := s.Cipher.Open(key, *e.Envelope)
	if err != nil {
		return "", fmt.Errorf("open protected record: %w", err)
	}
	return string(plain), nil
}

func storedValueCorpus(t *testing.T, s Storage) []string {
	t.Helper()
	sealed, err := s.Encode("cashflux:dataset", `{"transactions":[{"id":"t1","payee":"Café ☕"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := s.Encode("cashflux:dataset", "")
	if err != nil {
		t.Fatal(err)
	}
	var e Envelope
	if err := json.Unmarshal([]byte(sealed), &e); err != nil {
		t.Fatal(err)
	}
	variant := func(edit func(map[string]any)) string {
		var m map[string]any
		if err := json.Unmarshal([]byte(sealed), &m); err != nil {
			t.Fatal(err)
		}
		edit(m)
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	return []string{
		sealed,
		empty,
		" \n" + sealed + "\n ",
		sealed[:len(sealed)/2],
		sealed + "x",
		sealed + sealed,
		variant(func(m map[string]any) { m["format"] = EnvelopeFormat + "-v9" }),
		variant(func(m map[string]any) { m["format"] = "other" }),
		variant(func(m map[string]any) { m["format"] = 7 }),
		variant(func(m map[string]any) { m["version"] = 2 }),
		variant(func(m map[string]any) { m["version"] = "1" }),
		variant(func(m map[string]any) { m["nonce"] = "AAAA" }),
		variant(func(m map[string]any) { m["nonce"] = "not base64!" }),
		variant(func(m map[string]any) { m["ciphertext"] = "AAAA" }),
		variant(func(m map[string]any) { delete(m, "keyId") }),
		variant(func(m map[string]any) { m["keyVersion"] = 99 }),
		variant(func(m map[string]any) { m["extra"] = []int{1, 2} }),
		strings.Replace(sealed, `"format"`, `"format":"x","format"`, 1),
		strings.Replace(sealed, `"format"`, `"format":"cashflux-atrest","format"`, 1),
		`{"format":"cashflux-atrest"`,
		`{"format" : "cashflux-atrest", "nonce": [}`,
		`{"accounts":[],"transactions":[]}`,
		`{"nonce":5}`,
		`{"format":null}`,
		"[1,2,3]",
		"null",
		"42",
		`"cashflux-atrest"`,
		"",
		"plain legacy text",
		"{\"format\":\"cashflux-atrest\xff\"}",
		"{\"payee\":\"\xff\xfe\"}",
	}
}

func TestIsSealedMatchesLegacy(t *testing.T) {
	s, _, _ := testStorage(t)
	for i, value := range storedValueCorpus(t, s) {
		if got, want := IsSealed(value), legacyIsSealed(value); got != want {
			t.Fatalf("value %d %.60q: IsSealed = %v, legacy %v", i, value, got, want)
		}
	}
}

func TestDecodeMatchesLegacy(t *testing.T) {
	s, _, c := testStorage(t)
	other, err := keyring.NewWorkspaceKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Destroy)
	corpus := storedValueCorpus(t, s)
	storages := map[string]Storage{
		"unlocked":  s,
		"no cipher": {Backend: s.Backend},
		"locked":    {Backend: s.Backend, Cipher: &recordTestCipher{key: c.key, scope: c.scope, workspace: c.workspace, locked: true}},
		"other key": {Backend: s.Backend, Cipher: &recordTestCipher{key: other, scope: c.scope, workspace: c.workspace}},
		"other ws":  {Backend: s.Backend, Cipher: &recordTestCipher{key: c.key, scope: c.scope, workspace: "elsewhere"}},
	}
	for name, storage := range storages {
		for _, key := range []string{"cashflux:dataset", "cashflux:dataset:head", "cashflux:theme", "cashflux:passcode"} {
			for i, value := range corpus {
				got, gotErr := storage.Decode(key, value)
				want, wantErr := legacyDecode(storage, key, value)
				if got != want || fmt.Sprint(gotErr) != fmt.Sprint(wantErr) {
					t.Fatalf("%s %s value %d %.60q: Decode = %q, %v; legacy %q, %v", name, key, i, value, got, gotErr, want, wantErr)
				}
				for _, sentinel := range []error{ErrPlaintextRecord, ErrInvalidEnvelope, ErrLocked, ErrPersistenceForbidden, ErrInvalidStoredValue, ErrKeyMismatch, keyring.ErrAuthenticationFailed} {
					if errorsIs(gotErr, sentinel) != errorsIs(wantErr, sentinel) {
						t.Fatalf("%s %s value %d: errors.Is(%v) differs: %v vs %v", name, key, i, sentinel, gotErr, wantErr)
					}
				}
			}
		}
	}
	if plain, err := s.Decode("cashflux:dataset", corpus[0]); err != nil || !strings.Contains(plain, "Café ☕") {
		t.Fatalf("authentic record = %q, %v", plain, err)
	}
}

func FuzzIsSealedMatchesLegacy(f *testing.F) {
	for _, seed := range []string{`{"format":"cashflux-atrest","nonce":"AAAA"}`, `{"format":7}`, `{"format":"cashflux-atrest"`, "null", "", "\xff"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		if got, want := IsSealed(value), legacyIsSealed(value); got != want {
			t.Fatalf("IsSealed(%q) = %v, legacy %v", value, got, want)
		}
	})
}

func errorsIs(err, target error) bool { return errors.Is(err, target) }

func FuzzDecodeMatchesLegacy(f *testing.F) {
	wk, err := keyring.NewWorkspaceKey()
	if err != nil {
		f.Fatal(err)
	}
	s := Storage{Cipher: &recordTestCipher{key: wk, scope: keyring.LocalScope("household"), workspace: "workspace"}}
	sealed, err := s.Encode("cashflux:dataset", `{"accounts":[]}`)
	if err != nil {
		f.Fatal(err)
	}
	for _, seed := range []string{sealed, sealed[:40], `{"format":"cashflux-atrest","version":1}`, `{"nonce":5}`, "plain"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		got, gotErr := s.Decode("cashflux:dataset", value)
		want, wantErr := legacyDecode(s, "cashflux:dataset", value)
		if got != want || fmt.Sprint(gotErr) != fmt.Sprint(wantErr) {
			t.Fatalf("Decode(%q) = %q, %v; legacy %q, %v", value, got, gotErr, want, wantErr)
		}
	})
}

// BenchmarkDecodeLargeRecord compares the household-sized checkpoint read with
// the legacy multi-parse path it replaced.
func BenchmarkDecodeLargeRecord(b *testing.B) {
	wk, err := keyring.NewWorkspaceKey()
	if err != nil {
		b.Fatal(err)
	}
	s := Storage{Cipher: &recordTestCipher{key: wk, scope: keyring.LocalScope("household"), workspace: "workspace"}}
	plain := `{"transactions":[` + strings.Repeat(`{"id":"txn","payee":"Grocery Store","amount":{"Amount":-1234,"Currency":"USD"}},`, 80000) + `{}]}`
	sealed, err := s.Encode("cashflux:dataset", plain)
	if err != nil {
		b.Fatal(err)
	}
	for name, decode := range map[string]func() (string, error){
		"current": func() (string, error) { return s.Decode("cashflux:dataset", sealed) },
		"legacy":  func() (string, error) { return legacyDecode(s, "cashflux:dataset", sealed) },
	} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(sealed)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := decode(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
