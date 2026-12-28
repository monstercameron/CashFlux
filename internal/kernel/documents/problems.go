// SPDX-License-Identifier: MIT

package documents

// The problems about a file. Field is "file" and the first argument is the name of the file.
const (
	ProblemKind     = "documents.problem.kind"     // nothing that can be read
	ProblemDamaged  = "documents.problem.damaged"  // broken in the middle
	ProblemLocked   = "documents.problem.locked"   // it needs a password
	ProblemSize     = "documents.problem.size"     // args: name, limit in bytes
	ProblemLines    = "documents.problem.lines"    // args: name, limit
	ProblemEmpty    = "documents.problem.empty"    // no line in it
	ProblemHoldings = "documents.problem.holdings" // it belongs in Investments
	ProblemBackup   = "documents.problem.backup"   // it is a backup of CashFlux
)

// The problems with a service. The first argument is the name of the file.
const (
	ProblemAgreed  = "documents.problem.agreed"
	ProblemOffline = "documents.problem.offline"
	// ProblemMeanwhile: its lines were read again or somebody said something about them while the service read.
	// What they said stays, and nothing of the answer is used.
	ProblemMeanwhile = "documents.problem.meanwhile"
	ProblemKey       = "documents.problem.key"    // the service refused the key
	ProblemLimit     = "documents.problem.limit"  // for this month, and it is reached
	ProblemCost      = "documents.problem.cost"   // it can be more than is left of the limit
	ProblemPrice     = "documents.problem.price"  // there is a limit, and nobody knows what the model costs
	ProblemAnswer    = "documents.problem.answer" // it answered nothing that can be used
	ProblemLong      = "documents.problem.long"   // the file has more in it than one answer can hold
	ProblemCredit    = "documents.problem.credit" // the account at the service has none left
	ProblemBusy      = "documents.problem.busy"   // for a while
	// ProblemSettings: AI is off, or its address, key or model cannot be used as it is set.
	ProblemSettings = "documents.problem.settings"
	// ProblemService: it did not answer as it should, and nobody knows more.
	ProblemService = "documents.problem.service"
)

// The problems of a review and of an import.
const (
	ProblemChoice   = "documents.problem.choice"
	ProblemColumns  = "documents.problem.columns"
	ProblemDecision = "documents.problem.decision"
	ProblemOpen     = "documents.problem.open" // args: lines and questions without an answer
	ProblemFinished = "documents.problem.finished"
	ProblemOld      = "documents.problem.old"
	ProblemChanged  = "documents.problem.changed" // args: how many

	ProblemDay      = "documents.problem.day"
	ProblemText     = "documents.problem.text"
	ProblemAmount   = "documents.problem.amount"   // missing or zero
	ProblemCurrency = "documents.problem.currency" // args: the currency of the account
	ProblemCategory = "documents.problem.category" // gone or archived
	ProblemFrom     = "documents.problem.from"     // the paying account is the same one, gone or archived
)
