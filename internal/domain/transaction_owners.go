// SPDX-License-Identifier: MIT

package domain

import (
	"bytes"
	"encoding/json"
	"slices"
)

// Owners returns the transaction's stable, deduplicated owners. It also reads
// the legacy MemberID field for transactions constructed by older callers.
func (t Transaction) Owners() []string {
	owners := t.MemberIDs
	if len(owners) == 0 && t.MemberID != "" {
		owners = []string{t.MemberID}
	}
	return uniqueOwnerIDs(owners)
}

// HasOwner reports whether id owns the transaction.
func (t Transaction) HasOwner(id string) bool {
	if len(t.MemberIDs) == 0 {
		return id != "" && t.MemberID == id
	}
	return id != "" && slices.Contains(t.MemberIDs, id)
}

// IsUnassigned reports whether no member owns the transaction.
func (t Transaction) IsUnassigned() bool { return t.PrimaryOwner() == "" }

// PrimaryOwner returns the first owner for legacy single-owner interfaces.
// Shared-owner displays should use Owners instead.
func (t Transaction) PrimaryOwner() string {
	if len(t.MemberIDs) == 0 {
		return t.MemberID
	}
	for _, owner := range t.MemberIDs {
		if owner != "" {
			return owner
		}
	}
	return ""
}

// NormalizeOwners migrates legacy ownership and canonicalizes the owner list.
// Call it at mutation boundaries when subsequent code needs canonical fields.
func (t *Transaction) NormalizeOwners() {
	if t == nil {
		return
	}
	t.MemberIDs = t.Owners()
	t.MemberID = ""
}

// SetOwners replaces transaction ownership with stable, deduplicated ids.
func (t *Transaction) SetOwners(owners []string) {
	if t == nil {
		return
	}
	t.MemberIDs = uniqueOwnerIDs(owners)
	t.MemberID = ""
}

var emptyOwners = []string{} // cap 0: appending always allocates its own backing array

func uniqueOwnerIDs(owners []string) []string {
	if len(owners) == 0 {
		return emptyOwners
	}
	if len(owners) == 1 {
		if owners[0] == "" {
			return emptyOwners
		}
		return []string{owners[0]}
	}
	seen := make(map[string]struct{}, len(owners))
	out := make([]string, 0, len(owners))
	for _, owner := range owners {
		if owner == "" {
			continue
		}
		if _, exists := seen[owner]; exists {
			continue
		}
		seen[owner] = struct{}{}
		out = append(out, owner)
	}
	return out
}

type transactionJSON Transaction

// MarshalJSON writes only the canonical MemberIDs ownership field.
func (t Transaction) MarshalJSON() ([]byte, error) {
	t.NormalizeOwners()
	return json.Marshal(transactionJSON(t))
}

// DecodeTransaction decodes a Transaction using a non-reflecting fast path and
// falls back to encoding/json for uncommon fields, escapes, unknown keys, or errors.
func DecodeTransaction(data []byte, dst *Transaction) error {
	return (*TransactionDecoder)(nil).DecodeWithID("", data, dst)
}

// TransactionDecoder decodes a batch of Transactions while reusing immutable string
// values across rows. Create one per decode pass and discard it afterwards; it is
// not safe for concurrent use.
type TransactionDecoder struct {
	intern [512]string
}

// Decode decodes one Transaction JSON record into dst.
func (d *TransactionDecoder) Decode(data []byte, dst *Transaction) error {
	return d.DecodeWithID("", data, dst)
}

// DecodeWithID decodes one Transaction JSON record into dst, reusing id when the
// record's "id" field matches it.
func (d *TransactionDecoder) DecodeWithID(id string, data []byte, dst *Transaction) error {
	if fastDecodeTransactionWith(d, id, data, dst) {
		return nil
	}
	var decoded transactionJSON
	if err := json.Unmarshal(bytes.TrimSpace(data), &decoded); err != nil {
		return err
	}
	*dst = Transaction(decoded)
	dst.NormalizeOwners()
	return nil
}

// UnmarshalJSON migrates legacy single-owner transactions as they are loaded.
func (t *Transaction) UnmarshalJSON(data []byte) error {
	return DecodeTransaction(data, t)
}
