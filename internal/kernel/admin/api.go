// SPDX-License-Identifier: MIT

// Package admin shows how a CashFlux server is doing to the people who run it: who waits for
// access, who uses it, and a few figures. It changes nothing; that is what the server's own
// console is for.
//
// The server decides who may look. Every request carries the credential of the current sign-in,
// and the server checks it each time. The role in the household plays no part: a member who may
// only look at the budget can be an owner of the server.
//
// Answers of the server are kept in memory for 30 seconds, for one server and one sign-in,
// because pages ask again after every change in the household. They are never written into the
// household's data, a backup or a log. An answer that arrives after the server or the sign-in has
// changed is thrown away. What a server leaves out is nil or StatusUnknown here, never 0.
package admin

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what a page can ask about the server. Both queries may take as long as the network does.
//
// Not being let in is a value of the answer, its Access, and not an error: whoever loses access
// must also lose sight of what was loaded before. An error is a *kernel.InvalidError with one of the
// problems below and no field. What was loaded before may stay in view then.
type API interface {
	// Overview says whether the person may look at the server, and how the server is doing.
	Overview(ctx context.Context) (Overview, error)
	// Users returns the users of the server, the ones who joined last first. Of two who joined at
	// the same moment, the one with the smaller ID comes first.
	Users(ctx context.Context, view View) (Users, error)
	// Access returns at once what is known about whether the person may look, without asking the server:
	// what its last answer to this sign-in said, however long ago. It is empty when there was none yet.
	// ask is true when a call of Overview is worth it to find out: nothing is known, and the server was
	// not asked in the last 5 minutes. Forget does not change it.
	Access() (now Access, ask bool)
	// Forget drops the answers that are kept, so that the next query asks the server.
	Forget()
}

// Access says whether the server lets the person look. SignedOut and Refused also Forget. The zero
// value means that it is not known, and nothing may be shown then.
type Access string

// The answers to whether somebody may look.
const (
	// NoServer: the app is not connected to a server.
	NoServer Access = "noServer"
	// SignedOut: there is no sign-in for the server, or the server no longer accepts it (401).
	SignedOut Access = "signedOut"
	// Refused: the server knows the person, who is not one of its owners (403).
	Refused Access = "refused"
	// Unsupported: the server has no address for this (404 on the overview), because it is older or
	// part of another app.
	Unsupported Access = "unsupported"
	// Granted: the person is an owner of the server.
	Granted Access = "granted"
)

// Overview is how the server is doing. Everything but Access is empty unless Access is Granted.
type Overview struct {
	Access Access
	// ConsoleURL is the absolute address of the server's console, with http or https and never with
	// a credential in it.
	ConsoleURL string
	// Checked is when the server gave this answer, in the household's time zone. An answer that was
	// kept keeps its time. Today is the household's day now, for writing days as "yesterday".
	Checked time.Time
	Today   time.Time
	// Users counts all users of the server, suspended ones and those made by a device too.
	Users int
	// Waiting is nil when the server did not say who waits, or when only that request failed.
	Waiting *Waiting
	// Files is how many bytes the stored files of all users take, without the users' own records.
	Files *int64
	AI    *AIUse
	// Billing is nil when the server takes no payments.
	Billing *Billing
}

// Waiting are the devices that ask for access and have not been answered. A request whose end has
// passed when the server answers does not count.
type Waiting struct {
	Count int
	// Requests are the ones that end first, at most 10. Count can be larger.
	Requests []Request
}

// Request is a device that asks for access.
type Request struct {
	ID string
	// Name is what the device calls itself, empty when it gave none. Anybody can send any name: it
	// is text, cut at 80 characters, without control characters and line breaks.
	Name string
	// Asked and Ends are moments in the household's time zone. From Ends on the request is void.
	Asked time.Time
	Ends  time.Time
}

// AIUse is what all users together sent to AI models through the server since midnight UTC.
type AIUse struct {
	Requests int64
	// Tokens counts what was sent and what came back.
	Tokens int64
}

// Billing counts the server's subscriptions. Each is in at most one of Active, Trial, Late and
// Canceled.
type Billing struct {
	Active   int
	Trial    int
	Late     int
	Canceled int
	// Income is what the Active subscriptions bring in per month at the price of their plan, before
	// fees: a yearly one counts as a twelfth, and the sum is rounded once, half away from zero. It is
	// nil when the server sends no figure that can be trusted, which includes every server that
	// sends only estimatedMrrCents (#542), and when the prices are not all in one currency.
	Income *money.Money
	// Unpriced are the Active subscriptions that Income leaves out because their price is not known.
	// It is 0 when Income is nil.
	Unpriced int
}

// View says which users to return.
type View struct {
	// Search is matched by the server: usernames, emails, workspaces and devices that contain it, in
	// any case. Spaces around it do not count. Empty finds everybody.
	Search string
	// Count is how many users to return at most, 50 when it is 0 or less. The server gives 200 at a
	// time, so more take several requests; a user who comes twice is listed once.
	Count int
}

// Users are the first users of a View.
type Users struct {
	// Access is as in Overview. Rows is empty unless it is Granted.
	Access Access
	// Today is the household's day, for writing days as "yesterday".
	Today time.Time
	Rows  []User
	// More is true when a larger Count would return more.
	More bool
	// Incomplete is true when the server says that there are more users and does not send them, such as
	// one that repeats itself. Rows has the ones it did send.
	Incomplete bool
}

// User is somebody who has an account on the server.
type User struct {
	ID string
	// Name is the username, else the email, else empty.
	Name string
	// End is the last four characters of ID, to tell users without a name apart.
	End string
	// Device is true for a user that was made by approving a device.
	Device bool
	Role   Role
	Status Status
	// Synced is the day of the last sync, only set when Status is StatusSynced. Joined is the day the
	// account was made, zero when the server did not say. Both are days in the household's time zone.
	Synced time.Time
	Joined time.Time
	Plan   Plan
	// PlanName is what the server calls the plan when Plan is PlanOther.
	PlanName string
	// Devices counts the devices that are signed in. It is nil when the server did not say.
	Devices *int
}

// Role is what a user may do on the server.
type Role string

// The roles of a user. An unknown one is a RoleMember, the role without anything to say about it.
const (
	RoleOwner  Role = "owner"
	RoleMember Role = "member"
	RoleViewer Role = "viewer"
)

// Status is the one thing to know about a user: the first of these that applies.
type Status string

// The states of a user, the most important first.
const (
	// StatusSuspended: the server lets the user do nothing.
	StatusSuspended Status = "suspended"
	// StatusLate: a payment is overdue.
	StatusLate Status = "late"
	// StatusUnknown: the server does not send when users last synced.
	StatusUnknown Status = "unknown"
	// StatusNeverSynced: nothing was ever synced.
	StatusNeverSynced Status = "neverSynced"
	// StatusSynced: Synced says when.
	StatusSynced Status = "synced"
)

// Plan is how a user pays.
type Plan string

// The plans of a user. A late payment does not change the plan; it is the Status.
const (
	PlanNone     Plan = "none"
	PlanMonthly  Plan = "monthly"
	PlanYearly   Plan = "yearly"
	PlanTrial    Plan = "trial"
	PlanCanceled Plan = "canceled"
	PlanOther    Plan = "other"
)

// The problems both queries report.
const (
	// ProblemUnreachable: no answer, for example because the device is offline.
	ProblemUnreachable = "admin.problem.unreachable"
	// ProblemFailed: an answer with an error other than the ones Access stands for. Its only
	// argument is the HTTP status as an int, such as 500.
	ProblemFailed = "admin.problem.failed"
	// ProblemUnreadable: an answer that does not have the expected form.
	ProblemUnreadable = "admin.problem.unreadable"
)
