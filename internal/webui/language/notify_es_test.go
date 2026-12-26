// SPDX-License-Identifier: MIT

//go:build !js || !wasm || preview

package language

import (
	"testing"
)

func TestSpanishIncludesNotifyAndOverdueKernelKeys(t *testing.T) {
	got, err := Read("es")
	if err != nil {
		t.Fatalf("Read(es): %v", err)
	}
	for _, key := range []string{
		"notify.payTitle",
		"notify.billBodyToday",
		"notify.budgetOverTitle",
		"notify.spentOf",
		"notify.taskTitle",
		"notify.staleBodyNever",
		"notifications.overdueOneDay",
		"notifications.overdueDays",
		"why.billDue",
		"why.budgetSpent",
	} {
		val := got.Kernel[key]
		if val == "" {
			t.Errorf("es.kernel.json missing %q", key)
		}
	}
	if got.Kernel["notifications.overdueOneDay"] != "Vencido hace 1 día." {
		t.Errorf("notifications.overdueOneDay = %q", got.Kernel["notifications.overdueOneDay"])
	}
}
