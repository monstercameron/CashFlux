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
	// account is that of an account, a transaction or an import. Who may see it can depend on more than its
	// owner.
	account *domain.Account
}

// SeenBy reports whether a member may see the record. Without a member everything is seen.
func (u Use) SeenBy(memberID string) bool {
	if u.account != nil {
		return u.account.InViewOf(memberID)
	}
	return domain.InViewOf(u.OwnerID, memberID)
}

// NameOf returns what a transaction is called.
func NameOf(t domain.Transaction) string {
	return cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
}

// Of returns the uses of every file that is used, by the id of the file. A record that names a file twice
// is one use. Those of a file are in the order of their kinds, then the latest day first, then by name.
func Of(r kernel.Reader, now time.Time) (map[string][]Use, error) { return of(r, now, false) }

// Shown is Of for a page. An import that nobody can read uses no file there. Whoever deletes a file asks
// Of, which stops at such an import.
func Shown(r kernel.Reader, now time.Time) (map[string][]Use, error) {
	return of(r, now, true)
}

func of(r kernel.Reader, now time.Time, lenient bool) (map[string][]Use, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	c := collector{now: now, accounts: make(map[string]*domain.Account, len(accounts)), uses: map[string][]Use{}, lenient: lenient}
	for i := range accounts {
		c.accounts[accounts[i].ID] = &accounts[i]
	}
	c.filed(accounts)
	for _, read := range []func(kernel.Reader) error{c.transactions, c.goals, c.boards, c.imports} {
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
	now      time.Time
	accounts map[string]*domain.Account
	uses     map[string][]Use
	// lenient passes over an import that nobody can read.
	lenient bool
}

// of returns a use that belongs to an account, which can be gone.
func (c *collector) of(accountID string, use Use) Use {
	if account := c.accounts[accountID]; account != nil {
		use.account, use.OwnerID = account, account.OwnerID
	}
	return use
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
		for _, attached := range t.Attachments {
			use := c.of(t.AccountID, Use{Kind: Transaction, RecordID: t.ID, Name: NameOf(t), Amount: &t.Amount, Day: dateutil.RecordedDay(t.Date, c.now)})
			if use.account != nil {
				use.Account = use.account.Name
			}
			c.add(attached.ArtifactID, use)
		}
		return nil
	})
}

func (c *collector) filed(accounts []domain.Account) {
	for _, account := range accounts {
		for _, ref := range account.DocRefs {
			c.add(ref.ArtifactID, c.of(account.ID, Use{
				Kind: Account, RecordID: account.ID, Name: account.Name,
				Day: dateutil.RecordedDay(ref.AttachedAt, c.now), Until: dateutil.RecordedDay(ref.ExpiresAt, c.now),
			}))
		}
	}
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
			if c.lenient {
				continue
			}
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
		c.add(one.FileID, c.of(one.AccountID, Use{Kind: Import, RecordID: id, Day: dateutil.RecordedDay(day, c.now)}))
	}
	return nil
}
