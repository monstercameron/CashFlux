// SPDX-License-Identifier: MIT

package syncengine

import (
	"reflect"
	"slices"
)

// keepOldTransfers takes a transfer from one side that no command in the history explains any more, as
// tieOldBudgetMoney does for moves of money. One device has made it from a payment that both have, and the
// other one still has the payment alone. Record by record, the payment would come from the one and its
// other side from the other. The transfer stays, because the history that is kept can still name it.
func keepOldTransfers(choice map[RecordKey]MergePreference, uf *disjointSet, local, server side, prefer MergePreference) {
	together := map[RecordKey][]string{}
	for id := range unionOfKeys(local.transactions, server.transactions) {
		key := RecordKey{Table: transactionTable, ID: id}
		if _, tied := uf.parent[key]; tied {
			root := uf.find(key)
			together[root] = append(together[root], id)
		}
	}
	for _, ids := range together {
		if slices.ContainsFunc(ids, func(id string) bool {
			_, decided := choice[RecordKey{Table: transactionTable, ID: id}]
			return decided
		}) || !slices.ContainsFunc(ids, func(id string) bool {
			return !reflect.DeepEqual(local.transactions[id], server.transactions[id])
		}) {
			continue
		}
		winner, mine, theirs := prefer, local.hasTransfer(ids), server.hasTransfer(ids)
		switch {
		case mine && !theirs:
			winner = PreferLocal
		case theirs && !mine:
			winner = PreferServer
		}
		for _, id := range ids {
			choice[RecordKey{Table: transactionTable, ID: id}] = winner
		}
	}
}

// hasTransfer reports whether two of these transactions are the sides of one transfer.
func (s side) hasTransfer(ids []string) bool {
	return slices.ContainsFunc(ids, func(id string) bool { return len(s.groups[s.transactions[id].TransferGroupID]) > 1 })
}
