// SPDX-License-Identifier: MIT

package budgeting

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// No page may count a refund before its day, so nothing that pages call may ask for refunds that are still to
// come. Packages of the old app and tests that compare without a day do.
func TestNoPageCountsRefundsBeforeTheirDay(t *testing.T) {
	old := map[string]string{
		"budgeting": "defines it", "counted": "defines it", "categoryview": "has no day; only its own tests call it",
		"taxgather": "has no day; only its own tests call it", "txnview": "has no day; the new app does not have it",
		"schedulec": "Group has no day; only tests call it",
	}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		if area := strings.Split(filepath.ToSlash(path), "/")[1]; old[area] != "" {
			return nil
		}
		source, err := os.ReadFile(path)
		if err == nil && (strings.Contains(string(source), "NewNettedLedgerWithLater(") || strings.Contains(string(source), "counted.NewWithLater(")) {
			t.Errorf("%s counts refunds that are still to come: give the day", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
