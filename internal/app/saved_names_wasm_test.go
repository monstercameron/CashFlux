// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// The names by which the tests here call the saved form of a household. The app itself takes whole
// steps from internal/saved.

const journalCheckpointRecordLimit = saved.JournalLimit

type (
	datasetRecordHead = saved.Head
	datasetRecordNode = saved.Node
)

func encodeRecordCheckpoint(dataset []byte) string { return saved.Checkpoint(dataset, "") }

func checkpointDatasetJSON(raw []byte) ([]byte, bool, error) { return saved.Dataset(raw) }

func recordWorkspacePrefix(workspace string) string { return saved.WorkspacePrefix(workspace) }

func shouldCheckpointJournal(initialized, forced bool, journalRecords int) bool {
	return saved.NeedsCheckpoint(initialized, forced, journalRecords)
}

func readDatasetRecords(raw, headRaw, generation, workspace string, read func(string) (string, bool, error)) ([]store.RecordChange, error) {
	return saved.Records(raw, headRaw, generation, workspace, read)
}

func journalKeysFromHead(head datasetRecordHead, workspace string, read func(string) (string, bool, error)) ([]string, error) {
	return saved.JournalKeys(head, workspace, read)
}

func portableDatasetFromRecords(checkpoint string, records []store.RecordChange) (string, error) {
	return saved.Portable(checkpoint, records)
}

func changeRecords(workspaceID string) []string {
	var left []string
	for _, key := range supersededWorkspaceRecordKeys(browserstore.Keys(), saved.WorkspacePrefix(workspaceID)) {
		if browserstore.GetString(key) != "" {
			left = append(left, key)
		}
	}
	return left
}
