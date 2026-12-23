// SPDX-License-Identifier: MIT

// Package help holds the business logic of help topics and search.
//
// The page has the texts, because they are wording. This area knows which first steps the household
// has taken, and which texts fit what a person searches for.
package help

import "context"

// API is everything the help page can do. It only reads.
type API interface {
	// Page returns the first steps of the household, whoever is using the app.
	Page(ctx context.Context) (Page, error)
	// Find returns the entries that fit line, best first, each at most once.
	//
	// An entry fits when every word of line is the beginning of a word in its question, its words to
	// search by or its answer; the words may be found in different ones of the three. Words are runs
	// of letters and digits. Capitals and accents do not matter, so "uber" finds "Über". An entry
	// ranks by where the words of line were found: a word in the question counts more than one in the
	// words to search by, and that more than one in the answer. A word found in several places counts
	// where it counts most, and the rank is the sum over the words of line. Entries that rank the same
	// keep the order they came in.
	//
	// A word of line that begins no word of any entry may be misspelled. It is then read as the word of
	// the entries that differs from it by one slip: a letter that is wrong, missing or too many, or two
	// neighbours that changed places. Of several such words it is the one the entries use most, and of
	// those used as often the first. That is so for words of four letters or more, without digits. The
	// page has to say so when Found.Instead is set.
	//
	// A line without a letter or digit finds nothing. Finding nothing is an empty answer, not an
	// error. The order of the words of line does not matter.
	Find(ctx context.Context, line string, entries []Entry) (Found, error)
}

// Found is what fits a line.
type Found struct {
	// IDs are those of the entries.
	IDs []string
	// Instead is the line that was searched for in place of the one typed, with the misspelled words put
	// right. It is empty when the line was taken as it was typed, and when nothing fits.
	Instead string
}

// Entry is a question the page answers, in the language of the reader.
type Entry struct {
	ID       string
	Question string
	Answer   string
	// Words are further words people may type for it, separated by commas or spaces. The page does not
	// show them.
	Words string
}

// Page is what the help page knows about the household.
type Page struct {
	// Steps are the first steps in the order StepAccount, StepTransaction, StepBudget, StepGoal. All
	// four are there, the ones already taken included, or none: when all are taken, when the person may
	// only look, and while the sample household is loaded, whose records nobody here added.
	Steps []Step
	// Taken is how many of Steps are done.
	Taken int
	// Next is the first of Steps that is not done. It is empty when there are no Steps.
	Next StepID
	// Hidden is true once somebody has put the steps away on Home. The steps are here all the same.
	Hidden bool
	// AllArchived is true when the household has accounts and every one is archived. StepAccount is Next
	// then, and the page offers to bring one back as well as to add one. Without Steps it is false.
	AllArchived bool
}

// Step is one of the first steps.
type Step struct {
	ID   StepID
	Done bool
}

// StepID names a first step. What makes one done is decided in one place, for Home and for this area.
type StepID string

// The first steps. A record counts whoever it belongs to. Deleting the last one opens the step again.
const (
	// StepAccount is done when the household has an account that is not archived.
	StepAccount StepID = "account"
	// StepTransaction is done when there is a transaction, on whatever day and of whatever kind.
	StepTransaction StepID = "transaction"
	// StepBudget is done when there is a budget.
	StepBudget StepID = "budget"
	// StepGoal is done when there is a goal, a finished one included.
	StepGoal StepID = "goal"
)
