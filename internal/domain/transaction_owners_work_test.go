// SPDX-License-Identifier: MIT

package domain

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// The questions about the owners are answered without the list of them, and agree with it.
func TestOwnerQuestionsAgreeWithTheList(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 9))
	names := []string{"", "", "ana", "ben", "cleo"}
	for range 5_000 {
		payment := Transaction{MemberID: names[random.IntN(len(names))]}
		for range random.IntN(4) {
			payment.MemberIDs = append(payment.MemberIDs, names[random.IntN(len(names))])
		}
		owners, first := payment.Owners(), ""
		if len(owners) > 0 {
			first = owners[0]
		}
		if payment.IsUnassigned() != (len(owners) == 0) || payment.PrimaryOwner() != first {
			t.Fatalf("%q and %q: unassigned %v, first %q, but the owners are %q", payment.MemberID, payment.MemberIDs, payment.IsUnassigned(), payment.PrimaryOwner(), owners)
		}
		for _, name := range names {
			if payment.HasOwner(name) != slices.Contains(owners, name) {
				t.Fatalf("%q and %q: HasOwner(%q) is %v, but the owners are %q", payment.MemberID, payment.MemberIDs, name, payment.HasOwner(name), owners)
			}
		}
	}
	payment := Transaction{MemberIDs: []string{"ana", "ben"}}
	if allocs := testing.AllocsPerRun(100, func() { _ = payment.IsUnassigned() || payment.HasOwner("cleo") }); allocs != 0 {
		t.Errorf("%v allocations for each payment, want none", allocs)
	}
}
