// SPDX-License-Identifier: MIT

package saved

// Whole returns what is written to put a household on the device: a new checkpoint with its backup, and
// nothing left of the journal before it, whose keys are journal. All of it belongs into one transaction,
// or a window that closes in between leaves half of it.
func Whole(workspace, owner, generation string, dataset []byte, journal []string) map[string]string {
	values := make(map[string]string, len(journal)+4)
	for _, key := range journal {
		values[key] = ""
	}
	checkpoint := Checkpoint(dataset, generation)
	values[DatasetKey], values[HeadKey], values[GenerationKey] = checkpoint, "", generation
	values[BackupKey] = Backup{Workspace: workspace, Checkpoint: checkpoint, Owner: owner}.Encode()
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
