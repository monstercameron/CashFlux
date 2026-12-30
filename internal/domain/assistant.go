// SPDX-License-Identifier: MIT

package domain

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// ConversationDetails are the parts of a Conversation that came with the consent of a person (#393).
// A conversation that was saved before has none: nobody was asked, so nothing may be sent.
type ConversationDetails struct {
	// Share is what the AI service may see: "totals", "detail", or empty for nothing.
	Share string `json:"share,omitempty"`
	// Service stands for the AI service that may see it. The address cannot be read from it.
	Service string `json:"service,omitempty"`
	// Told are the kinds of data that a person was told of before they agreed to send them there, with commas between.
	Told string `json:"told,omitempty"`
	// StartedBy is the member who asked first.
	StartedBy string `json:"startedBy,omitempty"`
	// Helper is the kind of the helper that asked by itself, and empty when a person did.
	Helper string `json:"helper,omitempty"`
}

// MessageDetails are the parts of a ChatMessage that say who wrote it and from what (#393).
type MessageDetails struct {
	// By is "person", "device" or "service". It is empty for older messages.
	By string `json:"by,omitempty"`
	// Says are the sentences of an answer from the device.
	Says []AssistantFact `json:"says,omitempty"`
	// Means, About and AboutID belong to a question: a suggestion nobody changed, and its record.
	Means   *AssistantFact `json:"means,omitempty"`
	About   string         `json:"about,omitempty"`
	AboutID string         `json:"aboutId,omitempty"`
	// State is "stopped" or "failed", and empty for an answer that is complete. Problem and Args say
	// why it failed.
	State   string        `json:"state,omitempty"`
	Problem string        `json:"problem,omitempty"`
	Args    []money.Money `json:"args,omitempty"`
	// Saw is what the service was allowed to see for this answer, and Needs what it would have to see.
	Saw   string `json:"saw,omitempty"`
	Needs string `json:"needs,omitempty"`
	// Figures are what an answer was made from.
	Figures []AssistantFigure `json:"figures,omitempty"`
	Request *AIRequest        `json:"request,omitempty"`
	// ProposalID names the changes the service proposed.
	ProposalID string `json:"proposalId,omitempty"`
}

// AssistantFact is a sentence of the assistant without its words.
type AssistantFact struct {
	Kind       string       `json:"kind"`
	Name       string       `json:"name,omitempty"`
	Other      string       `json:"other,omitempty"`
	Was        string       `json:"was,omitempty"`
	Amount     *money.Money `json:"amount,omitempty"`
	Than       *money.Money `json:"than,omitempty"`
	Count      int          `json:"count,omitempty"`
	Day        time.Time    `json:"day,omitzero"`
	Until      time.Time    `json:"until,omitzero"`
	Currencies []string     `json:"currencies,omitempty"`
}

// AssistantFigure is a figure behind an answer, and the page and record that show it.
type AssistantFigure struct {
	Says    AssistantFact `json:"says"`
	Total   money.Money   `json:"total"`
	Missing []string      `json:"missing,omitempty"`
	Owner   string        `json:"owner,omitempty"`
	ID      string        `json:"id,omitempty"`
	From    time.Time     `json:"from,omitzero"`
	To      time.Time     `json:"to,omitzero"`
}

// AIRequest is one request to the AI service.
type AIRequest struct {
	Service string    `json:"service"`
	Model   string    `json:"model,omitempty"`
	At      time.Time `json:"at"`
	Items   []AIItem  `json:"items,omitempty"`
	// Open means that the answer has not come yet. AtMost is kept free of the monthly limit until then.
	Open bool `json:"open,omitempty"`
	// AtMost and Cost are in billionths of a dollar. Without Priced nobody knows them.
	AtMost int64 `json:"atMost,omitempty"`
	Cost   int64 `json:"cost,omitempty"`
	Priced bool  `json:"priced,omitempty"`
	// WithoutDetail means neither single records nor remembered facts were sent, so the answer may go along under Totals.
	WithoutDetail bool `json:"withoutDetail,omitempty"`
}

// AIItem is a kind of data that was sent, and how much of it.
type AIItem struct {
	Kind  string `json:"kind"`
	Count int    `json:"count,omitempty"`
}

// AIProposal is what the AI service proposed to change. Nothing of it is done before a person says so.
type AIProposal struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversationId"`
	// Decided is "approved" or "declined", and empty while it waits.
	Decided string     `json:"decided,omitempty"`
	Changes []AIChange `json:"changes"`
}

// AIChange is one change of a proposal.
type AIChange struct {
	ID   string        `json:"id"`
	Says AssistantFact `json:"says"`
	Made bool          `json:"made,omitempty"`
	// What it is about, by id. The amount, the day and the names are those of Says.
	TransactionIDs []string `json:"transactionIds,omitempty"`
	AccountID      string   `json:"accountId,omitempty"`
	ToAccountID    string   `json:"toAccountId,omitempty"`
	CategoryID     string   `json:"categoryId,omitempty"`
	GoalID         string   `json:"goalId,omitempty"`
	// Seen are the records as the proposal found them, each by its table, id and checksum.
	Seen []SeenRecord `json:"seen,omitempty"`
}

// SeenRecord is a record as somebody saw it.
type SeenRecord struct {
	Table string `json:"table"`
	ID    string `json:"id"`
	Stamp string `json:"stamp"`
}
