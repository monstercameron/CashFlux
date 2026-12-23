// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/monstercameron/CashFlux/internal/store"
)

// RecoveryCopy retains the checkpoint AND its journal. Copying only the older checkpoint would make the
// existing recovery download incomplete. A future outer schema prevents normal dataset import from
// accepting this diagnostic bundle as an empty household.
type RecoveryCopy struct {
	SchemaVersion    int               `json:"schemaVersion"`
	Format           string            `json:"cashfluxRecordRecovery"`
	Workspace        string            `json:"workspace"`
	Owner            string            `json:"owner,omitempty"`
	Checkpoint       string            `json:"checkpoint"`
	Head             string            `json:"head"`
	Generation       string            `json:"generation,omitempty"`
	Backup           string            `json:"backup,omitempty"`
	ProtectedRecords map[string]string `json:"protectedRecords,omitempty"`
	Records          map[string]string `json:"records,omitempty"`
	ReadErrors       map[string]string `json:"readErrors,omitempty"`
}

// CopyForRecovery returns the recovery copy of a household whose dataset is raw, or raw itself if there
// is nothing else to keep. keys are all keys of the device.
func CopyForRecovery(raw, workspace string, keys []string, read func(string) (string, bool, error)) string {
	var existing struct {
		Format string `json:"cashfluxRecordRecovery"`
	}
	_ = json.Unmarshal([]byte(raw), &existing)
	if existing.Format != "" {
		return raw
	}
	head, _, headErr := read(HeadKey)
	_, recordFormat, _ := Dataset([]byte(raw))
	if !recordFormat && head == "" && headErr == nil {
		return raw
	}
	copy := RecoveryCopy{SchemaVersion: store.SchemaVersion + 1, Format: "v1", Workspace: workspace, Checkpoint: raw, Head: head, Records: map[string]string{}, ReadErrors: map[string]string{}}
	if headErr != nil {
		copy.ReadErrors[HeadKey] = headErr.Error()
	}
	if workspace == "" {
		copy.ReadErrors["workspace"] = "The workspace could not be resolved. The original protected rows have been kept."
	}
	prefix := WorkspacePrefix(workspace)
	for _, key := range keys {
		if workspace == "" || !strings.HasPrefix(key, prefix) {
			continue
		}
		value, present, err := read(key)
		if err != nil {
			copy.ReadErrors[key] = err.Error()
			continue
		}
		if present {
			copy.Records[key] = value
		}
	}
	encoded, err := json.Marshal(copy)
	if err != nil {
		return raw
	}
	return string(encoded)
}

// Copy returns everything in s: what could be read as it is, and the rest as it lies on the device. It is
// kept before a repair. Whoever fills s leaves out what no copy may hold, such as keys and sign-ins.
func (s Snapshot) Copy() string {
	keys := make([]string, 0, len(s.Values)+len(s.Errors))
	for key := range s.Values {
		keys = append(keys, key)
	}
	for key := range s.Errors {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var copy RecoveryCopy
	_ = json.Unmarshal([]byte(CopyForRecovery(s.Values[DatasetKey], s.Workspace, keys, s.Read)), &copy)
	copy.SchemaVersion, copy.Format, copy.Workspace = store.SchemaVersion+1, "v1", s.Workspace
	copy.Checkpoint, copy.Head, copy.Generation, copy.Backup = s.Values[DatasetKey], s.Values[HeadKey], s.Values[GenerationKey], s.Values[BackupKey]
	copy.Owner = s.Values[OwnerKey]
	if copy.ReadErrors == nil {
		copy.ReadErrors = map[string]string{}
	}
	if copy.Records == nil {
		copy.Records = map[string]string{}
	}
	for key, value := range s.Values {
		switch key {
		case DatasetKey, HeadKey, GenerationKey, BackupKey, OwnerKey: // they have a place of their own
		default:
			copy.Records[key] = value
		}
	}
	copy.ProtectedRecords = map[string]string{}
	for key, err := range s.Errors {
		copy.ReadErrors[key] = err.Error()
		if raw, present := s.stored(key); present {
			copy.ProtectedRecords[key] = raw
		}
	}
	raw, _ := json.Marshal(copy)
	return string(raw)
}

func (s Snapshot) stored(key string) (string, bool) {
	if s.Stored == nil {
		return "", false
	}
	return s.Stored(key)
}
