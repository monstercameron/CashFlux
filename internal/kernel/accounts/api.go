// SPDX-License-Identifier: MIT

// Package accounts holds the business logic of accounts, their groups and institutions, reconciliation, transfers and balances.
package accounts

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// API is everything a page can do with accounts.
type API interface {
	// SetArchived puts an account away or brings it back. Its history and any default that names
	// it stay, so restoring it restores those choices.
	SetArchived(ctx context.Context, accountID string, archived bool) (kernel.Receipt, error)
	// Remove deletes an account that no transaction uses, with everything that refers to it.
	Remove(ctx context.Context, accountID string) (kernel.Receipt, error)
	// ConfirmBalances records that the balances of the accounts are right as of now.
	ConfirmBalances(ctx context.Context, accountIDs ...string) (kernel.Receipt, error)
	// SetHouseholdDefault chooses the account new transactions start on. An empty id clears it.
	SetHouseholdDefault(ctx context.Context, accountID string) (kernel.Receipt, error)
	// SetMemberDefault does the same for one member, ahead of the household's choice.
	SetMemberDefault(ctx context.Context, memberID, accountID string) (MemberDefault, error)

	// GroupForm returns what the form for a group shows. An empty id is a new group.
	GroupForm(ctx context.Context, groupID string) (GroupForm, error)
	// AddGroup creates a group at the end of the list. Its accounts leave their previous groups.
	AddGroup(ctx context.Context, draft GroupDraft) (kernel.Receipt, error)
	// EditGroup changes a group's name and accounts. Archived accounts stay in it.
	EditGroup(ctx context.Context, edit GroupEdit) (kernel.Receipt, error)
	// RemoveGroup deletes a group. Its accounts stay, without a group.
	RemoveGroup(ctx context.Context, groupID string) (kernel.Receipt, error)

	// Institutions returns the directory in the order of its names.
	Institutions(ctx context.Context) (Institutions, error)
	// AddInstitution creates an institution.
	AddInstitution(ctx context.Context, draft InstitutionDraft) (kernel.Receipt, error)
	// EditInstitution replaces an institution's details.
	EditInstitution(ctx context.Context, edit InstitutionEdit) (kernel.Receipt, error)
	// RemoveInstitution deletes an institution and takes it off its accounts.
	RemoveInstitution(ctx context.Context, institutionID string) (kernel.Receipt, error)
}

// MemberDefault is the outcome of choosing a member's default account.
type MemberDefault struct {
	kernel.Receipt
	// Member is the member's name.
	Member string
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

// GroupForm is a group with the accounts it could hold.
type GroupForm struct {
	GroupEdit
	// Choices are the active accounts, by name.
	Choices []GroupChoice
	CanEdit bool
}

// GroupChoice is one account a group can hold.
type GroupChoice struct {
	AccountID string
	Name      string
	Type      domain.AccountType
	Included  bool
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

// InstitutionRow is one institution and how many accounts are held there.
type InstitutionRow struct {
	InstitutionEdit
	// Swatch is the colour to draw, which is the standard one when none is chosen.
	Swatch   string
	Accounts int
}

// The problems commands report.
const (
	ProblemHasTransactions  = "accounts.problem.hasTransactions"
	ProblemDefaultArchived  = "accounts.problem.defaultArchived"
	ProblemGroupName        = "accounts.problem.groupName"
	ProblemInstitutionName  = "accounts.problem.institutionName"
	ProblemInstitutionColor = "accounts.problem.institutionColor"
)
