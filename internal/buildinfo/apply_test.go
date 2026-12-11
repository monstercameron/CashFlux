// SPDX-License-Identifier: MIT

package buildinfo

import "testing"

func TestPlanApply(t *testing.T) {
	tests := []struct {
		name string
		o    ApplyObservations
		want ApplyStep
	}{
		{"no service worker", ApplyObservations{Online: true}, ApplyPlainReload},
		{"worker already serves the new build", ApplyObservations{Registered: true, ControllerCurrent: true, Online: true}, ApplyPlainReload},
		{"new worker waiting", ApplyObservations{Registered: true, Waiting: true, Online: true}, ApplyActivateWaiting},
		{"waiting wins over installing", ApplyObservations{Registered: true, Waiting: true, Installing: true}, ApplyActivateWaiting},
		{"new worker still downloading", ApplyObservations{Registered: true, Installing: true, Online: true}, ApplyWaitForInstall},
		{"no new worker, online", ApplyObservations{Registered: true, Online: true}, ApplyResetWorker},
		{"no new worker, offline keeps the offline app", ApplyObservations{Registered: true}, ApplyPlainReload},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PlanApply(tt.o); got != tt.want {
				t.Errorf("PlanApply(%+v) = %d, want %d", tt.o, got, tt.want)
			}
		})
	}
}

func TestAfterInstall(t *testing.T) {
	tests := []struct {
		state    string
		online   bool
		want     ApplyStep
		wantDone bool
	}{
		{"installing", true, ApplyWaitForInstall, false},
		{"installed", true, ApplyActivateWaiting, true},
		{"redundant", true, ApplyResetWorker, true},
		{"redundant", false, ApplyPlainReload, true},
	}
	for _, tt := range tests {
		got, done := AfterInstall(tt.state, tt.online)
		if got != tt.want || done != tt.wantDone {
			t.Errorf("AfterInstall(%q, %v) = %d, %v; want %d, %v", tt.state, tt.online, got, done, tt.want, tt.wantDone)
		}
	}
}
