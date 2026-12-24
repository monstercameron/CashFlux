// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"encoding/json"
)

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

// ReplacedRecordCount returns how many records or settings in before would be removed or changed
// if after replaced it. History and device-local UI state are ignored (matching SameRecords).
// Records that only appear in after are not counted.
func ReplacedRecordCount(before, after []byte) (int, error) {
	beforeObj, err := canonicalDatasetObject(before)
	if err != nil {
		return 0, err
	}
	afterObj, err := canonicalDatasetObject(after)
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
	return count, nil
}

func canonicalDatasetObject(data []byte) (map[string]json.RawMessage, error) {
	ds, err := Import(data)
	if err != nil {
		return nil, err
	}
	ds.AuditEntries, ds.KV, ds.SettingsKV, ds.TransferOperations = nil, nil, nil, nil
	ds.Settings.OpenAIKey, ds.Settings.OpenAIBaseURL = "", ""
	raw, err := Export(ds)
	if err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	return obj, nil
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
