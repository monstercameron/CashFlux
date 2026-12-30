// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
)

func TestStoppedUsesLatestCyclePerCommitment(t *testing.T) {
	now := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	pay := domain.Recurring{ID: "paycheck", Label: "Paycheck (net)", Cadence: domain.CadenceBiweekly, Amount: usd(250000), NextDue: day(3, 27), AccountID: "chk"}
	f, _ := setup(t, pay)
	book, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (dues.Book, error) {
		return dues.Read(r, now)
	})
	if err != nil {
		t.Fatal(err)
	}
	b := records{Book: book, now: now}
	cycles := []recurdiscover.CommitmentCycle{
		{CommitmentID: "paycheck", Evidence: recurdiscover.Evidence{Cadence: recurdiscover.CadenceBiweekly, LastSeen: time.Date(2025, time.July, 1, 0, 0, 0, 0, time.UTC)}},
		{CommitmentID: "paycheck", Evidence: recurdiscover.Evidence{Cadence: recurdiscover.CadenceBiweekly, LastSeen: day(3, 13)}},
	}
	if got, err := b.stopped(cycles); err != nil || len(got) != 0 {
		t.Fatalf("active paycheck falsely reported stopped from historical cluster: %+v, %v", got, err)
	}
	stale := []recurdiscover.CommitmentCycle{
		{CommitmentID: "paycheck", Evidence: recurdiscover.Evidence{Cadence: recurdiscover.CadenceBiweekly, LastSeen: day(1, 16)}},
		{CommitmentID: "paycheck", Evidence: recurdiscover.Evidence{Cadence: recurdiscover.CadenceBiweekly, LastSeen: day(1, 2)}},
	}
	got, err := b.stopped(stale)
	if err != nil || len(got) != 1 || !got[0].Last.Equal(day(1, 16)) {
		t.Fatalf("expected single stopped entry using latest LastSeen 2026-01-16, got %+v", got)
	}
}
