// SPDX-License-Identifier: MIT

// Package domain defines the core CashFlux entity types and their enumerations.
// It is pure Go (no platform dependencies, no build tags) so it can be reused by
// the WebAssembly UI and exercised by native tests.
package domain

// AccountClass distinguishes things you own from things you owe.
type AccountClass string

const (
	// ClassAsset is something you own or are owed.
	ClassAsset AccountClass = "asset"
	// ClassLiability is something you owe.
	ClassLiability AccountClass = "liability"
)

// AllAccountClasses lists every valid account class.
var AllAccountClasses = []AccountClass{ClassAsset, ClassLiability}

func (c AccountClass) String() string { return string(c) }

// Valid reports whether c is a known account class.
func (c AccountClass) Valid() bool {
	switch c {
	case ClassAsset, ClassLiability:
		return true
	default:
		return false
	}
}

// AccountType is the specific kind of account.
type AccountType string

const (
	// TypeChecking is an everyday bank checking account.
	TypeChecking AccountType = "checking"
	// TypeDebit is a debit-card account.
	TypeDebit AccountType = "debit"
	// TypeSavings is a savings account.
	TypeSavings AccountType = "savings"
	// TypeCash is physical cash held outside a bank.
	TypeCash AccountType = "cash"
	// TypeCreditCard is a revolving credit card, a liability.
	TypeCreditCard AccountType = "credit_card"
	// TypeLineOfCredit is a revolving line of credit, a liability.
	TypeLineOfCredit AccountType = "line_of_credit"
	// TypeLoan is an installment loan, a liability.
	TypeLoan AccountType = "loan"
	// TypePersonalLoan is a personal installment loan, a liability.
	TypePersonalLoan AccountType = "personal_loan"
	// TypeMortgage is a home loan, a liability.
	TypeMortgage AccountType = "mortgage"
	// TypeUtilities is a utility/HOA/service account — a recurring obligation you
	// owe (electric, water, HOA dues), so it classes as a liability.
	TypeUtilities AccountType = "utilities"
	// TypeInvestment is a brokerage or other investment account.
	TypeInvestment AccountType = "investment"
	// TypeRetirement is a retirement account such as a 401(k) or IRA.
	TypeRetirement AccountType = "retirement"
	// TypeCrypto is a cryptocurrency holding.
	TypeCrypto AccountType = "crypto"
	// TypeProperty represents a real-estate asset (e.g. a home) whose value is a
	// periodic user-entered estimate rather than a reconciled cash balance.
	TypeProperty AccountType = "property"
	// TypeVehicle represents a vehicle asset (e.g. a car) whose value is a
	// periodic user-entered estimate rather than a reconciled cash balance.
	TypeVehicle AccountType = "vehicle"
	// TypeOther is any account that fits no other type.
	TypeOther AccountType = "other"
)

// AllAccountTypes lists every valid account type.
var AllAccountTypes = []AccountType{
	TypeChecking, TypeDebit, TypeSavings, TypeCash, TypeCreditCard,
	TypeLineOfCredit, TypeLoan, TypePersonalLoan, TypeMortgage, TypeUtilities,
	TypeInvestment, TypeRetirement, TypeCrypto, TypeProperty, TypeVehicle, TypeOther,
}

func (t AccountType) String() string { return string(t) }

// SecurityType is the kind of security a Holding represents, so stocks/securities
// investments can be categorized (and allocated) distinctly from balance-tracked
// "traditional" investment accounts. Empty is treated as SecurityOther.
type SecurityType string

const (
	SecurityStock      SecurityType = "stock"
	SecurityETF        SecurityType = "etf"
	SecurityMutualFund SecurityType = "mutual_fund"
	SecurityBond       SecurityType = "bond"
	SecurityCrypto     SecurityType = "crypto"
	SecurityCash       SecurityType = "cash"
	// SecurityOption is a right to buy or sell. It is held in contracts, and its price is that of one
	// contract, not of one of the shares it stands for.
	SecurityOption SecurityType = "option"
	SecurityOther  SecurityType = "other"
)

// AllSecurityTypes lists every valid security type (picker order).
var AllSecurityTypes = []SecurityType{
	SecurityStock, SecurityETF, SecurityMutualFund, SecurityBond, SecurityCrypto, SecurityCash, SecurityOption, SecurityOther,
}

func (s SecurityType) String() string { return string(s) }

// Normalized returns the security type, mapping the empty value to SecurityOther.
func (s SecurityType) Normalized() SecurityType {
	if s == "" {
		return SecurityOther
	}
	return s
}

// Valid reports whether s is a known security type (empty is allowed — it means
// "unspecified" and normalizes to other).
func (s SecurityType) Valid() bool {
	if s == "" {
		return true
	}
	for _, v := range AllSecurityTypes {
		if v == s {
			return true
		}
	}
	return false
}

// Valid reports whether t is a known account type.
func (t AccountType) Valid() bool {
	for _, v := range AllAccountTypes {
		if v == t {
			return true
		}
	}
	return false
}

// IsReconcilable reports whether an account of this type is ever reconciled
// against an outside statement — the question that decides whether a
// CLEARED-only balance means anything for it (C685).
//
// Four types are not. A utility/HOA account is a tracking shell: it records an
// obligation the household owes a service provider, and nobody receives a
// statement of it to tick rows against. Property, vehicle and crypto accounts are
// ESTIMATED on a revaluation cadence rather than reconciled (see
// internal/revalue) — their worth is an opinion refreshed periodically, not a
// figure a counterparty confirms.
//
// The distinction matters because a cleared balance shown beside a real balance
// reads as a SECOND claim about what is owed. On a utility shell whose balance is
// zero — every bill posted and every bill paid — a cleared-only figure of a few
// hundred dollars is not a reconciliation aid, it is the card saying you owe
// money you do not owe.
func (t AccountType) IsReconcilable() bool {
	switch t {
	case TypeUtilities, TypeProperty, TypeVehicle, TypeCrypto:
		return false
	default:
		return true
	}
}

// Class returns the natural account class for a type (liabilities are debts).
func (t AccountType) Class() AccountClass {
	switch t {
	case TypeCreditCard, TypeLineOfCredit, TypeLoan, TypePersonalLoan, TypeMortgage, TypeUtilities:
		return ClassLiability
	default:
		return ClassAsset
	}
}

// IsLiability reports whether the type represents money owed.
func (t AccountType) IsLiability() bool { return t.Class() == ClassLiability }

// IsInstallment reports whether this liability type is repaid on a fixed
// schedule rather than revolving (C204).
//
// Loans and mortgages amortize: a lender set a term and a payment, and the
// balance walks predictably to zero. Credit cards and lines of credit do not —
// the balance moves with spending and whatever is repaid — so they have no
// schedule to draw, only a payoff projection from the payment chosen. Utilities
// are neither; they are a recurring obligation, not borrowed principal.
func (t AccountType) IsInstallment() bool {
	switch t {
	case TypeLoan, TypePersonalLoan, TypeMortgage:
		return true
	}
	return false
}

// IsRevolving reports whether this liability type carries a revolving balance: a
// credit card or line of credit. Installment loans are not revolving, and neither
// are utilities, which are a recurring obligation rather than borrowed principal,
// so it is not the complement of IsInstallment within liabilities.
func (t AccountType) IsRevolving() bool {
	switch t {
	case TypeCreditCard, TypeLineOfCredit:
		return true
	}
	return false
}

// IsInvestment reports whether the type holds investment positions: brokerage,
// retirement, or crypto. These are the accounts shown on the Investments page.
func (t AccountType) IsInvestment() bool {
	switch t {
	case TypeInvestment, TypeRetirement, TypeCrypto:
		return true
	default:
		return false
	}
}

// IsSavingsLike reports whether the type is a savings or investment vehicle you
// deliberately fund each month — savings, investment, retirement, or crypto. It
// selects the accounts the zero-based Budgets view lists under "Savings &
// investments" for a per-account monthly savings budget.
func (t AccountType) IsSavingsLike() bool {
	switch t {
	case TypeSavings, TypeInvestment, TypeRetirement, TypeCrypto:
		return true
	default:
		return false
	}
}

// CategoryKind classifies a category as income or expense.
type CategoryKind string

const (
	KindIncome  CategoryKind = "income"
	KindExpense CategoryKind = "expense"
)

// AllCategoryKinds lists every valid category kind.
var AllCategoryKinds = []CategoryKind{KindIncome, KindExpense}

func (k CategoryKind) String() string { return string(k) }

// Valid reports whether k is a known category kind.
func (k CategoryKind) Valid() bool {
	switch k {
	case KindIncome, KindExpense:
		return true
	default:
		return false
	}
}

// Scope marks whether an entity belongs to one member or the whole household.
// A shared (group-level) entity uses GroupOwnerID as its owner.
type Scope string

const (
	ScopeIndividual Scope = "individual"
	ScopeShared     Scope = "shared"
)

// AllScopes lists every valid scope.
var AllScopes = []Scope{ScopeIndividual, ScopeShared}

func (s Scope) String() string { return string(s) }

// Valid reports whether s is a known scope.
func (s Scope) Valid() bool {
	switch s {
	case ScopeIndividual, ScopeShared:
		return true
	default:
		return false
	}
}

// BudgetDirection is which way money has to move for a budget to be doing well.
//
// Every budget until now was a spending CAP: less is better, and passing the
// number is the failure. A household that wants to budget its saving or its
// investing needs the opposite reading — the number is a floor to reach, and
// passing it is the success. That is not a display detail: it inverts the
// near/over thresholds, the pace projection, the bar's tone and what the issues
// rail counts as a problem.
//
// It is an explicit field rather than something inferred from the tracked
// categories' kind, deliberately. Inferring it would silently invert a budget
// the moment a category was mistyped, and a household with a mixed set would get
// a reading nobody chose. Explicit means a wrong-looking budget instead of a
// wrong-behaving one.
type BudgetDirection string

const (
	// DirectionSpend is a spending cap: staying under the limit is the goal.
	// The zero value, so every existing budget keeps its meaning with no
	// migration.
	DirectionSpend BudgetDirection = ""
	// DirectionSave is a contribution target: reaching the amount is the goal.
	DirectionSave BudgetDirection = "save"
)

// AllBudgetDirections lists every valid direction in display order.
var AllBudgetDirections = []BudgetDirection{DirectionSpend, DirectionSave}

func (d BudgetDirection) String() string { return string(d) }

// Valid reports whether d is a known direction.
func (d BudgetDirection) Valid() bool {
	switch d {
	case DirectionSpend, DirectionSave:
		return true
	default:
		return false
	}
}

// IsSaving reports whether the budget measures money set aside rather than money
// spent.
func (d BudgetDirection) IsSaving() bool { return d == DirectionSave }

// TargetKind is the shape of a budget's optional funding target (BG1). It drives
// how "still needed to fund this period" is computed beyond the plain limit:
// refilling back up to a level, setting a fixed amount aside, or accumulating a
// lump sum by a deadline (delegated to a linked goal).
type TargetKind string

const (
	// TargetNone means the budget has no funding target beyond its limit.
	TargetNone TargetKind = ""
	// TargetRefillUpTo tops the budget up to TargetAmount each period, crediting
	// whatever is already funded (rollover-aware) — "refill to $200".
	TargetRefillUpTo TargetKind = "refill-up-to"
	// TargetSetAside puts a fixed TargetAmount aside every period regardless of
	// the current balance — "set aside $60".
	TargetSetAside TargetKind = "set-aside"
	// TargetByDate accumulates TargetAmount by TargetDate. Accumulation is not
	// duplicated here: a by-date target delegates its pace to a linked goal
	// (LinkedGoalID) so the goals package owns the math.
	TargetByDate TargetKind = "by-date"
)

// AllTargetKinds lists every valid budget target kind (excluding the empty none).
var AllTargetKinds = []TargetKind{TargetRefillUpTo, TargetSetAside, TargetByDate}

func (k TargetKind) String() string { return string(k) }

// Valid reports whether k is a known target kind (the empty "none" included).
func (k TargetKind) Valid() bool {
	switch k {
	case TargetNone, TargetRefillUpTo, TargetSetAside, TargetByDate:
		return true
	default:
		return false
	}
}

// Period is a budgeting period.
type Period string

const (
	// PeriodWeekly is a 7-day rolling window anchored to the household week-start.
	PeriodWeekly Period = "weekly"
	// PeriodBiweekly is a 14-day window on a stable fortnightly grid (every 2 weeks).
	PeriodBiweekly Period = "biweekly"
	// PeriodSemimonthly splits each calendar month into two halves: the 1st–15th and the 16th–end.
	PeriodSemimonthly Period = "semimonthly"
	// PeriodMonthly is a full calendar month.
	PeriodMonthly Period = "monthly"
	// PeriodQuarterly is a three-month calendar quarter (Q1–Q4).
	PeriodQuarterly Period = "quarterly"
	// PeriodYearly is the full calendar year (Jan 1 – Dec 31).
	PeriodYearly Period = "yearly"
)

// AllPeriods lists every valid period in display order.
var AllPeriods = []Period{
	PeriodWeekly, PeriodBiweekly, PeriodSemimonthly,
	PeriodMonthly, PeriodQuarterly, PeriodYearly,
}

func (p Period) String() string { return string(p) }

// Label returns a human-friendly name for the period.
func (p Period) Label() string {
	switch p {
	case PeriodWeekly:
		return "Weekly"
	case PeriodBiweekly:
		return "Every 2 weeks"
	case PeriodSemimonthly:
		return "Twice a month"
	case PeriodQuarterly:
		return "Quarterly"
	case PeriodYearly:
		return "Year"
	default:
		return "Monthly"
	}
}

// Valid reports whether p is a known period.
func (p Period) Valid() bool {
	switch p {
	case PeriodWeekly, PeriodBiweekly, PeriodSemimonthly, PeriodMonthly, PeriodQuarterly, PeriodYearly:
		return true
	default:
		return false
	}
}

// TaskStatus is the completion state of a to-do item.
type TaskStatus string

const (
	StatusOpen TaskStatus = "open"
	StatusDone TaskStatus = "done"
)

// AllTaskStatuses lists every valid task status.
var AllTaskStatuses = []TaskStatus{StatusOpen, StatusDone}

func (s TaskStatus) String() string { return string(s) }

// Valid reports whether s is a known task status.
func (s TaskStatus) Valid() bool {
	switch s {
	case StatusOpen, StatusDone:
		return true
	default:
		return false
	}
}

// TaskPriority ranks a to-do item.
type TaskPriority string

const (
	PriorityLow    TaskPriority = "low"
	PriorityMedium TaskPriority = "med"
	PriorityHigh   TaskPriority = "high"
)

// AllTaskPriorities lists every valid task priority.
var AllTaskPriorities = []TaskPriority{PriorityLow, PriorityMedium, PriorityHigh}

func (p TaskPriority) String() string { return string(p) }

// Valid reports whether p is a known task priority.
func (p TaskPriority) Valid() bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh:
		return true
	default:
		return false
	}
}

// GoalKind is what a goal measures its progress by. A goal need not be financial:
// a checklist goal is driven by its linked to-dos, a milestone is a single
// done/not-done step, and a habit tracks a streak of recurring check-ins.
type GoalKind string

const (
	// GoalKindFinancial is a savings target measured in money (TargetAmount /
	// CurrentAmount). This is the default: the empty string is treated as
	// financial for backwards-compatibility with goals created before this field.
	GoalKindFinancial GoalKind = "financial"
	// GoalKindChecklist measures progress by its linked to-dos: percent complete =
	// completed linked tasks / total linked tasks. It has no money target.
	GoalKindChecklist GoalKind = "checklist"
	// GoalKindMilestone is a single binary objective — done or not done — with an
	// optional target date. Completion is recorded in Goal.DoneAt.
	GoalKindMilestone GoalKind = "milestone"
	// GoalKindHabit tracks a streak of recurring check-ins toward a target count
	// (e.g. "log expenses weekly for 12 weeks"); progress = check-ins / HabitTarget.
	GoalKindHabit GoalKind = "habit"
)

// AllGoalKinds lists every valid goal kind in display order.
var AllGoalKinds = []GoalKind{GoalKindFinancial, GoalKindChecklist, GoalKindMilestone, GoalKindHabit}

func (k GoalKind) String() string { return string(k) }

// Valid reports whether k is a known, non-empty goal kind.
func (k GoalKind) Valid() bool {
	for _, v := range AllGoalKinds {
		if v == k {
			return true
		}
	}
	return false
}

// Label returns a human-friendly name for the goal kind.
func (k GoalKind) Label() string {
	switch k {
	case GoalKindChecklist:
		return "Checklist"
	case GoalKindMilestone:
		return "Milestone"
	case GoalKindHabit:
		return "Habit"
	default:
		return "Savings"
	}
}

// IsFinancial reports whether the kind tracks money (the default). Non-financial
// kinds (checklist/milestone/habit) don't use TargetAmount/CurrentAmount.
func (k GoalKind) IsFinancial() bool {
	return k == "" || k == GoalKindFinancial
}

// RelatedType names the kind of entity a task is linked to.
type RelatedType string

const (
	RelatedNone        RelatedType = "none"
	RelatedAccount     RelatedType = "account"
	RelatedBudget      RelatedType = "budget"
	RelatedGoal        RelatedType = "goal"
	RelatedTransaction RelatedType = "transaction"
	RelatedDocument    RelatedType = "document"
	// RelatedReviewQueue links a task to the transactions Review inbox as a
	// whole (the aggregate "review your backlog" task) rather than to one
	// entity — the UI opens the guided inbox instead of navigating to a record.
	RelatedReviewQueue RelatedType = "review-queue"
)

// AllRelatedTypes lists every valid related type.
var AllRelatedTypes = []RelatedType{
	RelatedNone, RelatedAccount, RelatedBudget, RelatedGoal, RelatedTransaction, RelatedDocument,
	RelatedReviewQueue,
}

func (r RelatedType) String() string { return string(r) }

// Valid reports whether r is a known related type.
func (r RelatedType) Valid() bool {
	for _, v := range AllRelatedTypes {
		if v == r {
			return true
		}
	}
	return false
}

// TaskSource records how a task was created.
type TaskSource string

const (
	SourceManual TaskSource = "manual"
	SourceAI     TaskSource = "ai"
	SourceNudge  TaskSource = "nudge"
)

// AllTaskSources lists every valid task source.
var AllTaskSources = []TaskSource{SourceManual, SourceAI, SourceNudge}

func (s TaskSource) String() string { return string(s) }

// Valid reports whether s is a known task source.
func (s TaskSource) Valid() bool {
	switch s {
	case SourceManual, SourceAI, SourceNudge:
		return true
	default:
		return false
	}
}

// TxnSource records the provenance of a transaction — how it entered the ledger.
// It is set at each creation path so the ledger can show (and filter by) where a
// row came from. An empty value means the source was not recorded (e.g. a row
// created before provenance tracking) and reads as "—" in the UI.
type TxnSource string

const (
	// TxnSourceManual is a row a person entered by hand (quick-add, the add form, a
	// balance reconcile adjustment, or a user-initiated transfer).
	TxnSourceManual TxnSource = "manual"
	// TxnSourceImported is a row parsed from an uploaded file (CSV import).
	TxnSourceImported TxnSource = "imported"
	// TxnSourceScanned is a row extracted from an uploaded document or receipt image
	// (the vision/extract import path).
	TxnSourceScanned TxnSource = "scanned"
	// TxnSourceRecurring is a row generated automatically from a recurring rule, bill,
	// or goal contribution.
	TxnSourceRecurring TxnSource = "recurring"
	// TxnSourceAssistant is a row created by the in-app AI assistant (chat agent).
	TxnSourceAssistant TxnSource = "assistant"
)

// AllTxnSources lists every known transaction source, in display order.
var AllTxnSources = []TxnSource{
	TxnSourceManual, TxnSourceImported, TxnSourceScanned, TxnSourceRecurring, TxnSourceAssistant,
}

func (s TxnSource) String() string { return string(s) }

// Valid reports whether s is a known, non-empty transaction source.
func (s TxnSource) Valid() bool {
	switch s {
	case TxnSourceManual, TxnSourceImported, TxnSourceScanned, TxnSourceRecurring, TxnSourceAssistant:
		return true
	default:
		return false
	}
}

// Label is the human-readable name shown in the ledger's Source column and filter.
// An unset or unknown source reads as an em dash so untracked rows are obvious
// rather than blank.
func (s TxnSource) Label() string {
	switch s {
	case TxnSourceManual:
		return "Manual"
	case TxnSourceImported:
		return "Imported"
	case TxnSourceScanned:
		return "Scanned"
	case TxnSourceRecurring:
		return "Recurring"
	case TxnSourceAssistant:
		return "Assistant"
	default:
		return "—"
	}
}

// TaxLine is a Schedule C line number as the form writes it ("8", "16b", "24b").
//
// The valid set and its labels live in internal/schedulec — the taxonomy is data
// about a tax form, not a property of the domain, and it changes when the form
// does rather than when the model does.
type TaxLine string
