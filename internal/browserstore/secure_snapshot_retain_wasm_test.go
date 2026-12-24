// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserstore

import (
	"errors"
	"testing"
)

func TestSecureSnapshotWithoutCiphertextsKeepsReadsAndDropsCAS(t *testing.T) {
	unreadable := errors.New("unreadable")
	full := SecureSnapshot{
		Values:  map[string]string{"cashflux:dataset": "{}", "cashflux:dataset:head": ""},
		Errors:  map[string]error{"cashflux:dataset:record:x": unreadable},
		records: map[string]string{"cashflux:dataset": "ciphertext", "cashflux:dataset:head": "empty-ciphertext", "cashflux:dataset:record:x": "damaged"},
	}
	kept := full.WithoutCiphertexts()
	for _, key := range []string{"cashflux:dataset", "cashflux:dataset:head", "cashflux:dataset:record:x", "missing"} {
		gotValue, gotPresent, gotErr := kept.Read(key)
		wantValue, wantPresent, wantErr := full.Read(key)
		if gotValue != wantValue || gotPresent != wantPresent || !errors.Is(gotErr, wantErr) {
			t.Fatalf("Read(%q) = %q %v %v, want %q %v %v", key, gotValue, gotPresent, gotErr, wantValue, wantPresent, wantErr)
		}
		if _, have := kept.EncodedRecord(key); have {
			t.Fatalf("EncodedRecord(%q) still vouches for a ciphertext", key)
		}
	}
	if _, have := full.EncodedRecord("cashflux:dataset"); !have {
		t.Fatal("the original snapshot lost its ciphertexts")
	}
}
