// SPDX-License-Identifier: MIT

// Package settings defines the household configuration stored beside the financial records.
package settings

import (
	"encoding/json"
	"time"

	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PayoffBaseline snapshots the total debt owed when the user started tracking
// payoff progress, so "paid off $X since you started" can be measured against it.
type PayoffBaseline struct {
	TotalOwed int64     `json:"totalOwed"` // minor units, base currency
	Currency  string    `json:"currency"`
	StartedAt time.Time `json:"startedAt"`
}

// Settings holds app-wide configuration persisted alongside the data.
type Settings struct {
	// DefaultAccountID is the household fallback account for new transactions.
	// Missing or archived accounts are ignored at resolution time and the saved
	// value is never rewritten as a side effect.
	DefaultAccountID string                `json:"defaultAccountId,omitempty"`
	BaseCurrency     string                `json:"baseCurrency"`
	FXRates          map[string]money.Rate `json:"fxRates,omitempty"`
	FXUpdatedAt      map[string]time.Time  `json:"fxUpdatedAt,omitempty"` // when each FX rate was last set (L4 staleness)
	// PastRates are the exchange rates that held before somebody changed one, each table until the day of the
	// change. A payment in another currency is worth what it was worth on its day, so that what was paid stays
	// paid.
	PastRates []currency.Past `json:"pastRates,omitempty"`
	// TwoDecimals are the currencies whose amounts this household keeps with two decimals, although they
	// have none or three. A currency is never taken out: its saved amounts would be worth something else.
	TwoDecimals           currency.Units  `json:"twoDecimals,omitempty"`
	OpenAIKey             string          `json:"openAiKey,omitempty"`
	OpenAIModel           string          `json:"openAiModel,omitempty"`
	OpenAIReasoningEffort string          `json:"openAiReasoningEffort,omitempty"` // "low"|"medium"|"high"; thinking level for reasoning models
	OpenAIBaseURL         string          `json:"openAiBaseUrl,omitempty"`         // AG18: OpenAI-compatible base URL override (Ollama/LM Studio/proxy); empty = api.openai.com
	FreshnessOverrides    map[string]int  `json:"freshnessOverrides,omitempty"`
	BudgetMethodology     string          `json:"budgetMethodology,omitempty"` // budgeting.Methodology; empty = simple
	FlexBudget            int64           `json:"flexBudget,omitempty"`        // BG2: the single flex-budgeting number (minor units, base currency); 0 = unset
	PayoffBaseline        *PayoffBaseline `json:"payoffBaseline,omitempty"`    // debt-payoff progress baseline (L5)
	Music                 *MusicState     `json:"music,omitempty"`             // background-music resume point (checkpointed)
	// AISpend is the running record of what the AI features have cost, split by
	// month and by the feature that spent it (EC-15). Additive and absent on
	// datasets saved before the meter existed; trimmed to a rolling year so it
	// stays small enough to ride along with everything else.
	AISpend []aispend.Bucket `json:"aiSpend,omitempty"`
	// AISpendCapUSD is the household's own monthly ceiling on AI spend, in
	// dollars. Zero means no cap — the meter still counts, it just has nothing to
	// warn against.
	AISpendCapUSD float64 `json:"aiSpendCapUsd,omitempty"`
	// UnreadRates are the entries of FXRates that this version can't read, by currency and as they are
	// stored. A currency that is here has no rate. They are saved as they were found, until somebody
	// enters a new rate or removes this one.
	UnreadRates map[string]json.RawMessage `json:"-"`
}

// MusicState is the background music's durable resume point: the on/off choice,
// volume, and the current track index + position. Checkpointed into the dataset
// (not streamed) so it travels with export/import and backups and resumes on a
// fresh device. The live, high-frequency position lives in localStorage.
type MusicState struct {
	Enabled  bool    `json:"enabled"`
	Volume   float64 `json:"volume"`
	Index    int     `json:"index"`
	Position float64 `json:"position"`
}
