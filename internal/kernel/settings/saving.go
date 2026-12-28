// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"time"
)

// Saving is what a person can do when this window does not save the household, or could not open it.
// It is not part of the Host, because a window without a place to save in has none. What SavingStatus
// says decides which of these make sense.
type Saving interface {
	// Try does now what did not work: it opens the household or saves it.
	Try(ctx context.Context) error
	// Copy returns a file with the household as this window holds it, also when the device answers
	// nothing. Call Copied with the number once the person has the file.
	Copy(ctx context.Context) (File, int, error)
	Copied(through int)
	// OpenSaved shows what another window saved in place of what this one holds. Changes that no copy
	// has are given up only when the person is sure; otherwise it fails and nothing happens.
	OpenSaved(ctx context.Context, sure bool) error
	// Rescue returns everything the device holds of a household that cannot be opened. The file is for
	// repairing, not for opening.
	Rescue(ctx context.Context) (File, error)
	// StartOver saves what this window shows, now and from now on. It is only there for TroubleDamaged,
	// and what could not be opened stays on the device.
	StartOver(ctx context.Context) error
	// OpenRest opens the household without the changes that cannot be read any more. It is only there for
	// TroubleMissing, and a copy of everything that was there stays on the device.
	OpenRest(ctx context.Context) error
	// SaveAgain saves what this window holds onto the device again after what was saved there vanished
	// (TroubleGone). It writes only while the device is still empty. Only a person may decide this.
	SaveAgain(ctx context.Context) error
}

// SavingState is what a person has to know about saving.
type SavingState int

const (
	// SavingQuiet means that everything is saved or is about to be. Nothing is shown.
	SavingQuiet SavingState = iota
	// SavingFails means that it does not work at the moment. It is tried again and again.
	SavingFails
	// SavingStopped means that another window has saved something else, and this one holds changes or
	// cannot read it.
	SavingStopped
	// SavingUnopened means that the household on the device cannot be opened. Nothing is saved.
	SavingUnopened
)

// Trouble is why the household is not saved or cannot be opened.
type Trouble string

const (
	// TroubleOther means that something unexpected went wrong.
	TroubleOther Trouble = "other"
	// TroubleNoRoom means that the device is full.
	TroubleNoRoom Trouble = "noRoom"
	// TroubleRefused means that the browser lets CashFlux keep nothing.
	TroubleRefused Trouble = "refused"
	// TroubleLocked means that the app lock is closed.
	TroubleLocked Trouble = "locked"
	// TroublePasscode means that an early version locked it with a passcode that this one does not ask for.
	TroublePasscode Trouble = "passcode"
	// TroubleUnread means that the device did not hand out what it holds.
	TroubleUnread Trouble = "unread"
	// TroubleDamaged means that neither the household nor its backup can be read.
	TroubleDamaged Trouble = "damaged"
	// TroubleMissing means that the household can be opened, but that some of the changes that were saved cannot be
	// read any more. Status says how many. It is only there with SavingUnopened.
	TroubleMissing Trouble = "missing"
	// TroublePending means that a change of the passcode has begun and is not finished.
	TroublePending Trouble = "pending"
	// TroubleNewer means that a newer CashFlux saved the household. This one must not write it, and
	// reloading the page brings the newer one. It is there with SavingUnopened and SavingStopped.
	TroubleNewer Trouble = "newer"
	// TroubleEarlier means that somebody went back to the earlier CashFlux, which has the household now in
	// its own form. This window must not bring the newer one back. It is only there with SavingStopped.
	TroubleEarlier Trouble = "earlier"
	// TroubleGone means that what was saved on this device is gone, without this window knowing that
	// somebody erased it. Nothing is written by itself; the person can save what this window holds again,
	// or download a copy. It is only there with SavingStopped.
	TroubleGone Trouble = "gone"
	// TroubleServer means that the household is kept on a server, where this version cannot save yet. It is
	// there with SavingUnopened and SavingStopped.
	TroubleServer Trouble = "server"
	// TroubleOwner means that nobody can read whether the household is kept on a server. It is there with
	// SavingUnopened, and the person can only try again and have the file.
	TroubleOwner Trouble = "owner"
	// TroubleUnusable means that the device handed everything out and CashFlux cannot open it.
	TroubleUnusable Trouble = "unusable"
)

// SavingStatus says how saving is going.
type SavingStatus struct {
	State SavingState
	// Trouble is "" when Quiet. When Stopped it is "", TroubleNewer, TroubleEarlier, TroubleGone or TroubleServer.
	Trouble Trouble
	// Unsaved is the number of changes that are not on the device. It is not shown while Quiet.
	Unsaved int
	// Copied means that a copy of this window has all of them.
	Copied bool
	// Missing is how many saved changes at least cannot be read any more, with TroubleMissing. It is 0 when nobody
	// can tell. Until is when the newest change was made that can still be read, or zero without any.
	Missing int
	Until   time.Time
}
