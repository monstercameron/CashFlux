// SPDX-License-Identifier: MIT

package device

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// contents is how much is in a workspace.
type contents struct {
	amounts settings.Amounts
	newest  time.Time // the day of the newest transaction
	bare    bool      // nobody has entered anything yet
}

func contentsOf(ds store.Dataset) contents {
	out := contents{amounts: settings.Amounts{
		Workspaces: 1, Accounts: len(ds.Accounts), Transactions: len(ds.Transactions), Budgets: len(ds.Budgets), Goals: len(ds.Goals), Files: len(ds.Artifacts),
	}, bare: bare(ds)}
	for _, t := range ds.Transactions {
		if t.Date.After(out.newest) {
			out.newest = t.Date
		}
	}
	if !out.newest.IsZero() {
		out.newest = dateutil.DayStart(out.newest)
	}
	return out
}

// IsBare reports whether ds has no records besides the person and the history that every household has.
func IsBare(ds store.Dataset) bool { return bare(ds) }

// bare reports whether ds has no records besides the person and the history that every household has. It
// looks at all kinds, also at those that are added later: a household can begin with its bills or a trip.
func bare(ds store.Dataset) bool {
	ds.AuditEntries = nil
	if len(ds.Members) == 1 {
		ds.Members = nil
	}
	records := reflect.ValueOf(ds)
	for i := range records.NumField() {
		if kind := records.Field(i); kind.Kind() == reflect.Slice && kind.Len() > 0 {
			return false
		}
	}
	return true
}

func add(a, b settings.Amounts) settings.Amounts {
	return settings.Amounts{
		Workspaces: a.Workspaces + b.Workspaces, Accounts: a.Accounts + b.Accounts, Transactions: a.Transactions + b.Transactions,
		Budgets: a.Budgets + b.Budgets, Goals: a.Goals + b.Goals, Files: a.Files + b.Files,
	}
}

func compare(name string, now, after contents) settings.Comparison {
	return settings.Comparison{
		Workspace: name, Now: now.amounts, After: after.amounts, NewestNow: now.newest, NewestAfter: after.newest,
		Earlier:       after.newest.Before(now.newest),
		Fewer:         max(0, now.amounts.Transactions-after.amounts.Transactions),
		FewerAccounts: max(0, now.amounts.Accounts-after.amounts.Accounts),
	}
}

// portable returns ds without what belongs to the device.
func portable(ds store.Dataset) store.Dataset {
	ds = apart(ds)
	appstate.LeaveOut(&ds)
	settings.NoteRestored(ds.SettingsKV, settings.Restored{}) // a file does not say what was put in place before
	return ds
}

// restored returns ds with the note that it takes the place of a household, as it was when the backup was made.
func (d *Device) restored(ds store.Dataset, made time.Time) store.Dataset {
	ds = apart(ds)
	if ds.SettingsKV == nil {
		ds.SettingsKV = make(map[string]string)
	}
	note := settings.Restored{At: d.app.ClockNow(), Made: made}
	if d.options.Called != nil {
		note.Device = d.options.Called()
	}
	settings.NoteRestored(ds.SettingsKV, note)
	return ds
}

// adopt returns ds with the device's own values as they are in here.
func adopt(ds, here store.Dataset) store.Dataset {
	ds = apart(ds)
	appstate.KeepOwn(&ds, here)
	return ds
}

// unconnected returns ds without the connection to a server. Everything else of the device stays.
func unconnected(ds store.Dataset) store.Dataset {
	own := apart(ds)
	delete(own.KV, prefsKey)
	delete(own.SettingsKV, prefsKey)
	return adopt(ds, own)
}

// apart returns ds with saved values of its own, so that a change of them leaves those of ds alone.
func apart(ds store.Dataset) store.Dataset {
	ds.KV, ds.SettingsKV = maps.Clone(ds.KV), maps.Clone(ds.SettingsKV)
	return ds
}

// open returns the open workspace as it is, without the key of the AI service, and its dataset.
func (d *Device) open() (store.Dataset, error) {
	ds, err := d.app.Store().Snapshot()
	if err != nil {
		return ds, fmt.Errorf("read the household: %w", err)
	}
	ds.Settings.OpenAIKey = ""
	return ds, nil
}

// complete returns the workspace with this id with its files in it, and the names of files that are
// not on the device.
func (d *Device) complete(ctx context.Context, bookID string, open bool) (store.Dataset, []string, error) {
	ds, err := d.dataset(bookID, open)
	if err != nil {
		return ds, nil, err
	}
	return ds, d.fill(ctx, ds.Artifacts), nil
}

// fill puts the contents that the device keeps outside the records into files, and names those that it
// cannot hand out.
func (d *Device) fill(ctx context.Context, files []domain.Artifact) []string {
	var left []string
	for i, file := range files {
		if !outside(file) {
			continue
		}
		data, ok := d.contents(ctx, file)
		if !ok {
			left = append(left, file.Name)
			continue
		}
		files[i].Bytes = data
	}
	return left
}

// outside reports whether the contents of a file are not in its record.
func outside(file domain.Artifact) bool {
	return artifacts.KeepsFile(file) && len(file.Bytes) == 0 && (file.Size > 0 || file.BlobRef != nil)
}

// contents returns what the device keeps of a file, and false when it is missing, damaged or another one.
func (d *Device) contents(ctx context.Context, file domain.Artifact) ([]byte, bool) {
	if d.options.Files == nil {
		return nil, false
	}
	kept, err := d.options.Files.Get(ctx, file.ID)
	if err != nil || len(kept.Data) == 0 || file.Size > 0 && len(kept.Data) != file.Size || !digestMatches(file.Digest, kept.Data) {
		return nil, false
	}
	return kept.Data, true
}

// digestMatches verifies data against a recorded SHA-256 digest in either raw 64-hex form
// (as docfile.Record writes) or "sha256:<64-hex>" form. Empty or unsupported legacy digests
// are left unchecked.
func digestMatches(recorded string, data []byte) bool {
	hexDigest := strings.TrimSpace(recorded)
	if len(hexDigest) >= 7 && strings.EqualFold(hexDigest[:7], "sha256:") {
		hexDigest = hexDigest[7:]
	}
	if len(hexDigest) != sha256.Size*2 {
		return true
	}
	want, err := hex.DecodeString(hexDigest)
	if err != nil {
		return true
	}
	got := sha256.Sum256(data)
	return bytes.Equal(got[:], want)
}

// closed returns the saved dataset of a workspace that is not open.
func (d *Device) closed(bookID string) (string, error) {
	bundle, err := d.bundle(bookID)
	if err != nil {
		return "", err
	}
	if bundle[datasetKey] == "" {
		return "", fmt.Errorf("workspace %s: its records are not on the device", bookID)
	}
	return bundle[datasetKey], nil
}

// bundle returns what is saved for a workspace that is not open. Earlier versions kept more in it than
// the dataset, which stays.
func (d *Device) bundle(bookID string) (map[string]string, error) {
	out := make(map[string]string)
	return out, d.load(bookPrefix+bookID, &out)
}

// sizeOf counts a workspace that is not open.
func (d *Device) sizeOf(bookID string) (contents, error) {
	if known, ok := d.sizes[bookID]; ok {
		return known, nil
	}
	raw, err := d.closed(bookID)
	if err != nil {
		return contents{}, err
	}
	ds, err := store.Import([]byte(raw))
	if err != nil {
		return contents{}, err
	}
	d.sizes[bookID] = contentsOf(ds)
	return d.sizes[bookID], nil
}

// enter saves the values and puts ds in place of the open workspace. When that fails, everything is as
// before. It fails with store.ErrStaleCommit when the open workspace has changed since the command began:
// saving takes a while, and what was entered meanwhile is not in what the command keeps.
//
// bookID is the workspace that has ds in place of its own household from now on, "" when another workspace
// opens as it is.
func (d *Device) enter(bookID string, ds store.Dataset, values map[string]string) error {
	raw, err := store.Export(ds)
	if err != nil {
		return err
	}
	values[datasetKey] = string(raw)
	if bookID != "" {
		release, err := d.noteWhole(bookID, values)
		if err != nil {
			return err
		}
		defer release()
	}
	before := make(map[string]string, len(values))
	for name := range values {
		if before[name], err = d.options.Drawer.Get(name); err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
	}
	if err := d.save(values); err != nil {
		return err
	}
	through, err := d.app.OpenJSONAt(raw, d.began)
	if err != nil {
		if back := d.putBack(before); back != nil {
			return fmt.Errorf("open the household: %w (and what was saved is not back: %w)", err, back)
		}
		return fmt.Errorf("open the household: %w", err)
	}
	d.turned = true
	d.took(context.Background(), through)
	return nil
}

// noteWhole notes that the household of a workspace is another one now, so that the other devices get it
// like every other whole copy. The caller saves values and calls release then.
func (d *Device) noteWhole(bookID string, values map[string]string) (release func(), err error) {
	if d.options.KeepUnsent == nil {
		return func() {}, nil
	}
	return d.options.KeepUnsent(bookID, nil, true, values)
}

// stage puts ds in place of the household of a workspace that is not open. The note is released at once,
// because several workspaces can come with one file and nobody writes the notes of one that is not open.
func (d *Device) stage(bookID string, ds, before store.Dataset, values map[string]string) error {
	bundle, err := d.bundle(bookID)
	if err != nil {
		return err
	}
	values[bookPrefix+bookID] = bundled(bundle, adopt(ds, before))
	release, err := d.noteWhole(bookID, values)
	if err == nil {
		release()
	}
	return err
}

// putBack writes the values that enter has written over. No household there before means that the open one
// was never saved. It is saved now, because writing none deletes the household.
func (d *Device) putBack(before map[string]string) error {
	if before[datasetKey] == "" {
		here, err := d.open()
		if err != nil {
			return err
		}
		raw, err := store.Export(here)
		if err != nil {
			return err
		}
		before[datasetKey] = string(raw)
	}
	return d.options.Drawer.Set(before)
}

// sameName compares names as a person reads them.
func sameName(a, b string) bool {
	return catname.EqualNames(a, b)
}
