// SPDX-License-Identifier: MIT

package assistant

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Finding is something that looks unusual. Findings are ranked here, for this page, Home and
// Notifications alike: money that may be lost first, then what is late, then the larger amount.
type Finding struct {
	ID   string
	Says Fact
	// Fix is what settles it, and RecordID the record that needs it.
	Fix      Fix
	RecordID string
	// Each holds the findings an entry stands for: three or more of one kind are one entry, in the
	// place of the worst of them.
	Each []Finding
}

// Fix is what settles a finding.
type Fix string

// The ways to settle a finding.
const (
	FixNothing Fix = ""        // nothing to do but know it
	FixCompare Fix = "compare" // look at possible copies side by side
	FixPay     Fix = "pay"     // mark a bill as paid
	FixConfirm Fix = "confirm" // confirm the balance of an account
	FixPayment Fix = "payment" // look at a payment
	FixBill    Fix = "bill"    // look at a repeating payment
	FixSort    Fix = "sort"    // give payments a category
)

// Insights is what the kernel noticed.
type Insights struct {
	Today time.Time
	Month Month
	// Findings are the unusual things that were not dismissed, worst first.
	Findings []Finding
	// Shifts are the categories away from their usual amount and not judged, the largest
	// difference first. Habits are empty while there are fewer than three whole months.
	Shifts []Shift
	Habits []Fact
	// Unchecked is as in Page.
	Unchecked []string
	Empty     bool
	CanEdit   bool
}

// Month is what the household spent from the first of this month to today, with the same rule as on
// Home: split lines count by their own category, a linked refund lowers spending, transfers and
// later days do not count.
type Month struct {
	Spent kernel.Total
	// Before is the same day of the month before, the last of it when that is shorter. Compared and
	// Difference compare with what was spent by then. NotCompared when that month has no spending,
	// when the records began in it, or when either sum is incomplete. BeforeMissing lists currencies without a rate
	// in that earlier month.
	Before        time.Time
	BeforeMissing []string
	Compared      Comparison
	Difference    money.Money
	// Mover is the main category whose spending changed most, in the direction of MoverCompared.
	// It is empty for spending without a category, and MoverCompared is empty when nothing changed.
	Mover         string
	MoverCompared Comparison
}

// Comparison says how an amount relates to the one before.
type Comparison string

// The results of a comparison.
const (
	NotCompared Comparison = ""
	More        Comparison = "more"
	Less        Comparison = "less"
	Same        Comparison = "same"
)

// Shift is a category that is away from its usual amount: this month up to today against the
// average of the same days in the last three whole months.
type Shift struct {
	ID, CategoryID, Name string
	Spent                kernel.Total
	// Compared is More or Less than usual, by Difference, which is never negative.
	Compared   Comparison
	Difference money.Money
	// Usual is the average of the same days in the last three whole months, without those that were
	// judged OneTime, or of the months since the last one that was Expected.
	Usual money.Money
	// Purchases is the smallest number of payments that explains more than half of the difference.
	// 0 when more than three would be needed, or when less was spent.
	Purchases int
	// From and To are the days of Spent.
	From, To time.Time
}

// Verdict is what a person makes of a Shift.
type Verdict string

// The verdicts.
const (
	// OneTime hides it until the end of the month, and leaves this month out of the usual amount.
	OneTime Verdict = "once"
	// Expected takes this month as the usual amount from now on.
	Expected Verdict = "expected"
)

// Automations is what runs by itself.
type Automations struct {
	Today   time.Time
	Service Service
	// Senders are the helpers that send data to the service by themselves once they are on, and On
	// how many are.
	Senders []Helper
	On      int
	// Checks run on the device and send nothing, by the page they belong to.
	Checks []CheckGroup
	Digest Often
	Cost   Spent
	// CanEdit reports kernel.EditRecords.
	CanEdit bool
}

// Helper asks the service by itself, and leaves its answer as a conversation. What it may send is
// agreed in advance; it never proposes a change. It does not run while the service is not Ready.
type Helper struct {
	ID   string
	Kind HelperKind
	// Name is that of the workflow, for HelperWorkflow.
	Name  string
	Often Often
	// Share is what it may see, and Least the least it needs for that.
	Share, Least Share
	// AtMost is the most one run can cost.
	AtMost Cost
	// Last is the last time it ran, nil when it never did.
	Last *Run
	// Moved says that the settings name another service than the one this was allowed for. It sends
	// nothing then, whatever Often says, until somebody allows it for this service with Allow.
	Moved bool
}

// Run is one time a helper asked. Explain has what was sent, for the message AnswerID of the
// conversation it left. Both ids are empty once that conversation was removed.
type Run struct {
	At                       time.Time
	ConversationID, AnswerID string
}

// HelperKind says what a helper does.
type HelperKind string

// The helpers.
const (
	HelperWeek     HelperKind = "week"     // sums up the last seven days
	HelperMonth    HelperKind = "month"    // looks back at the last whole month
	HelperBills    HelperKind = "bills"    // looks for bills that could be cheaper
	HelperWorkflow HelperKind = "workflow" // a question that a workflow of Studio asks
)

// Often is how often something happens.
type Often string

// How often.
const (
	Never   Often = "never"
	AtOnce  Often = "now" // as soon as there is something; only for SetDigest
	Daily   Often = "daily"
	Weekly  Often = "weekly"  // on the first day of the household's week
	Monthly Often = "monthly" // on the first of the month
	// WithWorkflow is each time its workflow runs; only for HelperWorkflow.
	WithWorkflow Often = "workflow"
)

// CheckGroup is the checks of one page. On is how many of them are on.
type CheckGroup struct {
	Owner  Owner
	On     int
	Checks []Check
}

// Check is one of the Found kinds, on or off.
type Check struct {
	Kind FactKind
	On   bool
}

// Spent is what AI cost from the first of this month to today, over all of the app. Prices are
// those of the day of each request. Each line is rounded up once, and Total is the sum of the lines.
type Spent struct {
	Total money.Money
	Uses  []Use
	// Unknown is how many requests have no known price. They are not in Total.
	Unknown int
}

// Use is what one part of the app spent on AI, the largest first.
type Use struct {
	Kind   UseKind
	Amount money.Money
	Count  int
}

// UseKind is a part of the app that asks the service.
type UseKind string

// The uses.
const (
	UseQuestions UseKind = "questions" // conversations
	UseHelpers   UseKind = "helpers"
	UseImports   UseKind = "imports" // reading files and receipts
	UseOther     UseKind = "other"   // buttons on other pages
)
