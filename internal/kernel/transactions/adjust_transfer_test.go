// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestSetAdjustmentTogglesBalanceCorrectionAndRestoresOnUndo(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "brokerage", Name: "Brokerage", Type: domain.TypeInvestment, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(10_000_00)},
	)
	adj := domain.Transaction{
		ID: "mkt-gain", AccountID: "brokerage", Date: day(4), Desc: "Market gain",
		CategoryID: "pay", Amount: usd(2_500_00),
	}
	kerneltest.Seed(t, f, kernel.Transactions, adj)

	before := page(t, api, transactions.View{AccountIDs: []string{"brokerage"}, Time: transactions.Time{Kind: transactions.AllDays}})
	if before.Answer.In.Amount.Amount != 2_500_00 {
		t.Fatalf("before SetAdjustment: In = %v, want 250000 USD", before.Answer.In.Amount)
	}
	det, err := api.Transaction(ctx, "mkt-gain")
	if err != nil {
		t.Fatal(err)
	}
	if !det.CanToggleAdjustment || det.Flow != transactions.In {
		t.Fatalf("before details = CanToggleAdjustment:%v Flow:%v", det.CanToggleAdjustment, det.Flow)
	}

	rec := done(t)(api.SetAdjustment(ctx, det.Ref, true))
	after := page(t, api, transactions.View{AccountIDs: []string{"brokerage"}, Time: transactions.Time{Kind: transactions.AllDays}})
	if after.Count != 0 || after.Answer.In.Amount.Amount != 0 || after.Answer.Out.Amount.Amount != 0 {
		t.Fatalf("after SetAdjustment(true): Count=%d In=%v Out=%v, want 0/0/0", after.Count, after.Answer.In.Amount, after.Answer.Out.Amount)
	}
	corr := page(t, api, transactions.View{AccountIDs: []string{"brokerage"}, Flow: transactions.Correction, Time: transactions.Time{Kind: transactions.AllDays}})
	if corr.Count != 1 || len(corr.Groups) != 1 || len(corr.Groups[0].Rows) != 1 || corr.Groups[0].Rows[0].Amount.Amount != 2_500_00 {
		t.Fatalf("after SetAdjustment(true) filtered to Correction: count=%d groups=%+v", corr.Count, corr.Groups)
	}
	det2, err := api.Transaction(ctx, "mkt-gain")
	if err != nil {
		t.Fatal(err)
	}
	if det2.Flow != transactions.Correction || !det2.CanToggleAdjustment {
		t.Fatalf("after SetAdjustment(true): Flow=%v CanToggleAdjustment=%v, want Correction/true", det2.Flow, det2.CanToggleAdjustment)
	}

	// Toggle back off turns it back into a regular transaction.
	done(t)(api.SetAdjustment(ctx, det2.Ref, false))
	det3, err := api.Transaction(ctx, "mkt-gain")
	if err != nil {
		t.Fatal(err)
	}
	if det3.Flow != transactions.In || det3.LeftOut {
		t.Fatalf("after SetAdjustment(false): Flow=%v LeftOut=%v, want In/false", det3.Flow, det3.LeftOut)
	}

	// Undo restores the initial counted state cleanly.
	rec2 := done(t)(api.SetAdjustment(ctx, det3.Ref, true))
	if _, err := f.Undo(ctx, rec2); err != nil {
		t.Fatalf("Undo SetAdjustment failed: %v", err)
	}
	_ = rec
	det4, err := api.Transaction(ctx, "mkt-gain")
	if err != nil {
		t.Fatal(err)
	}
	if det4.Flow != transactions.In {
		t.Fatalf("after Undo: Flow=%v, want In", det4.Flow)
	}
}

func TestSetAdjustmentRefusesTransfersSplitsAndReconcileAdjustments(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	recAdj := domain.Transaction{
		ID: domain.AdjustmentPrefix + "1", AccountID: "checking", Date: day(5),
		Amount: usd(50_00), ExcludeFromReports: true,
	}
	zero := domain.Transaction{ID: "zero-row", AccountID: "checking", Date: day(5), Amount: usd(0)}
	kerneltest.Seed(t, f, kernel.Transactions, recAdj, zero)

	refused(t, transactions.ProblemLinkWay)(api.SetAdjustment(ctx, refs(t, api, "in")[0], true))
	refused(t, transactions.ProblemLinkWay)(api.SetAdjustment(ctx, refs(t, api, "split")[0], true))
	refused(t, transactions.ProblemLinkWay)(api.SetAdjustment(ctx, refs(t, api, recAdj.ID)[0], false))
	refused(t, transactions.ProblemAmount)(api.SetAdjustment(ctx, refs(t, api, "zero-row")[0], true))
}

func TestBulkChangeAdjustmentAndMakeTransfers(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	// Seed two unlinked savings transfers (one already has an opposite-sign counterpart on savings,
	// one does not) and one market adjustment row.
	t1 := spent("mv-1", "Transfer to savings", "fun", day(6), 300_00)
	t1Other := domain.Transaction{ID: "mv-1-in", AccountID: "savings", Date: day(6), Desc: "From checking", Amount: usd(300_00)}
	t2 := spent("mv-2", "Transfer to savings", "fun", day(9), 450_00)
	t3 := domain.Transaction{ID: "mkt-1", AccountID: "savings", Date: day(10), Desc: "Valuation tweak", Amount: usd(120_00)}
	kerneltest.Seed(t, f, kernel.Transactions, t1, t1Other, t2, t3)

	// Form.CanTransfer is true on existing non-transfer and false on existing transfer.
	f1, err := api.Form(ctx, "mv-1", transactions.Seed{})
	if err != nil || !f1.CanTransfer {
		t.Fatalf("Form(mv-1) CanTransfer = %v, err = %v; want true", f1.CanTransfer, err)
	}
	fXfr, err := api.Form(ctx, "in", transactions.Seed{})
	if err != nil || fXfr.CanTransfer {
		t.Fatalf("Form(in) CanTransfer = %v, err = %v; want false", fXfr.CanTransfer, err)
	}

	// Bulk Change.Adjustment marks mkt-1 as a correction.
	yes := true
	prev, err := api.PreviewChange(ctx, transactions.Change{Transactions: refs(t, api, "mkt-1"), Adjustment: &yes})
	if err != nil || prev.Changed != 1 || len(prev.Accounts) == 0 {
		t.Fatalf("PreviewChange(Adjustment) = %+v, err=%v", prev, err)
	}
	done(t)(api.Change(ctx, transactions.Change{Transactions: refs(t, api, "mkt-1"), Adjustment: &yes}))
	dAdj, err := api.Transaction(ctx, "mkt-1")
	if err != nil || dAdj.Flow != transactions.Correction {
		t.Fatalf("after bulk adjustment: Flow=%v err=%v, want Correction", dAdj.Flow, err)
	}

	// MakeTransfers pairs mv-1 with existing mv-1-in AND creates mv-2-new for mv-2 in one atomic commit.
	batchRefs := refs(t, api, "mv-1", "mv-2")
	rec := done(t)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: batchRefs[0], NewID: "mv-1-unused", AccountID: "savings"},
		{Transaction: batchRefs[1], NewID: "mv-2-new", AccountID: "savings"},
	}))
	d1, err := api.Transaction(ctx, "mv-1")
	if err != nil || d1.Flow != transactions.Moved || d1.OtherSide == nil || d1.OtherSide.ID != "mv-1-in" {
		t.Fatalf("mv-1 after MakeTransfers = Flow:%v OtherSide:%+v err:%v, want paired with mv-1-in", d1.Flow, d1.OtherSide, err)
	}
	d2, err := api.Transaction(ctx, "mv-2")
	if err != nil || d2.Flow != transactions.Moved || d2.OtherSide == nil || d2.OtherSide.ID != "mv-2-new" {
		t.Fatalf("mv-2 after MakeTransfers = Flow:%v OtherSide:%+v err:%v, want paired with mv-2-new", d2.Flow, d2.OtherSide, err)
	}
	// Undo reverts both transfers together.
	if _, err := f.Undo(ctx, rec); err != nil {
		t.Fatalf("Undo MakeTransfers failed: %v", err)
	}
	d2Back, err := api.Transaction(ctx, "mv-2")
	if err != nil || d2Back.Flow != transactions.Out {
		t.Fatalf("mv-2 after Undo = Flow:%v err:%v, want Out", d2Back.Flow, err)
	}

	// Empty batch is refused cleanly.
	refused(t, transactions.ProblemNothingChosen)(api.MakeTransfers(ctx, nil))

	// Duplicate transaction IDs, duplicate Other, already-paired, and explicit Other pairing.
	p1 := spent("pair-a", "Send", "fun", day(11), 80_00)
	p2 := domain.Transaction{ID: "pair-b", AccountID: "savings", Date: day(11), Desc: "Recv", Amount: usd(80_00)}
	p3 := spent("pair-c", "Send2", "fun", day(12), 90_00)
	p4 := domain.Transaction{ID: "pair-d1", AccountID: "savings", Date: day(12), Desc: "Recv1", Amount: usd(90_00)}
	p5 := domain.Transaction{ID: "pair-d2", AccountID: "savings", Date: day(12), Desc: "Recv2", Amount: usd(90_00)}
	kerneltest.Seed(t, f, kernel.Transactions, p1, p2, p3, p4, p5)

	rA, rB := refs(t, api, "pair-a")[0], refs(t, api, "pair-b")[0]
	// Duplicate transaction in one batch is refused.
	refused(t, transactions.ProblemPairTaken)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: rA, NewID: "n1", AccountID: "savings"},
		{Transaction: rA, NewID: "n2", AccountID: "savings"},
	}))
	// Duplicate Other in one batch is refused.
	rC := refs(t, api, "pair-c")[0]
	refused(t, transactions.ProblemPairTaken)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: rA, Other: &rB},
		{Transaction: rC, Other: &rB},
	}))
	// Duplicate NewID in one batch fails with ErrExists.
	if _, err := api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: rC, NewID: "dup-new", AccountID: "savings"},
		{Transaction: refs(t, api, "mv-2")[0], NewID: "dup-new", AccountID: "savings"},
	}); err == nil {
		t.Fatal("expected duplicate NewID in MakeTransfers to fail")
	}
	// Already-paired transaction is refused.
	refused(t, transactions.ProblemPairTaken)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: refs(t, api, "in")[0], NewID: "x-new", AccountID: "savings"},
	}))
	// Ambiguous match (p4 & p5) refuses the whole batch cleanly without creating a duplicate or partially pairing rA.
	refused(t, transactions.ProblemPairAmbiguous)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: rA, Other: &rB},
		{Transaction: rC, NewID: "pair-c-created", AccountID: "savings"},
	}))
	if dA, err := api.Transaction(ctx, "pair-a"); err != nil || dA.OtherSide != nil {
		t.Fatalf("ambiguous batch should roll back pair-a, got %+v err=%v", dA.OtherSide, err)
	}
	if dC, err := api.Transaction(ctx, "pair-c"); err != nil || dC.OtherSide != nil {
		t.Fatalf("ambiguous batch should leave pair-c unpaired, got %+v err=%v", dC.OtherSide, err)
	}
	if exists(t, f, kernel.Transactions, "pair-c-created") {
		t.Fatal("ambiguous match must not create duplicate transaction pair-c-created")
	}
	// Explicit Other pairing succeeds for both rows.
	rD1 := refs(t, api, "pair-d1")[0]
	done(t)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: rA, Other: &rB},
		{Transaction: rC, Other: &rD1},
	}))
	if dC, err := api.Transaction(ctx, "pair-c"); err != nil || dC.OtherSide == nil || dC.OtherSide.ID != "pair-d1" {
		t.Fatalf("explicit Other should pair pair-c with pair-d1, got %+v err=%v", dC.OtherSide, err)
	}

	// Same-account pairing is refused, and far-date / different-currency candidates are ignored by uniqueMatchOn.
	farOut := spent("far-out", "SendFar", "fun", day(1), 77_00)
	farIn := domain.Transaction{ID: "far-in", AccountID: "savings", Date: day(20), Desc: "RecvFar", Amount: usd(77_00)}
	otherCurr := domain.Transaction{ID: "other-cur", AccountID: "euro", Date: day(1), Desc: "Euro", Amount: *eur(77_00)}
	kerneltest.Seed(t, f, kernel.Transactions, farOut, farIn, otherCurr)
	refused(t, transactions.ProblemPairSame)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: refs(t, api, "far-out")[0], NewID: "bad-same", AccountID: "checking"},
	}))
	done(t)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: refs(t, api, "far-out")[0], NewID: "far-created", AccountID: "savings"},
	}))
	if dFar, err := api.Transaction(ctx, "far-out"); err != nil || dFar.OtherSide == nil || dFar.OtherSide.ID != "far-created" {
		t.Fatalf("out-of-window candidate should not match, got %+v err=%v", dFar.OtherSide, err)
	}
}

func TestSetAdjustmentClearsLinksAndIdempotentToggles(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	// Seed a transaction with a link and one with a zero date to exercise link cleanup and fallback date.
	linked := spent("linked-adj", "Vendor", "fun", day(8), 40_00)
	back := domain.Transaction{ID: "linked-back", AccountID: "checking", Date: day(9), Desc: "Refund", Amount: usd(40_00)}
	undated := domain.Transaction{ID: "undated-adj", AccountID: "checking", Desc: "Undated", Amount: usd(25_00)}
	kerneltest.Seed(t, f, kernel.Transactions, linked, back, undated)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.RefundLink("linked-adj", "linked-back", day(9)))

	// Setting adjustment=false on a normal row is a clean no-op.
	done(t)(api.SetAdjustment(ctx, refs(t, api, "linked-adj")[0], false))
	// Setting adjustment=true clears the refund link.
	done(t)(api.SetAdjustment(ctx, refs(t, api, "linked-adj")[0], true))
	if exists(t, f, kernel.TxnLinks, "refund-linked-adj-linked-back") {
		t.Fatal("expected SetAdjustment(true) to delete refund link")
	}
	// Turning one member of a 3-item order group into an adjustment preserves the other two members' group.
	g1 := spent("grp-a", "Store", "fun", day(7), 10_00)
	g2 := spent("grp-b", "Store", "fun", day(7), 20_00)
	g3 := spent("grp-c", "Store", "fun", day(7), 30_00)
	kerneltest.Seed(t, f, kernel.Transactions, g1, g2, g3)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{
		ID: "order-abc", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"grp-a", "grp-b", "grp-c"},
	})
	done(t)(api.SetAdjustment(ctx, refs(t, api, "grp-a")[0], true))
	keptLink, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (domain.TxnLink, error) {
		got, _, err := kernel.Get(r, kernel.TxnLinks, "order-abc")
		return got, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(keptLink.TxnIDs) != 2 || keptLink.TxnIDs[0] != "grp-b" || keptLink.TxnIDs[1] != "grp-c" {
		t.Fatalf("order group after removing grp-a = %v, want [grp-b grp-c]", keptLink.TxnIDs)
	}
	// Setting adjustment=true again on an already-adjusted row is idempotent.
	done(t)(api.SetAdjustment(ctx, refs(t, api, "linked-adj")[0], true))
	// Undated row falls back to tx.Now() for BalanceCheckpointAt.
	done(t)(api.SetAdjustment(ctx, refs(t, api, "undated-adj")[0], true))
	if d, err := api.Transaction(ctx, "undated-adj"); err != nil || d.Flow != transactions.Correction {
		t.Fatalf("undated adjustment = Flow:%v err:%v, want Correction", d.Flow, err)
	}
	// Missing transaction IDs return ErrNotFound cleanly.
	if _, err := api.SetAdjustment(ctx, transactions.Ref{ID: "no-such-txn"}, true); err == nil {
		t.Fatal("expected missing ref in SetAdjustment to fail")
	}
	if _, err := api.MakeTransfers(ctx, []transactions.Pairing{{Transaction: transactions.Ref{ID: "no-such-txn"}, NewID: "x", AccountID: "savings"}}); err == nil {
		t.Fatal("expected missing ref in MakeTransfers to fail")
	}
	// An unpaired transfer pointing to a third account is skipped by uniqueMatchOn.
	xOut := spent("skip-out", "Move", "fun", day(14), 66_00)
	xOther := domain.Transaction{ID: "skip-in", AccountID: "savings", TransferAccountID: "card", Date: day(14), Desc: "Card", Amount: usd(66_00)}
	kerneltest.Seed(t, f, kernel.Transactions, xOut, xOther)
	done(t)(api.MakeTransfers(ctx, []transactions.Pairing{{Transaction: refs(t, api, "skip-out")[0], NewID: "skip-created", AccountID: "savings"}}))
	if d, err := api.Transaction(ctx, "skip-out"); err != nil || d.OtherSide == nil || d.OtherSide.ID != "skip-created" {
		t.Fatalf("transfer to another account should be skipped, got %+v err=%v", d.OtherSide, err)
	}
	// EndTransfer on a regular non-transfer payment is a clean no-op, and filtering by a real/missing bill works.
	done(t)(api.EndTransfer(ctx, refs(t, api, "mystery")[0]))
	if empty := page(t, api, transactions.View{BillID: "no-such-bill"}); empty.Count != 0 {
		t.Fatalf("missing bill filter returned %d rows, want 0", empty.Count)
	}
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "bill-gym", Label: "Gym", AccountID: "checking", CategoryID: "fun",
		Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: day(15),
	})
	gymPay := spent("gym-pay", "Gym", "fun", day(15), 50_00)
	kerneltest.Seed(t, f, kernel.Transactions, gymPay)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("bill-gym", day(15), "gym-pay", day(15)))
	if bp := page(t, api, transactions.View{BillID: "bill-gym", Time: transactions.Time{Kind: transactions.AllDays}}); bp.Count != 1 {
		t.Fatalf("real bill filter returned %d rows, want 1", bp.Count)
	}
	// Bulk Change with Adjustment=false turns a correction back into a regular transaction.
	no := false
	done(t)(api.Change(ctx, transactions.Change{Transactions: refs(t, api, "undated-adj"), Adjustment: &no}))
	if d, err := api.Transaction(ctx, "undated-adj"); err != nil || d.Flow != transactions.In {
		t.Fatalf("bulk Adjustment=false = Flow:%v err:%v, want In", d.Flow, err)
	}
	// Verify exported LateReactions and Forget hooks run cleanly.
	if len(transactions.LateReactions()) == 0 {
		t.Fatal("expected LateReactions to return at least one reaction")
	}
	// Calling MakeTransfers with cross-currency Received succeeds.
	fxOut := spent("fx-out", "Wire", "fun", day(16), 100_00)
	kerneltest.Seed(t, f, kernel.Transactions, fxOut)
	recv := *eur(92_00)
	done(t)(api.MakeTransfers(ctx, []transactions.Pairing{{
		Transaction: refs(t, api, "fx-out")[0], NewID: "fx-in", AccountID: "euro", Received: &recv,
	}}))
	if d, err := api.Transaction(ctx, "fx-out"); err != nil || d.OtherSide == nil || d.OtherSide.Amount.Amount != 92_00 {
		t.Fatalf("cross-currency MakeTransfers = %+v err=%v, want 9200 EUR", d.OtherSide, err)
	}
	// Turning a bill-linked transaction into an adjustment clears its bill link too, and Counterparts skips non-matching accounts/dates.
	done(t)(api.SetAdjustment(ctx, refs(t, api, "gym-pay")[0], true))
	if exists(t, f, kernel.TxnLinks, domain.BillLink("bill-gym", day(15), "gym-pay", day(15)).ID) {
		t.Fatal("expected SetAdjustment(true) to delete bill link")
	}
	if _, err := api.Counterparts(ctx, "no-such-txn"); err == nil {
		t.Fatal("expected missing id in Counterparts to fail")
	}
	if cps, err := api.Counterparts(ctx, "mystery"); err != nil {
		t.Fatalf("Counterparts(mystery): %v", err)
	} else if len(cps.Accounts) == 0 {
		t.Fatal("expected Counterparts(mystery) to offer other accounts")
	}
	// EndTransfer on an existing transfer unlinks both legs cleanly.
	done(t)(api.EndTransfer(ctx, refs(t, api, "fx-out")[0]))
	if d, err := api.Transaction(ctx, "fx-out"); err != nil || d.OtherSide != nil {
		t.Fatalf("EndTransfer(fx-out) left OtherSide=%+v err=%v", d.OtherSide, err)
	}
}

func TestRetainedStatementAdjustmentGuardedEverywhere(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	// Retained statement adjustment has no BalanceCheckpointAt, only AdjustmentPrefix + ExcludeFromReports.
	adj := domain.Transaction{
		ID: domain.AdjustmentPrefix + "keep", AccountID: "checking", Date: day(11),
		Desc: "Statement adjustment", Amount: usd(100_00), ExcludeFromReports: true,
	}
	opp := spent("opp-sav", "Possible match", "fun", day(11), 100_00)
	opp.AccountID = "savings"
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m1", Name: "Alex"})
	kerneltest.Seed(t, f, kernel.Transactions, adj, opp)

	det, err := api.Transaction(ctx, adj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if det.CanTransfer || det.CanSplit {
		t.Fatalf("retained statement adjustment capabilities = CanTransfer:%v CanSplit:%v, want false/false", det.CanTransfer, det.CanSplit)
	}
	sf, err := api.SplitForm(ctx, adj.ID)
	if err != nil || sf.CanSplit {
		t.Fatalf("SplitForm on retained adjustment = CanSplit:%v err:%v, want false", sf.CanSplit, err)
	}
	half := size(50_00)
	refused(t, transactions.ProblemSplitBalance)(api.Split(ctx, transactions.Split{
		Ref: det.Ref, Lines: []transactions.SplitLine{{ID: "1", CategoryID: "fun", Amount: half}, {ID: "2", CategoryID: "food", Amount: half}},
	}))
	cps, err := api.Counterparts(ctx, opp.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, likely := range cps.Likely {
		if likely.ID == adj.ID {
			t.Fatalf("Counterparts offered retained statement adjustment %s as likely transfer match", adj.ID)
		}
	}
	oppRef := refs(t, api, opp.ID)[0]
	refused(t, transactions.ProblemPairTaken)(api.MakeTransfer(ctx, transactions.Pairing{
		Transaction: det.Ref, NewID: "adj-new", AccountID: "savings",
	}))
	refused(t, transactions.ProblemPairTaken)(api.MakeTransfer(ctx, transactions.Pairing{
		Transaction: oppRef, Other: &det.Ref,
	}))
	refused(t, transactions.ProblemLinkWay)(api.SetMoneyBack(ctx, det.Ref, true))

	yes, no := true, false
	done(t)(api.Change(ctx, transactions.Change{
		Transactions: []transactions.Ref{det.Ref},
		MoneyBack:    &yes,
		LeftOut:      &no,
		MemberIDs:    []string{"m1"},
	}))
	got := record(t, f, kernel.Transactions, adj.ID)
	if got.MoneyBack || !got.ExcludeFromReports || len(got.Owners()) != 0 {
		t.Fatalf("bulk Change mutated retained adjustment = MoneyBack:%v Exclude:%v Owners:%v", got.MoneyBack, got.ExcludeFromReports, got.Owners())
	}
}

func TestMakeTransfersSkipsAdjustmentsSplitsAndMoneyBack(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	// Three outgoing payments whose only same-amount opposite-sign rows on savings are guarded entries.
	sAdjOut := spent("skip-adj-out", "Move", "fun", day(10), 111_00)
	sAdjIn := domain.Transaction{
		ID: domain.AdjustmentPrefix + "sav", AccountID: "savings", Date: day(10),
		Desc: "Adjust", Amount: usd(111_00), ExcludeFromReports: true,
	}
	sSplitOut := spent("skip-split-out", "Move", "fun", day(11), 120_00)
	sSplitIn := domain.Transaction{
		ID: "skip-split-in", AccountID: "savings", Date: day(11), Desc: "Split deposit",
		Amount: usd(120_00),
		Splits: []domain.CategorySplit{{CategoryID: "pay", Amount: usd(60_00)}, {CategoryID: "pay", Amount: usd(60_00)}},
	}
	sBackOut := spent("skip-back-out", "Move", "fun", day(12), 130_00)
	sBackIn := domain.Transaction{
		ID: "skip-back-in", AccountID: "savings", Date: day(12), Desc: "Refund",
		CategoryID: "fun", Amount: usd(130_00), MoneyBack: true,
	}
	// One outgoing payment with both a MoneyBack row and one regular candidate: must match the regular one.
	sPickOut := spent("pick-out", "Move", "fun", day(13), 140_00)
	sPickBack := domain.Transaction{
		ID: "pick-back", AccountID: "savings", Date: day(13), Desc: "Refund",
		CategoryID: "fun", Amount: usd(140_00), MoneyBack: true,
	}
	sPickReg := domain.Transaction{
		ID: "pick-reg", AccountID: "savings", Date: day(13), Desc: "From checking",
		Amount: usd(140_00),
	}
	kerneltest.Seed(t, f, kernel.Transactions, sAdjOut, sAdjIn, sSplitOut, sSplitIn, sBackOut, sBackIn, sPickOut, sPickBack, sPickReg)

	batch := refs(t, api, "skip-adj-out", "skip-split-out", "skip-back-out", "pick-out")
	done(t)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: batch[0], NewID: "adj-created", AccountID: "savings"},
		{Transaction: batch[1], NewID: "split-created", AccountID: "savings"},
		{Transaction: batch[2], NewID: "back-created", AccountID: "savings"},
		{Transaction: batch[3], NewID: "pick-unused", AccountID: "savings"},
	}))
	for _, tc := range []struct{ id, wantOther string }{
		{"skip-adj-out", "adj-created"},
		{"skip-split-out", "split-created"},
		{"skip-back-out", "back-created"},
		{"pick-out", "pick-reg"},
	} {
		d, err := api.Transaction(ctx, tc.id)
		if err != nil || d.OtherSide == nil || d.OtherSide.ID != tc.wantOther {
			t.Errorf("%s OtherSide = %+v err=%v, want %s", tc.id, d.OtherSide, err, tc.wantOther)
		}
	}
}

func TestMakeTransfersSkipsRefundLinkedEntries(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()

	// Linked refund pair on savings: purchase (-$150) and refund (+$150) without MoneyBack flag.
	// Neither end should ever be consumed by bulk transfer auto-matching.
	linkedBuy := domain.Transaction{
		ID: "rl-buy", AccountID: "savings", Date: day(10), Desc: "Store purchase",
		CategoryID: "fun", Amount: usd(-150_00),
	}
	linkedRef := domain.Transaction{
		ID: "rl-ref", AccountID: "savings", Date: day(10), Desc: "Store refund",
		CategoryID: "fun", Amount: usd(150_00),
	}
	link := domain.RefundLink("rl-buy", "rl-ref", day(10))

	// Outgoing -$150 on checking could otherwise match rl-ref (+$150 on savings).
	outToRef := spent("out-vs-ref", "Move", "fun", day(10), 150_00)
	// Incoming +$150 on checking could otherwise match rl-buy (-$150 on savings).
	inToBuy := domain.Transaction{
		ID: "in-vs-buy", AccountID: "checking", Date: day(10), Desc: "Move in",
		CategoryID: "pay", Amount: usd(150_00),
	}

	// Also verify a regular candidate alongside a linked refund still matches cleanly.
	outPick := spent("rl-pick-out", "Move", "fun", day(11), 160_00)
	rlPickBuy := domain.Transaction{
		ID: "rl-pick-buy", AccountID: "savings", Date: day(11), Desc: "Store",
		CategoryID: "fun", Amount: usd(-160_00),
	}
	rlPickRef := domain.Transaction{
		ID: "rl-pick-ref", AccountID: "savings", Date: day(11), Desc: "Refund",
		CategoryID: "fun", Amount: usd(160_00),
	}
	rlPickReg := domain.Transaction{
		ID: "rl-pick-reg", AccountID: "savings", Date: day(11), Desc: "From checking",
		Amount: usd(160_00),
	}
	linkPick := domain.RefundLink("rl-pick-buy", "rl-pick-ref", day(11))

	kerneltest.Seed(t, f, kernel.Transactions, linkedBuy, linkedRef, outToRef, inToBuy, outPick, rlPickBuy, rlPickRef, rlPickReg)
	kerneltest.Seed(t, f, kernel.TxnLinks, link, linkPick)

	batch := refs(t, api, "out-vs-ref", "in-vs-buy", "rl-pick-out")
	done(t)(api.MakeTransfers(ctx, []transactions.Pairing{
		{Transaction: batch[0], NewID: "ref-created", AccountID: "savings"},
		{Transaction: batch[1], NewID: "buy-created", AccountID: "savings"},
		{Transaction: batch[2], NewID: "pick-unused", AccountID: "savings"},
	}))

	for _, tc := range []struct{ id, wantOther string }{
		{"out-vs-ref", "ref-created"},
		{"in-vs-buy", "buy-created"},
		{"rl-pick-out", "rl-pick-reg"},
	} {
		d, err := api.Transaction(ctx, tc.id)
		if err != nil || d.OtherSide == nil || d.OtherSide.ID != tc.wantOther {
			t.Errorf("%s OtherSide = %+v err=%v, want %s", tc.id, d.OtherSide, err, tc.wantOther)
		}
	}
	if !exists(t, f, kernel.TxnLinks, link.ID) {
		t.Fatalf("refund link %s was not preserved", link.ID)
	}
	if !exists(t, f, kernel.TxnLinks, linkPick.ID) {
		t.Fatalf("refund link %s was not preserved", linkPick.ID)
	}
}

func TestCanPairRejectsBothEndsOfRefundLink(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()

	// Refund pair on savings without MoneyBack flag so only the refund link distinguishes it.
	buy := domain.Transaction{ID: "rp-buy", AccountID: "savings", Date: day(10), Desc: "Store purchase", CategoryID: "fun", Amount: usd(-150_00)}
	ref := domain.Transaction{ID: "rp-ref", AccountID: "savings", Date: day(10), Desc: "Store refund", CategoryID: "fun", Amount: usd(150_00)}
	link := domain.RefundLink("rp-buy", "rp-ref", day(10))
	chkOut := spent("chk-out", "Checking out", "fun", day(10), 150_00)
	chkIn := domain.Transaction{ID: "chk-in", AccountID: "checking", Date: day(10), Desc: "Checking in", CategoryID: "pay", Amount: usd(150_00)}
	kerneltest.Seed(t, f, kernel.Transactions, buy, ref, chkOut, chkIn)
	kerneltest.Seed(t, f, kernel.TxnLinks, link)

	assertNoRefundCounterparts(t, api, []string{"rp-buy", "rp-ref", "chk-out", "chk-in"})

	rBuy, rRef := refs(t, api, "rp-buy")[0], refs(t, api, "rp-ref")[0]
	rOut, rIn := refs(t, api, "chk-out")[0], refs(t, api, "chk-in")[0]
	badPairings := []transactions.Pairing{
		{Transaction: rBuy, NewID: "bad-buy", AccountID: "checking"},
		{Transaction: rRef, NewID: "bad-ref", AccountID: "checking"},
		{Transaction: rOut, Other: &rRef},
		{Transaction: rIn, Other: &rBuy},
	}
	for _, p := range badPairings {
		refused(t, transactions.ProblemPairTaken)(api.MakeTransfer(ctx, p))
		refused(t, transactions.ProblemPairTaken)(api.MakeTransfers(ctx, []transactions.Pairing{p}))
	}
	for _, id := range []string{"rp-buy", "rp-ref"} {
		det, err := api.Transaction(ctx, id)
		if err != nil || det.CanTransfer {
			t.Errorf("Transaction(%s).CanTransfer = %v, err=%v; want false", id, det.CanTransfer, err)
		}
		fm, err := api.Form(ctx, id, transactions.Seed{})
		if err != nil || fm.CanTransfer {
			t.Errorf("Form(%s).CanTransfer = %v, err=%v; want false", id, fm.CanTransfer, err)
		}
	}
	if !exists(t, f, kernel.TxnLinks, link.ID) {
		t.Fatalf("refund link %s was not preserved", link.ID)
	}
	for _, id := range []string{"rp-buy", "rp-ref", "chk-out", "chk-in"} {
		if d, err := api.Transaction(ctx, id); err != nil || d.OtherSide != nil {
			t.Errorf("%s OtherSide = %+v err=%v, want nil", id, d.OtherSide, err)
		}
	}
}

func TestReviewDoesNotSuggestRefundLinkedTransfers(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	// Uncategorized purchase/refund pair on savings with matching opposite entries on checking.
	rpBuy := domain.Transaction{ID: "rev-buy", AccountID: "savings", Date: day(15), Amount: usd(-88_00), Payee: "ShopA"}
	rpRef := domain.Transaction{ID: "rev-ref", AccountID: "savings", Date: day(16), Amount: usd(88_00), Payee: "ShopA"}
	chkIn := domain.Transaction{ID: "rev-chk-in", AccountID: "checking", Date: day(15), Amount: usd(88_00), Payee: "ShopA"}
	chkOut := domain.Transaction{ID: "rev-chk-out", AccountID: "checking", Date: day(16), Amount: usd(-88_00), Payee: "ShopA"}
	link := domain.TxnLink{ID: "lnk-rev-refund", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"rev-buy", "rev-ref"}}
	kerneltest.Seed(t, f, kernel.Transactions, rpBuy, rpRef, chkIn, chkOut)
	kerneltest.Seed(t, f, kernel.TxnLinks, link)

	rev, err := api.Review(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, Review: transactions.TransfersOnly})
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range rev.Tiers {
		for _, m := range tier.Merchants {
			for _, ref := range m.Transactions {
				if ref.ID == "rev-buy" || ref.ID == "rev-ref" || ref.ID == "rev-chk-in" || ref.ID == "rev-chk-out" {
					t.Errorf("Review(TransfersOnly) suggested %s in tier %s despite refund link", ref.ID, tier.Kind)
				}
			}
		}
	}
}

func assertNoRefundCounterparts(t *testing.T, api transactions.API, ids []string) {
	t.Helper()
	ctx := t.Context()
	for _, id := range ids {
		cps, err := api.Counterparts(ctx, id)
		if err != nil {
			t.Fatalf("Counterparts(%s): %v", id, err)
		}
		for _, likely := range cps.Likely {
			if likely.ID == "rp-buy" || likely.ID == "rp-ref" || id == "rp-buy" || id == "rp-ref" {
				t.Errorf("Counterparts(%s) offered %s for a refund-linked row", id, likely.ID)
			}
		}
	}
}
