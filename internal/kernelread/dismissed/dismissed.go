// SPDX-License-Identifier: MIT

// Package dismissed remembers which suggestions somebody sent away, so that they stay away for a while. Each list
// of suggestions keeps its own times.
package dismissed

import (
	"encoding/json"
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Quiet is how long a dismissed suggestion stays away. Its cause may still be there after that.
const Quiet = 30 * 24 * time.Hour

// List names the value that holds when each suggestion of a list was dismissed, as a JSON object of Unix seconds.
type List string

// Times are when the suggestions of a list were dismissed, by their keys.
type Times map[string]int64

// Read returns the stored times. A damaged value counts as none: the worst it can do is offer a suggestion again.
func (l List) Read(r kernel.Reader) (Times, error) {
	raw, _, err := kernel.Value(r, kernel.Values, string(l))
	if err != nil {
		return nil, err
	}
	var out Times
	if json.Unmarshal([]byte(raw), &out) != nil || out == nil {
		out = make(Times)
	}
	return out, nil
}

// Away reports whether a suggestion was dismissed so lately that it is not offered.
func (t Times) Away(key string, now time.Time) bool {
	at, ok := t[key]
	return ok && now.Sub(time.Unix(at, 0)) < Quiet
}

// Add dismisses a suggestion from now on and forgets the ones that may come back. One that is away already keeps
// its time.
func (l List) Add(tx *kernel.Tx, key string) error {
	times, err := l.Read(tx)
	if err != nil {
		return err
	}
	if times.Away(key, tx.Now()) {
		return nil
	}
	maps.DeleteFunc(times, func(other string, _ int64) bool { return !times.Away(other, tx.Now()) })
	times[key] = tx.Now().Unix()
	raw, err := json.Marshal(times)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, string(l), string(raw))
}
