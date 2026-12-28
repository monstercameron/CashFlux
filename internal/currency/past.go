// SPDX-License-Identifier: MIT

package currency

import (
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Past is a table of exchange rates that somebody has changed since. What was paid while it held is worth
// what it was worth then.
type Past struct {
	// Until is the day of the change. On that day both tables held.
	Until time.Time             `json:"until"`
	Base  string                `json:"base"`
	Rates map[string]money.Rate `json:"rates,omitempty"`
}

// UnmarshalJSON leaves out a rate that this version can't read: it is as if nobody had known it then.
func (p *Past) UnmarshalJSON(data []byte) error {
	var in struct {
		Until time.Time                  `json:"until"`
		Base  string                     `json:"base"`
		Rates map[string]json.RawMessage `json:"rates"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	*p = Past{Until: in.Until, Base: in.Base}
	for code, raw := range in.Rates {
		var rate money.Rate
		if json.Unmarshal(raw, &rate) != nil {
			continue
		}
		if p.Rates == nil {
			p.Rates = make(map[string]money.Rate, len(in.Rates))
		}
		p.Rates[code] = rate
	}
	return nil
}

// First is the main currency of the household before anybody changed it, as far as its tables go back. Amounts
// that do not name their currency are older than that.
func (r Rates) First() string {
	if len(r.Past) > 0 && r.Past[0].Base != "" {
		return normalize(r.Past[0].Base)
	}
	return r.Base
}

// Changed returns the tables of before with that one added when after converts anything else than it does.
// today is the day of the change.
func Changed(past []Past, before, after Rates, today time.Time) []Past {
	same := normalize(before.Base) == normalize(after.Base) &&
		maps.EqualFunc(before.Rates, after.Rates, func(a, b money.Rate) bool { return a.Cmp(b) == 0 })
	if same {
		return past
	}
	return append(past[:len(past):len(past)], Past{Until: dateutil.CalendarDayUTC(today), Base: before.Base, Rates: maps.Clone(before.Rates)})
}

// On returns the tables that held on a day, the earliest first: one, or more when somebody changed a rate on
// that day.
func (r Rates) On(day time.Time) []Rates {
	day = dateutil.CalendarDayUTC(day)
	now := r
	now.Past = nil
	var out []Rates
	for _, past := range r.Past {
		if until := dateutil.CalendarDayUTC(past.Until); !until.Before(day) {
			out = append(out, Rates{Base: past.Base, Rates: past.Rates, TwoDecimals: r.TwoDecimals})
			if until.After(day) {
				return out
			}
		}
	}
	return append(out, now)
}

// ConvertOn converts an amount of a day with the rate of that day. On the day of a change it takes the one
// that gives more, so that what was paid before the change stays paid. known is false when no rate was known then, and always
// is false also when one was only known on a part of that day.
func (r Rates) ConvertOn(amount money.Money, to string, day time.Time) (most money.Money, known, always bool, err error) {
	most, always = money.Zero(normalize(to)), true
	for _, rates := range r.On(day) {
		converted, err := rates.Convert(amount, to)
		if errors.Is(err, ErrUnknownRate) || errors.Is(err, ErrInvalidRate) {
			always = false
			continue
		}
		if err != nil {
			return money.Money{}, false, false, err
		}
		if known = true; converted.Amount > most.Amount {
			most = converted
		}
	}
	return most, known, always, nil
}
