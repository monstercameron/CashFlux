// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"strings"

	"github.com/monstercameron/CashFlux/internal/store"
)

// SourceKey names the recovery copy from which the household was restored last.
const SourceKey = "cashflux:dataset:recovery-source"

// Repair puts a recovered household in the place of a damaged one.
type Repair struct {
	Values map[string]string
	// Conditions are the keys that must lie on the device as they were read.
	Conditions []string
	// Copy is what was there before. It is among the values too.
	Copy string
}

// Repair returns what is written after Recover found that the device needs it. place is where the copy of
// the damaged household goes.
func (s Snapshot) Repair(portable, generation, place string) Repair {
	conditions := []string{DatasetKey, HeadKey, GenerationKey, OwnerKey, WorkspacesKey, BackupKey}
	prefix := WorkspacePrefix(s.Workspace)
	var journal []string
	for key, value := range s.Values {
		if strings.HasPrefix(key, prefix) {
			// Existing tombstones need only a ciphertext condition. Re-encrypting empty padding adds no
			// recovery protection and makes repair cost grow with old journal history.
			if value != "" {
				journal = append(journal, key)
			}
			conditions = append(conditions, key)
		}
	}
	for key := range s.Errors {
		if strings.HasPrefix(key, prefix) {
			journal, conditions = append(journal, key), append(conditions, key)
		}
	}
	r := Repair{Values: Whole(s.Workspace, s.Values[OwnerKey], generation, []byte(portable), journal), Conditions: conditions, Copy: s.Copy()}
	r.Values[place] = r.Copy
	return r
}

// Repaired brings s to what lies on the device once r is written. The repaired chain is empty. Old
// records are kept only for recovery and must not cause another repair at every start.
func (s Snapshot) Repaired(r Repair) {
	for key, value := range r.Values {
		s.Values[key] = value
		delete(s.Errors, key)
	}
	prefix := WorkspacePrefix(s.Workspace)
	for key := range s.Values {
		if strings.HasPrefix(key, prefix) {
			delete(s.Values, key)
		}
	}
}

// Portable returns the exported household, if everything it consists of can be read. Unlike Recover it
// gives up nothing: the first damaged record is an error.
func (s Snapshot) Portable() (string, error) {
	checkpoint := s.Values[DatasetKey]
	head, _, err := s.Read(HeadKey)
	if err != nil {
		return "", err
	}
	records, err := Records(checkpoint, head, s.Values[GenerationKey], s.Workspace, s.Read)
	if err != nil {
		return "", err
	}
	if s.Open != nil {
		if checkpoint, err = s.Open(checkpoint); err != nil {
			return "", err
		}
	}
	return Portable(checkpoint, records)
}

// Sample returns the exported household and whether it is the example that comes with the app.
func (s Snapshot) Sample() (string, bool) {
	portable, _, _, err := s.Recover()
	if err != nil {
		return "", false
	}
	dataset, err := store.Import([]byte(portable))
	return portable, err == nil && dataset.KV["cashflux:sampleActive"] == "1"
}

// Fits reports whether a recovery copy is of this workspace and account. On a hosted device a copy that
// names no account fits nobody.
func (c RecoveryCopy) Fits(workspace, owner string, hosted bool) bool {
	return c.Format == "v1" && c.Workspace == workspace && c.Owner == owner && (c.Owner != "" || !hosted)
}

// Choice is the household that the recovery copies hold.
type Choice struct {
	// Portable is the exported household, or "" if there is none to choose.
	Portable string
	// Source is the key of the copy it is from.
	Source string
	// Several says that the copies hold different households. A person has to choose then.
	Several bool
}

// Choose looks for the one household in the recovery copies under prefix that is another than current.
// Copies of an earlier version have no generation, but their head still binds every record to the
// checkpoint. The time of a copy never decides.
func (s Snapshot) Choose(prefix, current string, hosted bool) Choice {
	var found Choice
	for key, raw := range s.Values {
		if !strings.HasPrefix(key, prefix) || strings.HasSuffix(key, ":reason") || raw == "" || key == s.Values[SourceKey] {
			continue
		}
		var c RecoveryCopy
		if json.Unmarshal([]byte(raw), &c) != nil || !c.Fits(s.Workspace, s.Values[OwnerKey], hosted) {
			continue
		}
		values := map[string]string{DatasetKey: c.Checkpoint, HeadKey: c.Head, GenerationKey: c.Generation, BackupKey: c.Backup}
		for record, value := range c.Records {
			if strings.HasPrefix(record, WorkspacePrefix(s.Workspace)) {
				values[record] = value
			}
		}
		portable, _, _, err := Snapshot{Values: values, Errors: map[string]error{}, Workspace: s.Workspace, Open: s.Open}.Recover()
		if err != nil {
			continue
		}
		if _, err := store.Import([]byte(portable)); err != nil || portable == current {
			continue
		}
		if found.Portable != "" && found.Portable != portable {
			return Choice{Several: true}
		}
		found = Choice{Portable: portable, Source: key}
	}
	return found
}

// Restore returns what is written to put a chosen household in the place of the open one, for the
// account owner. key is where the copy of the open one goes, which can hold changes as well.
func (s Snapshot) Restore(c Choice, owner, generation, key string) Repair {
	r := Repair{Values: Whole(s.Workspace, owner, generation, []byte(c.Portable), nil), Copy: s.Copy(),
		Conditions: []string{DatasetKey, HeadKey, GenerationKey, OwnerKey, WorkspacesKey, c.Source, SourceKey}}
	r.Values[SourceKey], r.Values[key] = c.Source, r.Copy
	return r
}
