// SPDX-License-Identifier: MIT

// Package signinstore keeps the sign-in of this device in a database of the browser that belongs to it
// alone, and lets the tabs take turns with it. It has the Keeper, the Turn and the news between tabs
// that internal/kernel/connection asks for.
//
// The sign-in is encrypted with a key that the browser keeps and does not give out. Beside it are only
// its number and the name of that key. It is in no other database, so nothing that copies, exports or
// syncs the household comes across it.
package signinstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// Row is the one place where the sign-in is stored.
type Row interface {
	// Read returns what is there, and false when there is nothing.
	Read(ctx context.Context) (raw string, exists bool, err error)
	// Swap puts next in the place of old, or in the empty place when old is nil. It fails with
	// connection.ErrMoved when something else is there. When it returns nil, next is on the disk.
	Swap(old *string, next string) error
}

// Keys opens the key of a name. It makes one when there is none and nothing was encrypted with it yet;
// otherwise it fails with an error that lost knows. done gives it back.
type Keys func(name string, used bool) (cipher atrest.RecordCipher, done func(), err error)

// Keeper is the connection.Keeper of a browser.
type Keeper struct {
	Row   Row
	Keys  Keys
	Clock func() time.Time
}

var _ connection.Keeper = Keeper{}

// row is the stored form.
type row struct {
	N   uint64 `json:"n"`
	Key int    `json:"key"`
	// Sealed is the record. It is bound to N, so that it cannot be put under another number.
	Sealed json.RawMessage `json:"sealed"`
}

// saved is the record as it is encrypted. A connection.Secret hides itself also in JSON, so the
// credential has a field of its own in front of it.
type saved struct {
	connection.Record
	Secret string
}

// tries is how many keys are tried when one cannot be opened or made.
const tries = 5

func keyName(key int) string { return "sign-in-" + strconv.Itoa(key) }

func recordName(n uint64) string { return "sign-in:" + strconv.FormatUint(n, 10) }

// lost reports whether an error means that nobody can read what was encrypted any more.
func lost(err error) bool {
	for _, reason := range []error{atrest.ErrRecoveryRequired, atrest.ErrMissingDeviceKey, atrest.ErrInvalidKeyState, atrest.ErrInvalidEnvelope, atrest.ErrKeyMismatch, errUnreadable} {
		if errors.Is(err, reason) {
			return true
		}
	}
	return false
}

var (
	errUnreadable = errors.New("signinstore: the saved sign-in cannot be read")
	// errNewer is no loss: a tab that runs the newer version can read it.
	errNewer = errors.New("signinstore: a newer version of CashFlux saved the sign-in")
)

// Read returns the record. One that nobody can read any more, because the browser has lost its key, is
// no sign-in: only its number is left, and the next one takes its place.
func (k Keeper) Read(ctx context.Context) (connection.Record, error) {
	raw, exists, err := k.Row.Read(ctx)
	if err != nil || !exists {
		return connection.Record{}, err
	}
	stored := parse(raw)
	rec, err := k.open(stored)
	if lost(err) {
		return connection.Record{N: stored.N}, nil
	}
	return rec, err
}

// parse returns the zero row for something that is none.
func parse(raw string) row {
	var out row
	if json.Unmarshal([]byte(raw), &out) != nil {
		return row{}
	}
	return out
}

func (k Keeper) open(stored row) (connection.Record, error) {
	if len(stored.Sealed) == 0 {
		return connection.Record{}, errUnreadable
	}
	var envelope atrest.Envelope
	if json.Unmarshal(stored.Sealed, &envelope) != nil {
		return connection.Record{}, errUnreadable
	}
	if envelope.Version > atrest.EnvelopeVersion {
		return connection.Record{}, errNewer
	}
	cipher, done, err := k.Keys(keyName(stored.Key), true)
	if err != nil {
		return connection.Record{}, err
	}
	defer done()
	plain, err := cipher.Open(recordName(stored.N), envelope)
	var in saved
	if err != nil || json.Unmarshal(plain, &in) != nil {
		return connection.Record{}, errUnreadable
	}
	out := in.Record
	out.N, out.Secret = stored.N, connection.NewSecret(in.Secret)
	return out, nil
}

// Replace puts next in the place of the record with number n. The numbers go on from the clock, so
// they also grow when the browser has thrown the database away in between.
func (k Keeper) Replace(ctx context.Context, n uint64, next connection.Record) (connection.Record, error) {
	raw, exists, err := k.Row.Read(ctx)
	if err != nil {
		return connection.Record{}, err
	}
	var before row
	var old *string
	if exists {
		before, old = parse(raw), &raw
	}
	if before.N != n {
		return connection.Record{}, connection.ErrMoved
	}
	next.N = max(n+1, uint64(max(0, k.Clock().UnixMilli())))
	after, err := k.seal(before, next)
	if err != nil {
		return connection.Record{}, err
	}
	encoded, err := json.Marshal(after)
	if err != nil {
		return connection.Record{}, fmt.Errorf("signinstore: %w", err)
	}
	if err := k.Row.Swap(old, string(encoded)); err != nil {
		return connection.Record{}, err
	}
	return next, nil
}

// seal encrypts a record with the key of the one before, or with a new one when that is lost.
func (k Keeper) seal(before row, next connection.Record) (row, error) {
	out := row{N: next.N, Key: before.Key}
	cipher, done, err := k.Keys(keyName(out.Key), len(before.Sealed) > 0)
	for i := 1; lost(err) && i < tries; i++ {
		out.Key++
		cipher, done, err = k.Keys(keyName(out.Key), false)
	}
	if err != nil {
		return row{}, err
	}
	defer done()
	plain, err := json.Marshal(saved{Record: next, Secret: next.Secret.Open()})
	if err != nil {
		return row{}, fmt.Errorf("signinstore: %w", err)
	}
	envelope, err := cipher.Seal(recordName(next.N), plain)
	if err != nil {
		return row{}, err
	}
	out.Sealed, err = envelope.Encode()
	return out, err
}
