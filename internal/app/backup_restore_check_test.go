// SPDX-License-Identifier: MIT

package app

import (
	"os"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/i18n"
)

func TestBackupRestoreNewerCopyAndPreConfirmOrder(t *testing.T) {
	msg := i18n.DefaultBundle().T(i18n.English, "backup.restoreNewer")
	if msg == "" || msg == "backup.restoreNewer" {
		t.Fatalf("missing backup.restoreNewer copy: %q", msg)
	}
	lower := strings.ToLower(msg)
	if !strings.Contains(lower, "newer version") || !strings.Contains(lower, "update") {
		t.Fatalf("backup.restoreNewer = %q, want mention of newer version and update", msg)
	}

	src, err := os.ReadFile("backupencrypted.go")
	if err != nil {
		t.Fatalf("read backupencrypted.go: %v", err)
	}
	text := string(src)
	fnIdx := strings.Index(text, "func applyPlainBackup(")
	if fnIdx < 0 {
		t.Fatal("applyPlainBackup not found")
	}
	body := text[fnIdx:]
	checkIdx := strings.Index(body, "backupcheck.Read(")
	confirmIdx := strings.Index(body, "confirmModal(")
	if checkIdx < 0 || confirmIdx < 0 || checkIdx >= confirmIdx {
		t.Fatalf("applyPlainBackup must call backupcheck.Read before confirmModal (checkIdx=%d, confirmIdx=%d)", checkIdx, confirmIdx)
	}
}
