// SPDX-License-Identifier: MIT

package keyring

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func testFastPBKDF2() PBKDF2Deriver {
	return PBKDF2Func(func(password string, salt []byte, _, keyLen int) ([]byte, error) {
		sum := sha256.Sum256(append([]byte(password), salt...))
		out := make([]byte, keyLen)
		copy(out, sum[:])
		return out, nil
	})
}

func testMarshaledKeyring(t *testing.T) (*Keyring, *WorkspaceKey, []byte) {
	t.Helper()
	wk, err := NewWorkspaceKey()
	if err != nil {
		t.Fatal(err)
	}
	kr, err := NewKeyring(wk)
	if err != nil {
		t.Fatal(err)
	}
	if err := kr.AddPasscodeWrap(wk, "correct-horse", testFastPBKDF2()); err != nil {
		t.Fatal(err)
	}
	if _, err := kr.AddRecoveryWrap(wk); err != nil {
		t.Fatal(err)
	}
	if err := kr.AddPasskeyWrap(wk, []byte("cred-id-1"), bytes.Repeat([]byte{0x11}, 16), bytes.Repeat([]byte{0x22}, PRFOutputSize)); err != nil {
		t.Fatal(err)
	}
	if err := kr.AddDeviceWrap(wk, "dev-1", AESGCMWrapper{Key: bytes.Repeat([]byte{0x33}, KeySize)}); err != nil {
		t.Fatal(err)
	}
	blob, err := kr.Marshal(wk)
	if err != nil {
		t.Fatal(err)
	}
	return kr, wk, blob
}

func mutateKeyringJSON(t *testing.T, raw []byte, fn func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	fn(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	// A map comes out in the order of the alphabet, which is not the canonical one.
	// Put it right where possible, so that a case fails for what it changed.
	var kr Keyring
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.DisallowUnknownFields()
	if dec.Decode(&kr) != nil {
		return out
	}
	if out, err = json.Marshal(kr.canonical()); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIsSealedTakesIDsButNoNames(t *testing.T) {
	kr, wk, _ := testMarshaledKeyring(t)
	for id, want := range map[string]bool{
		"":                                    true,
		"dev-7f3a_2.b:1":                      true,
		strings.Repeat("d", maxWrapIDBytes):   true,
		strings.Repeat("d", maxWrapIDBytes+1): false,
		"Marcus's phone":                      false,
		"telefón":                             false,
	} {
		next := *kr
		next.Keys = append([]VersionedKey(nil), kr.Keys...)
		next.Keys[0].Wraps = append([]WrapEntry(nil), kr.Keys[0].Wraps...)
		for i := range next.Keys[0].Wraps {
			if next.Keys[0].Wraps[i].Kind == WrapDevice {
				next.Keys[0].Wraps[i].ID = id
			}
		}
		blob, err := next.Marshal(wk)
		if err != nil {
			t.Fatal(err)
		}
		if got := IsSealed(blob); got != want {
			t.Errorf("a device with the id %.20q: IsSealed = %v, want %v", id, got, want)
		}
	}
}

func TestIsSealedAcceptsWriterOutput(t *testing.T) {
	kr, wk, blob := testMarshaledKeyring(t)
	if !IsSealed(blob) {
		t.Fatal("IsSealed rejected valid keyring with all wrap kinds")
	}
	// Rotated multi-version keyring.
	next, err := kr.RotateRetainingWraps(func(k *Keyring, w *WorkspaceKey) error {
		return k.AddDeviceWrap(w, "dev-2", AESGCMWrapper{Key: bytes.Repeat([]byte{0x44}, KeySize)})
	})
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := kr.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	if !IsSealed(rotated) {
		t.Fatal("IsSealed rejected valid rotated keyring")
	}
	wk.Destroy()
	next.Destroy()
}

func TestIsSealedTable(t *testing.T) {
	_, _, valid := testMarshaledKeyring(t)

	// Re-encode with pretty printing to verify non-canonical JSON is rejected.
	var prettyBuf bytes.Buffer
	if err := json.Indent(&prettyBuf, valid, "", "  "); err != nil {
		t.Fatal(err)
	}

	// Build non-canonical base64 inside metadataMAC (newline inserted).
	var parsed map[string]any
	if err := json.Unmarshal(valid, &parsed); err != nil {
		t.Fatal(err)
	}
	macB64 := parsed["metadataMAC"].(string)
	badB64 := strings.Replace(string(valid), macB64, macB64[:4]+"\n"+macB64[4:], 1)

	// Duplicate top-level key.
	dupField := strings.Replace(string(valid), `"formatVersion":2,`, `"formatVersion":2,"formatVersion":2,`, 1)

	// Wrong field ordering (metadataMAC first).
	reordered := `{"metadataMAC":` + mustJSONString(t, macB64) + `,` + strings.TrimPrefix(strings.Replace(string(valid), `,"metadataMAC":`+mustJSONString(t, macB64), "", 1), "{")

	cases := []struct {
		name string
		data []byte
		want bool
	}{
		{"valid marshaled", valid, true},
		{"nil", nil, false},
		{"empty", []byte{}, false},
		{"plain text", []byte("not a keyring"), false},
		{"plain json", []byte(`{"secret":"joint checking"}`), false},
		{"cryptobox envelope marker", []byte("\x00cf1\x00{\"v\":1}"), false},
		{"trailing bytes", append(append([]byte(nil), valid...), ' '), false},
		{"leading whitespace", append([]byte(" "), valid...), false},
		{"pretty printed json", prettyBuf.Bytes(), false},
		{"reordered fields", []byte(reordered), false},
		{"duplicate top-level field", []byte(dupField), false},
		{"non-canonical base64 newline", []byte(badB64), false},
		{"unknown top-level field", mutateKeyringJSON(t, valid, func(m map[string]any) { m["extra"] = "hi" }), false},
		{"unknown key field", mutateKeyringJSON(t, valid, func(m map[string]any) {
			keys := m["keys"].([]any)
			keys[0].(map[string]any)["note"] = "hi"
		}), false},
		{"unknown wrap field", mutateKeyringJSON(t, valid, func(m map[string]any) {
			keys := m["keys"].([]any)
			wraps := keys[0].(map[string]any)["wraps"].([]any)
			wraps[0].(map[string]any)["hint"] = "birthday"
		}), false},
		{"wrong formatVersion", mutateKeyringJSON(t, valid, func(m map[string]any) { m["formatVersion"] = 1 }), false},
		{"zero currentVersion", mutateKeyringJSON(t, valid, func(m map[string]any) { m["currentVersion"] = 0 }), false},
		{"empty keys", mutateKeyringJSON(t, valid, func(m map[string]any) { m["keys"] = []any{} }), false},
		{"empty wraps on current version", mutateKeyringJSON(t, valid, func(m map[string]any) {
			keys := m["keys"].([]any)
			keys[0].(map[string]any)["wraps"] = []any{}
		}), false},
		{"short metadataMAC", mutateKeyringJSON(t, valid, func(m map[string]any) {
			m["metadataMAC"] = base64.StdEncoding.EncodeToString(make([]byte, 31))
		}), false},
		{"wrong keyCheck size", mutateKeyringJSON(t, valid, func(m map[string]any) {
			keys := m["keys"].([]any)
			keys[0].(map[string]any)["keyCheck"] = base64.StdEncoding.EncodeToString(make([]byte, 16))
		}), false},
		{"wrong passcode iterations", mutateKeyringJSON(t, valid, func(m map[string]any) {
			for _, w := range m["keys"].([]any)[0].(map[string]any)["wraps"].([]any) {
				wm := w.(map[string]any)
				if wm["kind"] == "passcode" {
					wm["iterations"] = 1000
				}
			}
		}), false},
		{"wrong passcode salt size", mutateKeyringJSON(t, valid, func(m map[string]any) {
			for _, w := range m["keys"].([]any)[0].(map[string]any)["wraps"].([]any) {
				wm := w.(map[string]any)
				if wm["kind"] == "passcode" {
					wm["salt"] = base64.StdEncoding.EncodeToString(make([]byte, 8))
				}
			}
		}), false},
		{"passcode carrying prfSalt", mutateKeyringJSON(t, valid, func(m map[string]any) {
			for _, w := range m["keys"].([]any)[0].(map[string]any)["wraps"].([]any) {
				wm := w.(map[string]any)
				if wm["kind"] == "passcode" {
					wm["prfSalt"] = base64.StdEncoding.EncodeToString(make([]byte, 16))
				}
			}
		}), false},
		{"recovery carrying salt", mutateKeyringJSON(t, valid, func(m map[string]any) {
			for _, w := range m["keys"].([]any)[0].(map[string]any)["wraps"].([]any) {
				wm := w.(map[string]any)
				if wm["kind"] == "recovery" {
					wm["salt"] = base64.StdEncoding.EncodeToString(make([]byte, 16))
				}
			}
		}), false},
		{"device nonce too large", mutateKeyringJSON(t, valid, func(m map[string]any) {
			for _, w := range m["keys"].([]any)[0].(map[string]any)["wraps"].([]any) {
				wm := w.(map[string]any)
				if wm["kind"] == "device" {
					wm["nonce"] = base64.StdEncoding.EncodeToString(make([]byte, 65))
				}
			}
		}), false},
		{"device wrapped too large", mutateKeyringJSON(t, valid, func(m map[string]any) {
			for _, w := range m["keys"].([]any)[0].(map[string]any)["wraps"].([]any) {
				wm := w.(map[string]any)
				if wm["kind"] == "device" {
					wm["wrapped"] = base64.StdEncoding.EncodeToString(make([]byte, 4097))
				}
			}
		}), false},
		{"oversized blob", make([]byte, MaxKeyringSize+1), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsSealed(tc.data); got != tc.want {
				t.Fatalf("IsSealed(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func mustJSONString(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
