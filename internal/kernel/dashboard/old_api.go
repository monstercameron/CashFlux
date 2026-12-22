// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/attention"
	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/dashboardview"
	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recap"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// OldAPI serves the dashboard that the new page replaces, with an arrangement of its own. It and
// everything else that is named Old goes away with that screen.
type OldAPI interface {
	API
	// OldPage returns the headline figures and the figures of every tile that is shown.
	OldPage(ctx context.Context, view OldView) (OldPage, error)
	// OldWhatChanged is WhatChanged as the old screen words it.
	OldWhatChanged(ctx context.Context, view ChangesView) (OldChanges, error)
	// SetOrder picks how tiles are ordered. Changing to the person's own order keeps what is on
	// screen.
	SetOrder(ctx context.Context, order dashlayout.Mode) (kernel.Receipt, error)
	// Reset restores the standard tiles.
	Reset(ctx context.Context) (kernel.Receipt, error)
	// SetImportance ranks a tile for the order by importance.
	SetImportance(ctx context.Context, tileID string, importance Importance) (kernel.Receipt, error)
	// RemindToConfirm adds one to-do about balances that need confirming. While that to-do is
	// open, asking again returns it instead of adding another.
	RemindToConfirm(ctx context.Context, reminder Reminder) (Reminded, error)
}

type oldService struct{ service }

var _ OldAPI = oldService{}

// NewOld returns the area as the old dashboard uses it.
func NewOld(k *kernel.Kernel) OldAPI { return oldService{service{k}} }

// OldView is what the person is looking at.
type OldView struct {
	// Start is the first day of the period and End the day after its last.
	Start, End time.Time
	// Scope limits the accounts. The zero value is the whole household.
	Scope scope.ReportScope
	// Tiles overrides the saved arrangement: the tiles to calculate, with their settings.
	Tiles map[string]widgetcfg.Config
}

// OldPage is what the old dashboard shows.
type OldPage struct {
	Today time.Time
	// Empty is true while there are neither accounts nor transactions.
	Empty bool
	// CanEdit is false for a member who may only look.
	CanEdit  bool
	Accounts int
	Worth    OldWorth
	Period   Flow
	Setup    Setup
	Tiles    OldTiles
}

// OldWorth is the household's position at the end of today.
type OldWorth struct {
	Assets, Debts, Net kernel.Total
	// NoRate names the accounts left out because their currency has no exchange rate.
	NoRate []string
	// ByChoice names the accounts the household keeps out of net worth.
	ByChoice []string
	// Converted is true when a balance in another currency is part of the total.
	Converted bool
	// Household is the whole household's net worth, set only when the view is limited.
	Household *OldWorth
	// Month is the movement since the month began, and History the last six months.
	Month   OldMovement
	History []Point
}

// OldMovement is how far net worth moved between the start of From and the end of To.
type OldMovement struct {
	From, To           time.Time
	Start, End, Change money.Money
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

// The tiles only the old dashboard has.
const (
	TileGoalStates  = "goal-states"
	TileHighlight   = "highlight"
	TileRecap       = "monthly-recap"
	TileTrend       = "trend"
	TileUnconfirmed = "freshness"
)

// OldTiles holds the figures of the tiles that are shown; the others are nil.
type OldTiles struct {
	Accounts    *Accounts
	Attention   []attention.Item
	Bills       *Bills
	Breakdown   *Breakdown
	Budgets     *Budgets
	CashFlow    []Flow
	Forecast    *Forecast
	Goals       *OldGoals
	Highlight   *insights.Anomaly
	Recap       *OldRecap
	Recent      []domain.Transaction
	Tasks       *OldTasks
	Trend       *OldTrend
	Unconfirmed *OldUnconfirmed
}

// OldGoals is how the household's goals are doing.
type OldGoals struct {
	dashboardview.GoalFacts
	// Featured is the goal the tile shows, nil without goals.
	Featured *dashboardview.EvaluatedGoal
}

// OldRecap sums up one month.
type OldRecap struct {
	recap.MonthRecap
	// Day is the last day that is counted.
	Day time.Time
	// TopCategory and Mover are category names, empty for spending without a category.
	TopCategory, Mover string
	// Missing lists the currencies left out for lack of an exchange rate.
	Missing []string
}

// OldTasks are the to-dos on the dashboard.
type OldTasks struct {
	Rows []OldTaskRow
	// Open and Done count all to-dos, More the open ones that do not fit.
	Open, Done, More int
}

// OldTaskRow is one to-do.
type OldTaskRow struct {
	Task domain.Task
	// Overdue is true for an open to-do whose day has passed.
	Overdue bool
}

// OldTrend is net worth over time.
type OldTrend struct {
	Points []Point
	// Low and High include the current figure. Change runs from the first point to the current one.
	Low, High, Change money.Money
	// Missing lists the currencies left out for lack of an exchange rate.
	Missing []string
}

// OldUnconfirmed are the account balances nobody has confirmed for too long.
type OldUnconfirmed struct {
	freshness.Coverage
	Rows []UnconfirmedRow
}

// OldChanges is what moved since the previous visit, up to and including today.
type OldChanges struct {
	// Since is the moment of the previous visit. It is zero before there is one.
	Since time.Time
	// Items are the most important changes, net worth first.
	Items []OldChange
	// Missing lists the currencies left out for lack of an exchange rate.
	Missing []string
}

// OldChange is one thing that moved. Amounts are in the household's currency.
type OldChange struct {
	attribution.Item
	Amount money.Money
	// Category is empty for spending without a category.
	Category string
	Evidence []Evidence
}
