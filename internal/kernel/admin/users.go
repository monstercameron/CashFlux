// SPDX-License-Identifier: MIT

package admin

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

const (
	usersPath = "/v1/admin/users"
	// firstUsers is how many users to list when nobody says, and atATime how many the server sends in
	// one answer at most.
	firstUsers = 50
	atATime    = 200
	// maxPages is how many answers one list is made of at most.
	maxPages = 50
)

func (s *service) Users(ctx context.Context, view View) (Users, error) {
	if view.Count <= 0 {
		view.Count = firstUsers
	}
	view.Search = strings.TrimSpace(view.Search)
	for range attempts {
		on, access := s.connected()
		if access != Granted {
			return Users{Access: access}, nil
		}
		if out, ok, err := s.users(ctx, on, view); ok || err != nil {
			s.learn(on, out.Access)
			return out, err
		}
	}
	return Users{}, problem(ProblemUnreachable)
}

// users asks page after page. Somebody who joins meanwhile moves everybody down, so that a user can
// come twice. It ends with the first page that brings nobody new, whatever the server says about more.
func (s *service) users(ctx context.Context, on Connection, view View) (Users, bool, error) {
	out := Users{Access: Granted, Today: s.k.Today(), More: true}
	seen := make(map[string]bool)
	joined := make(map[string]time.Time) // to the moment, for the order
	for offset, pages := 0, 0; out.More && len(out.Rows) < view.Count; pages++ {
		if err := ctx.Err(); err != nil {
			return Users{}, true, err
		}
		if pages == maxPages {
			out.More, out.Incomplete = false, true
			break
		}
		before := len(out.Rows)
		limit := min(view.Count-len(out.Rows), atATime)
		said, ok, err := s.ask(ctx, on, usersQuery(view.Search, limit, offset))
		if !ok || err != nil {
			return Users{}, ok, err
		}
		access, err := s.access(said)
		if access != Granted {
			return Users{Access: access}, true, err
		}
		f, readable := fieldsOf(said.body)
		rows, listed := listOf(f["users"])
		if string(f["users"]) == "null" {
			listed = true // nobody
		}
		if !readable || !listed {
			return Users{}, true, problem(ProblemUnreadable)
		}
		for _, row := range rows {
			user, at, known := s.user(row)
			if !known {
				return Users{}, true, problem(ProblemUnreadable)
			}
			if !seen[user.ID] {
				seen[user.ID], joined[user.ID] = true, at
				out.Rows = append(out.Rows, user)
			}
		}
		// A server that does not say whether there are more has more when the page is full.
		_, says := f["hasMore"]
		out.More = f.yes("hasMore") || !says && len(rows) >= limit
		if out.More && len(out.Rows) == before {
			out.More, out.Incomplete = false, true
		}
		offset += len(rows)
	}
	slices.SortStableFunc(out.Rows, func(a, b User) int {
		return cmp.Or(joined[b.ID].Compare(joined[a.ID]), cmp.Compare(a.ID, b.ID))
	})
	if len(out.Rows) > view.Count { // a server that sends more than it was asked for
		out.Rows, out.More = out.Rows[:view.Count], true
	}
	return out, true, nil
}

func usersQuery(search string, limit, offset int) string {
	query := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	if search != "" {
		query.Set("q", search)
	}
	return usersPath + "?" + query.Encode()
}

// user reads one user, and the moment the account was made. It is false for somebody without an id.
func (s *service) user(f fields) (User, time.Time, bool) {
	id := f.text("id")
	letters := []rune(id)
	out := User{
		ID: id, Name: cmp.Or(f.line("username"), f.line("email")), End: string(letters[max(len(letters)-4, 0):]),
		Device: f.text("provider") == "device", Role: role(f.text("role")), Devices: f.small("devices"),
	}
	out.Plan, out.PlanName = plan(f)
	made, known := f.moment("createdAt")
	if known {
		out.Joined = s.day(made)
	}
	synced, everSynced := f.moment("lastSyncAt")
	// The time of the last sync is left out for somebody who never synced. Only a server that counts
	// the workspaces sends it at all.
	_, tracked := f["workspaces"]
	switch {
	case f.yes("suspended"):
		out.Status = StatusSuspended
	case state(f) == "past_due":
		out.Status = StatusLate
	case everSynced:
		out.Status, out.Synced = StatusSynced, s.day(synced)
	case tracked && f.text("lastSyncAt") == "":
		out.Status = StatusNeverSynced
	default:
		out.Status = StatusUnknown
	}
	return out, made, id != ""
}

func (s *service) day(at time.Time) time.Time {
	return dateutil.CalendarDayUTC(at.In(s.k.Now().Location())) // moment: the server sends a time of day, and the person sees their own day
}

func role(name string) Role {
	switch known := Role(name); known {
	case RoleOwner, RoleViewer:
		return known
	}
	return RoleMember
}

func state(f fields) string { return strings.ToLower(f.text("subscriptionStatus")) }

// plan says how somebody pays, and what the server calls it when that is none of the plans CashFlux
// sells.
func plan(f fields) (Plan, string) {
	name, state := f.line("subscriptionPlan"), state(f)
	switch {
	case state == "canceled":
		return PlanCanceled, ""
	case state == "trialing":
		return PlanTrial, ""
	case state == "none" || name == "":
		return PlanNone, ""
	case name == "personal_monthly":
		return PlanMonthly, ""
	case name == "personal_annual":
		return PlanYearly, ""
	}
	return PlanOther, cut(name, maxName)
}
