// SPDX-License-Identifier: MIT

// Package aidesk is the one place where the kernel meets AI services. An area says what it needs: a file read,
// categories picked, or an answer in a conversation. The host has one Service that knows which service is set
// up for that, how to reach it and with which key. In between, the Desk looks after the limit for the month and
// books what was spent, so that no area can forget either. Pages never get past the areas.
package aidesk

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
)

// Service is how the host reaches AI services. It keeps the keys, and no reason or name of a single service is
// known on this side of it.
type Service interface {
	Talker
	Worker
}

// Talker answers in conversations.
type Talker interface {
	// Connection says how the service stands. It reaches no network.
	Connection(ctx context.Context) (Connection, error)
	// Ask makes one request, to the address of the settings and to no other. It makes none and returns
	// ErrNotSent when that is not the one that Talk.To stands for. words receives the answer so far. An Answer
	// that comes with an error holds what had arrived.
	Ask(ctx context.Context, talk Talk, words func(soFar string)) (Answer, error)
}

// Worker does single jobs.
type Worker interface {
	// Terms says who would get a job, what that costs, and why it cannot be sent now. It sends nothing.
	Terms(ctx context.Context, job Job) (Terms, error)
	// Send sends a job once. What the Reply says about the cost holds when it fails, too.
	Send(ctx context.Context, job Job) (Reply, error)
}

// The reasons why a service gave no answer, besides the end of the context.
var (
	// ErrService comes with every other one from Desk.Do, and alone when nothing more is known.
	ErrService = errors.New("aidesk: the service gave no answer")
	ErrOffline = errors.New("aidesk: there is no connection")
	ErrKey     = errors.New("aidesk: the service did not accept the key")
	ErrCredit  = errors.New("aidesk: the account at the service has no credit left")
	ErrBusy    = errors.New("aidesk: the service is busy or in trouble")
	ErrModel   = errors.New("aidesk: the settings name a model that cannot be used")
	// ErrNotSent is of a request that was not made, because AI is off or was set up differently just before.
	ErrNotSent = errors.New("aidesk: AI is off or set up differently")
	// ErrStopped is of a request that ended because AI was switched off or set up differently.
	ErrStopped = errors.New("aidesk: the request was stopped")
	// ErrDeclined comes with another reason, or alone, when the service takes nothing for the request.
	ErrDeclined = errors.New("aidesk: the service declined the request")
	// ErrAnswer is of an answer that does not have the form that was asked for.
	ErrAnswer = errors.New("aidesk: the answer cannot be used")
	// ErrLong is of an answer that broke off because there was more to say than one can hold.
	ErrLong = errors.New("aidesk: the answer is too long")
)

// Free reports whether a request that failed with err cost nothing.
func Free(err error) bool {
	return slices.ContainsFunc([]error{ErrDeclined, ErrOffline, ErrKey, ErrCredit, ErrModel, ErrNotSent}, func(why error) bool { return errors.Is(err, why) })
}

// Refused is the error of Desk.Do for a job that was not sent.
type Refused struct{ Blocked Blocked }

func (r *Refused) Error() string { return "aidesk: the job was not sent: " + string(r.Blocked) }

// Desk takes the jobs of the areas.
type Desk struct {
	k      *kernel.Kernel
	worker Worker
}

// New returns a desk on k. Without a worker it says that there is no key.
func New(k *kernel.Kernel, worker Worker) *Desk { return &Desk{k: k, worker: worker} }

// Terms says who would get a job and what that costs, and why it cannot be sent now: because of the service,
// or because of the limit for the month. It sends nothing.
func (d *Desk) Terms(ctx context.Context, job Job) (Terms, error) {
	if d.worker == nil {
		return Terms{Blocked: BlockedKey}, nil
	}
	terms, err := d.worker.Terms(ctx, job)
	if err != nil || terms.Blocked != "" {
		return terms, err
	}
	spending, err := kernel.Query(ctx, d.k, func(r kernel.Reader) (aibudget.Spending, error) { return aibudget.Read(r, d.k.Now()) })
	terms.Blocked = blockedFor(spending.Allows(terms.AtMost, terms.Priced))
	return terms, err
}

func blockedFor(verdict aibudget.Verdict) Blocked {
	switch verdict {
	case aibudget.Reached:
		return BlockedLimit
	case aibudget.NoPrice:
		return BlockedPrice
	case aibudget.TooMuch:
		return BlockedCost
	}
	return ""
}

// Do sends a job on the terms that somebody accepted, and to no other service than they name. What it can cost
// at most is kept free of the limit before it goes, and what it did cost is booked after, also when nobody
// waits for the answer any more. It fails with a Refused, or with one of the errors above.
func (d *Desk) Do(ctx context.Context, job Job, terms Terms) (Result, error) {
	if d.worker == nil {
		return Result{}, &Refused{BlockedKey}
	}
	if terms.Blocked != "" {
		return Result{}, &Refused{terms.Blocked}
	}
	job.To = terms.To
	id := kernel.NewID()
	_, err := d.k.Do(ctx, kernel.Command{Name: "ai.ask", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		// Another window can have asked since the last look.
		return aibudget.Begin(tx, aibudget.Request{ID: id, Feature: job.For, AtMost: terms.AtMost, Priced: terms.Priced})
	}})
	var over *aibudget.Refusal
	if errors.As(err, &over) {
		return Result{}, &Refused{blockedFor(over.Verdict)}
	}
	if err != nil {
		return Result{}, err
	}
	reply, failed := d.worker.Send(ctx, job)
	_, err = d.k.Do(context.WithoutCancel(ctx), kernel.Command{Name: "ai.book", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return aibudget.End(tx, id, aibudget.Outcome{Tokens: reply.Tokens, Cost: reply.Cost, Reached: reply.Reached, PriceUnknown: reply.PriceUnknown})
	}})
	if failed != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrService, failed)
	}
	// A late answer was booked at its most already, and is still good.
	if err != nil && !errors.Is(err, aibudget.ErrBooked) {
		return Result{}, err
	}
	return job.result(reply)
}
