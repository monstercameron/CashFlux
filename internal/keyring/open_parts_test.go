// SPDX-License-Identifier: MIT

package keyring

import (
	"bytes"
	"fmt"
	"testing"
)

// OpenParts must accept and reject exactly what Open does on nonce‖ciphertext.
func TestOpenPartsMatchesOpen(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeySize)
	aad := []byte("scope|workspace|record")
	sealed, err := Seal(key, aad, []byte(`{"transactions":[1,2,3]}`))
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Clone(sealed)
	tampered[len(tampered)-1] ^= 1
	cases := []struct {
		name          string
		key, aad      []byte
		joined        []byte
		nonceLen      int
		wantPlaintext bool
	}{
		{name: "authentic", key: key, aad: aad, joined: sealed, nonceLen: NonceSize, wantPlaintext: true},
		{name: "other aad", key: key, aad: []byte("other"), joined: sealed, nonceLen: NonceSize},
		{name: "tampered", key: key, aad: aad, joined: tampered, nonceLen: NonceSize},
		{name: "short nonce shifts split", key: key, aad: aad, joined: sealed, nonceLen: NonceSize - 1, wantPlaintext: true},
		{name: "long nonce shifts split", key: key, aad: aad, joined: sealed, nonceLen: NonceSize + 1, wantPlaintext: true},
		{name: "tag only", key: key, aad: aad, joined: sealed[:NonceSize+15], nonceLen: NonceSize},
		{name: "empty", key: key, aad: aad, joined: nil, nonceLen: 0},
		{name: "bad key size", key: key[:16], aad: aad, joined: sealed, nonceLen: NonceSize},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			split := min(tc.nonceLen, len(tc.joined))
			nonce, ciphertext := bytes.Clone(tc.joined[:split]), bytes.Clone(tc.joined[split:])
			wantPlain, wantErr := Open(tc.key, tc.aad, bytes.Clone(tc.joined))
			gotPlain, gotErr := OpenParts(tc.key, tc.aad, nonce, ciphertext)
			if !bytes.Equal(gotPlain, wantPlain) || fmt.Sprint(gotErr) != fmt.Sprint(wantErr) {
				t.Fatalf("OpenParts = %q, %v; Open = %q, %v", gotPlain, gotErr, wantPlain, wantErr)
			}
			if tc.wantPlaintext != (gotErr == nil) {
				t.Fatalf("authentication outcome = %v, want plaintext %v", gotErr, tc.wantPlaintext)
			}
			if gotErr != nil && tc.key != nil && len(tc.key) == KeySize && !isAuthenticationError(gotErr) {
				t.Fatalf("error %v is not an authentication failure", gotErr)
			}
		})
	}
}

func isAuthenticationError(err error) bool {
	_, ok := err.(*AuthenticationError)
	return ok
}
