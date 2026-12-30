// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/money"
)

// SyncState is where sync stands. Whatever the engine says that is not in this list is SyncFailed,
// never SyncDone.
type SyncState string

// The states.
const (
	SyncOff     SyncState = ""
	SyncSetup   SyncState = "setup"   // somebody began to set it up; SyncStatus.Step is next
	SyncDone    SyncState = "done"    // the server has every change
	SyncRunning SyncState = "running" // SyncStatus.Waiting changes are on their way
	SyncOffline SyncState = "offline"
	// SyncConflict: this device and the server changed the same things. Conflict says which.
	SyncConflict  SyncState = "conflict"
	SyncLocked    SyncState = "locked"    // the passcode has to be entered
	SyncOtherCode SyncState = "otherCode" // the server's copy is protected with another passcode
	SyncOther     SyncState = "other"     // this household belongs to another account
	SyncSignedOut SyncState = "signedOut"
	SyncSample    SyncState = "sample" // the sample household is never sent
	SyncFailed    SyncState = "failed"
)

// Waits reports the states in which nothing goes on until a person does something.
func (s SyncState) Waits() bool {
	switch s {
	case SyncConflict, SyncLocked, SyncOtherCode, SyncOther, SyncSignedOut, SyncFailed:
		return true
	}
	return false
}

// Sync keeps a copy on a server and other devices up to date.
type Sync interface {
	SyncStatus(ctx context.Context) (SyncStatus, error)
	// SyncNow sends and fetches at once. In SyncFailed it tries again.
	SyncNow(ctx context.Context) error

	// FindServer looks for a CashFlux server and remembers it for the next step. It is refused at
	// "address" with ProblemAddress unless that starts with https or is this device, and with
	// ProblemUnreachable or ProblemNotServer.
	FindServer(ctx context.Context, address string) error
	// SignIn signs in, or makes a new account first. It is refused with ProblemSignIn at "password",
	// without saying whether the name exists, with ProblemTaken at "name" for a new account, and with
	// ProblemPassword at "password" for a new one shorter than 12 characters. After 15 seconds without an
	// answer ProblemSilentSignIn or ProblemSilentAccount refuses it. An answer that still comes counts, and
	// SyncStatus says so.
	SignIn(ctx context.Context, draft SignInDraft) error
	// ResetPassword gives the account a new password with its recovery code, and signs in. The server signs every other
	// device out and makes a new code, see RecoveryCode. Nothing is deleted, here or there, and the server still cannot
	// read the household: that is closed with the passcode, which stays the one it was, and which a new device needs too.
	// It is refused with ProblemCodeRefused at "code", without saying whether the name exists, with ProblemPassword at
	// "new", and after 15 seconds without an answer with ProblemSilentReset.
	ResetPassword(ctx context.Context, draft ResetDraft) error
	// StartSync turns sync on. With an empty householdID it sends the open workspace, encrypted, to a
	// new household on the server; this is refused with ProblemSample for the sample household. With an
	// existing householdID that the passcode of this device does not open it is refused with ProblemOtherPasscode at
	// "passcode", and JoinSync takes the right one. With an existing householdID and the sample open, it fetches the server's household in place of the sample
	// and sends nothing from the sample. Nothing is sent before StartSync. It is refused with
	// ProblemNoLock without a passcode, and with ProblemSyncPasscode when that has a PassphraseProblem. Without an answer it is refused with ProblemUnreachable when nothing was
	// sent, and with ProblemSilentStart when the server may have got the household. Starting again is then about
	// the same household on the server.
	StartSync(ctx context.Context, householdID string) error
	// JoinSync is StartSync with a household on the server that has another passcode than this device, for example one
	// from before sync asked for a long one. ProblemPasscode refuses it at "passcode".
	JoinSync(ctx context.Context, householdID, passcode string) error
	// Reprotect seals the server's copy with the passcode of this device, for a copy that is ProtectionShort or
	// ProtectionWaits. It is refused with ProblemSyncPasscode when that passcode has a PassphraseProblem itself.
	Reprotect(ctx context.Context) error
	// Unlock enters the passcode that protects the server's copy. ProblemPasscode refuses it at
	// "passcode".
	Unlock(ctx context.Context, passcode string) error

	// Conflict returns what differs. It is empty when there is no conflict any more.
	Conflict(ctx context.Context) (Conflict, error)
	// Resolve ends a conflict. Copies of both sides are kept first. It fails with kernel.ErrConflict
	// when either side changed since the Conflict with this id was read.
	Resolve(ctx context.Context, conflictID string, how Resolution) error

	// SignOut leaves the account. The data stays here and on the server.
	SignOut(ctx context.Context) (Exit, error)
	// SignOutDevice makes another device sign in again before it can sync.
	SignOutDevice(ctx context.Context, deviceID string) error
	// SetPassword is refused with ProblemOldPassword at "old" and with ProblemPassword at "new", and after 15
	// seconds without an answer with ProblemSilentPassword.
	SetPassword(ctx context.Context, draft PasswordDraft) error
	// RecoveryCode is the one that came with a new account or a new password, while SyncStatus.NewCode is set. It is
	// zero otherwise. Nobody can show it again once it was saved, or once the app was closed.
	RecoveryCode(ctx context.Context) (RecoveryCode, error)
	// RecoverySaved forgets the code that the person has seen. It is refused with ProblemCodeNotSaved at "saved" unless
	// they say that they have saved it.
	RecoverySaved(ctx context.Context, seen RecoveryCode, saved bool) error
	// StopSync turns sync off here. Both copies stay.
	StopSync(ctx context.Context) error
	// DeleteServerCopy deletes this household from the server for good and turns sync off. It is
	// refused with ProblemOtherName at "name" as Files.Erase is, and after 15 seconds without an answer with
	// ProblemSilentDelete; sync then stays on. The data on this device stays.
	DeleteServerCopy(ctx context.Context, name string) error

	// Plan returns what this device knows about the subscription to CashFlux Cloud. It never waits for
	// the network. The host asks the server at the start of the app and when a page about it opens,
	// keeps the answer apart for each server and account, and forgets it on signing out.
	Plan(ctx context.Context) (Plan, error)
}

// Exit says what became of signing out. This device syncs no more in any case.
type Exit struct {
	// Deleted is false when this device could not delete the sign-in, and finds it again after the next start.
	Deleted bool
	// Told is false when the server has not confirmed it. It can then count this device as signed in for up to 30
	// days, until SignOutDevice ends that from another device.
	Told bool
}

// Plan is the subscription.
type Plan struct {
	State PlanState
	// Yearly is false for a plan that is paid by the month. It counts for PlanPaid and PlanLate only.
	Yearly bool
	// Until is the last day of the trial or of the time that is paid for, or zero when unknown.
	Until time.Time
	// Ends means that it was cancelled and stops after Until.
	Ends  bool
	Today time.Time
	// Checked is the day the server last answered, or zero for never. Reachable is false after a try
	// that failed, so that the rest may be out of date.
	Checked   time.Time
	Reachable bool
	// CanSubscribe means that the server this device is connected to says that somebody can pay on it:
	// its version answer has billingEnabled and names a payment provider. It is false in every other
	// case: no server, billing off, not asked, or no answer to the last question. Only when it is true
	// may a page name a price of Cloud, a trial or a way to subscribe. It says nothing about State:
	// whoever has a subscription keeps it.
	CanSubscribe bool
	// Offer is the price and trial reported by the connected server when CanSubscribe is true.
	// Zero means the server sent no offer, so a page shows no price and no trial.
	Offer cloudoffer.Offer
}

// PlanState is where a subscription stands.
type PlanState string

// The states.
const (
	PlanNone      PlanState = ""
	PlanTrial     PlanState = "trial"
	PlanPaid      PlanState = "paid"
	PlanLate      PlanState = "late" // the last payment did not go through
	PlanEnded     PlanState = "ended"
	PlanOwnServer PlanState = "ownServer"
	PlanUnknown   PlanState = "unknown" // signed in, and the server never said
)

// SyncStatus is the section about sync.
type SyncStatus struct {
	Today   time.Time
	CanEdit bool
	State   SyncState
	// Last is when the server last had every change, or zero for never.
	Last    time.Time
	Waiting int
	// Arrived is how many changes from another device were added in the last sync cycle that brought any.
	Arrived int
	// Replaced is how many entries were removed or turned back when another device's whole copy arrived.
	Replaced int
	// ReplacedNames names this device's changes that were dropped when another device's whole copy arrived.
	ReplacedNames []DroppedChange
	// Settled summarizes the outcome of the last conflict choice resolved on this device, or nil.
	Settled *SyncSettled
	// PaidTwice are bills that the app booked, or that somebody paid with Pay, on one device while somebody entered the
	// payment on another one, transfers that the app made on two, and statements that are open again. They are those that
	// were found since the app was opened.
	PaidTwice []PaidTwice
	// Reason is the code of a problem in SyncFailed, or empty when nobody knows more.
	Reason string
	// On means that this household is synced, also while sync waits for something.
	On bool
	// Protection says how well the server's copy is protected. ShortPasscode means that the passcode of this
	// device has a PassphraseProblem, so that a longer one is needed first to start sync or to Reprotect.
	Protection    SyncProtection
	ShortPasscode bool
	// Steps are all that this device has to do before the first sync, in order. One that is settled
	// already, such as the passcode, is left out. Step is the next of them. When sync is On, there is one only in
	// SyncSignedOut and SyncOther.
	Steps []SyncStep
	Step  SyncStep
	// Server is its address without "https://", and Own whether it is another than CashFlux Cloud.
	Server string
	Own    bool
	// SameSite is the address of the server the app itself came from, or empty.
	SameSite string
	Account  string
	// NewCode means that there is a recovery code that the person has not saved yet. It can also be there while
	// nobody is signed in.
	NewCode bool
	Devices []SyncDevice
	// Households are those of the account, for StepStart and SyncOther.
	Households []ServerHousehold
	// HouseholdsState tells whether Households has been loaded from the server.
	HouseholdsState HouseholdsState
	// Sample reports whether the open household is the sample household.
	Sample bool
	// Empty reports whether the open household has no records of its own yet.
	Empty bool
	// Household and Here are what will be sent.
	Household string
	Here      Amounts
}

// SyncProtection says how well the server's copy of a household is protected.
type SyncProtection string

// What the protection of the server's copy can be.
const (
	ProtectionFine SyncProtection = ""
	// ProtectionShort: its passcode is from before sync asked for one without a PassphraseProblem.
	ProtectionShort SyncProtection = "short"
	// ProtectionWaits: it opens with the passcode of before until the server has it with the one of this device.
	ProtectionWaits SyncProtection = "waits"
)

// HouseholdsState tells whether the list of households on the server has arrived.
type HouseholdsState string

// The states of the server household list.
const (
	HouseholdsUnknown HouseholdsState = ""       // not known yet; still being looked up
	HouseholdsReady   HouseholdsState = "ready"  // loaded from the server (possibly empty)
	HouseholdsFailed  HouseholdsState = "failed" // asking the server failed
)

// SyncStep is one step of setting sync up.
type SyncStep string

// The steps, in order.
const (
	StepServer SyncStep = "server"
	StepSignIn SyncStep = "signIn"
	StepLock   SyncStep = "lock"
	StepStart  SyncStep = "start"
)

// SignInDraft is an account as filled in on a form.
type SignInDraft struct {
	Name, Password string
	New            bool
}

// ResetDraft is a new password for somebody who has forgotten the one before.
type ResetDraft struct{ Name, Code, New string }

// PasswordDraft is another password for the account.
type PasswordDraft struct{ Old, New string }

// SyncDevice is a device that is signed in.
type SyncDevice struct {
	ID, Name string
	This     bool
	Last     time.Time
}

// ServerHousehold is a household on the server.
type ServerHousehold struct{ ID, Name string }

// Conflict is what this device and the server disagree about.
type Conflict struct {
	ID string
	// Differences are the first six, by kind and then by name, and More how many others there are.
	Differences []Difference
	More        int
	// CombineDrops lists the commands that choosing Combine both will drop, newest first.
	CombineDrops []DroppedChange
	// CombineBlocked is true when both sides lack enough history values to take a colliding
	// command back safely, so only the two whole-copy choices are offered.
	CombineBlocked bool
	// Restored is the backup that was put in place of the household on one side only. Its days are
	// those of this device, and its At is zero when there was none.
	Restored Restored
}

// DroppedChange describes one command or household change that was dropped (or would be dropped)
// when settling a sync conflict.
type DroppedChange struct {
	// Kind is the command kind ("paid", "moved", "bulk", "added", "updated", "deleted", "undone",
	// "redone"), a "conversation" with the assistant, or a saved-value category key (such as "planning", "prefs", "saved-views").
	Kind string
	// Name is the human name of the primary affected record or setting, when known.
	Name string
	// Count is how many records a bulk command touched when more than one.
	Count int
	// Payments are the names of all payments, oldest first, when one change was about several. Count is how many.
	Payments []string
	// Amount and Day are those of a transfer, Kind "transfer", or of a payment that goes with the import named
	// before it, Kind "payment". The Name of a transfer is the account that got the money.
	Amount money.Money
	Day    time.Time
}

// SyncSettled summarizes the last conflict choice resolved on this device.
type SyncSettled struct {
	// How is the resolution the person chose.
	How Resolution
	// Kept is how many changes or commands were kept in the settled copy.
	Kept int
	// Dropped lists the commands dropped by the choice.
	Dropped []DroppedChange
}

// PaidTwice is a due date of a bill that two devices paid.
type PaidTwice struct {
	Name string
	// Due is the day on which it is due.
	Due  time.Time
	What Twice
	// Amount is only there for TwiceSpare and TwiceRun. Then Name is the account that the money came from, and Due the day
	// of the transfer.
	Amount money.Money
}

// Twice says what became of the two payments.
type Twice string

const (
	// TwiceGone means that the payment that the app had booked by itself is gone.
	TwiceGone Twice = "gone"
	// TwiceLess means that this payment is only what was left to pay.
	TwiceLess Twice = "less"
	// TwiceBoth means that people made both and both are there. The page Duplicates lists them.
	TwiceBoth Twice = "both"
	// TwiceSpare is no bill: two devices moved spare money for different months without knowing of each other, so that
	// too much can have been moved.
	TwiceSpare Twice = "spare"
	// TwiceRun is no bill either: two devices made the same transfer by themselves, on other days or of other amounts. One
	// of the two is there, and this is the other one.
	TwiceRun Twice = "run"
	// TwiceStatement is no payment: the match of an account with a statement is open again, because another device than the
	// one that matched it changed or removed one of its entries. Name is the account, and Due the day of the statement.
	TwiceStatement Twice = "statement"
	// TwiceAccount is no payment either: one device changed the currency or the kind of an account, and it is again what it
	// was, because another device recorded something on it. Name is the account, and there is no Due.
	TwiceAccount Twice = "account"
	// TwiceParted is no payment either: two devices recorded something on one account in two currencies, and what one of
	// them recorded is on an account of its own now. Name is the new account, and there is no Due.
	TwiceParted Twice = "parted"
	// TwiceCategory is no payment either: one device made a category one for income or for spending, and it is again what
	// it was, because another device used it for the opposite. Or another device put this one into it, and it is of the
	// same kind now. Name is the category, and there is no Due.
	TwiceCategory Twice = "category"
)

// Difference is one record with two versions.
type Difference struct {
	// Record is the kind of record, such as "budget".
	Record, Name string
	// Here and There are its amounts, when that is what differs. Both are nil otherwise.
	Here, There *money.Money
	// GoneHere and GoneThere: one side deleted it while the other changed it.
	GoneHere, GoneThere bool
	// NewHere and NewThere: one side added it since the last sync.
	NewHere, NewThere bool
}

// Resolution is how to end a conflict.
type Resolution string

// The ways out. ResolveCombine takes every record that only one side changed, and for a record that
// both changed the later change.
const (
	ResolveCombine Resolution = "combine"
	ResolveServer  Resolution = "server"
	ResolveHere    Resolution = "here"
)

// Lock protects the data on this device with a passcode, and keeps the sign-ins of accounts.
type Lock interface {
	LockStatus(ctx context.Context) (LockStatus, error)
	// SetPasscode encrypts the data on this device. Old is ignored unless LockStatus.NeedsOld, and then
	// refused with ProblemPasscode at "old". ProblemWeak at "new" refuses fewer than 4 characters,
	// one character repeated and rows such as 1234, and LockStatus.Syncing says when more is asked. Minutes,
	// sign-ins and sync stay, and the server's copy is sealed anew.
	SetPasscode(ctx context.Context, draft PasscodeDraft) error
	// SetLockMinutes takes one of LockMinutes. With 0 CashFlux locks only when it is closed. When it then
	// LocksLater than now, the passcode is needed as for RemoveLock.
	SetLockMinutes(ctx context.Context, minutes int, passcode string) error
	// SetDeviceUnlock lets the device's own lock, such as a fingerprint, open CashFlux. It is refused
	// with ProblemDeviceUnlock when the device cannot or the person stopped it.
	SetDeviceUnlock(ctx context.Context, on bool) error
	// RemoveLock takes the passcode off, deletes the saved sign-ins and stops sync. It is refused with
	// ProblemPasscode at "passcode".
	RemoveLock(ctx context.Context, passcode string) error

	// SignInOf returns what is saved for an account, never the password. Without anything saved only
	// AccountID and Account are set. It fails with kernel.ErrNotFound without the account.
	SignInOf(ctx context.Context, accountID string) (SavedSignIn, error)
	// SaveSignIn is refused with ProblemNoLock without a lock, and with ProblemAddress at "address"
	// for one that is not a web address. An empty password keeps the saved one.
	SaveSignIn(ctx context.Context, draft SignInOfDraft) error
	RemoveSignIn(ctx context.Context, accountID string) error
	// CopyPassword puts the password into the clipboard for 30 seconds. ProblemPasscode refuses it at
	// "passcode".
	CopyPassword(ctx context.Context, accountID, passcode string) error
}

// LockMinutes are the choices for SetLockMinutes.
func LockMinutes() []int { return []int{0, 1, 5, 15, 30, 60} }

// LocksLater reports whether CashFlux stays open for longer with the minutes to than with those from.
func LocksLater(from, to int) bool { return from != 0 && (to == 0 || to > from) }

// LockStatus is the section about the lock.
type LockStatus struct {
	On bool
	// Paused is a lock that a person has paused in an early version, whose passcode never closed what is
	// saved here. Then On is false and CashFlux asks for nothing. SetPasscode turns the lock on again.
	Paused bool
	// NeedsOld is whether SetPasscode needs the old passcode. With a paused lock that is so only when
	// sign-ins or the key of the AI service were saved under it.
	NeedsOld bool
	// ClosedSignIns and ClosedAIKey are what a paused lock has closed with a passcode that nobody has
	// typed since. PasscodeDraft.Forgot gives them up.
	ClosedSignIns, ClosedAIKey bool
	Minutes                    int
	// DeviceUnlock is whether the device's own lock opens CashFlux, CanDeviceUnlock whether it could.
	DeviceUnlock, CanDeviceUnlock bool
	// Syncing means that sync is on for a household of this device. It would stop with the lock, and SetPasscode
	// refuses a PassphraseProblem at "new", because what is on the server opens with the passcode too.
	Syncing bool
	// SignIns are the accounts that have one saved, by name.
	SignIns []SavedSignIn
	// OtherSignIns are saved for accounts that this household does not have, such as those of another
	// workspace. SignInsUnread means that nothing can be read of any.
	OtherSignIns  int
	SignInsUnread bool
}

// PasscodeDraft is a passcode as filled in on a form.
type PasscodeDraft struct {
	Old, New string
	// Forgot sets the passcode of a paused lock without the old one. ClosedSignIns and ClosedAIKey of
	// LockStatus are deleted in the same step, and nobody can bring them back. Otherwise it does nothing.
	Forgot bool
	// ForSync asks for a passcode that sync can start with, as if LockStatus.Syncing were true.
	ForSync bool
}

// SavedSignIn is how to sign in at a bank. HasPassword stands in for the password.
type SavedSignIn struct {
	AccountID, Account  string
	User, Address, Note string
	HasPassword         bool
}

// SignInOfDraft is a sign-in as filled in on a form.
type SignInOfDraft struct{ AccountID, User, Password, Address, Note string }

// The problems of the device.
const (
	ProblemPassphrase       = "settings.problem.passphrase"
	ProblemPassphraseEasy   = "settings.problem.passphraseEasy"
	ProblemSyncPasscode     = "settings.problem.syncPasscode"
	ProblemOtherPasscode    = "settings.problem.otherPasscode"
	ProblemNeedsPassphrase  = "settings.problem.needsPassphrase"
	ProblemWrongPassphrase  = "settings.problem.wrongPassphrase"
	ProblemUnknown          = "settings.problem.unknown"
	ProblemDamaged          = "settings.problem.damaged"
	ProblemNewer            = "settings.problem.newer"
	ProblemTooLarge         = "settings.problem.tooLarge" // its argument is the largest size in MB, an int
	ProblemNoRoom           = "settings.problem.noRoom"
	ProblemOpen             = "settings.problem.open"
	ProblemFileMembers      = "settings.problem.fileMembers"
	ProblemCopyMembers      = "settings.problem.copyMembers"
	ProblemSampleMembers    = "settings.problem.sampleMembers"
	ProblemOtherName        = "settings.problem.otherName"
	ProblemOff              = "settings.problem.off"
	ProblemAnswer           = "settings.problem.answer"
	ProblemNoKey            = "settings.problem.noKey"
	ProblemKeyRefused       = "settings.problem.keyRefused"
	ProblemNoServer         = "settings.problem.noServer"
	ProblemAddress          = "settings.problem.address"
	ProblemUnreachable      = "settings.problem.unreachable"
	ProblemNoRelay          = "settings.problem.noRelay"
	ProblemOwnAddress       = "settings.problem.ownAddress"
	ProblemNotServer        = "settings.problem.notServer"
	ProblemSignIn           = "settings.problem.signIn"
	ProblemTaken            = "settings.problem.taken"
	ProblemPassword         = "settings.problem.password"
	ProblemPasswordLong     = "settings.problem.passwordLong" // more than 72 bytes, and an accent or an emoji takes several
	ProblemNoLock           = "settings.problem.noLock"
	ProblemSample           = "settings.problem.sample"
	ProblemPasscode         = "settings.problem.passcode"
	ProblemWeak             = "settings.problem.weak"
	ProblemDeviceUnlock     = "settings.problem.deviceUnlock"
	ProblemNotHere          = "settings.problem.notHere" // this version of the app cannot do it yet
	ProblemWorkspaceDeleted = "settings.problem.workspaceDeleted"
)

// The problems of a server that was asked and has not answered yet, so that nobody knows whether it did what it was
// asked. Asking again does no harm.
const (
	ProblemSilentSignIn   = "settings.problem.silentSignIn"
	ProblemSilentAccount  = "settings.problem.silentAccount"
	ProblemSilentPassword = "settings.problem.silentPassword"
	ProblemSilentReset    = "settings.problem.silentReset"
	ProblemSilentStart    = "settings.problem.silentStart"
	ProblemSilentDelete   = "settings.problem.silentDelete"
	// ProblemBusy: there were too many tries, and the server takes the next one in a minute.
	ProblemBusy = "settings.problem.busy"
	// ProblemSuspended: whoever runs the server has closed the account for now.
	ProblemSuspended = "settings.problem.suspended"
	// ProblemSignedIn: somebody has signed in on this device in the meantime, such as in another tab.
	ProblemSignedIn = "settings.problem.signedIn"
	// ProblemNotKept: this device could not store the sign-in, so it was ended again.
	ProblemNotKept = "settings.problem.notKept"
	// ProblemOtherWay: the server has no names and passwords.
	ProblemOtherWay = "settings.problem.otherWay"
	// ProblemCodeRefused: the server does not know this user name with this recovery code. It does not say which.
	ProblemCodeRefused = "settings.problem.codeRefused"
	// ProblemCodeNotSaved: the recovery code would be gone, and nobody said that it is saved.
	ProblemCodeNotSaved = "settings.problem.codeNotSaved"
	// ProblemOldPassword: whoever chooses a new password has not entered the one that counts now.
	ProblemOldPassword = "settings.problem.oldPassword"
	// ProblemSignInAgain: the server does not accept the sign-in of this device any more.
	ProblemSignInAgain = "settings.problem.signInAgain"
)
