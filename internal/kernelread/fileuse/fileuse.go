// SPDX-License-Identifier: MIT

// Package fileuse knows which records use a file. Everything that lists a file, deletes one or tidies up
// asks it, so that no place is forgotten in one of them.
package fileuse

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Kind is the kind of record that uses a file.
type Kind string

// The kinds, in the order in which the uses of a file are listed.
const (
	Transaction Kind = "transaction"
	Account     Kind = "account"
	Goal        Kind = "goal"
	Page        Kind = "page"
	// Tile is a picture or a table made in Studio that stands on Home or on no board. One on a page of
	// the household's own counts as a use by that page.
	Tile   Kind = "tile"
	Import Kind = "import"
)

var order = []Kind{Transaction, Account, Goal, Page, Tile, Import}

// Use is one record that uses a file.
type Use struct {
	Kind     Kind
	RecordID string
	// OwnerID is the member the record belongs to: its own owner, or that of the account of a transaction
	// or an import. It is empty when it belongs to everybody.
	OwnerID string
	// Name is the payee of a transaction, or its description without one; the name of an account, goal or
	// page; the title of a tile; and empty for an import. Slug is the address of a page.
	Name, Slug string
	// Account is the name of the account of a transaction, and Amount what it moved there.
	Account string
	Amount  *money.Money
	// Day is the day of a transaction, the day the file was filed with an account, or the day of an
	// import. It is zero for the others.
	Day time.Time
	// Until is the day the paper runs out, as set with the account, or zero.
	Until time.Time
	// account holds the associated account when the use belongs to an account, transaction, or import,
	// so SeenBy follows Account.InViewOf (including ScopeShared and OwnershipShares).
	account    domain.Account
	hasAccount bool
}

// SeenBy reports whether a member may see the record. Without a member everything is seen.
func (u Use) SeenBy(memberID string) bool {
	if u.hasAccount {
		return ShownAccount(u.account, memberID)
	}
	return Shown(u.OwnerID, memberID)
}

// Shown reports whether a member may see what belongs to an owner.
func Shown(ownerID, memberID string) bool {
	return domain.InViewOf(ownerID, memberID)
}

// ShownAccount reports whether a member may see an account or a file attached to it. An account
// without an owner counts as the household's, as with other records.
func ShownAccount(a domain.Account, memberID string) bool {
	return a.OwnerID == "" || a.InViewOf(memberID)
}

// NameOf returns what a transaction is called.
func NameOf(t domain.Transaction) string {
	return cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
}

// Of returns the uses of every file that is used, by the id of the file. A record that names a file twice
// is one use. Those of a file are in the order of their kinds, then the latest day first, then by name.
func Of(r kernel.Reader, now time.Time) (map[string][]Use, error) {
	return collect(r, now)
}

func collect(r kernel.Reader, now time.Time) (map[string][]Use, error) {
	c := collector{now: now, uses: map[string][]Use{}}
	accountList, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	c.accountList = accountList
	c.accounts = make(map[string]domain.Account, len(accountList))
	for _, a := range accountList {
		c.accounts[a.ID] = a
	}
	for _, read := range []func(kernel.Reader) error{c.transactions, c.filed, c.goals, c.boards, c.imports} {
		if err := read(r); err != nil {
			return nil, err
		}
	}
	for _, uses := range c.uses {
		slices.SortFunc(uses, func(a, b Use) int {
			return cmp.Or(cmp.Compare(slices.Index(order, a.Kind), slices.Index(order, b.Kind)), b.Day.Compare(a.Day),
				strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.RecordID, b.RecordID))
		})
	}
	return c.uses, nil
}

type collector struct {
	now         time.Time
	accountList []domain.Account
	accounts    map[string]domain.Account
	uses        map[string][]Use
}

func (c *collector) add(fileID string, use Use) {
	if fileID == "" {
		return
	}
	same := func(u Use) bool { return u.Kind == use.Kind && u.RecordID == use.RecordID }
	if slices.ContainsFunc(c.uses[fileID], same) {
		return
	}
	c.uses[fileID] = append(c.uses[fileID], use)
}

func (c *collector) transactions(r kernel.Reader) error {
	return kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
		if len(t.Attachments) == 0 {
			return nil
		}
		for _, attached := range t.Attachments {
			account, hasAcct := c.accounts[t.AccountID]
			amount := t.Amount
			c.add(attached.ArtifactID, Use{
				Kind: Transaction, RecordID: t.ID, OwnerID: account.OwnerID, Name: NameOf(t), Account: account.Name,
				Amount: &amount, Day: dateutil.RecordedDay(t.Date, c.now), account: account, hasAccount: hasAcct,
			})
		}
		return nil
	})
}

func (c *collector) filed(kernel.Reader) error {
	for _, account := range c.accountList {
		for _, ref := range account.DocRefs {
			c.add(ref.ArtifactID, Use{
				Kind: Account, RecordID: account.ID, OwnerID: account.OwnerID, Name: account.Name,
				Day: dateutil.RecordedDay(ref.AttachedAt, c.now), Until: dateutil.RecordedDay(ref.ExpiresAt, c.now),
				account: account, hasAccount: true,
			})
		}
	}
	return nil
}

func (c *collector) goals(r kernel.Reader) error {
	goals, err := kernel.List(r, kernel.Goals)
	if err != nil {
		return err
	}
	for _, goal := range goals {
		c.add(goal.GoalImageArtifactID, Use{Kind: Goal, RecordID: goal.ID, OwnerID: goal.OwnerID, Name: goal.Name})
	}
	return nil
}

// boards adds the pictures and tables on the household's own pages and on Home.
func (c *collector) boards(r kernel.Reader) error {
	household, err := made.Read(r)
	if err != nil {
		return err
	}
	for _, page := range household.Pages {
		use := Use{Kind: Page, RecordID: page.ID, Name: page.Name, Slug: page.Slug}
		for _, stand := range page.Tiles {
			if tile, ok := household.Tile(stand.TileID); ok {
				c.add(tile.File.ID, use)
			}
		}
		for _, widget := range page.Others() {
			c.add(widget.Binding.ArtifactID, use)
		}
	}
	for _, tile := range household.Tiles {
		if boards := household.Boards(tile.ID); len(boards) == 0 || slices.Contains(boards, made.HomeID) {
			c.add(tile.File.ID, Use{Kind: Tile, RecordID: tile.ID, Name: tile.Title})
		}
	}
	return nil
}

// Where the documents area keeps an import, and one that is not finished. A draft can stay behind when the
// import is finished; then only the import counts.
const (
	importKey = "cashflux:import:"
	draftKey  = "cashflux:import-draft:"
)

// imported is what this package needs to know of an import.
type imported struct {
	FileID    string    `json:"fileId"`
	AccountID string    `json:"account"`
	Begun     time.Time `json:"begun"`
	Added     time.Time `json:"added"`
}

func (c *collector) imports(r kernel.Reader) error {
	names, err := kernel.Names(r, kernel.Values)
	if err != nil {
		return err
	}
	for _, name := range names {
		var found struct {
			imported
			Head *imported `json:"head"`
		}
		id, finished := strings.CutPrefix(name, importKey)
		if !finished {
			var ok bool
			if id, ok = strings.CutPrefix(name, draftKey); !ok || slices.Contains(names, importKey+id) {
				continue
			}
		}
		text, _, err := kernel.Value(r, kernel.Values, name)
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(text), &found); err != nil {
			return fmt.Errorf("fileuse: decode %q: %w", name, err)
		}
		one := found.imported
		if found.Head != nil {
			one = *found.Head
		}
		day := one.Added
		if day.IsZero() {
			day = one.Begun
		}
		account, hasAcct := c.accounts[one.AccountID]
		c.add(one.FileID, Use{Kind: Import, RecordID: id, OwnerID: account.OwnerID, Day: dateutil.RecordedDay(day, c.now), account: account, hasAccount: hasAcct})
	}
	return nil
}
