// SPDX-License-Identifier: MIT

package transferpair

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func refNewSides(all []domain.Transaction, rates currency.Rates, accounts ...domain.Account) Sides {
	s := Sides{rates: rates, accounts: accounts, byID: make(map[string]domain.Transaction, len(all)),
		grouped: map[groupedSide]string{}, alike: map[alikeSide][]string{}}
	for _, t := range all {
		s.byID[t.ID] = t
		if !t.IsTransfer() {
			continue
		}
		if t.TransferGroupID != "" {
			s.grouped[groupedSide{t.TransferGroupID, t.AccountID, t.TransferAccountID}] = t.ID
		} else if side, ok := s.side(t); ok {
			s.alike[side] = append(s.alike[side], t.ID)
		}
	}
	return s
}

func refFindUnlinked(all []domain.Transaction, sides Sides, accounts []domain.Account) Unlinked {
	out := Unlinked{Orphans: map[string]bool{}, Maybe: map[string]domain.Transaction{}}
	same := map[money.Money][]domain.Transaction{}
	for _, t := range all {
		if t.IsBalanceCheckpoint() || t.Amount.IsZero() {
			continue
		}
		if _, linked := sides.Of(t.ID); !linked {
			size := t.Amount.Abs()
			same[size] = append(same[size], t)
		}
	}
	for _, rows := range same {
		if len(rows) == 1 {
			if rows[0].IsTransfer() {
				out.Orphans[rows[0].ID] = true
			}
			continue
		}
		report := Build(rows, accounts)
		for _, item := range report.Items {
			switch {
			case item.Kind == KindOrphan:
				out.Orphans[item.Leg.ID] = true
			case item.Kind == KindUnflagged && !item.Partner.IsTransfer():
				out.Maybe[item.Leg.ID] = item.Partner
			}
		}
		for _, match := range report.VerifiedUnflagged {
			if !match.Partner.IsTransfer() {
				out.Maybe[match.Leg.ID] = match.Partner
			}
		}
	}
	return out
}

func TestSpeed2TransferPairParity(t *testing.T) {
	day := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	accounts := []domain.Account{
		{ID: "chk", Class: domain.ClassAsset, Currency: "USD"},
		{ID: "sav", Class: domain.ClassAsset, Currency: "USD"},
		{ID: "arch", Class: domain.ClassAsset, Currency: "USD", Archived: true},
		{ID: "card", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD"},
		{ID: "eur", Class: domain.ClassAsset, Currency: "EUR"},
	}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	all := []domain.Transaction{
		{ID: "xfer-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Date: day, Amount: money.New(-50000, "USD")},
		{ID: "xfer-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Date: day, Amount: money.New(50000, "USD")},
		{ID: "unlinked-out", AccountID: "chk", TransferAccountID: "arch", Date: day, Amount: money.New(-20000, "USD")},
		{ID: "unlinked-in", AccountID: "arch", TransferAccountID: "chk", Date: day, Amount: money.New(20000, "USD")},
		{ID: "orphan", AccountID: "chk", TransferAccountID: "sav", Date: day, Amount: money.New(-12345, "USD")},
		{ID: "same-acc-1", AccountID: "chk", Date: day, Amount: money.New(-3000, "USD")},
		{ID: "same-acc-2", AccountID: "chk", Date: day, Amount: money.New(3000, "USD")},
		{ID: "same-dir-1", AccountID: "chk", Date: day, Amount: money.New(-4000, "USD")},
		{ID: "same-dir-2", AccountID: "sav", Date: day, Amount: money.New(-4000, "USD")},
		{ID: "unflagged-out", AccountID: "chk", Date: day, Amount: money.New(-7500, "USD")},
		{ID: "unflagged-in", AccountID: "sav", Date: day, Amount: money.New(7500, "USD")},
		{ID: "card-pay", AccountID: "card", Date: day, Amount: money.New(-7500, "USD")},
		{ID: "norate", AccountID: "eur", TransferAccountID: "chk", Date: day, Amount: money.New(-1000, "JPY")},
		{ID: "future", AccountID: "chk", TransferAccountID: "sav", Date: day.AddDate(0, 0, 30), Amount: money.New(-9999, "USD")},
		{ID: "cp", AccountID: "chk", BalanceCheckpointAt: day, Date: day, Amount: money.New(-50000, "USD")},
		{ID: "zero", AccountID: "chk", Date: day, Amount: money.New(0, "USD")},
	}
	gotSides := NewSides(all, rates, accounts...)
	wantSides := refNewSides(all, rates, accounts...)
	if !reflect.DeepEqual(gotSides.Pairs(), wantSides.Pairs()) {
		t.Fatalf("Pairs mismatch:\ngot:  %+v\nwant: %+v", gotSides.Pairs(), wantSides.Pairs())
	}
	for _, tx := range all {
		g, gok := gotSides.Of(tx.ID)
		w, wok := wantSides.Of(tx.ID)
		if gok != wok || g.ID != w.ID {
			t.Fatalf("Of(%q) = (%q,%v), want (%q,%v)", tx.ID, g.ID, gok, w.ID, wok)
		}
	}
	gotUnlinked := FindUnlinked(all, gotSides, accounts)
	wantUnlinked := refFindUnlinked(all, wantSides, accounts)
	if !reflect.DeepEqual(gotUnlinked, wantUnlinked) {
		t.Fatalf("FindUnlinked mismatch:\ngot:  %+v\nwant: %+v", gotUnlinked, wantUnlinked)
	}
}
