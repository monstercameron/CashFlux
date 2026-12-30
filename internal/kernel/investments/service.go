// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the investments area on k.
func New(k *kernel.Kernel) API { return service{k} }

// ask answers a question from the books.
func ask[T any](ctx context.Context, s service, answer func(*books) (T, error)) (T, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		b, err := readBooks(r, now)
		if err != nil {
			var none T
			return none, err
		}
		return answer(b)
	})
}

// do runs a command that is planned from the books.
func (s service) do(ctx context.Context, name string, run func(plan) error) (kernel.Receipt, error) {
	return s.run(ctx, name, func(tx *kernel.Tx) error {
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		return run(plan{b, tx})
	})
}

func (s service) run(ctx context.Context, name string, run func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "investments." + name, Needs: kernel.EditRecords, Plan: run})
}

func (s service) canEdit() bool { return s.k.Allows(kernel.EditRecords) }

func (s service) Page(ctx context.Context, view View) (Page, error) {
	if err := view.check(); err != nil {
		return Page{}, err
	}
	out, err := ask(ctx, s, func(b *books) (Page, error) { return b.page(view) })
	out.CanEdit = err == nil && s.canEdit()
	return out, err
}

func (s service) Holding(ctx context.Context, holdingID string) (Holding, error) {
	out, err := ask(ctx, s, func(b *books) (Holding, error) { return b.describe(holdingID) })
	out.CanEdit = err == nil && s.canEdit()
	return out, err
}

func (s service) Sale(ctx context.Context, saleID string) (Sale, error) {
	out, err := ask(ctx, s, func(b *books) (Sale, error) { return b.describeSale(saleID) })
	out.CanEdit = err == nil && s.canEdit()
	return out, err
}

func (s service) Prices(ctx context.Context) (Prices, error) {
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Prices, error) {
		b, err := readBooksForPrices(r, s.k.Now())
		if err != nil {
			return Prices{}, err
		}
		return b.prices()
	})
	out.CanEdit = err == nil && s.canEdit()
	return out, err
}

func (s service) Form(ctx context.Context, holdingID string) (Form, error) {
	return ask(ctx, s, func(b *books) (Form, error) { return b.form(holdingID) })
}

func (s service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "add", func(p plan) error { return p.add(draft) })
}

func (s service) Edit(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return s.do(ctx, "edit", func(p plan) error { return p.edit(edit) })
}

func (s service) PreviewMove(ctx context.Context, holdingID, accountID string) (Move, error) {
	return ask(ctx, s, func(b *books) (Move, error) { return b.previewMove(holdingID, accountID) })
}

func (s service) Remove(ctx context.Context, holdingID string) (kernel.Receipt, error) {
	return s.do(ctx, "remove", func(p plan) error { return p.remove(holdingID) })
}

func (s service) SetPrices(ctx context.Context, day time.Time, prices ...NewPrice) (kernel.Receipt, error) {
	return s.do(ctx, "set-prices", func(p plan) error { return p.setPrices(day, prices) })
}

func (s service) ConfirmPrices(ctx context.Context, day time.Time, securityIDs ...string) (kernel.Receipt, error) {
	return s.do(ctx, "confirm-prices", func(p plan) error { return p.confirmPrices(day, securityIDs) })
}

func (s service) PreviewBuy(ctx context.Context, purchase Purchase) (Outcome, error) {
	return ask(ctx, s, func(b *books) (Outcome, error) { return b.previewBuy(purchase) })
}

func (s service) Buy(ctx context.Context, purchase Purchase) (kernel.Receipt, error) {
	return s.do(ctx, "buy", func(p plan) error { return p.buy(purchase) })
}

func (s service) EditPurchase(ctx context.Context, edit PurchaseEdit) (kernel.Receipt, error) {
	return s.do(ctx, "edit-purchase", func(p plan) error { return p.editPurchase(edit) })
}

func (s service) RemovePurchase(ctx context.Context, holdingID, purchaseID string) (kernel.Receipt, error) {
	return s.do(ctx, "remove-purchase", func(p plan) error { return p.removePurchase(holdingID, purchaseID) })
}

func (s service) PreviewSell(ctx context.Context, order Order) (Outcome, error) {
	return ask(ctx, s, func(b *books) (Outcome, error) { return b.previewSell(order) })
}

func (s service) Sell(ctx context.Context, order Order) (kernel.Receipt, error) {
	return s.do(ctx, "sell", func(p plan) error { return p.record(order) })
}

func (s service) TakeBack(ctx context.Context, saleID string) (kernel.Receipt, error) {
	return s.do(ctx, "take-back", func(p plan) error { return p.takeBack(saleID) })
}

func (s service) RecordIncome(ctx context.Context, income Income) (kernel.Receipt, error) {
	return s.do(ctx, "record-income", func(p plan) error { return p.recordIncome(income) })
}

func (s service) PreviewImport(ctx context.Context, file Import) (ImportPreview, error) {
	return ask(ctx, s, func(b *books) (ImportPreview, error) {
		out, err := b.readImport(file)
		return out.ImportPreview, err
	})
}

func (s service) Import(ctx context.Context, file Import) (kernel.Receipt, error) {
	return s.do(ctx, "import", func(p plan) error { return p.importFile(file) })
}

func (s service) SetCurrency(ctx context.Context, accountID string, answer Answer) (kernel.Receipt, error) {
	return s.do(ctx, "set-currency", func(p plan) error { return p.setCurrency(accountID, answer) })
}

func (s service) SetTargets(ctx context.Context, targets []Target) (kernel.Receipt, error) {
	return s.run(ctx, "set-targets", func(tx *kernel.Tx) error { return setTargets(tx, targets) })
}

func (s service) ReadIndex(_ context.Context, index Index) (IndexPreview, error) {
	return index.preview()
}

func (s service) SetIndex(ctx context.Context, index Index) (kernel.Receipt, error) {
	return s.run(ctx, "set-index", func(tx *kernel.Tx) error { return setIndex(tx, index) })
}

func (s service) RemoveIndex(ctx context.Context) (kernel.Receipt, error) {
	return s.run(ctx, "remove-index", func(tx *kernel.Tx) error {
		return kernel.ClearValue(tx, kernel.SettingValues, keyIndex)
	})
}
