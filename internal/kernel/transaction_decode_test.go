// SPDX-License-Identifier: MIT

package kernel_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestTransactionSinglePassDecodeMatchesUnmarshalJSON(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{
			name: "legacy single owner",
			raw:  `{"id":"t1","accountId":"a1","date":"2026-06-15T00:00:00Z","memberId":"alice","amount":{"Amount":-1200,"Currency":"USD"}}`,
		},
		{
			name: "modern memberIds normalized",
			raw:  `{"id":"t2","accountId":"a1","date":"2026-06-15T00:00:00Z","memberIds":["bob","alice","alice"],"amount":{"Amount":-2500,"Currency":"USD"}}`,
		},
		{
			name: "no owner",
			raw:  `{"id":"t3","accountId":"a1","date":"2026-06-15T00:00:00Z","amount":{"Amount":500,"Currency":"USD"}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var want, got domain.Transaction
			if err := json.Unmarshal([]byte(tc.raw), &want); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			if err := domain.DecodeTransaction([]byte(tc.raw), &got); err != nil {
				t.Fatalf("DecodeTransaction: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("DecodeTransaction = %+v, want %+v", got, want)
			}
		})
	}

	// Verify kernel.List matches DecodeTransaction / json.Unmarshal end-to-end.
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "a1", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"})
	f.Store.Write(t, "transactions", "t1", json.RawMessage(cases[0].raw))
	var want domain.Transaction
	if err := json.Unmarshal([]byte(cases[0].raw), &want); err != nil {
		t.Fatal(err)
	}
	list, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !reflect.DeepEqual(list[0], want) {
		t.Fatalf("kernel.List = %+v, want [%+v]", list, want)
	}
	if got := list[0].MemberIDs; !reflect.DeepEqual(got, []string{"alice"}) {
		t.Fatalf("MemberIDs = %v, want [alice]", got)
	}
}
