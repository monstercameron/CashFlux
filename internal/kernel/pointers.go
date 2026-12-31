// SPDX-License-Identifier: MIT

package kernel

import (
	"slices"
	"strings"
	"sync"
)

// This file says in which field of a stored record the id of another one stands. links.go only knows what a record
// points to. Whoever gives a record another id, as joining two households does, needs the fields as well.

// Pointer is a field of a stored record that names other records.
type Pointer struct {
	// Path leads to the field through objects and lists. A "*" stands for any depth.
	Path []string
	// To is the table of what it names. When that depends on the record, By is the field beside it that says so, in
	// the words of kindTables.
	To, By string
	// Names says that the ids are the names of the fields of an object, and not values.
	Names bool
}

// TransferGroups stands for a table in Pointer.To: the two sides of a transfer share the id of their group, and there is no
// record of it.
const TransferGroups = "transfergroups"

// kindTables are the tables of the words with which a record or the history says what an id is of.
var kindTables = map[string]string{
	"transaction": Transactions.table, "account": Accounts.table, "debt": Accounts.table, "recurring item": Recurring.table,
	"budget": Budgets.table, "goal": Goals.table, "task": Tasks.table, "category": Categories.table, "rule": Rules.table,
	"workflow": Workflows.table, "document": Documents.table, "import": Documents.table, "artifact": Artifacts.table,
	"member": Members.table, "page": CustomPages.table, "events": Events.table,
	"txn-added": Transactions.table, "budget-exceeded": Budgets.table, "goal-reached": Goals.table,
}

// KindTable returns the table of such a word, or "" when it is of none.
func KindTable(word string) string { return kindTables[strings.ToLower(word)] }

// pointers are the fields by table: the path, a colon, and the table that it names. Braces after the path mean the names
// of an object, and a word after "@" is the field that says which table. A field with an id that is missing here is on the
// list of the test, with the reason.
var pointers = map[string]string{
	"members":  "prefs.defaultAccountId:accounts prefs.defaultMemberId:members",
	"accounts": "ownerId:members ownershipShares{}:members institutionId:institutions docRefs.artifactId:artifacts saidBalances.knownTxnIds:transactions",

	"accountgroups":     "accountIds:accounts",
	"balance_snapshots": "accountId:accounts debtMark.coveredBy:transactions debtMark.covers{}:transactions",
	"categories":        "parentId:categories",
	"transactions": "accountId:accounts transferAccountId:accounts billAccountId:accounts categoryId:categories splits.categoryId:categories " +
		"splits.memberId:members memberId:members memberIds:members goalId:goals holdingId:holdings attachments.artifactId:artifacts " +
		"sourceDocId:documents transferGroupId:" + TransferGroups + " debtMark.coveredBy:transactions debtMark.covers{}:transactions",
	"txnlinks":         "txnIds:transactions recurringId:recurring eventId:events",
	"rules":            "SetCategoryID:categories SetBillAccountID:accounts SetMemberID:members",
	"documents":        "accountId:accounts memberId:members",
	"recurring":        "accountId:accounts paysAccountId:accounts categoryId:categories history.categoryId:categories history.accountId:accounts",
	"subcancellations": "itemId:recurring",
	"budgets": "categoryId:categories categoryIds:categories ownerId:members linkedGoalId:goals " +
		"recurringCover.sources.budgetId:budgets",
	"goals": "accountId:accounts accountIds:accounts allocations.accountId:accounts contributions.accountId:accounts spent.accountId:accounts " +
		"moves.accountId:accounts budgetIds:budgets categoryId:categories spent.categoryId:categories ownerId:members pledges{}:members " +
		"contributions.memberId:members goalImageArtifactId:artifacts contributions.txnId:transactions spent.txnId:transactions moves.txnId:transactions",
	"earmarks":           "destinationId:accounts fromId:accounts knownTxnIds:transactions",
	"sweeprules":         "sourceAccountId:accounts destAccountId:accounts",
	"debt_payment_links": "debtAccountId:accounts transactionIds:transactions",
	"debt_payee_rules":   "debtAccountId:accounts sourceAccountId:accounts",
	"holdings":           "accountId:accounts",
	"realizedsales":      "accountId:accounts holdingId:holdings closed.accountId:accounts closed.id:holdings",
	"sharedexpenses":     "payerId:members shares.memberId:members parts{}:members transactionId:transactions",
	"settlements":        "fromId:members toId:members",
	"tasks":              "parentId:tasks memberId:members relatedId:@relatedType",
	"workflows":          "actions.categoryId:categories actions.transferFromAccountId:accounts actions.transferToAccountId:accounts",
	"workflowruns": "workflowId:workflows causeIds:@event effects.txnId:transactions effects.categoryId:categories " +
		"effects.transferFromAccountId:accounts effects.transferToAccountId:accounts",
	// What a tile shows is stored in the form of its kind, and those of every version are read.
	"placements":  inTiles,
	"custompages": inTiles,
}

// inTiles are the fields of tiles without those for categories, which package categoryids knows.
const inTiles = "*.accountId:accounts *.AccountID:accounts *.account:accounts *.memberId:members *.MemberID:members *.member:members " +
	"*.artifactId:artifacts *.File.ID:artifacts *.goal:goals *.budget:budgets"

var readPointers = sync.OnceValue(func() map[string][]Pointer {
	out := make(map[string][]Pointer, len(pointers))
	for table, line := range pointers {
		out[table] = PointersIn(line)
	}
	return out
})

// PointersIn reads a line in the form of pointers, for values that an area keeps in a form of its own.
func PointersIn(line string) []Pointer {
	var out []Pointer
	for field := range strings.FieldsSeq(line) {
		path, to, _ := strings.Cut(field, ":")
		p := Pointer{To: to}
		if by, depends := strings.CutPrefix(to, "@"); depends {
			p.To, p.By = "", by
		}
		path, p.Names = strings.CutSuffix(path, "{}")
		p.Path = strings.Split(path, ".")
		out = append(out, p)
	}
	return out
}

// Pointers returns the fields of the records of a table that name other ones.
func Pointers(table string) []Pointer { return slices.Clone(readPointers()[table]) }

// Follow puts what become returns in the place of every id that these fields hold. record is decoded JSON, and it is changed.
// Of two names of an object that become the same one, only one stays, so become must keep them apart.
func Follow(fields []Pointer, record any, become func(table, id string) string) {
	for _, p := range fields {
		p.follow(record, p.Path, become)
	}
}

func (p Pointer) follow(value any, path []string, become func(table, id string) string) {
	if list, ok := value.([]any); ok {
		for _, each := range list {
			p.follow(each, path, become)
		}
		return
	}
	object, ok := value.(map[string]any)
	switch {
	case !ok || len(path) == 0:
	case path[0] == "*":
		p.follow(object, path[1:], become)
		for _, inner := range object {
			p.follow(inner, path, become)
		}
	case len(path) > 1:
		p.follow(object[path[0]], path[1:], become)
	default:
		if inner, there := object[path[0]]; there {
			object[path[0]] = p.replace(inner, p.table(object), become)
		}
	}
}

func (p Pointer) table(record map[string]any) string {
	if p.By == "" {
		return p.To
	}
	word, _ := record[p.By].(string)
	return KindTable(word)
}

func (p Pointer) replace(value any, table string, become func(table, id string) string) any {
	switch v := value.(type) {
	case string:
		if v != "" && table != "" && !p.Names {
			return become(table, v)
		}
	case []any:
		for i, each := range v {
			if _, isID := each.(string); isID {
				v[i] = p.replace(each, table, become)
			}
		}
	case map[string]any:
		if p.Names {
			out := make(map[string]any, len(v))
			for id, each := range v {
				out[become(table, id)] = each
			}
			return out
		}
	}
	return value
}
