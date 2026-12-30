// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"testing"
)

func TestEffectiveLineOwners(t *testing.T) {
	solo := Account{ID: "a-alice", OwnerID: "alice"}
	soloArchived := Account{ID: "a-old", OwnerID: "alice", Archived: true}
	shared := Account{ID: "a-joint", OwnerID: GroupOwnerID, Scope: ScopeShared}
	shares := Account{ID: "a-split", OwnerID: "alice", OwnershipShares: map[string]int{"alice": 60, "bob": 40}}

	cases := []struct {
		name      string
		txn       Transaction
		split     CategorySplit
		acct      Account
		want      []string
		household bool
	}{
		{
			name:  "split line wins over txn and account",
			txn:   Transaction{MemberIDs: []string{"alice"}},
			split: CategorySplit{MemberID: "bob"},
			acct:  solo,
			want:  []string{"bob"},
		},
		{
			name: "txn owners win over solo account",
			txn:  Transaction{MemberIDs: []string{"bob"}},
			acct: solo,
			want: []string{"bob"},
		},
		{
			name: "unassigned on solo account belongs to solo owner",
			txn:  Transaction{},
			acct: solo,
			want: []string{"alice"},
		},
		{
			name: "unassigned on archived solo account still belongs to solo owner",
			txn:  Transaction{},
			acct: soloArchived,
			want: []string{"alice"},
		},
		{
			name:      "unassigned on shared account belongs to household",
			txn:       Transaction{},
			acct:      shared,
			want:      nil,
			household: true,
		},
		{
			name:      "unassigned on account with ownership shares belongs to household",
			txn:       Transaction{},
			acct:      shares,
			want:      nil,
			household: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.txn.EffectiveLineOwners(tc.split, tc.acct)
			if !slices.Equal(got, tc.want) {
				t.Errorf("EffectiveLineOwners = %v, want %v", got, tc.want)
			}
			if gotHH := tc.txn.LineBelongsToHousehold(tc.split, tc.acct); gotHH != tc.household {
				t.Errorf("LineBelongsToHousehold = %v, want %v", gotHH, tc.household)
			}
			for _, id := range []string{"alice", "bob"} {
				wantHas := slices.Contains(tc.want, id)
				if gotHas := tc.txn.LineBelongsTo(tc.split, tc.acct, id); gotHas != wantHas {
					t.Errorf("LineBelongsTo(%q) = %v, want %v", id, gotHas, wantHas)
				}
			}
		})
	}

	splitTxn := Transaction{
		AccountID: "a-joint",
		MemberIDs: []string{"bob"},
		Splits: []CategorySplit{
			{CategoryID: "food"},
			{CategoryID: "hobby", MemberID: "alice"},
		},
	}
	if !splitTxn.BelongsTo(shared, "alice") || !splitTxn.BelongsTo(shared, "bob") || splitTxn.BelongsTo(shared, "cleo") {
		t.Errorf("BelongsTo on mixed split: alice=%v bob=%v cleo=%v",
			splitTxn.BelongsTo(shared, "alice"), splitTxn.BelongsTo(shared, "bob"), splitTxn.BelongsTo(shared, "cleo"))
	}
	unassignedSolo := Transaction{AccountID: "a-alice"}
	if !unassignedSolo.BelongsTo(solo, "alice") || unassignedSolo.BelongsTo(solo, "bob") {
		t.Errorf("BelongsTo on unassigned solo: alice=%v bob=%v",
			unassignedSolo.BelongsTo(solo, "alice"), unassignedSolo.BelongsTo(solo, "bob"))
	}
}
