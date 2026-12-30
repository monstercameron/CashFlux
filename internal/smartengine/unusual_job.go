// SPDX-License-Identifier: MIT

package smartengine

import (
	"math"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/debtpay"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/unusual"
)

// UnusualJob cooperatively performs the complete Smart Unusual adapter,
// including debt-payment exclusion and evidence formatting. It consumes an
// immutable Input and returns the same raw insights as the registered engine.
type UnusualJob struct {
	in              Input
	phase, position int
	debt            debtpay.Dataset
	liabilityIDs    map[string]bool
	counterparts    map[debtCounterpartKey]map[int64][]int
	transactions    []domain.Transaction
	byID            map[string]*domain.Transaction
	detector        *unusual.Job
	findings        []unusual.Finding
	insights        []smart.Insight
	expectedTxnIDs  map[string][]string
	recentSince     time.Time
	rawOnly         bool
}

type debtCounterpartKey struct {
	currency string
	amount   int64
}

// NewUnusualJob prepares a job without scanning the ledger.
func NewUnusualJob(in Input) *UnusualJob {
	return &UnusualJob{in: in, byID: make(map[string]*domain.Transaction, len(in.Transactions))}
}

// newRawUnusualJob prepares a job that returns only raw unusual findings without allocating byID
// or formatting Smart insights.
func newRawUnusualJob(in Input, since time.Time) *UnusualJob {
	return &UnusualJob{in: in, recentSince: since, rawOnly: true}
}

// Step performs at most work preparation/adapter operations or detector steps.
// Callers should yield to the browser between calls and cancel stale revisions.
func (j *UnusualJob) Step(work int) bool {
	for ; work > 0 && j.phase < 5; work-- {
		switch j.phase {
		case 0:
			j.stepAccount()
		case 1:
			j.stepIndex()
		case 2:
			j.stepFilterDebt()
		case 3:
			if j.detector.Step(work + 1) {
				j.findings = j.detector.Findings()
				if j.rawOnly {
					j.phase = 5
				} else {
					j.phase = 4
				}
			}
			return false
		case 4:
			if j.position == len(j.findings) {
				j.phase = 5
				continue
			}
			f := j.findings[j.position]
			j.position++
			if insight, ok := adaptUnusualFinding(f, j.byID, j.in); ok {
				j.insights = append(j.insights, insight)
			}
		}
	}
	return j.phase == 5
}

func (j *UnusualJob) stepAccount() {
	if j.position == len(j.in.Accounts) {
		if len(j.liabilityIDs) == 0 && j.rawOnly {
			j.phase, j.position = 2, len(j.in.Transactions)
			return
		}
		j.phase, j.position = 1, 0
		return
	}
	a := j.in.Accounts[j.position]
	j.position++
	isLiability := a.Class == domain.ClassLiability
	if isLiability {
		if j.liabilityIDs == nil {
			j.liabilityIDs = make(map[string]bool)
		}
		j.liabilityIDs[a.ID] = true
	}
	j.debt.Accounts = append(j.debt.Accounts, debtpay.Account{ID: a.ID, Name: a.Name, Lender: a.Institution, Currency: a.Currency, Liability: isLiability})
}

func (j *UnusualJob) stepIndex() {
	if j.position == len(j.in.Transactions) {
		if len(j.liabilityIDs) == 0 {
			j.phase, j.position = 2, len(j.in.Transactions)
			return
		}
		j.phase, j.position = 2, 0
		return
	}
	idx := j.position
	t := &j.in.Transactions[idx]
	j.position++
	if t.Amount.IsPositive() && !t.Date.IsZero() && j.liabilityIDs[t.AccountID] &&
		t.TransferGroupID == "" && t.TransferAccountID == "" && t.BillAccountID == "" {
		j.indexDebtCounterpart(idx, t)
	}
	if !j.rawOnly {
		j.byID[t.ID] = t
	}
}

func (j *UnusualJob) stepFilterDebt() {
	if j.position == len(j.in.Transactions) {
		txns := j.transactions
		if txns == nil {
			txns = j.in.Transactions
		}
		uIn := unusual.Input{Transactions: txns, Categories: j.in.Categories, Accounts: j.in.Accounts, Recurring: j.in.Recurring, Goals: j.in.Goals, Budgets: j.in.Budgets, Now: j.in.Now, Rates: j.in.Rates, ExpectedTxnIDs: j.expectedTxnIDs}
		if !j.recentSince.IsZero() {
			j.detector = unusual.NewRecentJob(uIn, j.recentSince)
		} else {
			j.detector = unusual.NewJob(uIn)
		}
		j.phase, j.position = 3, 0
		return
	}
	idx := j.position
	t := j.in.Transactions[idx]
	j.position++
	excluded := false
	if t.Amount.IsNegative() && t.Amount.Amount != math.MinInt64 &&
		t.TransferGroupID == "" && t.TransferAccountID == "" && !j.liabilityIDs[t.AccountID] &&
		(j.liabilityIDs[t.BillAccountID] || len(j.counterparts[debtCounterpartKey{currency: t.Amount.Currency, amount: -t.Amount.Amount}]) > 0) {
		candidate := debtTransaction(t)
		candidateData := debtpay.Dataset{Accounts: j.debt.Accounts, Transactions: j.counterpartCandidates(candidate)}
		excluded = debtpay.Classify(candidate, candidateData).Confidence != debtpay.ConfidenceNone
	}
	if excluded {
		if j.transactions == nil {
			j.transactions = make([]domain.Transaction, idx, len(j.in.Transactions)-1)
			copy(j.transactions, j.in.Transactions[:idx])
		}
	} else if j.transactions != nil {
		j.transactions = append(j.transactions, t)
	}
}

func (j *UnusualJob) indexDebtCounterpart(idx int, txn *domain.Transaction) {
	if txn.Amount.Amount <= 0 || txn.Date.IsZero() {
		return
	}
	if j.counterparts == nil {
		j.counterparts = make(map[debtCounterpartKey]map[int64][]int)
	}
	key := debtCounterpartKey{currency: txn.Amount.Currency, amount: txn.Amount.Amount}
	if j.counterparts[key] == nil {
		j.counterparts[key] = make(map[int64][]int)
	}
	day := dateutil.WallClockUTC(txn.Date).Unix() / int64((24 * time.Hour).Seconds())
	j.counterparts[key][day] = append(j.counterparts[key][day], idx)
}

func (j *UnusualJob) counterpartCandidates(txn debtpay.Transaction) []debtpay.Transaction {
	if txn.AmountMinor >= 0 || txn.AmountMinor == math.MinInt64 || txn.Date.IsZero() {
		return nil
	}
	rows := j.counterparts[debtCounterpartKey{currency: txn.Currency, amount: -txn.AmountMinor}]
	if len(rows) == 0 {
		return nil
	}
	day := dateutil.WallClockUTC(txn.Date).Unix() / int64((24 * time.Hour).Seconds())
	var out []debtpay.Transaction
	for offset := int64(-7); offset <= 7; offset++ {
		for _, idx := range rows[day+offset] {
			out = append(out, debtTransaction(j.in.Transactions[idx]))
		}
	}
	return out
}

// Insights returns completed raw insights; nil while work remains. Callers still
// apply the household's normal mute, dismissal and page filters before display.
func (j *UnusualJob) Insights() []smart.Insight {
	if j.phase != 5 {
		return nil
	}
	return j.insights
}

// ActiveInsights applies the same dismissal, mute, ordering and translation
// policy as RunPage. It lets cooperative UI callers preserve the engine's exact
// publication contract without duplicating presentation or evidence logic.
func (j *UnusualJob) ActiveInsights(settings smart.Settings) []smart.Insight {
	if j.phase != 5 {
		return nil
	}
	out := settings.Active(j.insights)
	smart.SortInsights(out)
	return localize(out)
}
