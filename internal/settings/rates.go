// SPDX-License-Identifier: MIT

package settings

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// plain is Settings without its own way to and from JSON.
type plain Settings

// MarshalJSON writes the rates that could not be read as they were found.
func (s Settings) MarshalJSON() ([]byte, error) {
	if len(s.UnreadRates) == 0 {
		return json.Marshal(plain(s))
	}
	rates := make(map[string]any, len(s.UnreadRates)+len(s.FXRates))
	for code, raw := range s.UnreadRates {
		rates[code] = raw
	}
	for code, rate := range s.FXRates {
		rates[code] = rate
	}
	return json.Marshal(struct {
		plain
		FXRates map[string]any `json:"fxRates"`
	}{plain(s), rates})
}

// UnmarshalJSON reads settings. A rate that can't be read lands in UnreadRates.
func (s *Settings) UnmarshalJSON(data []byte) error {
	var in struct {
		plain
		FXRates json.RawMessage `json:"fxRates"`
	}
	in.plain = plain(*s)
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	if in.FXRates != nil {
		var err error
		if in.plain.FXRates, in.plain.UnreadRates, err = ReadRates(in.FXRates); err != nil {
			return err
		}
	}
	*s = Settings(in.plain)
	return nil
}

// ReadRates reads exchange rates as they are stored. One that can't be read, from a later version or a
// damaged file, and one that can't be right (currency.Likely) do not spoil the others: they are returned as they
// were written.
func ReadRates(data []byte) (rates map[string]money.Rate, unread map[string]json.RawMessage, err error) {
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(data, &stored); err != nil || stored == nil {
		return nil, nil, err
	}
	rates = make(map[string]money.Rate, len(stored))
	for code, raw := range stored {
		var rate money.Rate
		if json.Unmarshal(raw, &rate) == nil && currency.Likely(rate) {
			rates[code] = rate
			continue
		}
		if unread == nil {
			unread = make(map[string]json.RawMessage)
		}
		unread[code] = raw
	}
	return rates, unread, nil
}

// maxUnread is how much of an unreadable rate is shown, in characters.
const maxUnread = 40

// UnreadRate returns what is stored in place of a rate that can't be read, for showing it to a person.
// It is empty for a currency whose rate can be read or was never set.
func (s Settings) UnreadRate(code string) string {
	raw, ok := s.UnreadRates[code]
	if _, known := s.FXRates[code]; known || !ok {
		return ""
	}
	text := string(raw)
	if json.Unmarshal(raw, &text) != nil || strings.TrimSpace(text) == "" {
		text = string(raw)
	}
	if letters := []rune(text); len(letters) > maxUnread {
		text = string(letters[:maxUnread]) + "…"
	}
	return text
}

// Unreadable lists the currencies whose rate can't be read, by code.
func (s Settings) Unreadable() []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(s.UnreadRates)), func(code string) bool { return s.UnreadRate(code) == "" })
}

// RatesIn returns the exchange rates of the household for amounts that end up in base, with the decimals
// that it counts each currency in.
func (s Settings) RatesIn(base string) currency.Rates {
	return currency.Rates{Base: base, Rates: s.FXRates, TwoDecimals: s.TwoDecimals, Past: s.PastRates}
}

// BudgetMethod returns how the household budgets.
func (s Settings) BudgetMethod() budgeting.Methodology {
	return budgeting.ParseMethodology(s.BudgetMethodology)
}
