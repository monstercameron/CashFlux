// SPDX-License-Identifier: MIT

package aidesk_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

func TestAnAgreementHoldsOnceAndForAnHour(t *testing.T) {
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	var a aidesk.Agreements
	first, second := a.Offer("one", now), a.Offer("two", now)
	if first == second {
		t.Fatal("two offers have the same id")
	}
	if what, ok := a.Use(first, now.Add(time.Hour)); !ok || what != "one" {
		t.Errorf("within the hour: %q, %v", what, ok)
	}
	if _, ok := a.Use(first, now); ok {
		t.Error("it can be used twice")
	}
	if _, ok := a.Use(second, now.Add(time.Hour+time.Second)); ok {
		t.Error("it holds for more than an hour")
	}
	if _, ok := a.Use("made up", now); ok {
		t.Error("an id nobody offered is agreed to")
	}
}
