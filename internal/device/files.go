// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/emergencypack"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/memberrole"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/supportbundle"
)

const (
	lastBackupKey = "cashflux:lastBackupAt" // in the dataset, where the kernel reads it
	themeKey      = "cashflux:theme"
	lookKey       = "cashflux:look"
	jsonType      = "application/json"
)

// lookFile is the look as a file.
type lookFile struct {
	CashFluxLook int             `json:"cashfluxLook"`
	Look         json.RawMessage `json:"look,omitempty"`
	Theme        json.RawMessage `json:"theme,omitempty"`
}

// bookFile is a workspace as a file, as earlier versions wrote it.
type bookFile struct {
	Version int               `json:"version"`
	Name    string            `json:"name"`
	Color   string            `json:"color,omitempty"`
	Bundle  map[string]string `json:"bundle"`
}

const bookFileVersion = 1

// HasFiles reports that this device supports the files and erase sections without
// reading workspace contents or querying storage persistence.
func (d *Device) HasFiles(context.Context) error { return nil }

// Safety is that of settings.Files. The kernel adds Today, CanEdit and Findings.
func (d *Device) Safety(ctx context.Context) (settings.Safety, error) {
	sync, err := d.syncStatus(ctx)
	if err != nil {
		return settings.Safety{}, err
	}
	state, err := ask(d, d.state)
	if err != nil {
		return settings.Safety{}, err
	}
	lasting := d.lasting(ctx, state) // it can take a while, and nothing waits for it
	return ask(d, func() (settings.Safety, error) {
		books, err := d.books()
		if err != nil {
			return settings.Safety{}, err
		}
		here, err := d.everything()
		if err != nil {
			return settings.Safety{}, err
		}
		copies, err := d.copies()
		if err != nil {
			return settings.Safety{}, err
		}
		now, err := d.state()
		if err != nil {
			return settings.Safety{}, err
		}
		open, _ := books.Active()
		out := settings.Safety{
			Household: open.Name, Lasting: lasting, Here: here, Copies: shown(copies, books),
			Backup: settings.LastBackup{At: now.BackedUp, Encrypted: now.Encrypted},
			Synced: sync.State != settings.SyncOff && sync.State != settings.SyncSetup && sync.State != settings.SyncSample,
		}
		if raw, ok := d.app.GetKV(sampleKey); ok {
			out.Sample = raw == "1"
		}
		// An earlier version kept it in the household only.
		if raw, ok := d.app.GetSettingKV(lastBackupKey); ok {
			if at, err := time.Parse(time.RFC3339, raw); err == nil && at.After(out.Backup.At) {
				out.Backup = settings.LastBackup{At: at}
			}
		}
		return out, nil
	})
}

// everything counts what is in all workspaces.
func (d *Device) everything() (settings.Amounts, error) {
	books, err := d.books()
	if err != nil {
		return settings.Amounts{}, err
	}
	var out settings.Amounts
	for _, book := range books.Workspaces {
		size, err := d.size(book.ID, book.ID == books.ActiveID)
		if err != nil {
			return out, err
		}
		out = add(out, size.amounts)
	}
	return out, nil
}

func (d *Device) size(bookID string, open bool) (contents, error) {
	if !open {
		return d.sizeOf(bookID)
	}
	return d.openSize(), nil
}

// openSize counts the open workspace.
func (d *Device) openSize() contents {
	return contentsOf(store.Dataset{
		Accounts: d.app.Accounts(), Transactions: d.app.Transactions(), Budgets: d.app.Budgets(), Goals: d.app.Goals(), Artifacts: d.app.Artifacts(),
	})
}

// Backup is that of settings.Files.
func (d *Device) Backup(ctx context.Context, passphrase string) (settings.File, error) {
	passphrase = strings.TrimSpace(passphrase)
	if problem := settings.PassphraseProblem(passphrase); passphrase != "" && problem != "" {
		return settings.File{}, invalid("passphrase", problem, settings.LeastPassphrase)
	}
	return ask(d, func() (settings.File, error) {
		books, err := d.books()
		if err != nil {
			return settings.File{}, err
		}
		out := settings.File{ID: newID(), Type: jsonType, Name: "cashflux-backup-" + d.today() + ".json"}
		envelope := backup.Envelope{WorkspaceRegistry: encode(books)}
		for _, book := range books.Workspaces {
			ds, left, err := d.complete(ctx, book.ID, book.ID == books.ActiveID)
			if err != nil {
				return settings.File{}, fmt.Errorf("back up: %w", err)
			}
			ds = portable(ds)
			raw, err := store.Export(ds)
			if err != nil {
				return settings.File{}, err
			}
			envelope.Datasets, out.Left = append(envelope.Datasets, string(raw)), append(out.Left, left...)
			if book.ID == books.ActiveID {
				envelope.Appearance = backup.Appearance{Theme: ds.SettingsKV[themeKey], Prefs: ds.SettingsKV[prefsKey]}
			}
		}
		if out.Data, err = backup.MarshalEnvelope(envelope); err != nil {
			return settings.File{}, err
		}
		if err := checkExportSize(out.Data); err != nil {
			return settings.File{}, err
		}
		if passphrase != "" {
			if out.Data, err = seal(out.Data, passphrase); err != nil {
				return settings.File{}, err
			}
			if err := checkExportSize(out.Data); err != nil {
				return settings.File{}, err
			}
			out.Type, out.Name = "application/octet-stream", "cashflux-backup-"+d.today()+".cfbak"
		}
		d.handed[out.ID] = passphrase != ""
		return out, nil
	})
}

// today is the day for the name of a file.
func (d *Device) today() string { return d.app.ClockNow().Format(time.DateOnly) }

// Handed is that of settings.Files.
func (d *Device) Handed(ctx context.Context, fileID string) error {
	return d.handedFile(ctx, fileID, true)
}

// HandedLocal records that the browser took a backup in device-local state only, without writing to
// the household dataset.
func (d *Device) HandedLocal(ctx context.Context, fileID string) error {
	return d.handedFile(ctx, fileID, false)
}

func (d *Device) handedFile(ctx context.Context, fileID string, recordHousehold bool) error {
	return d.do(ctx, "handed", func() error {
		encrypted, ok := d.handed[fileID]
		if !ok {
			return kernel.ErrNotFound
		}
		now := d.app.ClockNow()
		if err := d.setState(func(s *state) { s.BackedUp, s.Encrypted = now, encrypted }); err != nil {
			return err
		}
		if recordHousehold {
			if err := d.app.SetSettingKV(lastBackupKey, now.Format(time.RFC3339)); err != nil {
				return fmt.Errorf("remember the backup: %w", err)
			}
		}
		delete(d.handed, fileID)
		return nil
	})
}

// Export is that of settings.Files.
func (d *Device) Export(ctx context.Context, kind settings.ExportKind) (settings.File, error) {
	return ask(d, func() (settings.File, error) {
		file := func(name, kind string, data []byte, err error) (settings.File, error) {
			if err != nil {
				return settings.File{}, fmt.Errorf("export: %w", err)
			}
			before, after, _ := strings.Cut(name, ".")
			return settings.File{ID: newID(), Name: "cashflux-" + before + "-" + d.today() + "." + after, Type: kind, Data: data}, nil
		}
		switch kind {
		case settings.ExportTransactions:
			data, err := d.app.ExportCSV()
			return file("transactions.csv", "text/csv", data, err)
		case settings.ExportEmergency:
			pack := d.app.BuildEmergencyPack(emergencyOwner(d.app.Members()), "", nil, d.hasSignIns(ctx), d.app.ClockNow())
			return file("emergency.html", "text/html", []byte(emergencypack.RenderHTML(pack)), nil)
		case settings.ExportLook:
			data, err := d.lookFile()
			return file("look.json", jsonType, data, err)
		case settings.ExportLog:
			return file("log.md", "text/markdown", []byte(d.log()), nil)
		case settings.ExportAllCSV:
			ds, err := d.open()
			if err != nil {
				return settings.File{}, err
			}
			data, err := store.ExportAllCSV(portable(ds))
			return file("all-csv.zip", "application/zip", data, err)
		case settings.ExportJSON, settings.ExportSQLite:
			return d.exportAll(ctx, kind, file)
		}
		return settings.File{}, invalid("kind", settings.ProblemUnknown)
	})
}

func (d *Device) exportAll(ctx context.Context, kind settings.ExportKind, file func(name, kind string, data []byte, err error) (settings.File, error)) (settings.File, error) {
	ds, left, err := d.complete(ctx, "", true)
	if err != nil {
		return settings.File{}, err
	}
	ds = portable(ds)
	var (
		out  settings.File
		data []byte
	)
	if kind == settings.ExportJSON {
		data, err = store.Export(ds)
		out, err = file("household.json", jsonType, data, err)
	} else {
		data, err = database(ds)
		out, err = file("household.sqlite", "application/vnd.sqlite3", data, err)
	}
	if err != nil {
		return settings.File{}, err
	}
	if err := checkExportSize(out.Data); err != nil {
		return settings.File{}, err
	}
	out.Left = left
	return out, nil
}

func database(ds store.Dataset) (out []byte, err error) {
	db, err := store.NewMemory()
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := db.Load(ds); err != nil {
		return nil, err
	}
	return db.SerializeSQLite()
}

func (d *Device) hasSignIns(ctx context.Context) bool {
	lock, err := d.LockStatus(ctx)
	return err == nil && len(lock.SignIns) > 0
}

// emergencyOwner names the household owner for the emergency pack: the first
// member whose effective role (via memberrole) is owner, falling back to the
// first member when none is an owner. This intentionally differs from today's
// app (internal/app/settings.go), which used Members()[0] regardless of role.
func emergencyOwner(members []domain.Member) string {
	ordered := memberrole.Ordered(members)
	if len(ordered) == 0 {
		return ""
	}
	roles := memberrole.Roles(ordered)
	for _, m := range ordered {
		if roles[m.ID] == domain.RoleOwner {
			return m.Name
		}
	}
	return ordered[0].Name
}

func (d *Device) lookFile() ([]byte, error) {
	look, err := settings.LookForFile(d.setting)
	if err != nil {
		return nil, err
	}
	out := lookFile{CashFluxLook: 1, Look: look}
	if raw := d.setting(themeKey); json.Valid([]byte(raw)) {
		out.Theme = json.RawMessage(raw)
	}
	return json.MarshalIndent(out, "", "  ")
}

// setting returns a stored setting of the open household, or nothing.
func (d *Device) setting(name string) string {
	raw, _ := d.app.GetSettingKV(name)
	return raw
}

// log is what somebody needs who looks for a fault. It counts records and names none.
func (d *Device) log() string {
	in := supportbundle.Input{
		AppVersion: d.options.Version, At: d.app.ClockNow(),
		Counts: map[string]int{
			"accounts": len(d.app.Accounts()), "transactions": len(d.app.Transactions()), "budgets": len(d.app.Budgets()), "goals": len(d.app.Goals()),
		},
	}
	entries := d.app.LogRing().Entries()
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Level >= slog.LevelError {
			in.RecentErrors = append(in.RecentErrors, supportbundle.Redact(entries[i].Message))
		}
	}
	return supportbundle.Build(in)
}

// Checks is that of settings.Files. The kernel adds the records.
func (d *Device) Checks(ctx context.Context) ([]settings.Finding, error) {
	return ask(d, func() ([]settings.Finding, error) {
		var out []settings.Finding
		saved, _ := d.app.GetKV(artifacts.PlacesKey)
		places, away := artifacts.ReadPlaces(saved), map[settings.FindingKind]int{}
		for _, file := range d.app.Artifacts() {
			if !outside(file) {
				continue
			}
			if _, ok := d.contents(ctx, file); ok {
				continue
			}
			if kind := d.awayAs(ctx, file.ID, places); kind != "" {
				away[kind]++
				continue
			}
			out = append(out, settings.Finding{ID: "file:" + file.ID, Kind: settings.FindingNoFile, Name: file.Name, Count: 1, Href: "/artifacts?open=" + url.QueryEscape(file.ID)})
		}
		for _, kind := range []settings.FindingKind{settings.FindingElsewhere, settings.FindingNotHere} {
			if count := away[kind]; count > 0 {
				out = append(out, settings.Finding{ID: "files:" + string(kind), Kind: kind, Count: count, Href: "/artifacts?show=elsewhere"})
			}
		}
		return out, nil
	})
}

// awayAs returns the calm finding for a file that is not here and was not lost here, as far as the device
// knows. It returns "" for one that is lost or damaged here.
func (d *Device) awayAs(ctx context.Context, fileID string, places artifacts.Places) settings.FindingKind {
	if d.options.Files == nil {
		return ""
	}
	if _, err := d.options.Files.Get(ctx, fileID); !errors.Is(err, kernel.ErrNotFound) {
		return ""
	}
	switch places.Of(fileID) {
	case artifacts.CameAlone:
		return settings.FindingElsewhere
	case artifacts.WasHere:
		return ""
	}
	return settings.FindingNotHere
}

// LookForUpdate is that of settings.Files.
func (d *Device) LookForUpdate(ctx context.Context) (settings.Update, error) {
	out := settings.Update{Version: d.options.Version}
	if d.options.Update == nil {
		return out, nil
	}
	newer, err := d.options.Update(ctx)
	if err != nil {
		return out, invalid("", settings.ProblemUnreachable)
	}
	if newer != d.options.Version {
		out.Newer = newer
	}
	return out, nil
}
