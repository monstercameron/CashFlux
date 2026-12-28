// SPDX-License-Identifier: MIT

package kernel_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// clash says that two links cannot stand together, by the rules of Bills and of Transactions.
func clash(a, b domain.TxnLink) bool {
	return a.Rivals(b) || a.Kind == domain.TxnLinkOrderGroup && slices.ContainsFunc(a.TxnIDs, func(id string) bool {
		_, both := txnlinks.GroupOf(id, []domain.TxnLink{b})
		return both
	})
}

func linkProblem(a, b domain.TxnLink) kernel.Problem {
	return kernel.Problem{Code: "test.rivals", Args: []any{a.ID, b.ID}}
}

// breaches runs a rule while put changes links, and returns what it found and how often it compared two.
func breaches(t *testing.T, stored, put []domain.TxnLink, claims func(domain.TxnLink) []string) (found []kernel.Breach, compared int) {
	t.Helper()
	rule := kernel.Rivals(kernel.TxnLinks, claims, func(a, b domain.TxnLink) bool {
		compared++
		return clash(a, b)
	}, linkProblem)
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Invariants = []kernel.Hook{kernel.Keep("test.rivals", []string{kernel.TxnLinks.Table()}, func(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
			var err error
			compared = 0
			found, err = rule(r, touched)
			return nil, err // only what it finds matters here
		})}
	})
	for _, links := range [][]domain.TxnLink{stored, put} {
		if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.link", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for _, link := range links {
				if err := kernel.Put(tx, kernel.TxnLinks, link); err != nil {
					return err
				}
			}
			return nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return found, compared
}

// Comparing only links that claim the same must find what comparing all of them finds.
func TestClaimsMissNoRivals(t *testing.T) {
	day := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	clashes := 0
	for seed := range uint64(60) {
		rnd := rand.New(rand.NewPCG(seed, 28))
		payment := func() string { return fmt.Sprintf("t%d", rnd.IntN(12)) }
		link := func(id int) domain.TxnLink {
			out := domain.TxnLink{ID: fmt.Sprintf("l%02d", id), Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{payment(), payment()}, CreatedAt: day}
			switch rnd.IntN(4) {
			case 0:
				out = domain.TxnLink{ID: out.ID, Kind: domain.TxnLinkBillMatch, TxnIDs: []string{payment()}, RecurringID: fmt.Sprintf("r%d", rnd.IntN(3)),
					OccurrenceDate: day.AddDate(0, rnd.IntN(4), 0).Add(time.Duration(rnd.IntN(20)) * time.Hour), CreatedAt: day}
			case 1:
				out.Kind = domain.TxnLinkRefundPair
			case 2:
				out.Kind, out.EventID = domain.TxnLinkEventTxn, "e"
			}
			return out
		}
		var stored, put []domain.TxnLink
		for i := range 25 {
			stored = append(stored, link(i))
		}
		for range 8 {
			put = append(put, link(rnd.IntN(32)))
		}
		got, _ := breaches(t, stored, put, domain.TxnLink.Claims)
		want, _ := breaches(t, stored, put, func(domain.TxnLink) []string { return []string{"all"} })
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: found %+v, and comparing all of them %+v", seed, got, want)
		}
		clashes += len(want)
	}
	if clashes < 100 {
		t.Errorf("only %d clashes in all, that proves little", clashes)
	}
}

// Every payment of the last years can go into one event at once. Their links claim nothing, so none is compared.
func TestThousandsOfLinksAreNotComparedWithEachOther(t *testing.T) {
	day := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	var put []domain.TxnLink
	for i := range 3000 {
		put = append(put, domain.EventLink("e", fmt.Sprintf("t%d", i), day), domain.BillLink("r", day.AddDate(0, 0, i), fmt.Sprintf("t%d", i), day))
	}
	if found, compared := breaches(t, nil, put, domain.TxnLink.Claims); len(found) > 0 || compared > 0 {
		t.Errorf("%d breaches, and %d pairs were compared", len(found), compared)
	}
}
