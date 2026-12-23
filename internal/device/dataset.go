// SPDX-License-Identifier: MIT

package device

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/atrest"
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

// ownKeys are values of a dataset that belong to the device, besides those that must not be stored at
// all: they are in no file, and none is taken from one.
var ownKeys = []string{"cashflux:credvault", "cashflux:member-pins", "cashflux:applock", "cashflux:cred:openai"}

func ofDevice(name string) bool {
	return slices.Contains(ownKeys, name) || atrest.Classify(name) == atrest.ShouldNotPersist
}

// connections are the preferences about a server.
var connections = []string{"serverUrl", "serverToken", "serverCsrf"}

// portable returns ds without what belongs to the device.
func portable(ds store.Dataset) store.Dataset { return adopt(ds, store.Dataset{}) }

// adopt returns ds with the device's own values as they are in here.
func adopt(ds, here store.Dataset) store.Dataset {
	ds.Settings.OpenAIKey, ds.Settings.OpenAIBaseURL = here.Settings.OpenAIKey, here.Settings.OpenAIBaseURL
	ds.KV, ds.SettingsKV = withOwn(ds.KV, here.KV), withOwn(ds.SettingsKV, here.SettingsKV)
	return ds
}

// unconnected returns ds without the connection to a server. Everything else of the device stays.
func unconnected(ds store.Dataset) store.Dataset {
	own := ds
	own.KV, own.SettingsKV = maps.Clone(ds.KV), maps.Clone(ds.SettingsKV)
	delete(own.KV, prefsKey)
	delete(own.SettingsKV, prefsKey)
	return adopt(ds, own)
}

func withOwn(from, here map[string]string) map[string]string {
	out := make(map[string]string, len(from))
	for name, value := range from {
		if !ofDevice(name) {
			out[name] = value
		}
	}
	for name, value := range here {
		if ofDevice(name) {
			out[name] = value
		}
	}
	if raw := connected(out[prefsKey], here[prefsKey]); raw != "" {
		out[prefsKey] = raw
	} else {
		delete(out, prefsKey)
	}
	return out
}

// connected returns preferences with the connections of others. What cannot be read is left out,
// because nobody knows what is in it.
func connected(prefs, others string) string {
	fields, own := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	if json.Unmarshal([]byte(prefs), &fields) != nil {
		fields = map[string]json.RawMessage{}
	}
	if json.Unmarshal([]byte(others), &own) != nil {
		own = nil
	}
	for _, name := range connections {
		delete(fields, name)
		if value, ok := own[name]; ok {
			fields[name] = value
		}
	}
	if len(fields) == 0 {
		return ""
	}
	return encode(fields)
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
func (d *Device) complete(bookID string, open bool) (store.Dataset, []string, error) {
	var raw []byte
	if open {
		ds, err := d.open()
		if err != nil {
			return ds, nil, err
		}
		if raw, err = store.Export(ds); err != nil {
			return ds, nil, err
		}
	} else {
		text, err := d.closed(bookID)
		if err != nil {
			return store.Dataset{}, nil, err
		}
		raw = []byte(text)
	}
	full, failed := d.app.CompleteArtifactSnapshot(raw)
	if failed == nil {
		raw = full
	}
	ds, err := store.Import(raw)
	if err != nil || failed == nil {
		return ds, nil, err
	}
	return ds, d.fill(ds.Artifacts), nil
}

// fill adds what can be found of the files one by one, and names the others.
func (d *Device) fill(files []domain.Artifact) []string {
	var left []string
	for i, file := range files {
		if !artifacts.IsBinaryKind(file.Kind) || len(file.Bytes) > 0 || file.Size == 0 && file.BlobRef == nil {
			continue
		}
		raw, err := store.Export(store.Dataset{Artifacts: []domain.Artifact{file}})
		if err == nil {
			raw, err = d.app.CompleteArtifactSnapshot(raw)
		}
		var one store.Dataset
		if err == nil {
			one, err = store.Import(raw)
		}
		if err != nil || len(one.Artifacts) != 1 {
			left = append(left, file.Name)
			continue
		}
		files[i] = one.Artifacts[0]
	}
	return left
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
// before.
func (d *Device) enter(ds store.Dataset, values map[string]string) error {
	raw, err := store.Export(ds)
	if err != nil {
		return err
	}
	before := map[string]string{datasetKey: ""}
	for name := range values {
		before[name] = ""
	}
	for name := range before {
		if before[name], err = d.options.Drawer.Get(name); err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
	}
	values[datasetKey] = string(raw)
	if d.options.KeepUnsent != nil {
		if _, switching := values[booksKey]; !switching {
			if books, bErr := d.books(); bErr == nil {
				release := d.options.KeepUnsent(books.ActiveID, nil, true, values)
				defer release()
			}
		}
	}
	if err := d.save(values); err != nil {
		return err
	}
	if err := d.app.OpenJSON(raw); err != nil {
		if back := d.options.Drawer.Set(before); back != nil {
			return fmt.Errorf("open the household: %w (and what was saved is not back: %w)", err, back)
		}
		return fmt.Errorf("open the household: %w", err)
	}
	return d.turn()
}

// sameName compares names as a person reads them.
func sameName(a, b string) bool {
	a, b = strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " ")
	return a != "" && strings.EqualFold(a, b)
}
