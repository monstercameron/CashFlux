// SPDX-License-Identifier: MIT

// Package events groups a trip's or project's transactions and says what it cost.
//
// It is also the reference for every other area package: api.go holds the interface and the
// types that cross it, service.go the commands, view.go the queries.
package events

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with events.
type API interface {
	// Page returns the events, latest first.
	Page(ctx context.Context) (Page, error)
	// Add creates an event and takes the payments that most likely belong to it: all on the days of a
	// short one, and on those of a longer or open-ended one what has its name. The others are proposed.
	Add(ctx context.Context, draft Draft) (Tagged, error)
	// Edit replaces an event's details. When its days change, payments on the days it did not have before
	// are proposed. The event keeps what it has, and what was left out stays out.
	Edit(ctx context.Context, edit Edit) (Tagged, error)
	// Choosing returns the payments an event could have, latest first, for the person to choose from.
	Choosing(ctx context.Context, eventID string) (Choosing, error)
	// Choose takes payments and leaves others out, all in one step of undo. What is left out is not
	// proposed again. It refuses everything with kernel.ErrConflict when one of the payments was changed
	// or put into another event, and with kernel.ErrNotFound when one was deleted, after Choosing
	// returned it: load Choosing again then. A payment that is in both lists, or that Choosing does not
	// return, is kernel.ErrInvalid.
	Choose(ctx context.Context, choice Choice) (Tagged, error)
	// Course returns what an event cost day by day.
	Course(ctx context.Context, eventID string) (Course, error)
	// Cost adds up payments while the person is choosing them, as Row.Net does.
	Cost(ctx context.Context, transactionIDs []string) (kernel.Total, error)
	// Remove deletes an event and untags its transactions, which stay in the ledger.
	Remove(ctx context.Context, id string) (kernel.Receipt, error)
	// SetTagged adds one transaction to an event or leaves it out.
	SetTagged(ctx context.Context, eventID, transactionID string, tagged bool) (kernel.Receipt, error)
}

// Draft is a new event as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID   string
	Name string
	// FirstDay and LastDay are both part of the event. A zero LastDay leaves it open-ended.
	FirstDay time.Time
	LastDay  time.Time
	Note     string
	// Planned is what the event was to cost at most, in any currency with an exchange rate. Nil means
	// that nobody planned anything, zero that it was to cost nothing.
	Planned *money.Money
}

// Edit is a changed event. Stamp is the one the form was opened with.
type Edit struct {
	Draft
	Stamp kernel.Stamp
}

// Tagged is the outcome of saving an event.
type Tagged struct {
	kernel.Receipt
	// Transactions is how many were newly tagged.
	Transactions int
	// Proposed is how many payments on its days wait for the person to choose.
	Proposed int
}

// Choice is the person's answer about payments that Choosing returned.
type Choice struct {
	EventID     string
	Take, Leave []Ref
}

// Ref is a payment as Choosing returned it.
type Ref struct {
	ID string
	// Stamp changes with the transaction, and with the other events it is part of.
	Stamp kernel.Stamp
}

// Choosing is an event with the payments it could have. Money back for a purchase is one of them and
// lowers the cost. Income, corrections of a balance and transfers between the household's own accounts
// are not, and a transfer never counts.
type Choosing struct {
	Event Row
	// Short says that all payments on its days are suggested.
	Short bool
	// Payments are those on its days, and those taken from other days.
	Payments []Payment
	// CanEdit is false for a member who may only look.
	CanEdit bool
}

// Payment is one payment an event has or could have.
type Payment struct {
	Ref
	Day                      time.Time
	Payee, Category, Account string
	// Amount is in the currency of the account, negative for money out.
	Amount money.Money
	// LeftOut says that the payment is excluded from reports (and not dated later), so it does not
	// count in Cost or Row.Net. Later says that it is dated after today, so it does not count yet.
	LeftOut, Later bool
	// Events are the names of the other events it is part of. It counts in each.
	Events []string
	Place  Place
	// Why is the reason a payment is proposed, and Suggested whether it is ticked to begin with. Both
	// are empty for one that is not proposed.
	Why       Why
	Suggested bool
}

// Place says where a payment stands with an event.
type Place string

// The places of a payment.
const (
	// Proposed waits for the person to choose.
	Proposed Place = "proposed"
	Taken    Place = "taken"
	Left     Place = "left"
)

// Why says why a payment is proposed.
type Why string

// The reasons.
const (
	// WhyName is a word of the event's name in the payee, the description or a tag.
	WhyName Why = "name"
	// WhyCategory is a word of the event's name in the name of the category.
	WhyCategory Why = "category"
	// WhyDays is nothing but the day.
	WhyDays Why = "days"
)

// Course is what an event cost over time. The last Total is the cost that Row and Focus show, with the
// opposite sign of Row.Net.
type Course struct {
	// FirstDay and LastDay are the days to draw: those of the event, and those of payments that were
	// taken from other days. An event without a last day goes until today.
	FirstDay, LastDay time.Time
	// Days is every day from FirstDay to LastDay. In a course of more than ten years, which is most
	// likely a mistyped year, it is the days with a payment only.
	Days []CourseDay
	// Planned is what the event was to cost, in the base currency like every Total. It is nil without a
	// plan, and when the currency of the plan has no exchange rate.
	Planned *money.Money
}

// CourseDay is one day of an event.
type CourseDay struct {
	Day time.Time
	// Payments is how many counted transactions fall on the day.
	Payments int
	// Cost is what the day cost, and Total what the event cost up to its end, both in the base currency
	// and negative when more came back than went out. Each names the currencies it has to leave out.
	Cost, Total kernel.Total
}

// Page is what the events page shows.
type Page struct {
	// Today is the household's day, for writing dates as "Friday".
	Today  time.Time
	Events []Row
	// Focus is the event worth naming first: the one going on, else the next one, else the last.
	// It is nil when there are no events.
	Focus *Focus
	// Currency is the base currency of the household.
	Currency string
	// CanEdit is false for a member who may only look.
	CanEdit bool
}

// Row is one event with its figures.
type Row struct {
	Draft
	Stamp        kernel.Stamp
	Status       Status
	Transactions int
	// LeftOut is how many tagged non-transfer transactions are left out of reports (and not dated
	// later), so they do not count in Net, Left, or Used.
	LeftOut int
	// Later is how many tagged non-transfer transactions are dated after today, so they do not
	// count yet in Net, Left, or Used.
	Later int
	// Net is income minus spending in the base currency, as Transactions counts it: linked refunds
	// lower their purchase (even when the refund is not tagged), entries left out of reports and
	// balance corrections do not count, and entries dated after today do not count yet. Negative
	// for a typical trip.
	Net kernel.Total
	// Left is what the cost leaves of Planned, in the base currency, and negative when the event cost
	// more. It is nil without a plan, and when the currency of the plan has no exchange rate.
	Left *kernel.Total
	// Used is how much of the plan is spent, in whole percent as budgets count it: cut off, and above
	// 100 when the event cost more. It is 0 when Left is nil. Any cost uses up a plan of nothing.
	Used int
	// Proposed is how many payments on its days wait for the person to choose.
	Proposed int
}

// Status says where an event stands today.
type Status string

// The states of an event.
const (
	Upcoming Status = "upcoming"
	Current  Status = "current"
	Past     Status = "past"
)

// Focus is one event and the amount to say about it.
type Focus struct {
	ID, Name string
	Status   Status
	FirstDay time.Time
	// Amount is never negative. It is what the event cost, or what it brought in when Gained.
	Amount kernel.Total
	Gained bool
	// LeftOut and Later are those of its Row.
	LeftOut, Later int
	// Planned and Left are those of its Row.
	Planned *money.Money
	Left    *kernel.Total
}

// The problems Add and Edit report.
const (
	ProblemName     = "events.problem.name"
	ProblemFirstDay = "events.problem.firstDay"
	ProblemLastDay  = "events.problem.lastDay"
	// ProblemPlanned means a planned amount below zero, ProblemPlannedCurrency one in a currency without
	// an exchange rate, and ProblemTooLarge one above the largest amount CashFlux can hold.
	ProblemPlanned         = "events.problem.planned"
	ProblemPlannedCurrency = "events.problem.plannedCurrency"
	ProblemTooLarge        = "events.problem.tooLarge"
)
