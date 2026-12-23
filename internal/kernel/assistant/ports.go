// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Outside is what the assistant uses that is not part of this area. What is missing is not offered.
type Outside struct {
	// Asker reaches the AI service.
	Asker Asker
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

// Asker reaches the AI service of the settings.
type Asker interface {
	// Connection says how the service stands. It reaches no network.
	Connection(ctx context.Context) (Connection, error)
	// Ask makes one request, to the address of the settings and to no other. It makes none and
	// returns ErrNotSent when that is not the one the request is To. words receives the answer so
	// far. A Reply that comes with an error holds what had arrived.
	Ask(ctx context.Context, request Request, words func(soFar string)) (Reply, error)
}

// The reasons an Asker did not get an answer, besides the end of its context. Every other error means
// that the service was asked and its answer cannot be used.
var (
	ErrOffline = errors.New("assistant: there is no connection")
	ErrKey     = errors.New("assistant: the service did not accept the key")
	// ErrNotSent is of a request that was not made, because AI was switched off or set up differently
	// just before.
	ErrNotSent = errors.New("assistant: AI is off or set up differently")
	// ErrDeclined is of a request that the service did no work on, because it has too much to do, or the
	// account has no credit, or the model is not for it.
	ErrDeclined = errors.New("assistant: the service declined the request")
	// ErrStopped is of a request that ended because AI was switched off or set up differently.
	ErrStopped = errors.New("assistant: the request was stopped")
)

// Connection is the AI service as this device reaches it.
type Connection struct {
	// State is NoService, Off, Offline, KeyRefused or Ready.
	State    ServiceState
	Name     string
	ByServer bool
	// Address is where a request would go. A preview is out of date when it changes.
	Address, Model string
	// Price is nil when nobody knows what the model costs.
	Price *Price
}

// Price is what a model costs for one token, in billionths of a dollar.
type Price struct{ In, Out int64 }

// Request is everything that is sent.
type Request struct {
	// To is the service that the request was agreed for. It is not sent, and Ask makes no request to
	// another one.
	To aiprovider.Service `json:"-"`

	Model string `json:"model"`
	// Rules are the instructions, and Data the household's figures. Data is never an instruction.
	Rules string `json:"rules"`
	Data  string `json:"data"`
	Turns []Turn `json:"turns"`
	Tools []Tool `json:"tools,omitempty"`
	// Longest is how many tokens the answer may have.
	Longest int `json:"longest"`
}

// Turn is a message of the conversation.
type Turn struct {
	By   Author `json:"by"`
	Text string `json:"text"`
}

// Tool is something the service may ask for. Input is a JSON schema.
type Tool struct {
	Name  string          `json:"name"`
	Says  string          `json:"says"`
	Input json.RawMessage `json:"input"`
}

// Reply is an answer of the service.
type Reply struct {
	Text  string
	Calls []Call
	// Counted says that the service reported In and Out, the tokens of the request and the answer.
	Counted bool
	In, Out int64
}

// Call is a tool the service asks for.
type Call struct {
	Tool  string
	Input json.RawMessage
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
	Missing   []string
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
