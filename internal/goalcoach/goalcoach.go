// SPDX-License-Identifier: MIT

// Package goalcoach works out what to say about a savings goal's progress, and
// when to say nothing at all (AG15).
//
// The hard part of goal coaching is not the arithmetic — it is restraint. A goal
// tracker that comments every time you look at it becomes something you stop
// looking at, and the app's own rule is "friendly, never naggy". So this package
// is written around the silences: a paused goal is never nagged, a goal without a
// deadline cannot be behind, a goal seen recently is left alone, and a goal that
// is simply on track gets a quiet acknowledgement rather than advice.
//
// What it produces is a PROPOSAL, never a change. The adjustment maths ("$50 more
// a month finishes by your birthday") is the same maths the goal slider uses; the
// difference is that here it arrives as a sentence somebody can decline.
//
// Pure: no syscall/js, no appstate. Table-tested on native Go.
package goalcoach

import "time"

// Kind is what the coach has to say.
type Kind int

const (
	// KindSilent means say nothing. It is the most common answer and the whole
	// reason this package exists as a decision rather than a template.
	KindSilent Kind = iota
	// KindOnTrack is a quiet acknowledgement that the goal will land on time.
	KindOnTrack
	// KindAhead is a quiet acknowledgement that it will land early.
	KindAhead
	// KindBehind proposes an adjustment that would bring the date back.
	KindBehind
	// KindUnfunded notes that a goal with a deadline has no monthly contribution
	// planned, which is the one case where "nothing is happening" is the finding.
	KindUnfunded
	// KindReached says the goal is fully funded.
	KindReached
)

// quietPeriod is how long a goal is left alone after it was last coached. Two
// weeks is long enough that a nudge is news again, short enough to still be useful
// against a monthly contribution rhythm.
const quietPeriod = 14 * 24 * time.Hour
