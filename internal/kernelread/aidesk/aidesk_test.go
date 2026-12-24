// SPDX-License-Identifier: MIT

package aidesk

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
)

const cent = aicost.PerCent

// worker answers as it is told, and keeps what it got.
type worker struct {
	terms  Terms
	reply  Reply
	fails  error
	got    []Job
	during func()
}

func (w *worker) Terms(context.Context, Job) (Terms, error) { return w.terms, nil }

func (w *worker) Send(_ context.Context, job Job) (Reply, error) {
	w.got = append(w.got, job)
	if w.during != nil {
		w.during()
	}
	return w.reply, w.fails
}

func limited(t *testing.T, dollars float64) (*kerneltest.Fixture, *worker, *Desk) { // float: how the settings keep it
	t.Helper()
	f := kerneltest.New(t)
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.limit", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		s, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		s.AISpendCapUSD = dollars
		return kernel.PutSettings(tx, s)
	}})
	if err != nil {
		t.Fatal(err)
	}
	w := &worker{terms: Terms{To: "one", Service: "One", AtMost: 5 * cent, Priced: true}, reply: Reply{Picks: map[int]string{1: "Food"}, Reached: true, Tokens: 10, Cost: 2 * cent}}
	return f, w, New(f.Kernel, w)
}

func spending(t *testing.T, f *kerneltest.Fixture) aibudget.Spending {
	t.Helper()
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (aibudget.Spending, error) { return aibudget.Read(r, f.Kernel.Now()) })
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func picking(t *testing.T) Job {
	t.Helper()
	job, err := PickCategories([]string{"ZORP", "BAKER"}, []string{"Food", "Fun"})
	if err != nil {
		t.Fatal(err)
	}
	job.For = "test"
	return job
}

// A job goes to the service that was agreed to and to no other, and what it cost is booked.
func TestDo(t *testing.T) {
	f, w, desk := limited(t, 0.10)
	job := picking(t)
	job.To = aiprovider.Service("another")
	terms, err := desk.Terms(t.Context(), job)
	if err != nil || terms.Blocked != "" || len(w.got) != 0 {
		t.Fatalf("got %+v, %v", terms, err)
	}
	w.during = func() {
		if s := spending(t, f); s.Open != 5*cent {
			t.Errorf("kept free while it is on its way: %+v", s)
		}
		// Two cannot both have the last of the limit.
		w.terms.AtMost = 6 * cent
		if second, err := desk.Terms(t.Context(), job); err != nil || second.Blocked != BlockedCost {
			t.Errorf("a second one: %+v, %v", second, err)
		}
	}
	got, err := desk.Do(t.Context(), job, terms)
	if err != nil || !maps.Equal(got.Picks, map[int]string{1: "Food"}) || len(w.got) != 1 || w.got[0].To != "one" {
		t.Errorf("got %+v, %v, sent %+v", got, err, w.got)
	}
	if s := spending(t, f); s.Booked != 2*cent || s.Open != 0 {
		t.Errorf("booked %+v", s)
	}
}

func TestWhatIsNotSent(t *testing.T) {
	refused := func(err error, want Blocked) {
		t.Helper()
		var r *Refused
		if !errors.As(err, &r) || r.Blocked != want {
			t.Errorf("got %v, want %s", err, want)
		}
	}
	f, w, desk := limited(t, 0.04)
	job := picking(t)
	terms, err := desk.Terms(t.Context(), job)
	if err != nil || terms.Blocked != BlockedCost {
		t.Errorf("got %+v, %v", terms, err)
	}
	_, err = desk.Do(t.Context(), job, terms)
	refused(err, BlockedCost)
	// The limit is asked again, whatever the terms said before.
	_, err = desk.Do(t.Context(), job, w.terms)
	refused(err, BlockedCost)
	w.terms.Priced = false
	_, err = desk.Do(t.Context(), job, w.terms)
	refused(err, BlockedPrice)
	if s := spending(t, f); len(w.got) != 0 || s.Booked != 0 || s.Open != 0 {
		t.Errorf("sent %d, %+v", len(w.got), s)
	}
	none := New(f.Kernel, nil)
	if terms, err = none.Terms(t.Context(), job); err != nil || terms.Blocked != BlockedKey {
		t.Errorf("without a service: %+v, %v", terms, err)
	}
	_, err = none.Do(t.Context(), job, Terms{})
	refused(err, BlockedKey)
}

// Whoever stops waiting pays for what the service may have done, and nobody pays for what it did not do.
func TestWhatAFailureCosts(t *testing.T) {
	for name, c := range map[string]struct {
		fails   error
		reached bool
		booked  int64
	}{
		"no connection": {ErrOffline, false, 0},
		"it broke off":  {errors.New("broken"), true, 5 * cent},
	} {
		f, w, desk := limited(t, 0)
		w.fails, w.reply = c.fails, Reply{Reached: c.reached}
		ctx, stop := context.WithCancel(t.Context())
		w.during = stop
		if _, err := desk.Do(ctx, picking(t), w.terms); !errors.Is(err, c.fails) || !errors.Is(err, ErrService) {
			t.Errorf("%s: %v", name, err)
		}
		if s := spending(t, f); s.Booked != c.booked || s.Open != 0 {
			t.Errorf("%s: %+v", name, s)
		}
	}
	if !Free(fmt.Errorf("why: %w", ErrCredit)) || Free(ErrBusy) || Free(ErrAnswer) {
		t.Error("what is free")
	}
}

// Whatever answers, only categories of the list get any further, and only for the lines there are.
func TestResults(t *testing.T) {
	job := picking(t)
	for name, c := range map[string]struct {
		reply Reply
		want  map[int]string // nil when it cannot be used
	}{
		"in words":             {Reply{Text: `{"items":[{"i":0,"category":""},{"i":1,"category":"Fun"}]}`}, map[int]string{1: "Fun"}},
		"by place":             {Reply{Picks: map[int]string{0: "Food"}}, map[int]string{0: "Food"}},
		"sure of none":         {Reply{Picks: map[int]string{}}, map[int]string{}},
		"no such line":         {Reply{Picks: map[int]string{2: "Food"}}, nil},
		"no such category":     {Reply{Picks: map[int]string{0: "Travel"}}, nil},
		"another, in words":    {Reply{Text: `{"items":[{"i":0,"category":"Travel"}]}`}, nil},
		"something else to it": {Reply{Text: "Sure! Here you go."}, nil},
	} {
		got, err := job.result(c.reply)
		if c.want == nil && !errors.Is(err, ErrAnswer) || c.want != nil && (err != nil || !maps.Equal(got.Picks, c.want)) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	file := ReadFile("a.pdf", "application/pdf", []byte("%PDF"), []string{"Food"}, time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC))
	if len(file.Schema) == 0 || file.Instruction == "" || file.Texts != "Today is 2026-12-03." {
		t.Errorf("the job is %+v", file)
	}
	got, err := file.result(Reply{Text: `{"kind":"receipt","shop":"Baker","day":"","total":"2.00","currency":"USD","accounts":[],"rows":[]}`})
	if err != nil || !got.Document.Receipt || got.Document.Shop != "Baker" {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err = file.result(Reply{Text: "{}"}); !errors.Is(err, ErrAnswer) {
		t.Errorf("an empty answer: %v", err)
	}
}

func TestConnectionTo(t *testing.T) {
	c := Connection{State: Ready, Address: "https://ai.example/v1"}
	if c.To() != aiprovider.ServiceAt(c.Address, false) {
		t.Error("it is another one")
	}
	if c.State = Off; c.To() != "" {
		t.Error("it is off")
	}
}
