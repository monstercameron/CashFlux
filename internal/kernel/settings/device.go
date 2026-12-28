// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/unusable"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Device is what a page can do with things that are not in the household's records: files, sync, the
// lock, workspaces and the AI service.
//
// Commands that return no receipt cannot be undone with kernel.Undo. Each of them counts as a commit
// for whoever watches the kernel, so that pages read again. Either all of a command happens or
// nothing does, and after a failure the household is saved as before. Keys, passwords, passcodes and
// passphrases are never returned, logged or put into an error.
type Device interface {
	Files
	Sync
	Lock
	AI
	Workspaces
	// SetOutside switches messages outside CashFlux on or off on this device and asks the browser
	// when it has to. It returns what came of it, which is no error when the person refused.
	SetOutside(ctx context.Context, on bool) (Permission, error)
}

// LeastPassphrase is how many characters the passphrase of a backup has at least, without spaces around it.
const LeastPassphrase = 12

// Files takes the data out, in and away.
type Files interface {
	Safety(ctx context.Context) (Safety, error)
	// Backup returns one file with every workspace, its files, the look and the settings. With a
	// passphrase it is encrypted; one shorter than LeastPassphrase is refused with ProblemPassphrase at
	// "passphrase", and an empty one gives an open file. No file of CashFlux ever holds a key, a
	// password, a passcode or the sign-in to a server.
	Backup(ctx context.Context, passphrase string) (File, error)
	// Export returns the open workspace for another program or person.
	Export(ctx context.Context, kind ExportKind) (File, error)
	// Handed says that the browser took a backup. Only now it counts as the last one.
	Handed(ctx context.Context, fileID string) error
	// Read looks into a file somebody chose, without changing anything. Its first bytes decide what
	// it is, not its name. It is refused with ProblemUnknown, ProblemDamaged, ProblemNewer or
	// ProblemTooLarge, and at "passphrase" with ProblemNeedsPassphrase when it is encrypted and none
	// was given, or ProblemWrongPassphrase.
	Read(ctx context.Context, name string, data []byte, passphrase string) (Incoming, error)
	// Accept does with the file what Incoming says. Before anything is replaced a copy of each such
	// workspace is kept; without room for it, it is refused with ProblemNoRoom. The keys and sign-ins
	// of this device stay, and an address for the AI service or a server is never taken from a file.
	// It needs the right to change the household's settings, and an owner when the members or what they
	// may do would change: ProblemFileMembers. It returns the copy to go back to, or nil when nothing was
	// replaced or what was replaced was empty. An Incoming can be accepted once, and until another file is
	// read.
	Accept(ctx context.Context, incomingID string) (*Copy, error)
	// GoBack puts a copy in place of the workspace it is of, and keeps a copy of that first, which it
	// returns; that is zero when there was nothing to keep. A workspace that was removed comes back
	// beside the open one. It needs the right to change the household's settings, and an owner as in
	// Accept: ProblemCopyMembers.
	GoBack(ctx context.Context, copyID string) (Copy, error)
	// CopyFile returns a copy as a file, and RemoveCopy deletes it for good.
	CopyFile(ctx context.Context, copyID string) (File, error)
	RemoveCopy(ctx context.Context, copyID string) error
	// StartSample puts a new sample household in place of the open workspace. A copy is kept first,
	// as in Accept, and returned; it is nil when the workspace was empty. It needs the right to change
	// the household's settings, and an owner where there is one: ProblemSampleMembers.
	StartSample(ctx context.Context) (*Copy, error)
	// AskLasting asks the browser to keep the household when the device runs low on space. Some browsers ask
	// the person, others decide by themselves. It returns the answer, which can also be no.
	AskLasting(ctx context.Context) (Permission, error)
	// Checks looks for records that contradict each other. It changes nothing.
	Checks(ctx context.Context) ([]Finding, error)
	// LookForUpdate asks whether there is a newer version of the app.
	LookForUpdate(ctx context.Context) (Update, error)
	// Erase deletes everything CashFlux keeps on this device, and signs out. The copy on a server
	// stays. The page has to leave for Erased.Leave at once, where the rest is deleted.
	// ProblemOtherName refuses it at "name" unless that is Safety.Household, without regard to capitals
	// and spaces around it.
	Erase(ctx context.Context, name string) (Erased, error)
}

// Safety is the section about files.
type Safety struct {
	Today   time.Time
	CanEdit bool
	// Household is the name to type before something is deleted for good.
	Household string
	Backup    LastBackup
	// Lasting is whether the browser keeps the household when the device runs low on space. PermissionOff means
	// that nobody has asked it yet, and PermissionRefused that it did not agree. It can be asked again.
	Lasting Permission
	// Copies are those kept on this device, newest first.
	Copies []Copy
	// Findings is how many things Checks has found.
	Findings int
	// Sample: the open workspace is the sample household.
	Sample bool
	// Here is what is on this device, over all workspaces.
	Here Amounts
	// Synced: a server has a copy, which Erase leaves there.
	Synced bool
}

// LastBackup is the last file that the browser took. At is zero when there was none.
type LastBackup struct {
	At        time.Time
	Encrypted bool
}

// Amounts counts what is in a file or on the device.
type Amounts struct{ Workspaces, Accounts, Transactions, Budgets, Goals, Files int }

// Copy is a workspace as it was before something replaced or changed a lot of it.
type Copy struct {
	ID        string
	Workspace string
	At        time.Time
	Why       CopyWhy
	// Count belongs to CopyImport: how many transactions came in.
	Count int
}

// CopyWhy says what the copy was made before.
type CopyWhy string

// The reasons for a copy.
const (
	CopyImport   CopyWhy = "import"
	CopyRules    CopyWhy = "rules"
	CopyBulk     CopyWhy = "bulk"
	CopyReplace  CopyWhy = "replace"  // a file was brought in
	CopySample   CopyWhy = "sample"   // the sample household was started
	CopyBack     CopyWhy = "back"     // somebody went back to an older copy
	CopyRemoved  CopyWhy = "removed"  // the workspace was removed
	CopyConflict CopyWhy = "conflict" // this device's side of a sync conflict
	CopyServer   CopyWhy = "server"   // the server's side
	CopyJoined   CopyWhy = "joined"   // a household from the server took the place of the sample
	CopySync     CopyWhy = "sync"     // before the first combination of changes from another device of a day
	CopyReplaced CopyWhy = "replaced" // before an incoming whole copy removed or turned back entries
	// CopyDebts was made before debts got the sign every other account has, and CopyLateDebts before
	// entries that came later from another device got it.
	CopyDebts     CopyWhy = "debts"
	CopyLateDebts CopyWhy = "late-debt-entries"
)

// File is one to hand to the browser.
type File struct {
	// ID is for Handed.
	ID         string
	Name, Type string
	Data       []byte
	// Left are the names of files that are not on this device, so that they are not in it.
	Left []string
}

// ExportKind is a file for another program or person.
type ExportKind string

// The kinds of files.
const (
	ExportTransactions ExportKind = "csv"
	ExportSQLite       ExportKind = "sqlite"
	ExportJSON         ExportKind = "json"
	ExportEmergency    ExportKind = "emergency" // for somebody who has to step in
	ExportLook         ExportKind = "look"
	ExportLog          ExportKind = "log" // without names, amounts and texts of records
)

// Incoming is a file that was read and waits for a decision.
type Incoming struct {
	ID   string
	Kind IncomingKind
	// Made is the day the file was made, or zero when it does not say.
	Made time.Time
	// Compare has a line for each workspace that will be replaced, matched by its id and not by its
	// place. Added are the names of those that will be new.
	Compare []Comparison
	Added   []string
	// NeedsOwner says that accepting the file would change who may do what in a household, so it takes an
	// owner.
	NeedsOwner bool
}

// IncomingKind says what Accept will do.
type IncomingKind string

// What a file can be.
const (
	// IncomingBackup replaces the workspaces that are in the file. Others on the device stay.
	IncomingBackup IncomingKind = "backup"
	// IncomingHousehold replaces the open workspace.
	IncomingHousehold IncomingKind = "household"
	// IncomingWorkspace is added beside the others and opened.
	IncomingWorkspace IncomingKind = "workspace"
	IncomingLook      IncomingKind = "look"
	// IncomingTransactions is a list of payments, which belongs to Imports. Accept refuses it with
	// ProblemUnknown.
	IncomingTransactions IncomingKind = "transactions"
)

// Comparison is a workspace now and after the change.
type Comparison struct {
	Workspace  string
	Now, After Amounts
	// NewestNow and NewestAfter are the days of the newest transaction, or zero.
	NewestNow, NewestAfter time.Time
	// Earlier means that NewestAfter is before NewestNow.
	Earlier bool
	// Fewer is how many transactions will be missing, or zero, and FewerAccounts the same.
	Fewer, FewerAccounts int
}

// Finding is something in the records that needs a look.
type Finding struct {
	ID   string
	Kind FindingKind
	// Name is the record's name, and Count how many records are the same way.
	Name  string
	Count int
	// Href is where it can be put right.
	Href string
	// Wrong is what Unusable says about it. It is nil for other findings.
	Wrong *unusable.Thing
}

// FindingKind says what is odd about a record.
type FindingKind string

// The kinds of findings.
const (
	FindingWrong             FindingKind = "wrong"             // what is saved and cannot be right: see Wrong
	FindingNoAccount         FindingKind = "noAccount"         // transactions of an account that is gone
	FindingNoCategory        FindingKind = "noCategory"        // a category that is gone
	FindingHalf              FindingKind = "half"              // a transfer with one side
	FindingNoFile            FindingKind = "noFile"            // a file that was on this device and is lost or damaged
	FindingElsewhere         FindingKind = "elsewhere"         // files that are on another device only
	FindingNotHere           FindingKind = "notHere"           // files that are on another device or lost: nobody can tell
	FindingNoMember          FindingKind = "noMember"          // a member who is gone
	FindingUnnamed           FindingKind = "unnamed"           // a record without a name
	FindingEmptyBudget       FindingKind = "emptyBudget"       // a budget without a category
	FindingPaidTwice         FindingKind = "paidTwice"         // a recurring due date with more than one payment
	FindingTransferExtras    FindingKind = "transferExtras"    // a transfer side carrying payment details
	FindingSplitCategory     FindingKind = "splitCategory"     // a split payment carrying a category of its own
	FindingCategoryDirection FindingKind = "categoryDirection" // spending filed in an income category
	FindingMoneyBackCategory FindingKind = "moneyBackCategory" // money back filed in an income category or on non-incoming money
)

// Calm reports whether findings of this kind are only good to know: nothing is wrong, and Safety.Findings
// leaves them out.
func (k FindingKind) Calm() bool { return k == FindingElsewhere || k == FindingNotHere }

// Update is what came of looking for a newer version.
type Update struct {
	// Version is the one in use, and Newer the one that is ready, or empty.
	Version, Newer string
}

// Erased says where to go.
type Erased struct{ Leave string }

// AIMode is who answers questions.
type AIMode string

// The modes.
const (
	AIOff    AIMode = ""
	AIKey    AIMode = "key"    // a service, with the person's own key
	AIServer AIMode = "server" // the household's own server
)

// AI is the service that answers questions. What is sent is up to the assistant.
type AI interface {
	AIDevice
	// SetAILimit sets what AI may cost in a calendar month, for the household. Nil is no limit. It is
	// refused at "limit" with ProblemLimit unless it is above zero and in US dollars, and with
	// ProblemLimitTooHigh when it is more than can be counted.
	SetAILimit(ctx context.Context, limit *money.Money) (kernel.Receipt, error)
	// SetAIText saves what every answer should follow, and the facts to remember, for the household.
	// It is refused at "facts" with ProblemTooLong for a fact that is longer than its argument says,
	// and with ProblemTooMany for more facts than that.
	SetAIText(ctx context.Context, text AIText) (kernel.Receipt, error)
}

// AIDevice is what this device keeps about the service.
type AIDevice interface {
	// Service returns everything about it. A Host leaves CanEdit, Limit, Spent and Text out, because
	// they belong to the household.
	Service(ctx context.Context) (Service, error)
	// SetAIMode is refused with ProblemNoKey for AIKey without a key, and with ProblemNoServer for
	// AIServer while sync is not on. Turning AIKey on tests the key first: it goes to Service.Address,
	// and AI stays off with ProblemKeyRefused at "key" or with ProblemUnreachable. While AI is off
	// nothing here makes a request.
	SetAIMode(ctx context.Context, mode AIMode) error
	// SetKey saves a key on this device. While AI is off it is saved as Untested and sent nowhere. While
	// AI is on it is tested first, at the address in the draft and nowhere else, and is then in use. It
	// is refused with ProblemAddress at "address" unless that starts with https or is this device, with
	// ProblemNoKey at "key" without one, with ProblemKeyRefused at "key", and with ProblemUnreachable;
	// the key before it then stays. Without KeyDraft.Remember the key is gone when the app closes, and the
	// one before it is deleted from this device.
	SetKey(ctx context.Context, draft KeyDraft) error
	// RememberKey keeps the key on this device for the next time, or deletes it from there at once and
	// goes on with it until the app closes. It is refused with ProblemNoKey at "key" without one.
	RememberKey(ctx context.Context, on bool) error
	// RemoveKey forgets the key and turns AI off when it was in use.
	RemoveKey(ctx context.Context) error
	// SetModel takes one of Service.Models or the name of another, for an own service.
	SetModel(ctx context.Context, model string) error
	// SetRelay lets the app's own server pass on what goes to OpenAI, instead of asking straight from this
	// device. The server keeps nothing, and the key stays the person's own. While AI is on the key is tested
	// on the new way first. It is refused at "relay" with ProblemOwnAddress for an own service, which no
	// server passes on, and with ProblemNoRelay when there is no server that does it.
	SetRelay(ctx context.Context, on bool) error
	// SetJev lets Jev suggest categories, through the app's own server because TypeSafe takes no request
	// from a web page. Turning it on tests the key first. It is refused at "jev" with ProblemNoKey,
	// ProblemKeyRefused or ProblemNoRelay, and with ProblemUnreachable.
	SetJev(ctx context.Context, on bool) error
	// SetJevKey takes the key for Jev, for this window only. It is never saved on the device. While Jev is off it is sent nowhere. While it is on
	// the key is tested first, and the one before it stays when that fails, as with SetKey.
	SetJevKey(ctx context.Context, key string) error
	// RemoveJevKey forgets the key and turns Jev off.
	RemoveJevKey(ctx context.Context) error
	// RemoveOldWebKey deletes the key for searching the web that an earlier version kept, everywhere on
	// this device, also in workspaces that are not open and in copies. Nothing uses it any more. It is
	// refused with ProblemDamaged, and nothing is changed, when a copy that may hold it cannot be read.
	RemoveOldWebKey(ctx context.Context) error
}

// Service is the section about AI.
type Service struct {
	CanEdit bool
	Mode    AIMode
	// CanReach: this version of the app can reach an AI service. Without it AI stays off, and only
	// OldWebKey counts.
	CanReach bool
	// ServerReady: sync is on, so AIServer can be chosen.
	ServerReady bool
	// KeyEnd is the last four characters of the key, or empty without one.
	KeyEnd string
	// Remembered: the key is kept on this device, because the person asked for that. Otherwise it is gone
	// when the app closes, and AI is off the next time.
	Remembered bool
	// Untested: there is a key that no service was asked about yet.
	Untested bool
	// Forgets: the key and the other answers of this section are gone when the app closes, because this
	// version has no safe place to keep them.
	Forgets bool
	// Address is that of an own service, or empty for OpenAI.
	Address string
	Model   string
	// Models are those the service offers, as last asked. Until it was asked they are the ones that the
	// app knows of OpenAI, so that a model can be chosen first.
	Models []string
	// Relay says that the app's own server passes on what goes to OpenAI. It never does for an own service.
	Relay bool
	// Jev is the second service, which only suggests categories.
	Jev Jev
	// OldWebKey says that a key for searching the web is left from an earlier version. It is in no
	// file, and stays until RemoveOldWebKey.
	OldWebKey bool
	// Limit and Spent are of the calendar month, in US dollars.
	// SpentUnknown is how many calls this month had no known price, so Spent is only a floor.
	Limit        *money.Money
	Spent        money.Money
	SpentUnknown int
	Text         AIText
}

// Jev is what this window knows about the service that suggests categories.
type Jev struct {
	On bool
	// KeyEnd and Untested are as in Service.
	KeyEnd   string
	Untested bool
}

// KeyDraft is a key as filled in on a form. An empty Address is OpenAI.
type KeyDraft struct {
	Address, Key string
	// Remember keeps the key on this device after the app closes.
	Remember bool
}

// AIText is what the household wants the assistant to know.
type AIText struct {
	Instructions string
	// Facts are in the order they were added. Empty and repeated ones are left out.
	Facts []string
}

// Workspaces are separate books on this device.
type Workspaces interface {
	Books(ctx context.Context) (Books, error)
	// OpenBook leaves the open workspace, which is saved first, for another one.
	OpenBook(ctx context.Context, id string) error
	// AddBook makes an empty workspace and opens it. AddBook and RenameBook are refused with
	// ProblemName at "name" for an empty name or one that another workspace has, and with ProblemTooLong for
	// one of more than 100 characters.
	AddBook(ctx context.Context, id, name string) error
	RenameBook(ctx context.Context, id, name string) error
	// BookFile returns a workspace as a file that Read knows as IncomingWorkspace.
	BookFile(ctx context.Context, id string) (File, error)
	// RemoveBook deletes a workspace and keeps a copy of it, which it returns. ProblemOpen refuses it
	// for the open one, so there is always one left.
	RemoveBook(ctx context.Context, id string) (Copy, error)
	// StartWith says which workspace opens at the start. An empty id is the last one used.
	StartWith(ctx context.Context, id string) error
}

// Books is the section about workspaces.
type Books struct {
	// List has the open one first, then the others by name.
	List []Book
	// StartWith is the id of the one that opens at the start, or empty for the last one used.
	StartWith string
}

// Book is one workspace.
type Book struct {
	ID, Name string
	Open     bool
	Amounts  Amounts
}
