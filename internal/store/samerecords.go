// SPDX-License-Identifier: MIT

package store

import "bytes"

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
