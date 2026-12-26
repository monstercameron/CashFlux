// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// These tests walk through the specifications of formal/assistant at random and do the same with the real
// commands. TLC checks what holds in every order of a few steps; here the Go code has to give the same state
// after each of many steps (#394).

// chance is a row of numbers that is the same in every run.
type chance uint64

func (c *chance) under(most int64) int64 {
	*c = *c*6364136223846793005 + 1442695040888963407
	return int64(*c>>33) % most
}

// often fails when something happened too seldom to say much.
func often(t *testing.T, seen map[string]int, kinds ...string) {
	t.Helper()
	for _, kind := range kinds {
		if seen[kind] < 10 {
			t.Errorf("%q happened %d times, which says little", kind, seen[kind])
		}
	}
}

// oneMade is what the change of a payment adds to its amount, and oneEdit what somebody's edit adds, so that the
// amount says how often each of them was done.
const oneMade, oneEdit = 1, 1000

// The actions of formal/assistant/Proposal.tla: Look on two pages, Edit, Approve and Decline, and Undo besides.
// There a page is refused when a record changed at all since it was looked at. Here it is when that changes what
// the page shows: a second edit of a payment whose change is refused already does not. Decline names no Stamp,
// as nothing is changed by it.
func TestProposalsFollowTheSpecification(t *testing.T) {
	random := chance(394)
	seen := map[string]int{}
	for range 100 {
		h := household(t)
		h.API = NewWith(h.Kernel, Outside{Talker: h.service, Make: func(ctx context.Context, c Planned) error {
			_, err := h.Do(ctx, kernel.Command{Name: "test.make", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				payment, err := kernel.Require(tx, kernel.Transactions, c.TransactionIDs[0])
				if err != nil {
					return err
				}
				payment.CategoryID, payment.Amount.Amount = c.CategoryID, payment.Amount.Amount-oneMade
				return kernel.Put(tx, kernel.Transactions, payment)
			}})
			return err
		}})
		first := h.propose(t, "q", Detail, call("set_category", `{"payment":"p1","category":"Fun"}`),
			call("set_category", `{"payment":"p2","category":"Fun"}`), call("set_category", `{"payment":"p5","category":"Fun"}`))
		if len(first.Changes) != 3 {
			t.Fatalf("%+v", first.Changes)
		}
		names := must(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) ([]string, error) {
			stored, err := requireProposal(r, first.ID)
			return mapped(stored.Changes, func(c domain.AIChange) string { return c.TransactionIDs[0] }), err
		}))(t)
		type page struct {
			Proposal
			edited []bool
		}
		pages := make([]*page, 2)
		state, edited, made := Open, make([]bool, len(names)), make([]bool, len(names))
		declined := false
		edits := make([]int64, len(names))
		for range 14 {
			before := h.Store.Dump()
			p := pages[random.under(2)]
			switch random.under(6) {
			case 0, 1: // Look
				pages[random.under(2)] = &page{must(h.Proposal(t.Context(), first.ID))(t), slices.Clone(edited)}
				continue
			case 2: // Edit
				i := random.under(int64(len(names)))
				h.do(t, func(tx *kernel.Tx) error {
					payment, err := kernel.Require(tx, kernel.Transactions, names[i])
					payment.Amount.Amount -= oneEdit
					return errors.Join(err, kernel.Put(tx, kernel.Transactions, payment))
				})
				edits[i]++
				edited[i] = edited[i] || state == Open || state == Undone
				seen["edited"]++
			case 3, 4: // Approve
				if p == nil {
					continue
				}
				approval, fine := Approval{ProposalID: first.ID, Stamp: p.Stamp}, true
				chosen := make([]bool, len(names))
				for i := range names {
					if chosen[i] = random.under(3) > 0; chosen[i] {
						approval.ChangeIDs = append(approval.ChangeIDs, first.Changes[i].ID)
						fine = fine && !edited[i]
					}
				}
				receipt, err := h.Approve(t.Context(), approval)
				switch {
				case len(approval.ChangeIDs) == 0:
					refused(t, err, ProblemChoice)
				case p.State != state || state != Open && state != Undone:
					isError(t, err, kernel.ErrConflict)
					seen["decided already"]++
					if state == Declined && p.State == Open && slices.Equal(p.edited, edited) {
						seen["approved after decline"]++
					}
				case !slices.Equal(p.edited, edited):
					isError(t, err, kernel.ErrConflict)
					seen["not as shown"]++
				case !fine:
					refused(t, err, ProblemChanged)
					seen["edited since it was proposed"]++
				case err != nil:
					t.Fatal(err)
				default:
					seen["approved"]++
					if random.under(3) == 0 {
						must(h.Undo(t.Context(), receipt))(t)
						state = Undone
						seen["undone"]++
						break
					}
					state, made = Approved, chosen
				}
				if err != nil && !reflect.DeepEqual(before, h.Store.Dump()) {
					t.Fatal("what was refused changed something")
				}
			case 5: // Decline
				if random.under(3) > 0 {
					continue
				}
				_, err := h.Decline(t.Context(), first.ID)
				if state == Approved {
					isError(t, err, kernel.ErrConflict)
					seen["declined after approve"]++
					if !reflect.DeepEqual(before, h.Store.Dump()) {
						t.Fatal("declining an approved proposal changed something")
					}
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				state, declined = Declined, true
				seen["declined"]++
			}
			// Once, AsDecided, NothingLost and DecidedOnce: every change that was approved is there once, no
			// other is, every edit is still there, and once declined a proposal never becomes approved.
			now := must(h.Proposal(t.Context(), first.ID))(t)
			if now.State != state {
				t.Fatalf("it is %s, want %s", now.State, state)
			}
			if declined && now.State != Declined {
				t.Fatalf("DecidedOnce violated: proposal was declined, now %s", now.State)
			}
			for i, name := range names {
				payment := must(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Transaction, error) {
					return kernel.Require(r, kernel.Transactions, name)
				}))(t)
				want := int64(-20000) - edits[i]*oneEdit
				if made[i] {
					want -= oneMade
				}
				if payment.Amount.Amount != want || now.Changes[i].Made != made[i] || (payment.CategoryID == "fun") != made[i] {
					t.Fatalf("%s is %v in %q, made: %v; want %d, made: %v", name, payment.Amount, payment.CategoryID, now.Changes[i].Made, want, made[i])
				}
			}
		}
	}
	often(t, seen, "edited", "decided already", "approved after decline", "not as shown", "edited since it was proposed", "approved", "undone", "declined")
}

// DecidedOnce in formal/assistant/Proposal.tla: a declined proposal cannot be approved later from a stale
// page (even when no record was edited, so CheckSeen and CheckRecord would pass), and an approved proposal
// cannot be declined afterwards.
func TestProposalDecidedOnceFromStalePage(t *testing.T) {
	t.Run("declined_then_approved_from_stale_page", func(t *testing.T) {
		h := household(t)
		prop := h.propose(t, "q1", Detail, call("set_category", `{"payment":"p1","category":"Fun"}`))
		page1 := must(h.Proposal(t.Context(), prop.ID))(t)
		page2 := must(h.Proposal(t.Context(), prop.ID))(t)

		// Page 1 declines; records stay untouched so page 2's record view is still current.
		must(h.Decline(t.Context(), page1.ID))(t)
		before := h.Store.Dump()

		// Page 2 tries to approve using its stale open stamp.
		_, err := h.Approve(t.Context(), Approval{
			ProposalID: page2.ID,
			ChangeIDs:  []string{page2.Changes[0].ID},
			Stamp:      page2.Stamp,
		})
		isError(t, err, kernel.ErrConflict)
		if !reflect.DeepEqual(before, h.Store.Dump()) {
			t.Fatal("stale approve after decline mutated the store")
		}
		if got := must(h.Proposal(t.Context(), prop.ID))(t); got.State != Declined || got.Made != 0 {
			t.Fatalf("after refused stale approve: got %+v, want Declined with 0 made", got.ProposalLine)
		}
	})

	t.Run("approved_then_declined_from_stale_page", func(t *testing.T) {
		h := household(t)
		prop := h.propose(t, "q2", Detail, call("set_category", `{"payment":"p1","category":"Fun"}`))
		page1 := must(h.Proposal(t.Context(), prop.ID))(t)
		page2 := must(h.Proposal(t.Context(), prop.ID))(t)

		must(h.Approve(t.Context(), Approval{
			ProposalID: page1.ID,
			ChangeIDs:  []string{page1.Changes[0].ID},
			Stamp:      page1.Stamp,
		}))(t)
		before := h.Store.Dump()

		_, err := h.Decline(t.Context(), page2.ID)
		isError(t, err, kernel.ErrConflict)
		if !reflect.DeepEqual(before, h.Store.Dump()) {
			t.Fatal("decline after approve mutated the store")
		}
		if got := must(h.Proposal(t.Context(), prop.ID))(t); got.State != Approved || got.Made != 1 {
			t.Fatalf("after refused decline: got %+v, want Approved with 1 made", got.ProposalLine)
		}
	})
}

// asking is one request of the walk below: what it can cost at most, what the service charges for it whatever
// becomes of the answer, and what the answer is.
type asking struct {
	message      int
	most, charge int64
	at           time.Time
	reply        aidesk.Answer
	err          error
	// over says that nobody waits for it any more, and takenBack that the person took the consent back.
	over, takenBack bool
	arrive          chan struct{}
	done            chan error
}

// walk is a household with some questions and the requests that were made for them.
type walk struct {
	*home
	seen   map[string]int
	random *chance
	limit  int64
	// asked are the requests that were made, and coming those whose answer is not here yet.
	asked, coming []*asking
	// booked is what the record has to say.
	booked int64
	// data is the version of the household's data, and shown the one that was looked at for each question.
	data  int
	shown []int
	stamp []kernel.Stamp
	state []string
	next  chan *asking
	begun chan struct{}
}

func (w *walk) id(m int) string           { return fmt.Sprintf("q%d-a", m) }
func (w *walk) conversation(m int) string { return fmt.Sprintf("c%d", m) }

func (w *walk) open() (requests []*asking, most int64) {
	for _, a := range w.asked {
		if !a.over {
			requests, most = append(requests, a), most+a.most
		}
	}
	return requests, most
}

// give books a request that nobody waits for any more at its most.
func (w *walk) give(a *asking) { a.over, w.booked = true, w.booked+a.most }

// send tries to make a request, and checks that it is made exactly when the specification makes one.
func (w *walk) send(t *testing.T, m int) {
	t.Helper()
	c := must(w.service.Connection(t.Context()))(t)
	p := must(ask(t.Context(), w.API.(service), func(b *books) (prepared, error) {
		return w.API.(service).prepare(b, c, w.id(m), Totals)
	}))(t)
	a := &asking{message: m, most: p.atMost, at: w.Clock.Now(), arrive: make(chan struct{}), done: make(chan error, 1)}
	switch w.random.under(5) {
	case 0:
		a.err = aidesk.ErrOffline // it reached nobody, so nothing is charged
	case 1:
		a.err, a.charge = aidesk.ErrStopped, 1+w.random.under(a.most)
	case 2:
		a.err, a.charge = errors.New("the answer makes no sense"), 1+w.random.under(a.most)
	default:
		a.reply = aidesk.Answer{Text: "Because.", Counted: true, In: 1 + w.random.under(500), Out: 1 + w.random.under(longestAnswer)}
		a.charge = a.reply.In*100 + a.reply.Out*1000
	}
	open, most := w.open()
	waiting := slices.ContainsFunc(open, func(o *asking) bool { return o.message == m && w.Clock.Now().Sub(o.at) <= aibudget.OpenFor })
	before := w.Store.Dump()
	w.next <- a
	go func() {
		_, err := w.Send(t.Context(), Sending{MessageID: w.id(m), Share: Totals, Stamp: w.stamp[m]}, nil)
		a.done <- err
	}()
	var err error
	sent := false
	select {
	case <-w.begun:
		sent = true
	case err = <-a.done:
		<-w.next
	}
	switch {
	case waiting:
		isError(t, err, kernel.ErrConflict)
		w.seen["on its way"]++
	case w.booked+most+a.most > w.limit:
		if codeOf(err) == nil {
			t.Fatalf("%v over the limit", err)
		}
		w.seen["over the limit"]++
	case w.shown[m] != w.data:
		isError(t, err, kernel.ErrConflict)
		w.seen["not as shown"]++
	case !sent:
		t.Fatalf("not sent: %v", err)
	default:
		for _, o := range open {
			if w.Clock.Now().Sub(o.at) > aibudget.OpenFor {
				w.give(o)
				w.seen["given up"]++
				if o.message == m {
					w.seen["asked again"]++
				}
			}
		}
		w.asked, w.coming = append(w.asked, a), append(w.coming, a)
		w.seen["sent"]++
		return
	}
	if sent || !reflect.DeepEqual(before, w.Store.Dump()) {
		t.Fatal("what was refused changed something")
	}
}

// receive lets an answer arrive.
func (w *walk) receive(t *testing.T, i int) {
	t.Helper()
	a := w.coming[i]
	w.coming = slices.Delete(w.coming, i, i+1)
	before := w.Store.Dump()
	close(a.arrive)
	err := <-a.done
	switch {
	case a.over:
		if !errors.Is(err, kernel.ErrConflict) && !errors.Is(err, kernel.ErrNotFound) {
			t.Fatalf("an answer that came too late: %v", err)
		}
		if !reflect.DeepEqual(before, w.Store.Dump()) {
			t.Fatal("an answer that came too late changed something")
		}
		w.seen["too late"]++
		return
	case err != nil:
		t.Fatal(err)
	case a.reply.Counted:
		w.booked += a.charge
	case !errors.Is(a.err, aidesk.ErrOffline):
		w.booked += a.most
	}
	a.over = true
	want := map[bool]MessageState{true: Done, false: Failed}[a.err == nil]
	if a.takenBack || errors.Is(a.err, aidesk.ErrStopped) {
		want = Stopped
	}
	if got := w.message(t, w.conversation(a.message), w.id(a.message)); got.State != want {
		t.Fatalf("the message is %q, want %q", got.State, want)
	}
	if want == Done {
		w.state[a.message] = "answered"
	}
	w.seen[string(want)]++
}

// The actions of formal/assistant/Sending.tla: Look, Change, Send, Receive and Leaves, with requests that end,
// fail, are stopped, are given up on or come too late, and questions that are asked again after that.
func TestSendingFollowsTheSpecification(t *testing.T) {
	random := chance(393)
	seen := map[string]int{}
	for range 60 {
		w := &walk{home: household(t), seen: seen, random: &random, limit: 60e6, data: 1, shown: make([]int, 4),
			stamp: make([]kernel.Stamp, 4), state: make([]string, 4), next: make(chan *asking, 1), begun: make(chan struct{})}
		w.set(t, func(s *settings.Settings) { s.AISpendCapUSD = 0.06 })
		over := t.Context().Done()
		w.service.answer = func(context.Context, aidesk.Talk, func(string)) (aidesk.Answer, error) {
			a := <-w.next
			w.begun <- struct{}{}
			select {
			case <-a.arrive:
			case <-over: // the test ended half way
			}
			return a.reply, a.err
		}
		for m := range w.state {
			w.put(t, w.conversation(m), fmt.Sprintf("q%d", m), unknownQuestion)
		}
		for step := range 40 {
			m := int(random.under(int64(len(w.state))))
			there := w.state[m] == ""
			switch random.under(10) {
			case 0, 1, 2: // Look, and Send
				if !there {
					continue
				}
				if random.under(3) > 0 || w.stamp[m] == "" {
					w.stamp[m], w.shown[m] = must(w.Preview(t.Context(), w.id(m), Totals))(t).Stamp, w.data
				}
				w.send(t, m)
			case 3: // Send what was looked at before
				if there && w.stamp[m] != "" {
					w.send(t, m)
				}
			case 4, 5, 6: // Receive
				if len(w.coming) > 0 {
					w.receive(t, int(random.under(int64(len(w.coming)))))
				}
			case 7: // Change
				w.do(t, func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Transactions, pay(fmt.Sprint("new", step), day(3, 10), "Baker", "food", -100000))
				})
				w.data++
			case 8: // a quarter of an hour goes by, after which Send gives up on a request
				w.Clock.Set(w.Clock.Now().Add(aibudget.OpenFor + time.Minute))
				clear(w.stamp)
			case 9: // Leaves, or the consent is taken back
				open, _ := w.open()
				at := slices.IndexFunc(open, func(a *asking) bool { return a.message == m })
				if at < 0 && len(open) > 0 {
					at = int(random.under(int64(len(open))))
					m = open[at].message
					there = w.state[m] == ""
				}
				if !there {
					continue
				}
				if at >= 0 && random.under(2) == 0 {
					must(w.Allow(t.Context(), w.conversation(m), Nothing))(t)
					open[at].takenBack = true
					break
				}
				if at < 0 && random.under(3) > 0 {
					continue
				}
				must(w.Remove(t.Context(), w.conversation(m)))(t)
				w.state[m] = "removed"
				if at >= 0 {
					w.give(open[at])
					seen["removed"]++
				}
			}
			w.holds(t)
		}
		for len(w.coming) > 0 {
			w.receive(t, 0)
			w.holds(t)
		}
	}
	often(t, seen, "sent", "on its way", "over the limit", "not as shown", "given up", "asked again", "too late", "removed",
		string(Done), string(Failed), string(Stopped))
}

// holds checks that the record is as the specification has it, and its promises: WithinLimit,
// NothingForgotten and BookedOnce. That nothing leaves which nobody looked at is checked with each request.
func (w *walk) holds(t *testing.T) {
	t.Helper()
	open, most := w.open()
	charged := int64(0)
	for _, a := range w.asked {
		charged += a.charge
	}
	got := w.spending(t)
	if got.Booked != w.booked || got.Open != most {
		t.Fatalf("the record says %d and %d on the way, want %d and %d", got.Booked, got.Open, w.booked, most)
	}
	if charged > w.limit || got.Booked+got.Open > w.limit || len(open) == 0 && got.Booked < charged {
		t.Fatalf("a promise is broken: charged %d, booked %d, on the way %d, limit %d", charged, got.Booked, got.Open, w.limit)
	}
}
