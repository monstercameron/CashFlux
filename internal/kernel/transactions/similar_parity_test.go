// SPDX-License-Identifier: MIT

package transactions

import (
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// copied is how similar found its payments before it only noted their places.
func (b *books) copied(t domain.Transaction) (*Similar, error) {
	flow := flowOf(t)
	if t.IsTransfer() || t.IsBalanceCheckpoint() || flow != In && flow != Out {
		return nil, nil
	}
	size, err := t.Amount.AbsChecked()
	if err != nil {
		return nil, err
	}
	var here, alike []domain.Transaction
	for _, other := range b.all {
		if other.ID == t.ID || flowOf(other) != flow || other.Date.After(t.Date) || other.IsBalanceCheckpoint() {
			continue
		}
		if shop := b.shop(t); shop != "" && b.shop(other) == shop {
			here = append(here, other)
			continue
		}
		if t.CategoryID == "" || other.CategoryID != t.CategoryID || other.Amount.Currency != t.Amount.Currency || other.HasSplits() {
			continue
		}
		amount, err := other.Amount.AbsChecked()
		if err != nil {
			return nil, err
		}
		if apart := amount.Amount - size.Amount; max(apart, -apart) <= size.Amount/4 {
			alike = append(alike, other)
		}
	}
	out, found := Similar{ByShop: len(here) > 0}, here
	if !out.ByShop {
		found = alike
	}
	slices.SortStableFunc(found, func(x, y domain.Transaction) int { return y.Date.Compare(x.Date) })
	for _, other := range found[:min(len(found), mostSimilar)] {
		row, err := b.rowOf(other)
		if err != nil {
			return nil, err
		}
		out.Rows = append(out.Rows, row)
	}
	if len(out.Rows) == 0 {
		return nil, nil
	}
	return &out, nil
}

// The payments to compare one with are those of before, in the same order and with the same stamps.
func TestSimilarAsWhenTheyWereCopied(t *testing.T) {
	f := decade(t, 900)
	byShop, byAmount, none := 0, 0, 0
	reading(t, f, func(b *books) {
		for i := range b.all {
			want, err := b.copied(b.all[i])
			if err != nil {
				t.Fatal(err)
			}
			b.stamps = nil // so that they are read again
			got, err := b.similar(b.all[i])
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: %+v, want %+v", b.all[i].ID, got, want)
			}
			switch {
			case got == nil:
				none++
			case got.ByShop:
				byShop++
			default:
				byAmount++
			}
		}
	})
	if byShop == 0 || byAmount == 0 || none == 0 {
		t.Errorf("%d by shop, %d by amount, %d without: one of them was not tried", byShop, byAmount, none)
	}
}

func BenchmarkSimilar(b *testing.B) {
	f := decade(b, 3000)
	for name, find := range map[string]func(*books, domain.Transaction) (*Similar, error){"copied": (*books).copied, "as it is": (*books).similar} {
		b.Run(name, func(b *testing.B) {
			_, err := kernel.Query(b.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
				books, err := readBooks(r, f.Kernel.Now())
				if err != nil {
					return struct{}{}, err
				}
				all, err := books.txns()
				if err != nil {
					return struct{}{}, err
				}
				last := len(all) - 1
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					books.stamps = nil
					if _, err := find(books, all[last-i%200]); err != nil {
						return struct{}{}, err
					}
				}
				return struct{}{}, nil
			})
			if err != nil {
				b.Fatal(err)
			}
		})
	}
}
