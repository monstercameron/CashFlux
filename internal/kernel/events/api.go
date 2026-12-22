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
)

// API is everything a page can do with events.
type API interface {
	// Page returns the events, latest first.
	Page(ctx context.Context) (Page, error)
	// Add creates an event and tags the transactions dated within it.
	Add(ctx context.Context, draft Draft) (Tagged, error)
	// Edit replaces an event's details. When its days change, transactions on days it did not
	// cover before are tagged; nothing is untagged.
	Edit(ctx context.Context, edit Edit) (Tagged, error)
	// Remove deletes an event and untags its transactions, which stay in the ledger.
	Remove(ctx context.Context, id string) (kernel.Receipt, error)
	// SetTagged adds one transaction to an event or takes it out.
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
}

// Page is what the events page shows.
type Page struct {
	Events []Row
	// CanEdit is false for a member who may only look.
	CanEdit bool
}

// Row is one event with its figures.
type Row struct {
	Draft
	Stamp        kernel.Stamp
	Transactions int
	// Net is income minus spending in the base currency; negative for a typical trip.
	Net kernel.Total
}

// The problems Add and Edit report.
const (
	ProblemName     = "events.problem.name"
	ProblemFirstDay = "events.problem.firstDay"
	ProblemLastDay  = "events.problem.lastDay"
)
