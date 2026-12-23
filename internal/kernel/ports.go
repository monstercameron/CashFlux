// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Version identifies a state of the dataset. Every write moves it forward, whoever made it.
type Version uint64

// Record is one stored record in its JSON form.
type Record struct {
	ID   string
	Data json.RawMessage
}

// Change is one record's exact transition. A nil Before means it is created, a nil After deleted.
type Change struct {
	Table  string
	ID     string
	Before json.RawMessage
	After  json.RawMessage
}

// Storage holds the dataset. Implementations must be safe for concurrent use.
type Storage interface {
	// Version returns the current version.
	Version(ctx context.Context) (Version, error)
	// List returns a table's records ordered by id. It fails with ErrStale unless the dataset is
	// still at the given version.
	List(ctx context.Context, at Version, table string) ([]Record, error)
	// Get returns one record's data, nil when it does not exist, under the same condition.
	Get(ctx context.Context, at Version, table, id string) (json.RawMessage, error)
	// Commit applies every change or none, and only while the dataset is still at base; otherwise
	// it fails with ErrStale. It returns the version after the write.
	Commit(ctx context.Context, base Version, changes []Change) (Version, error)
}

// Clock tells the time in the household's time zone.
type Clock interface {
	Now() time.Time
}

// Actor is the member using the app.
type Actor struct {
	MemberID string
	Role     domain.MemberRole
	// Unread means that who is using the app could not be read. Nothing may be changed then, whatever
	// the Role.
	Unread bool
}

// may reports whether the member may run commands with the given needs.
func (a Actor) may(needs Access) bool { return !a.Unread && needs.permits(a.Role) }

// Refusal is why the member may not change something: ErrUnread or ErrForbidden.
func (a Actor) Refusal() error {
	if a.Unread {
		return ErrUnread
	}
	return ErrForbidden
}

// Identity says who is using the app right now.
type Identity interface {
	Actor() Actor
}

// Observer is told about each commit, in commit order, after it has been written. It is the place
// for work outside the dataset. It may issue commands of its own.
type Observer interface {
	Committed(ctx context.Context, receipt Receipt)
}

// Access is what a command needs the active member to be allowed to do. The zero value permits
// nobody, so a command that forgets to say is refused.
type Access uint8

const (
	accessUnset Access = iota
	// EditRecords covers accounts, transactions, budgets, goals and every other financial record.
	EditRecords
	// ManageMembers covers adding, changing and removing household members.
	ManageMembers
	// EditOwn covers a member's own preferences and saved views, which viewers may change too.
	EditOwn
	// Automatic covers upkeep the app does by itself, such as posting due bills. It needs the
	// same rights as EditRecords, so nothing changes while a viewer is using the app.
	Automatic
)

// permits reports whether a role grants the access. Unknown roles are refused.
func (a Access) permits(role domain.MemberRole) bool {
	switch role {
	case domain.RoleOwner:
		return a > accessUnset && a <= Automatic
	case domain.RoleAdmin:
		return a == EditRecords || a == EditOwn || a == Automatic
	case domain.RoleViewer:
		return a == EditOwn
	default:
		return false
	}
}
