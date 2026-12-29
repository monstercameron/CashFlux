// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// View is what the person is looking at.
type View struct {
	// By is how the accounts are grouped. Empty is the way chosen last, or else the household's
	// own groups, or else ByKind.
	By Grouping
	// MemberID leaves only the accounts of one member and the shared ones.
	MemberID string
	// Search leaves only the accounts with this text in their name or bank. It looks at those that were
	// put away too, because an old account is what people search for.
	Search string
	// Archived adds the accounts that were put away.
	Archived bool
}

// Grouping is a way to put accounts together.
type Grouping string

// The ways to put accounts together.
const (
	ByKind  Grouping = "kind"
	ByBank  Grouping = "bank"
	ByGroup Grouping = "group"
)

// Page is everything the page of accounts shows. Balances are those of today: transactions with a
// later day do not count yet.
type Page struct {
	Today       time.Time
	CanEdit     bool
	CanTransfer bool
	// CanSearch is set once there are enough accounts to lose one.
	CanSearch bool
	// Accounts is how many are in use, whatever the search leaves.
	Accounts int
	// PutAway is how many are archived, whether or not Archived lists them.
	PutAway int
	// By is the grouping in effect, one of Ways.
	By Grouping
	// Ways are the groupings to choose from: ByKind, and each other one that gives at least two groups.
	Ways    []Grouping
	Members []Owner

	Opening Opening
	// Own and Owe are the accounts that Opening.Owned and Opening.Owed are made of. Like those they
	// follow neither the grouping nor the search.
	Own, Owe Shares
	// Concerns are what needs attention, worst first, three at most. Spare money is none while an account of the
	// view is overdrawn, and whoever may not edit is told of no work.
	Concerns []Concern
	// Sides are what is owned and what is owed, or a single list by bank and by group. A side
	// without accounts is left out.
	Sides []Side
	// Archived are the accounts that were put away, when the view asks for them or searches.
	Archived []Row
}

// Case says what there is to tell about the accounts in one sentence.
type Case string

// The cases, from the first that applies.
const (
	// NoAccounts: there is nothing yet.
	NoAccounts Case = ""
	// NoRates: no amount can be counted for want of an exchange rate.
	NoRates Case = "noRates"
	// OneOverdrawn: Account is overdrawn by Short, and Cash is what the others hold.
	OneOverdrawn Case = "overdrawn"
	// CashAndCards: there is Cash, and Cards is owed.
	CashAndCards Case = "cards"
	// CashOnly: there is Cash and nothing is owed on cards.
	CashOnly Case = "cash"
	// OnlyOwned: there is no cash account, and the others hold Owned.
	OnlyOwned Case = "owned"
	// OnlyOwed: there are only debts, of Owed.
	OnlyOwed Case = "owed"
)

// Opening is the answer at the top of the page. It does not follow the search.
type Opening struct {
	Case Case
	// Cash is what can be spent today, see accountkind.Spendable, and Cards what is owed on cards.
	// Accounts in LeftOut are part of no amount.
	Cash  kernel.Total
	Cards kernel.Total
	Owned kernel.Total
	Owed  kernel.Total
	// LeftOut are the names of the accounts that somebody chose not to count.
	LeftOut []string
	// Account and Short belong to OneOverdrawn.
	Account string
	Short   money.Money
	// Old of Counted balances were last checked too long ago. MostlyOld is set for more than half.
	Old       int
	Counted   int
	MostlyOld bool
	// Unknown are the names of the accounts whose balance cannot be worked out.
	Unknown []string
	// HasThings is set when a house or a vehicle is part of Owned. It is worth something, and no account holds it.
	HasThings bool
	// IncludesShared is set when a member filter is active and at least one shared account is
	// counted in the opening figure.
	IncludesShared bool
}

// HasCash reports whether there is money to spend today, as beside an account that is overdrawn.
func (o Opening) HasCash() bool { return o.Cash.Amount.IsPositive() }

// SideKind says what the accounts of a side have in common.
type SideKind string

// The sides. Everything is the only one when accounts are grouped by bank or by group.
const (
	YouOwn     SideKind = "own"
	YouOwe     SideKind = "owe"
	Everything SideKind = "all"
)

// Side is a list of groups. What an account holds today decides its side, so an overpaid card is
// owned and an overdrawn account owed. On YouOwe amounts are what is owed, so they are positive;
// elsewhere money owed is negative.
type Side struct {
	Kind SideKind
	// Total is nil when none of the amounts could be counted: a zero would say that there is nothing.
	Total  *kernel.Total
	Groups []Group
}

// Group is accounts that are listed together.
type Group struct {
	// ID is what SetFolded takes. It is empty for the accounts that are in no group of the
	// household.
	ID string
	// Kind is set when the accounts are grouped by it.
	Kind accountkind.Kind
	// Name is the name of the bank or of the household's group, or empty for the rest.
	Name string
	// OwnGroupID is the household's group to edit, if it is one.
	OwnGroupID string
	// Total is nil when none of the amounts could be counted.
	Total *kernel.Total
	// Parts are the amounts as they are held, one for each currency, the household's own first.
	Parts []money.Money
	// Folded is never set while a search is on.
	Folded bool
	Rows   []Row
}

// Row is one account in a list.
type Row struct {
	AccountID string
	Name      string
	// Type is other for one that this version does not know. The form still has the type itself.
	Type domain.AccountType
	Kind accountkind.Kind
	Bank string
	// Owner is the member it belongs to, or empty when it is shared.
	Owner string
	// Amount is nil when the balance cannot be worked out. InBase is it in the household's
	// currency, or nil when it is in that currency already or there is no rate.
	Amount *money.Money
	InBase *money.Money
	// Past is how Amount came about: one balance a week over the last half year, today's last, with
	// the sign of Amount. It is shorter for a younger account, and nil when it cannot be told.
	Past []DayBalance
	// Checked is the day somebody last said the balance is right, or zero.
	Checked time.Time
	// Old is set when that is too long ago.
	Old bool
	// LeftOut is set when somebody chose not to count it.
	LeftOut bool
	// InFavor is set when more was paid on a debt than was owed.
	InFavor bool
	// Worst is the most pressing concern about it, or empty.
	Worst ConcernKind
}

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		b, err := readPageBooks(r, s.k.Now(), s.k.Today())
		if err != nil {
			return Page{}, err
		}
		return b.page(view, s.k.Allows(kernel.EditRecords))
	})
}
