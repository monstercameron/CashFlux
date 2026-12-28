// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"errors"
	"time"
)

// Credential is how a sign-in is renewed.
type Credential string

// The kinds of credential.
const (
	// Saved: it is in the record, and the server replaces it at each renewal.
	Saved Credential = "saved"
	// Cookie: the browser has it and sends it. The app can neither read nor delete it.
	Cookie Credential = "cookie"
	// Typed: a person typed it. It is never replaced, and it stays when the server refuses it.
	Typed Credential = "typed"
)

// Record is the one saved sign-in of this device. The zero record means that there is none.
type Record struct {
	// N counts the changes, a deletion too. The Keeper sets it.
	N uint64
	// SignIn is new for each sign-in, and empty when there is none. Server stays after signing out.
	SignIn     string
	Server     Server
	Account    Account
	Credential Credential
	Secret     Secret
	// Device is what the server calls this sign-in in the list of devices, when it said so.
	Device string
	// Refused is set when the server did not accept a Typed credential. It is not sent any more.
	Refused bool
	// Ended are the sign-ins with a cookie that ended here and that their server may not know of. While
	// one is there, nothing is renewed with that cookie.
	Ended []Ended
}

// Ended is a sign-in that a server has to be told about.
type Ended struct {
	SignIn string
	Server Server
}

// Errors of the ports.
var (
	// ErrMoved: the record is not the one that was read.
	ErrMoved = errors.New("connection: the saved sign-in changed")
	// ErrRefused: the server answered, and does not accept the credential. Nothing else is a refusal:
	// no answer, a broken one and an error of the server are other errors.
	ErrRefused = errors.New("connection: the server refused")
	ErrTaken   = errors.New("connection: the name is taken")
	// ErrBusy: the server wants to be left alone for a minute, after too many tries.
	ErrBusy = errors.New("connection: too many tries")
	// ErrSuspended: whoever runs the server has closed the account for now.
	ErrSuspended = errors.New("connection: the account is suspended")
	// ErrNotServer: what answers at the address is no CashFlux server.
	ErrNotServer = errors.New("connection: not a CashFlux server")
	// ErrPasswordLong: the server does not take a new password of this length.
	ErrPasswordLong = errors.New("connection: the password is too long")
	// ErrLate: nobody finished in the window in time.
	ErrLate = errors.New("connection: nobody finished in the window in time")
)

// Keeper keeps the record on this device, encrypted, and apart from the household.
type Keeper interface {
	Read(ctx context.Context) (Record, error)
	// Replace puts next in the place of the record with number n and returns it with its new number. It
	// fails with ErrMoved when the record has another number by now.
	Replace(ctx context.Context, n uint64, next Record) (Record, error)
}

// Turn lets one tab at a time change the record. In a browser that cannot do that, it lets everybody go
// on at once; the numbers of the record still keep one from undoing what another did.
type Turn interface {
	Take(ctx context.Context) (release func(), err error)
}

// Backend speaks with a server. It never follows a redirect, and sends a credential only to the address
// that it is given with it.
type Backend interface {
	// Look asks who answers at an address. It sends nothing secret.
	Look(ctx context.Context, address string) (Server, error)
	// SignIn returns a Grant with nothing but a RecoveryCode beside an error, when the server gave one
	// and the sign-in failed after that.
	SignIn(ctx context.Context, server Server, way Way) (Grant, error)
	// Renew exchanges a credential for a new Grant, which names the account that the server gave it
	// for. For a Typed one it asks whether it is accepted.
	//
	// It uses nothing of what it got: the server answers the old credential once more until it hears from the
	// new one, and must not hear from it before the record has it. So the Grant has no Subscription, except for
	// a Typed one, which is never replaced.
	Renew(ctx context.Context, record Record) (Grant, error)
	Subscription(ctx context.Context, server Server, short Secret) (Subscription, error)
	// End tells the server that a sign-in is over. ErrRefused means that it knows already.
	End(ctx context.Context, record Record, short Secret) error

	Send(ctx context.Context, server Server, short Secret, request Request) (Answer, error)
	// Devices sets Device.This when the server says which one it is.
	Devices(ctx context.Context, server Server, short Secret) ([]Device, error)
	// SignOutDevice fails with kernel.ErrNotFound when there is no such device.
	SignOutDevice(ctx context.Context, server Server, short Secret, id string) error
	// SetPassword returns the new sign-in in the place of record, or a Grant without Short when the
	// server changed the password and gave none. It fails with ErrRefused only when the short credential
	// is refused, with ErrOld when the old password is wrong and with ErrTaken for the name.
	SetPassword(ctx context.Context, record Record, short Secret, draft PasswordDraft) (Grant, error)
}

// Window opens the window of Google or GitHub.
type Window interface {
	// Open opens an empty one. It fails when the browser does not let it.
	Open() (Opened, error)
}

// Opened is an open window. What comes back with it is worth nothing to anybody else: a server gives a
// sign-in for the code only to whoever knows what Visit was called with a hash of.
type Opened interface {
	// Back is where the server has to send the window in the end.
	Back() string
	// Visit shows an address, and waits until the window is Back. It returns the code that came with it,
	// or nothing when the server has put the sign-in into a cookie.
	Visit(ctx context.Context, address string) (code string, err error)
	Close()
}

// ErrOld: the old password is wrong.
var ErrOld = errors.New("connection: the old password is wrong")

// Grant is what a server gives for a sign-in.
type Grant struct {
	Account      Account
	Subscription Subscription
	Credential   Credential
	// Secret renews the sign-in. It is empty for a Cookie.
	Secret Secret
	// Short goes with each request until Ends.
	Short Secret
	Ends  time.Time
	// Device is as in Record. A renewal does not change it.
	Device string
	// RecoveryCode is empty when there is no new one.
	RecoveryCode Secret
}

// Ports are what the area needs from outside.
type Ports struct {
	Keeper  Keeper
	Turn    Turn
	Backend Backend
	// Window is nil where there is none. Then nobody signs in with Google or GitHub.
	Window Window
	// Tell says "changed" to the other tabs, and never what. They call Heard.
	Tell func()
	// Changed hears of each new State. It must not call the area back.
	Changed func(State)
	Clock   func() time.Time
	NewID   func() string
}
