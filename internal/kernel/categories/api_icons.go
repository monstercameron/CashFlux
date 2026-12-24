// SPDX-License-Identifier: MIT

package categories

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Agreed is the promise behind one OfferIcons, good once and for an hour.
type Agreed string

// Through says how a service is reached, and Blocked why nothing can be sent now.
type (
	Through = aidesk.Through
	Blocked = aidesk.Blocked
)

// What an Offer says about the service. Package aidesk explains each.
const (
	OwnKey = aidesk.OwnKey
	Server = aidesk.Server

	BlockedOff     = aidesk.BlockedOff
	BlockedKey     = aidesk.BlockedKey
	BlockedRefused = aidesk.BlockedRefused
	BlockedOffline = aidesk.BlockedOffline
	BlockedLimit   = aidesk.BlockedLimit
	BlockedPrice   = aidesk.BlockedPrice
	BlockedCost    = aidesk.BlockedCost
)

// IconChoice sets the glyph of one category. Icon is a glyph name from the fixed list, or empty to
// go back to choosing automatically. Stamp prevents overwriting a change made meanwhile.
type IconChoice struct {
	ID    string
	Stamp kernel.Stamp
	Icon  string
}

// Offer describes what sending category names to an AI service for glyph proposals would mean.
type Offer struct {
	Agreed  Agreed
	Service string
	Through Through
	// Cost is an estimate, rounded up. Nil when there is none.
	Cost    *money.Money
	Blocked Blocked
	// Lines is how many category names would be sent (only those without a chosen glyph).
	Lines int
	// Names lists the category names that would be sent, in list order. No amounts or days are sent.
	Names []string
}

// IconProposal is one glyph proposed by Smart+ for a category whose icon no person chose.
type IconProposal struct {
	ID      string
	Stamp   kernel.Stamp
	Name    string
	OldIcon string
	NewIcon string
}

// Problem codes for glyph selection and Smart+ proposals.
const (
	ProblemIcon     = "categories.problem.icon"
	ProblemAgreed   = "categories.problem.agreed"
	ProblemOffline  = "categories.problem.offline"
	ProblemKey      = "categories.problem.key"
	ProblemCredit   = "categories.problem.credit"
	ProblemBusy     = "categories.problem.busy"
	ProblemSettings = "categories.problem.settings"
	ProblemLimit    = "categories.problem.limit"
	ProblemCost     = "categories.problem.cost"
	ProblemPrice    = "categories.problem.price"
	ProblemAnswer   = "categories.problem.answer"
	ProblemService  = "categories.problem.service"
)
