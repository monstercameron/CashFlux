// SPDX-License-Identifier: MIT

// Package artifacts holds the business logic of the files a household keeps: receipts, contracts,
// photos and statements.
//
// These sentences hold for the whole package:
//
//   - A file is a record in the dataset and its contents, which stay on the device in kernel.Files.
//     The record can therefore be here while the contents are missing or damaged.
//   - A file is used by the transactions, accounts, goals, custom pages, tiles and imports that name it.
//     fileuse.Of lists these uses for every query and command, and for accounts too.
//   - A member sees a file when they may see at least one record that uses it, or when nothing uses
//     it. To anybody else it does not exist: it is in no list, count or size, and asking for it
//     fails with kernel.ErrNotFound.
//   - Sizes are measured from the contents. A file whose contents are missing counts with zero bytes.
//   - Whether contents are damaged shows only when they are read. Page returns the list without
//     reading file contents; asking for ShowBroken checks unread files up to 16 MB at a time, and
//     File and Contents read the one they are about. Until then they count as being here.
//   - An amount is the transaction's own, negative when money left the account, in the currency of
//     its account. Nothing is converted or added up here, so no exchange rate is needed.
//   - Days are midnight of the household's calendar.
//
// A command needs a member who may edit and is refused with kernel.ErrForbidden otherwise. It fails
// with kernel.ErrNotFound when a record is gone. A command on several files does all of them or none.
package artifacts

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// MaxBytes is the size of the largest file that can be added, and MaxAgain that of the largest one that
// Restore takes, because earlier versions took larger ones. A MB is 1,000,000 bytes.
const (
	MaxBytes = docfile.MaxBytes
	MaxAgain = docfile.MaxAgain
)

// API is everything a page can do with files.
type API interface {
	// Page returns the files of a view and what there is to say about all of them.
	Page(ctx context.Context, view View) (Page, error)
	// File returns everything about one file, whether or not its contents can be read.
	File(ctx context.Context, fileID string) (File, error)
	// Contents returns what is in a file, to show or to download it. When the contents are missing
	// or damaged it fails with a kernel.InvalidError that holds ProblemMissing or ProblemDamaged.
	Contents(ctx context.Context, fileID string) (Contents, error)
	// Targets returns what a file can be attached to and is not attached to yet. Without a file id it
	// returns everything that files can be attached to.
	Targets(ctx context.Context, fileID string) (Targets, error)

	// Add keeps a new file. The contents are written first and the record second, so that no record
	// is ever without its contents; when the record is refused, the contents stay until the next
	// kernel.TidyFiles. The name of the file without its ending becomes its name. The same id with the
	// same contents again changes nothing, so it is safe to repeat after a failure; with other contents
	// it fails with kernel.ErrExists. The upload is refused with ProblemEmpty, ProblemTooLarge,
	// ProblemUnnamed, ProblemType, ProblemNoRoom or ProblemNoRoomFor.
	//
	// With Draft.For it attaches the file as Attach does, in the same command: one Undo takes back
	// both, and when the target is refused, there is no new file either.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Restore puts contents back under a file whose contents are missing or damaged. Name, day and
	// uses stay. It is refused as Add is, only that a file may be as large as
	// MaxAgain, and with ProblemNotBroken when the contents are fine. When
	// they are known to be others than before, it still works and NoticeDiffers says so. There is no
	// undo, because there is nothing to go back to. When they are the same as before, the receipt has
	// no changes, and a page has to read the file again by itself.
	Restore(ctx context.Context, fileID string, upload Upload) (kernel.Receipt, error)
	// Rename changes the name a person sees. The name of the file for downloading stays. Spaces at
	// both ends are cut off; an empty name is refused with ProblemName. It fails with
	// kernel.ErrConflict when the file changed since the stamp was read.
	Rename(ctx context.Context, fileID, name string, stamp kernel.Stamp) (kernel.Receipt, error)
	// Attach says that a file belongs to a transaction or an account. Twice the same is no error.
	// Any other kind of target is refused with ProblemTarget.
	Attach(ctx context.Context, fileID string, to Target) (kernel.Receipt, error)
	// AttachAll attaches several files to one target, with one receipt to undo. Those that belong to it
	// already stay as they are. When one of the files is gone, none is attached.
	AttachAll(ctx context.Context, fileIDs []string, to Target) (kernel.Receipt, error)
	// Detach takes a file off a transaction or an account; the file stays. When it is not attached,
	// nothing changes. Any other kind of target is refused with ProblemTarget.
	Detach(ctx context.Context, fileID string, from Target) (kernel.Receipt, error)
	// Remove deletes files that nothing uses. When one of them is used, none goes, and the refusal is
	// ProblemInUse or ProblemInUseHidden. Undo brings the files back with their contents: those stay
	// on the device until Undo is no longer possible.
	Remove(ctx context.Context, fileIDs []string) (kernel.Receipt, error)
	// RemoveUsed takes a file off every transaction, account and goal that uses it and deletes it, in
	// one commit. known are the uses the person was shown; when the file has another one by now, it
	// fails with kernel.ErrConflict. When something else uses the file too, or something the member may
	// not see, it is refused with a problem of Remove. Undo brings back the file, its contents and all
	// its uses.
	RemoveUsed(ctx context.Context, fileID string, known []Target) (kernel.Receipt, error)

	// The three below are about contents on this device that belong to nothing: no file of the
	// household, no record that uses one, no change that can still be undone, and nothing else that
	// is saved on the device. Earlier versions left such contents behind. CashFlux never deletes them
	// by itself. All three need a member who may edit. When it cannot be told what is still needed,
	// they are refused with ProblemUnsure.

	// Stray lists them, the largest first. It reads everything that is saved on the device, so ask for
	// it only when a person wants to know.
	Stray(ctx context.Context) ([]Stray, error)
	// StrayContents returns what is in one of them, or fails with kernel.ErrNotFound when it is none.
	StrayContents(ctx context.Context, fileID string) (Contents, error)
	// DropStray deletes them as they were listed, all or none. There is no undo. It fails with
	// kernel.ErrConflict when one of them belongs to something by now, and with
	// kernel.ErrOpenElsewhere while CashFlux is open in another window.
	DropStray(ctx context.Context, files []Stray) error
}

// View says which files to show. The zero value is all of them, newest first.
type View struct {
	// Search looks in the name, the name of the file, and the names of the records that use it that
	// the member may see. Every word has to be found somewhere. Capitals and accents do not matter.
	Search string
	Show   Show
	// Kind leaves only files of that kind. Empty, or a kind that does not exist, is all of them.
	Kind Kind
	Sort Sort
	// Limit is how many files to return at most, over all groups. Zero means 20.
	Limit int
}

// Show narrows the files down. An unknown value counts as ShowAll.
type Show string

// The choices of Show. The first five need at least one use of that kind.
const (
	ShowAll          Show = ""
	ShowTransactions Show = "transaction"
	ShowAccounts     Show = "account"
	ShowGoals        Show = "goal"
	// ShowPages is for the household's own pages and for tiles.
	ShowPages   Show = "page"
	ShowImports Show = "import"
	// ShowUnused is the files that nothing uses, not even a record the member may not see.
	ShowUnused Show = "nothing"
	// ShowBroken is the files whose contents are missing or damaged.
	ShowBroken Show = "broken"
	// ShowElsewhere is the files that are Elsewhere or NotHere.
	ShowElsewhere Show = "elsewhere"
)

// Sort is the order of the files. An unknown value counts as SortNewest. Files that are equal stand
// in the order of their names and then their ids.
type Sort string

// The orders.
const (
	// SortNewest starts with the file added last, in one group for each month.
	SortNewest Sort = ""
	// SortName goes by name, without regard to capitals.
	SortName Sort = "name"
	// SortSize starts with the largest file.
	SortSize Sort = "size"
)

// Page is what the page shows.
type Page struct {
	// Today is the household's day.
	Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// Opening and Alerts are about all files, whatever the view.
	Opening Opening
	// Alerts are what needs attention, worst first, at most one of each kind.
	Alerts []Alert
	// Groups hold the files of the view, up to its limit. A group without files is left out.
	Groups []Group
	// IDs are all files that match the view, in its order, also those beyond the limit.
	IDs []string
	// Found is how many files match, Left how many of them are beyond the limit.
	Found, Left int
	Space       Space
}

// Opening is what to say first.
type Opening struct {
	Files int
	// Broken is how many of them are missing or damaged. It is zero when Closed.
	Broken int
	// Elsewhere is how many are on another device only, and NotHere how many are on another device or
	// lost, when nobody can tell which. Nothing is wrong with them as far as the app knows, so there is no
	// Alert about them. Both are zero when Closed.
	Elsewhere, NotHere int
	// Bytes is the size of the files alone, not of the rest of CashFlux.
	Bytes int64
	// Unused is how many files nothing uses, the same ones as ShowUnused, and UnusedBytes their size.
	Unused      int
	UnusedBytes int64
	// Closed means that the browser gives no access to contents, so nobody knows which files can be
	// opened. Every State is then Unknown, all sizes are those in the records, and files can be
	// neither added nor read.
	Closed bool
}

// Alert is one thing that needs attention.
type Alert struct {
	Kind AlertKind
	// Count is how many files it is about, and zero for AlertFull. FileID and Name are set when it
	// is about exactly one.
	Count        int
	FileID, Name string
}

// AlertKind says what is wrong.
type AlertKind string

// The kinds of alerts, worst first. A household with both missing and damaged files gets one
// AlertMissing for all of them; AlertDamaged comes when all broken files are damaged.
const (
	AlertMissing AlertKind = "missing"
	AlertDamaged AlertKind = "damaged"
	// AlertFull comes with Space.Nearly.
	AlertFull AlertKind = "full"
)

// Group is files under one heading.
type Group struct {
	// Month is the first day of the month in which the files were added. It is zero for the one
	// group of SortName and SortSize, and for the last group of SortNewest when it holds files
	// without a day.
	Month time.Time
	// Count is how many files of the view belong to the group, also those beyond the limit.
	Count int
	Rows  []Row
}

// Row is one file.
type Row struct {
	ID string
	// Name is empty when the file never had one.
	Name  string
	Kind  Kind
	State State
	Bytes int64
	// Added is the day the file was added, or zero for an old file without one.
	Added time.Time
	// Use is the first of the file's uses, in the order of File.Uses, and MoreUses how many others
	// there are that the member may see. Use is nil when there is none to see.
	Use      *Use
	MoreUses int
	// Until is the day the paper runs out: the earliest day of its uses that is today or later, else
	// the latest that is over, or zero without one. It is still good on that day.
	Until time.Time
	// Soon means that Until is today or at most 30 days away, Over that it is before today.
	Soon, Over bool
	// CanRemove means that nothing uses the file and the member may edit.
	CanRemove bool
}

// Kind says what sort of file it is, judged by its contents when it is added.
type Kind string

// The kinds of files.
const (
	Picture Kind = "picture"
	PDF     Kind = "pdf"
	// Sheet is a table of comma-separated values.
	Sheet Kind = "table"
	Other Kind = "other"
)

// State says whether the contents can be opened on this device.
type State string

// The states of a file.
const (
	Here State = "here"
	// Missing means that the contents were on this device and are gone.
	Missing State = "missing"
	// Elsewhere means that the record came by sync and the contents never did, because sync does not
	// carry them. They are on the device where the file was added.
	Elsewhere State = "elsewhere"
	// NotHere means that the contents are not here, and nobody can tell whether they are on another device
	// or lost.
	NotHere State = "notHere"
	// Damaged means that the contents are there and are not what was kept.
	Damaged State = "damaged"
	// Unknown is every file's state while Opening.Closed.
	Unknown State = "unknown"
)

// Target is a record that uses a file.
type Target struct {
	Kind     UseKind
	RecordID string
}

// UseKind is the kind of record that uses a file.
type UseKind string

// The kinds of uses, in the order in which a file lists them.
const (
	ForTransaction UseKind = "transaction"
	ForAccount     UseKind = "account"
	ForGoal        UseKind = "goal"
	ForPage        UseKind = "page"
	// ForTile is a picture or a table made in Studio that stands on Home or on no page.
	ForTile   UseKind = "tile"
	ForImport UseKind = "import"
)

// Use is one record that uses a file.
type Use struct {
	Target
	// Name is the payee of a transaction, or its description without one; the name of an account,
	// goal or page; the title of a tile; and empty for an import. Slug is the address of a page, and empty otherwise.
	Name, Slug string
	// Account is the name of the transaction's account, and empty otherwise.
	Account string
	// Amount is set for a transaction.
	Amount *money.Money
	// Day is the day of the transaction, the day of the import, or the day the file was filed with
	// the account. It is zero for goals and pages.
	Day time.Time
	// Until is the day the paper runs out, as set with the account, or zero.
	Until time.Time
	// CanDetach means that Detach takes it off: a transaction or an account, for a member who may
	// edit.
	CanDetach bool
}

// File is everything about one file.
type File struct {
	Row
	Stamp kernel.Stamp
	// Uses are the records that use it and that the member may see: transactions, accounts, goals,
	// pages, tiles, imports, and among the same kind the latest day first, then by name.
	Uses []Use
	// HiddenUses is how many more there are that the member may not see. Such a file cannot be
	// deleted.
	HiddenUses int
	// CanRemoveUsed means that the member may edit and that RemoveUsed can take the file off everything
	// that uses it: only transactions, accounts and goals do, and the member sees all of them. It is
	// false for a file that nothing uses.
	CanRemoveUsed bool
	// FileName is the name for downloading, always with an ending.
	FileName string
	// Table is set for a table whose contents can be read.
	Table *Table
	// CanImport means that Imports can read transactions from it: a table or a PDF that can be
	// opened and was not imported yet, for a member who may edit.
	CanImport bool
}

// Table is the beginning of a table.
type Table struct {
	// Columns are the headings, from the first line of the file.
	Columns []string
	// Rows are the first 50 lines after the headings, each as long as Columns.
	Rows [][]string
	// Count is how many lines there are after the headings.
	Count int
}

// Contents is what is in a file.
type Contents struct {
	// Name is File.FileName.
	//
	// MIME is application/octet-stream for a type that is not taken any more. Only a picture that is an
	// SVG drawing keeps image/svg+xml: earlier versions took those. It may be shown with design.FileView
	// and downloaded, and never be opened as a page.
	Name, MIME string
	Data       []byte
	// CanShow reports whether the contents may be shown inline as a picture.
	CanShow bool
}

// Stray is contents that belong to nothing.
type Stray struct {
	ID string
	// Kind is empty when State is not Here. State is Unknown for large contents that were not read.
	Kind  Kind
	State State
	Bytes int64
	// Stored is when they were kept, or zero for contents of an earlier version.
	Stored time.Time
}

// Targets is what a file can be attached to.
type Targets struct {
	// Transactions are those of the last twelve months, today included, newest first. Transactions
	// dated later are included too. Of a transfer only the side that money leaves is offered.
	Transactions []Choice
	// Accounts are those not archived, by name.
	Accounts []Choice
}

// Choice is one record to attach a file to.
type Choice struct {
	ID string
	// Name as in Use.
	Name string
	// Amount and Day are set for a transaction.
	Amount *money.Money
	Day    time.Time
}

// Upload is a file as the browser hands it over.
type Upload struct {
	Name, MIME string
	Data       []byte
}

// Draft is a new file.
type Draft struct {
	// FileID comes from kernel.NewID when the person picks the file.
	FileID string
	Upload
	// For is the transaction or the account that the file belongs to from the start. It may be empty.
	For Target
}

// Space is how much room there is. The browser shares it among everything CashFlux keeps on this
// device, in all workspaces.
type Space struct {
	// Used and Allowed are what the browser says. Both are zero when it does not say.
	Used, Allowed int64
	// Percent is Used of Allowed, from 0 to 100, rounded down, and at least 1 when anything is used.
	Percent int
	// Nearly means that Used is at least 90 percent of Allowed.
	Nearly bool
	// MayVanish means that the browser did not promise to keep the files when the device gets full.
	MayVanish bool
	// Kinds are the kinds that have files, the largest first and those of the same size in the order of
	// the constants. Their bytes add up to Opening.Bytes and their files to Opening.Files.
	Kinds []KindSpace
}

// KindSpace is what the files of one kind take up.
type KindSpace struct {
	Kind  Kind
	Files int
	Bytes int64
}

// The problems commands report. The first five are about an upload.
const (
	ProblemEmpty = "artifacts.problem.empty"
	// ProblemTooLarge means more than MaxBytes.
	ProblemTooLarge = "artifacts.problem.tooLarge"
	ProblemUnnamed  = "artifacts.problem.unnamed"
	// ProblemType means a type that could run as a page, such as HTML or SVG, or contents that are
	// not what the type says.
	ProblemType = "artifacts.problem.type"
	// ProblemNoRoom means that the device is full. What was there stays. ProblemNoRoomFor has as its
	// argument how many megabytes more are needed, rounded up.
	ProblemNoRoom    = "artifacts.problem.noRoom"
	ProblemNoRoomFor = "artifacts.problem.noRoomFor"

	ProblemName      = "artifacts.problem.name"
	ProblemTarget    = "artifacts.problem.target"
	ProblemMissing   = "artifacts.problem.missing"
	ProblemDamaged   = "artifacts.problem.damaged"
	ProblemNotBroken = "artifacts.problem.notBroken"
	// ProblemInUse has the name of the first file that is used and the name of its first use as
	// arguments. The other two have only the name of the file: the use has no name, such as an import,
	// or the member may see none of the records that use the file.
	ProblemInUse        = "artifacts.problem.inUse"
	ProblemInUseUnnamed = "artifacts.problem.inUseUnnamed"
	ProblemInUseHidden  = "artifacts.problem.inUseHidden"

	// ProblemUnsure means that a place that can name files could not be read, so nobody knows whether
	// stored contents are still needed.
	ProblemUnsure       = "artifacts.problem.unsure"
	ProblemStrayDamaged = "artifacts.problem.strayDamaged"

	// NoticeDiffers says that the contents put back are not the ones from before.
	NoticeDiffers = "artifacts.notice.differs"

	// FinalRestore says why Restore has no undo.
	FinalRestore = "artifacts.final.restore"
)
