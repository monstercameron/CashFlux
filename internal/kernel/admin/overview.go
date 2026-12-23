// SPDX-License-Identifier: MIT

package admin

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	overviewPath = "/v1/admin/overview"
	waitingPath  = "/v1/admin/pending-devices"

	// maxRequests is how many devices Waiting.Requests lists at most, and maxName how long the name
	// that a device gives itself can be.
	maxRequests = 10
	maxName     = 80
)

// attempts is how often a query starts again because the server or the sign-in changed under it.
const attempts = 3

func (s *service) Overview(ctx context.Context) (Overview, error) {
	for range attempts {
		on, access := s.connected()
		if access != Granted {
			return Overview{Access: access}, nil
		}
		if out, ok, err := s.overview(ctx, on); ok || err != nil {
			s.learn(on, out.Access)
			return out, err
		}
	}
	return Overview{}, problem(ProblemUnreachable)
}

func (s *service) overview(ctx context.Context, on Connection) (Overview, bool, error) {
	said, ok, err := s.ask(ctx, on, overviewPath)
	if !ok || err != nil {
		return Overview{}, ok, err
	}
	if said.status == statusNoSuch {
		return Overview{Access: Unsupported}, true, nil
	}
	access, err := s.access(said)
	if access != Granted {
		return Overview{Access: access}, true, err
	}
	f, readable := fieldsOf(said.body)
	users := f.small("totalUsers")
	if !readable || users == nil {
		return Overview{}, true, problem(ProblemUnreadable)
	}
	out := Overview{
		Access: Granted, ConsoleURL: console(on.Address), Checked: said.at, Today: s.k.Today(),
		Users: *users, Files: f.count("totalBlobBytes"), Billing: billing(f),
	}
	if requests, tokens := f.count("todayRequests"), f.count("todayTokens"); requests != nil && tokens != nil {
		out.AI = &AIUse{Requests: *requests, Tokens: *tokens}
	}
	// Without this answer the rest still counts, unless it says that the person may not look any more.
	said, ok, err = s.ask(ctx, on, waitingPath)
	switch {
	case !ok || ctx.Err() != nil:
		return Overview{}, ok, ctx.Err()
	case err != nil:
		return out, true, nil
	}
	if access, _ := s.access(said); access == SignedOut || access == Refused {
		return Overview{Access: access}, true, nil
	}
	if said.succeeded() {
		out.Waiting = waiting(said.body, said.at)
	}
	return out, true, nil
}

// billing is nil unless the server sends all four counts and takes payments. A server that does not
// say whether it does takes some when it has a subscription.
func billing(f fields) *Billing {
	active, trial, late, canceled := f.small("subsActive"), f.small("subsTrialing"), f.small("subsPastDue"), f.small("subsCanceled")
	if active == nil || trial == nil || late == nil || canceled == nil {
		return nil
	}
	out := &Billing{Active: *active, Trial: *trial, Late: *late, Canceled: *canceled}
	income, sent := fieldsOf(f["income"])
	if !sent && *active == 0 && *trial == 0 && *late == 0 && *canceled == 0 {
		return nil
	}
	cents, unpriced, code := income.count("cents"), income.small("unpriced"), income.text("currency")
	if cents != nil && unpriced != nil && *unpriced <= *active && currency.Valid(code) {
		amount := money.New(*cents, code)
		out.Income, out.Unpriced = &amount, *unpriced
	}
	return out
}

// waiting reads who asks for access. at is when the server answered. It is nil when any request
// cannot be read, because then nobody knows how many there are.
func waiting(body []byte, at time.Time) *Waiting {
	list, readable := listOf(body)
	if !readable {
		return nil
	}
	out := &Waiting{}
	for _, f := range list {
		id, name := f.text("deviceId"), cut(f.line("label"), maxName)
		asked, known := f.moment("requestedAt")
		ends, limited := f.moment("expiresAt")
		if id == "" || !known || !limited {
			return nil
		}
		if ends.After(at) {
			out.Requests = append(out.Requests, Request{ID: id, Name: name, Asked: asked.In(at.Location()), Ends: ends.In(at.Location())}) // moment: both have a time of day
		}
	}
	slices.SortFunc(out.Requests, func(a, b Request) int { return cmp.Or(a.Ends.Compare(b.Ends), cmp.Compare(a.ID, b.ID)) })
	out.Count = len(out.Requests)
	out.Requests = out.Requests[:min(out.Count, maxRequests)]
	return out
}
