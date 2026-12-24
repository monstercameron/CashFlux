// SPDX-License-Identifier: MIT

package saved

import "github.com/monstercameron/CashFlux/internal/store"

// Whole returns what is written to put a household on the device: a new checkpoint with its backup, and
// nothing left of the journal before it, whose keys are journal. All of it belongs into one transaction,
// or a window that closes in between leaves half of it.
func Whole(workspace, owner, generation string, dataset []byte, journal []string) map[string]string {
	return whole(store.SchemaVersion, workspace, owner, generation, dataset, journal)
}

// WholeAsItWas is Whole for a household that an earlier version exported. It stays in that form, so that
// the earlier version can still open it.
func WholeAsItWas(workspace, owner, generation string, dataset []byte, journal []string) map[string]string {
	version := Version(string(dataset))
	if version == 0 {
		version = store.SchemaVersion
	}
	return whole(version, workspace, owner, generation, dataset, journal)
}

func whole(version int, workspace, owner, generation string, dataset []byte, journal []string) map[string]string {
	values := make(map[string]string, len(journal)+4)
	for _, key := range journal {
		values[key] = ""
	}
	raw := checkpoint(version, dataset, generation)
	values[DatasetKey], values[HeadKey], values[GenerationKey] = raw, "", generation
	values[BackupKey] = Backup{Workspace: workspace, Checkpoint: raw, Owner: owner}.Encode()
	return values
}

// Erased returns what is written to take a household off the device, with its journal.
func Erased(journal []string) map[string]string {
	values := map[string]string{DatasetKey: "", HeadKey: "", GenerationKey: "", BackupKey: ""}
	for _, key := range journal {
		values[key] = ""
	}
	return values
}
