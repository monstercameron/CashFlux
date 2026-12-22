// SPDX-License-Identifier: MIT

package docexpiry

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func dt(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func due(today time.Time, docs ...domain.AccountDocRef) []Reminder {
	return DueReminders([]domain.Account{{ID: "empty"}, {ID: "car", DocRefs: docs}}, DefaultLeadDays, today)
}

func TestDueReminders(t *testing.T) {
	policy := domain.AccountDocRef{ArtifactID: "old", Label: "Auto policy", AttachedAt: dt(2026, 1, 1), ExpiresAt: dt(2026, 4, 1)}
	renewed := domain.AccountDocRef{ArtifactID: "new", Label: "auto POLICY", AttachedAt: dt(2026, 3, 15), ExpiresAt: dt(2027, 4, 1)}
	twin := policy
	twin.ArtifactID = "twin"
	unnamed := domain.AccountDocRef{ArtifactID: "scan", ExpiresAt: dt(2026, 3, 25)}
	for _, tt := range []struct {
		name  string
		today time.Time
		docs  []domain.AccountDocRef
		want  []string
	}{
		{"thirty days before", dt(2026, 3, 2), []domain.AccountDocRef{policy}, []string{"docexpiry:car:auto policy@2026-04-01"}},
		{"the day before that", dt(2026, 3, 1), []domain.AccountDocRef{policy}, nil},
		{"long run out", dt(2026, 9, 1), []domain.AccountDocRef{policy}, []string{"docexpiry:car:auto policy@2026-04-01"}},
		{"renewed", dt(2026, 3, 20), []domain.AccountDocRef{policy, renewed}, nil},
		{"the renewed one a year later", dt(2027, 3, 20), []domain.AccountDocRef{policy, renewed}, []string{"docexpiry:car:auto policy@2027-04-01"}},
		{"filed twice", dt(2026, 3, 20), []domain.AccountDocRef{policy, twin}, []string{"docexpiry:car:auto policy@2026-04-01"}},
		{"soonest first", dt(2026, 3, 20), []domain.AccountDocRef{policy, unnamed}, []string{"docexpiry:car:scan@2026-03-25", "docexpiry:car:auto policy@2026-04-01"}},
		{"no day or no file", dt(2026, 3, 20), []domain.AccountDocRef{{ArtifactID: "x", Label: "Statement"}, {Label: "Lost", ExpiresAt: dt(2026, 3, 21)}}, nil},
	} {
		var got []string
		for _, r := range due(tt.today, tt.docs...) {
			got = append(got, r.Key)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func task(id, key string, due time.Time, status domain.TaskStatus) domain.Task {
	return domain.Task{ID: id, Due: due, Status: status, Custom: map[string]any{TaskField: key}}
}

func TestPlan(t *testing.T) {
	now := due(dt(2027, 3, 20), domain.AccountDocRef{ArtifactID: "new", Label: "Policy", ExpiresAt: dt(2027, 4, 1)})
	key, old := now[0].Key, "docexpiry:car:policy"
	chore := domain.Task{ID: "chore", Status: domain.StatusOpen}
	for _, tt := range []struct {
		name    string
		tasks   []domain.Task
		missing int
		over    []string
	}{
		{"no task yet", []domain.Task{chore}, 1, nil},
		{"already reminded", []domain.Task{task("a", key, dt(2027, 5, 1), domain.StatusOpen)}, 0, nil},
		{"found by its id", []domain.Task{{ID: key, Status: domain.StatusOpen}}, 0, nil},
		{"already done", []domain.Task{task("a", key, dt(2027, 4, 1), domain.StatusDone)}, 0, nil},
		{"last year's is done", []domain.Task{task("a", "docexpiry:car:policy@2026-04-01", dt(2026, 4, 1), domain.StatusDone)}, 1, nil},
		{"last year's is open", []domain.Task{task("a", "docexpiry:car:policy@2026-04-01", dt(2026, 4, 1), domain.StatusOpen)}, 1, []string{"a"}},
		{"an old key for this day", []domain.Task{task("a", old, dt(2027, 4, 1), domain.StatusDone)}, 0, nil},
		{"an old key for last year", []domain.Task{task("a", old, dt(2026, 4, 1), domain.StatusDone)}, 1, nil},
		{"another document", []domain.Task{task("a", "docexpiry:car:title", dt(2027, 4, 1), domain.StatusOpen)}, 1, []string{"a"}},
	} {
		missing, over := Plan(now, tt.tasks)
		var ids []string
		for _, t := range over {
			ids = append(ids, t.ID)
		}
		if len(missing) != tt.missing || !slices.Equal(ids, tt.over) {
			t.Errorf("%s: missing %d, over %q", tt.name, len(missing), ids)
		}
	}
}
