// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func TestInvisibleAndControlNamesAreRefused(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	before := f.Store.Dump()

	badNames := []string{"\u200b", "\u2800", "\u3164", "\u0301", "\x00", "\x01\x02\x03", "\x00\n"}
	for _, bad := range badNames {
		d := draft("bad")
		d.Name = bad
		if _, err := api.Add(t.Context(), d); err == nil {
			t.Errorf("Add accepted invisible/control name %q", bad)
		}
		form, err := api.Form(t.Context(), "gym")
		if err != nil {
			t.Fatal(err)
		}
		form.Name = bad
		if _, err := api.Edit(t.Context(), form); err == nil {
			t.Errorf("Edit accepted invisible/control name %q", bad)
		}
		if _, err := api.Track(t.Context(), Charge{
			ID: "trk", Name: bad, Amount: usd(-1500), Cadence: domain.CadenceMonthly,
			Day: 15, LastSeen: day(2, 15), AccountID: "chk",
		}); err == nil {
			t.Errorf("Track accepted invisible/control name %q", bad)
		}
		if _, err := api.Cancel(t.Context(), bad); err == nil {
			t.Errorf("Cancel accepted invisible/control name %q", bad)
		}
		if _, err := api.Ignore(t.Context(), bad); err == nil {
			t.Errorf("Ignore accepted invisible/control name %q", bad)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("refused invisible/control names changed the store")
	}

	d := draft("prov")
	d.Provider = "Comcast\x00\nXfinity"
	if _, err := api.Add(t.Context(), d); err != nil {
		t.Fatalf("Add with dirty provider: %v", err)
	}
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
		return kernel.Require(r, kernel.Recurring, "prov")
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != "Comcast Xfinity" {
		t.Errorf("Provider = %q, want %q", got.Provider, "Comcast Xfinity")
	}
}
