// SPDX-License-Identifier: MIT

package aibudget

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func doTx(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx) error) error {
	t.Helper()
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "aibudget.test", Needs: kernel.EditOwn, Plan: plan})
	return err
}

func readSpending(t *testing.T, f *kerneltest.Fixture) Spending {
	t.Helper()
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (Spending, error) {
		return Read(r, f.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func setCap(t *testing.T, f *kerneltest.Fixture, dollars float64) { // float: settings.AISpendCapUSD
	t.Helper()
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		s, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		s.AISpendCapUSD = dollars
		return kernel.PutSettings(tx, s)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBillionthsAndAllows(t *testing.T) {
	if got, err := Billionths(0.05); err != nil || got != 50_000_000 {
		t.Fatalf("Billionths(0.05) = %d, %v", got, err)
	}
	if _, err := Billionths(math.NaN()); err == nil {
		t.Fatal("Billionths(NaN) succeeded")
	}

	// Without a limit, every request fits even without a known price.
	unbounded := Spending{Booked: 10_000_000, Open: 5_000_000}
	if unbounded.Reached() || unbounded.Left() != nil || unbounded.Allows(999_000_000, false) != Fits {
		t.Fatalf("unbounded = %+v", unbounded)
	}

	limit := int64(100_000_000) // $0.10
	sp := Spending{Booked: 40_000_000, Open: 30_000_000, Limit: &limit}
	if sp.Reached() {
		t.Fatal("reported reached before limit")
	}
	if left := sp.Left(); left == nil || *left != money.New(3, aicost.Currency) {
		t.Fatalf("Left() = %v, want $0.03", left)
	}
	if got := sp.Allows(30_000_000, true); got != Fits {
		t.Fatalf("Allows(30M, true) = %s, want fits", got)
	}
	if got := sp.Allows(30_000_001, true); got != TooMuch {
		t.Fatalf("Allows(30M+1, true) = %s, want tooMuch", got)
	}
	if got := sp.Allows(1, false); got != NoPrice {
		t.Fatalf("Allows(1, false) = %s, want noPrice", got)
	}
	reached := Spending{Booked: limit, Limit: &limit}
	if !reached.Reached() || reached.Allows(0, true) != Reached {
		t.Fatalf("reached = %+v", reached)
	}
	ref := &Refusal{Verdict: TooMuch, Spending: sp}
	if !strings.Contains(ref.Error(), string(TooMuch)) {
		t.Fatalf("Refusal.Error() = %q", ref.Error())
	}
}

func TestBeginEndSharedLimitAndOutcomes(t *testing.T) {
	f := kerneltest.New(t)
	setCap(t, f, 0.10) // $0.10 = 100_000_000 billionths

	// Invalid requests are rejected without writing anything.
	for _, bad := range []Request{
		{ID: "", Feature: "import", AtMost: 10, Priced: true},
		{ID: "r1", Feature: "", AtMost: 10, Priced: true},
		{ID: "r1", Feature: "import", AtMost: -1, Priced: true},
	} {
		if err := doTx(t, f, func(tx *kernel.Tx) error { return Begin(tx, bad) }); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatalf("Begin(%+v) = %v, want ErrInvalid", bad, err)
		}
	}

	// Unrelated value keys and closed/nil conversation requests are ignored, while open conversation
	// requests share the same limit with Begin/End requests.
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		if err := kernel.SetValue(tx, kernel.Values, "cashflux:unrelated", "1"); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Conversations, domain.Conversation{
			ID: "c1",
			Messages: []domain.ChatMessage{
				{ID: "m0", Role: "user", Text: "hi"},
				{ID: "m1", Role: "assistant", Request: &domain.AIRequest{Open: false, AtMost: 99_000_000, Priced: true}},
				{ID: "m2", Role: "assistant", Request: &domain.AIRequest{Open: true, AtMost: 40_000_000, Priced: true}},
			},
		})
	}); err != nil {
		t.Fatal(err)
	}

	// Reserve $0.05 for an import — fits alongside the $0.04 conversation request ($0.09 <= $0.10).
	req := Request{ID: "imp-1", Feature: "import", AtMost: 50_000_000, Priced: true}
	if err := doTx(t, f, func(tx *kernel.Tx) error { return Begin(tx, req) }); err != nil {
		t.Fatal(err)
	}
	if sp := readSpending(t, f); sp.Booked != 0 || sp.Open != 90_000_000 {
		t.Fatalf("after Begin: %+v", sp)
	}

	// Duplicate ID is refused with ErrConflict.
	if err := doTx(t, f, func(tx *kernel.Tx) error { return Begin(tx, req) }); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("duplicate Begin = %v, want ErrConflict", err)
	}

	// Another request exceeding the remaining $0.01 is refused with *Refusal (TooMuch).
	err := doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "rcpt-1", Feature: "receipt", AtMost: 20_000_000, Priced: true})
	})
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Verdict != TooMuch || ref.Spending.Open != 90_000_000 {
		t.Fatalf("over-limit Begin = %v, want *Refusal(TooMuch)", err)
	}

	// An unpriced request under a limit is refused with *Refusal (NoPrice).
	err = doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "rcpt-unpriced", Feature: "receipt", AtMost: 0, Priced: false})
	})
	if !errors.As(err, &ref) || ref.Verdict != NoPrice {
		t.Fatalf("unpriced Begin = %v, want *Refusal(NoPrice)", err)
	}

	// Ending with Reached: false frees the reservation and books nothing.
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return End(tx, "imp-1", Outcome{Reached: false, Tokens: 100, Cost: 10_000_000})
	}); err != nil {
		t.Fatal(err)
	}
	if sp := readSpending(t, f); sp.Booked != 0 || sp.Open != 40_000_000 {
		t.Fatalf("after unreached End: %+v", sp)
	}
	// Ending again returns ErrBooked.
	if err := doTx(t, f, func(tx *kernel.Tx) error { return End(tx, "imp-1", Outcome{Reached: true}) }); !errors.Is(err, ErrBooked) {
		t.Fatalf("second End = %v, want ErrBooked", err)
	}

	// Counted outcome books the actual Cost.
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "imp-2", Feature: "import", AtMost: 50_000_000, Priced: true})
	}); err != nil {
		t.Fatal(err)
	}
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return End(tx, "imp-2", Outcome{Reached: true, Tokens: 250, Cost: 12_000_000})
	}); err != nil {
		t.Fatal(err)
	}
	if sp := readSpending(t, f); sp.Booked != 12_000_000 || sp.Open != 40_000_000 {
		t.Fatalf("after counted End: %+v", sp)
	}

	// Uncounted outcome (Tokens == 0) books AtMost instead of Cost.
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "rcpt-2", Feature: "receipt", AtMost: 30_000_000, Priced: true})
	}); err != nil {
		t.Fatal(err)
	}
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return End(tx, "rcpt-2", Outcome{Reached: true, Tokens: 0, Cost: 1_000_000})
	}); err != nil {
		t.Fatal(err)
	}
	if sp := readSpending(t, f); sp.Booked != 42_000_000 || sp.Open != 40_000_000 {
		t.Fatalf("after uncounted End: %+v", sp)
	}
}

func TestBeginSettlesExpiredRequestsAndTrimsOldMonths(t *testing.T) {
	f := kerneltest.New(t)
	setCap(t, f, 0.20)

	// Book an entry 14 months ago — Book should trim buckets older than 12 months.
	old := f.Now().AddDate(0, -14, 0)
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		s, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		l := aispend.NewLedger(s.AISpend)
		l.Record(aispend.Entry{Feature: "import", At: old, Tokens: 50, HasCost: true, CostUSD: 0.05}) // float: spend record
		s.AISpend = l.Buckets()
		return kernel.PutSettings(tx, s)
	}); err != nil {
		t.Fatal(err)
	}

	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "stale", Feature: "import", AtMost: 25_000_000, Priced: true})
	}); err != nil {
		t.Fatal(err)
	}
	// Within OpenFor: a second Begin does NOT settle "stale".
	f.Clock.Set(f.Now().Add(OpenFor))
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "fresh", Feature: "receipt", AtMost: 10_000_000, Priced: true})
	}); err != nil {
		t.Fatal(err)
	}
	if sp := readSpending(t, f); sp.Booked != 0 || sp.Open != 35_000_000 {
		t.Fatalf("at OpenFor boundary: %+v", sp)
	}

	// Past OpenFor: Begin settles "stale" at AtMost while keeping "fresh" open, and trims the 14-month-old bucket.
	f.Clock.Set(f.Now().Add(time.Minute))
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "after", Feature: "import", AtMost: 15_000_000, Priced: true})
	}); err != nil {
		t.Fatal(err)
	}
	if sp := readSpending(t, f); sp.Booked != 25_000_000 || sp.Open != 25_000_000 {
		t.Fatalf("after settle: %+v", sp)
	}
	// Late End for the settled request returns ErrBooked and changes nothing.
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return End(tx, "stale", Outcome{Reached: true, Tokens: 10, Cost: 1_000_000})
	}); !errors.Is(err, ErrBooked) {
		t.Fatalf("End(stale) = %v, want ErrBooked", err)
	}
	if sp := readSpending(t, f); sp.Booked != 25_000_000 || sp.Open != 25_000_000 {
		t.Fatalf("late End changed spending: %+v", sp)
	}

	// Verify old bucket was trimmed.
	buckets, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]aispend.Bucket, error) {
		s, err := kernel.Settings(r)
		return s.AISpend, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(buckets) != 1 {
		t.Fatalf("expected 1 spend bucket after trim, got %d: %+v", len(buckets), buckets)
	}
}

func TestMonthRolloverAndPriceUnknown(t *testing.T) {
	f := kerneltest.New(t)
	setCap(t, f, 0.10)
	dec31 := time.Date(2026, time.December, 31, 23, 55, 0, 0, time.UTC)
	jan1 := time.Date(2027, time.January, 1, 0, 5, 0, 0, time.UTC)
	f.Clock.Set(dec31)

	// Start a request on Dec 31 and a stale conversation request on Dec 31.
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		if err := Begin(tx, Request{ID: "dec-req", Feature: "other", AtMost: 40_000_000, Priced: true}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Conversations, domain.Conversation{
			ID: "c-dec",
			Messages: []domain.ChatMessage{
				{ID: "m1", Role: "assistant", Request: &domain.AIRequest{At: dec31, Open: true, AtMost: 30_000_000, Priced: true}},
			},
		})
	}); err != nil {
		t.Fatal(err)
	}
	if sp := readSpending(t, f); sp.Open != 70_000_000 {
		t.Fatalf("December open = %d, want 70M", sp.Open)
	}

	// After midnight into January, December's open requests do not block January's limit.
	f.Clock.Set(jan1)
	if sp := readSpending(t, f); sp.Open != 0 || sp.Booked != 0 {
		t.Fatalf("January spending = %+v, want 0 open and 0 booked", sp)
	}

	// Ending December's request in January books it into December, not January.
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return End(tx, "dec-req", Outcome{Reached: true, Tokens: 100, Cost: 12_000_000})
	}); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(jan1)
	if sp := readSpending(t, f); sp.Booked != 0 {
		t.Fatalf("January booked after December End = %d, want 0", sp.Booked)
	}
	f.Clock.Set(dec31)
	if sp := readSpending(t, f); sp.Booked != 12_000_000 {
		t.Fatalf("December booked after End = %d, want 12M", sp.Booked)
	}

	// Past OpenFor in January, Begin settles December's stale conversation request into December.
	f.Clock.Set(dec31.Add(OpenFor + time.Minute))
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "jan-unknown", Feature: "other", AtMost: 10_000_000, Priced: true})
	}); err != nil {
		t.Fatal(err)
	}
	// Ending with PriceUnknown marks the call unpriced instead of $0.00.
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return End(tx, "jan-unknown", Outcome{Reached: true, Tokens: 200, PriceUnknown: true})
	}); err != nil {
		t.Fatal(err)
	}
	janSP := readSpending(t, f)
	if janSP.Booked != 0 || janSP.Unknown != 1 {
		t.Fatalf("January after PriceUnknown End = %+v, want Booked=0 Unknown=1", janSP)
	}
	decSP, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (Spending, error) {
		return Read(r, dec31)
	})
	if err != nil {
		t.Fatal(err)
	}
	if decSP.Booked != 42_000_000 || decSP.Open != 0 {
		t.Fatalf("December after settling conversation = %+v, want Booked=42M Open=0", decSP)
	}
}

func TestAnOpenRequestThatCannotBeReadClosesNoPage(t *testing.T) {
	f := kerneltest.New(t)
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, keyOpen+"bad", "{not-json")
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (Spending, error) {
		return Read(r, f.Now())
	}); err != nil {
		t.Fatalf("one request that nobody can read: %v", err)
	}
}

var errBoom = errors.New("storage failed")

type failDisk struct {
	kernel.Storage
	left   int
	failed bool
}

func (d *failDisk) step() error {
	if d.left == 0 {
		d.failed = true
		return errBoom
	}
	d.left--
	return nil
}

func (d *failDisk) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if err := d.step(); err != nil {
		return nil, err
	}
	return d.Storage.List(ctx, at, table)
}

func (d *failDisk) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	if table == "members" {
		return d.Storage.Get(ctx, at, table, id)
	}
	if err := d.step(); err != nil {
		return nil, err
	}
	return d.Storage.Get(ctx, at, table, id)
}

func TestErrorsAndStorageFailures(t *testing.T) {
	if got := (&Refusal{Verdict: Reached}).Error(); !strings.Contains(got, string(Reached)) {
		t.Fatalf("Refusal.Error() = %q", got)
	}
	if _, err := Billionths(math.NaN()); err == nil {
		t.Fatal("Billionths(NaN) succeeded")
	}

	// Begin when monthly limit is already reached returns *Refusal(Reached).
	f := kerneltest.New(t)
	setCap(t, f, 0.05)
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return Book(tx, "import", 10, 50_000_000, true)
	}); err != nil {
		t.Fatal(err)
	}
	var ref *Refusal
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "after-cap", Feature: "import", AtMost: 1, Priced: true})
	}); !errors.As(err, &ref) || ref.Verdict != Reached {
		t.Fatalf("Begin at cap = %v, want *Refusal(Reached)", err)
	}

	// Storage read failures propagate cleanly in Read, Begin, End, and Book.
	d := &failDisk{left: -1}
	f2 := kerneltest.New(t, func(c *kernel.Config) { d.Storage, c.Storage = c.Storage, d })
	setCap(t, f2, 1.00)
	if err := doTx(t, f2, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "stale", Feature: "import", AtMost: 10_000_000, Priced: true})
	}); err != nil {
		t.Fatal(err)
	}
	f2.Clock.Set(f2.Now().Add(OpenFor + time.Minute))

	for _, tc := range []struct {
		name string
		op   func() error
	}{
		{"read", func() error {
			_, err := kernel.Query(t.Context(), f2.Kernel, func(r kernel.Reader) (Spending, error) { return Read(r, f2.Now()) })
			return err
		}},
		{"begin", func() error {
			return doTx(t, f2, func(tx *kernel.Tx) error {
				return Begin(tx, Request{ID: "next", Feature: "import", AtMost: 10_000_000, Priced: true})
			})
		}},
		{"end", func() error {
			return doTx(t, f2, func(tx *kernel.Tx) error {
				return End(tx, "next", Outcome{Reached: true, Tokens: 5, Cost: 5_000_000})
			})
		}},
		{"book", func() error {
			return doTx(t, f2, func(tx *kernel.Tx) error {
				return Book(tx, "import", 5, 5_000_000, true)
			})
		}},
	} {
		for n := 0; ; n++ {
			d.left, d.failed = n, false
			err := tc.op()
			d.left = -1
			if !d.failed {
				if err != nil {
					t.Fatalf("%s failed without injected disk error: %v", tc.name, err)
				}
				break
			}
			if !errors.Is(err, errBoom) {
				t.Fatalf("%s at read %d: got %v, want errBoom", tc.name, n, err)
			}
		}
	}
}

// Settings takes a limit up to the largest amount, which is more billionths than can be counted.
func TestALimitTooHighToCountStopsNothing(t *testing.T) {
	f := kerneltest.New(t)
	setCap(t, f, 1e12)
	if got := readSpending(t, f); got.Allows(1_000_000_000, true) != Fits || got.Reached() {
		t.Errorf("a limit of a trillion dollars: %+v", got)
	}
}
