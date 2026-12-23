// SPDX-License-Identifier: MIT

//go:build js && wasm

package webbox_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/cryptobox/webbox"
)

func TestWhatIsClosedOpensWithThePasscode(t *testing.T) {
	var box, other webbox.Box
	for _, plain := range []string{"", `{"accounts":[]}`, strings.Repeat("ü", 70_000)} {
		one, err := box.Close([]byte(plain), "blue kite")
		if err != nil {
			t.Fatal(err)
		}
		two, err := box.Close([]byte(plain), "blue kite")
		if err != nil {
			t.Fatal(err)
		}
		if string(one) == string(two) {
			t.Error("the same text gives the same envelope")
		}
		if got, err := other.Open(one, "blue kite"); err != nil || string(got) != plain {
			t.Errorf("%d bytes, want %d: %v", len(got), len(plain), err)
		}
		for _, wrong := range []string{"", "Blue kite", "blue kite "} {
			if _, err := box.Open(one, wrong); !errors.Is(err, webbox.ErrOpen) {
				t.Errorf("%q: %v", wrong, err)
			}
		}
	}
}

func TestAChangedEnvelopeDoesNotOpen(t *testing.T) {
	var box webbox.Box
	closed, err := box.Close([]byte("text"), "blue kite")
	if err != nil {
		t.Fatal(err)
	}
	env, _ := cryptobox.Parse(closed)
	raw, _ := base64.StdEncoding.DecodeString(env.Cipher)
	raw[0] ^= 1
	changed, noIV, noCipher, noSalt := env, env, env, env
	changed.Cipher, noIV.IV, noCipher.Cipher, noSalt.Salt = base64.StdEncoding.EncodeToString(raw), "%", "%", "%"
	for name, env := range map[string]cryptobox.Envelope{"changed": changed, "iv": noIV, "cipher": noCipher, "salt": noSalt} {
		if _, err := box.OpenEnvelope(env, "blue kite"); err == nil {
			t.Errorf("%s: it opens", name)
		}
	}
	if _, err := box.Open([]byte("{}"), "blue kite"); !errors.Is(err, webbox.ErrOpen) {
		t.Errorf("%v", err)
	}
}

func TestForgetStartsAnew(t *testing.T) {
	var box webbox.Box
	salt := func() string {
		closed, err := box.Close([]byte("text"), "blue kite")
		if err != nil {
			t.Fatal(err)
		}
		env, _ := cryptobox.Parse(closed)
		return env.Salt
	}
	first := salt()
	if salt() != first {
		t.Error("each envelope derives a key of its own")
	}
	box.Forget()
	if salt() == first {
		t.Error("the salt stays")
	}
}
