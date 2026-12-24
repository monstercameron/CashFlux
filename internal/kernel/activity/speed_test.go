// SPDX-License-Identifier: MIT

package activity_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func BenchmarkActivity100k(b *testing.B) {
	f := kerneltest.New(b, func(c *kernel.Config) { c.VerifyReads = false })
	base := f.Clock.Now()
	entries := make([]auditlog.Entry, 100_000)
	for i := range entries {
		entries[i] = auditlog.Entry{
			ID:      fmt.Sprintf("e-%06d", i),
			Command: "transactions.edit",
			At:      base.AddDate(0, 0, -(i % 365)),
		}
	}
	kerneltest.Seed(b, f, kernel.History, entries...)
	api := activity.New(f.Kernel)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := api.Page(b.Context(), activity.View{}); err != nil {
			b.Fatal(err)
		}
	}
}
