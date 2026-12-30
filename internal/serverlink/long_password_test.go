// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// The real server says why it does not take a password, in words that reach the sign-in.
func TestTheServerSaysThatAPasswordIsTooLong(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.device("https://app.example")
	server, err := d.Find(t.Context(), w.address, true)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("ñ", 36) + "x"
	if _, err := d.link.SignIn(t.Context(), server, connection.Way{Kind: connection.WithNewAccount, Name: "ana", Password: long}); !errors.Is(err, connection.ErrPasswordLong) {
		t.Errorf("a new account: %v", err)
	}
}
