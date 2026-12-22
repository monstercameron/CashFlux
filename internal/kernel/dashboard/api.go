// SPDX-License-Identifier: MIT

// Package dashboard holds the business logic of the dashboard: its layout and figures.
//
// api.go holds the interface and the page's types, tiles.go the types of single tiles, service.go
// and arrange.go the commands; the other files build the views.
package dashboard

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetvis"
)

// API is everything a page can do with the dashboard.
type API interface {
	// Page returns the headline figures and the figures of every tile that is shown.
	Page(ctx context.Context, view View) (Page, error)
	// WhatChanged explains what moved since the previous visit.
	WhatChanged(ctx context.Context, view ChangesView) (Changes, error)
	// Arrangement returns which tiles are shown, in which order and with which settings.
	Arrangement(ctx context.Context) (Arrangement, error)

	// Move puts a tile in a place of the arrangement, counted from zero with hidden tiles included,
	// and keeps the order as the person's own.
	Move(ctx context.Context, tileID string, place int) (kernel.Receipt, error)
	// SetOrder picks how tiles are ordered. Changing to the person's own order keeps what is on
	// screen.
	SetOrder(ctx context.Context, order dashlayout.Mode) (kernel.Receipt, error)
	// Focus replaces the tiles with a ready-made set.
	Focus(ctx context.Context, focus string) (kernel.Receipt, error)
	// Reset restores the standard tiles.
	Reset(ctx context.Context) (kernel.Receipt, error)
	// Resize changes how many columns and rows a tile takes. The order stays as it is.
	Resize(ctx context.Context, tileID string, width, height int) (kernel.Receipt, error)
	// SetHidden hides tiles or shows them again.
	SetHidden(ctx context.Context, tileIDs []string, hidden bool) (kernel.Receipt, error)
	// SetImportance ranks a tile for the order by importance.
	SetImportance(ctx context.Context, tileID string, importance Importance) (kernel.Receipt, error)
	// Configure replaces a tile's settings. Empty settings restore the standard ones.
	Configure(ctx context.Context, tileID string, settings widgetcfg.Config) (kernel.Receipt, error)
	// AddTile puts a composed tile, or a pinned saved view, at the end of the dashboard. A tile that
	// is there already changes in its place.
	AddTile(ctx context.Context, tile NewTile) (kernel.Receipt, error)
	// RemoveTile takes a tile off the dashboard. A composed tile is deleted.
	RemoveTile(ctx context.Context, tileID string) (kernel.Receipt, error)

	// RemindToConfirm adds one to-do about balances that need confirming. While that to-do is
	// open, asking again returns it instead of adding another.
	RemindToConfirm(ctx context.Context, reminder Reminder) (Reminded, error)
	// DismissUnconfirmed hides the balances that need confirming now, until they are confirmed and
	// become old again.
	DismissUnconfirmed(ctx context.Context) (kernel.Receipt, error)
	// DismissSetup hides the getting-started steps for good.
	DismissSetup(ctx context.Context) (kernel.Receipt, error)
	// Visit records that the dashboard was opened. After a long enough absence, what changed is
	// counted from the visit before.
	Visit(ctx context.Context) (kernel.Receipt, error)
	// CaughtUp clears what changed.
	CaughtUp(ctx context.Context) (kernel.Receipt, error)
}

// View is what the person is looking at.
type View struct {
	// Start is the first day of the period and End the day after its last.
	Start, End time.Time
	// Scope limits the accounts. The zero value is the whole household.
	Scope scope.ReportScope
	// WeekStart, PayCycleStart and PoolRollover are the person's budget preferences.
	WeekStart     time.Weekday
	PayCycleStart time.Time
	PoolRollover  bool
	// Tiles overrides the saved arrangement: the tiles to calculate, with their settings.
	Tiles map[string]widgetcfg.Config
}

// Page is what the dashboard shows.
type Page struct {
	Today time.Time
	// Empty is true while there are neither accounts nor transactions.
	Empty bool
	// CanEdit is false for a member who may only look.
	CanEdit  bool
	Accounts int
	Worth    Worth
	Period   Flow
	Setup    Setup
	Tiles    Tiles
}

// Worth is the household's position at the end of today.
type Worth struct {
	Assets, Debts, Net kernel.Total
	// NoRate names the accounts left out because their currency has no exchange rate.
	NoRate []string
	// ByChoice names the accounts the household keeps out of net worth.
	ByChoice []string
	// Converted is true when a balance in another currency is part of the total.
	Converted bool
	// Household is the whole household's net worth, set only when the view is limited.
	Household *Worth
	// Month is the movement since the month began, and History the last six months.
	Month   Movement
	History []Point
}

// Movement is how far net worth moved between the start of From and the end of To.
type Movement struct {
	From, To           time.Time
	Start, End, Change money.Money
}

// Point is net worth at the start of a day. Now marks the current figure.
type Point struct {
	Day    time.Time
	Amount money.Money
	Now    bool
}

// Flow is the money that came in and went out over a period, after refunds.
type Flow struct {
	// Start is the first day and End the day after the last.
	Start, End                 time.Time
	Income, Spending, Net      kernel.Total
	IncomeCount, SpendingCount int
	// SavedPercent is the share of income that was kept. It is meaningless unless SavedKnown.
	SavedPercent int64
	SavedKnown   bool
}

// Setup is the progress through the getting-started steps.
type Setup struct {
	Account, Transaction, Budget, Goal bool
	Dismissed                          bool
}

// Done reports whether every step has been taken.
func (s Setup) Done() bool { return s.Account && s.Transaction && s.Budget && s.Goal }

// Arrangement is how the dashboard is laid out.
type Arrangement struct {
	// Tiles are in the order they are shown, hidden ones included.
	Tiles []dashlayout.Item
	Order dashlayout.Mode
	// Focus is the ready-made set in use; FocusEverything is the standard one.
	Focus    string
	Hidden   widgetvis.Set
	Settings map[string]widgetcfg.Config
	// Specs are saved contents by tile: all of a composed tile, and what people changed about the
	// title, content or style of a standard one.
	Specs map[string]domain.WidgetSpec
}

// Place returns where a tile is in the arrangement, -1 when it is not there.
func (a Arrangement) Place(tileID string) int {
	return slices.IndexFunc(a.Tiles, func(tile dashlayout.Item) bool { return tile.ID == tileID })
}

// Importance ranks a tile. Standard tiles come with ranks in between.
type Importance int

// The ranks a person can choose.
const (
	Low     Importance = 10
	Normal  Importance = 50
	High    Importance = 80
	Highest Importance = 100
)

// Importance returns the rank a tile has, rounded down to one a person can choose.
func (a Arrangement) Importance(tileID string) Importance {
	place := a.Place(tileID)
	if place < 0 {
		return Normal
	}
	for _, rank := range []Importance{Highest, High, Normal} {
		if a.Tiles[place].Importance >= int(rank) {
			return rank
		}
	}
	return Low
}

// FocusEverything is the standard set of tiles.
const FocusEverything = "default"

// NewTile is a composed tile to put on the dashboard. Spec is nil for a designed card, whose
// content is kept with the cards.
type NewTile struct {
	ID            string
	Spec          *domain.WidgetSpec
	Width, Height int
}

// Reminder is a to-do to add. ID comes from kernel.NewID, Title is in the person's language.
type Reminder struct {
	ID    string
	Title string
}

// Reminded says which to-do reminds the household.
type Reminded struct {
	kernel.Receipt
	TaskID string
}

// The problems commands report.
const (
	ProblemTile     = "dashboard.problem.tile"
	ProblemOrder    = "dashboard.problem.order"
	ProblemFocus    = "dashboard.problem.focus"
	ProblemReminder = "dashboard.problem.reminder"
	ProblemPeriod   = "dashboard.problem.period"
)
