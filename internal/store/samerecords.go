// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// deviceOwnNames and deviceOwnGroups mirror internal/appstate's device-only keys so
// ReplacedRecordCount ignores values that belong solely to this device without creating an
// import cycle on appstate.
var (
	deviceOwnNames  = []string{"cashflux:credvault", "cashflux:member-pins", "cashflux:applock", "cashflux:notify:lastSeen"}
	deviceOwnGroups = []string{"cashflux:cred:", "cashflux:webauthn-", "cashflux:visit:"}
)

func isDeviceOwnKV(name string) bool {
	return slices.Contains(deviceOwnNames, name) ||
		slices.ContainsFunc(deviceOwnGroups, func(group string) bool { return strings.HasPrefix(name, group) }) ||
		atrest.Classify(name) == atrest.ShouldNotPersist
}

// SameRecords reports whether two exported households have the same records and settings, whatever
// their history says and however their pages are arranged. A file that cannot be read is the same as
// none.
func SameRecords(a, b []byte) bool {
	records := func(data []byte) []byte {
		ds, err := Import(data)
		if err != nil {
			return nil
		}
		ds.AuditEntries, ds.KV, ds.SettingsKV = nil, nil, nil
		out, err := Export(ds)
		if err != nil {
			return nil
		}
		return out
	}
	first := records(a)
	return first != nil && bytes.Equal(first, records(b))
}

// lightArtifacts returns files without the contents that they carry, which are of this device.
func lightArtifacts(files []domain.Artifact) []domain.Artifact {
	files = slices.Clone(files)
	for i, file := range files {
		files[i] = artifacts.Light(file)
	}
	return files
}

// ReplacedRecordCount returns how many records, settings, or household saved values in before
// would be removed or changed if after replaced it. History and device-local values (visits,
// credentials, locks, and server/AI connection choices) are ignored. Records and list items that
// only appear in after are not counted.
func ReplacedRecordCount(before, after []byte) (int, error) {
	beforeDS, beforeObj, err := canonicalDatasetObject(before)
	if err != nil {
		return 0, err
	}
	afterDS, afterObj, err := canonicalDatasetObject(after)
	if err != nil {
		return 0, err
	}
	count := 0
	for key, bRaw := range beforeObj {
		switch key {
		case "schemaVersion", "auditEntries", "appState", "settingsState", "transferOperations":
			continue
		}
		aRaw := afterObj[key]
		if n, isSlice := replacedSliceCount(bRaw, aRaw); isSlice {
			count += n
			continue
		}
		if !bytes.Equal(compactJSON(bRaw), compactJSON(aRaw)) {
			count++
		}
	}
	count += replacedKVCount(beforeDS.KV, afterDS.KV)
	count += replacedKVCount(beforeDS.SettingsKV, afterDS.SettingsKV)
	return count, nil
}

func canonicalDatasetObject(data []byte) (Dataset, map[string]json.RawMessage, error) {
	ds, err := Import(data)
	if err != nil {
		return Dataset{}, nil, err
	}
	stripped := ds
	stripped.AuditEntries, stripped.KV, stripped.SettingsKV, stripped.TransferOperations = nil, nil, nil, nil
	stripped.Settings.OpenAIKey, stripped.Settings.OpenAIBaseURL = "", ""
	stripped.Artifacts = lightArtifacts(ds.Artifacts)
	raw, err := Export(stripped)
	if err != nil {
		return Dataset{}, nil, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return Dataset{}, nil, err
	}
	return ds, obj, nil
}

func replacedKVCount(beforeMap, afterMap map[string]string) int {
	if len(beforeMap) == 0 {
		return 0
	}
	count := 0
	for key, bVal := range beforeMap {
		if isDeviceOwnKV(key) {
			continue
		}
		aVal := afterMap[key]
		if key == prefs.StorageKey {
			bVal = normalizeHouseholdPrefs(bVal)
			aVal = normalizeHouseholdPrefs(aVal)
		}
		if replacedSavedValue(bVal, aVal) {
			count++
		}
	}
	return count
}

func normalizeHouseholdPrefs(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	clean := strings.TrimSpace(prefs.WithConnectionOf(raw, "{}"))
	if clean == "" || clean == "{}" {
		return ""
	}
	return clean
}

// replacedSavedValue reports whether any household data present in beforeVal would be removed or
// overwritten by afterVal. Strictly additive JSON arrays and objects return false so merging
// another device's additions into a list or preference map does not trigger a false warning.
func replacedSavedValue(beforeVal, afterVal string) bool {
	bTrim := bytes.TrimSpace([]byte(beforeVal))
	if len(bTrim) == 0 || bytes.Equal(bTrim, []byte("null")) {
		return false
	}
	aTrim := bytes.TrimSpace([]byte(afterVal))
	if bytes.Equal(compactJSON(bTrim), compactJSON(aTrim)) {
		return false
	}
	if n, isSlice := replacedSliceCount(bTrim, aTrim); isSlice {
		return n > 0
	}
	if bTrim[0] == '{' {
		var bObj map[string]json.RawMessage
		if json.Unmarshal(bTrim, &bObj) == nil {
			if len(bObj) == 0 {
				return false
			}
			var aObj map[string]json.RawMessage
			if len(aTrim) == 0 || json.Unmarshal(aTrim, &aObj) != nil {
				return true
			}
			return replacedObjectHasLoss(bObj, aObj)
		}
	}
	return true
}

func replacedObjectHasLoss(bObj, aObj map[string]json.RawMessage) bool {
	for k, bv := range bObj {
		av, ok := aObj[k]
		if !ok {
			if isEmptyJSONValue(bv) {
				continue
			}
			return true
		}
		if bytes.Equal(compactJSON(bv), compactJSON(av)) {
			continue
		}
		if k == "items" {
			if n, isSlice := replacedSliceCount(bv, av); isSlice {
				if n > 0 {
					return true
				}
				continue
			}
		}
		return true
	}
	return false
}

func isEmptyJSONValue(raw json.RawMessage) bool {
	c := compactJSON(raw)
	return len(c) == 0 || bytes.Equal(c, []byte("null")) || bytes.Equal(c, []byte("[]")) || bytes.Equal(c, []byte("{}"))
}

func replacedSliceCount(bRaw, aRaw json.RawMessage) (int, bool) {
	bTrim := bytes.TrimSpace(bRaw)
	if len(bTrim) == 0 || bytes.Equal(bTrim, []byte("null")) {
		return 0, true
	}
	if bTrim[0] != '[' {
		return 0, false
	}
	var bItems []json.RawMessage
	if err := json.Unmarshal(bTrim, &bItems); err != nil {
		return 0, false
	}
	if len(bItems) == 0 {
		return 0, true
	}
	var aItems []json.RawMessage
	if aTrim := bytes.TrimSpace(aRaw); len(aTrim) > 0 && !bytes.Equal(aTrim, []byte("null")) {
		if err := json.Unmarshal(aTrim, &aItems); err != nil {
			return len(bItems), true
		}
	}
	idOf := func(item json.RawMessage) (string, bool) {
		var probe struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(item, &probe); err != nil || probe.ID == "" {
			return "", false
		}
		return probe.ID, true
	}
	if _, hasID := idOf(bItems[0]); hasID {
		afterByID := make(map[string][]byte, len(aItems))
		for _, item := range aItems {
			if id, ok := idOf(item); ok {
				afterByID[id] = compactJSON(item)
			}
		}
		count := 0
		for _, item := range bItems {
			id, ok := idOf(item)
			if !ok {
				count++
				continue
			}
			afterVal, exists := afterByID[id]
			if !exists || !bytes.Equal(compactJSON(item), afterVal) {
				count++
			}
		}
		return count, true
	}
	remaining := make(map[string]int, len(aItems))
	for _, item := range aItems {
		remaining[string(compactJSON(item))]++
	}
	count := 0
	for _, item := range bItems {
		k := string(compactJSON(item))
		if remaining[k] > 0 {
			remaining[k]--
			continue
		}
		count++
	}
	return count, true
}

func compactJSON(raw json.RawMessage) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err != nil {
		return trimmed
	}
	return buf.Bytes()
}
