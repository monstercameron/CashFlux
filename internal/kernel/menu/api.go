// SPDX-License-Identifier: MIT

// Package menu holds the business logic of the menu as each member arranged it: which groups and entries are
// hidden, what stands in what order and how, what is a favourite, and the groups that somebody made. It is
// about looking only. A hidden page keeps its address, and other members keep their own menus. Each menu
// belongs to its member and travels with the household's data.
package menu

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// API is what the menu can do. Every command changes the menu of the member who is using the app, and needs
// kernel.EditOwn. A command that names a group or an entry that is not there reports kernel.ErrNotFound. What
// is so already changes nothing.
type API interface {
	// Menu returns the whole menu, hidden parts included. Groups that are favourites come first.
	Menu(ctx context.Context) (Menu, error)

	// Hide hides a group or an entry, or shows it again.
	Hide(ctx context.Context, at Place, hidden bool) (kernel.Receipt, error)
	// ShowAll shows everything in a group again, and everything in the whole menu without one.
	ShowAll(ctx context.Context, groupID string) (kernel.Receipt, error)
	// Favourite marks a group or an entry, or takes the mark away. A new one comes last among them.
	Favourite(ctx context.Context, at Place, on bool) (kernel.Receipt, error)
	// Move gives a group the place of another one, or an entry the place of another one of its group, which
	// makes room for it.
	Move(ctx context.Context, at Place, neighbourID string) (kernel.Receipt, error)
	// Arrange changes how the entries of a group stand.
	Arrange(ctx context.Context, groupID string, layout Layout) (kernel.Receipt, error)

	// AddGroup makes a group with the entries of the draft, first in the menu.
	AddGroup(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// EditGroup replaces the name, the layout and the entries of a group that somebody made. An entry that
	// stays keeps whether it is hidden.
	EditGroup(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// RemoveGroup deletes a group that somebody made. The pages in it stay where else they are.
	RemoveGroup(ctx context.Context, groupID string) (kernel.Receipt, error)
	// Reset forgets everything that was arranged, own groups included.
	Reset(ctx context.Context) (kernel.Receipt, error)
}

// Place names a group, or with Entry an entry of it.
type Place struct{ Group, Entry string }

// Layout is how the entries of a group stand.
type Layout string

// The layouts.
const (
	List  Layout = ""      // one below the other, the standard
	Tiles Layout = "tiles" // two beside each other, the sign above the name
	Signs Layout = "signs" // only the signs, in a row
)

// Layouts are the layouts to choose from.
func Layouts() []Layout { return []Layout{List, Tiles, Signs} }

// Menu is the menu of one member.
type Menu struct {
	// CanEdit is false while nobody said who is using the app.
	CanEdit bool
	Groups  []Group
	// Favourites are entries that also stand in a group, in the order they were marked.
	Favourites []Entry
	// Hidden is how many entries are not to be seen, also because their group is hidden.
	Hidden int
	// Arranged is true when anything is not as CashFlux has it.
	Arranged bool
	// Pages are those that can be put into a group, in the order CashFlux has them.
	Pages []Entry
}

// Group is a part of the menu.
type Group struct {
	ID string
	// Name is that of an own group, and empty for one of CashFlux, which the page names.
	Name string
	// Own is a group that somebody made.
	Own, Hidden, Favourite bool
	Layout                 Layout
	Entries                []Entry
}

// Entry is a page or an address in the menu.
type Entry struct {
	// ID is that of the page, or of the entry when somebody typed an address. It is unique in its group.
	ID    string
	Group string
	// Name is empty for a page of CashFlux, which the page names.
	Name string
	// Address is where it leads: a path of the app, or an address that begins with https://.
	Address string
	// Page is false for an address that somebody typed, and Made true for a page somebody made in Studio.
	Page, Made        bool
	Hidden, Favourite bool
}

// Draft is a group as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	// Name is at most 40 characters.
	Name    string
	Layout  Layout
	Entries []DraftEntry
}

// DraftEntry is a page by its ID alone, or a typed address with an ID from kernel.NewID. An address
// such as bank.com gets https:// before it.
type DraftEntry struct{ ID, Name, Address string }

// The reasons a menu cannot be so.
const (
	// ProblemName: a group or an address has no name, or another own group has it.
	ProblemName = "menu.problem.name"
	// ProblemLong: a name or an address is too long. Its argument is the most characters, an int.
	ProblemLong = "menu.problem.long"
	// ProblemAddress: it is neither a path of the app nor an address that begins with https://.
	ProblemAddress = "menu.problem.address"
	// ProblemEmpty: the group has no entries.
	ProblemEmpty = "menu.problem.empty"
	// ProblemMany: there are too many groups or entries. Its argument is the most there may be, an int.
	ProblemMany = "menu.problem.many"
	// ProblemLayout: there is no such layout.
	ProblemLayout = "menu.problem.layout"
)
