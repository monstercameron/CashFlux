// SPDX-License-Identifier: MIT

package studio

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
)

// Deeds is what buttons in tiles do in other areas. Each checks who may do it.
type Deeds struct {
	// ApplyRules files the transactions that have no category yet.
	ApplyRules func(context.Context) (kernel.Receipt, error)
	// BookDue books the repeating payments that are due and book themselves.
	BookDue func(context.Context) (kernel.Receipt, error)
	// AddTask adds a to-do. The same id again adds nothing.
	AddTask func(ctx context.Context, id, title string) (kernel.Receipt, error)
}

type service struct {
	k     *kernel.Kernel
	deeds Deeds
}

var _ API = service{}

// New returns the studio area on k.
func New(k *kernel.Kernel, deeds Deeds) API { return service{k, deeds} }

// do runs a command on the household at one moment.
func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx, *moment) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		m, err := read(tx, tx.Now(), "")
		if err != nil {
			return err
		}
		return plan(tx, m)
	}})
}

// ask answers a question about the household at one moment. memberID is the member somebody is looking
// at, empty for the whole household.
func ask[T any](ctx context.Context, s service, memberID string, answer func(*moment) (T, error)) (T, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		m, err := read(r, now, memberID)
		if err != nil {
			var none T
			return none, err
		}
		return answer(m)
	})
}

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{{Name: "studio.keepTaken", Tables: []string{kernel.Placements.Table()}, Run: made.KeepTaken}, made.KeepNames()}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{kernel.KeepOnUndo("studio.keepFigures", []string{kernel.Molecules.Table()}, keepFigures)}
}
