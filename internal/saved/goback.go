// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

// ErrNoWayBack means that no copy in the form of this version is on the device.
var ErrNoWayBack = errors.New("there is no household from before the newer version")

// GoBack returns what is written to put the households back as they were before a newer version of CashFlux
// saved them first. This version runs it, since only it can write its own form. now has everything on the
// device under everything that Snapshot reads, and under WorkspacesKey, ParkedPrefix and BeforePrefix.
//
// What the newer version saved is not thrown away: it goes into one copy under RecoveryPrefix and id. A
// workspace that the newer version made has no copy from before. It stays, and only the newer version opens
// it. All of it belongs into one transaction that compares now.
func GoBack(now map[string]string, generation, id string) (map[string]string, error) {
	var list workspace.Registry
	if raw := now[WorkspacesKey]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			return nil, fmt.Errorf("read the list of workspaces: %w", err)
		}
	}
	open, err := Workspace(now[WorkspacesKey])
	if err != nil {
		return nil, err
	}
	copies := make(map[string]Before)
	for name, raw := range now {
		workspace, ok := strings.CutPrefix(name, BeforeName(store.SchemaVersion, ""))
		if !ok || raw == "" {
			continue
		}
		var before Before
		if err := json.Unmarshal([]byte(raw), &before); err != nil {
			return nil, fmt.Errorf("read the copy of %s: %w", workspace, err)
		}
		copies[workspace] = before
	}
	next := open
	if _, ok := copies[open]; !ok && Version(now[DatasetKey]) > store.SchemaVersion {
		if next = first(list, copies); next == "" {
			return nil, ErrNoWayBack
		}
	}
	if len(copies) == 0 {
		return nil, ErrNoWayBack
	}
	values := map[string]string{RecoveryPrefix + id: Snapshot{Values: newest(now), Workspace: open}.Copy()}
	if next != open {
		values[WorkspacesKey] = encode(list.SetActive(next))
		values[ParkedPrefix+open] = encode(map[string]string{DatasetKey: now[DatasetKey]})
		values[ParkedPrefix+next] = ""
	}
	for workspace, before := range copies {
		values[BeforeName(store.SchemaVersion, workspace)] = ""
		if workspace == next {
			err = before.open(now, open, generation, values)
		} else {
			err = before.park(values)
		}
		if err != nil {
			return nil, fmt.Errorf("go back with %s: %w", workspace, err)
		}
	}
	return values, nil
}

// newest is what the newer version saved, without the copies that are put back.
func newest(now map[string]string) map[string]string {
	out := make(map[string]string, len(now))
	for name, value := range now {
		if value != "" && !strings.HasPrefix(name, BeforePrefix) && !strings.HasPrefix(name, RecoveryPrefix) {
			out[name] = value
		}
	}
	return out
}

// first returns a workspace of list that has a copy.
func first(list workspace.Registry, copies map[string]Before) string {
	for _, each := range list.Workspaces {
		if _, ok := copies[each.ID]; ok {
			return each.ID
		}
	}
	return ""
}

func encode(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

// dataset returns the household in b as an export.
func (b Before) dataset() ([]byte, error) {
	if raw, ok := b.Values[ParkedPrefix+b.Workspace]; ok {
		var bundle map[string]string
		if err := json.Unmarshal([]byte(raw), &bundle); err != nil {
			return nil, err
		}
		data, _, err := Dataset([]byte(bundle[DatasetKey]))
		return data, err
	}
	data, _, _, err := Snapshot{Values: b.Values, Workspace: b.Workspace}.Recover()
	return []byte(data), err
}

// open puts b in place as the household that is open.
func (b Before) open(now map[string]string, was, generation string, values map[string]string) error {
	data, err := b.dataset()
	if err != nil {
		return err
	}
	var journal []string
	for name := range now {
		if strings.HasPrefix(name, WorkspacePrefix(b.Workspace)) || strings.HasPrefix(name, WorkspacePrefix(was)) {
			journal = append(journal, name)
		}
	}
	for name, value := range Whole(b.Workspace, now[OwnerKey], generation, data, journal) {
		values[name] = value
	}
	return nil
}

// park puts b in place as a workspace that is not open. Its bundle stays as it was, if it was not open then.
func (b Before) park(values map[string]string) error {
	name := ParkedPrefix + b.Workspace
	if raw, ok := b.Values[name]; ok {
		values[name] = raw
		return nil
	}
	data, err := b.dataset()
	if err != nil {
		return err
	}
	values[name] = encode(map[string]string{DatasetKey: string(data)})
	return nil
}
