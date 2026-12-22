// SPDX-License-Identifier: MIT

package admin

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
func Example() admin.API { return example{users: exampleUsers()} }

// example is a server that lets everybody look. It never changes.
type example struct{ users []admin.User }

var exampleNow = time.Date(2026, time.December, 19, 14, 24, 0, 0, time.UTC)

func exampleDay(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func (e example) Overview(context.Context) (admin.Overview, error) {
	files, income := int64(3_214_000_000), money.New(18_640, "USD")
	return admin.Overview{
		Access: admin.Granted, ConsoleURL: "https://cashflux.example.com/console/",
		Checked: exampleNow, Today: exampleDay(time.December, 19), Users: len(e.users),
		Waiting: &admin.Waiting{Count: 2, Requests: []admin.Request{
			{ID: "firefox", Name: "Firefox on Windows", Asked: exampleNow.Add(-2 * time.Minute), Ends: exampleNow.Add(8 * time.Minute)},
			{ID: "unnamed", Asked: exampleNow, Ends: exampleNow.Add(10 * time.Minute)},
		}},
		Files: &files, AI: &admin.AIUse{Requests: 1_204, Tokens: 12_096_300},
		Billing: &admin.Billing{Active: 31, Trial: 4, Late: 2, Canceled: 6, Unpriced: 3, Income: &income},
	}, nil
}

func (e example) Users(_ context.Context, view admin.View) (admin.Users, error) {
	page := admin.Users{Access: admin.Granted, Today: exampleDay(time.December, 19)}
	limit := view.Count
	if limit <= 0 {
		limit = 50
	}
	search := strings.ToLower(strings.TrimSpace(view.Search))
	for _, user := range e.users {
		if !strings.Contains(strings.ToLower(user.Name+" "+user.ID), search) {
			continue
		}
		if len(page.Rows) == limit {
			page.More = true
			break
		}
		page.Rows = append(page.Rows, user)
	}
	return page, nil
}

func (example) Forget() {}

// exampleUsers are the ones worth looking at, then ordinary ones to fill the list.
func exampleUsers() []admin.User {
	devices := func(n int) *int { return &n }
	users := []admin.User{
		{ID: "user-7fK2", End: "7fK2", Device: true, Role: admin.RoleMember, Status: admin.StatusNeverSynced, Joined: exampleDay(time.December, 19), Plan: admin.PlanNone, Devices: devices(1)},
		{ID: "user-m3Qa", Name: "ines", Role: admin.RoleMember, Status: admin.StatusSynced, Synced: exampleDay(time.December, 19), Joined: exampleDay(time.December, 15), Plan: admin.PlanTrial, Devices: devices(2)},
		{ID: "user-x81c", Name: "a.very.long.address.that.has.to.wrap.somewhere@accounting.department.example.org", Role: admin.RoleMember, Status: admin.StatusLate, Joined: exampleDay(time.November, 28), Plan: admin.PlanYearly, Devices: devices(3)},
		{ID: "user-9dTe", Name: "sam", Role: admin.RoleMember, Status: admin.StatusSuspended, Joined: exampleDay(time.November, 9), Plan: admin.PlanCanceled, Devices: devices(0)},
		{ID: "user-b0Lw", End: "b0Lw", Role: admin.RoleViewer, Status: admin.StatusUnknown, Joined: exampleDay(time.October, 2), Plan: admin.PlanNone},
		{ID: "user-44Rz", Name: "nora@example.com", Role: admin.RoleMember, Status: admin.StatusSynced, Synced: exampleDay(time.December, 14), Joined: exampleDay(time.September, 21), Plan: admin.PlanOther, PlanName: "Founding member", Devices: devices(4)},
	}
	names := []string{"maple", "juniper", "cedar", "willow", "aspen", "hazel", "rowan", "linden", "alder"}
	plans := []admin.Plan{admin.PlanMonthly, admin.PlanYearly, admin.PlanNone, admin.PlanMonthly}
	for i := range 57 {
		joined := exampleDay(time.September, 18).AddDate(0, 0, -5*i)
		users = append(users, admin.User{
			ID: fmt.Sprintf("user-%04d", i), Name: fmt.Sprintf("%s%d@example.com", names[i%len(names)], i+1), Role: admin.RoleMember,
			Status: admin.StatusSynced, Synced: exampleDay(time.December, 18).AddDate(0, 0, -i*i/7), Joined: joined,
			Plan: plans[i%len(plans)], Devices: devices(1 + i%3),
		})
	}
	return append(users, admin.User{
		ID: "user-0wNr", Name: "maya@example.com", Role: admin.RoleOwner, Status: admin.StatusSynced,
		Synced: exampleDay(time.December, 19), Joined: exampleDay(time.January, 4).AddDate(-1, 0, 0), Plan: admin.PlanNone, Devices: devices(3),
	})
}
