// SPDX-License-Identifier: MIT

package device

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/jsondepth"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/textdecode"
	"github.com/monstercameron/CashFlux/internal/theme"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

const (
	// largest is the largest file that is read. The browser needs several times its size. Earlier
	// versions read 100 times 1024 times 1024 bytes, and what they read stays readable.
	largest = 105 * docfile.MB
)

// maxExportBytes is the largest encoded backup or restorable export produced by this device.
// It matches largest so every file created here stays readable on restore. Tests may lower it.
var maxExportBytes = largest

// checkExportSize rejects encoded files that exceed the restore size limit.
func checkExportSize(data []byte) error {
	if len(data) > maxExportBytes {
		return invalid("", settings.ProblemTooLarge, largest/docfile.MB)
	}
	return nil
}

// incoming is a file that was read. Its datasets hold nothing that belongs to a device.
type incoming struct {
	settings.Incoming
	madeAt time.Time // exact UTC instant for Restored.Made so TZ conversion never shifts a plain day
	books  []incomingBook
	openID string // the workspace that was open when the backup was made
	look   lookFile
}

type incomingBook struct {
	workspace.Workspace
	ds store.Dataset
}

// Read is that of settings.Files.
func (d *Device) Read(_ context.Context, _ string, data []byte, passphrase string) (settings.Incoming, error) {
	return ask(d, func() (settings.Incoming, error) {
		d.reads = nil
		in, err := read(data, strings.TrimSpace(passphrase))
		if err != nil {
			return settings.Incoming{}, err
		}
		in.ID = newID()
		in.madeAt = in.Made
		in.Made = dateutil.RecordedDay(in.Made, d.app.ClockNow())
		books, err := d.books()
		if err != nil {
			return settings.Incoming{}, err
		}
		if in.Kind == settings.IncomingHousehold {
			open, _ := books.Active()
			in.books[0].Workspace = open
		}
		for i := range in.books {
			book := &in.books[i]
			known, ok := books.Get(book.ID)
			if !ok || in.Kind == settings.IncomingWorkspace {
				in.Added = append(in.Added, book.Name)
				if d.guard != nil && !ok && in.Kind != settings.IncomingWorkspace {
					need, err := d.fileNeedsOwner(d.comesBack(book.ID, book.ds, settings.ProblemFileMembers))
					if err != nil {
						return settings.Incoming{}, err
					}
					in.NeedsOwner = in.NeedsOwner || need
				}
				continue
			}
			open := book.ID == books.ActiveID
			if d.guard != nil {
				before, err := d.dataset(book.ID, open)
				if err != nil {
					return settings.Incoming{}, err
				}
				need, err := d.fileNeedsOwner(d.guarded(open, before, book.ds, settings.ProblemFileMembers))
				if err != nil {
					return settings.Incoming{}, err
				}
				in.NeedsOwner = in.NeedsOwner || need
			}
			size, err := d.size(book.ID, open)
			if err != nil {
				return settings.Incoming{}, err
			}
			in.Compare = append(in.Compare, compare(known.Name, size, contentsOf(book.ds)))
		}
		d.reads = &in
		return in.Incoming, nil
	})
}

// read finds out what data is by its first bytes.
func read(data []byte, passphrase string) (incoming, error) {
	switch {
	case len(data) > largest:
		return incoming{}, invalid("", settings.ProblemTooLarge, largest/docfile.MB)
	case cryptobox.IsEnvelope(data):
		sealed, ok := cryptobox.Parse(data)
		if !ok {
			return incoming{}, invalid("", settings.ProblemDamaged)
		}
		if passphrase == "" {
			return incoming{}, invalid("passphrase", settings.ProblemNeedsPassphrase)
		}
		plain, err := unseal(sealed, passphrase)
		if errors.Is(err, errPassphrase) {
			return incoming{}, invalid("passphrase", settings.ProblemWrongPassphrase)
		}
		if err != nil || cryptobox.IsEnvelope(plain) {
			return incoming{}, invalid("", settings.ProblemDamaged)
		}
		return read(plain, "")
	case store.LooksLikeSQLiteFile(data):
		ds, err := store.ImportSQLiteFile(data)
		if err != nil {
			return incoming{}, refusal(databaseVersion(data), err)
		}
		return household(ds)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	switch text := bytes.TrimSpace(data); {
	case bytes.HasPrefix(text, []byte("{")):
		return readJSON(text)
	case payments(text):
		return incoming{Incoming: settings.Incoming{Kind: settings.IncomingTransactions}}, nil
	}
	return incoming{}, invalid("", settings.ProblemUnknown)
}

// refusal is what the person is told about a file with this schema version that cannot be read.
func refusal(version int, err error) error {
	switch {
	case errors.Is(err, store.ErrRecoveryCopy): // its own number is one ahead of the app that wrote it
		return invalid("", settings.ProblemUnknown)
	case version > store.SchemaVersion:
		return invalid("", settings.ProblemNewer)
	case errors.Is(err, store.ErrNotCashFluxDatabase):
		return invalid("", settings.ProblemUnknown)
	}
	return invalid("", settings.ProblemDamaged)
}

// databaseVersion reads the schema version from the head of a SQLite file.
// Values above math.MaxInt32 represent negative 32-bit header integers and are
// returned as -1 so callers refuse them as damaged rather than newer.
func databaseVersion(data []byte) int {
	const at = 60
	if len(data) < at+4 {
		return 0
	}
	raw := binary.BigEndian.Uint32(data[at:])
	if raw > math.MaxInt32 {
		return -1
	}
	return int(raw)
}

// datasetVersion reads the schema version of a dataset, or 0.
func datasetVersion(raw []byte) int {
	var probe struct {
		SchemaVersion int `json:"schemaVersion"`
	}
	if json.Unmarshal(raw, &probe) != nil {
		return 0
	}
	return probe.SchemaVersion
}

func household(ds store.Dataset) (incoming, error) {
	ds, err := fromOutside(ds)
	return incoming{Incoming: settings.Incoming{Kind: settings.IncomingHousehold}, books: []incomingBook{{ds: ds}}}, err
}

// fromOutside returns a dataset of a file without what belongs to a device. An old file can leave out that an
// account begins with nothing, which is nothing in the currency of the account. A file that somebody changed by
// hand can contradict itself. It is refused before it replaces anything, because hardly a page would open.
func fromOutside(ds store.Dataset) (store.Dataset, error) {
	ds.Accounts = slices.Clone(ds.Accounts)
	for i, account := range ds.Accounts {
		if account.OpeningBalance == (money.Money{}) {
			ds.Accounts[i].OpeningBalance.Currency = account.Currency
		}
	}
	if ds.Sound() != nil {
		return store.Dataset{}, invalid("", settings.ProblemDamaged)
	}
	plainname.In(&ds)
	return portable(ds), nil
}

// payments reports whether text looks like a list of payments from a bank.
func payments(text []byte) bool {
	start := text[:min(len(text), 4096)]
	for range utf8.UTFMax - 1 { // the cut may be inside a character
		if !utf8.Valid(start) && len(start) < len(text) {
			start = start[:len(start)-1]
		}
	}
	if _, isText := textdecode.WithoutNUL(string(start)); !isText || !utf8.Valid(start) {
		return false
	}
	upper := bytes.ToUpper(start)
	if bytes.HasPrefix(upper, []byte("OFXHEADER")) || bytes.Contains(upper, []byte("<OFX>")) || bytes.HasPrefix(upper, []byte("!TYPE:")) {
		return true
	}
	first, rest, _ := bytes.Cut(start, []byte("\n"))
	return len(rest) > 0 && bytes.ContainsAny(first, ",;\t")
}

func readJSON(text []byte) (incoming, error) {
	var parts map[string]json.RawMessage
	if jsondepth.Exceeds(text) || json.Unmarshal(text, &parts) != nil {
		return incoming{}, invalid("", settings.ProblemDamaged)
	}
	has := func(name string) bool { _, ok := parts[name]; return ok }
	switch {
	case has("datasets"):
		return readBackup(text)
	case has("bundle"):
		return readBook(text)
	case has("cashfluxLook"):
		var look lookFile
		if json.Unmarshal(text, &look) != nil || look.CashFluxLook < 1 {
			return incoming{}, invalid("", settings.ProblemDamaged)
		}
		if look.CashFluxLook > 1 {
			return incoming{}, invalid("", settings.ProblemNewer)
		}
		if _, _, err := parseLookFile(look, func(string) string { return "" }); err != nil {
			return incoming{}, err
		}
		return incoming{Incoming: settings.Incoming{Kind: settings.IncomingLook}, look: look}, nil
	case has("accounts") && has("transactions"), has("schemaVersion"):
		ds, err := store.Import(text)
		if err != nil {
			return incoming{}, refusal(datasetVersion(text), err)
		}
		return household(ds)
	}
	return incoming{}, invalid("", settings.ProblemUnknown)
}

func readBackup(text []byte) (incoming, error) {
	envelope, err := backup.UnmarshalEnvelope(text)
	if err != nil {
		if datasetVersion(text) > backup.EnvelopeSchemaVersion {
			return incoming{}, invalid("", settings.ProblemNewer)
		}
		return incoming{}, invalid("", settings.ProblemDamaged)
	}
	var registry workspace.Registry
	if envelope.WorkspaceRegistry != "" {
		if err := json.Unmarshal([]byte(envelope.WorkspaceRegistry), &registry); err != nil {
			return incoming{}, invalid("", settings.ProblemDamaged)
		}
	}
	var out incoming
	for i, raw := range envelope.Datasets {
		ds, err := store.Import([]byte(raw))
		if err != nil {
			return incoming{}, refusal(datasetVersion([]byte(raw)), err)
		}
		ds = withLook(ds, envelope.Appearance)
		if len(registry.Workspaces) == 0 { // from before there were workspaces
			return household(ds)
		}
		if ds, err = fromOutside(ds); err != nil {
			return incoming{}, err
		}
		book := registry.Workspaces[i]
		book.Name = sanitizeBookName(book.Name)
		book.Color = sanitizeBookColor(book.Color)
		out.books = append(out.books, incomingBook{Workspace: book, ds: ds})
	}
	out.Kind, out.Made, out.openID = settings.IncomingBackup, madeOn(out.books), registry.ActiveID
	return out, nil
}

// withLook adds the look that earlier versions kept beside the households.
func withLook(ds store.Dataset, look backup.Appearance) store.Dataset {
	for name, value := range map[string]string{themeKey: look.Theme, prefsKey: look.Prefs} {
		if value == "" || ds.SettingsKV[name] != "" {
			continue
		}
		if ds.SettingsKV == nil {
			ds.SettingsKV = make(map[string]string)
		}
		ds.SettingsKV[name] = value
	}
	return ds
}

// madeOn returns the day of the last thing that happened in the households, because a backup does not
// say when it was made. It is zero without a history.
func madeOn(books []incomingBook) time.Time {
	var last time.Time
	for _, book := range books {
		for _, entry := range book.ds.AuditEntries {
			if entry.At.After(last) {
				last = entry.At
			}
		}
	}
	return last
}

func readBook(text []byte) (incoming, error) {
	var file bookFile
	if json.Unmarshal(text, &file) != nil {
		return incoming{}, invalid("", settings.ProblemDamaged)
	}
	if file.Version > bookFileVersion {
		return incoming{}, invalid("", settings.ProblemNewer)
	}
	raw := []byte(file.Bundle[datasetKey])
	ds, err := store.Import(raw)
	if err != nil {
		return incoming{}, refusal(datasetVersion(raw), err)
	}
	if ds, err = fromOutside(withLook(ds, backup.Appearance{Prefs: file.Bundle[prefsKey]})); err != nil {
		return incoming{}, err
	}
	name := sanitizeBookName(file.Name)
	return incoming{
		Incoming: settings.Incoming{Kind: settings.IncomingWorkspace},
		books:    []incomingBook{{Workspace: workspace.Workspace{ID: newID(), Name: name, Color: sanitizeBookColor(file.Color)}, ds: ds}},
	}, nil
}

// Accept is that of settings.Files.
func (d *Device) Accept(ctx context.Context, incomingID string) (*settings.Copy, error) {
	var kept *settings.Copy
	err := d.do(ctx, "accept", func() error {
		in := d.reads
		if in == nil || in.ID != incomingID {
			return kernel.ErrNotFound
		}
		var err error
		switch in.Kind {
		case settings.IncomingTransactions:
			return invalid("", settings.ProblemUnknown)
		case settings.IncomingLook:
			err = d.takeLook(in.look)
		default:
			kept, err = d.take(in)
		}
		if err == nil {
			d.reads = nil
		}
		return err
	})
	return kept, err
}

func parseLookFile(file lookFile, value func(string) string) (string, json.RawMessage, error) {
	values := map[string]string{theme.ThemeKey: string(file.Theme)}
	if values[theme.ThemeKey] == "null" {
		values[theme.ThemeKey] = ""
	}
	theme.CheckSaved(values)
	look, err := settings.LookFromFile(string(file.Look), values[theme.ThemeKey], value)
	return values[theme.ThemeKey], look, err
}

func (d *Device) takeLook(file lookFile) error {
	themeRaw, look, err := parseLookFile(file, d.setting)
	if err != nil {
		return err
	}
	if themeRaw == "" {
		err = d.app.DeleteSettingKV(themeKey)
	} else {
		err = d.app.SetSettingKV(themeKey, themeRaw)
	}
	if err != nil {
		return err
	}
	return d.app.SetSettingKV(lookKey, string(look))
}

// take puts the households of a file in place. A copy of each one that is replaced is kept, and the
// one of the open workspace is returned.
func (d *Device) take(in *incoming) (*settings.Copy, error) {
	books, err := d.books()
	if err != nil {
		return nil, err
	}
	here, err := d.open()
	if err != nil {
		return nil, err
	}
	openID := books.ActiveID
	_, stays := in.find(openID)
	if in.Kind == settings.IncomingWorkspace || in.Kind == settings.IncomingBackup && !stays && contentsOf(here).bare {
		openID = in.openID
		if in.Kind == settings.IncomingWorkspace {
			openID = in.books[0].ID
		}
	}
	values, keep := make(map[string]string), keeping{d: d, why: settings.CopyReplace}
	leaving := openID != books.ActiveID
	for _, book := range in.books {
		if !books.Has(book.ID) {
			if err := d.comesBack(book.ID, book.ds, settings.ProblemFileMembers); err != nil {
				return nil, err
			}
			books = books.Add(book.ID, free(books, book.Name)).SetColor(book.ID, book.Color)
			if book.ID != openID {
				values[bookPrefix+book.ID] = bundled(nil, unconnected(book.ds))
			}
			continue
		}
		book.ds = d.restored(book.ds, in.madeAt)
		if err := d.replace(&keep, books, book, values); err != nil {
			return nil, err
		}
	}
	if leaving {
		release, err := d.leave(books.ActiveID, here, values)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	books = books.SetActive(openID)
	values[booksKey] = encode(books)
	if err := keep.into(values); err != nil {
		return nil, err
	}
	if next, ok := in.find(openID); ok {
		values[bookPrefix+openID] = ""
		// It opens as a new workspace does: with the key and the connection of the one that is open now.
		replaced := openID
		if leaving {
			replaced = "" // it is new, or replace has noted it
		}
		err = d.enter(replaced, d.restored(adopt(next.ds, here), in.madeAt), values)
	} else if err = d.save(values); err == nil {
		clear(d.sizes)
	}
	if err != nil {
		return nil, err
	}
	return keep.first(), nil
}

// replace keeps a copy of a workspace that is on the device and stages the one of the file.
func (d *Device) replace(keep *keeping, books workspace.Registry, book incomingBook, values map[string]string) error {
	known, _ := books.Get(book.ID)
	open := book.ID == books.ActiveID
	before, err := d.dataset(book.ID, open)
	if err != nil {
		return err
	}
	if err := d.guarded(open, before, book.ds, settings.ProblemFileMembers); err != nil {
		return err
	}
	if err := keep.add(known, before, open); err != nil {
		return err
	}
	if open {
		return nil // enter puts it in place
	}
	return d.stage(book.ID, book.ds, before, values)
}

func (in *incoming) find(bookID string) (incomingBook, bool) {
	at := slices.IndexFunc(in.books, func(b incomingBook) bool { return b.ID == bookID })
	if at < 0 {
		return incomingBook{}, false
	}
	return in.books[at], true
}

// fileNeedsOwner interprets a guard check during Read. Member-role refusals set NeedsOwner; viewer
// refusals are enforced by Accept rather than blocking the preview.
func (*Device) fileNeedsOwner(err error) (bool, error) {
	if err == nil || errors.Is(err, kernel.ErrForbidden) {
		return false, nil
	}
	var refused *kernel.InvalidError
	if errors.As(err, &refused) && slices.ContainsFunc(refused.Problems, func(p kernel.Problem) bool {
		return p.Code == settings.ProblemFileMembers
	}) {
		return true, nil
	}
	return false, err
}
