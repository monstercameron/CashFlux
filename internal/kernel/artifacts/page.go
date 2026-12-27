// SPDX-License-Identifier: MIT

package artifacts

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/fileuse"
)

// usualLimit is how many files a view without a limit returns.
const usualLimit = 20

func (s *service) Page(ctx context.Context, view View) (Page, error) {
	type found struct {
		*book
		files []domain.Artifact
	}
	all, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (found, error) {
		b, err := s.book(r)
		if err != nil {
			return found{}, err
		}
		files, err := kernel.List(r, kernel.Artifacts)
		return found{b, slices.DeleteFunc(slices.Clone(files), func(f domain.Artifact) bool { return !b.sees(f.ID) })}, err
	})
	if err != nil {
		return Page{}, err
	}
	on, err := s.shelf(ctx)
	if err == nil && view.Show == ShowBroken {
		err = s.check(ctx, on, all.files)
	}
	if err != nil {
		return Page{}, err
	}
	out := Page{Today: all.today, CanEdit: all.canEdit, Opening: Opening{Closed: on.closed}}
	kinds := map[Kind]KindSpace{}
	var broken, matches []entry
	words := strings.Fields(catname.Plain(view.Search))
	for _, file := range all.files {
		e := all.entry(on, file)
		switch e.row.State {
		case Missing, Damaged:
			broken = append(broken, e)
		case Elsewhere:
			out.Opening.Elsewhere++
		case NotHere:
			out.Opening.NotHere++
		}
		kind := kinds[e.row.Kind]
		kinds[e.row.Kind] = KindSpace{Kind: e.row.Kind, Files: kind.Files + 1, Bytes: kind.Bytes + e.row.Bytes}
		out.Opening.Files, out.Opening.Bytes = out.Opening.Files+1, out.Opening.Bytes+e.row.Bytes
		if ShowUnused.takes(e) {
			out.Opening.Unused, out.Opening.UnusedBytes = out.Opening.Unused+1, out.Opening.UnusedBytes+e.row.Bytes
		}
		if view.Show.takes(e) && view.takesKind(e.row.Kind) && e.says(words) {
			matches = append(matches, e)
		}
	}
	out.Opening.Broken = len(broken)
	out.Space = s.space(ctx)
	for _, kind := range allKinds {
		if kinds[kind].Files > 0 {
			out.Space.Kinds = append(out.Space.Kinds, kinds[kind])
		}
	}
	slices.SortStableFunc(out.Space.Kinds, func(a, b KindSpace) int { return cmp.Compare(b.Bytes, a.Bytes) })
	out.Alerts = alerts(broken, out.Space.Nearly)
	slices.SortFunc(matches, view.Sort.compare)
	out.list(matches, view)
	return out, nil
}

// entry is a file on its way into the list.
type entry struct {
	row    Row
	added  time.Time
	uses   []fileuse.Use
	hidden int
	names  string
}

func (b *book) entry(on shelf, file domain.Artifact) entry {
	shown, hidden := b.seen(file.ID)
	row := Row{ID: file.ID, Name: strings.TrimSpace(file.Name), Kind: kindOf(file), Added: dateutil.RecordedDay(file.CreatedAt, b.now), CanRemove: b.canEdit && len(shown)+hidden == 0}
	row.State, row.Bytes = on.state(file)
	if row.State == Missing {
		row.State = b.gone(file.ID)
	}
	if len(shown) > 0 {
		first := b.use(shown[0])
		row.Use, row.MoreUses = &first, len(shown)-1
	}
	if row.Until = b.until(shown); !row.Until.IsZero() {
		row.Over = row.Until.Before(b.today)
		row.Soon = !row.Over && !row.Until.After(b.today.AddDate(0, 0, soon))
	}
	names := []string{file.Name, file.File}
	for _, use := range shown {
		names = append(names, use.Name)
	}
	return entry{row: row, added: file.CreatedAt, uses: shown, hidden: hidden, names: catname.Plain(strings.Join(names, "\n"))}
}

func (e entry) says(words []string) bool {
	return !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(e.names, word) })
}

func (s Show) takes(e entry) bool {
	switch s {
	case ShowTransactions, ShowAccounts, ShowGoals, ShowImports:
		return has(e.uses, fileuse.Kind(s))
	case ShowPages:
		return has(e.uses, fileuse.Page, fileuse.Tile)
	case ShowUnused:
		return len(e.uses)+e.hidden == 0
	case ShowBroken:
		return e.row.State == Missing || e.row.State == Damaged
	case ShowElsewhere:
		return e.row.State == Elsewhere || e.row.State == NotHere
	}
	return true
}

// allKinds are the kinds of files in their order.
var allKinds = []Kind{Picture, PDF, Sheet, Other}

func (v View) takesKind(kind Kind) bool { return kind == v.Kind || !slices.Contains(allKinds, v.Kind) }

func (s Sort) compare(a, b entry) int {
	name := cmp.Or(strings.Compare(catname.Plain(a.row.Name), catname.Plain(b.row.Name)), strings.Compare(a.row.ID, b.row.ID))
	switch s {
	case SortName:
		return name
	case SortSize:
		return cmp.Or(cmp.Compare(b.row.Bytes, a.row.Bytes), name)
	}
	return cmp.Or(b.row.Added.Compare(a.row.Added), b.added.Compare(a.added), name)
}

// list puts the files that match into groups, up to the limit.
func (p *Page) list(matches []entry, view View) {
	limit := view.Limit
	if limit <= 0 {
		limit = usualLimit
	}
	p.Found, p.Left = len(matches), max(len(matches)-limit, 0)
	for i, e := range matches {
		p.IDs = append(p.IDs, e.row.ID)
		var month time.Time
		if view.Sort != SortName && view.Sort != SortSize && !e.row.Added.IsZero() {
			month = dateutil.MonthStart(e.row.Added)
		}
		last := len(p.Groups) - 1
		if last < 0 || !p.Groups[last].Month.Equal(month) {
			if i >= limit {
				continue
			}
			p.Groups = append(p.Groups, Group{Month: month})
			last++
		}
		p.Groups[last].Count++
		if i < limit {
			p.Groups[last].Rows = append(p.Groups[last].Rows, e.row)
		}
	}
}

func alerts(broken []entry, nearly bool) []Alert {
	var out []Alert
	if len(broken) > 0 {
		alert := Alert{Kind: AlertMissing, Count: len(broken)}
		if !slices.ContainsFunc(broken, func(e entry) bool { return e.row.State != Damaged }) {
			alert.Kind = AlertDamaged
		}
		if len(broken) == 1 {
			alert.FileID, alert.Name = broken[0].row.ID, broken[0].row.Name
		}
		out = append(out, alert)
	}
	if nearly {
		out = append(out, Alert{Kind: AlertFull})
	}
	return out
}

// space asks the browser how full the device is. Without an answer nothing is said about it.
func (s *service) space(ctx context.Context) Space {
	files := s.k.Files()
	if files == nil {
		return Space{}
	}
	room, err := files.Room(ctx)
	if err != nil || room.Allowed <= 0 || room.Used < 0 {
		return Space{}
	}
	out := Space{Used: room.Used, Allowed: room.Allowed, MayVanish: room.MayVanish}
	used := min(room.Used, room.Allowed)
	switch {
	case used == room.Allowed:
		out.Percent = 100
	case used <= math.MaxInt64/100:
		out.Percent = int(used * 100 / room.Allowed)
	default:
		out.Percent = int(min(used/(room.Allowed/100), 100))
	}
	out.Nearly = out.Percent >= 90
	if room.Used > 0 {
		out.Percent = max(out.Percent, 1)
	}
	return out
}

// tableRows is how many rows of a table a file shows.
const tableRows = 50

func (s *service) File(ctx context.Context, fileID string) (File, error) {
	b, file, err := s.one(ctx, fileID)
	if err != nil {
		return File{}, err
	}
	on, err := s.shelf(ctx)
	if err != nil {
		return File{}, err
	}
	// Skip re-reading bytes when this exact file version was already verified and no CSV parse is needed.
	var found kernel.FileContents
	var readErr error
	seen, alreadyRead := on.read[fileID]
	needData := !alreadyRead || (kindOf(file.Artifact) == Sheet && len(file.Artifact.Columns) == 0 && !seen.damaged)
	if needData {
		found, readErr = s.contents(ctx, on, file.Artifact)
		if err := ctx.Err(); err != nil {
			return File{}, err
		}
	} else if seen.damaged {
		readErr = refuse("", ProblemDamaged)
	}
	e := b.entry(on, file.Artifact)
	out := File{Row: e.row, Stamp: file.stamp, HiddenUses: file.hidden, FileName: fileName(file.Artifact)}
	for _, use := range file.uses {
		out.Uses = append(out.Uses, b.use(use))
	}
	out.CanRemoveUsed = b.canEdit && len(file.uses) > 0 && file.hidden == 0 && !slices.ContainsFunc(file.uses, holds)
	if out.Kind == Sheet && readErr == nil {
		out.Table = table(file.Artifact, found.Data)
	}
	out.CanImport = b.canEdit && out.State == Here && (out.Kind == Sheet || out.Kind == PDF) &&
		!slices.ContainsFunc(b.uses[fileID], func(u fileuse.Use) bool { return u.Kind == fileuse.Import })
	return out, nil
}

// table returns the beginning of a table. Its record holds what was read from it when it was added; older
// ones are read again.
func table(file domain.Artifact, data []byte) *Table {
	columns, rows := file.Columns, file.Rows
	if len(columns) == 0 {
		var err error
		if columns, rows, err = artifacts.ParseCSV(data); err != nil {
			return nil
		}
	}
	out := &Table{Columns: slices.Clone(columns), Count: len(rows)}
	for _, row := range rows[:min(len(rows), tableRows)] {
		cells := make([]string, len(columns))
		copy(cells, row)
		out.Rows = append(out.Rows, cells)
	}
	return out
}

func (s *service) Targets(ctx context.Context, fileID string) (Targets, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Targets, error) {
		var out Targets
		b, err := s.bookFile(r, fileID)
		if err != nil {
			return out, err
		}
		if fileID != "" {
			if _, err := b.require(r, fileID); err != nil {
				return out, err
			}
		}
		attached := map[Target]bool{}
		for _, use := range b.uses[fileID] {
			attached[Target{UseKind(use.Kind), use.RecordID}] = true
		}
		accounts, err := kernel.List(r, kernel.Accounts)
		if err != nil {
			return out, err
		}
		byID := map[string]domain.Account{}
		for _, account := range accounts {
			byID[account.ID] = account
			if !account.Archived && fileuse.ShownAccount(account, b.memberID) && !attached[Target{ForAccount, account.ID}] {
				out.Accounts = append(out.Accounts, Choice{ID: account.ID, Name: account.Name})
			}
		}
		first := b.today.AddDate(-1, 0, 0)
		if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
			day := dateutil.RecordedDay(t.Date, b.now)
			arrives := t.IsTransfer() && !t.Amount.IsNegative()
			account, hasAcct := byID[t.AccountID]
			if !day.After(first) || arrives || attached[Target{ForTransaction, t.ID}] || (hasAcct && !fileuse.ShownAccount(account, b.memberID)) {
				return nil
			}
			amount := t.Amount
			out.Transactions = append(out.Transactions, Choice{ID: t.ID, Name: fileuse.NameOf(t), Amount: &amount, Day: day})
			return nil
		}); err != nil {
			return out, err
		}
		slices.SortFunc(out.Accounts, Choice.compare)
		slices.SortFunc(out.Transactions, Choice.compare)
		return out, nil
	})
}

// compare puts the latest day first, and otherwise goes by name.
func (c Choice) compare(other Choice) int {
	return cmp.Or(other.Day.Compare(c.Day), strings.Compare(catname.Plain(c.Name), catname.Plain(other.Name)), strings.Compare(c.ID, other.ID))
}
