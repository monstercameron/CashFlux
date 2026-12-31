// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// BillCadence is how often a moved recurring bill repeats.
type BillCadence = domain.RecurringCadence

// BillCadences returns the recurring cadences offered when moving a legacy bill account, in form order.
func BillCadences() []BillCadence {
	return []BillCadence{
		domain.CadenceMonthly,
		domain.CadenceWeekly,
		domain.CadenceBiweekly,
		domain.CadenceSemimonthly,
		domain.CadenceFourWeeks,
		domain.CadenceQuarterly,
		domain.CadenceTwiceAYear,
		domain.CadenceYearly,
		domain.CadenceDaily,
	}
}

// BillMove holds the details for moving a legacy utilities account to Bills & recurring.
type BillMove struct {
	AccountID   string
	RecurringID string
	Stamp       kernel.Stamp
	Label       string
	Provider    string
	Amount      money.Money
	Cadence     BillCadence
	NextDue     time.Time
	DueDay      int
	PaidFromID  string
	CategoryID  string
}

// BillAccountChoice is an active funding account that can pay a recurring bill.
type BillAccountChoice struct {
	ID       string
	Name     string
	Currency string
}

// BillCategoryChoice is an expense category that can classify a recurring bill.
type BillCategoryChoice struct {
	ID   string
	Name string
}

// BillMoveForm holds pre-filled defaults and choices for moving a legacy utilities account to Bills & recurring.
type BillMoveForm struct {
	CanMove      bool
	AccountName  string
	Currency     string
	HistoryCount int
	Draft        BillMove
	Accounts     []BillAccountChoice
	Categories   []BillCategoryChoice
}

// MovedToBill is returned by MoveToBills with the undoable receipt and created recurring bill id.
type MovedToBill struct {
	Receipt     kernel.Receipt
	RecurringID string
}

func (s service) BillMoveForm(ctx context.Context, accountID string) (BillMoveForm, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (BillMoveForm, error) {
		account, err := kernel.Require(r, kernel.Accounts, accountID)
		if err != nil {
			return BillMoveForm{}, err
		}
		if err := requireLegacyBill(account); err != nil {
			return BillMoveForm{}, err
		}
		stamp, err := kernel.StampOf(r, kernel.Accounts, account.ID)
		if err != nil {
			return BillMoveForm{}, err
		}
		return buildBillMoveForm(r, account, stamp, s.k.Today(), s.k.Allows(kernel.EditRecords))
	})
}

func (s service) MoveToBills(ctx context.Context, move BillMove) (MovedToBill, error) {
	var recurringID string
	rec, err := s.do(ctx, "accounts.move-to-bills", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, move.AccountID)
		if err != nil {
			return err
		}
		if err := requireLegacyBill(account); err != nil {
			return err
		}
		if _, err := kernel.RequireStamp(tx, kernel.Accounts, move.AccountID, move.Stamp); err != nil {
			return err
		}
		item, err := buildMovedBill(tx, account, move)
		if err != nil {
			return err
		}
		if err := createMovedBill(tx, item); err != nil {
			return err
		}
		account.Archived = true
		if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
			return err
		}
		recurringID = item.ID
		return nil
	})
	if err != nil {
		return MovedToBill{}, err
	}
	return MovedToBill{Receipt: rec, RecurringID: recurringID}, nil
}

// createMovedBill adds an item. Only legacy name-based cancellations are cleared; item-scoped
// cancellations stay attached to their older schedule. Clearing a legacy cancellation pauses any
// other live schedule with the same name so adding a replacement never resurrects it silently.
func createMovedBill(tx *kernel.Tx, item domain.Recurring) error {
	records, err := kernel.List(tx, kernel.Cancellations)
	if err != nil {
		return err
	}
	clearedLegacy := false
	for _, c := range records {
		if c.ItemID != "" || !cancelwatch.SameName(c.SubName, item.Label) {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.Cancellations, c.ID); err != nil {
			return err
		}
		clearedLegacy = true
	}
	if clearedLegacy {
		items, err := kernelread.Recurring(tx)
		if err != nil {
			return err
		}
		for _, other := range items {
			if other.ID == item.ID || !other.Active() || !cancelwatch.SameName(other.Label, item.Label) {
				continue
			}
			other.Paused = true
			if err := kernel.Put(tx, kernel.Recurring, other); err != nil {
				return err
			}
		}
	}
	return kernel.Create(tx, kernel.Recurring, item)
}

func requireLegacyBill(account domain.Account) error {
	if account.Type != domain.TypeUtilities {
		return refuse("account", ProblemNotBill)
	}
	if account.Archived {
		return refuse("account", ProblemArchived, account.Name)
	}
	return nil
}

func isBillFundingAccount(a domain.Account, cur string) bool {
	return !a.Archived && a.Type != domain.TypeUtilities && strings.EqualFold(a.Currency, cur) &&
		(transfer.CanSend(a) || accountkind.OfType(a.Type) == accountkind.Cards)
}

func buildMovedBill(tx *kernel.Tx, account domain.Account, move BillMove) (domain.Recurring, error) {
	var problems kernel.Problems
	recurringID := strings.TrimSpace(move.RecurringID)
	if recurringID == "" {
		problems.Add("recurringId", ProblemMissing)
	}
	label := plainname.Clean(strings.TrimSpace(move.Label))
	if label == "" {
		problems.Add("label", ProblemBillName)
	}
	provider := plainname.Clean(strings.TrimSpace(move.Provider))
	moveAmount := move.Amount
	moveAmount.Currency = strings.ToUpper(strings.TrimSpace(moveAmount.Currency))
	negAmount, negErr := moveAmount.NegChecked()
	if negErr != nil || !moveAmount.IsPositive() || !currency.Valid(moveAmount.Currency) ||
		!strings.EqualFold(moveAmount.Currency, account.Currency) || moveAmount.ExceedsMax() {
		problems.Add("amount", ProblemBillAmount)
	}
	if !move.Cadence.Known() {
		problems.Add("cadence", ProblemBillCadence)
	}
	var nextDue time.Time
	if move.NextDue.IsZero() {
		problems.Add("nextDue", ProblemBillDue)
	} else {
		nextDue = dateutil.CalendarDayUTC(move.NextDue)
		problems.CheckDay("nextDue", nextDue)
	}
	if err := checkMovedBillRefs(tx, &problems, account.Currency, move); err != nil {
		return domain.Recurring{}, err
	}
	if err := problems.Err(); err != nil {
		return domain.Recurring{}, err
	}
	item := domain.Recurring{
		ID:         recurringID,
		Label:      label,
		Provider:   provider,
		Service:    true,
		PaysNoDebt: true,
		Amount:     negAmount,
		Cadence:    move.Cadence,
		NextDue:    nextDue,
		DueDay:     clampedDueDay(move.Cadence, nextDue, move.DueDay),
		AccountID:  move.PaidFromID,
		CategoryID: move.CategoryID,
		CreatedAt:  tx.Today(),
	}
	if item.Cadence == domain.CadenceSemimonthly {
		item.MonthDays = domain.MonthDaysAround(nextDue.Day())
	}
	return item, nil
}

func checkMovedBillRefs(tx *kernel.Tx, problems *kernel.Problems, cur string, move BillMove) error {
	if move.PaidFromID != "" {
		funding, ok, err := kernel.Get(tx, kernel.Accounts, move.PaidFromID)
		if err != nil {
			return err
		}
		if !ok || !isBillFundingAccount(funding, cur) {
			problems.Add("paidFromId", ProblemBillAccount)
		}
	}
	if move.CategoryID != "" {
		cat, ok, err := kernel.Get(tx, kernel.Categories, move.CategoryID)
		if err != nil {
			return err
		}
		if !ok || cat.Kind != domain.KindExpense {
			problems.Add("categoryId", ProblemBillCategory)
		}
	}
	return nil
}
