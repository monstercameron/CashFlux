// SPDX-License-Identifier: MIT

package domain

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// GroupOwnerID is the owner identifier used for shared (household-level) entities.
const GroupOwnerID = "group"

// MemberRole is the permission tier assigned to a household member.
// It controls what operations the member may perform when role-enforcement
// is wired (future tickets). The zero value ("") is treated as RoleAdmin
// by the memberrole package to give existing members full access after
// a schema migration.
type MemberRole string

const (
	// RoleOwner is the primary household owner — full control including
	// member management. Assigned automatically to the default member
	// (IsDefault=true) when a dataset is first created.
	RoleOwner MemberRole = "owner"

	// RoleAdmin is a trusted household member with full access to financial
	// entities but no member-management permission. This is the default for
	// all non-default members and for legacy rows that pre-date the role field.
	RoleAdmin MemberRole = "admin"

	// RoleViewer is a read-only member who can see data but may not create,
	// edit, or delete any entity.
	RoleViewer MemberRole = "viewer"
)

// Member is a person in the household/group. Members are owners of individual
// pools and are labels within the single local dataset (no auth).
type Member struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color,omitempty"`
	IsDefault bool   `json:"isDefault,omitempty"`
	// Role is the member's permission tier. The zero value is treated as
	// RoleAdmin by the memberrole package for backwards-compatibility with
	// datasets created before this field existed.
	Role   MemberRole     `json:"role,omitempty"`
	Prefs  MemberPrefs    `json:"prefs,omitempty"`
	Custom map[string]any `json:"custom,omitempty"`
	// Order is the place in the list: higher than that of everybody who was there before. It is 0
	// for people added before CashFlux kept it. See memberrole.Ordered.
	Order int `json:"order,omitempty"`
}

// MemberPrefs holds a member's personal overrides layered over the household
// defaults (§1.19). Every field is optional ("" / zero = inherit the household
// value); resolution is in internal/memberprefs. Kept as plain strings so the
// domain stays dependency-light. DateStyle mirrors prefs.DateStyle values
// ("iso"/"us"/"eu"/"long"); DefaultAccountID / DefaultMemberID seed the quick-add
// for this member.
type MemberPrefs struct {
	DateStyle        string `json:"dateStyle,omitempty"`
	DefaultAccountID string `json:"defaultAccountId,omitempty"`
	DefaultMemberID  string `json:"defaultMemberId,omitempty"`
}

// IsZero reports whether no per-member preference is set (all inherit).
func (p MemberPrefs) IsZero() bool {
	return p.DateStyle == "" && p.DefaultAccountID == "" && p.DefaultMemberID == ""
}

// Account is anything you own (asset) or owe (liability). Optional fields apply
// only to the relevant class; a zero value means "unset".
type Account struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	OwnerID string `json:"ownerId"` // member ID, or GroupOwnerID

	// OwnershipShares optionally records fractional ownership of this account as
	// integer percentage points per member (e.g. {"m1": 60, "m2": 40}). When
	// non-empty the values must sum to exactly 100. An empty/nil map means the
	// account is owned wholly by OwnerID (the binary-ownership default); any
	// stored JSON that pre-dates this field deserialises to nil with no migration
	// needed. NetByOwner honours these shares instead of OwnerID when set.
	OwnershipShares map[string]int `json:"ownershipShares,omitempty"`

	Scope Scope        `json:"scope"`
	Class AccountClass `json:"class"`
	Type  AccountType  `json:"type"`
	// Institution is the name of the financial institution that holds this account
	// (e.g. "Chase", "Wells Fargo", "Fidelity"). Optional; omitted from JSON when
	// empty so existing stored rows round-trip to "" with no migration needed.
	Institution string `json:"institution,omitempty"`
	// Mask is the account's trailing digits as the bank prints them ("6500",
	// "1677") — the last four of the account number, not the number itself.
	//
	// It exists because a statement descriptor identifies the far side of a
	// transfer by exactly this and nothing else: "Transfer to Savings *6500",
	// "Transfer to Account Ending 1677". Without it those digits resolve to
	// nothing, and an imported transfer can only be paired on amount and date —
	// which cannot tell two $750 movements on the same day apart (C692).
	//
	// Deliberately NOT the full account number. The last four is what every
	// descriptor prints, it is what pairing needs, and storing more would put a
	// credential in a file the user exports and mails to themselves for no gain.
	// Optional; empty means transfers to this account cannot be matched by
	// descriptor. Additive: existing rows round-trip to "" with no migration.
	Mask string `json:"mask,omitempty"`
	// InstitutionID references a domain.Institution entity (AC10) — the structured
	// institution directory that grounds Multi-Institution Analytics with a real
	// entity instead of the free-text Institution string. Optional; empty means the
	// account belongs to no directory institution. When an institution is deleted,
	// reassign-on-delete clears this back to "" (accounts fall back to no-institution).
	// Additive: existing rows round-trip to "" with no migration.
	InstitutionID string `json:"institutionId,omitempty"`
	// DocRefs are the documents attached to this account (AC8): statements, contracts,
	// titles, payoff letters — each a reference to a stored domain.Artifact plus dated
	// filing metadata and an optional renewal/expiry date (AC17). A file named here
	// counts as used (see internal/kernelread/fileuse). Additive; empty for existing
	// rows.
	DocRefs []AccountDocRef `json:"docRefs,omitempty"`
	// BeneficiaryNote is a free-text beneficiary / transfer-on-death (TOD) note for
	// this account (AC16) — e.g. "TOD to Jane Doe (spouse)", "beneficiary form on file
	// with Fidelity". Plain text that travels in the estate emergency pack. NEVER store
	// logins or passwords here — that is the encrypted credential vault's job. Additive;
	// empty for existing rows.
	BeneficiaryNote string      `json:"beneficiaryNote,omitempty"`
	Currency        string      `json:"currency"`
	OpeningBalance  money.Money `json:"openingBalance"`
	// LiabilitySign fixes how debt is booked, even after the balance crosses zero.
	// Missing legacy values are derived once from OpeningBalance on store ingress.
	LiabilitySign LiabilitySign `json:"liabilitySign,omitempty"`
	// DebtRepair is set once a debt that stored what is owed as positive was converted (#530).
	DebtRepair  *DebtRepair `json:"debtRepair,omitempty"`
	BalanceAsOf time.Time   `json:"balanceAsOf"`
	// KnownSince is the first day, or moment, on which somebody said what was in the account, from the first
	// confirmation after it on. No later one moves it (ConfirmedAt). KnownFrom also answers for an account that was
	// never confirmed again, and kernelread.Accounts for one that was before the app kept this.
	KnownSince time.Time `json:"knownSince,omitzero"`
	// PastConfirmed are the days before BalanceAsOf on which somebody said what is owed on a loan, the earliest first.
	// They say which due dates were open when a payment was made (repay.Payments). ConfirmedAt keeps them.
	PastConfirmed []time.Time `json:"pastConfirmed,omitempty"`
	// VarName is an optional explicit variable name for this account in the formula/widget
	// engine. When set, the account's figures are exposed as account_<slug(VarName)>_* (e.g.
	// account_checking_balance) instead of the name-derived slug. Empty = derive from Name.
	VarName string `json:"varName,omitempty"`

	// Liability-only fields.
	CreditLimit money.Money `json:"creditLimit,omitempty"`
	// InterestRateAPR is the annual rate, or nil when no rate has been recorded
	// (WF4-b).
	//
	// It is a POINTER because a rate of zero is not a missing rate. As a plain
	// float64 there was no way to say "nobody has told us", so every consumer read
	// `<= 0` as unknown — which quietly claims a genuine 0% promotional card or a
	// family loan at no interest is missing its rate, and told the household its
	// payoff date could not be trusted for a figure it had entered deliberately.
	//
	// Reach for RateAPR / WithRateAPR rather than the field: they make the
	// question "is one recorded?" impossible to skip, and keep callers from
	// sharing a pointer between two copies of an account.
	//
	// The JSON name and omitempty are unchanged, so a dataset written before this
	// change simply has no key where the rate was zero, and decodes to nil — the
	// same "unknown" those datasets already meant.
	InterestRateAPR *float64 `json:"interestRateApr,omitempty"`
	// RateHistory records dated interest-rate changes (oldest first) for a variable-rate loan or
	// debt. Older files without it load as nil and use InterestRateAPR for all dates.
	RateHistory []RateChange `json:"rateHistory,omitempty"`
	MinPayment  money.Money  `json:"minPayment,omitempty"`
	// PaymentIncludes is the part of MinPayment that pays for something else than the loan, such as
	// taxes and insurance. It never lowers the debt. Nil means that nobody said, zero that there is none.
	PaymentIncludes *money.Money `json:"paymentIncludes,omitempty"`
	// PastPayments are the values that MinPayment and PaymentIncludes had before, by the day until which they
	// held. PaymentOn and IncludesOn apply them.
	PastPayments  []PastPayment `json:"pastPayments,omitempty"`
	DueDayOfMonth int           `json:"dueDayOfMonth,omitempty"`
	// TermMonths and OriginationDate are the two facts an INSTALLMENT loan needs
	// that a revolving one does not (C204). A credit card has no term — it is
	// paid down, not paid off on a schedule — which is why these sit beside the
	// other liability fields rather than being required of every account.
	//
	// Without a term, the app can compute a payoff PLAN for a loan (how long at
	// $X a month) but not its actual amortization schedule, because that schedule
	// is defined by the term the lender set, not by the payment the borrower
	// happens to make. Zero means unknown, and callers must treat it as "we
	// cannot draw the schedule" rather than as a zero-month loan.
	//
	// Additive: existing accounts load with zero values and round-trip through
	// JSON unchanged; no store migration.
	TermMonths      int       `json:"termMonths,omitempty"`
	OriginationDate time.Time `json:"originationDate,omitempty"`
	// StatementDay is the day of the month (1–31) a liability's statement closes —
	// distinct from DueDayOfMonth, which is THE payment due day (the day a payment is
	// owed). The statement-close day feeds the real billing cycle: the on-time payment
	// window runs statement-close → due day, and TX9 bill-matching tightens its
	// occurrence window to that cycle. Zero (the default) means unknown; omitted from
	// JSON when zero so existing rows round-trip with no migration needed. Liability-only.
	StatementDay    int    `json:"statementDay,omitempty"`
	Lender          string `json:"lender,omitempty"`
	IncludeInPayoff *bool  `json:"includeInPayoff,omitempty"` // nil = default (every liability but a mortgage)

	// APY is the account's annual percentage yield as a percent (e.g. 4.4 for
	// 4.4%). Optional and asset-side: when set on a savings/investment account it
	// drives the interest-aware goal ETA (goalinterest.Project) — a goal linked to
	// this account projects its finish date with monthly compounding. Distinct from
	// ExpectedReturnAPR (the allocation-engine scoring input): APY is the concrete,
	// user-entered yield the goal projection compounds. Zero (the default) means no
	// yield and the goal falls back to linear pace math. Omitted from JSON when zero
	// so existing rows round-trip with no migration needed.
	APY float64 `json:"apy,omitempty"`

	// Allocation-engine attributes (asset-side).
	ExpectedReturnAPR float64   `json:"expectedReturnApr,omitempty"`
	LiquidityScore    int       `json:"liquidityScore,omitempty"` // 0..100
	StabilityScore    int       `json:"stabilityScore,omitempty"` // 0..100
	LockUntil         time.Time `json:"lockUntil,omitempty"`

	// MonthlySavings is the amount the household plans to put into this savings/investment
	// account each month — the per-account monthly savings budget the zero-based view
	// counts toward "assigned". Zero (the default) means no planned contribution. Stored
	// in the account's own currency; omitted from JSON when zero so existing rows
	// round-trip unchanged.
	MonthlySavings money.Money `json:"monthlySavings,omitempty"`

	// RevalueDays optionally overrides the staleness/revaluation cadence for this
	// account, in whole days (AC5). Manual-asset accounts — property, vehicles,
	// crypto — should not share checking's staleness clock: a house is worth
	// re-estimating quarterly, not nagged monthly. Zero (the default) means "use
	// the per-type cadence" (see internal/revalue); a positive value is an
	// explicit per-account override that wins over the type default. Omitted from
	// JSON when zero so existing rows round-trip with no migration needed.
	RevalueDays int `json:"revalueDays,omitempty"`

	// Reconciliations is the account's reconciliation history, oldest first:
	// one entry per recorded statement reconciliation (when it was recorded,
	// the statement's closing date, and the statement balance). The newest
	// entry's StatementDate is the account's "reconciled through" date. Capped
	// by the reconcile package when recording. Omitted from JSON when empty so
	// existing rows round-trip with no migration needed.
	Reconciliations []Reconciliation `json:"reconciliations,omitempty"`

	// SaidBalances are the days for which somebody said what was in the account, oldest first and each once.
	// Balance corrections make the books say the same, see internal/provisional.
	SaidBalances []SaidBalance `json:"saidBalances,omitempty"`

	// StatementSince is when the present form for a statement began: when the last one was finished or
	// a finished one was reopened. The forms are kept apart from the account and out of the history, so
	// this is what an Undo brings back to show the form of that time again. Zero is the first form.
	StatementSince time.Time `json:"statementSince,omitzero"`

	// FreshnessExempt, when true, excludes this account from stale-balance
	// tracking entirely — no nudges, no stale badge, regardless of how old the
	// balance is. For accounts the user deliberately doesn't maintain (a memo
	// account, an estimate they'll never reconcile). Omitted from JSON when
	// false so existing rows round-trip with no migration needed.
	FreshnessExempt bool `json:"freshnessExempt,omitempty"`

	// FreshnessSnoozeUntil, when set, suppresses stale-balance nudges for this
	// account until the given date ("ignore until…"). Unlike a session dismissal
	// it persists, and unlike FreshnessExempt it expires. Zero = no snooze.
	// Omitted from JSON when zero so existing rows round-trip unchanged.
	FreshnessSnoozeUntil time.Time `json:"freshnessSnoozeUntil,omitempty"`

	// ExcludeFromNetWorth, when true, keeps this account visible in its class
	// views but omits it from the net_worth / assets / liabilities figures (AC11).
	// For accounts a household tracks but does not consider part of their own net
	// worth — a managed trust, a child's custodial account, a business account.
	// The net-worth surface DISCLOSES how many accounts are excluded by choice,
	// exactly as it discloses accounts dropped for a missing exchange rate — the
	// figure is never silently reduced. Omitted from JSON when false so existing
	// rows round-trip with no migration needed.
	ExcludeFromNetWorth bool `json:"excludeFromNetWorth,omitempty"`

	Archived bool           `json:"archived,omitempty"`
	Custom   map[string]any `json:"custom,omitempty"`

	// Notes is free-text the user attaches to the account (e.g. "joint account with
	// mum", branch, reminders). Plain text — for secrets/logins use the encrypted
	// credential vault, never this field (it rides the dataset export + sync).
	Notes string `json:"notes,omitempty"`
}

// IsLiability reports whether the account is a debt, using its STORED class — the
// source of truth. This honours an explicit override (e.g. an "Other"-type account the
// user flagged as a liability), where AccountType.Class() alone would not. Prefer this
// over t.Type.IsLiability() anywhere a formula asks "is this account money owed?".
func (a Account) IsLiability() bool { return a.Class == ClassLiability }

// CountsInNetWorth reports whether this account belongs in household net-worth,
// asset and liability totals. Excluded accounts remain available to class views
// and ordinary balance and cash-flow calculations.
func (a Account) CountsInNetWorth() bool { return !a.Archived && !a.ExcludeFromNetWorth }

// LiabilitySign is the fixed sign used to represent an amount owed.
type LiabilitySign string

const (
	// LiabilityPositiveOwed means charges add and payments subtract.
	LiabilityPositiveOwed LiabilitySign = "positive_owed"
	// LiabilityNegativeOwed means charges subtract and payments add.
	LiabilityNegativeOwed LiabilitySign = "negative_owed"
)

// WithLiabilitySign fills an unset liability convention from its opening balance.
// Zero-opening liabilities default to positive amounts owed. Explicit conventions
// are preserved, including when the opening balance is later corrected.
func (a Account) WithLiabilitySign() Account {
	if a.IsLiability() && a.LiabilitySign == "" {
		a.LiabilitySign = LiabilityPositiveOwed
		if a.OpeningBalance.Amount < 0 {
			a.LiabilitySign = LiabilityNegativeOwed
		}
	}
	return a
}

// InflowSign returns the booking direction for money entering the account.
// For liabilities this is the direction of a payment, independent of live balance.
func (a Account) InflowSign() int64 {
	if a.IsLiability() && a.WithLiabilitySign().LiabilitySign == LiabilityPositiveOwed {
		return -1
	}
	return 1
}

// IsInstallment reports whether this account is a liability repaid on a fixed
// schedule — a loan or a mortgage — as opposed to a revolving one (C204).
//
// The distinction matters because only an installment loan HAS an amortization
// schedule: a credit card's balance is paid down at whatever rate the holder
// chooses, so there is no lender-set term to draw. Surfaces that offer a
// schedule must gate on this, or a credit card will be shown a table of
// payments nobody agreed to.
func (a Account) IsInstallment() bool { return a.IsLiability() && a.Type.IsInstallment() }

// HasLoanTerms reports whether this account carries enough to draw an actual
// amortization schedule: it is an installment loan AND someone recorded the
// term. Separate from IsInstallment because "this is a mortgage" and "we know
// its term" are different facts, and a surface that conflates them shows an
// empty schedule instead of asking for the missing number.
func (a Account) HasLoanTerms() bool { return a.IsInstallment() && a.TermMonths > 0 }

// APR is a recorded interest rate, for struct literals that would otherwise need
// a temporary just to take its address. APR(0) is a genuine zero percent; nil is
// no rate on file (WF4-b).
func APR(v float64) *float64 { return &v }

// RateAPR returns the account's annual interest rate and whether one has been
// recorded (WF4-b).
//
// The pair is the point: "0" and "nobody said" are different answers, and a
// caller that takes only the number cannot tell a 0% family loan from a rate
// nobody has filled in. Prefer this to reading the field.
func (a Account) RateAPR() (float64, bool) {
	if a.InterestRateAPR == nil {
		return 0, false
	}
	return *a.InterestRateAPR, true
}

// HasRateAPR reports whether a rate has been recorded, whatever its value.
func (a Account) HasRateAPR() bool { return a.InterestRateAPR != nil }

// RateAPROrZero is the rate for arithmetic that treats an unrecorded rate as no
// interest — carry cost, projected balances. Callers that must DISTINGUISH the
// two want RateAPR instead; this exists so the ones that genuinely do not are
// explicit about it rather than dereferencing.
func (a Account) RateAPROrZero() float64 {
	r, _ := a.RateAPR()
	return r
}

// WithRateAPR returns a copy carrying the given rate. It takes the address of a
// local, so two copies of an account never share one pointer and an edit to one
// cannot reach through to the other.
func (a Account) WithRateAPR(v float64) Account {
	r := v
	a.InterestRateAPR = &r
	return a
}

// WithoutRateAPR returns a copy with no rate recorded — the state that says
// nobody has told us, as opposed to a rate of zero.
func (a Account) WithoutRateAPR() Account {
	a.InterestRateAPR = nil
	a.RateHistory = nil
	return a
}

// Reconciliation is one recorded statement reconciliation on an account: the
// moment the cleared balance was confirmed to match a bank statement. At is
// when the user recorded it; StatementDate is the statement's closing date (the
// "reconciled through" point — zero falls back to At); StatementBalance is the
// statement's closing balance in the account's currency.
type Reconciliation struct {
	At               time.Time   `json:"at"`
	StatementDate    time.Time   `json:"statementDate,omitempty"`
	StatementBalance money.Money `json:"statementBalance"`
	// DifferenceMinor records the unresolved statement−cleared discrepancy when
	// the reconciliation was force-completed (QA R3 CF-02). Zero for an exact
	// match. Additive JSON — older datasets simply read zero.
	DifferenceMinor int64 `json:"differenceMinor,omitempty"`
	// Forced marks a reconciliation the user completed despite a non-zero
	// difference, after an explicit warning.
	Forced bool `json:"forced,omitempty"`
}

// Through returns the reconciliation's effective "reconciled through" date:
// the statement date when present, otherwise the recording time.
func (r Reconciliation) Through() time.Time {
	if !r.StatementDate.IsZero() {
		return r.StatementDate
	}
	return r.At
}

// Is reports whether two values are the same match with a statement.
func (r Reconciliation) Is(other Reconciliation) bool {
	return r.At.Equal(other.At) && r.Through().Equal(other.Through())
}

// LongestText is how many letters fit into a name or a note. Somebody who pastes a whole file into a name has a page
// that takes minutes to draw, and a record too large to be sent to another device.
const LongestText = 100_000

// SaidBalance is what somebody said that an account held at the end of a day.
type SaidBalance struct {
	Day time.Time `json:"day"`
	// Minor is in the currency of the account and as a person reads it: money owed is negative.
	Minor int64 `json:"minor"`
	// Entered is there when it was said on the day itself. It is what the entries that were typed for that day came
	// to by then: what somebody types for the day later happened after they looked, and comes on top.
	Entered *int64 `json:"entered,omitempty"`
	// KnownTxnIDs are those entries. They were in the balance, also when somebody corrects or deletes one of them
	// later. A balance from before they were kept has none, and only Entered.
	KnownTxnIDs []string `json:"knownTxnIds,omitempty"`
	// Text is what the correction is called in the ledger.
	Text string `json:"text,omitempty"`
}

// Is reports whether two values say the same.
func (s SaidBalance) Is(other SaidBalance) bool {
	return s.Day.Equal(other.Day) && s.Minor == other.Minor && s.Text == other.Text && (s.Entered == nil) == (other.Entered == nil) &&
		(s.Entered == nil || *s.Entered == *other.Entered) && slices.Equal(s.KnownTxnIDs, other.KnownTxnIDs)
}

// Knowing returns the balance with one more entry of its day that was in it. It is the same for one that was said later
// than on the day, which has everything of the day, and for one from before the entries were kept.
func (s SaidBalance) Knowing(id string) SaidBalance {
	if s.Entered == nil || len(s.KnownTxnIDs) == 0 && *s.Entered != 0 || slices.Contains(s.KnownTxnIDs, id) {
		return s
	}
	s.KnownTxnIDs = append(slices.Clone(s.KnownTxnIDs), id)
	slices.Sort(s.KnownTxnIDs)
	return s
}

// Category classifies transactions as income or expense; categories may nest.
type Category struct {
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Kind  CategoryKind `json:"kind"`
	Color string       `json:"color,omitempty"`
	// Icon is the name of a glyph from the fixed list, or empty when nobody chose one.
	// Unknown names count as empty and never fail when reading.
	Icon             string `json:"icon,omitempty"`
	ParentID         string `json:"parentId,omitempty"`
	Deductible       bool   `json:"deductible,omitempty"`
	InvestmentReturn bool   `json:"investmentReturn,omitempty"`
	// TaxLine is the Schedule C line this category's spending belongs on
	// (FP-T1e), e.g. "18" for office expense or "24b" for deductible meals.
	//
	// A string, and the FORM's own numbering, because the form's lines are not
	// numeric: 16a and 16b are separate deductions, and normalizing them to 16
	// would merge two things the form keeps apart on purpose.
	//
	// Empty means UNASSIGNED, which reports as unassigned rather than being swept
	// into "Other expenses" — line 27a is a real line with real rules, and
	// treating "we do not know" as "put it there" turns an open question into a
	// filed position. Only meaningful when Deductible is true.
	TaxLine TaxLine `json:"taxLine,omitempty"`
	// CategoryClass groups the category for flex budgeting (BG2): fixed,
	// non-monthly, or flex. Empty reads as ClassFlex — see Category.ClassOf.
	CategoryClass CategoryClass `json:"categoryClass,omitempty"`
	// Need marks whether spending in this category counts as a need or a want
	// for 50/30/20 planning, independent of CategoryClass. Empty reads as unset.
	Need   CategoryNeed   `json:"need,omitempty"`
	Custom map[string]any `json:"custom,omitempty"`
}

// Transaction is a single money movement. A positive Amount is income, a
// negative Amount is an expense. When TransferAccountID is set, the transaction
// is a transfer leg and is excluded from income/expense totals.
type Transaction struct {
	ID                string          `json:"id"`
	AccountID         string          `json:"accountId"`
	Date              time.Time       `json:"date"`
	Payee             string          `json:"payee,omitempty"`
	Desc              string          `json:"desc"`
	CategoryID        string          `json:"categoryId,omitempty"`
	Amount            money.Money     `json:"amount"`
	Splits            []CategorySplit `json:"splits,omitempty"`
	TransferAccountID string          `json:"transferAccountId,omitempty"`
	// TransferGroupID names the RELATIONSHIP between the two legs of one move,
	// durably (C680). TransferAccountID says which account is on the other side;
	// it does not say WHICH row over there, so every pair operation had to
	// re-derive the partner by matching date, amount, sign and account — and that
	// derivation breaks on exactly the cases it is needed for. Editing a leg's
	// amount stopped the two looking reciprocal (C629); an FX pair never matched
	// at all, because the legs carry different magnitudes by design; two
	// same-amount moves on one day are ambiguous to it.
	//
	// Both legs written by CreateTransferPair share one id, and it survives amount
	// and date edits, so the partner stays findable by identity rather than by
	// resemblance. Empty on legacy rows and on a leg classified by hand from an
	// import, which is why the matcher still falls back to the old heuristic —
	// this narrows the ambiguity, it does not pretend to have removed it.
	TransferGroupID string `json:"transferGroupId,omitempty"`
	Cleared         bool   `json:"cleared,omitempty"`
	// ClearedAt is WHEN this transaction was marked cleared. Zero means it has
	// not cleared, or that it cleared before the app began recording the moment
	// (EC-4) — the two are indistinguishable in old data, and neither is evidence.
	//
	// It exists because "cleared" as a bare bool cannot answer how long an account
	// usually takes to clear a charge, and without that there is no window to be
	// late against. Set it through MarkCleared rather than by hand, so the flag
	// and the moment can never disagree.
	ClearedAt time.Time `json:"clearedAt,omitempty"`
	Tags      []string  `json:"tags,omitempty"`
	// MemberIDs is the source of truth for transaction ownership. MemberID is
	// retained only to migrate older datasets; transaction JSON canonicalizes it.
	MemberIDs   []string `json:"memberIds,omitempty"`
	MemberID    string   `json:"memberId,omitempty"`
	SourceDocID string   `json:"sourceDocId,omitempty"`
	// Source records how this transaction entered the ledger (manual entry, CSV
	// import, document scan, recurring rule, AI assistant). Empty = not recorded
	// (e.g. created before provenance tracking); reads as "—". See domain.TxnSource.
	Source      TxnSource       `json:"source,omitempty"`
	Attachments []AttachmentRef `json:"attachments,omitempty"`
	Custom      map[string]any  `json:"custom,omitempty"`
	// Reviewed marks an entry the user has explicitly confirmed on entry, so
	// auto-review workflows (ActionFlagReview) skip tagging it "needs-review"
	// (L43 — suppress the auto-tag on confident manual entry).
	Reviewed bool `json:"reviewed,omitempty"`
	// Filing says what became of the category that the app chose by itself, if it did.
	Filing Filing `json:"filing,omitempty"`
	// ExcludeFromReports, when true, keeps this transaction in account balances
	// and net worth (it IS a real money movement) but drops it from budget spend,
	// income/expense totals, category spend, and reports — for reimbursements,
	// cash-back, a gift, or a one-off that would otherwise skew the analysis.
	// (TXC-1.) The exclusion is applied at the analytics aggregation layer
	// (ledger.PeriodTotals, reports, budgeting.Spent), never in balance math.
	ExcludeFromReports bool `json:"excludeFromReports,omitempty"`
	// BalanceCheckpointAt marks this row as a PROVISIONAL BALANCE CHECKPOINT and
	// records the date the balance was true as of (C684).
	//
	// A checkpoint is the adjustment written when someone updates an account's
	// current balance from something they read — an app, a phone call, the bank's
	// website — before the statement that will confirm it arrives. It is real for
	// balance purposes and fiction for reporting purposes: the account genuinely
	// holds that much, but the difference was not earned or spent, so counting it
	// as income or spending invents a payday or a shopping trip that never
	// happened.
	//
	// It used to be an ordinary "Balance adjustment" transaction, which meant the
	// user had to remember to tag it and exclude it by hand every single time, and
	// nothing removed it once the statement finally landed — so the adjustment and
	// the statement's own rows both counted, and the account drifted by exactly the
	// adjustment.
	//
	// The date is the point the balance was true as of, which is NOT the date the
	// row is posted on: someone entering Friday's balance on Monday means Friday.
	// Zero on every ordinary transaction. Additive; JSON round-trips.
	BalanceCheckpointAt time.Time `json:"balanceCheckpointAt,omitempty"`
	// Note is free-text the user attaches to a single transaction (a memo — e.g.
	// "split with Priya, she owes half"), distinct from Desc (the payee/what) and
	// Tags. Empty = none. (TXC-2.)
	Note string `json:"note,omitempty"`
	// HoldingID tags this transaction as income PAID OUT BY a specific investment
	// position — a dividend, a distribution, bond interest (FP-T1f).
	//
	// It is a tag, not a link that changes the money: the transaction still posts
	// to its account exactly as before. What it adds is attribution, which is the
	// only way to answer "what has this position actually paid me" — a question a
	// balance chart cannot answer, because a dividend and a price rise move the
	// balance identically while being different facts about the same money.
	//
	// Empty means untagged, and untagged income is reported AS untagged rather
	// than apportioned across positions.
	HoldingID string `json:"holdingId,omitempty"`

	// GoalID links this purchase to the goal that FUNDED it (WF18).
	//
	// The gap this closes was named in internal/rules/rules.go: "a transaction
	// carries no goal reference at all — goals attach to accounts and categories
	// — so it is a data-model question, not a missing action". This is that
	// question answered.
	//
	// It exists so a budget can tell apart two spends that look identical in the
	// ledger: money that blew the month's grocery budget, and money that came out
	// of a fund saved for exactly this. Both are real spending; only one is
	// overspending, and a budget that cannot see the difference punishes people
	// for executing the plan they made.
	//
	// Empty means ordinary spending, which is what every existing transaction
	// loads as.
	GoalID string `json:"goalId,omitempty"`

	// BillAccountID marks this transaction as a recurring BILL PAYMENT toward a
	// liability account (id). The Debt page reads the most recent such payment as
	// the account's actual monthly payment (distinct from its minimum), and links
	// back to the payments as proof. Empty = not a bill payment.
	BillAccountID string `json:"billAccountId,omitempty"`
	// SubscriptionName marks this transaction as a payment toward a SUBSCRIPTION,
	// keyed by the subscription's name (subscriptions are detected from history and
	// have no stable id, so the name is the link). The Subscriptions page reads the
	// most recent such payment as the subscription's last confirmed payment and links
	// back to the payments as proof. Empty = not a subscription payment.
	SubscriptionName string `json:"subscriptionName,omitempty"`
	// DebtMark says how the amount got the sign it has, on a debt that was converted (#530).
	DebtMark *DebtMark `json:"debtMark,omitempty"`
	// ShareSource says who decided the amount of an entry booked for a loan payment (interest or
	// taxes and insurance). Empty means booked by the app; ShareByPerson keeps recalculation from
	// overwriting a person's statement correction.
	ShareSource ShareSource `json:"shareSource,omitempty"`
	// MoneyBack marks an incoming non-transfer transaction as money back (a refund or
	// reimbursement) without a linked purchase (#922). Until it is linked to a purchase via a
	// refund pair, it lowers spending in its category on its own day instead of counting as
	// income. Once linked, the linked-refund rule applies and it is never counted twice.
	// Omitted from JSON when false so older files load and round-trip unchanged.
	MoneyBack bool `json:"moneyBack,omitempty"`
}

// AttachmentRef links a transaction to an Artifact-backed receipt, document, or
// imported source. ArtifactID points at domain.Artifact.ID; Kind/MIME are cached
// display hints so transaction rows can show a paperclip/preview without loading
// the full artifact bytes.
type AttachmentRef struct {
	ArtifactID string `json:"artifactId"`
	Name       string `json:"name,omitempty"`
	Kind       string `json:"kind,omitempty"`
	MIME       string `json:"mime,omitempty"`
}

// Formula is a saved sandboxed-formula calculation the user named to reuse — a
// custom KPI over their live figures. Expr is evaluated by internal/formula
// against the live Env; Enabled lets the user keep one without surfacing it.
type Formula struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Expr    string `json:"expr"`
	Enabled bool   `json:"enabled,omitempty"`
}

// AllocationProfile is a saved set of capital-allocation criterion weights — a
// named mix of how much to favor returns, stability, liquidity, debt reduction,
// and goal progress. The Allocate screen maps these to the scoring engine's
// weights. The weights are plain floats (need not sum to 1; scoring normalizes
// by their total). GoalProgress is optional — older saved profiles without it
// load as 0, which simply means goal progress doesn't influence their ranking.
type AllocationProfile struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Returns       float64 `json:"returns"`
	Stability     float64 `json:"stability"`
	Liquidity     float64 `json:"liquidity"`
	DebtReduction float64 `json:"debtReduction"`
	GoalProgress  float64 `json:"goalProgress,omitempty"`
}

// PlanItemKind distinguishes a recurring monthly assumption from a one-time one.
type PlanItemKind string

const (
	// PlanItemRecurring is a cash flow applied every month of the horizon.
	PlanItemRecurring PlanItemKind = "recurring"
	// PlanItemOneTime is a single cash flow in a specific horizon month.
	PlanItemOneTime PlanItemKind = "one_time"
)

// PlanItem is one assumption in a Plan: a labeled cash flow that is either a
// recurring monthly amount or a one-time amount in a specific horizon month.
// Amounts are integer minor units; positive is an inflow, negative an outflow.
type PlanItem struct {
	ID     string       `json:"id"`
	Label  string       `json:"label"`
	Kind   PlanItemKind `json:"kind"`
	Amount int64        `json:"amount"`
	Month  int          `json:"month,omitempty"` // one-time only: 1-based month within the horizon
	// Day is the day of a one-time amount, within the month that Month names. Plans of older versions
	// only have the month.
	Day time.Time `json:"day,omitzero"`
	// AnnualGrowthPct makes a RECURRING item change every year — a raise, or an
	// expense that tracks inflation (FP-T3a). Zero means flat, which is what
	// every plan did before this existed.
	//
	// Applied on ANNIVERSARIES, not smoothed across the year, because that is how
	// the thing being modelled actually happens: a raise arrives in one month and
	// the eleven months before it are unaffected. Smoothing would misstate every
	// intermediate month to make one number at the end come out the same.
	//
	// Ignored on one-time items — a single payment in month 7 has no year over
	// which to grow.
	AnnualGrowthPct float64 `json:"annualGrowthPct,omitempty"`
}

// Plan is a saved what-if scenario: a starting balance (the base scenario)
// projected over HorizonMonths under a set of assumptions (Items). The Planning
// screen runs it through the forecast engine to show a net-worth curve. Amounts
// are integer minor units in the household base currency.
type Plan struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	HorizonMonths int        `json:"horizonMonths"`
	StartBalance  int64      `json:"startBalance"`
	Items         []PlanItem `json:"items,omitempty"`
	// From is the first day of its first month. Plans of older versions have none, so they start in the
	// month in which somebody looks.
	From time.Time `json:"from,omitzero"`
	// Household plans start with what the household has, and go on with what it usually keeps.
	// StartBalance means nothing for them.
	Household bool `json:"household,omitempty"`
	// AnnualReturnPct makes the projected balance EARN a return each month
	// (FP-T3a). Zero means the balance only moves by the plan's items, which is
	// what every plan did before this existed.
	//
	// Applied to a POSITIVE balance only. A return on a negative balance would
	// make debt shrink by itself, which is the opposite of what happens: a
	// household in overdraft pays interest, it does not earn it.
	AnnualReturnPct float64 `json:"annualReturnPct,omitempty"`
}

// RecurringCadence is how often a recurring cash flow repeats.
type RecurringCadence string

const (
	CadenceDaily       RecurringCadence = "daily" // every day — used by the goal review cadence
	CadenceWeekly      RecurringCadence = "weekly"
	CadenceBiweekly    RecurringCadence = "biweekly" // every 14 days (C152) — common payday/bill cycle
	CadenceMonthly     RecurringCadence = "monthly"
	CadenceSemimonthly RecurringCadence = "semimonthly" // twice a month, ~1st & 15th (C152)
	CadenceQuarterly   RecurringCadence = "quarterly"
	CadenceYearly      RecurringCadence = "yearly"
)

// Recurring is a scheduled cash flow that repeats on a cadence — a bill, a
// paycheck, a subscription. Amount is signed (negative = money out) and carries
// its currency, mirroring Transaction; Autopost (later) turns due ones into real
// transactions. The forecast/planning features read these.
type Recurring struct {
	ID      string           `json:"id"`
	Label   string           `json:"label"`
	Amount  money.Money      `json:"amount"`
	Cadence RecurringCadence `json:"cadence"`
	// Assumed is the amount as it was when an older record without a currency was given one, and nothing said that
	// it is the right one. While it still is the amount, the household is asked.
	Assumed *money.Money `json:"assumed,omitempty"`
	NextDue time.Time    `json:"nextDue"`
	// DueDay is the day of the month the item falls on when NextDue had to move to the end of a
	// shorter month: 31 while NextDue is February 28. Zero means the day of NextDue.
	DueDay int `json:"dueDay,omitempty"`
	// MonthDays are the two days of an item that comes twice a month, when they are not the 1st and the
	// 15th. They stay empty for those, so older books need no change.
	MonthDays  MonthDays `json:"monthDays,omitzero"`
	AccountID  string    `json:"accountId,omitempty"`
	CategoryID string    `json:"categoryId,omitempty"`
	// PaysAccountID is the loan or card that this bill pays, whatever its amount. PaysNoDebt says that
	// it pays none, although it looks like it. With neither nobody has said, and the bill is only
	// guessed to pay a debt: txnclassify.DebtPaidBy has the one answer for all three.
	PaysAccountID string `json:"paysAccountId,omitempty"`
	PaysNoDebt    bool   `json:"paysNoDebt,omitempty"`
	Autopost      bool   `json:"autopost,omitempty"`
	// Autopay marks a bill the biller charges automatically (the user doesn't pay it
	// by hand). Distinct from Autopost (which posts the due occurrence into the
	// ledger): Autopay is informational — it relaxes "you need to pay this" framing
	// and lets reminders read "Autopay — make sure funds are available" (C157).
	Autopay bool `json:"autopay,omitempty"`
	// Moves are the payments that somebody put on another day than the rhythm does. Most items have
	// none. A move stays until the schedule or a later move passes its payment, so that undoing the
	// payment finds the day again. Payments applies them.
	Moves []DueMove `json:"moves,omitempty"`
	// PastAmounts are the values that Amount had before, by the day until which they held. AmountOn applies them.
	PastAmounts []PastAmount `json:"pastAmounts,omitempty"`
	// History is what the bill was before each change that means something for a budget, the oldest first. Versions
	// has it with what the bill is now, and KeepHistory writes it.
	History []BillVersion `json:"history,omitempty"`
	// FirstDue is the first due day that a bill that is spread over months puts money aside for since its last change.
	// Without one, as for a bill from before there was a history, every month puts the same part aside.
	FirstDue time.Time `json:"firstDue,omitzero"`
	// SmoothIntoBudgets opts an annual/quarterly bill into sinking-fund smoothing
	// (XC3): instead of a single large hit landing in one budget period, the off
	// periods accrue a virtual monthly set-aside and the landing period is offset so
	// it reads roughly on-pace. Only annual and quarterly cadences smooth; monthly and
	// shorter cadences ignore the flag. A system-managed sinking-fund goal ("Set aside
	// for <label>") is created and maintained while this is on, and dissolved when the
	// recurring is deleted or the flag is cleared. Additive; existing recurrings load
	// with it off. JSON round-trips; no store migration needed.
	SmoothIntoBudgets bool `json:"smoothIntoBudgets,omitempty"`
	// Paused marks a recurring the household has temporarily suspended: it keeps
	// its definition and history but is skipped by scheduling, forecasting, and
	// auto-post while paused (the lineup renders it quietly, "keeps watching").
	// Additive and view-neutral — existing recurrings load with it off, and the
	// flag JSON round-trips through the plain-struct store path with no migration.
	// Consumers that must ignore paused items filter on this field; the domain
	// type itself stays inert so nothing silently changes behaviour on load.
	Paused bool `json:"paused,omitempty"`
	// Service lists the bill on the Accounts page as a service (a utility, subscription or other
	// recurring bill). A service is not an account, so it stays out of the asset, liability and
	// net worth totals. Its monthly cost still counts toward budgets and reports, because it is a
	// recurring bill. JSON round-trips with no store migration.
	Service bool `json:"service,omitempty"`
	// Provider names who the service comes from, such as "Comcast Xfinity". It is free text,
	// and the add form suggests the household's institutions.
	Provider string `json:"provider,omitempty"`
	// CreatedAt records when the recurring item was created so newly added bills do not invent
	// unconfirmed occurrences strictly before they existed. Zero on legacy records.
	CreatedAt time.Time `json:"createdAt,omitzero"`
	// RemovedOn records the day a bill was removed when past or current months still count it
	// (a payment or money set aside for it). Hidden from every list, form, choice, forecast and
	// match; returned only by kernelread.RecurringWithRemoved for past-month calculations. Zero
	// means not removed (and matches older files).
	RemovedOn time.Time `json:"removedOn,omitzero"`
	// CancelledOn is when somebody said that they cancelled it. It is not saved with the item: a
	// SubscriptionCancellation knows it, and cancelwatch.Mark fills it in for those who read items.
	CancelledOn time.Time `json:"-"`
}

// Active reports whether this recurring participates in scheduling and forecasting: true unless it
// is paused, was cancelled, or was removed. It is the single predicate callers use so "skip those"
// reads the same everywhere. A due date from before it was cancelled may still be open; DueDates has it.
func (r Recurring) Active() bool { return !r.Paused && r.CancelledOn.IsZero() && r.RemovedOn.IsZero() }

// Smooths reports whether this recurring participates in sinking-fund smoothing:
// the opt-in flag is set AND the cadence is one that benefits from smoothing
// (rarer than monthly — a large amount spread over several off periods). Monthly
// and shorter cadences never smooth even with the flag set, because there are no
// off periods to accrue across.
func (r Recurring) Smooths() bool {
	return r.SmoothIntoBudgets && !r.Amount.IsPositive() && r.Cadence.Months() > 1
}

// MonthlyEquivalent returns what the item comes to by month in minor units: a twelfth of what it is
// in a year, rounded once, an exact half away from zero. What does not fit is cut off at the largest
// amount there is; recurringview.Yearly and Monthly report it instead.
func (r Recurring) MonthlyEquivalent() int64 {
	month, err := money.MulDiv(r.Amount.Amount, r.Cadence.TimesAYear(), 12, money.RoundHalfAwayFromZero)
	switch {
	case err == nil:
		return month
	case r.Amount.IsNegative():
		return -math.MaxInt64
	default:
		return math.MaxInt64
	}
}

// SavedInsight is an AI-generated insight the user pinned to revisit later, kept
// separate from to-do tasks so saving an explanation doesn't clutter the list.
type SavedInsight struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

// ChatMessage is one turn in an Insights conversation. Role is "user" or
// "assistant"; Tokens records the assistant turn's TOTAL token usage — context
// plus reply — (0 for user turns). PromptTokens/CompletionTokens carry the
// input(context)/output(reply) split so a reopened conversation can still show
// the honest per-message breakdown and an accurate cost; they are additive and
// absent (0) on conversations saved before the split was recorded.
type ChatMessage struct {
	ID               string    `json:"id"`
	Role             string    `json:"role"`
	Text             string    `json:"text"`
	Tokens           int       `json:"tokens,omitempty"`
	PromptTokens     int       `json:"promptTokens,omitempty"`
	CompletionTokens int       `json:"completionTokens,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	// Sources are the tool runs the answer was computed from, kept so a figure can
	// still be checked when the conversation is reopened weeks later. Additive and
	// absent on messages saved before answers cited their work.
	Sources []ChatSource `json:"sources,omitempty"`
	// Feedback is the reader's verdict on an assistant answer ("up"/"down", or
	// empty for the normal unrated state). It stays on the device with the rest of
	// the conversation — it marks which answers were worth keeping, and is not
	// sent anywhere.
	Feedback string `json:"feedback,omitempty"`
	MessageDetails
}

// ChatSource is one tool run behind an assistant answer: what was consulted, over
// what slice of the data, and the result the model was actually handed. Evidence is
// the substance — a citation whose source cannot be read is only a claim about a
// claim.
type ChatSource struct {
	Tool     string `json:"tool"`
	Label    string `json:"label"`
	Scope    string `json:"scope,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// Conversation is a saved Insights chat: an ordered list of messages with a title
// the user can return to, switch between, and delete. Messages are embedded so a
// conversation round-trips as a single JSON row (and a single export entry).
type Conversation struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	Named     bool          `json:"named,omitempty"` // title was AI-generated; don't auto-derive over it
	Messages  []ChatMessage `json:"messages,omitempty"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
	// Model is the model this conversation was using, so reopening a long
	// analytical thread continues it on the same one rather than on whatever was
	// last picked elsewhere. Empty means the household default. It persists with
	// the conversation because the moment it matters — coming back to a thread
	// tomorrow — is precisely the moment a session-only choice would be gone.
	Model string `json:"model,omitempty"`
	// TokenBudget caps what this conversation may spend in total, in tokens. 0 is
	// no cap.
	TokenBudget int `json:"tokenBudget,omitempty"`
	ConversationDetails
}

// DocumentKind is the source type of an imported document.
type DocumentKind string

const (
	// DocCSV is a pasted/uploaded CSV statement.
	DocCSV DocumentKind = "csv"
	// DocImage is a receipt or statement image read by the vision model.
	DocImage DocumentKind = "image"
)

// DocumentStatus tracks an imported document through its lifecycle.
type DocumentStatus string

const (
	// DocPending means uploaded but not yet read.
	DocPending DocumentStatus = "pending"
	// DocExtracted means a read produced reviewable rows, not yet committed.
	DocExtracted DocumentStatus = "extracted"
	// DocImported means the rows were committed to the ledger.
	DocImported DocumentStatus = "imported"
	// DocFailed means reading the document failed.
	DocFailed DocumentStatus = "failed"
)

// DocumentRow is one extracted line from a document, as reviewed before import.
// Fields are strings (the user can edit them); it mirrors the parser's row shape
// but is persisted independently so a document record isn't tied to the parser.
type DocumentRow struct {
	Date        string `json:"date,omitempty"`
	Description string `json:"description,omitempty"`
	Amount      string `json:"amount,omitempty"`
	Category    string `json:"category,omitempty"`
}

// Document records an imported statement or receipt and the rows read from it, so
// an import can be reviewed, audited, or re-run later. It is the persistent
// counterpart to the in-flight import on the Documents screen.
type Document struct {
	ID         string         `json:"id"`
	Filename   string         `json:"filename,omitempty"`
	Kind       DocumentKind   `json:"kind"`
	UploadedAt time.Time      `json:"uploadedAt"`
	AccountID  string         `json:"accountId,omitempty"`
	MemberID   string         `json:"memberId,omitempty"`
	Status     DocumentStatus `json:"status"`
	Extracted  []DocumentRow  `json:"extracted,omitempty"`
	// RowCount is the number of transactions imported from this document. For CSV
	// imports the raw rows aren't retained, so this records the count for the
	// import-history row (C11) when Extracted is empty.
	RowCount int `json:"rowCount,omitempty"`
	// SkippedCount records how many rows the import skipped as duplicates or
	// parse failures, so the history row can state the full result (#57).
	//
	// It CONFLATES two different outcomes, which is why the two counters below
	// exist (C687). "Skipped 12" reads as a problem when it means twelve rows were
	// already in the ledger, and reads as routine when it means twelve rows could
	// not be parsed and their money is simply missing. Kept for documents written
	// before the split; new imports set it to Duplicates+Failed so old readers
	// stay correct.
	SkippedCount int `json:"skippedCount,omitempty"`
	// DuplicateCount is how many rows the ledger already had. Not a failure — it
	// is the safeguard working, and re-importing an overlapping statement is a
	// normal thing to do.
	DuplicateCount int `json:"duplicateCount,omitempty"`
	// FailedCount is how many rows could not be read at all. This one IS a
	// problem: that money is not in the ledger and nothing else will notice.
	FailedCount int `json:"failedCount,omitempty"`
	// RowsLinked records that this run stamped its transactions with its own id
	// (C687), so "how many of them are still here" is a countable fact.
	//
	// It exists to separate two situations that otherwise look identical from the
	// outside: a run made before stamping existed, where the live count is
	// genuinely unknowable, and a run whose rows were all legitimately deleted
	// afterwards, where the true answer is a confident zero. Reporting the second
	// as "not recorded" is a false claim, and in the direction that worries people.
	RowsLinked bool `json:"rowsLinked,omitempty"`
	// CheckpointID names the pre-import safety checkpoint (#55) taken just
	// before this import committed, enabling per-run "roll back this import"
	// from the history while the checkpoint is still in the ring.
	CheckpointID string `json:"checkpointId,omitempty"`
	// ReadBy names the AI service that read the file, and is empty when the device read it itself.
	ReadBy string `json:"readBy,omitempty"`
}

// IsTransfer reports whether the transaction is a transfer between accounts.
func (t Transaction) IsTransfer() bool { return t.TransferAccountID != "" }

// IsIncome reports whether the transaction counts as income (positive,
// non-transfer).
func (t Transaction) IsIncome() bool { return !t.IsTransfer() && t.Amount.IsPositive() }

// IsExpense reports whether the transaction counts as an expense (negative,
// non-transfer).
func (t Transaction) IsExpense() bool { return !t.IsTransfer() && t.Amount.IsNegative() }

// IsMoneyBack reports whether the transaction is marked as money back on an
// incoming, non-transfer, non-checkpoint entry (#922).
func (t Transaction) IsMoneyBack() bool {
	return t.MoneyBack && !t.IsTransfer() && !t.IsBalanceCheckpoint() && t.Amount.IsPositive()
}

// MarkCleared returns a copy with the cleared flag set and, when it is being
// cleared, the moment recorded (EC-4).
//
// Re-marking an already-cleared transaction keeps the ORIGINAL moment: a bulk
// action that touches a row again did not clear it a second time, and letting it
// restamp would quietly reset every learned clearing window to zero days.
//
// Un-clearing drops the stamp, because a transaction that has not cleared has no
// moment at which it did.
func (t Transaction) MarkCleared(v bool, at time.Time) Transaction {
	if !v {
		t.Cleared = false
		t.ClearedAt = time.Time{}
		return t
	}
	if !t.Cleared || t.ClearedAt.IsZero() {
		t.ClearedAt = at
	}
	t.Cleared = true
	return t
}

// DaysToClear is how long this transaction took to clear, and whether that is
// known.
//
// Unknown covers both "not cleared yet" and "cleared before the app recorded
// when" — neither is evidence of a clearing time, and a caller that treated the
// zero value as "same day" would learn a window of nothing from old data.
func (t Transaction) DaysToClear() (int, bool) {
	if !t.Cleared || t.ClearedAt.IsZero() || t.Date.IsZero() {
		return 0, false
	}
	d := int(t.ClearedAt.Sub(t.Date).Hours() / 24)
	if d < 0 {
		return 0, false // cleared before it happened; the data disagrees with itself
	}
	return d, true
}

// CountsInReports reports whether this transaction should feed budget spend,
// income/expense totals, category spend, and reports. Excluded transactions
// (TXC-1) still count toward account balances and net worth — the exclusion is
// only for the analytical layer, never balance math. So does the correction of a balance: see OnlyCorrects.
func (t Transaction) CountsInReports() bool { return !t.ExcludeFromReports && !t.OnlyCorrects() }

// BudgetGrid is how days fall into weeks and into two weeks: the first day of the week, and a day on which pay came in,
// from which two weeks are counted, or zero for none.
type BudgetGrid struct {
	WeekStart time.Weekday `json:"weekStart"`
	Payday    time.Time    `json:"payday,omitzero"`
}

// CarriedOver is a time in which a budget carried money over: since the first day of a period, or zero when nobody recorded it,
// and for how many periods, or zero for good. EffectiveMonth, when set, is the first day of the month from which the stop
// takes effect so earlier months inside a multi-month period keep carrying.
type CarriedOver struct {
	Since          time.Time `json:"since,omitzero"`
	CapPeriods     int       `json:"capPeriods,omitempty"`
	EffectiveMonth time.Time `json:"effectiveMonth,omitzero"`
}

// Budget is a spending limit for a category, owned by a member (individual) or
// the group (shared).
type Budget struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Scope      Scope       `json:"scope"`
	OwnerID    string      `json:"ownerId"`
	CategoryID string      `json:"categoryId"`
	Period     Period      `json:"period"`
	Limit      money.Money `json:"limit"`
	// Assumed is the amount as it was when an older record without a currency was given one, and nothing said that
	// it is the right one. While it still is the amount, the household is asked.
	Assumed *money.Money `json:"assumed,omitempty"`
	// TrackingOnly tracks a category's spending without assigning a planned
	// allocation or showing misleading spent/limit percentages (#94).
	TrackingOnly bool `json:"trackingOnly,omitempty"`
	Rollover     bool `json:"rollover,omitempty"`
	// RolloverMode selects how unused period money is handled. Empty (RolloverInherit)
	// preserves legacy Rollover and Envelope-method inheritance.
	RolloverMode RolloverMode `json:"rolloverMode,omitempty"`
	// RolloverModeHistory records the RolloverMode effective from each ISO calendar date.
	RolloverModeHistory map[string]RolloverMode `json:"rolloverModeHistory,omitempty"`
	// RolloverStart is the first period that participates in the carry chain.
	// Earlier imported ledger history does not create retroactive carry.
	RolloverStart time.Time `json:"rolloverStart,omitempty"`
	// CarriedUntil says until which ISO calendar date the budget carried money over, and how, for each time that ended: when
	// Rollover was turned off, the envelope method was left, or RolloverCapPeriods became another number. Without such a day
	// to come, today's setting holds, also for a budget from an older version. Who looks at a period asks budgeting.ViewInput.CarriesOn.
	CarriedUntil map[string]CarriedOver `json:"carriedUntil,omitempty"`
	// ReleasedCarry records the signed minor-unit carry balance (in the budget's currency)
	// released when the budget ended, stopped carrying over, or left Envelopes in a month,
	// keyed by the month's first ISO calendar date ("2006-01-02"). Evaluated once on the day
	// of change so later weeks and views from later months keep the exact released amount.
	ReleasedCarry map[string]int64 `json:"releasedCarry,omitempty"`
	// LimitHistory records base limits in force from each ISO calendar date.
	// Missing history uses Limit; one-off adjustments remain in PeriodBoosts.
	LimitHistory map[string]int64 `json:"limitHistory,omitempty"`
	// PeriodHistory says how often the budget started again from each ISO calendar date, the first one also before
	// it. Missing history means Period for all days. Who looks at a day asks budgeting.RhythmOn or budgeting.RangeOn.
	PeriodHistory map[string]Period `json:"periodHistory,omitempty"`
	// GridHistory says by which weeks a budget for one week or two counts from each ISO calendar date, the first one
	// also before it. So another first day of the week, or another payday, leaves the weeks that are over alone.
	// Missing history means that of the household for all days. Only budgeting.RangeOn reads it.
	GridHistory map[string]BudgetGrid `json:"gridHistory,omitempty"`
	// EffectiveFrom records the first period start date where this budget applies.
	// Periods strictly before EffectiveFrom exclude this budget from historical
	// plan totals and counts (#197). Zero for legacy budgets (applies to all periods).
	EffectiveFrom time.Time `json:"effectiveFrom,omitempty"`
	// EndedOn records the exclusive first day of the month in which a budget was removed when
	// past months still count it (the first day of the current month). Hidden from every list,
	// form, choice, search, count and notification from then on; returned only by
	// kernelread.BudgetsWithRemoved for past-month calculations. Zero means still active.
	EndedOn time.Time `json:"endedOn,omitzero"`
	// Methodology overrides the household-level budgeting method for this
	// individual budget. An empty string means "inherit the global method".
	// Valid values are the budgeting.Method* constants ("simple",
	// "zero-based", "envelope"). JSON-persisted; no store migration needed —
	// existing budgets without this field load with the empty string, which
	// correctly falls back to the global method.
	Methodology string         `json:"methodology,omitempty"`
	Custom      map[string]any `json:"custom,omitempty"`
	// VarName is an optional explicit variable name for this budget in the formula/widget
	// engine. When set, the budget's figures are exposed as budget_<slug(VarName)>_* (e.g.
	// budget_rent_remaining) instead of the name-derived slug — so a user can pick a short,
	// stable handle that survives a display-name change. Empty = derive from Name.
	VarName string `json:"varName,omitempty"`
	// RecurringCover, when set, is a standing arrangement that re-applies a cover into
	// this budget at the start of each new period: move AmountMinor of limit into this
	// budget, split across Sources by weight. Nil = no recurring coverage. JSON-
	// persisted; existing budgets load with nil (no migration needed).
	RecurringCover *RecurringCover `json:"recurringCover,omitempty"`
	// CoveredAt is when this budget last received cover money (its limit was topped up
	// from another budget). The UI shows a "Covered" flag while it falls in the current
	// period, then it quietly ages out. Zero = never covered.
	CoveredAt time.Time `json:"coveredAt,omitempty"`
	// CategoryIDs, when non-empty, makes this a MULTI-CATEGORY budget that tracks the
	// combined spend of every listed category (each still rolls up its sub-categories).
	// Empty = a single-category budget tracking CategoryID (the historical shape). New
	// field, additive — existing budgets load with nil and behave exactly as before.
	CategoryIDs []string `json:"categoryIds,omitempty"`
	// TrackedTags, when non-empty, additionally counts any transaction carrying one of these
	// tags toward the budget — regardless of its category — so a budget can track spend that
	// cuts across categories (e.g. a "#vacation" budget spanning travel, dining, and shopping).
	// A tag-matched transaction counts in FULL (tags are transaction-level, not per-split) and
	// only once, no matter how many of these tags it carries. Additive/JSON-persisted; existing
	// budgets load with nil and behave exactly as before.
	TrackedTags []string `json:"trackedTags,omitempty"`
	// Notes is a free-text note attached to the budget (why it exists, review reminders).
	// Plain text; rides the dataset export/sync. Empty = no note. Additive.
	Notes string `json:"notes,omitempty"`
	// PeriodBoosts is a one-time, PER-PERIOD limit adjustment keyed by the period's start
	// date ("2006-01-02"): the effective cap for that period is Limit + PeriodBoosts[key].
	// A "top up this month only" adds to the current period's entry without touching the
	// base Limit (so next period reverts). Values are minor units in the budget's currency
	// and may be negative (this-period cover pulled FROM this budget). Additive; existing
	// budgets load with nil (no boosts).
	PeriodBoosts map[string]int64 `json:"periodBoosts,omitempty"`
	// PeriodTopups records the copyable, unfunded portion of PeriodBoosts.
	// Money moved between budgets or periods is never copied. Legacy boosts
	// without this provenance remain effective, but are conservatively not copied.
	PeriodTopups map[string]int64 `json:"periodTopups,omitempty"`
	// PeriodCovers records one-period Cover moves keyed by period start date
	// ("2006-01-02") and counterparty budget ID, holding the signed minor-unit
	// delta applied to this budget. Additive; existing budgets load with nil.
	PeriodCovers map[string]map[string]int64 `json:"periodCovers,omitempty"`
	// PeriodPoolCovers records amounts drawn from the shared overflow pool into this budget,
	// keyed by period start date ("2006-01-02"), in the budget's currency.
	PeriodPoolCovers map[string]int64 `json:"periodPoolCovers,omitempty"`
	// PeriodNotes is a per-period journal keyed by the period's start date ("2006-01-02"):
	// one short note explaining that period ("December was high because we hosted"). Distinct
	// from Notes, which is the budget's standing note; these are anchored to a single period
	// and surface in the row expand for the viewed period (BG16). Additive; existing budgets
	// load with nil (no per-period notes) and export/import round-trips like every other map.
	PeriodNotes map[string]string `json:"periodNotes,omitempty"`
	// TargetKind is the budget's optional funding-target shape (BG1). Empty
	// (TargetNone) means the budget has no target beyond its Limit. The kind
	// drives how "still needed to fund this period" is computed and feeds BG4's
	// underfunded quick-fill. Additive; existing budgets load with TargetNone.
	TargetKind TargetKind `json:"targetKind,omitempty"`
	// TargetAmount is the target level in minor units: the refill ceiling for
	// TargetRefillUpTo, the fixed per-period amount for TargetSetAside, or the
	// lump-sum goal for TargetByDate. Zero when TargetKind is TargetNone.
	TargetAmount money.Money `json:"targetAmount,omitempty"`
	// TargetDate is the deadline for a TargetByDate target — the date by which
	// TargetAmount should be accumulated. Zero for other target kinds.
	TargetDate time.Time `json:"targetDate,omitempty"`
	// LinkedGoalID links a TargetByDate budget to a goal that owns the
	// accumulation (a by-date target is a goal wearing a budget's clothes). When
	// set, the by-date "needed" reads from the goal's pace instead of being
	// re-derived here. Empty = no linked goal. Additive.
	LinkedGoalID string `json:"linkedGoalId,omitempty"`
	// Direction is which way money has to move for this budget to be doing well:
	// empty (DirectionSpend) is the historical spending cap, DirectionSave makes
	// it a contribution target where reaching the amount is the goal. Additive and
	// zero-valued, so every existing budget loads as a spending cap with no
	// migration. See domain.BudgetDirection for why it is explicit rather than
	// inferred from the tracked categories.
	Direction BudgetDirection `json:"direction,omitempty"`
	// DirectionHistory says which way the budget counted from each ISO calendar date,
	// the first one also before it. Missing history means Direction for all days.
	// Who looks at a day asks budgeting.DirectionOn.
	DirectionHistory map[string]BudgetDirection `json:"directionHistory,omitempty"`
	// RolloverCapPeriods caps how much unused budget a rollover budget may carry
	// forward, as a multiple of the period limit: a neglected budget accumulates at
	// most RolloverCapPeriods × limit of surplus, so a fictional cushion can't build
	// up unbounded (BG5). Zero or negative means UNCAPPED, preserving the historical
	// rollover behavior; existing budgets load with 0 and keep carrying without a
	// ceiling. A carried-forward DEFICIT (envelope debt) is never clamped — the cap
	// limits surplus, not debt. Additive.
	RolloverCapPeriods int `json:"rolloverCapPeriods,omitempty"`
	// TargetSnoozedUntil pauses a funding target without deleting it (WF17).
	//
	// The point is that the CONFIGURATION survives. A household skipping a
	// sinking-fund contribution for two months had only one way to stop the
	// nagging — delete the target — and then had to remember the amount, the kind
	// and the date to put it back. Deleting to silence something is how settings
	// get lost, and the app was making that the only option.
	//
	// While it is in the future the target demands no funding, but it is still
	// THERE and still says so on screen: a snoozed target that looked absent would
	// be indistinguishable from one somebody deleted by accident. It resumes on
	// its own; nothing has to be remembered.
	TargetSnoozedUntil time.Time `json:"targetSnoozedUntil,omitempty"`
}

// IsSaving reports whether this budget measures money set aside rather than
// money spent — the single place the rest of the app asks about direction, so a
// future third direction has one call site to teach.
func (b Budget) IsSaving() bool { return b.Direction.IsSaving() }

// HasTarget reports whether the budget has a funding target beyond its limit (BG1).
//
// A SNOOZED target still counts as having one — the target exists, it is simply
// paused. Callers that must not demand funding right now ask TargetActive
// instead. Folding the snooze in here would make a paused target vanish from
// every surface at once, which is the failure this whole feature exists to
// avoid.
func (b Budget) HasTarget() bool { return b.TargetKind != TargetNone && b.TargetKind != "" }

// TargetSnoozed reports whether the target is paused on the day of now, at the place of now. It asks for
// money again on the day TargetSnoozedUntil.
func (b Budget) TargetSnoozed(now time.Time) bool { return before(now, b.TargetSnoozedUntil) }

// before reports whether the day of now, at the place of now, comes before a day that a record names.
// Those are kept as midnight UTC, which is another moment than midnight at that place.
func before(now, day time.Time) bool {
	return !day.IsZero() && dateutil.CalendarDayUTC(now).Before(dateutil.CalendarDayUTC(day))
}

// TargetActive reports whether the budget is demanding funding right now — it
// has a target and that target is not currently snoozed (WF17).
func (b Budget) TargetActive(now time.Time) bool {
	return b.HasTarget() && !b.TargetSnoozed(now)
}

// PeriodNote returns the journal note recorded for the period starting on the given date
// (empty if none) — the per-period annotation shown in that period's row expand (BG16).
func (b Budget) PeriodNote(periodStart time.Time) string {
	if b.PeriodNotes == nil {
		return ""
	}
	return b.PeriodNotes[periodStart.Format("2006-01-02")]
}

// WithPeriodNote returns a copy of the budget with the note set for the period starting on
// the given date. Trimming to empty deletes the entry (and drops the map when it empties),
// so a cleared note doesn't linger in the dataset.
func (b Budget) WithPeriodNote(periodStart time.Time, note string) Budget {
	key := periodStart.Format("2006-01-02")
	note = strings.TrimSpace(note)
	m := make(map[string]string, len(b.PeriodNotes)+1)
	for k, v := range b.PeriodNotes {
		m[k] = v
	}
	if note == "" {
		delete(m, key)
	} else {
		m[key] = note
	}
	if len(m) == 0 {
		m = nil
	}
	b.PeriodNotes = m
	return b
}

// PeriodBoost returns the one-time limit adjustment recorded for the period starting on
// the given date (0 if none) — the amount added to the base Limit for that period only.
func (b Budget) PeriodBoost(periodStart time.Time) int64 {
	if b.PeriodBoosts == nil {
		return 0
	}
	return b.PeriodBoosts[periodStart.Format("2006-01-02")]
}

// WithPeriodBoost is the compatibility form of WithPeriodBoostChecked. On
// overflow it returns the original budget. Writers must use the checked form.
func (b Budget) WithPeriodBoost(periodStart time.Time, delta int64) Budget {
	updated, err := b.WithPeriodBoostChecked(periodStart, delta)
	if err != nil {
		return b
	}
	return updated
}

// WithPeriodBoostChecked adds unfunded period funding to both the effective
// adjustment and its copyable top-up record, reporting overflow without mutation.
// Balanced money moves must use WithPeriodMoveChecked instead.
func (b Budget) WithPeriodBoostChecked(periodStart time.Time, delta int64) (Budget, error) {
	return b.withPeriodAdjustment(periodStart, delta, true)
}

// WithPeriodMoveChecked adds one leg of a balanced money move. The amount is
// effective in this period but never eligible for month-close top-up copying.
// Both legs must be saved together by the application's atomic write boundary.
func (b Budget) WithPeriodMoveChecked(periodStart time.Time, delta int64) (Budget, error) {
	return b.withPeriodAdjustment(periodStart, delta, false)
}

func (b Budget) withPeriodAdjustment(periodStart time.Time, delta int64, copyable bool) (Budget, error) {
	key := periodStart.Format("2006-01-02")
	amount, err := money.Add(b.PeriodBoosts[key], delta)
	if err != nil {
		return Budget{}, fmt.Errorf("budget %q period adjustment: %w", b.ID, err)
	}
	topup := b.PeriodTopups[key]
	if copyable {
		topup, err = money.Add(topup, delta)
		if err != nil {
			return Budget{}, fmt.Errorf("budget %q copyable top-up: %w", b.ID, err)
		}
	}
	boosts := make(map[string]int64, len(b.PeriodBoosts)+1)
	for k, v := range b.PeriodBoosts {
		boosts[k] = v
	}
	if amount == 0 {
		delete(boosts, key)
	} else {
		boosts[key] = amount
	}
	if len(boosts) == 0 {
		boosts = nil
	}
	b.PeriodBoosts = boosts
	if copyable {
		topups := make(map[string]int64, len(b.PeriodTopups)+1)
		for k, v := range b.PeriodTopups {
			topups[k] = v
		}
		if topup == 0 {
			delete(topups, key)
		} else {
			topups[key] = topup
		}
		if len(topups) == 0 {
			topups = nil
		}
		b.PeriodTopups = topups
	}
	return b, nil
}

// WithPeriodCover records one leg of a non-permanent Cover move against otherID.
func (b Budget) WithPeriodCover(periodStart time.Time, otherID string, delta int64) (Budget, error) {
	if otherID == "" || delta == 0 {
		return b, nil
	}
	key := periodStart.Format("2006-01-02")
	amount, err := money.Add(b.PeriodCovers[key][otherID], delta)
	if err != nil {
		return Budget{}, fmt.Errorf("budget %q period cover: %w", b.ID, err)
	}
	covers := make(map[string]map[string]int64, len(b.PeriodCovers)+1)
	for k, inner := range b.PeriodCovers {
		if k == key {
			continue
		}
		copied := make(map[string]int64, len(inner))
		for id, v := range inner {
			copied[id] = v
		}
		covers[k] = copied
	}
	inner := make(map[string]int64, len(b.PeriodCovers[key])+1)
	for id, v := range b.PeriodCovers[key] {
		inner[id] = v
	}
	if amount == 0 {
		delete(inner, otherID)
	} else {
		inner[otherID] = amount
	}
	if len(inner) > 0 {
		covers[key] = inner
	}
	if len(covers) == 0 {
		covers = nil
	}
	b.PeriodCovers = covers
	return b, nil
}

// TrackedCategoryIDs is the set of categories a budget counts spend against: the
// explicit CategoryIDs for a multi-category budget, otherwise the single CategoryID.
// Always the source of truth for "what does this budget track" — callers should use it
// rather than reading CategoryID directly.
func (b Budget) TrackedCategoryIDs() []string {
	if len(b.CategoryIDs) > 0 {
		return b.CategoryIDs
	}
	if b.CategoryID != "" {
		return []string{b.CategoryID}
	}
	return nil
}

// TracksCategory reports whether the budget directly tracks categoryID (not counting
// sub-category rollup, which the budgeting engine layers on separately).
func (b Budget) TracksCategory(categoryID string) bool {
	for _, id := range b.TrackedCategoryIDs() {
		if id == categoryID {
			return true
		}
	}
	return false
}

// TracksTags reports whether the budget is (also) tracking any tags — a cross-category
// budget.
func (b Budget) TracksTags() bool { return len(b.TrackedTags) > 0 }

// TrackedTagSet returns the budget's tracked tags as a deduped, lowercased, blank-free set.
// De-duping here means a transaction is never double-counted just because the same tag was
// listed twice (or in a different case) on the budget.
func (b Budget) TrackedTagSet() map[string]bool {
	if len(b.TrackedTags) == 0 {
		return nil
	}
	set := make(map[string]bool, len(b.TrackedTags))
	for _, t := range b.TrackedTags {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			set[t] = true
		}
	}
	return set
}

// TracksAnyTag reports whether a transaction carrying txnTags matches this budget's tracked
// tags. A single intersection is enough — the caller counts the transaction once, so
// overlapping tags never inflate the total.
func (b Budget) TracksAnyTag(txnTags []string) bool {
	if len(txnTags) == 0 || len(b.TrackedTags) == 0 {
		return false
	}
	if len(b.TrackedTags) <= 8 {
		for _, tt := range txnTags {
			want := strings.ToLower(strings.TrimSpace(tt))
			if want == "" {
				continue
			}
			for _, bt := range b.TrackedTags {
				if strings.ToLower(strings.TrimSpace(bt)) == want {
					return true
				}
			}
		}
		return false
	}
	set := b.TrackedTagSet()
	if len(set) == 0 {
		return false
	}
	for _, t := range txnTags {
		if set[strings.ToLower(strings.TrimSpace(t))] {
			return true
		}
	}
	return false
}

// CoverShare is one source budget's weighted share in a recurring cover. Weight is a
// fixed ratio; WeightFormula, when non-empty, is evaluated in that source budget's
// context each period instead (so a share can track e.g. cf_budget_priority).
type CoverShare struct {
	BudgetID      string `json:"budgetId"`
	Weight        int    `json:"weight"`
	WeightFormula string `json:"weightFormula,omitempty"`
}

// RecurringCover is a per-period, standing cover arrangement stored on the destination
// budget. Each new period the app moves an amount of limit into the destination, split
// across Sources in proportion to their weights. LastAppliedPeriod is the start date
// (YYYY-MM-DD) of the period last covered, so it applies at most once per period.
//
// The amount is AmountMinor (fixed) unless AmountFormula is set, in which case that
// formula is evaluated in the destination budget's context each period (so e.g.
// `overspend` re-covers whatever the shortfall is that period). Likewise a source's
// weight can be a fixed Weight or a per-source WeightFormula.
type RecurringCover struct {
	AmountMinor       int64          `json:"amountMinor"`
	AmountFormula     string         `json:"amountFormula,omitempty"`
	Sources           []CoverShare   `json:"sources"`
	LastAppliedPeriod string         `json:"lastAppliedPeriod,omitempty"`
	Custom            map[string]any `json:"custom,omitempty"` // user-defined "cover" custom fields (metadata on the standing rule)
}

// GoalDebtStart records when a goal began to pay off its debt. What was owed then follows from the entries of
// the debt, so that a mistake in them that is corrected later is no payment. An entry has only a day, so Before
// names those of the first day that were there already.
type GoalDebtStart struct {
	At     time.Time `json:"at"`
	Before []string  `json:"before,omitempty"`
}

// Goal is a target the household works toward. By default it is a savings
// target (Kind financial: TargetAmount / CurrentAmount), but a goal need not be
// financial — see GoalKind. Any goal, of any kind, may have to-dos linked to it
// (Task.RelatedType=RelatedGoal, RelatedID=Goal.ID); for a checklist goal those
// linked to-dos drive its percent complete.
type Goal struct {
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Scope         Scope       `json:"scope"`
	OwnerID       string      `json:"ownerId"`
	TargetAmount  money.Money `json:"targetAmount"`
	CurrentAmount money.Money `json:"currentAmount"`
	TargetDate    time.Time   `json:"targetDate,omitempty"`
	AccountID     string      `json:"accountId,omitempty"`
	// CreatedAt records when the goal was created so monthly funding compliance
	// history starts when the goal actually began rather than counting earlier
	// months as missed (#193). Zero for legacy goals (backward-compatible).
	CreatedAt time.Time `json:"createdAt,omitempty"`
	// Kind selects how the goal measures progress (financial / checklist /
	// milestone / habit). The empty string is treated as financial for backwards-
	// compatibility with goals created before this field. JSON round-trips
	// automatically; no store migration is needed. See domain.GoalKind.
	Kind GoalKind `json:"kind,omitempty"`
	// DoneAt records when a milestone goal was marked complete (zero = not done).
	// Only meaningful for GoalKindMilestone.
	DoneAt time.Time `json:"doneAt,omitempty"`
	// HabitCadence is the expected check-in rhythm for a habit goal (weekly,
	// monthly, …); HabitTarget is how many check-ins complete it; CheckIns is the
	// recorded check-in timestamps. Only meaningful for GoalKindHabit.
	HabitCadence RecurringCadence `json:"habitCadence,omitempty"`
	HabitTarget  int              `json:"habitTarget,omitempty"`
	CheckIns     []time.Time      `json:"checkIns,omitempty"`
	// Archived marks a completed goal as moved to the "Achieved" section.
	// JSON round-trips automatically; no store schema change is needed.
	Archived bool `json:"archived,omitempty"`
	// Priority orders goals for planning: 1 = high, 2 = medium, 3 = low; 0 (the
	// default) = no explicit priority. Lower number = more important. Drives the
	// priority sort and the compare view. Omitted from JSON when zero so
	// existing rows round-trip with no migration needed.
	Priority int `json:"priority,omitempty"`
	// FundingOrder is the goal's explicit position (1 = first) in the payday
	// waterfall's funding sequence (#65). 0 (the default) = no explicit position;
	// unordered goals fund after ordered ones, ranked by Priority then stored
	// order. Omitted from JSON when zero — existing rows need no migration.
	FundingOrder int `json:"fundingOrder,omitempty"`
	// IsSinkingFund marks the goal as a sinking fund — a bucket you save
	// into regularly for an irregular future expense (car repairs, holidays,
	// annual subscriptions, etc.). Sinking funds are displayed in a dedicated
	// "Sinking funds" section on the Goals screen with their monthly set-aside
	// contribution shown. JSON round-trips automatically; no store migration needed.
	IsSinkingFund bool `json:"isSinkingFund,omitempty"`
	// CategoryID links the sinking fund to a spending category so draw-downs
	// can be matched against categorized transactions (C192). Optional — the
	// field is meaningful mainly for sinking funds but is not constrained to
	// them. JSON round-trips automatically; no store migration needed.
	CategoryID string         `json:"categoryId,omitempty"`
	Custom     map[string]any `json:"custom,omitempty"`
	// VarName is an optional explicit variable name for this goal in the formula/widget
	// engine. When set, the goal's figures are exposed as goal_<slug(VarName)>_* (e.g.
	// goal_emergency_remaining) instead of the name-derived slug. Empty = derive from Name.
	VarName string `json:"varName,omitempty"`
	// Contributions logs financial contributions (oldest first) so the most recent
	// one can be undone from the goal's ⋯ menu. Beyond MaxGoalContributions entries those of
	// earlier months are added up in ContributionHistory; see Goal.RecordContributionChecked.
	// JSON round-trips automatically; no store migration needed.
	Contributions []GoalContribution `json:"contributions,omitempty"`
	// ContributionHistory holds monthly totals for contributions that have aged
	// out of Contributions, oldest first, so a long-running goal's funding shape
	// survives the detailed log's cap (C399). Additive — existing goals load with
	// none, which reads correctly as "no history older than the log".
	ContributionHistory []GoalMonthTotal `json:"contributionHistory,omitempty"`
	// MonthlyContribution is an explicit amount to assign to this goal each month
	// under zero-based budgeting ("give every dollar a job"). When set (> 0) it is
	// what the Budgets zero-based view counts toward the assigned total; when zero
	// the view falls back to the target-date-derived pace (goals.MonthlyNeeded).
	// This lets an open-ended savings/investing goal (no target date) still take a
	// flat monthly assignment. Optional/additive — existing goals load with zero.
	MonthlyContribution money.Money `json:"monthlyContribution,omitempty"`
	// ExpectedReturnBips is the expected annual return on this goal's balance in
	// basis points (e.g. 700 = 7% more after a year), for an investment/long-horizon goal where
	// compounding materially changes the completion date. When > 0 the goal projects
	// its completion by growing the balance at this rate plus monthly contributions;
	// zero means no growth assumed (the default — a plain savings goal). The rate is
	// the user's own assumption; nothing is fetched. Optional/additive, JSON round-trips.
	ExpectedReturnBips int `json:"expectedReturnBips,omitempty"`
	// AccountIDs are the accounts this goal is funded from / draws on (0..N). It
	// generalises the single AccountID (kept for the linked-account drill-down and
	// back-compat); LinkedAccountIDs unions the two so readers see one list. Additive.
	AccountIDs []string `json:"accountIds,omitempty"`
	// NotDebts are accounts with a debt that the goal looks like and does not pay off. A person said so,
	// and is not asked again. A goal whose AccountID is a debt does pay that one off (#734).
	NotDebts []string `json:"notDebts,omitempty"`
	// DebtStart records when this goal was linked to its debt, so that payments made after that count even on
	// the same day. Older goals have none, and count from the day after CreatedAt.
	DebtStart *GoalDebtStart `json:"debtStart,omitempty"`
	// BudgetIDs are the budgets this goal is associated with (0..N) — the budget
	// lines that feed it. Additive; JSON round-trips; no store migration.
	BudgetIDs []string `json:"budgetIds,omitempty"`
	// Allocations are VIRTUAL earmarks: amounts of specific accounts' existing
	// balances reserved for this goal WITHOUT moving money or posting a transaction.
	// Their sum is how much of the target is already "set aside in place" — distinct
	// from CurrentAmount (committed contributions) and Contributions (the undo log).
	// Additive; JSON round-trips.
	Allocations []GoalAllocation `json:"allocations,omitempty"`
	// Spent is what recorded purchases took out of this goal, so that exactly that comes back when
	// one of them is deleted, merged or changed (#582). See goals.Funds.
	Spent []GoalSpending `json:"spent,omitempty"`
	// Moves is the money that left the goal or came back to it other than by being set aside, oldest
	// first. See RecordMove.
	Moves []GoalMove `json:"moves,omitempty"`
	// FinishedOn is the day a person put the goal away. It is zero for goals archived by older
	// versions, which did not keep it.
	FinishedOn time.Time `json:"finishedOn,omitzero"`
	// Idea names the suggestion the goal was started from, when that still matters.
	Idea string `json:"idea,omitempty"`
	// Pauses are the times it waited, oldest first. PausedUntil says whether it waits now.
	Pauses []GoalPause `json:"pauses,omitempty"`
	// ReviewCadence is how often the household wants to revisit this goal (weekly,
	// monthly, quarterly, …). When set, the Goals screen flags the goal for review
	// once the cadence has elapsed since LastReviewedAt. Empty = never nags. Additive.
	ReviewCadence RecurringCadence `json:"reviewCadence,omitempty"`
	// LastReviewedAt is when the goal was last created, edited, contributed to, or
	// explicitly marked reviewed — the anchor the ReviewCadence staleness check counts
	// from. Zero on legacy goals (which carry no cadence, so they never nag). Additive.
	LastReviewedAt time.Time `json:"lastReviewedAt,omitempty"`
	// GoalImageArtifactID references a domain.Artifact (an image) shown as a small
	// "vision" banner on the goal card (GL6) — the picture of what you're saving for.
	// It reuses the artifacts/blobstore join exactly like transaction receipts: the
	// goal holds only the artifact ID, and internal/kernelread/fileuse counts it as a use,
	// so the image is never deleted. Empty = no image. Optional/
	// additive; JSON round-trips; no store migration needed.
	GoalImageArtifactID string `json:"goalImageArtifactId,omitempty"`
	// GoalImageText says what is in that image, for somebody who cannot see it. Another image starts
	// without words. Empty when nobody wrote any. Additive.
	GoalImageText string `json:"goalImageText,omitempty"`
	// PausedUntil pauses the goal until this date (GL7). While paused, contributions
	// aren't expected and the pace logic treats the goal as not-behind (it stops
	// scolding) — pausing is a CHOSEN state, not a failure. Zero = not paused. The
	// projected finish shifts by the paused span (see goals.PauseProjection), and the
	// goal resurfaces once at pause end via a gentle, dismissible nudge. Optional/
	// additive; JSON round-trips; no store migration needed.
	PausedUntil time.Time `json:"pausedUntil,omitempty"`
	// Pledges records each household member's pledged MONTHLY contribution toward a
	// shared goal (GL5): memberID → pledged amount. Small, additive data that
	// survives the multi-user sync upgrade (TX15-stubbed today). Empty on a solo or
	// unpledged goal. The pledge shape is intentionally independent of actual
	// contributions, which are attributed separately via GoalContribution.MemberID.
	Pledges map[string]money.Money `json:"pledges,omitempty"`
	// EssentialBasisMinor records the essential-month figure (base-currency minor
	// units) an emergency-fund target was last derived from (GL3). The re-suggest
	// flag compares a freshly derived figure against this to notice >10% drift.
	// Zero when the target was never auto-derived. Optional/additive; JSON round-trips.
	EssentialBasisMinor int64 `json:"essentialBasisMinor,omitempty"`
	// Notes is a free-text note attached to the goal (why it exists, the plan, reminders).
	// Plain text; rides the dataset export/sync. Empty = no note. Additive/JSON-persisted;
	// existing goals load with "".
	Notes string `json:"notes,omitempty"`
}

// IsPaused reports whether the goal is paused on the day of now, at the place of
// now. It goes on on the day PausedUntil. A paused goal's pace stops scolding and
// its contributions aren't expected (GL7).
func (g Goal) IsPaused(now time.Time) bool { return before(now, g.PausedUntil) }

// PriorityRank returns the goal's sortable priority: its Priority when set
// (1 = high sorts first), and a sentinel far past any real priority when unset
// — unprioritized goals sort after every prioritized one.
func (g Goal) PriorityRank() int {
	if g.Priority <= 0 {
		return 1 << 30
	}
	return g.Priority
}

// GoalAllocation is one virtual earmark: Amount of AccountID's balance reserved for a
// goal. No transaction is posted — it is a non-destructive reservation the user can add
// or clear freely. Callers guard the reservation so the sum earmarked against a given
// account across all goals never exceeds that account's balance.
type GoalAllocation struct {
	AccountID string      `json:"accountId"`
	Amount    money.Money `json:"amount"`
}

// LinkedAccountIDs returns the goal's linked accounts as one de-duplicated list — the
// multi-select AccountIDs unioned with the legacy single AccountID (when set). Order is
// stable: the legacy AccountID first (if present and not already listed), then AccountIDs.
func (g Goal) LinkedAccountIDs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	add(g.AccountID)
	for _, id := range g.AccountIDs {
		add(id)
	}
	return out
}

// AllocatedMinor sums the goal's virtual earmarks in minor units. All allocations share
// the goal's target currency (the allocate UI stores them in it), so this is a plain sum
// with no FX; a zero-value goal yields 0.
func (g Goal) AllocatedMinor() int64 {
	var sum int64
	for _, a := range g.Allocations {
		sum += a.Amount.Amount
	}
	return sum
}

// GoalContribution is one recorded contribution to a financial goal, retained so
// the contribution can be undone. TxnID links the ledger entry posted for it (when
// the "also move money" path was used), so undo can remove that entry too.
type GoalContribution struct {
	Amount money.Money `json:"amount"`
	// BaseAmount records the household base-currency value when a cross-currency
	// leftover was moved, so later exchange-rate changes do not look like spending.
	BaseAmount money.Money `json:"baseAmount,omitempty"`
	TxnID      string      `json:"txnId,omitempty"`
	At         time.Time   `json:"at"`
	// MemberID attributes this contribution to a household member on a shared goal
	// (GL5), so actual funding can be measured against each member's pledge. Empty
	// on solo goals or legacy contributions recorded before attribution — those
	// fall back to the contributing member's context at read time. Additive.
	MemberID string `json:"memberId,omitempty"`
	// Opening marks initial "Saved so far" money entered at goal creation so it
	// counts toward overall progress without being reported as a new monthly
	// contribution (#192).
	Opening bool `json:"opening,omitempty"`
	// ID names the request this entry was made by, so that sending it twice counts once. It is
	// empty on entries that were only written down.
	ID string `json:"id,omitempty"`
	// AccountID is the account the money was set aside in. It is empty for money that was only
	// written down and is part of CurrentAmount.
	AccountID string `json:"accountId,omitempty"`
	// RoundUp marks what came together by rounding up purchases.
	RoundUp bool `json:"roundUp,omitempty"`
}

// GoalSpending is what one purchase took out of a goal at one place.
type GoalSpending struct {
	TransactionID string `json:"txnId"`
	// AccountID is the account the money was set aside in. It is empty for money that was not tied
	// to an account.
	AccountID string `json:"accountId,omitempty"`
	// Amount is not negative and in the currency it was set aside in. It is zero when the goal had
	// nothing left to give, which is remembered so that correcting the purchase later does not
	// take money that was set aside after it.
	Amount money.Money `json:"amount"`
	// Paid is how much of the purchase Amount paid, in the currency of the purchase. It is zero when that
	// is the currency of Amount: then both are the same.
	Paid money.Money `json:"paid,omitzero"`
	// CategoryID is the category this paid for, when the purchase is split over several.
	CategoryID string `json:"categoryId,omitempty"`
	// Fund counts the goals the purchase took from before this one, so that a refund gives back first what
	// was taken last.
	Fund int `json:"fund,omitempty"`
	// Basis stands for what the purchase was when the goal paid for it. Another one after a sync means that
	// somebody changed the purchase on a device that did not know of this entry (see goals.Funds.Mend).
	// Empty on entries saved before that was kept.
	Basis string `json:"basis,omitempty"`
	// Returned is what refunds linked to the purchase gave back of Amount, oldest first.
	Returned []GoalReturn `json:"returned,omitempty"`
	// Day is the calendar day of the purchase, zero on entries saved before purchases waited for
	// their own day. With Refund it is the day of the refund.
	Day time.Time `json:"day,omitzero"`
	// Pending marks a future-dated purchase whose money has not been taken out of the goal yet;
	// it takes from the goal once Day arrives (see goals.Funds.Settle).
	Pending bool `json:"pending,omitempty"`
	// Refund marks a pending entry that waits for a refund of the purchase, not for the purchase.
	Refund bool `json:"refund,omitempty"`
}

// GoalReturn is what came back to a goal because of a refund, on the day it did.
type GoalReturn struct {
	Day    time.Time   `json:"day"`
	Amount money.Money `json:"amount"`
}

// Kept is what the purchase still has of the goal's money: what it took less what refunds gave back.
func (s GoalSpending) Kept() money.Money {
	kept := s.Amount
	for _, r := range s.Returned {
		kept.Amount -= r.Amount.Amount
	}
	return kept
}

// MaxGoalContributions is from how many entries on a goal adds up those of earlier
// months. Those of the latest month stay, however many round-ups and automations
// make, because figures about this month are counted from them.
const MaxGoalContributions = 50

// GoalMonthTotal is one month of contribution history that has aged out of the
// detailed log, kept as a total so the shape of a long-running goal's funding
// survives the cap (C399).
//
// The detailed log exists to support undo, which only ever needs the most recent
// entry; the history panel needs something else entirely — how much landed each
// month, over years. Discarding the fifty-first contribution served the first
// need and quietly destroyed the second, so a goal funded monthly for five years
// could only ever show its last four.
type GoalMonthTotal struct {
	// Month is the calendar month as "2006-01".
	Month string `json:"month"`
	// Amount is the total contributed that month.
	Amount money.Money `json:"amount"`
	// Count is how many contributions it aggregates, so a rolled-up month can
	// still say "3 contributions" rather than pretending to be one.
	Count int `json:"count"`
}

// ContributionHistoryCap bounds the rolled-up monthly totals. Twenty years of
// monthly funding is far past any horizon a person plans against, and the bound
// is what stops a goal record growing without limit over a lifetime.
const ContributionHistoryCap = 240

// RecordContribution appends c to the goal's contribution log. Entries pushed
// past MaxGoalContributions are ROLLED UP into ContributionHistory rather than
// discarded: the detailed log is for undo, the monthly totals are for history,
// and conflating the two is what made a five-year goal look four months old.
// Pure; the caller persists the result. An unrepresentable history rollup leaves
// the original goal unchanged. Mutation services should use RecordContributionChecked
// to report that failure before changing any related financial state.
func (g Goal) RecordContribution(c GoalContribution) Goal {
	updated, err := g.RecordContributionChecked(c)
	if err != nil {
		return g
	}
	return updated
}

// HasUndoableContribution reports whether the goal has at least one logged
// non-opening contribution that can be undone (#215). Opening balances ("Saved
// so far") are excluded so Undo last contribution never erases starting funds.
func (g Goal) HasUndoableContribution() bool {
	for _, c := range g.Contributions {
		if !c.Opening {
			return true
		}
	}
	return false
}

// PopLastContribution removes and returns the most recent non-opening
// contribution (for undo), yielding the updated goal, the popped entry, and
// ok=false when no undoable contribution exists (#215). Opening balance entries
// ("Saved so far") are left intact. Pure; the caller persists the result.
func (g Goal) PopLastContribution() (Goal, GoalContribution, bool) {
	for i := len(g.Contributions) - 1; i >= 0; i-- {
		if g.Contributions[i].Opening {
			continue
		}
		last := g.Contributions[i]
		cp := make([]GoalContribution, 0, len(g.Contributions)-1)
		cp = append(cp, g.Contributions[:i]...)
		cp = append(cp, g.Contributions[i+1:]...)
		g.Contributions = cp
		return g, last, true
	}
	return g, GoalContribution{}, false
}

// EffectiveKind returns the goal's kind, resolving the empty zero value to
// GoalKindFinancial so callers can switch on a concrete kind without special-
// casing legacy goals stored before the Kind field existed.
func (g Goal) EffectiveKind() GoalKind {
	if g.Kind == "" {
		return GoalKindFinancial
	}
	return g.Kind
}

// IsFinancial reports whether the goal tracks money (its kind is financial or
// the legacy empty default). Non-financial goals ignore TargetAmount/CurrentAmount.
func (g Goal) IsFinancial() bool { return g.EffectiveKind().IsFinancial() }

// IsMilestoneDone reports whether a milestone goal has been marked complete.
func (g Goal) IsMilestoneDone() bool { return !g.DoneAt.IsZero() }

// EarmarkKind identifies what kind of entity an Earmark is targeting.
const (
	EarmarkKindAccount = "account" // an asset account earmark
	EarmarkKindDebt    = "debt"    // a liability paydown earmark
)

// Earmark records that a specific amount has been mentally assigned to an
// account or debt paydown destination without moving any cash. It is created
// by ApplyAllocation and survives reload via the store. Goals do not use
// Earmarks — goal contributions bump Goal.CurrentAmount directly.
type Earmark struct {
	ID              string      `json:"id"`
	DestinationID   string      `json:"destinationId"`
	DestinationKind string      `json:"destinationKind"` // EarmarkKindAccount or EarmarkKindDebt
	Amount          money.Money `json:"amount"`
	Currency        string      `json:"currency"`
	CreatedAt       time.Time   `json:"createdAt"`
	Note            string      `json:"note,omitempty"`

	// FromID is the account that holds the money until somebody transfers it. Amount is in its
	// currency then. It is empty for entries of older versions, which did not know where the money
	// is; their Amount is in the household's currency.
	FromID string `json:"fromId,omitempty"`
	// Arrives is Amount in the currency of the destination, at the rate of the day it was shared
	// out. Nil for entries of older versions.
	Arrives *money.Money `json:"arrives,omitempty"`
	// Assumed is the amount as it was when an older record without a currency was given one, and nothing said that
	// it is the right one. While it still is the amount, the household is asked.
	Assumed *money.Money `json:"assumed,omitempty"`
	// KnownTxnIDs are the transactions that had brought money to the destination by the time of the decision.
	// It was made with them in mind, so none of them makes it (waiting.Known).
	KnownTxnIDs []string `json:"knownTxnIds,omitempty"`
}

// WidgetBinding declares where a custom widget gets its data, kept as plain,
// declarative fields so the binding is config — not code — and stays inspectable
// and JSON-serializable. The pure evaluator (internal/widgetspec) interprets it
// against the live engine context; an empty binding renders an empty widget.
//
//   - Source    names the data the widget reads (e.g. "transactions", "accounts",
//     "budgets", "goals", "tasks", "" for a pure-formula KPI, or "artifact").
//   - Filter    is an optional txnfilter-style criterion string for list/table widgets.
//   - Expr      is an optional sandboxed formula (internal/formula) — the value for a
//     KPI widget, or a derived column/condition for others.
//   - ArtifactID references a stored Artifact (image or dataset) for Image/Table widgets.
//   - Columns   names the fields/columns a list or table widget displays, in order.
type WidgetBinding struct {
	Source     string   `json:"source,omitempty"`
	Filter     string   `json:"filter,omitempty"`
	Expr       string   `json:"expr,omitempty"`
	ArtifactID string   `json:"artifactId,omitempty"`
	Columns    []string `json:"columns,omitempty"`
}

// PageWidget is one widget instance placed on a custom page. Type selects a
// registered widget template (KPI/list/chart/text/table/image); Config holds the
// template's settings (the same widgetcfg.Config shape the dashboard widgets use);
// Binding declares the widget's data source. The instance is identified by ID,
// which is also the id dashlayout.Pack uses to place it on the page's grid.
type PageWidget struct {
	ID      string           `json:"id"`
	Type    string           `json:"type"`
	Title   string           `json:"title,omitempty"`
	Config  widgetcfg.Config `json:"config,omitempty"`
	Binding WidgetBinding    `json:"binding,omitempty"`
	// Spec, when set, binds this page widget to the unified widget engine (the
	// same WidgetSpec the widget designer publishes): the tile's body hydrates
	// through widgetengine (scalar KPIs, collection/series pipelines) instead of
	// the legacy Binding. The page keeps its own tile chrome and layout; only
	// the body rendering is delegated. Legacy fields are ignored when Spec is set.
	Spec *WidgetSpec `json:"spec,omitempty"`
}

// CustomPage is a user-authored page: its own left-rail entry (Name + Icon),
// user-controlled position (Order) and visibility (Hidden), and a bento grid of
// custom widgets. Unlike the built-in dashboard — whose layout lives in
// localStorage — a custom page is user content, so its Layout and Widgets live in
// the dataset and travel with export/import. Slug is the stable URL segment
// (the page is reached at /p/<slug>); ID is the stable storage key.
type CustomPage struct {
	ID        string            `json:"id"`
	Slug      string            `json:"slug"`
	Name      string            `json:"name"`
	Icon      string            `json:"icon,omitempty"`
	Order     int               `json:"order,omitempty"`
	Hidden    bool              `json:"hidden,omitempty"`
	Layout    []dashlayout.Item `json:"layout,omitempty"`
	Widgets   []PageWidget      `json:"widgets,omitempty"`
	CreatedAt time.Time         `json:"createdAt,omitempty"`

	// Opening is the sentence at the top, with formulas in double braces.
	Opening string `json:"opening,omitempty"`
	// Former are the addresses it had before, the newest last. They still lead to it.
	Former []string `json:"former,omitempty"`
}

// Artifact is a user-stored binary or tabular asset — an uploaded image or an
// imported dataset (CSV/JSON) — kept in the dataset so custom widgets (Image,
// Table) can reference it by ID and so it travels with export/import. Images keep
// their raw Bytes + MIME (base64-encoded in JSON); datasets keep parsed Columns +
// Rows (and may keep Bytes for re-parsing). Size is the byte length, cached so the
// UI can show a storage meter without re-measuring.
type Artifact struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Kind      string     `json:"kind"` // see internal/artifacts: image | csv | json
	MIME      string     `json:"mime,omitempty"`
	Bytes     []byte     `json:"bytes,omitempty"`
	BlobRef   *BlobRef   `json:"blobRef,omitempty"`
	Columns   []string   `json:"columns,omitempty"`
	Rows      [][]string `json:"rows,omitempty"`
	Size      int        `json:"size,omitempty"`
	CreatedAt time.Time  `json:"createdAt,omitempty"`
	// File is the name the file had when it was added, for downloading it, and Digest the SHA-256 of its
	// contents. Files of older versions have neither.
	File   string `json:"file,omitempty"`
	Digest string `json:"digest,omitempty"`
}

// BlobRef points to a backend content-addressed blob that carries artifact bytes
// outside the synced JSON snapshot.
type BlobRef struct {
	Hash string `json:"hash"`
	MIME string `json:"mime,omitempty"`
	Size int    `json:"size,omitempty"`
}

// Task is a budgeting-related to-do item.
type Task struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Notes       string         `json:"notes,omitempty"`
	Due         time.Time      `json:"due,omitempty"`
	Status      TaskStatus     `json:"status"`
	Priority    TaskPriority   `json:"priority"`
	ParentID    string         `json:"parentId,omitempty"` // parent task for nested sub-tasks (C72)
	RelatedType RelatedType    `json:"relatedType,omitempty"`
	RelatedID   string         `json:"relatedId,omitempty"`
	MemberID    string         `json:"memberId,omitempty"`
	Source      TaskSource     `json:"source,omitempty"`
	Custom      map[string]any `json:"custom,omitempty"`
	// Recurrence controls auto-spawning: when a recurring task is completed,
	// a fresh open occurrence is created with Due advanced one cadence step.
	// Empty (zero value) means the task is a one-shot and no successor is spawned.
	Recurrence RecurringCadence `json:"recurrence,omitempty"`
	// AnchorDay is the day of the month a repeating task belongs on when a shorter month
	// made this occurrence earlier: 31 on the 28 February occurrence of a task due on the
	// last day of each month. 0 means Due itself is the anchor. Additive.
	AnchorDay int `json:"anchorDay,omitempty"`
	// DoneAt is when the task was finished, in the household's time zone. It is zero for an
	// open task and for one finished before this was recorded. Additive.
	DoneAt time.Time `json:"doneAt,omitzero"`
	// ReminderLeadDays is how many days before Due the task should start surfacing
	// in the in-app needs-attention digest. 0 (the zero value) means remind on the
	// due date itself; a positive value opens the reminder window that many days
	// early (e.g. 3 = "remind me 3 days before"). Ignored when Due is zero.
	// Additive — existing tasks load with 0 (remind on the due date). JSON
	// round-trips; no store migration. See taskrecur.ReminderDue.
	ReminderLeadDays int `json:"reminderLeadDays,omitempty"`
	// Order is the manual position of this task among its siblings (same ParentID), used by
	// the "Custom order" sort mode and set by drag-and-drop reordering. Lower sorts first;
	// ties fall back to the smart order. Additive — existing tasks load with 0. JSON
	// round-trips; no store migration.
	Order int `json:"order,omitempty"`
	// Resolve is an optional data-condition that auto-completes the task when the
	// underlying money situation resolves (a refund posts, an account is
	// reconciled, a recurring is cancelled). Set by whatever creates the task
	// (a smart flag, the assistant, or the workflow engine); nil = manual task,
	// closed only by hand. Additive — existing tasks load with nil. See XC8.
	Resolve *TaskResolve `json:"resolve,omitempty"`
}

// SubscriptionIgnore records that the user has marked a detected subscription as
// "not a subscription" — it is suppressed from the detected list indefinitely.
// SubName is the transaction Desc / display name that identifies the charge, and
// is the join key against Subscription.Name (case-insensitive). Only one ignore
// record per SubName is kept; IgnoreSubscription deduplicates on save.
type SubscriptionIgnore struct {
	ID        string    `json:"id"`
	SubName   string    `json:"subName"`
	IgnoredOn time.Time `json:"ignoredOn"`
}

// SubscriptionCancellation records that the user has explicitly cancelled a
// subscription. ItemID scopes the cancellation to one recurring schedule when
// known; legacy cancellations leave ItemID empty and match by SubName.
type SubscriptionCancellation struct {
	ID          string    `json:"id"`
	ItemID      string    `json:"itemId,omitempty"`
	SubName     string    `json:"subName"`
	CancelledOn time.Time `json:"cancelledOn"`
}

// BalanceSnapshot records a point-in-time value for an account. It is appended
// automatically by appstate.PutAccount whenever the account's balance changes, so
// the user can see how an illiquid asset (property, vehicle, investment, other)
// appreciated or depreciated over time. No schema migration is needed — the
// "balance_snapshots" table is created on first write alongside all other entity
// tables, and JSON round-trips automatically.
type BalanceSnapshot struct {
	ID           string    `json:"id"`
	AccountID    string    `json:"accountId"`
	BalanceMinor int64     `json:"balanceMinor"`
	Currency     string    `json:"currency,omitempty"`
	AsOf         time.Time `json:"asOf"`
	// DebtMark says how the balance got the sign it has, on a debt that was converted (#530).
	DebtMark *DebtMark `json:"debtMark,omitempty"`
}

// Holding is a single investment position within an investment account. All
// money values are integer minor units (e.g. cents for USD). Shares is
// fractional because partial shares are common. No schema migration is needed
// — the "holdings" table is created on first write alongside all other entity
// tables, and JSON round-trips automatically.
// Lot is one dated acquisition of shares at a known cost (FP-T1d).
type Lot struct {
	ID string `json:"id"`
	// Date is when the shares were acquired; it sets the holding period.
	Date time.Time `json:"date"`
	// Shares is how many were bought (fractional allowed — dividend reinvestment
	// produces fractional lots constantly).
	Shares float64 `json:"shares"`
	// CostBasisMinor is what those shares cost, in minor units, including any
	// commission the household chose to capitalize.
	CostBasisMinor int64 `json:"costBasisMinor"`
	// Note is free text — "employer match", "DRIP", a broker confirmation number.
	Note string `json:"note,omitempty"`

	LotDetails
}

// RealizedSale records a disposal and what it realized (FP-T1d).
//
// Kept as its own entity rather than as an event on the holding, because the
// holding is routinely GONE afterwards — selling everything used to delete the
// position and take the only record of the sale with it. A realized gain is
// needed in April, months after the position stopped existing.
type RealizedSale struct {
	ID        string `json:"id"`
	AccountID string `json:"accountId"`
	// HoldingID is the position sold from. It may point at a holding that no
	// longer exists, which is why Name and Ticker are copied in rather than
	// looked up: a sale that cannot say what was sold is not a record.
	HoldingID string    `json:"holdingId,omitempty"`
	Ticker    string    `json:"ticker,omitempty"`
	Name      string    `json:"name"`
	Date      time.Time `json:"date"`
	Shares    float64   `json:"shares"`

	ProceedsMinor int64 `json:"proceedsMinor"`
	BasisMinor    int64 `json:"basisMinor"`
	GainMinor     int64 `json:"gainMinor"`
	// ShortTermGainMinor and LongTermGainMinor split the gain by holding period.
	// One disposal routinely spans both.
	ShortTermGainMinor int64 `json:"shortTermGainMinor,omitempty"`
	LongTermGainMinor  int64 `json:"longTermGainMinor,omitempty"`
	// Method records HOW basis was chosen (fifo / lifo / hifo). Stored because
	// the choice changes the number, and a gain figure whose method is unknown
	// cannot be reproduced or defended.
	Method string `json:"method,omitempty"`

	SaleDetails
}

type Holding struct {
	ID        string `json:"id"`
	AccountID string `json:"accountId"` // investment account this holding belongs to

	// Ticker is the exchange symbol (e.g. "AAPL"). Empty for funds or other
	// positions that have no ticker.
	Ticker string `json:"ticker,omitempty"`

	// Name is the human-readable name of the security or fund.
	Name string `json:"name"`

	// Shares is the number of units held (fractional shares allowed).
	Shares float64 `json:"shares"`

	// CostBasisMinor is the total acquisition cost in minor currency units
	// (e.g. cents). Used to compute unrealized gain/loss.
	CostBasisMinor int64 `json:"costBasisMinor"`

	// CurrentPriceMinorPerShare is the latest known price per share in minor
	// currency units. Multiply by Shares to get current market value.
	CurrentPriceMinorPerShare int64 `json:"currentPriceMinorPerShare"`

	// AssetClass is a broad category label, e.g. "Stocks", "Bonds", "Cash",
	// "Crypto", "Real Estate". Empty means unclassified.
	AssetClass string `json:"assetClass,omitempty"`

	// SecurityType categorizes the position (stock / ETF / mutual fund / bond /
	// crypto / cash / other), so securities investments read and allocate distinctly.
	// Empty normalizes to "other"; JSON round-trips with no store migration.
	SecurityType SecurityType `json:"securityType,omitempty"`

	// Sector and Region are two further allocation dimensions (C377). Both are
	// free text rather than a controlled vocabulary: the app has no market-data
	// feed to classify a position from, and pretending to a taxonomy it cannot
	// verify would be worse than letting the household name its own buckets.
	// Empty means UNCLASSIFIED — a state the allocation views show rather than
	// hide, so a portfolio with two labelled holdings does not read as fully
	// classified. Additive; existing holdings load with both empty.
	Sector string `json:"sector,omitempty"`
	Region string `json:"region,omitempty"`

	// Lots are the dated acquisitions that make up this position (FP-T1d).
	//
	// Empty means the household has not recorded a purchase history, which is a
	// real and common state — not an error, and not a claim that the shares cost
	// nothing. A sale can only relieve basis from lots that exist, so a position
	// with no lots reports that it cannot compute a realized gain rather than
	// inventing one.
	//
	// Shares bought on different days at different prices are not
	// interchangeable: which ones were sold changes both the tax owed and whether
	// it is taxed at the long-term rate.
	Lots []Lot `json:"lots,omitempty"`

	// PriceAsOf is when CurrentPriceMinorPerShare was last known to be right
	// (FP-T2c). The zero time means NO DATE RECORDED, which surfaces as exactly
	// that rather than as a date — a price with an unknown age and a price from
	// this morning are different claims, and a portfolio valued on a two-year-old
	// price is wrong in a way no amount of arithmetic downstream can detect.
	//
	// Note: `omitempty` does not omit a zero time.Time — it marshals as
	// "0001-01-01T00:00:00Z". Left as-is deliberately, matching the four sibling
	// time fields on other entities; the readers here test IsZero, not presence.
	PriceAsOf time.Time `json:"priceAsOf,omitempty"`

	// ExpenseRatioBps is the fund's annual expense ratio in basis points
	// (100 bps = 1.00%), zero when unknown or not applicable (C378).
	//
	// It is the one portfolio cost that never appears as a transaction — the fund
	// deducts it internally, so no amount of categorising will ever surface it,
	// and a household can hold an expensive fund for a decade with nothing in the
	// ledger saying so. Zero means UNKNOWN, never free.
	ExpenseRatioBps int `json:"expenseRatioBps,omitempty"`

	HoldingDetails
}

// MaskDigits returns the account's mask reduced to the last four digits, with
// any punctuation or masking characters the user typed removed — so "*6500",
// "xxxx-6500" and "6500" are one value. Empty when the account carries no mask.
func (a Account) MaskDigits() string {
	var digits []rune
	for _, r := range a.Mask {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
		}
	}
	if len(digits) > 4 {
		digits = digits[len(digits)-4:]
	}
	return string(digits)
}

// AccountByMask finds the single account whose mask matches these trailing
// digits.
//
// It reports ok=false when two accounts share a mask, rather than returning the
// first. Two accounts ending in the same four digits is uncommon but entirely
// possible, and picking one of them would silently move money between the wrong
// pair — the exact failure the mask was added to prevent.
func AccountByMask(accounts []Account, digits string) (Account, bool) {
	var found Account
	n := 0
	for _, a := range accounts {
		if m := a.MaskDigits(); m != "" && m == digits {
			found, n = a, n+1
		}
	}
	return found, n == 1
}

// IsBalanceCheckpoint reports whether this row is a provisional balance
// checkpoint rather than a movement of money (C684).
func (t Transaction) IsBalanceCheckpoint() bool { return !t.BalanceCheckpointAt.IsZero() }
