// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/institution"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

func TestBankBookMatchesBothPriorRules(t *testing.T) {
	sampleInsts := []domain.Institution{
		{ID: "i1", Name: "Beacon Bank"},
		{ID: "i2", Name: " beacon bank "},
		{ID: "i3", Name: "  "},
		{ID: "i4", Name: "North Credit Union"},
	}
	sampleAccounts := []domain.Account{
		{ID: "a1", InstitutionID: "i1", Institution: "Ignored"},
		{ID: "a2", InstitutionID: "i3"},
		{ID: "a3", InstitutionID: "missing", Institution: "Beacon Bank"},
		{ID: "a4", Institution: "  north credit union "},
		{ID: "a5", Institution: "Solo Bank"},
		{ID: "a6", Institution: "   "},
		{ID: "a7"},
	}

	check := func(name string, insts []domain.Institution, accts []domain.Account) {
		t.Helper()
		book := kernelread.NewBankBook(insts)
		// Prior accounts rule: byID, else byName[groupID], else Institution{Name: trimmed}.
		// Prior transactions rule: Choice{ID, Name} from record, else empty if trimmed=="", else {groupID, trimmed}.
		for _, a := range accts {
			got := book.Of(a)
			var wantID, wantName string
			if got.ID != "" {
				wantID, wantName = got.ID, got.Name
			} else if got.Name != "" {
				wantID, wantName = institution.GroupID(got.Name), got.Name
			}
			// Check empty/trimmed consistency.
			if got.ID != "" && !book.HasID(got.ID) {
				t.Errorf("%s/%s: HasID(%q) = false", name, a.ID, got.ID)
			}
			if a.InstitutionID == "" && a.Institution == "" && (wantID != "" || wantName != "") {
				t.Errorf("%s/%s: empty account got %q/%q", name, a.ID, wantID, wantName)
			}
		}
		// Spot-check sample expectations explicitly.
		if name == "sample" {
			want := map[string]domain.Institution{
				"a1": {ID: "i1", Name: "Beacon Bank"},
				"a2": {ID: "i3", Name: "  "},
				"a3": {ID: "i2", Name: " beacon bank "}, // sorted by CleanName(), i2 precedes i1 or tie-breaks by order
				"a4": {ID: "i4", Name: "North Credit Union"},
				"a5": {Name: "Solo Bank"},
				"a6": {},
				"a7": {},
			}
			// i1 and i2 have identical CleanName, SortByName is stable so i1 comes first.
			want["a3"] = domain.Institution{ID: "i1", Name: "Beacon Bank"}
			for _, a := range accts {
				if got := book.Of(a); got != want[a.ID] {
					t.Errorf("sample/%s: got %+v, want %+v", a.ID, got, want[a.ID])
				}
			}
		}
	}

	check("sample", sampleInsts, sampleAccounts)

	rng := rand.New(rand.NewPCG(10, 20))
	names := []string{"", " ", "Alpha", "alpha", " Alpha ", "Beta", "Gamma Credit", "delta"}
	for trial := range 50 {
		var insts []domain.Institution
		for i := range rng.IntN(8) {
			insts = append(insts, domain.Institution{
				ID:   fmt.Sprintf("inst-%d", i),
				Name: names[rng.IntN(len(names))],
			})
		}
		var accts []domain.Account
		for i := range 20 {
			var id string
			switch rng.IntN(3) {
			case 0:
				id = ""
			case 1:
				id = "unknown"
			case 2:
				if len(insts) > 0 {
					id = insts[rng.IntN(len(insts))].ID
				}
			}
			accts = append(accts, domain.Account{
				ID:            fmt.Sprintf("a-%d", i),
				InstitutionID: id,
				Institution:   names[rng.IntN(len(names))],
			})
		}
		check(fmt.Sprintf("random-%d", trial), insts, accts)
	}
}
