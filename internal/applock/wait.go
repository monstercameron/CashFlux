// SPDX-License-Identifier: MIT

package applock

import "time"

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
