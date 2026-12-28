// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

// assistantOutside is what the assistant asks of the areas that own the figures and the records.
func assistantOutside(k *kernel.Kernel, talker aidesk.Talker) assistant.Outside {
	feed := notifications.New(k)
	out := assistant.Outside{
		Talker: talker,
		Make:   change(k),
		Tell: func(ctx context.Context, id string, count int, _ assistant.Fact) error {
			title := copytext.Of("notifications.findings", "%d new things look unusual", count)
			if count == 1 {
				title = copytext.Of("notifications.finding", "Something new looks unusual")
			}
			_, err := feed.Post(ctx, notifications.Note{ID: id, Severity: notifications.Info, Title: title})
			return err
		},
	}
	// Until the kernel has Planning, the assistant says that it cannot tell whether a price can be paid.
	if plans := planning.New(k); plans != nil {
		out.Afford = afford(k, plans)
	}
	out.Health = healthy(health.New(k))
	return out
}

// healthy asks Health for the score.
func healthy(judge health.API) func(context.Context) (assistant.Health, error) {
	return func(ctx context.Context) (assistant.Health, error) {
		page, err := judge.Page(ctx)
		if err != nil {
			return assistant.Health{}, err
		}
		out := assistant.Health{Ready: page.Ready}
		if page.Score != nil {
			out.Points, out.Band = page.Score.Points, string(page.Score.Band)
		}
		for _, factor := range page.Factors {
			out.Missing = append(out.Missing, factor.Missing...)
		}
		for _, factor := range page.NotCounted {
			out.Missing = append(out.Missing, factor.Missing...)
		}
		slices.Sort(out.Missing)
		out.Missing = slices.Compact(out.Missing)
		return out, nil
	}
}

// afford asks Planning whether a price can be paid.
func afford(k *kernel.Kernel, plans planning.API) func(context.Context, money.Money, time.Time) (assistant.Afforded, error) {
	return func(ctx context.Context, price money.Money, month time.Time) (assistant.Afforded, error) {
		units, err := kernel.Query(ctx, k, kernelread.Units)
		if err != nil {
			return assistant.Afforded{}, err
		}
		says, err := plans.Purchase(ctx, planning.PurchaseTry{Price: units.Plain(price), Month: month})
		if err != nil {
			return assistant.Afforded{}, err
		}
		out := assistant.Afforded{Left: says.Left, Short: says.Short, Until: says.Until, By: says.By, Ready: says.Ready, Missing: says.Missing}
		if says.Sooner != nil {
			out.Sooner = &assistant.Sooner{Month: says.Sooner.Month, Left: says.Sooner.Left}
		}
		switch {
		case says.State == planning.PurchaseNoAccount:
			out.State = assistant.AffordNoCash
		case !month.IsZero() && says.Month.IsZero():
			// Planning looks two years ahead, and answers for now instead.
			out.State = assistant.AffordTooFar
		case says.State == planning.PurchaseFits:
			out.State = assistant.AffordFits
		case says.State == planning.PurchaseLater:
			out.State = assistant.AffordLater
		case says.State == planning.PurchaseNever || says.State == planning.PurchaseNotNow:
			out.State = assistant.AffordNot
		case says.State == planning.PurchaseNoPace:
			out.State = assistant.AffordUnclear
		default:
			return out, fmt.Errorf("%w: planning says %q about a price", kernel.ErrInternal, says.State)
		}
		return out, nil
	}
}

// change makes a change of the assistant that a person approved, with the command of the area that owns
// the record.
func change(k *kernel.Kernel) func(context.Context, assistant.Planned) error {
	todo, ledger, filing, banks, saving := tasks.New(k), transactions.New(k), rules.New(k), accounts.New(k), goals.New(k)
	copies := duplicates.New(k)
	return func(ctx context.Context, c assistant.Planned) (err error) {
		switch c.Kind {
		case assistant.ChangeTask:
			_, err = todo.Add(ctx, tasks.Draft{ID: c.ID, Fields: tasks.Fields{Title: c.Name, Due: c.Day}})
		case assistant.ChangePayment, assistant.ChangeIncome:
			_, err = ledger.Add(ctx, transactions.Draft{ID: c.ID, Amount: &c.Amount, ComesIn: c.Kind == assistant.ChangeIncome, Payee: c.Name, AccountID: c.AccountID, Day: c.Day})
		case assistant.ChangeCategory:
			err = categorize(ctx, k, ledger, c)
		case assistant.ChangeMerge:
			err = merge(ctx, copies, c.TransactionIDs)
		case assistant.ChangeRule:
			_, err = filing.Add(ctx, rules.Draft{ID: c.ID, Text: c.Name, Category: c.CategoryID})
		case assistant.ChangeTransfer:
			_, err = banks.Transfer(ctx, accounts.Transfer{ID: c.ID, FromAccountID: c.AccountID, ToAccountID: c.ToAccountID, Amount: c.Amount, Day: c.Day, Source: domain.TxnSourceAssistant})
		case assistant.ChangeBalance:
			err = balance(ctx, k, banks, c)
		case assistant.ChangeGoal:
			_, err = saving.SetAside(ctx, goals.SetAside{ID: c.ID, GoalID: c.GoalID, AccountID: c.AccountID, Amount: &c.Amount, Day: k.Today()})
		default:
			err = fmt.Errorf("%w: the assistant has no change %q", kernel.ErrInternal, c.Kind)
		}
		return err
	}
}

func categorize(ctx context.Context, k *kernel.Kernel, ledger transactions.API, c assistant.Planned) error {
	refs, err := kernel.Query(ctx, k, func(r kernel.Reader) ([]transactions.Ref, error) {
		var out []transactions.Ref
		for _, id := range c.TransactionIDs {
			stamp, err := kernel.StampOf(r, kernel.Transactions, id)
			if err != nil {
				return nil, err
			}
			out = append(out, transactions.Ref{ID: id, Stamp: stamp})
		}
		return out, nil
	})
	if err == nil {
		_, err = ledger.Categorize(ctx, transactions.Categorized{Transactions: refs, CategoryID: c.CategoryID})
	}
	return err
}

// merge merges a whole group, with the answers Duplicates suggests.
func merge(ctx context.Context, copies duplicates.API, ids []string) error {
	group, err := copies.Compare(ctx, ids[0], ids)
	if err != nil {
		return err
	}
	if len(group.Ticked) != len(ids) || slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(group.Ticked, id) }) {
		return kernel.ErrConflict
	}
	_, err = copies.Merge(ctx, duplicates.Merge{Group: group.Entries, TickedIDs: ids})
	return err
}

func balance(ctx context.Context, k *kernel.Kernel, all accounts.API, c assistant.Planned) error {
	account, err := kernel.Query(ctx, k, func(r kernel.Reader) (domain.Account, error) {
		return kernel.Require(r, kernel.Accounts, c.AccountID)
	})
	if err == nil {
		_, err = all.SetBalance(ctx, c.AccountID, accounts.BalanceUpdate{EntryID: c.ID, Target: c.Amount, Owed: account.IsLiability()})
	}
	return err
}
