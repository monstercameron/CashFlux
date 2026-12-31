// SPDX-License-Identifier: MIT

package device

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/contrast"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

// BookCount returns how many workspaces exist without sizing the open workspace's ledger.
func (d *Device) BookCount(context.Context) (int, error) {
	return ask(d, func() (int, error) {
		books, err := d.books()
		return len(books.Workspaces), err
	})
}

// Books is that of settings.Workspaces.
func (d *Device) Books(context.Context) (settings.Books, error) {
	return ask(d, func() (settings.Books, error) {
		books, err := d.books()
		if err != nil {
			return settings.Books{}, err
		}
		out := settings.Books{StartWith: books.StartupID}
		for _, book := range books.Workspaces {
			open := book.ID == books.ActiveID
			size, err := d.size(book.ID, open)
			if err != nil {
				return settings.Books{}, err
			}
			size.amounts.Workspaces = 0
			out.List = append(out.List, settings.Book{ID: book.ID, Name: book.Name, Open: open, Amounts: size.amounts})
		}
		slices.SortStableFunc(out.List, func(a, b settings.Book) int {
			if a.Open != b.Open {
				if a.Open {
					return -1
				}
				return 1
			}
			return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
		})
		return out, nil
	})
}

// dataset returns a workspace as it is.
func (d *Device) dataset(bookID string, open bool) (store.Dataset, error) {
	if open {
		return d.open()
	}
	raw, err := d.closed(bookID)
	if err != nil {
		return store.Dataset{}, err
	}
	if !store.HasTables([]byte(raw)) {
		return store.Dataset{}, fmt.Errorf("workspace %s: its records are damaged", bookID)
	}
	return store.Import([]byte(raw))
}

// bundled returns what is saved for a workspace that is not open.
func bundled(before map[string]string, ds store.Dataset) string {
	raw, err := store.Export(ds)
	if err != nil {
		return ""
	}
	if before == nil {
		before = make(map[string]string)
	}
	before[datasetKey] = string(raw)
	return encode(before)
}

// leave stages the open workspace as one that is not open, and notes what was entered there and is not
// saved yet, so that it is still sent. The caller saves values and calls release then.
func (d *Device) leave(bookID string, ds store.Dataset, values map[string]string) (release func(), err error) {
	raw := bundled(nil, ds)
	if raw == "" {
		return nil, fmt.Errorf("workspace %s: its records cannot be saved", bookID)
	}
	values[bookPrefix+bookID] = raw
	if d.options.KeepUnsent == nil {
		return func() {}, nil
	}
	through, err := d.app.Store().ChangeCursor()
	if err != nil {
		return nil, fmt.Errorf("read household change cursor: %w", err)
	}
	if through == d.savedThrough {
		return func() {}, nil
	}
	changes, whole, err := d.captureUnsent(through)
	if err != nil {
		return nil, err
	}
	return d.options.KeepUnsent(bookID, changes, whole, values)
}

// sanitizeBookName cleans a workspace name coming from a file, falling back to "Workspace" when empty
// or invisible and capping it at mostOfName runes.
func sanitizeBookName(name string) string {
	name = strings.TrimSpace(plainname.Clean(name))
	if !kernel.Seen(name) {
		return "Workspace"
	}
	if runes := []rune(name); len(runes) > mostOfName {
		return strings.TrimSpace(string(runes[:mostOfName]))
	}
	return name
}

// sanitizeBookColor keeps only valid "#rgb"/"#rrggbb" hex colours from an imported file.
func sanitizeBookColor(color string) string {
	color = strings.TrimSpace(color)
	if !strings.HasPrefix(color, "#") {
		return ""
	}
	if _, _, _, err := contrast.ParseHex(color); err != nil {
		return ""
	}
	return color
}

// free returns name, or name with a number when another workspace has it.
func free(books workspace.Registry, name string) string {
	name = sanitizeBookName(name)
	for n := 2; ; n++ {
		try := name
		if n > 2 {
			try = name + " " + strconv.Itoa(n-1)
		}
		if !taken(books, "", try) {
			return try
		}
	}
}

func taken(books workspace.Registry, bookID, name string) bool {
	return slices.ContainsFunc(books.Workspaces, func(w workspace.Workspace) bool { return w.ID != bookID && sameName(w.Name, name) })
}

// OpenBook is that of settings.Workspaces.
func (d *Device) OpenBook(ctx context.Context, bookID string) error {
	return d.do(ctx, "openBook", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		if !books.Has(bookID) {
			return kernel.ErrNotFound
		}
		if bookID == books.ActiveID {
			return nil
		}
		next, err := d.dataset(bookID, false)
		if err != nil {
			return err
		}
		return d.turnTo(books, bookID, next)
	})
}

// turnTo saves the open workspace and opens another one with this dataset.
func (d *Device) turnTo(books workspace.Registry, bookID string, next store.Dataset) error {
	here, err := d.open()
	if err != nil {
		return err
	}
	values := map[string]string{booksKey: encode(books.SetActive(bookID))}
	release, err := d.leave(books.ActiveID, here, values)
	if err != nil {
		return err
	}
	defer release()
	values[bookPrefix+bookID] = ""
	if err := d.enter("", next, values); err != nil {
		return err
	}
	d.reads = nil // it was compared with what was open
	return nil
}

// mostOfName is how many characters the name of a workspace has at most.
const mostOfName = 100

func short(name string) error {
	if utf8.RuneCountInString(strings.TrimSpace(name)) > mostOfName {
		return invalid("name", settings.ProblemTooLong, mostOfName)
	}
	return nil
}

// AddBook is that of settings.Workspaces. The new one keeps the device's connections.
func (d *Device) AddBook(ctx context.Context, bookID, name string) error {
	name = plainname.Clean(name)
	return d.do(ctx, "addBook", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		if books.Has(bookID) {
			return kernel.ErrExists
		}
		if err := short(name); err != nil {
			return err
		}
		if !kernel.Seen(name) || bookID == "" || taken(books, "", name) {
			return invalid("name", settings.ProblemName)
		}
		here, err := d.open()
		if err != nil {
			return err
		}
		next := adopt(store.EmptyDataset(), here)
		delete(next.KV, webKey)
		delete(next.SettingsKV, webKey)
		return d.turnTo(books.Add(bookID, strings.TrimSpace(name)), bookID, next)
	})
}

// RenameBook is that of settings.Workspaces.
func (d *Device) RenameBook(ctx context.Context, bookID, name string) error {
	name = plainname.Clean(name)
	return d.do(ctx, "renameBook", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		if !books.Has(bookID) {
			return kernel.ErrNotFound
		}
		if err := short(name); err != nil {
			return err
		}
		if !kernel.Seen(name) || taken(books, bookID, name) {
			return invalid("name", settings.ProblemName)
		}
		return d.save(map[string]string{booksKey: encode(books.Rename(bookID, strings.TrimSpace(name)))})
	})
}

// BookFile is that of settings.Workspaces.
func (d *Device) BookFile(ctx context.Context, bookID string) (settings.File, error) {
	return ask(d, func() (settings.File, error) {
		books, err := d.books()
		if err != nil {
			return settings.File{}, err
		}
		book, ok := books.Get(bookID)
		if !ok {
			return settings.File{}, kernel.ErrNotFound
		}
		ds, left, err := d.complete(ctx, bookID, bookID == books.ActiveID)
		if err != nil {
			return settings.File{}, err
		}
		raw, err := store.Export(portable(ds))
		if err != nil {
			return settings.File{}, err
		}
		file := bookFile{Version: bookFileVersion, Name: book.Name, Color: book.Color, Bundle: map[string]string{datasetKey: string(raw)}}
		data := []byte(encode(file))
		if err := checkExportSize(data); err != nil {
			return settings.File{}, err
		}
		return settings.File{ID: newID(), Name: "cashflux-workspace-" + d.today() + ".json", Type: jsonType, Data: data, Left: left}, nil
	})
}

// RemoveBook is that of settings.Workspaces.
func (d *Device) RemoveBook(ctx context.Context, bookID string) (settings.Copy, error) {
	var out settings.Copy
	err := d.do(ctx, "removeBook", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		book, ok := books.Get(bookID)
		if !ok {
			return kernel.ErrNotFound
		}
		if bookID == books.ActiveID {
			return invalid("", settings.ProblemOpen)
		}
		ds, err := d.dataset(bookID, false)
		if err != nil {
			return err
		}
		values, keep := map[string]string{bookPrefix + bookID: "", booksKey: encode(books.Remove(bookID))}, keeping{d: d, why: settings.CopyRemoved}
		if err := keep.add(book, ds, false); err != nil {
			return err
		}
		if err := keep.into(values); err != nil {
			return err
		}
		if err := d.save(values); err != nil {
			return err
		}
		delete(d.sizes, bookID)
		if made := keep.first(); made != nil {
			out = *made
		}
		return nil
	})
	return out, err
}

// StartWith is that of settings.Workspaces.
func (d *Device) StartWith(ctx context.Context, bookID string) error {
	return d.do(ctx, "startWith", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		if bookID != "" && !books.Has(bookID) {
			return kernel.ErrNotFound
		}
		return d.save(map[string]string{booksKey: encode(books.SetStartup(bookID))})
	})
}
