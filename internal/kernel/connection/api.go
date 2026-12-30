// SPDX-License-Identifier: MIT

// Package connection keeps the sign-in of this device to a CashFlux server.
//
// Nobody outside this package gets what the device signs in with. Pages use API, and areas that ask
// the server something use Door: they give a path and a body, and the address and the credential both
// come from the one saved sign-in, so that they cannot be mixed up.
//
// The sign-in belongs to the device and not to the household. It is in no export, backup, copy, sync,
// history or log. All tabs share one saved record, and take turns to change it; each tab reads it again
// when it is its turn. formal/connection/SignIn.tla is the model of this package.
package connection

import (
	"context"
	"time"
)

// API is what pages use.
type API interface {
	// Now says where the sign-in stands. It never waits for the network.
	Now() State
	// Check asks the server whether the sign-in still counts. After 15 seconds without an answer it is refused with
	// ProblemUnreachable.
	Check(ctx context.Context) (State, error)
	// Find looks for a server. It sends nothing secret and remembers nothing. It is refused at
	// "address" with ProblemAddress, ProblemPlain, ProblemUnreachable or ProblemNotServer.
	Find(ctx context.Context, address string, plain bool) (Server, error)
	// SignIn is refused with ProblemSignedIn while somebody is signed in; one that Expired gives way.
	// server is what Find returned. ProblemOtherServer refuses it when another one answers at the
	// address now, ProblemName one without a name or with more than 128 bytes, ProblemRefused at
	// "password" or "code" one that the server does not know, and ProblemBusy and ProblemSuspended are
	// what the server says.
	//
	// WithGoogle and WithGitHub open a window, in which the person signs in there. SignIn has to be
	// called at once when the person presses the button, or the browser lets no window open and it is
	// refused with ProblemWindow. Nobody hears it when the person closes the window, so the page offers a
	// way to end ctx. After five minutes ProblemLate refuses it.
	//
	// Every other way has an answer after 15 seconds. ProblemUnreachable at "address" means that the server
	// never heard who it is. ProblemSilent means that nobody knows: the server heard it and has not answered.
	// An answer that still comes counts, and Ports.Changed hears of it. Trying again is harmless: it ends the
	// try before, and opens an account that this one has made.
	SignIn(ctx context.Context, server Server, way Way) (State, error)
	// SignOut deletes the sign-in here and then tells the server. It forgets Recovery.
	SignOut(ctx context.Context) (Exit, error)
	Devices(ctx context.Context) ([]Device, error)
	// SignOutDevice makes another device sign in again.
	SignOutDevice(ctx context.Context, id string) error
	// SetPassword gives the account a password, or another one. The server then ends every sign-in of the
	// account, and this device goes on with a new one. Recovery has a new code, and the one before it counts
	// no more. The State is Expired when the server gave no new sign-in.
	//
	// It is refused with ProblemRefused at "old", ProblemPassword at "new" for fewer than 12 characters,
	// ProblemName or ProblemTaken at "name", ProblemBusy or ProblemSuspended, and ProblemWay for a Typed sign-in, which has no password.
	// After 15 seconds ProblemSilent refuses it, or ProblemUnreachable when the server never heard the passwords.
	// Trying again with the same ones is harmless, also when they counted already.
	// After any other error nobody knows whether the password was changed.
	SetPassword(ctx context.Context, draft PasswordDraft) (State, error)
	// Recovery is the recovery code of a new account or a new password until the person has saved it, and zero
	// otherwise. It is here however it came: with the answer, too late for it, or beside an error. Only the memory
	// of this tab has it, and the server gives it to nobody again.
	Recovery() Recovery
	// RecoverySaved forgets the code, because the person has saved it.
	RecoverySaved(Recovery)
}

// The problems, as codes of a kernel.InvalidError.
const (
	ProblemAddress = "connection.problem.address"
	// ProblemPlain: the address starts with http and is not this computer. What is sent there can be
	// read on the way, so the person has to agree first.
	ProblemPlain       = "connection.problem.plain"
	ProblemUnreachable = "connection.problem.unreachable"
	ProblemNotServer   = "connection.problem.notServer"
	ProblemOtherServer = "connection.problem.otherServer"
	ProblemSignedIn    = "connection.problem.signedIn"
	ProblemRefused     = "connection.problem.refused"
	ProblemTaken       = "connection.problem.taken"
	ProblemPassword    = "connection.problem.password"
	// ProblemPasswordLong: a new password has more than 72 bytes.
	ProblemPasswordLong = "connection.problem.passwordLong"
	ProblemName         = "connection.problem.name"
	// ProblemWay: the server does not offer this way to sign in.
	ProblemWay = "connection.problem.way"
	// ProblemBusy: there were too many tries, and the server takes the next one in a minute.
	ProblemBusy = "connection.problem.busy"
	// ProblemSuspended: whoever runs the server has closed the account for now.
	ProblemSuspended = "connection.problem.suspended"
	// ProblemNotSaved: this device could not save the sign-in, so it was ended again.
	ProblemNotSaved = "connection.problem.notSaved"
	// ProblemWindow: the browser let no window open.
	ProblemWindow = "connection.problem.window"
	// ProblemSilent: the server was asked and has not answered yet. It may have done it.
	ProblemSilent = "connection.problem.silent"
	// ProblemLate: nobody finished in the window in time.
	ProblemLate = "connection.problem.late"
)

// Kind is where the sign-in stands.
type Kind string

// The kinds. The zero value is "not known", which is so until Start has read the record.
const (
	NoServer  Kind = "noServer"
	SignedOut Kind = "signedOut"
	SignedIn  Kind = "signedIn"
	// Expired: the server refused the sign-in. State still names the account.
	Expired Kind = "expired"
	// Unreachable: signed in, and the last try got no answer.
	Unreachable Kind = "unreachable"
)

// State is where the sign-in stands.
type State struct {
	Kind         Kind
	Server       Server
	Account      Account
	Subscription Subscription
	// Typed is set for the code of an own server, which a person can change after it Expired.
	Typed bool
	// Checked is when the server last confirmed the sign-in, or zero.
	Checked time.Time
	// Recovery is set while there is a recovery code that the person has not saved.
	Recovery bool
}

// Server is a CashFlux server.
type Server struct {
	// ID stays the same when the address changes.
	ID      string
	Address string
	// Own is set for a server that somebody runs for themselves.
	Own bool
	// Plain is set when the person agreed to an address that is not encrypted.
	Plain bool
	// Ways are the ways to sign in that it offers.
	Ways []WayKind
}

// Account is who is signed in.
type Account struct{ ID, Name string }

// Subscription is what the server says about it, and nothing before it said something.
type Subscription struct {
	Status, Plan string
	Until        time.Time
	Active       bool
}

// WayKind is a way to sign in.
type WayKind string

// The ways.
const (
	WithPassword   WayKind = "password"
	WithNewAccount WayKind = "newAccount"
	WithRecovery   WayKind = "recovery" // Code is the recovery code and Password the new password
	WithGoogle     WayKind = "google"
	WithGitHub     WayKind = "github"
	WithDeviceCode WayKind = "deviceCode" // Code is from another device
	WithAccessCode WayKind = "accessCode" // Code is the code of an own server
)

// Way is how somebody signs in.
type Way struct {
	Kind                 WayKind
	Name, Password, Code string

	window Opened
}

// Window is the open window of WithGoogle and WithGitHub, for the Backend, and nil otherwise.
func (w Way) Window() Opened { return w.window }

// String leaves out what is secret.
func (w Way) String() string { return "way " + string(w.Kind) }

// GoString is the same for %#v.
func (w Way) GoString() string { return w.String() }

// PasswordDraft is a new password for the account.
type PasswordDraft struct {
	// Name is what somebody signs in with from now on. Empty keeps the name of State.Account. One that
	// came with a code from another device or from Google or GitHub has none there, and needs it.
	Name string
	// Old is empty for the first password.
	Old, New string
}

// String leaves out what is secret.
func (PasswordDraft) String() string { return "a new password" }

// GoString is the same for %#v.
func (d PasswordDraft) GoString() string { return d.String() }

// Exit says what became of signing out.
type Exit struct {
	// Deleted is false when this device could not delete the sign-in.
	Deleted bool
	// Told is false when the server could not be told. The sign-in can stay valid there for up to 30
	// days, and can be ended from another device.
	Told bool
}

// Device is a device that is signed in to the account.
type Device struct {
	ID, Name string
	This     bool
	Last     time.Time
}
