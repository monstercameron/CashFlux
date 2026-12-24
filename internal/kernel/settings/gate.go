// SPDX-License-Identifier: MIT

package settings

import "context"

// Gate asks for the passcode before CashFlux shows anything. It is not part of the Host, because the
// household is not open yet when it is needed.
type Gate interface {
	// Unlock opens CashFlux. It is refused with ProblemPasscode at "passcode", and with ProblemWait
	// there from the fifth wrong try in a row. The wait slows down somebody who tries passcodes on the
	// screen. It does not stop anybody who can change what the browser stores. What is wrong with the
	// household afterwards is not an error here: SavingStatus says it.
	Unlock(ctx context.Context, passcode string) error
	// LockNow saves and then asks for the passcode again. Without a passcode it does nothing.
	LockNow(ctx context.Context) error
}

// The problems of the passcode that the Lock and the Gate share.
const (
	// ProblemWait has the minutes to wait as its argument, an int.
	ProblemWait = "settings.problem.wait"
	// ProblemUnfinished means that a new passcode is stored and not yet in use everywhere. CashFlux goes
	// on with it by itself, and saves nothing until then.
	ProblemUnfinished = "settings.problem.unfinished"
	// ProblemUnsaved means that something has to be saved before the passcode can change.
	ProblemUnsaved = "settings.problem.unsaved"
	// ProblemSignIns means that the saved sign-ins cannot be read. Turning the lock off deletes them.
	ProblemSignIns = "settings.problem.signIns"
	// ProblemAIKey means that the saved AI key cannot be read, so the passcode was not changed.
	ProblemAIKey = "settings.problem.aiKey"
)
