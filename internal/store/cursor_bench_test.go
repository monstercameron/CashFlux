// SPDX-License-Identifier: MIT

package store

import (
	"testing"
)

func benchStore(b *testing.B) *SQLiteStore {
	b.Helper()
	s, err := NewMemory()
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.Close() })
	if err := s.Load(SampleDataset()); err != nil {
		b.Fatal(err)
	}
	return s
}

// BenchmarkChangeCursor measures the question that every read of the kernel begins with.
func BenchmarkChangeCursor(b *testing.B) {
	s := benchStore(b)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.ChangeCursor(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkListMembers measures the question of who is using the app.
func BenchmarkListMembers(b *testing.B) {
	s := benchStore(b)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.ListMembers(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkListRecords measures reading small tables in their stored form.
func BenchmarkListRecords(b *testing.B) {
	for _, table := range []string{"plans", "accounts", "settings"} {
		b.Run(table, func(b *testing.B) {
			s := benchStore(b)
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := s.ListRecords(b.Context(), table); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
