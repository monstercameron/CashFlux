// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"encoding/binary"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func checkIntegrityClean(t *testing.T, h *Host) {
	t.Helper()
	books, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (integrity.Input, error) {
		return kernelread.Books(r, h.Kernel.Today())
	})
	if err != nil {
		t.Fatal(err)
	}
	if findings := integrity.Run(books); len(findings) != 0 {
		t.Fatalf("integrity findings: %v", findings)
	}
}

func dumpDatasetJSON(t *testing.T, app *appstate.App) []byte {
	t.Helper()
	tables := slices.Clone(store.RecordTables())
	slices.Sort(tables)
	var buf bytes.Buffer
	var lenBuf [8]byte
	writeBytes := func(b []byte) {
		binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(b)))
		buf.Write(lenBuf[:])
		buf.Write(b)
	}
	for _, table := range tables {
		if table == "audit_log" {
			continue
		}
		rows, _, err := app.Store().ListRecords(t.Context(), table)
		if err != nil {
			t.Fatalf("ListRecords(%s): %v", table, err)
		}
		writeBytes([]byte(table))
		binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(rows)))
		buf.Write(lenBuf[:])
		for _, r := range rows {
			writeBytes([]byte(r.ID))
			writeBytes(r.Data)
		}
	}
	return buf.Bytes()
}

func TestEndTransferOnBookedDebtPayment(t *testing.T) {
	ctx := t.Context()
	due := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	booking := bills.BookingID("rec-loan", due)
	outID := transfer.RowID(booking, "out")
	inID := transfer.RowID(booking, "in")

	for _, side := range []struct {
		name, targetID string
	}{
		{"end from out", outID},
		{"end from in", inID},
	} {
		t.Run(side.name, func(t *testing.T) {
			app, err := appstate.New(io.Discard, false)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
			app.SetClock(func() time.Time { return now })
			h, err := New(app, Options{})
			if err != nil {
				t.Fatal(err)
			}
			_, err = h.Kernel.Do(ctx, kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				checking := domain.Account{
					ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
					Currency: "USD", OpeningBalance: money.New(5000_00, "USD"),
				}
				savings := domain.Account{
					ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings,
					Currency: "USD", OpeningBalance: money.New(2000_00, "USD"),
				}
				loan := domain.Account{
					ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
					Currency: "USD", OpeningBalance: money.New(-10000_00, "USD"),
					DueDayOfMonth: 15, MinPayment: money.New(400_00, "USD"),
				}
				rec := domain.Recurring{
					ID: "rec-loan", Label: "Car loan", AccountID: "checking",
					Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceMonthly,
					NextDue: due, Autopost: true,
				}
				for _, a := range []domain.Account{checking, savings, loan} {
					if err := kernel.Create(tx, kernel.Accounts, a); err != nil {
						return err
					}
				}
				return kernel.Create(tx, kernel.Recurring, rec)
			}})
			if err != nil {
				t.Fatal(err)
			}

			paid, err := h.Recurring.Pay(ctx, recurring.Payment{ID: "rec-loan", Due: due})
			if err != nil {
				t.Fatal(err)
			}
			if paid.Already {
				t.Fatal("expected fresh payment")
			}
			checkIntegrityClean(t, h)
			beforeSplit := dumpDatasetJSON(t, app)

			refs, err := h.Transactions.Refs(ctx, []string{side.targetID})
			if err != nil || len(refs) != 1 {
				t.Fatalf("Refs(%s): %v len=%d", side.targetID, err, len(refs))
			}
			splitReceipt, err := h.Transactions.EndTransfer(ctx, refs[0])
			if err != nil {
				t.Fatal(err)
			}
			checkIntegrityClean(t, h)

			// Bills, recurring, planning and debt agree the due date is settled once with the out leg.
			book, err := kernel.Query(ctx, h.Kernel, func(r kernel.Reader) (dues.Book, error) {
				return dues.Read(r, h.Kernel.Now())
			})
			if err != nil {
				t.Fatal(err)
			}
			between, err := book.Between(time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, time.March, 31, 0, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			matched := 0
			for _, d := range between {
				if d.ItemID == "rec-loan" && d.Day.Equal(due) {
					matched++
					if d.State != dues.Settled || d.TransactionID != outID || d.Paid == nil || *d.Paid != money.New(-400_00, "USD") {
						t.Fatalf("unexpected due row after EndTransfer: %+v", d)
					}
				}
			}
			if matched != 1 {
				t.Fatalf("matched %d due rows for rec-loan on %s, want 1", matched, due.Format(time.DateOnly))
			}
			posted, err := h.Recurring.PostDue(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if posted.Count != 0 {
				t.Fatalf("PostDue booked %d again after EndTransfer, want 0", posted.Count)
			}
			if _, err := h.Recurring.Page(ctx, recurring.View{}); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Planning.Cash(ctx, 60); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Debt.Page(ctx, debt.View{}); err != nil {
				t.Fatal(err)
			}

			// Re-pairing the split -out row with another account into a new transfer group stays clean.
			outRefs, err := h.Transactions.Refs(ctx, []string{outID})
			if err != nil || len(outRefs) != 1 {
				t.Fatalf("Refs(%s): %v len=%d", outID, err, len(outRefs))
			}
			pairReceipt, err := h.Transactions.MakeTransfer(ctx, transactions.Pairing{
				Transaction: outRefs[0], NewID: "repaired-in", AccountID: "savings",
			})
			if err != nil {
				t.Fatal(err)
			}
			checkIntegrityClean(t, h)

			if _, err := h.Kernel.Undo(ctx, pairReceipt); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Kernel.Undo(ctx, splitReceipt); err != nil {
				t.Fatal(err)
			}
			afterUndo := dumpDatasetJSON(t, app)
			if !bytes.Equal(beforeSplit, afterUndo) {
				t.Fatal("Undo of EndTransfer did not restore household byte-for-byte")
			}
			checkIntegrityClean(t, h)
		})
	}
}

// TestEndTransferOnSampleMortgageBooking reproduces seed 2026122304 on the sample household (#892):
// PostDue books rec-mortgage as a transfer, and EndTransfer on its -in side must not raise paid-twice.
func TestEndTransferOnSampleMortgageBooking(t *testing.T) {
	ctx := t.Context()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	sampleDay := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	if err := app.Store().Load(store.SampleDatasetAt(sampleDay)); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2028, time.February, 8, 12, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return now })
	h, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Recurring.PostDue(ctx); err != nil {
		t.Fatal(err)
	}
	due := time.Date(2027, time.July, 1, 0, 0, 0, 0, time.UTC)
	inID := transfer.RowID(bills.BookingID("rec-mortgage", due), "in")
	refs, err := h.Transactions.Refs(ctx, []string{inID})
	if err != nil || len(refs) != 1 {
		t.Fatalf("Refs(%s): %v len=%d", inID, err, len(refs))
	}
	before := dumpDatasetJSON(t, app)
	receipt, err := h.Transactions.EndTransfer(ctx, refs[0])
	if err != nil {
		t.Fatal(err)
	}
	checkIntegrityClean(t, h)

	posted, err := h.Recurring.PostDue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if posted.Count != 0 {
		t.Fatalf("PostDue booked %d again after EndTransfer, want 0", posted.Count)
	}
	if _, err := h.Kernel.Undo(ctx, receipt); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, dumpDatasetJSON(t, app)) {
		t.Fatal("Undo of EndTransfer did not restore sample household byte-for-byte")
	}
}
