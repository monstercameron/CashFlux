// SPDX-License-Identifier: MIT

package applock

import (
	"encoding/json"
	"time"
)

// freeTries is how many wrong tries in a row need no waiting, and longestWait the most there is.
const (
	freeTries   = 5
	longestWait = time.Hour
)

// Wait returns how long it is until a passcode can be tried again after so many wrong tries in a row,
// the last of them at last: a minute after the fifth, and twice as long after each further one, up to
// an hour. When the clock was set back since, it is not at all: nobody should wait for a day far ahead.
func Wait(wrong int, last, now time.Time) time.Duration {
	if wrong < freeTries || now.Before(last) {
		return 0
	}
	length := longestWait
	if more := wrong - freeTries; more < 6 {
		length = time.Minute << more
	}
	return max(last.Add(length).Sub(now), 0)
}

// Tries are the wrong tries in a row.
type Tries struct {
	Wrong int       `json:"wrong"`
	Last  time.Time `json:"last"`
}

// ReadTries reads what String returned. What cannot be read counts as none: a person must not be shut
// out by it.
func ReadTries(raw string) Tries {
	var t Tries
	if json.Unmarshal([]byte(raw), &t) != nil || t.Wrong < 0 {
		return Tries{}
	}
	return t
}

// String returns the text to keep, "" for none.
func (t Tries) String() string {
	if t.Wrong <= 0 {
		return ""
	}
	text, err := json.Marshal(t)
	if err != nil {
		return ""
	}
	return string(text)
}

// Wait is how long it is until the next try.
func (t Tries) Wait(now time.Time) time.Duration { return Wait(t.Wrong, t.Last, now) }

// After returns the tries with one more at now.
func (t Tries) After(now time.Time) Tries { return Tries{Wrong: t.Wrong + 1, Last: now} }
