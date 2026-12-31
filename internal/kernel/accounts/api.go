// SPDX-License-Identifier: MIT

// Package accounts holds the business logic of accounts, their groups and institutions, reconciliation, transfers and balances.
package accounts

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/institution"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// API is everything a page can do with accounts.
type API interface {
	// Page returns the page of accounts.
	Page(ctx context.Context, view View) (Page, error)
	// Details returns one account with its balance of the last calendar months, or of all of them for 0.
	Details(ctx context.Context, accountID string, months int) (Details, error)
	// Checks returns the balances of all accounts in use, to go through with the banks at hand.
	Checks(ctx context.Context) (Checks, error)
	// SetFolded folds a group of the page or unfolds it.
	SetFolded(ctx context.Context, groupID string, folded bool) (kernel.Receipt, error)
	// SetGrouping keeps how the accounts are grouped for the next time.
	SetGrouping(ctx context.Context, by Grouping) (kernel.Receipt, error)

	// Form returns what the form for an account shows. An empty id is a new account.
	Form(ctx context.Context, accountID string) (Form, error)
	// PreviewEdit says how many already-booked loan months Edit would change and by how much what
	// is owed would change. It saves nothing.
	PreviewEdit(ctx context.Context, edit Edit) (EditPreview, error)
	// Add creates an account.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Edit changes an account, and corrects its balance in the same step when asked to. When a
	// loan has booked interest and the rate changes, RateKind must say whether the old rate was
	// wrong or the rate changed on RateFrom.
	Edit(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// Balance returns what an account holds today.
	Balance(ctx context.Context, accountID string) (Balance, error)
	// PreviewBalance says what SetBalance would do.
	PreviewBalance(ctx context.Context, accountID string, update BalanceUpdate) (Balance, error)
	// SetBalance makes the balance of an account on one day what the person says it was. The difference is booked as a
	// correction on that day, which replaces one of the same day. Earlier and later days that somebody named keep the
	// balance that was said, also when entries for days before them arrive later: a correction only stood in
	// for those. What is typed for the day itself after its balance was read comes on top. Only the balance of
	// today marks the account as checked today.
	SetBalance(ctx context.Context, accountID string, update BalanceUpdate) (kernel.Receipt, error)
	// RemoveValuation deletes a dated market valuation from a property, vehicle, or investment
	// account while keeping any other dated valuations intact.
	RemoveValuation(ctx context.Context, accountID string, day time.Time, stamp kernel.Stamp) (kernel.Receipt, error)

	// SetArchived puts an account away or brings it back. Its history and any default that names
	// it stay, so restoring it restores those choices.
	SetArchived(ctx context.Context, accountID string, archived bool) (kernel.Receipt, error)
	// Remove deletes an account that no transaction uses and in which nothing was sold, with everything
	// that refers to it.
	Remove(ctx context.Context, accountID string) (kernel.Receipt, error)
	// SeparateCurrencies puts the entries that are in another currency than their account, and that its balance
	// leaves out, into an account of their own for each currency. It begins with nothing, and no amount is
	// converted. Only two devices that met can leave such entries, see Concern OtherCurrency.
	SeparateCurrencies(ctx context.Context, accountID string) (kernel.Receipt, error)
	// ConfirmBalances records that the balances of the accounts are right as of now.
	ConfirmBalances(ctx context.Context, accountIDs ...string) (kernel.Receipt, error)
	// SetHouseholdDefault chooses the account new transactions start on. An empty id clears it.
	SetHouseholdDefault(ctx context.Context, accountID string) (kernel.Receipt, error)
	// SetMemberDefault does the same for the member who uses the app, ahead of the household's choice. Everybody
	// chooses for themselves only, also somebody who can only look.
	SetMemberDefault(ctx context.Context, accountID string) (kernel.Receipt, error)

	// Reconciliation compares an account with a statement. Without one it takes up the unfinished
	// reconciliation, if there is one.
	Reconciliation(ctx context.Context, accountID string, statement *Statement) (Reconciliation, error)
	// SetCleared ticks transactions as being on the statement, or takes the tick away.
	SetCleared(ctx context.Context, accountID string, cleared bool, transactionIDs ...string) (kernel.Receipt, error)
	// AdjustToStatement books the difference that is left, so that the account matches.
	AdjustToStatement(ctx context.Context, accountID string, adjustment Adjustment) (kernel.Receipt, error)
	// FinishReconciliation records that the account matches the statement, or that the person
	// accepts the difference. Balance corrections up to that day are replaced by it.
	FinishReconciliation(ctx context.Context, accountID string, finish Finish) (Finished, error)
	// KeepStatement stores a half done reconciliation for later.
	KeepStatement(ctx context.Context, accountID string, statement Statement) (kernel.Receipt, error)
	// DiscardStatement clears an unfinished statement draft while leaving all ledger entries intact.
	DiscardStatement(ctx context.Context, accountID string) (kernel.Receipt, error)
	// CancelReconciliation takes back the rows that were ticked and the adjustments that were
	// booked since the form opened.
	CancelReconciliation(ctx context.Context, accountID string, tickedIDs, bookedIDs []string) (kernel.Receipt, error)
	// ReopenReconciliation takes the last finished reconciliation back into work. day is the one
	// the person sees as the last.
	ReopenReconciliation(ctx context.Context, accountID string, day time.Time) (kernel.Receipt, error)

	// TransferForm returns what the form for a transfer shows. Both ids can be empty.
	TransferForm(ctx context.Context, fromID, toID string) (TransferForm, error)
	// PreviewTransfer says what Transfer would do.
	PreviewTransfer(ctx context.Context, t Transfer) (TransferPreview, error)
	// Transfer moves money between two accounts, books the fee, and marks the bill it pays.
	Transfer(ctx context.Context, t Transfer) (Transferred, error)

	// Sweeps returns the rules that keep an amount in an account and move the rest, with the
	// transfers they suggest today.
	Sweeps(ctx context.Context) (Sweeps, error)
	// SweepForm returns the accounts that a new rule can use.
	SweepForm(ctx context.Context) (SweepForm, error)
	// AddSweepRule creates a rule.
	AddSweepRule(ctx context.Context, draft SweepDraft) (kernel.Receipt, error)
	// RemoveSweepRule deletes a rule. What it moved before stays.
	RemoveSweepRule(ctx context.Context, ruleID string) (kernel.Receipt, error)
	// ApproveSweep makes the suggested transfer. It is refused when the rule suggests something
	// else by now. The rule then waits until its next turn.
	ApproveSweep(ctx context.Context, suggestion SweepSuggestion, description string) (Transferred, error)
	// DismissSweep makes a rule wait until its next turn without moving anything.
	DismissSweep(ctx context.Context, suggestion SweepSuggestion) (kernel.Receipt, error)
	// RunMonthlySweep moves what the account chosen in the preferences holds above the amount to
	// keep, once a month. The app calls it when it starts. When somebody took the transfer back, it
	// does nothing more in that month.
	RunMonthlySweep(ctx context.Context, description string) (AutomaticMove, error)
	// RunMonthlyRoundUp moves the spare change of last month's expenses in the same way.
	RunMonthlyRoundUp(ctx context.Context, description string) (AutomaticMove, error)

	// Documents returns the files kept with an account.
	Documents(ctx context.Context, accountID string) (Documents, error)
	// AttachDocument keeps a file with an account. When it runs out soon, a task reminds of it.
	AttachDocument(ctx context.Context, draft DocumentDraft, reminder RenewalTask) (kernel.Receipt, error)
	// RemoveDocument takes a file off an account, and deletes it when nothing else uses it.
	RemoveDocument(ctx context.Context, accountID, fileID string, reminder RenewalTask) (kernel.Receipt, error)
	// RemindOfRenewals adds a task for each document that runs out within 30 days, and completes
	// the tasks whose document was renewed. The app calls it when it starts. A task that somebody
	// undid or deleted does not come back.
	RemindOfRenewals(ctx context.Context, reminder RenewalTask) (kernel.Receipt, error)

	// DebtRepairs returns the debts that stored what is owed as a positive number (#530): what was
	// changed on each, and which ones need an answer first.
	DebtRepairs(ctx context.Context, query DebtQuery) (DebtRepairs, error)
	// RepairDebt gives such a debt the sign every other account has, with all its entries at once. The
	// app calls it when it starts and after records came in from elsewhere, and a page when a person
	// has chosen how to read the entries in question. A balance that was checked and an agreement with
	// a statement stay as they are, or nothing is changed. Once it is undone, only a person can ask for it
	// again (DebtLeft).
	RepairDebt(ctx context.Context, accountID string, repair DebtRepair) (kernel.Receipt, error)

	// Groups returns the household's own groups in its order, also one that holds nothing or only archived
	// accounts, which Page has nothing to list for.
	Groups(ctx context.Context) (Groups, error)
	// GroupForm returns what the form for a group shows. An empty id is a new group.
	GroupForm(ctx context.Context, groupID string) (GroupForm, error)
	// AddGroup creates a group at the end of the list. Its accounts leave their previous groups.
	AddGroup(ctx context.Context, draft GroupDraft) (kernel.Receipt, error)
	// EditGroup changes a group's name and accounts. Archived accounts stay in it.
	EditGroup(ctx context.Context, edit GroupEdit) (kernel.Receipt, error)
	// RemoveGroup deletes a group. Its accounts stay, without a group.
	RemoveGroup(ctx context.Context, groupID string) (kernel.Receipt, error)

	// Institutions returns the directory in the order of its names, with those that accounts only have the name of.
	Institutions(ctx context.Context) (Institutions, error)
	// AddInstitution creates an institution. Accounts that have only its name are held there from then on.
	AddInstitution(ctx context.Context, draft InstitutionDraft) (kernel.Receipt, error)
	// EditInstitution replaces an institution's details.
	EditInstitution(ctx context.Context, edit InstitutionEdit) (kernel.Receipt, error)
	// RemoveInstitution deletes an institution. Its accounts keep the name as text.
	RemoveInstitution(ctx context.Context, institutionID string) (kernel.Receipt, error)

	// BillMoveForm returns pre-filled defaults for moving a legacy bill (utilities) account to Bills & recurring.
	BillMoveForm(ctx context.Context, accountID string) (BillMoveForm, error)
	// MoveToBills creates a recurring bill from a legacy utilities account and archives the old account
	// in one undoable step, keeping all historical transactions in Transactions and Reports.
	MoveToBills(ctx context.Context, move BillMove) (MovedToBill, error)
}

// GroupDraft is a new group as filled in on a form.
type GroupDraft struct {
	// ID comes from kernel.NewID when the form opens.
	ID   string
	Name string
	// AccountIDs are the accounts chosen, in the order to show them.
	AccountIDs []string
}

// GroupEdit is a changed group. Stamp is the one the form was opened with.
type GroupEdit struct {
	GroupDraft
	Stamp kernel.Stamp
}

// Groups are the groups that a household made for its accounts.
type Groups struct {
	Rows    []GroupRow
	CanEdit bool
}

// GroupRow is one group and how many accounts are in it. Archived are those of them that are not in use.
type GroupRow struct {
	ID, Name           string
	Accounts, Archived int
}

// GroupForm is a group with the accounts it could hold.
type GroupForm struct {
	// GroupEdit names only accounts of Choices. Archived ones stay in the group, see EditGroup.
	GroupEdit
	// Archived counts the accounts of the group that are not among the choices, because they are archived.
	Archived int
	// Choices are the active accounts, by name.
	Choices []GroupChoice
	CanEdit bool
}

// GroupChoice is one account a group can hold.
type GroupChoice struct {
	AccountID string
	Name      string
	// OtherGroup is the name of the group the account would leave, or "".
	OtherGroup string
}

// InstitutionDraft is a new institution as filled in on a form.
type InstitutionDraft struct {
	// ID comes from kernel.NewID when the form opens.
	ID   string
	Name string
	// Color is #rgb or #rrggbb, or empty for the standard colour.
	Color        string
	SupportPhone string
	SupportURL   string
	Note         string
	// Known is the name that accounts have the institution under, when it was only a name until now.
	Known string
}

// Site is the website as a link, or nil. A record from elsewhere can hold any text there, and nothing but a website may
// become a link.
func (d InstitutionDraft) Site() *url.URL {
	text, err := institution.NormalizeURL(d.SupportURL)
	if err != nil || text == "" {
		return nil
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text // people leave out the scheme
	}
	site, err := url.Parse(text)
	if err != nil {
		return nil
	}
	return site
}

// InstitutionEdit is a changed institution. Stamp is the one the form was opened with.
type InstitutionEdit struct {
	InstitutionDraft
	Stamp kernel.Stamp
}

// Institutions is the directory.
type Institutions struct {
	Rows    []InstitutionRow
	CanEdit bool
}

// InstitutionRow is one institution and how many accounts are held there. Archived are those of them that are
// not in use. One that accounts only have the name of has no ID: AddInstitution makes a record of it.
type InstitutionRow struct {
	InstitutionEdit
	// Key tells the rows apart.
	Key                string
	Accounts, Archived int
}

// The problems commands report.
const (
	ProblemHasTransactions  = "accounts.problem.hasTransactions"
	ProblemHasSales         = "accounts.problem.hasSales" // investments that were sold in it
	ProblemDefaultArchived  = "accounts.problem.defaultArchived"
	ProblemGroupName        = "accounts.problem.groupName"
	ProblemInstitutionName  = "accounts.problem.institutionName"
	ProblemInstitutionColor = "accounts.problem.institutionColor"
	ProblemInstitutionSite  = "accounts.problem.institutionSite"

	// What can be wrong with a field of the account form. ProblemRange has the lowest and the
	// highest value as arguments, ProblemShares the total, ProblemHandleTaken the other account
	// and ProblemCustom the label of the field.
	ProblemMissing     = "accounts.problem.missing"
	ProblemUnusable    = "accounts.problem.unusable"
	ProblemTooLarge    = "accounts.problem.tooLarge"
	ProblemRange       = "accounts.problem.range"
	ProblemDayOfMonth  = "accounts.problem.dayOfMonth" // a payment or statement day; an empty one is none
	ProblemNegative    = "accounts.problem.negative"
	ProblemDebtSign    = "accounts.problem.debtSign" // a minus sign typed on a debt balance form that already asks "You owe" / "In your favor"
	ProblemShares      = "accounts.problem.shares"
	ProblemHandleTaken = "accounts.problem.handleTaken"
	ProblemNameTaken   = "accounts.problem.nameTaken" // the same without a formula name; its argument is the other account
	ProblemCustom      = "accounts.problem.custom"
	ProblemBankGone    = "accounts.problem.bankGone" // the institution was deleted while the form was open
	// ProblemRateKind means booked interest exists and the rate changed without saying whether the
	// old rate was wrong or the rate changed on a day.
	ProblemRateKind = "accounts.problem.rateKind"

	ProblemCurrencyFixed = "accounts.problem.currencyFixed"
	ProblemKindFixed     = "accounts.problem.kindFixed"
	ProblemTaxKindFixed  = "accounts.problem.taxKindFixed"
	ProblemArchived      = "accounts.problem.archived"
	ProblemFutureBalance = "accounts.problem.futureBalance"
	// ProblemOpening is for an account with a starting balance beyond every sum or in another currency, which only damage can leave. Its
	// argument is the account.
	ProblemOpening = "accounts.problem.opening"
	// ProblemMeanwhile is for a form whose balance is another one by now, which is its argument. What was typed can
	// be saved over it. Owed and Favor word a debt balance without a minus sign.
	ProblemMeanwhile      = "accounts.problem.meanwhile"
	ProblemMeanwhileOwed  = "accounts.problem.meanwhileOwed"
	ProblemMeanwhileFavor = "accounts.problem.meanwhileFavor"

	// ProblemNotOnStatement has the description of the transaction as its argument,
	// ProblemDifference the money that is unexplained.
	ProblemNotOnStatement = "accounts.problem.notOnStatement"
	ProblemDifference     = "accounts.problem.difference"

	// ProblemNoCash has the name of an account as its argument, ProblemNoRate the two currencies.
	ProblemSameAccount = "accounts.problem.sameAccount"
	ProblemNoCash      = "accounts.problem.noCash"
	ProblemNoRate      = "accounts.problem.noRate"
	ProblemNotPositive = "accounts.problem.notPositive"

	ProblemAccountGone     = "accounts.problem.accountGone"
	ProblemNotSpendable    = "accounts.problem.notSpendable"
	ProblemOtherCurrency   = "accounts.problem.otherCurrency"
	ProblemBalanceUnknown  = "accounts.problem.balanceUnknown"
	ProblemReservedUnknown = "accounts.problem.reservedUnknown"
	// ProblemComingRate means that the account still has to pay something in currencies without an exchange rate.
	// Its arguments are the name of the account and the currencies.
	ProblemComingRate = "accounts.problem.comingRate"

	ProblemAutomaticAccount = "accounts.problem.automaticAccount"
	ProblemAutomaticRate    = "accounts.problem.automaticRate"

	// ProblemDebtUnclear means that a person has to choose a reading first, ProblemDebtChecked that
	// the reading they chose would change a balance that was checked. ProblemDebtCurrency says that an
	// entry is not in the currency of the debt. ProblemDebtStatement has the name of the debt and the
	// day of a statement: no reading keeps the match with it, so that match has to be undone first,
	// and with it any later one. ProblemDebtUnsynced is why a debt waits for other devices.
	ProblemDebtUnclear   = "accounts.problem.debtUnclear"
	ProblemDebtUnsynced  = "accounts.problem.debtUnsynced"
	ProblemDebtChecked   = "accounts.problem.debtChecked"
	ProblemDebtRange     = "accounts.problem.debtRange"
	ProblemDebtCurrency  = "accounts.problem.debtCurrency"
	ProblemDebtStatement = "accounts.problem.debtStatement"
	ProblemNoCopy        = "accounts.problem.noCopy"
	// ProblemDebtMove refuses to take an entry off a debt that still waits for its conversion. Its
	// argument is the name of the debt.
	// ProblemDebtRestore refuses to undo what was done before the conversion of the debt it names.
	ProblemDebtMove    = "accounts.problem.debtMove"
	ProblemDebtRestore = "accounts.problem.debtRestore"

	// ProblemFileTooLarge has the largest size in megabytes as its argument.
	ProblemFileEmpty    = "accounts.problem.fileEmpty"
	ProblemFileTooLarge = "accounts.problem.fileTooLarge"
	ProblemFileUnnamed  = "accounts.problem.fileUnnamed"
	ProblemFileType     = "accounts.problem.fileType"
	ProblemFileNoRoom   = "accounts.problem.fileNoRoom"

	// Problems when moving a legacy utilities account to Bills & recurring.
	ProblemNotBill      = "accounts.problem.notBill"
	ProblemBillName     = "accounts.problem.billName"
	ProblemBillAmount   = "accounts.problem.billAmount"
	ProblemBillCadence  = "accounts.problem.billCadence"
	ProblemBillDue      = "accounts.problem.billDue"
	ProblemBillAccount  = "accounts.problem.billAccount"
	ProblemBillCategory = "accounts.problem.billCategory"
)
