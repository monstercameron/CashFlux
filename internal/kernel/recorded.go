// SPDX-License-Identifier: MIT

package kernel

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
)

// Each area keeps the lines of its own records and named values in this file, and adds one in the
// commit that brings a new field or name.

// parts says what the history records about one kind of record. A part in none of the lists is
// treated as hidden, and a test of this package fails until somebody decides about it.
type parts struct {
	// name are the parts that name a record, in the order they are tried.
	name string
	// kept are the parts recorded with their values.
	kept string
	// hidden are the parts that are only recorded as changed: keys, tokens, passcodes and the
	// addresses of services. History goes into exports, backups and sync.
	hidden string
	// view are the parts that only concern how somebody looks at things, or that the app keeps for
	// itself. They are not recorded, and undoing leaves them alone.
	view string
	// with is the table of the record that a named value means nothing without; its id ends the name. The history
	// leaves such a value out while somebody works on it, and has it when it goes, or comes back, with its record.
	with string
}

// allView marks a kind of record that is not in the history at all.
var allView = parts{view: "*"}

// recorded holds the parts of every kind of record, by table. The names are those of the stored form.
var recorded = map[string]parts{
	"members":            {name: "name", kept: "id color isDefault role prefs custom order"},
	"accounts":           {name: "name", kept: "id ownerId ownershipShares scope class type institution mask institutionId docRefs beneficiaryNote currency openingBalance liabilitySign debtRepair balanceAsOf knownSince pastConfirmed varName creditLimit interestRateApr rateHistory minPayment paymentIncludes pastPayments dueDayOfMonth termMonths originationDate statementDay lender includeInPayoff apy expectedReturnApr liquidityScore stabilityScore lockUntil monthlySavings revalueDays reconciliations saidBalances statementSince freshnessExempt freshnessSnoozeUntil excludeFromNetWorth archived custom notes"},
	"accountgroups":      {name: "name", kept: "id accountIds order varName"},
	"institutions":       {name: "name", kept: "id color icon supportPhone supportUrl note"},
	"balance_snapshots":  {kept: "id accountId balanceMinor currency asOf debtMark"},
	"categories":         {name: "name", kept: "id kind color icon parentId deductible investmentReturn taxLine categoryClass need custom"},
	"transactions":       {name: "payee desc", kept: "id accountId date categoryId amount splits transferAccountId transferGroupId cleared clearedAt tags memberIds memberId sourceDocId source attachments custom reviewed filing excludeFromReports balanceCheckpointAt note holdingId goalId billAccountId subscriptionName debtMark moneyBack shareSource"},
	"txnlinks":           {kept: "id kind txnIds amount note enteredTotal recurringId occurrenceDate eventId createdAt"},
	"payeealiases":       {name: "display", kept: "id rawPayee createdAt history"},
	"rules":              {name: "RenameDesc Match", kept: "ID SetCategoryID SetTags SetBillAccountID SetMemberID SetReviewed SetExcludeFromReports Order Conditions HitCount LastRunAt"},
	"documents":          {name: "filename", kept: "id kind uploadedAt accountId memberId status extracted rowCount skippedCount duplicateCount failedCount rowsLinked checkpointId readBy"},
	"recurring":          {name: "label", kept: "id amount assumed cadence nextDue dueDay monthDays moves pastAmounts history firstDue accountId categoryId paysAccountId paysNoDebt autopost autopay smoothIntoBudgets paused service provider createdAt removedOn"},
	"subcancellations":   {name: "subName", kept: "id itemId cancelledOn"},
	"subignores":         {name: "subName", kept: "id ignoredOn"},
	"budgets":            {name: "name", kept: "id scope ownerId categoryId period limit assumed trackingOnly rollover rolloverMode rolloverModeHistory rolloverStart carriedUntil releasedCarry limitHistory periodHistory gridHistory effectiveFrom endedOn methodology custom varName recurringCover coveredAt categoryIds trackedTags notes periodBoosts periodTopups periodCovers periodPoolCovers periodNotes targetKind targetAmount targetDate linkedGoalId direction directionHistory rolloverCapPeriods targetSnoozedUntil"},
	"goals":              {name: "name", kept: "id scope ownerId targetAmount currentAmount targetDate accountId createdAt kind doneAt habitCadence habitTarget checkIns archived priority fundingOrder isSinkingFund categoryId custom varName contributions contributionHistory monthlyContribution expectedReturnBips accountIds budgetIds allocations spent moves finishedOn idea reviewCadence lastReviewedAt goalImageArtifactId goalImageText notDebts pausedUntil pauses pledges essentialBasisMinor debtStart notes"},
	"earmarks":           {name: "note", kept: "id destinationId destinationKind amount assumed currency createdAt fromId arrives knownTxnIds"},
	"allocprofiles":      {name: "name", kept: "id returns stability liquidity debtReduction goalProgress"},
	"plans":              {name: "name", kept: "id horizonMonths startBalance items annualReturnPct from household"},
	"events":             {name: "name", kept: "id start end note icon planned createdAt"},
	"sweeprules":         {kept: "id sourceAccountId destAccountId keepMinor cadence lastProposed enabled minSweepMinor"},
	"debt_payment_links": {kept: "id transactionIds debtAccountId currency principalMinor interestMinor feesMinor escrowMinor estimated method source createdRevision createdAt"},
	"debt_payee_rules":   {name: "payee", kept: "id workspaceId debtAccountId sourceAccountId createdAt"},
	"holdings":           {name: "name ticker", kept: "id accountId shares costBasisMinor currentPriceMinorPerShare assetClass securityType sector region lots priceAsOf expenseRatioBps currency entered price costKnown yearlyFee expires"},
	"realizedsales":      {name: "name ticker", kept: "id accountId holdingId date shares proceedsMinor basisMinor gainMinor shortTermGainMinor longTermGainMinor method currency entered costUnknown used undatedGainMinor closed split securityType"},
	"sharedexpenses":     {name: "desc", kept: "id date payerId shares parts transactionId createdAt custom"},
	"settlements":        {kept: "id fromId toId amount date createdAt"},
	"tasks":              {name: "title", kept: "id notes due status priority parentId relatedType relatedId memberId source custom recurrence anchorDay doneAt reminderLeadDays order resolve"},
	"customfielddefs":    {name: "label", kept: "id entityType key type options required order"},
	"savedinsights":      {kept: "id text createdAt"},
	"conversations":      allView, // the assistant keeps its own
	"formulas":           {name: "name", kept: "id expr enabled"},
	"custompages":        {name: "name", kept: "id slug icon order hidden layout widgets createdAt former opening"},
	"placements":         allView, // where tiles are on a board; for what a tile shows see madeTiles
	"molecules":          {name: "name", kept: "formula doc title shown replaced"},
	"artifacts":          {name: "name", kept: "id kind mime bytes blobRef columns rows size createdAt file digest"},
	"workflows":          {name: "name", kept: "id enabled trigger condition actions"},
	"workflowruns":       {kept: "id workflowId at dryRun matched effects event causeIds problem problemArgs"},
	settingsTable: {
		kept:   "defaultAccountId baseCurrency fxRates fxUpdatedAt pastRates openAiModel openAiReasoningEffort freshnessOverrides budgetMethodology flexBudget payoffBaseline aiSpendCapUsd twoDecimals",
		hidden: "openAiKey openAiBaseUrl",
		view:   "music aiSpend",
	},
}

// recordedValues holds the same for named values, by the start of their name. The longest one counts.
// A value with a list of its own is a JSON object and is recorded part by part.
var recordedValues = map[string]parts{
	"cashflux:prefs": {
		kept: "weekStart dateStyle backendDisabled aiDisabled aiProxyDisabled payCycleAnchor monthlyIncomeMinor budgetIncomeMode budgetPaycheckMinMinor budgetIncomeAvgMonths budgetIncomeCategoryIds budgetRolloverLeftover idleCashBenchmarkApr " +
			"sweepEnabled sweepFromAccountId sweepToAccountId sweepBufferMinor sweepLastPeriod roundUpEnabled roundUpName roundUpFromAccountId roundUpToAccountId roundUpGranularityMinor roundUpLastPeriod roundUpLeftOut",
		hidden: "serverMode serverUrl serverToken serverCsrf rememberAiKey",
		// The look of earlier versions. Now all of it is in cashflux:look, and nothing here is written any more.
		view: "theme accent compact scale motion connectionSegment",
	},

	"cashflux:occurrences:paid":      allKept,
	"cashflux:category-merges":       allKept,
	"cashflux:keep":                  allKept,
	"cashflux:allocate:":             allKept, // how money is split, and the places left out
	"cashflux:standing-instructions": allKept, // the accounts no page may take money from
	"cashflux:invest:pools":          allKept,
	"cashflux:saved-scopes":          allKept,
	"cashflux:taxes":                 allKept,
	"cashflux:tax-plan":              allKept,
	"cashflux:report-snapshots":      allKept,
	"cashflux:bills:smartconfig":     allKept,
	"cashflux:bills:card-declined":   allKept, // the bills whose offered card somebody declined
	"cashflux:proposal:":             allKept, // changes the assistant proposed
	"cashflux:flag-verdicts":         allKept,
	"cashflux:planning:config":       allKept,
	"cashflux:retirement-plan":       allKept,
	"cashflux:inflation-pct":         allKept, // how fast prices rise, for every estimate
	"cashflux:billmatch:refused":     allKept,
	"cashflux:budgets:":              allKept,
	"cashflux:budgets:sweepprompt":   allView,
	"cashflux:review-resolutions":    allKept,
	"cashflux:money-back:":           allKept, // the income categories a payment had before it was money back
	"cashflux:rulesuggest:dismissed": allKept,
	"cashflux:tasksuggest:dismissed": allKept,
	"cashflux:subs:confirmed":        allKept,
	"cashflux:rhythm-detect-pins":    allKept,
	"cashflux:rebalance-targets":     allKept,
	"cashflux:benchmark-series":      allKept,
	"cashflux:debt:config":           allKept,
	"cashflux:goals:roundupconfig":   allKept,
	"cashflux:txntemplates":          allKept,
	"cashflux:subs-detect-prefs":     allKept, // what somebody said is not a subscription
	"cashflux:learn-tally":           allKept, // a merge of categories changes it, and undoing has to bring it back
	"cashflux:import:":               allKept, // a finished import, what became of its lines, and how files are read
	"cashflux:import-lines:":         allKept,
	"cashflux:import-format:":        allKept,
	"cashflux:import-account:":       allKept,
	"cashflux:apart:":                allKept, // entries that somebody said are different payments
	"cashflux:apart-names:":          allKept, // names that somebody said are different payees
	"cashflux:gone:":                 allKept,
	"cashflux:notify:routes":         allKept,
	"cashflux:notify:ruleconfig":     allKept,
	"cashflux:backupCadence":         allKept,
	"cashflux:sampleActive":          allKept,
	"cashflux:look":                  allKept, // everything about the look, see wholeLook
	"cashflux:theme":                 allKept, // the same from an earlier version
	"cashflux:hidden-modules":        allKept, // pages that are not in the menu
	"cashflux:nav-menu:":             allKept, // how each member arranged the menu
	"cashflux:active-lang":           allKept,
	"cashflux:languages":             allKept,
	"cashflux:chat-system-prompt":    allKept, // what every answer of the assistant should follow
	"cashflux:agent-memory":          allKept, // the facts it should remember
	"recurring-occurrence:":          allKept,
	"regularSpendOverrides.v1":       allKept,
	"cashflux:wb-cards":              allKept,
	"plan.framework":                 allKept,
	"plan.q.":                        allKept,
	"cashflux:household:left:":       allKept, // the names of people who left, for old costs
	"cashflux:import-trail:":         allKept, // which lines of a file became which transactions

	"cashflux:accounts-grouping":    allView,
	"cashflux:networth:choices":     allView,
	"cashflux:ai-open:":             allView, // what a request to an AI service on its way can cost
	"cashflux:smart-categories":     allView, // what a service answered about payments without a category
	"cashflux:tx-filter":            allView,
	"cashflux:reports":              allView, // what each member chose and saved for themselves
	"cashflux:report-range":         allView,
	"cashflux:saved-reports":        allView,
	"cashflux:smart-settings":       allView, // what the app found and when, and which hints are on
	"cashflux:acct-grp-collapsed:":  allView,
	"cashflux:reconcile:draft:":     {view: "*", with: Accounts.table}, // a statement that is not matched yet
	"cashflux:layout":               allView,
	"cashflux:board":                allView,
	"cashflux:dash-preset":          allView,
	"cashflux:hidden-widgets":       allView,
	"cashflux:widget-config":        allView,
	"cashflux:freshness-dismissals": allView,
	"cashflux:files:places":         allView, // what this device knows about where files are
	"cashflux:visit:":               allView,
	"cashflux:onboard-dismissed":    allView,
	"cashflux:restored":             allView, // which backup was put in place of the household, for the question of sync
	"cashflux:setup:":               allView, // which questions of the setup somebody has seen
	"cashflux:import-draft:":        allView, // a review that is not finished
	"cashflux:import-file:":         allView, // a file that a service can read, until its import is finished
	"cashflux:import-wip":           allView,
	"workflow-errand:":              allView, // how far the app got with work a workflow asked for
	"workflow-handled:":             allView, // the days a workflow is done with, also when its work is taken back
	"transactions:old-filed":        allView, // that old payments got their category, also when that is taken back
	"workflow-bills":                allView, // until when bills that book themselves were looked at
	"cashflux:networth:config":      allView,
	"cashflux:networth-view":        allView,
	"cashflux:notify:feed":          allView,
	"cashflux:notify:delivered":     allView,
	"cashflux:notify:answers":       allView,
	"cashflux:notify:lastSeen":      allView,
	"cashflux:notifhistory":         allView,
	"cashflux:wins-seen":            allView,
	"cashflux:health:trend":         allView,
	"cashflux:lastBackupAt":         allView,
	"cashflux:todo-views":           allView,
	"cashflux:saved-txn-views":      allKept, // another main currency and a merge of categories change them too
	"cashflux:studio:before":        allView, // the app's own copy of what an earlier version stored
}

// allKept marks a named value that is recorded as a whole.
var allKept = parts{kept: "*"}

// recordedAs is parts in the form the recorder works with.
type recordedAs struct {
	known bool
	name  []string
	// whole is set for a value that is recorded in one piece, and skip for what is left out.
	whole, skip        bool
	kept, hidden, view map[string]bool
	// plain means that every part is kept, so that the check of a record is that of its stored form.
	plain bool
	// with and of are the record that a named value goes with.
	with, of string
}

func (p parts) read() recordedAs {
	set := func(list string) map[string]bool {
		out := make(map[string]bool)
		for part := range strings.FieldsSeq(list) {
			out[part] = true
		}
		return out
	}
	r := recordedAs{known: true, name: strings.Fields(p.name), whole: p.kept == "*", skip: p.view == "*", kept: set(p.kept + " " + p.name), hidden: set(p.hidden), view: set(p.view)}
	r.plain, r.with = p.hidden == "" && p.view == "", p.with
	return r
}

// madeTiles are the placements that hold what the tiles somebody made show. They are content, while
// all other placements only say where something is on a board.
var madeTiles = parts{kept: "schemaVersion id surface spec layout hidden sourceLibKey libLink access"}

// madeSurface is how the ids of madeTiles begin.
const madeSurface = "studio/"

var recordedMade = madeTiles.read()

var recordedTables = func() map[string]recordedAs {
	out := make(map[string]recordedAs, len(recorded))
	for table, p := range recorded {
		out[table] = p.read()
	}
	return out
}()

// recordedOf returns what the history records about a record or a named value.
func recordedOf(table, id string) recordedAs {
	if table == historyTable {
		return allView.read()
	}
	if table == Placements.table && strings.HasPrefix(id, madeSurface) {
		return recordedMade
	}
	if table != Values.table && table != SettingValues.table {
		return recordedTables[table]
	}
	longest := ""
	for name := range recordedValues {
		if len(name) > len(longest) && strings.HasPrefix(id, name) {
			longest = name
		}
	}
	if longest == "" {
		return recordedAs{}
	}
	as := recordedValues[longest].read()
	if as.with != "" {
		as.of = id[len(longest):]
	}
	return as
}

// recordedIn returns how an entry has a change. A value that goes with its record is there as a whole.
func recordedIn(change auditlog.RecordChange) recordedAs {
	as := recordedOf(change.Table, change.ID)
	if as.with != "" && change.Added() != change.Removed() {
		return as.along()
	}
	return as
}

// along is how the history has a value that goes with its record, when it does.
func (as recordedAs) along() recordedAs {
	out := allKept.read()
	out.with, out.of = as.with, as.of
	return out
}

// goesAlong reports whether changes also add, or also remove, the record that a value goes with.
func (as recordedAs) goesAlong(change Change, changes []Change) bool {
	came, went := change.Before == nil, change.After == nil
	return as.with != "" && came != went && slices.ContainsFunc(changes, func(c Change) bool {
		return c.Table == as.with && c.ID == as.of && (c.Before == nil) == came && (c.After == nil) == went
	})
}

// isValue reports whether a table holds named text values.
func isValue(table string) bool { return table == Values.table || table == SettingValues.table }

// partsOf splits a stored record into its parts. A named value that is recorded as a whole, or that
// is no JSON object, is one part without a name.
func partsOf(table string, as recordedAs, raw json.RawMessage) (map[string]json.RawMessage, error) {
	if raw == nil {
		return nil, nil
	}
	if isValue(table) {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return nil, err
		}
		if as.whole || !as.known {
			return map[string]json.RawMessage{"": raw}, nil
		}
		raw = json.RawMessage(text)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
