// SPDX-License-Identifier: MIT

package signinstore_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/signinstore"
)

const madeUp = "made-up-credential-7291"

// place is a Row in memory.
type place struct {
	raw    *string
	before func() // runs once, between reading and writing
	broken error
}

func (p *place) Read(ctx context.Context) (string, bool, error) {
	if p.broken != nil || ctx.Err() != nil {
		return "", false, errors.Join(p.broken, ctx.Err())
	}
	if p.raw == nil {
		return "", false, nil
	}
	return *p.raw, true, nil
}

func (p *place) Swap(old *string, next string) error {
	if f := p.before; f != nil {
		p.before = nil
		f()
	}
	if p.broken != nil {
		return p.broken
	}
	if (old == nil) != (p.raw == nil) || old != nil && *old != *p.raw {
		return connection.ErrMoved
	}
	p.raw = &next
	return nil
}

// ring is a browser's keys in memory.
type ring map[string]*keyring.WorkspaceKey

type sealer struct {
	key  *keyring.WorkspaceKey
	name string
}

func (s sealer) Seal(record string, plain []byte) (atrest.Envelope, error) {
	return atrest.SealRecord(s.key, keyring.LocalScope(""), s.name, record, plain)
}

func (s sealer) Open(record string, envelope atrest.Envelope) ([]byte, error) {
	return atrest.OpenRecord(s.key, keyring.LocalScope(""), s.name, record, envelope)
}

func (r ring) open(name string, used bool) (atrest.RecordCipher, func(), error) {
	key, ok := r[name]
	if ok && key == nil {
		return nil, nil, atrest.ErrInvalidKeyState
	}
	if !ok && used {
		return nil, nil, atrest.ErrRecoveryRequired
	}
	if !ok {
		var err error
		if key, err = keyring.NewWorkspaceKey(); err != nil {
			return nil, nil, err
		}
		r[name] = key
	}
	return sealer{key, name}, func() {}, nil
}

func newKeeper() (signinstore.Keeper, *place, ring) {
	row, keys := &place{}, ring{}
	now := time.Date(2026, time.March, 18, 9, 0, 0, 0, time.UTC)
	return signinstore.Keeper{Row: row, Keys: keys.open, Clock: func() time.Time { return now }}, row, keys
}

func signedIn(secret string) connection.Record {
	return connection.Record{
		SignIn: "sign-in-1", Server: connection.Server{ID: "server-1", Address: "https://money.example", Own: true, Ways: []connection.WayKind{connection.WithPassword}},
		Account: connection.Account{ID: "account-1", Name: "priya"}, Credential: connection.Saved, Secret: connection.NewSecret(secret), Device: "device-1",
		Ended: []connection.Ended{{SignIn: "sign-in-0", Server: connection.Server{ID: "server-0", Address: "https://old.example"}}},
	}
}

func mustRead(t *testing.T, k connection.Keeper) connection.Record {
	t.Helper()
	rec, err := k.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func mustReplace(t *testing.T, k connection.Keeper, n uint64, next connection.Record) connection.Record {
	t.Helper()
	rec, err := k.Replace(t.Context(), n, next)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// What is kept comes back whole, and what is stored shows neither the credential nor whose it is.
func TestTheSignInComesBack(t *testing.T) {
	k, row, _ := newKeeper()
	if got := mustRead(t, k); !reflect.DeepEqual(got, connection.Record{}) {
		t.Fatalf("at first: %+v", got)
	}
	first := mustReplace(t, k, 0, signedIn(madeUp))
	if first.N == 0 || first.Secret.Open() != madeUp {
		t.Errorf("returned number %d", first.N)
	}
	if got := mustRead(t, k); !reflect.DeepEqual(got, first) || got.Secret.Open() != madeUp {
		t.Errorf("got %+v, want %+v", got, first)
	}
	for _, private := range []string{madeUp, "priya", "account-1", "money.example", "sign-in-1", "hidden"} {
		if strings.Contains(*row.raw, private) {
			t.Errorf("%q can be read in what is stored", private)
		}
	}

	// Signing out leaves the server and what it has to be told, and takes the credential away.
	out := connection.Record{Server: first.Server, Ended: first.Ended}
	second := mustReplace(t, k, first.N, out)
	if got := mustRead(t, k); got.N <= first.N || !got.Secret.Empty() || got.SignIn != "" || !reflect.DeepEqual(got, second) {
		t.Errorf("signed out: %+v", got)
	}
}

// Only somebody who read the newest record replaces it.
func TestAnOlderRecordChangesNothing(t *testing.T) {
	k, row, _ := newKeeper()
	first := mustReplace(t, k, 0, signedIn("one"))
	second := mustReplace(t, k, first.N, signedIn("two"))
	for _, n := range []uint64{0, first.N, second.N + 1} {
		if _, err := k.Replace(t.Context(), n, signedIn("late")); !errors.Is(err, connection.ErrMoved) {
			t.Errorf("with number %d: %v", n, err)
		}
	}
	// Another tab is faster, between reading and writing.
	row.before = func() { mustReplace(t, k, second.N, signedIn("three")) }
	if _, err := k.Replace(t.Context(), second.N, signedIn("late")); !errors.Is(err, connection.ErrMoved) {
		t.Errorf("after another tab: %v", err)
	}
	if got := mustRead(t, k); got.Secret.Open() != "three" {
		t.Error("the record of the faster tab is gone")
	}
}

// A browser that has thrown the key away has thrown the sign-in away. Signing in works again.
func TestALostKey(t *testing.T) {
	for name, harm := range map[string]func(*place, ring){
		"the key is gone":         func(_ *place, keys ring) { delete(keys, "sign-in-0") },
		"the key is damaged":      func(_ *place, keys ring) { keys["sign-in-0"] = nil },
		"it is another key":       func(_ *place, keys ring) { delete(keys, "sign-in-0"); _, _, _ = keys.open("sign-in-0", false) },
		"the record is damaged":   func(p *place, _ ring) { *p.raw = strings.Replace(*p.raw, `"ciphertext":"`, `"ciphertext":"AAAA`, 1) },
		"the envelope is damaged": func(p *place, _ ring) { *p.raw = strings.Replace(*p.raw, `"sealed":{`, `"sealed":7,"x":{`, 1) },
		"there is no record":      func(p *place, _ ring) { *p.raw = strings.Replace(*p.raw, `"sealed"`, `"other"`, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			k, row, keys := newKeeper()
			before := mustReplace(t, k, 0, signedIn(madeUp))
			harm(row, keys)
			if got := mustRead(t, k); !reflect.DeepEqual(got, connection.Record{N: before.N}) {
				t.Fatalf("got %+v", got)
			}
			mustReplace(t, k, before.N, signedIn("again"))
			if got := mustRead(t, k); got.N <= before.N || got.Secret.Open() != "again" {
				t.Errorf("after signing in again: %+v", got)
			}
		})
	}
	t.Run("nothing of it can be read", func(t *testing.T) {
		k, row, _ := newKeeper()
		mustReplace(t, k, 0, signedIn(madeUp))
		*row.raw = "torn"
		if got := mustRead(t, k); !reflect.DeepEqual(got, connection.Record{}) {
			t.Fatalf("got %+v", got)
		}
		mustReplace(t, k, 0, signedIn("again"))
		if got := mustRead(t, k); got.Secret.Open() != "again" {
			t.Errorf("after signing in again: %+v", got)
		}
	})
}

// A record belongs to its number: an older one cannot be put back under a newer number.
func TestARecordStaysWithItsNumber(t *testing.T) {
	k, row, _ := newKeeper()
	first := mustReplace(t, k, 0, signedIn("one"))
	old := *row.raw
	second := mustReplace(t, k, first.N, connection.Record{})
	*row.raw = strings.Replace(old, fmt.Sprint(`"n":`, first.N), fmt.Sprint(`"n":`, second.N), 1)
	if got := mustRead(t, k); got.SignIn != "" || !got.Secret.Empty() {
		t.Errorf("an old sign-in counts again: %+v", got)
	}
}

// An error of the disk is no sign-out: nothing is taken for lost.
func TestADiskThatFails(t *testing.T) {
	k, row, _ := newKeeper()
	first := mustReplace(t, k, 0, signedIn(madeUp))
	row.broken = errors.New("the disk is full")
	if _, err := k.Read(t.Context()); !errors.Is(err, row.broken) {
		t.Errorf("reading: %v", err)
	}
	if _, err := k.Replace(t.Context(), first.N, connection.Record{}); !errors.Is(err, row.broken) {
		t.Errorf("replacing: %v", err)
	}
	full := row.broken
	row.broken = nil
	row.before = func() { row.broken = full }
	if _, err := k.Replace(t.Context(), first.N, connection.Record{}); !errors.Is(err, full) || strings.Contains(err.Error(), madeUp) {
		t.Errorf("writing: %v", err)
	}
	row.broken = nil
	if got := mustRead(t, k); got.Secret.Open() != madeUp {
		t.Error("the sign-in is gone")
	}

	kept := *row.raw
	*row.raw = strings.Replace(kept, `"version":1`, `"version":2`, 1)
	if _, err := k.Read(t.Context()); err == nil {
		t.Error("the record of a newer version counts as no sign-in")
	}
	*row.raw = kept

	locked := errors.New("the browser does not open the keys now")
	k.Keys = func(string, bool) (atrest.RecordCipher, func(), error) { return nil, nil, locked }
	if _, err := k.Read(t.Context()); !errors.Is(err, locked) {
		t.Errorf("without keys: %v", err)
	}
	if _, err := k.Replace(t.Context(), first.N, connection.Record{}); !errors.Is(err, locked) {
		t.Errorf("replacing without keys: %v", err)
	}
}

// The numbers grow although the browser has thrown everything away, so that a tab that still knows the
// old one takes the new record for news.
func TestNumbersGrowAfterEverythingIsGone(t *testing.T) {
	k, row, _ := newKeeper()
	first := mustReplace(t, k, 0, signedIn("one"))
	row.raw = nil
	now := k.Clock().Add(time.Second)
	k.Clock = func() time.Time { return now }
	if again := mustReplace(t, k, 0, signedIn("two")); again.N <= first.N {
		t.Errorf("number %d after %d", again.N, first.N)
	}
	// A clock that was set back stops nothing.
	now = now.AddDate(-1, 0, 0)
	last := mustRead(t, k)
	if next := mustReplace(t, k, last.N, signedIn("three")); next.N != last.N+1 {
		t.Errorf("number %d after %d", next.N, last.N)
	}
}
