// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/debt"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// books answers with the examples, and keeps what the commands change in a kernel, so that Undo and
// the rights of a member are the real ones.
type books struct {
	debt.API
	app    *webuitest.App
	frame  func(*debt.Frame)
	change func(*debt.Page)
	refuse atomic.Bool
	// combined and estimated are the answers to a sheet, once it is filled in.
	combined  debt.Combined
	estimated debt.Estimate
	queries   atomic.Int32
}

func household(t *testing.T) *books {
	t.Helper()
	return &books{API: page.Example(), app: webuitest.New(t)}
}

func (b *books) canEdit() bool { return b.app.Kernel.Allows(kernel.EditRecords) }

func (b *books) Frame(ctx context.Context) (debt.Frame, error) {
	f, err := b.API.Frame(ctx)
	f.CanEdit = b.canEdit()
	if b.frame != nil {
		b.frame(&f)
	}
	return f, err
}

func (b *books) Page(ctx context.Context, view debt.View) (debt.Page, error) {
	b.queries.Add(1)
	saved, err := kernel.Query(ctx, b.app.Kernel, func(r kernel.Reader) (map[string]string, error) {
		out := map[string]string{}
		for _, name := range []string{"extra", "by", "in"} {
			value, _, err := kernel.Value(r, kernel.Values, name)
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
		return out, nil
	})
	if err != nil {
		return debt.Page{}, err
	}
	now := page.Example()
	if saved["extra"] != "" {
		extra, err := money.ParseMinor(saved["extra"], 2)
		if err != nil {
			return debt.Page{}, err
		}
		if _, err := now.SetPlan(ctx, debt.PlanEdit{Extra: money.New(extra, "USD"), By: debt.Order(saved["by"]), Stamp: "0"}); err != nil {
			return debt.Page{}, err
		}
	}
	if saved["in"] != "" {
		if _, err := now.SetInPlan(ctx, saved["in"], true); err != nil {
			return debt.Page{}, err
		}
	}
	p, err := now.Page(ctx, view)
	p.CanEdit = b.canEdit()
	if b.change != nil {
		b.change(&p)
	}
	return p, err
}

func (b *books) set(ctx context.Context, values map[string]string) (kernel.Receipt, error) {
	if b.refuse.Load() {
		return kernel.Receipt{}, kernel.ErrConflict
	}
	return b.app.Kernel.Do(ctx, kernel.Command{Name: "debt.set", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for name, value := range values {
			if err := kernel.SetValue(tx, kernel.Values, name, value); err != nil {
				return err
			}
		}
		return nil
	}})
}

func (b *books) SetPlan(ctx context.Context, edit debt.PlanEdit) (kernel.Receipt, error) {
	return b.set(ctx, map[string]string{"extra": edit.Extra.Format(2), "by": string(edit.By)})
}

func (b *books) SetInPlan(ctx context.Context, accountID string, _ bool) (kernel.Receipt, error) {
	return b.set(ctx, map[string]string{"in": accountID})
}

func (b *books) open(t *testing.T, address string) *webuitest.Screen {
	t.Helper()
	return b.app.Open(t, "/debt", address, page.Page(b), page.Copy)
}

func (b *books) Combine(_ context.Context, offer debt.Offer) (debt.Combined, error) {
	if len(offer.AccountIDs) < 2 || offer.Rate == nil || offer.Count == nil {
		return debt.Combined{}, nil
	}
	return b.combined, nil
}

func (b *books) Estimate(_ context.Context, single debt.Single) (debt.Estimate, error) {
	if single.Owed == nil || single.Rate == nil || single.Payment == nil {
		return debt.Estimate{}, nil
	}
	return b.estimated, nil
}
