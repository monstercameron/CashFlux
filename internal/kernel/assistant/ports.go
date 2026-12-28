// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Outside is what the assistant uses that is not part of this area. What is missing is not offered.
type Outside struct {
	// Talker reaches the AI service.
	Talker aidesk.Talker
	// Afford says whether a price can be paid now, or by the end of the month of a day after this one,
	// as Planning does. A zero day means now.
	Afford func(ctx context.Context, price money.Money, month time.Time) (Afforded, error)
	// Health says how healthy the finances are, as the page Health does.
	Health func(ctx context.Context) (Health, error)
	// Make makes one approved change with the command of the area that owns the record. Every command
	// it runs starts with the context it gets.
	Make func(ctx context.Context, change Planned) error
	// Tell gives the member a notification about new findings. count is how many there are and first the
	// worst of them. The same id is told once.
	Tell func(ctx context.Context, id string, count int, first Fact) error
	// Keep returns when everything is on the device, and an error when it is not or when the app may not
	// go on by itself, because it was locked for example. A helper asks nobody before that: what it noted
	// could be given up for what another window saves, and then it would ask again. Nil means that a commit
	// is kept at once.
	Keep func(ctx context.Context) error
}

// Afforded is what Planning says about a price.
type Afforded struct {
	State AffordState
	// Left is what there is to spend after it, and Short what is missing. Until is the last day of
	// the month they are for.
	Left, Short money.Money
	Until       time.Time
	// By is the first month in which it fits, for AffordLater, and Ready the first day on which
	// something can be said about later months, for AffordUnclear.
	By, Ready time.Time
	// Sooner is nil unless it fits before the month asked for and not in that one.
	Sooner  *Sooner
	Missing []string
}

// Sooner is the month in which a price fits, zero for now, and what there is to spend after it then.
type Sooner struct {
	Month time.Time
	Left  money.Money
}

// AffordState is the outcome of Outside.Afford.
type AffordState string

// The outcomes.
const (
	AffordFits    AffordState = "fits"
	AffordLater   AffordState = "later"
	AffordNot     AffordState = "not"
	AffordUnclear AffordState = "unclear"   // there is no usual month yet
	AffordNoCash  AffordState = "noAccount" // there is no account to pay from
	AffordTooFar  AffordState = "tooFar"    // Planning does not look that far ahead
)

// Health is the financial health score.
type Health struct {
	// Points are from 0 to 100, and Band the name Health has for them. It is empty while there is too
	// little to judge.
	Points int
	Band   string
	// Ready is the first day with a score. It is zero when waiting alone does not bring one.
	Ready   time.Time
	Missing []string
}

// Planned is one change of a proposal, with the records it is about.
type Planned struct {
	// Kind is one of the Change constants, and ID the id of the record it creates.
	Kind FactKind
	ID   string
	Name string
	// Amount is above zero, but for ChangeBalance, where it is the balance.
	Amount         money.Money
	Day            time.Time
	TransactionIDs []string
	// AccountID is the account it is about or that money leaves, and ToAccountID the other one.
	AccountID, ToAccountID string
	CategoryID, GoalID     string
}

type service struct {
	k       *kernel.Kernel
	outside Outside
	running *running
}

// New returns the assistant area on k without anything outside of it: it answers on the device only.
func New(k *kernel.Kernel) API { return NewWith(k, Outside{}) }

// NewWith returns the assistant area on k with what it uses outside of it.
func NewWith(k *kernel.Kernel, outside Outside) API {
	return service{k: k, outside: outside, running: &running{}}
}
