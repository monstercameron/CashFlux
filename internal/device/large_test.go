// SPDX-License-Identifier: MIT

package device_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// TestALargeFileComesBackWhole fails when a backup loses a file that earlier versions took and that is
// larger than what can be added today (#741).
func TestALargeFileComesBackWhole(t *testing.T) {
	large := bytes.Repeat([]byte("%PDF-7"), 20_500_002/6)
	from, err := appstate.New(io.Discard, false)
	ok(t, err)
	ok(t, from.PutArtifact(domain.Artifact{ID: "deed", Name: "Deed.pdf", Kind: "document", MIME: "application/pdf", Size: len(large), Bytes: large}))
	file := must(t, with(device.New(from, device.Options{}).Backup, ""))
	if len(file.Left) != 0 {
		t.Fatalf("left out %v", file.Left)
	}
	to, err := appstate.New(io.Discard, false)
	ok(t, err)
	f := &fixture{Device: device.New(to, device.Options{}), app: to}
	must(t, with(f.Accept, f.read(t, file.Data, "").ID))
	if got := to.Artifacts(); len(got) != 1 || got[0].Size != len(large) || !bytes.Equal(got[0].Bytes, large) {
		t.Errorf("%d files came back, or not whole", len(got))
	}
}
