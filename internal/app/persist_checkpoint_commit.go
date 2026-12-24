// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import "github.com/monstercameron/CashFlux/internal/appstate"

// verifiedChainKeysForSnapshot validates that snap matches expectedGen and,
// when a journal head is present, verifies the full causal chain before
// returning ONLY the keys reachable from that verified head. Records outside
// the verified chain are never returned, so unchained/orphaned records remain
// untouched for boot recovery.
func verifiedChainKeysForSnapshot(snap durableDatasetSnapshot, expectedGen string) ([]string, map[string]string, error) {
	return snap.saved().VerifiedChain(expectedGen)
}

// verifiedChainForReplacement reads a coherent durable snapshot of workspace
// and returns the snapshot, the verified journal keys that may be tombstoned
// atomically with a replacing checkpoint, and the full CAS preconditions.
func verifiedChainForReplacement(expectedGen, workspace string) (durableDatasetSnapshot, []string, map[string]string, error) {
	snap, err := readDurableDatasetSnapshot()
	if err != nil {
		return durableDatasetSnapshot{}, nil, nil, err
	}
	if workspace != "" && snap.workspace != workspace {
		return durableDatasetSnapshot{}, nil, nil, appstate.ErrStaleDataset
	}
	keys, expected, err := verifiedChainKeysForSnapshot(snap, expectedGen)
	if err != nil {
		return snap, nil, nil, err
	}
	return snap, keys, expected, nil
}

func applyVerifiedChainTombstones(values, expected map[string]string, chainKeys []string, chainExpected map[string]string) {
	for _, key := range chainKeys {
		values[key] = ""
	}
	for key, val := range chainExpected {
		expected[key] = val
	}
}

// portableFromVerifiedSnapshot materializes the dataset JSON represented by
// snap's checkpoint plus its verified journal chain. It fails if the chain is
// invalid or encrypted without an active passcode.
func portableFromVerifiedSnapshot(snap durableDatasetSnapshot) (string, error) {
	return snap.saved().Portable()
}

func withPrefsInDatasetJSON(snap durableDatasetSnapshot, portable, rawPrefs string) ([]byte, error) {
	return snap.saved().WithPrefs(portable, rawPrefs)
}
