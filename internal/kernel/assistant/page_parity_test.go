// SPDX-License-Identifier: MIT

package assistant

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/smartengine"
)

// TestReadPageBooksMatchesFullReadBooks checks that the lightweight assistant.Page path
// (dues.Read without saving.Read math, bounded lookback, CopiesFrom, DetectRecentUnusualFindings)
// returns the exact same findings, unchecked currencies, and starters as the full readBooks path.
func TestReadPageBooksMatchesFullReadBooks(t *testing.T) {
	f := household(t)
	now := f.Kernel.Now()
	err := func() error {
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
			full, err := readBooks(r, now)
			if err != nil {
				return struct{}{}, err
			}
			light, err := readPageBooks(r, now)
			if err != nil {
				return struct{}{}, err
			}
			wantFound, err := full.computeFindings()
			if err != nil {
				return struct{}{}, err
			}
			gotFound, err := light.computeFindings()
			if err != nil {
				return struct{}{}, err
			}
			if !reflect.DeepEqual(gotFound, wantFound) {
				t.Fatalf("findings mismatch:\n got=%+v\nwant=%+v", gotFound, wantFound)
			}
			wantStarters, err := full.starters()
			if err != nil {
				return struct{}{}, err
			}
			gotStarters, err := light.starters()
			if err != nil {
				return struct{}{}, err
			}
			if !reflect.DeepEqual(gotStarters, wantStarters) {
				t.Fatalf("starters mismatch:\n got=%+v\nwant=%+v", gotStarters, wantStarters)
			}
			// Also confirm CopiesFrom matches Copies.
			wantCopies, err := kernelread.Copies(r)
			if err != nil {
				return struct{}{}, err
			}
			gotCopies, err := kernelread.CopiesFrom(r, light.Transactions, light.Accounts, light.links, light.Items, light.Rates)
			if err != nil {
				return struct{}{}, err
			}
			if !reflect.DeepEqual(gotCopies, wantCopies) {
				t.Fatalf("copies mismatch:\n got=%+v\nwant=%+v", gotCopies, wantCopies)
			}
			_ = smartengine.DetectUnusualFindings
			return struct{}{}, nil
		})
		return err
	}()
	if err != nil {
		t.Fatal(err)
	}
}
