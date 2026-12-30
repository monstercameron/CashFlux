// SPDX-License-Identifier: MIT

package accounts_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var modelCurrencies = []string{"USD", "JPY", "KWD"}

// modelToday is the fifteenth of June 2026 in the household, late enough to be the next day in UTC.
var modelToday = time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)

// cells reads the columns of a line one after the other.
type cells struct {
	t    *testing.T
	line int
	rest []string
}

func (c *cells) text() string {
	c.t.Helper()
	if len(c.rest) == 0 {
		c.t.Fatalf("line %d: a column is missing", c.line)
	}
	out := c.rest[0]
	c.rest = c.rest[1:]
	return out
}

func (c *cells) number() int64 {
	c.t.Helper()
	n, err := strconv.ParseInt(c.text(), 10, 64)
	if err != nil {
		c.t.Fatalf("line %d: %v", c.line, err)
	}
	return n
}

func (c *cells) day() time.Time { return modelToday.AddDate(0, 0, int(c.number())) }

// rows reads the transactions of an account, and gives every transfer its other side in spare.
func (c *cells) rows(account domain.Account, spare string) []domain.Transaction {
	c.t.Helper()
	var out []domain.Transaction
	cell := c.text()
	if cell == "-" {
		return nil
	}
	for i, spec := range strings.Split(cell, ",") {
		at := cells{t: c.t, line: c.line, rest: strings.Split(spec, ":")}
		row := domain.Transaction{ID: fmt.Sprintf("%s-%d", account.ID, i), AccountID: account.ID, Desc: "Row"}
		row.Date, row.Amount = at.day(), money.New(at.number(), account.Currency)
		row.Cleared = at.number() == 1
		if at.number() == 1 {
			row.BalanceCheckpointAt = row.Date
		}
		if at.number() == 1 {
			other := row
			row.TransferAccountID, row.TransferGroupID = spare, row.ID
			other.ID, other.AccountID, other.TransferAccountID, other.TransferGroupID = row.ID+"-other", spare, account.ID, row.ID
			other.Amount = money.New(-row.Amount.Amount*account.InflowSign(), account.Currency)
			out = append(out, other)
		}
		out = append(out, row)
	}
	return out
}

// modelAccount is money (0), or a card that stores what is owed above (1) or below zero (2).
func modelAccount(id string, currency, kind, opening int64) domain.Account {
	a := asset(id, id, domain.TypeChecking)
	switch kind {
	case 1:
		a = debt(id, id, domain.TypeCreditCard, domain.LiabilityPositiveOwed)
	case 2:
		a = debt(id, id, domain.TypeCreditCard, domain.LiabilityNegativeOwed)
	}
	a.Currency = modelCurrencies[currency]
	a.OpeningBalance = money.New(opening, a.Currency)
	return a
}

func modelHousehold(t *testing.T) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f := kerneltest.New(t, func(config *kernel.Config) { config.Reactions = accounts.LateReactions() })
	f.Clock.Set(time.Date(2026, time.June, 15, 22, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60)))
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	return f, accounts.New(f.Kernel)
}

// TestAccountPagesMatchTheProvedModel runs the statement, the balance and the transfer of the area
// against formal/lean/CashFlux/AccountPages.lean, before the change and after it.
func TestAccountPagesMatchTheProvedModel(t *testing.T) {
	kinds := map[string]func(*testing.T, *cells){"0": checkStatementLine, "1": checkBalanceLine, "2": checkTransferLine}
	seen := map[string]int{}
	for i, line := range leanvectors.Lines(t, "account-pages.tsv") {
		c := &cells{line: i + 1, rest: strings.Split(line, "\t")}
		kind := c.rest[0]
		c.rest = c.rest[1:]
		seen[kind]++
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) {
			c.t = t
			kinds[kind](t, c)
			if len(c.rest) != 0 {
				t.Errorf("%d columns were not looked at", len(c.rest))
			}
		})
	}
	if seen["0"] < 60 || seen["1"] < 50 || seen["2"] < 50 {
		t.Errorf("too few lines: %v", seen)
	}
}

func (c *cells) same(what string, got int64) {
	c.t.Helper()
	if want := c.number(); got != want {
		c.t.Errorf("%s = %d, want %d", what, got, want)
	}
}

func checkStatementLine(t *testing.T, c *cells) {
	f, api := modelHousehold(t)
	account := modelAccount("main", c.number(), c.number(), c.number())
	day, first := c.day(), c.day()
	stated := money.New(c.number(), account.Currency)
	rows := c.rows(account, "spare")
	if through := first.AddDate(0, 0, -1); through.After(modelToday.AddDate(0, 0, -900)) {
		cleared := account.OpeningBalance.Amount
		for _, r := range rows {
			if r.AccountID == account.ID && r.Cleared && !r.Date.After(through) {
				cleared += r.Amount.Amount
			}
		}
		account.Reconciliations = []domain.Reconciliation{{At: through, StatementDate: through,
			StatementBalance: money.New(cleared*account.InflowSign(), account.Currency)}}
	}
	spare := modelAccount("spare", 0, 0, 0)
	spare.Currency, spare.OpeningBalance.Currency = account.Currency, account.Currency
	kerneltest.Seed(t, f, kernel.Accounts, account, spare)
	kerneltest.Seed(t, f, kernel.Transactions, rows...)

	ctx, sheet := t.Context(), accounts.Statement{Balance: &stated, Day: day}
	got := against(t, api, "main", sheet)
	c.same("Cleared", got.Cleared.Amount)
	c.same("Difference", got.Difference.Amount)
	c.same("Open", int64(len(got.Open)))
	c.same("Outstanding", got.Outstanding.Amount)
	c.same("Later", int64(got.Later))
	c.same("DifferenceIfAll", got.DifferenceIfAll.Amount)
	c.same("Period.Opening", got.Period.Opening.Amount)
	c.same("Period.In", got.Period.In.Amount)
	c.same("Period.Out", got.Period.Out.Amount)
	c.same("Period.Transfers", got.Period.Transfers.Amount)
	c.same("Period.Corrections", got.Period.Corrections.Amount)
	c.same("Period.Closing", got.Period.Closing.Amount)
	if got.Matches != got.Difference.IsZero() || !got.Compared {
		t.Errorf("Matches = %v and Compared = %v with a difference of %v", got.Matches, got.Compared, got.Difference)
	}

	var open []string
	for _, row := range got.Open {
		open = append(open, row.ID)
	}
	if _, err := api.SetCleared(ctx, "main", true, open...); err != nil {
		t.Fatalf("tick everything: %v", err)
	}
	ticked := against(t, api, "main", sheet)
	if ticked.Difference != got.DifferenceIfAll || !ticked.Outstanding.IsZero() || ticked.DifferenceIfAll != got.DifferenceIfAll {
		t.Errorf("with everything ticked %v remains and %v is open, want %v and nothing", ticked.Difference, ticked.Outstanding, got.DifferenceIfAll)
	}
	if _, err := api.AdjustToStatement(ctx, "main", accounts.Adjustment{EntryID: "adjust", Statement: sheet, Difference: ticked.Difference}); err != nil {
		t.Fatalf("book the difference: %v", err)
	}
	if after := against(t, api, "main", sheet); !after.Matches {
		t.Errorf("after booking the difference %v remains", after.Difference)
	}
	finished, err := api.FinishReconciliation(ctx, "main", accounts.Finish{Statement: sheet})
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	c.same("Replaced", int64(finished.Replaced))
	now, err := api.Balance(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	c.same("the balance today", now.Now.Amount)
	if closing := against(t, api, "main", sheet).Period; closing.Closing != stated {
		t.Errorf("finished, and the books close at %v on that day instead of %v", closing.Closing, stated)
	}
}

func checkBalanceLine(t *testing.T, c *cells) {
	f, api := modelHousehold(t)
	account := modelAccount("main", c.number(), c.number(), c.number())
	spare := modelAccount("spare", 0, 0, 0)
	spare.Currency, spare.OpeningBalance.Currency = account.Currency, account.Currency
	kerneltest.Seed(t, f, kernel.Accounts, account, spare)
	update := accounts.BalanceUpdate{EntryID: "entry", Day: c.day(), Target: money.New(c.number(), account.Currency)}
	kerneltest.Seed(t, f, kernel.Transactions, c.rows(account, "spare")...)

	ctx := t.Context()
	got, err := api.PreviewBalance(ctx, "main", update)
	if err != nil {
		t.Fatal(err)
	}
	c.same("Now", got.Now.Amount)
	c.same("Difference", got.Difference.Amount)
	entry := got.Entry
	c.same("Entry", entry.Amount)
	c.same("Corrections", int64(got.Corrections))
	if update.Target.Amount < 0 { // the same, typed as what is owed
		typed := update
		typed.Target, typed.Owed = money.New(-update.Target.Amount, account.Currency), true
		if owed, err := api.PreviewBalance(ctx, "main", typed); err != nil || owed != got {
			t.Errorf("typed as owed: %+v, %v, want %+v", owed, err, got)
		}
	}
	if _, err := api.SetBalance(ctx, "main", update); err != nil {
		t.Fatal(err)
	}
	now, err := api.Balance(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	c.same("the balance today", now.Now.Amount)
	left := 1
	if entry.IsZero() {
		left = 0
	}
	again := update
	again.EntryID = "again"
	if repeat, err := api.PreviewBalance(ctx, "main", again); err != nil || !repeat.Difference.IsZero() || repeat.Entry != entry || repeat.Now != update.Target || repeat.Corrections != left {
		t.Errorf("setting it again would do %+v, %v", repeat, err)
	}
}

func checkTransferLine(t *testing.T, c *cells) {
	f, api := modelHousehold(t)
	curFrom, curTo, kindFrom, kindTo := c.number(), c.number(), c.number(), c.number()
	from, to := modelAccount("from", curFrom, kindFrom, c.number()), modelAccount("to", curTo, kindTo, c.number())
	all := []domain.Account{from, to}
	for _, side := range all {
		spare := modelAccount("spare-"+side.ID, 0, 0, 0)
		spare.Currency, spare.OpeningBalance.Currency = side.Currency, side.Currency
		all = append(all, spare)
	}
	kerneltest.Seed(t, f, kernel.Accounts, all...)
	move := accounts.Transfer{ID: "move", FromAccountID: "from", ToAccountID: "to", Day: c.day(), Amount: money.New(c.number(), from.Currency)}
	if fee := c.number(); fee != 0 {
		charged := money.New(fee, from.Currency)
		move.Fee = &charged
	}
	if received := c.number(); received != 0 {
		arrives := money.New(received, to.Currency)
		move.Received = &arrives
	}
	kerneltest.Seed(t, f, kernel.Transactions, c.rows(from, "spare-from")...)
	kerneltest.Seed(t, f, kernel.Transactions, c.rows(to, "spare-to")...)

	ctx := t.Context()
	got, err := api.PreviewTransfer(ctx, move)
	if c.number() == 0 {
		c.rest = nil
		if err == nil {
			t.Errorf("a transfer without a rate shows %+v", got)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	c.same("From.Before", got.From.Before.Amount)
	c.same("From.Change", got.From.Change.Amount)
	c.same("From.After", got.From.After.Amount)
	c.same("To.Before", got.To.Before.Amount)
	c.same("To.Change", got.To.Change.Amount)
	c.same("To.After", got.To.After.Amount)
	move.Shown = &got
	if _, err := api.Transfer(ctx, move); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"from", "to"} {
		now, err := api.Balance(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		c.same("the balance today of "+id, now.Now.Amount)
	}
}
