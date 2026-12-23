// SPDX-License-Identifier: MIT

package device_test

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// TestEncryptedBackupOfAReleasedVersion fails when a backup that somebody made with an earlier version
// does not open any more (#440). The household in the file was written by the code of v1.19.10. It was
// put into a backup and encrypted outside this repository, in the form of that version and with the
// calls it made to the browser, so that no code of today had a part in it. Never write it again: a new
// form of the file gets a file of its own.
func TestEncryptedBackupOfAReleasedVersion(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "releases", "v1.19.10.cfbak"))
	ok(t, err)
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	f := &fixture{Device: device.New(app, device.Options{}), app: app}
	refused(t, failed(f.Read(t.Context(), "file", raw, "")), "passphrase: "+settings.ProblemNeedsPassphrase)
	refused(t, failed(f.Read(t.Context(), "file", raw, "überraschung im März 2026")), "passphrase: "+settings.ProblemWrongPassphrase)

	in := f.read(t, raw, " Überraschung im März 2026 ") // that version cut the spaces off as well
	if in.Kind != settings.IncomingBackup || !slices.Equal(in.Added, []string{"Home"}) || len(in.Compare) != 0 {
		t.Fatalf("read %+v", in)
	}
	must(t, with(f.Accept, in.ID))
	if got := f.accounts(); got != "card checking euros" {
		t.Errorf("accounts %q", got)
	}
	amounts := make(map[string]int64)
	for _, txn := range app.Transactions() {
		amounts[txn.ID] = txn.Amount.Amount
	}
	for id, want := range map[string]int64{"coffee": -450, "in": 10000, "out": -10000, "salary": 250000, "shop": -8420} {
		if got, there := amounts[id]; !there || got != want {
			t.Errorf("%s is %d, want %d", id, got, want)
		}
	}
	if len(amounts) != 5 {
		t.Errorf("%d transactions", len(amounts))
	}
	if look, _ := app.GetSettingKV("cashflux:theme"); !strings.Contains(look, "#101010") {
		t.Errorf("the look is %q", look)
	}
}
