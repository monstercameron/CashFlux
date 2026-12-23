// SPDX-License-Identifier: MIT

package keep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

// ErrEarlier means that the household is back in the form of an earlier version, while this window has it
// in a newer one: somebody went back to that version. This window must not bring the newer form back.
var ErrEarlier = errors.New("keep: the household is back in the form of an earlier version of CashFlux")

// older reports whether a household has the form of an earlier version, which cannot read what this one
// writes.
func older(version int) bool { return version > 0 && version < store.SchemaVersion }

// Before returns when the oldest copy was made that the version before this one could go back to, or zero
// without one. What was entered earlier is in all of them. The first save in the form of this version makes
// them, so there is none while an app that was just updated has not saved.
func (p *Place) Before(ctx context.Context) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	now, err := p.disk.Read(ctx, nil, []string{saved.BeforeName(store.SchemaVersion-1, "")})
	if err != nil {
		return time.Time{}, err
	}
	for name, err := range now.Errors {
		return time.Time{}, fmt.Errorf("keep: read %s: %w", name, err)
	}
	var first time.Time
	for name, raw := range now.Values {
		var copied saved.Before
		if err := json.Unmarshal([]byte(raw), &copied); err != nil {
			return time.Time{}, fmt.Errorf("keep: read %s: %w", name, err)
		}
		if first.IsZero() || copied.At.Before(first) {
			first = copied.At
		}
	}
	return first, nil
}

// plain undoes the passcode encryption of early versions if that is possible.
func (p *Place) plain(raw string) string {
	if p.unlock == nil || !cryptobox.IsEnvelope([]byte(raw)) {
		return raw
	}
	opened, err := p.unlock(raw)
	if err != nil {
		return raw
	}
	return opened
}

// copyBefore adds to values, which replace the household with these known records, a copy of it as it
// is, if an earlier version saved it. In that way the first save in a newer form keeps the old one, in the
// same transaction. Later ones find the newer form and leave the copy alone.
func (p *Place) copyBefore(ctx context.Context, workspace string, known, values map[string]string) error {
	if !older(saved.Version(p.plain(known[saved.DatasetKey]))) {
		return nil
	}
	// The write compares the known records, and those name the journal, so that the copy is what it replaces.
	now, err := p.disk.Read(ctx, household, []string{saved.WorkspacePrefix(workspace)})
	if err != nil {
		return err
	}
	for name, err := range now.Errors {
		return fmt.Errorf("keep: copy %s: %w", name, err) // the next start repairs it, and keeps what is left
	}
	if !same(known, now.Values) {
		return ErrChanged
	}
	p.addBefore(workspace, now.Values, values)
	return nil
}

// addBefore is copyBefore with the records at hand. Without a workspace nobody can say whose they are.
func (p *Place) addBefore(workspace string, records, values map[string]string) {
	raw := p.plain(records[saved.DatasetKey])
	version := saved.Version(raw)
	if !older(version) || workspace == "" {
		return
	}
	kept := maps.Clone(records)
	maps.DeleteFunc(kept, func(name, value string) bool {
		return value == "" || name != saved.BackupKey && !slices.Contains(household, name) && !strings.HasPrefix(name, saved.WorkspacePrefix(workspace))
	})
	kept[saved.DatasetKey] = raw // no journal follows one that was closed with a passcode
	values[saved.BeforeName(version, workspace)] = saved.Before{Version: version, Workspace: workspace, At: p.now().UTC(), Values: kept}.Encode()
}

// keepBefore adds to write, which is about to be written for values, the copies of all workspaces in it that
// have an earlier form, and takes away those of workspaces that a person deletes.
func (p *Place) keepBefore(ctx context.Context, values, write map[string]string) error {
	raw, whole := values[saved.DatasetKey]
	list, listed := values[saved.WorkspacesKey]
	if whole && raw == "" {
		if !listed || list != "" {
			return nil
		}
		return p.dropAll(ctx, write) // everything is deleted
	}
	for name := range values {
		p.copyParked(name, write)
	}
	if listed {
		p.dropBefore(list, write)
	}
	if !whole {
		return nil
	}
	return p.copyBefore(ctx, p.seen.Workspace, p.seen.known, write)
}

// copyParked is copyBefore for a workspace that is not open and lies under name.
func (p *Place) copyParked(name string, write map[string]string) {
	id, ok := strings.CutPrefix(name, saved.ParkedPrefix)
	var bundle map[string]string
	if !ok || json.Unmarshal([]byte(p.others[name]), &bundle) != nil {
		return
	}
	if version := saved.Version(bundle[saved.DatasetKey]); older(version) {
		write[saved.BeforeName(version, id)] = saved.Before{Version: version, Workspace: id, At: p.now().UTC(), Values: map[string]string{name: p.others[name]}}.Encode()
	}
}

// dropBefore takes away the copies of the workspaces that are not in list any more.
func (p *Place) dropBefore(list string, write map[string]string) {
	var before, after workspace.Registry
	if json.Unmarshal([]byte(p.others[saved.WorkspacesKey]), &before) != nil || json.Unmarshal([]byte(list), &after) != nil {
		return
	}
	for _, each := range before.Workspaces {
		if after.Has(each.ID) {
			continue
		}
		for version := 1; version < store.SchemaVersion; version++ {
			write[saved.BeforeName(version, each.ID)] = ""
		}
	}
}

func (p *Place) dropAll(ctx context.Context, write map[string]string) error {
	all, err := p.disk.Read(ctx, nil, []string{saved.BeforePrefix})
	if err != nil {
		return err
	}
	for name := range all.Values {
		write[name] = ""
	}
	for name := range all.Errors {
		write[name] = ""
	}
	return nil
}

// again reads the household like look, for a window that shows one already. It does not go back to an
// earlier form, and reports ErrGone when a previously saved household has vanished without known erase.
func (p *Place) again(ctx context.Context) (Seen, error) {
	if p.erased {
		return Seen{}, ErrErased
	}
	seen, _, err := p.look(ctx)
	if err == nil && p.had() && seen.Dataset == nil {
		p.open, p.gone = false, true
		return Seen{}, ErrGone
	}
	if err == nil && saved.Version(p.seen.known[saved.DatasetKey]) == store.SchemaVersion && older(saved.Version(p.plain(seen.known[saved.DatasetKey]))) {
		return Seen{}, ErrEarlier
	}
	return seen, err
}
