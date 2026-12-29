/-
SPDX-License-Identifier: MIT

Calculations of Loans, Payments, Credit, and Reconciliation:
1. Loan schedules, summaries, the first payment (`repay.Household.Opening`), term remainder, and calendar-year
   rollups (`repay.Terms.With`, `repay.Terms.Summary`, `repay.Terms.LeftAtTerm`, `loans.loan.years`);
2. Payment windows and due dates (`repay.Payments.On`, `repay.Payments.Done`,
   `repay.Payments.PaidOn`, `repay.purchases.refunds`, `repay.Due.DaysAfter`), including Gregorian
   day-31 clamping and the exact overlap between consecutive `Done` windows;
3. Loan interest and escrow booking, `Book.Missing`, `Book.Restate`, `Anchor`, `PartMonths`,
   `PreviewTermsChange` vs `SetTerms`/`bookShares`, and ledger conservation
   (`paid + owed = borrowed + interest + escrow` at every point);
4. Credit card page totals, payment tallies, and statement reconciliation (`reconcile.Holds`,
   `reconcile.Record`, `reconcile.Undo`).

Go: internal/repay/repay.go, internal/repay/book.go, internal/repay/restate.go,
internal/repay/terms.go, internal/repay/due.go, internal/repay/done.go, internal/repay/credits.go,
internal/kernel/loans/booking.go, internal/kernel/loans/page.go, internal/kernel/credit/service.go,
internal/reconcile/holds.go, internal/reconcile/history.go.
-/
import CashFlux.Loans
import CashFlux.Credit

namespace CashFlux.LoanPages
open CashFlux CashFlux.Amortize CashFlux.Loans

/-! ### 1. Loan schedules, summaries, the first payment, and term remainder (`repay.Terms`) -/

/-- One row of `Terms.With(extra)`. What was paid and the principal are signed, because of the first payment: it
can be less than its interest, which is that of some months at once, and less than the taxes in it. So is its
interest: a payment that moves older taxes to its own day takes the interest on them back. -/
structure TermRow where
  paid : Int
  interest : Int
  principal : Int
  left : Nat
  deriving DecidableEq, Repr

/-- A payment after the first one. -/
def toTerm (r : Amortize.Row) : TermRow := ⟨r.paid, r.interest, (r.paid : Int) - (r.interest : Int), r.left⟩

/-- What the first payment takes off the debt: all of it when it is the last one, or enough. -/
def firstOff (owed : Nat) (i first : Int) (last : Bool) : Int :=
  if last = true ∨ (owed : Int) ≤ first - i then owed else first - i

theorem firstOff_le (owed : Nat) (i first : Int) (last : Bool) : firstOff owed i first last ≤ owed := by
  unfold firstOff; split <;> omega

/-- Exact model of `Terms.With(extra)` (`payoff.amortize` with `MoreMonths`, `Restated` and `Ahead`). The first payment
is `first`, `Payment + Extra - Ahead`, and is charged the interest of `months` months at once, `1 + MoreMonths`, and
`more`, by which paying it changes what is booked besides that (`Restated`); the others are `want`. There are no rows when the debt never goes down: when a first payment that is like the others
does not cover its interest, or else the second one. -/
def termsWith (p q owed months : Nat) (more first : Int) (want : Nat) (settle : Bool) (n : Nat) : List TermRow :=
  if owed = 0 ∨ n = 0 then []
  else
    let i : Int := Amortize.interest (p * months) q owed + more
    let off := firstOff owed i first (settle && n == 1)
    let b := ((owed : Int) - off).toNat
    if (months = 1 ∧ more = 0 ∧ first = want ∧ want ≤ i) ∨ (0 < b ∧ 1 < n ∧ want ≤ Amortize.interest p q b) then []
    else ⟨off + i, i, off, b⟩ :: (Amortize.pay p q want settle (n - 1) b).map toTerm

/-- What is owed after a schedule. -/
def termEndLeft : List TermRow → Nat → Nat
  | [], b => b
  | r :: rest, _ => termEndLeft rest r.left

/-- Total interest of a `termsWith` schedule. -/
def termsWithInterest (rows : List TermRow) : Int :=
  (rows.map TermRow.interest).sum

/-- Total paid of a `termsWith` schedule. -/
def termsWithPaid (rows : List TermRow) : Int :=
  (rows.map TermRow.paid).sum

/-- Total signed principal of a `termsWith` schedule. -/
def termsWithPrincipal (rows : List TermRow) : Int :=
  (rows.map TermRow.principal).sum

/-- Whether a `termsWith` schedule clears the debt (`out.Clears` in `payoff.amortize`). -/
def termsWithClears (owed : Nat) (rows : List TermRow) : Bool :=
  decide (termEndLeft rows owed = 0)

/-- Exact model of `Terms.LeftAtTerm`. -/
def leftAtTerm (leftTerm owed : Nat) (clears : Bool) (rows : List TermRow) : Nat :=
  if leftTerm = 0 ∨ owed = 0 ∨ !clears ∨ rows.length ≤ leftTerm then 0
  else (rows[leftTerm - 1]?.map TermRow.left).getD 0

/-- Summary produced without allocating rows (`Terms.Summary` / `payoff.Summarize`). -/
structure TermSummary where
  months : Nat
  interest : Int
  paid : Int
  clears : Bool
  atBalance : Nat
  deriving DecidableEq, Repr

/-- Single-pass accumulator matching the loop of `payoff.amortize` with `keepRows = false`. -/
def summarizeLoop (p q want : Nat) (settle : Bool) (atMonth : Nat) :
    Nat → Nat → Nat → Int → Int → Nat → TermSummary
  | 0, b, idx, totInt, totPaid, atBal =>
    let finalAt := if atMonth = 0 ∨ idx ≤ atMonth then 0 else atBal
    ⟨idx, totInt, totPaid, decide (b = 0), finalAt⟩
  | n + 1, b, idx, totInt, totPaid, atBal =>
    if b = 0 then
      let finalAt := if atMonth = 0 ∨ idx ≤ atMonth then 0 else atBal
      ⟨idx, totInt, totPaid, true, finalAt⟩
    else
      let i := Amortize.interest p q b
      let off := Amortize.part want i b (settle && n == 0)
      let b' := b - off
      let idx' := idx + 1
      let atBal' := if atMonth > 0 ∧ idx' = atMonth then b' else atBal
      summarizeLoop p q want settle atMonth n b' idx' (totInt + i) (totPaid + ((off + i : Nat) : Int)) atBal'

/-- Exact model of `Terms.Summary(extra)`. -/
def termsSummary (p q owed months : Nat) (more first : Int) (want : Nat) (settle : Bool) (n leftTerm : Nat) : TermSummary :=
  if owed = 0 ∨ n = 0 then ⟨0, 0, 0, decide (owed = 0), 0⟩
  else
    let i : Int := Amortize.interest (p * months) q owed + more
    let off := firstOff owed i first (settle && n == 1)
    let b := ((owed : Int) - off).toNat
    if (months = 1 ∧ more = 0 ∧ first = want ∧ want ≤ i) ∨ (0 < b ∧ 1 < n ∧ want ≤ Amortize.interest p q b) then ⟨0, 0, 0, false, 0⟩
    else summarizeLoop p q want settle leftTerm (n - 1) b 1 i (off + i) (if leftTerm = 1 then b else 0)

private theorem map_row_sums (rows : List Amortize.Row) :
    termsWithPrincipal (rows.map toTerm) + termsWithInterest (rows.map toTerm) = termsWithPaid (rows.map toTerm) ∧
    termsWithInterest (rows.map toTerm) = (((rows.map Amortize.Row.interest).sum : Nat) : Int) ∧
    termsWithPaid (rows.map toTerm) = (((rows.map Amortize.Row.paid).sum : Nat) : Int) ∧
    ∀ b, termEndLeft (rows.map toTerm) b = Amortize.left rows b := by
  induction rows with
  | nil => simp [termsWithPrincipal, termsWithInterest, termsWithPaid, termEndLeft, Amortize.left]
  | cons r rest ih =>
    obtain ⟨hsum, hint, hpaid, hend⟩ := ih
    refine ⟨?_, ?_, ?_, ?_⟩
    · simp only [termsWithPrincipal, termsWithInterest, termsWithPaid, List.map_cons, List.sum_cons, toTerm] at *
      omega
    · simp only [termsWithInterest, List.map_cons, List.sum_cons, toTerm] at *; omega
    · simp only [termsWithPaid, List.map_cons, List.sum_cons, toTerm] at *; omega
    · intro b
      simp only [List.map_cons, termEndLeft, Amortize.left, toTerm]
      exact hend r.left

/-- **Every row of a loan schedule splits cleanly into principal and interest.** -/
theorem termsWith_row_conserves (p q owed months : Nat) (more first : Int) (want : Nat) (settle : Bool) (n : Nat) :
    ∀ r ∈ termsWith p q owed months more first want settle n, r.principal + r.interest = r.paid := by
  intro r hr
  unfold termsWith at hr
  dsimp only at hr
  split at hr
  · simp at hr
  · split at hr
    · simp at hr
    · simp only [List.mem_cons] at hr
      rcases hr with rfl | hmem
      · rfl
      · rcases List.mem_map.mp hmem with ⟨x, _, rfl⟩
        simp only [toTerm]; omega

/-- **The whole loan schedule ties out**, whatever the first payment is and however many months of interest it is
charged: the principal and what is left at the end are what was owed, and what was paid is that and the interest. -/
theorem termsWith_ties_out (p q owed months : Nat) (more first : Int) (want : Nat) (settle : Bool) (n : Nat) :
    let rows := termsWith p q owed months more first want settle n
    termsWithPrincipal rows + (termEndLeft rows owed : Int) = (owed : Int) ∧
    termsWithPaid rows = termsWithPrincipal rows + termsWithInterest rows := by
  unfold termsWith
  dsimp only
  split
  · simp [termsWithPrincipal, termsWithPaid, termsWithInterest, termEndLeft]
  · rename_i hne
    split
    · simp [termsWithPrincipal, termsWithPaid, termsWithInterest, termEndLeft]
    · rename_i hgo
      have hoff := firstOff_le owed (Amortize.interest (p * months) q owed + more) first (settle && n == 1)
      generalize hi : (Amortize.interest (p * months) q owed : Int) + more = i at *
      generalize ho : firstOff owed i first (settle && n == 1) = off at *
      generalize hb : ((owed : Int) - off).toNat = b at *
      obtain ⟨hsum, hint, hpaid, hend⟩ := map_row_sums (Amortize.pay p q want settle (n - 1) b)
      have htie : ((Amortize.pay p q want settle (n - 1) b).map Amortize.Row.paid).sum +
          Amortize.left (Amortize.pay p q want settle (n - 1) b) b =
          b + ((Amortize.pay p q want settle (n - 1) b).map Amortize.Row.interest).sum := by
        by_cases hb0 : b = 0
        · subst hb0; cases n - 1 <;> simp [Amortize.pay, Amortize.left]
        · by_cases hn1 : n - 1 = 0
          · rw [hn1]; simp [Amortize.pay, Amortize.left]
          · exact Amortize.pay_ties_out p q want settle (n - 1) b (by omega)
      simp only [termsWithPaid, termsWithInterest, termsWithPrincipal, termEndLeft, List.map_cons, List.sum_cons] at hsum hint hpaid ⊢
      rw [hend]
      constructor <;> omega

/-- **The principal of a clearing schedule adds up to the debt**, and what is paid is that and the interest. -/
theorem termsWith_cleared_principal_eq_owed (p q owed months : Nat) (more first : Int) (want : Nat) (settle : Bool) (n : Nat)
    (hclear : termsWithClears owed (termsWith p q owed months more first want settle n) = true) :
    let rows := termsWith p q owed months more first want settle n
    termsWithPrincipal rows = (owed : Int) ∧ termsWithPaid rows = owed + termsWithInterest rows := by
  obtain ⟨h1, h2⟩ := termsWith_ties_out p q owed months more first want settle n
  have hend := of_decide_eq_true hclear
  dsimp only
  rw [hend] at h1
  exact ⟨by omega, by omega⟩

/-- **A loan with a term clears and its principal adds up to the debt**, when it goes down at all. -/
theorem termsWith_term_principal_eq_owed (p q owed months : Nat) (more first : Int) (want : Nat) (n : Nat)
    (hgo : termsWith p q owed months more first want true n ≠ []) :
    let rows := termsWith p q owed months more first want true n
    termsWithClears owed rows = true ∧ termsWithPrincipal rows = (owed : Int) ∧
    termsWithPaid rows = owed + termsWithInterest rows := by
  have hclears : termsWithClears owed (termsWith p q owed months more first want true n) = true := by
    unfold termsWithClears
    rw [decide_eq_true_eq]
    unfold termsWith at hgo ⊢
    dsimp only at hgo ⊢
    split at hgo
    · exact absurd rfl hgo
    · rename_i hne
      split at hgo
      · exact absurd rfl hgo
      · rename_i hrun
        rw [ite_eq_right hne, ite_eq_right hrun]
        simp only [termEndLeft]
        obtain ⟨_, _, _, hend⟩ := map_row_sums (Amortize.pay p q want true (n - 1)
          ((owed : Int) - firstOff owed (Amortize.interest (p * months) q owed + more) first (true && n == 1)).toNat)
        rw [hend]
        by_cases hn1 : n = 1
        · subst hn1; simp [firstOff, Amortize.pay, Amortize.left]
        · exact Amortize.pay_term_ends p q want (n - 1) _ (by omega)
  obtain ⟨hp, ht⟩ := termsWith_cleared_principal_eq_owed p q owed months more first want true n hclears
  exact ⟨hclears, hp, ht⟩

/-- **What is shown for the next payment is what is booked with it, and adds up.** When `rest` is paid on its day,
`taxes` of it are booked for taxes and insurance, so `rest - taxes` is the first payment of the schedule
(`repay.Household.Opening`). Its interest is what `repay.Interest` books for those months, once, with what paying it
changes besides that, and unless it pays off the debt
the interest, the taxes and the principal are the rest, to the cent. -/
theorem first_payment_is_what_is_booked (p q owed months rest taxes want : Nat) (more : Int) (settle : Bool) (n : Nat) (r : TermRow)
    (hr : (termsWith p q owed months more ((rest : Int) - taxes) want settle n).head? = some r) :
    r.interest = Amortize.interest (p * months) q owed + more ∧ r.principal + (r.left : Int) = owed ∧
    (0 < r.left → r.interest + taxes + r.principal = rest) := by
  unfold termsWith at hr
  dsimp only at hr
  split at hr
  · simp at hr
  · split at hr
    · simp at hr
    · simp only [List.head?_cons, Option.some.injEq] at hr
      subst hr
      have hle := firstOff_le owed (Amortize.interest (p * months) q owed + more) ((rest : Int) - taxes) (settle && n == 1)
      refine ⟨rfl, by dsimp only; omega, fun hleft => ?_⟩
      dsimp only at hleft ⊢
      unfold firstOff at hleft ⊢
      split at hleft
      · omega
      · rename_i hno
        rw [ite_eq_right hno]; omega

/-- **A first payment that is like the others makes the schedule of `payoff.Amortize`.** -/
theorem termsWith_regular (p q owed want : Nat) (settle : Bool) (n : Nat) (hcov : Amortize.interest p q owed < want) :
    termsWith p q owed 1 0 want want settle n = (Amortize.pay p q want settle n owed).map toTerm := by
  unfold termsWith
  cases n with
  | zero => simp [Amortize.pay]
  | succ m =>
    by_cases ho : owed = 0
    · subst ho; simp [Amortize.pay]
    · have hne : ¬(owed = 0 ∨ m + 1 = 0) := by omega
      rw [ite_eq_right hne]
      dsimp only
      rw [Nat.mul_one, Int.add_zero]
      have hbeq : (settle && m + 1 == 1) = (settle && m == 0) := by simp
      rw [hbeq]
      have hoff : firstOff owed (Amortize.interest p q owed) want (settle && m == 0) =
          ((Amortize.part want (Amortize.interest p q owed) owed (settle && m == 0) : Nat) : Int) := by
        unfold firstOff Amortize.part
        by_cases hl : (settle && m == 0) = true
        · simp [hl]
        · have hl' : (settle && m == 0) = false := by simpa using hl
          rw [hl']
          by_cases hc : owed + Amortize.interest p q owed ≤ want
          · have h2 : (owed : Int) ≤ (want : Int) - Amortize.interest p q owed := by omega
            rw [ite_eq_left (Or.inr h2), ite_eq_left (by simp [hc])]
          · have h2 : ¬(owed : Int) ≤ (want : Int) - Amortize.interest p q owed := by omega
            rw [ite_eq_right (by simp [h2]), ite_eq_right (by simp [hc])]; omega
      have hle := Amortize.part_le want (Amortize.interest p q owed) owed (settle && m == 0) hcov
      rw [hoff]
      have hb : ((owed : Int) - ((Amortize.part want (Amortize.interest p q owed) owed (settle && m == 0) : Nat) : Int)).toNat =
          owed - Amortize.part want (Amortize.interest p q owed) owed (settle && m == 0) := by omega
      rw [hb]
      have hmono := Amortize.interest_mono p q (Nat.sub_le owed (Amortize.part want (Amortize.interest p q owed) owed (settle && m == 0)))
      have hrun : ¬((1 = 1 ∧ (0 : Int) = 0 ∧ (want : Int) = want ∧ (want : Int) ≤ (Amortize.interest p q owed : Int)) ∨
          (0 < owed - Amortize.part want (Amortize.interest p q owed) owed (settle && m == 0) ∧ 1 < m + 1 ∧
            want ≤ Amortize.interest p q (owed - Amortize.part want (Amortize.interest p q owed) owed (settle && m == 0)))) := by omega
      rw [ite_eq_right hrun]
      conv => rhs; unfold Amortize.pay
      rw [ite_eq_right ho]
      simp only [List.map_cons, toTerm, Nat.add_sub_cancel]
      rw [List.cons.injEq, TermRow.mk.injEq]
      exact ⟨⟨by omega, rfl, by omega, rfl⟩, rfl⟩

/-- Exact model of `payoff.LevelPaymentAfter`: the level payment when the first one is charged `c / q` of the balance, as
for some months at once that have a rate each (`payoff.MonthsAt`). It is that of the balance on which one month comes to
the same after the first payment. -/
def levelAfter (p q months c balance : Nat) : Nat :=
  if p = 0 then (balance * (q + c) + q * months - 1) / (q * months)
  else max (Amortize.interest p q (roundNat (balance * (q + c)) (q + p)) + 1)
    (roundNat (balance * p * (q + p) ^ months * (q + c)) (q * ((q + p) ^ months - q ^ months) * (q + p)))

/-- **The balance that stands in for it owes the same after the first payment**, so with `Amortize.level_formula`
nothing is owed after the last one, before rounding. -/
theorem levelAfter_same_after_first (p q b as want c : Int) (h : as * (q + p) = b * (q + c)) :
    Amortize.exact p q as want 1 = b * (q + c) - want * q := by
  unfold Amortize.exact Amortize.exact
  rw [← h]
  simp [Int.pow_succ]

/-- Helper relating `summarizeLoop` to `Amortize.pay` for arbitrary starting index and accumulators. -/
private theorem summarizeLoop_eq_pay (p q want : Nat) (settle : Bool) (atMonth : Nat) :
    ∀ (n b idx : Nat) (totInt totPaid : Int) (atBal : Nat),
      let rows := Amortize.pay p q want settle n b
      let s := summarizeLoop p q want settle atMonth n b idx totInt totPaid atBal
      s.months = idx + rows.length ∧
      s.interest = totInt + (((rows.map Amortize.Row.interest).sum : Nat) : Int) ∧
      s.paid = totPaid + (((rows.map Amortize.Row.paid).sum : Nat) : Int) ∧
      s.clears = decide (Amortize.left rows b = 0) ∧
      s.atBalance =
        if atMonth = 0 ∨ idx + rows.length ≤ atMonth then 0
        else if atMonth ≤ idx then atBal
        else ((rows[atMonth - idx - 1]?).map Amortize.Row.left).getD 0 := by
  intro n
  induction n with
  | zero =>
    intro b idx totInt totPaid atBal
    refine ⟨?_, ?_, ?_, ?_, ?_⟩
    · simp [Amortize.pay, summarizeLoop]
    · simp [Amortize.pay, summarizeLoop]
    · simp [Amortize.pay, summarizeLoop]
    · simp [Amortize.pay, summarizeLoop, Amortize.left]
    · simp only [Amortize.pay, summarizeLoop, List.length_nil, Nat.add_zero]
      by_cases h : atMonth = 0 ∨ idx ≤ atMonth
      · simp [h]
      · have hle : atMonth ≤ idx := by omega
        simp [h, hle]
  | succ n ih =>
    intro b idx totInt totPaid atBal
    by_cases hb : b = 0
    · subst hb
      refine ⟨?_, ?_, ?_, ?_, ?_⟩
      · simp [Amortize.pay, summarizeLoop]
      · simp [Amortize.pay, summarizeLoop]
      · simp [Amortize.pay, summarizeLoop]
      · simp [Amortize.pay, summarizeLoop, Amortize.left]
      · simp only [Amortize.pay, summarizeLoop, ↓reduceIte, List.length_nil, Nat.add_zero]
        by_cases h : atMonth = 0 ∨ idx ≤ atMonth
        · simp [h]
        · have hle : atMonth ≤ idx := by omega
          simp [h, hle]
    · unfold Amortize.pay summarizeLoop
      simp only [hb, ↓reduceIte]
      have hrec := ih (b - Amortize.part want (Amortize.interest p q b) b (settle && n == 0))
        (idx + 1) (totInt + Amortize.interest p q b)
        (totPaid + ((Amortize.part want (Amortize.interest p q b) b (settle && n == 0) + Amortize.interest p q b : Nat) : Int))
        (if atMonth > 0 ∧ idx + 1 = atMonth then b - Amortize.part want (Amortize.interest p q b) b (settle && n == 0) else atBal)
      dsimp only at hrec ⊢
      obtain ⟨hm, hi, hp, hc, ha⟩ := hrec
      refine ⟨?_, ?_, ?_, ?_, ?_⟩
      · simp only [List.length_cons]; omega
      · simp only [List.map_cons, List.sum_cons]; omega
      · simp only [List.map_cons, List.sum_cons]; omega
      · simp only [Amortize.left]; exact hc
      · rw [ha]
        simp only [List.length_cons]
        have hlen : idx + 1 + (Amortize.pay p q want settle n (b - Amortize.part want (Amortize.interest p q b) b (settle && n == 0))).length =
            idx + ((Amortize.pay p q want settle n (b - Amortize.part want (Amortize.interest p q b) b (settle && n == 0))).length + 1) := by omega
        rw [hlen]
        by_cases hzero : atMonth = 0 ∨ idx + ((Amortize.pay p q want settle n (b - Amortize.part want (Amortize.interest p q b) b (settle && n == 0))).length + 1) ≤ atMonth
        · rw [ite_eq_left hzero, ite_eq_left hzero]
        · rw [ite_eq_right hzero, ite_eq_right hzero]
          by_cases hle : atMonth ≤ idx
          · have hle1 : atMonth ≤ idx + 1 := by omega
            have hne : ¬(atMonth > 0 ∧ idx + 1 = atMonth) := by omega
            rw [ite_eq_left hle1, ite_eq_left hle, ite_eq_right hne]
          · by_cases heq : atMonth = idx + 1
            · subst heq
              have hgt : idx + 1 > 0 := by omega
              have hsub : idx + 1 - idx - 1 = 0 := by omega
              rw [ite_eq_left (Nat.le_refl _), ite_eq_right hle, ite_eq_left ⟨hgt, rfl⟩, hsub]
              rfl
            · have hgt1 : ¬(atMonth ≤ idx + 1) := by omega
              have hsub : atMonth - idx - 1 = (atMonth - (idx + 1) - 1) + 1 := by omega
              rw [ite_eq_right hgt1, ite_eq_right hle, hsub]
              rfl

private theorem map_getElem?_left (rows : List Amortize.Row) (k : Nat) :
    ((rows.map toTerm)[k]?.map TermRow.left) =
      (rows[k]?.map Amortize.Row.left) := by
  rw [List.getElem?_map]
  cases rows[k]? <;> rfl

/-- **The summary equals the schedule** (`Terms.Summary(extra)` vs `Terms.With(extra)` and
`Terms.LeftAtTerm`), for every loan, extra payment, first payment, and term length. -/
theorem termsSummary_eq_termsWith (p q owed months : Nat) (more first : Int) (want : Nat) (settle : Bool) (n leftTerm : Nat) :
    let rows := termsWith p q owed months more first want settle n
    let sum := termsSummary p q owed months more first want settle n leftTerm
    sum.months = rows.length ∧
    sum.interest = termsWithInterest rows ∧
    sum.paid = termsWithPaid rows ∧
    sum.clears = termsWithClears owed rows ∧
    (0 < owed → sum.clears = true → sum.atBalance = leftAtTerm leftTerm owed sum.clears rows) := by
  unfold termsWith termsSummary
  dsimp only
  split
  · refine ⟨rfl, rfl, rfl, rfl, fun ho hc => ?_⟩
    have := of_decide_eq_true hc
    omega
  · rename_i hne
    have howed : 0 < owed := by omega
    split
    · refine ⟨rfl, rfl, rfl, ?_, fun _ hc => by simp at hc⟩
      have h0 : ¬termEndLeft [] owed = 0 := by simp only [termEndLeft]; omega
      simp [termsWithClears, h0]
    · generalize (Amortize.interest (p * months) q owed : Int) + more = i
      generalize firstOff owed i first (settle && n == 1) = off
      generalize ((owed : Int) - off).toNat = b
      obtain ⟨hm, hi, hp, hc, ha⟩ := summarizeLoop_eq_pay p q want settle leftTerm (n - 1) b 1 i (off + i) (if leftTerm = 1 then b else 0)
      generalize summarizeLoop p q want settle leftTerm (n - 1) b 1 i (off + i) (if leftTerm = 1 then b else 0) = s at *
      generalize Amortize.pay p q want settle (n - 1) b = rest at *
      obtain ⟨_, hintR, hpaidR, hendR⟩ := map_row_sums rest
      refine ⟨?_, ?_, ?_, ?_, ?_⟩
      · simp only [List.length_cons, List.length_map]; omega
      · simp only [termsWithInterest, List.map_cons, List.sum_cons] at *; omega
      · simp only [termsWithPaid, List.map_cons, List.sum_cons] at *; omega
      · unfold termsWithClears
        simp only [termEndLeft, hendR, hc]
      · intro _ hcl
        unfold leftAtTerm
        rw [hcl, ha]
        simp only [Bool.not_true, List.length_cons, List.length_map]
        by_cases hskip : leftTerm = 0 ∨ 1 + rest.length ≤ leftTerm
        · have h1 : leftTerm = 0 ∨ owed = 0 ∨ false = true ∨ rest.length + 1 ≤ leftTerm := by
            rcases hskip with h | h
            · exact Or.inl h
            · exact Or.inr (Or.inr (Or.inr (by omega)))
          rw [ite_eq_left hskip, ite_eq_left h1]
        · have h1 : ¬(leftTerm = 0 ∨ owed = 0 ∨ false = true ∨ rest.length + 1 ≤ leftTerm) := by
            intro hx; rcases hx with h | h | h | h
            · exact hskip (Or.inl h)
            · omega
            · cases h
            · exact hskip (Or.inr (by omega))
          rw [ite_eq_right hskip, ite_eq_right h1]
          by_cases h2 : leftTerm ≤ 1
          · have h3 : leftTerm = 1 := by omega
            subst h3; simp
          · rw [ite_eq_right h2]
            obtain ⟨k, hk⟩ : ∃ k, leftTerm = k + 2 := ⟨leftTerm - 2, by omega⟩
            subst hk
            have e1 : k + 2 - 1 - 1 = k := by omega
            have e2 : k + 2 - 1 = k + 1 := by omega
            rw [e1, e2, List.getElem?_cons_succ, map_getElem?_left rest k]

/-- **What is left at the end of the term is exactly what the schedule says.** -/
theorem leftAtTerm_eq_schedule (leftTerm owed : Nat) (rows : List TermRow)
    (hl : 0 < leftTerm) (ho : 0 < owed) (hlen : leftTerm < rows.length) :
    leftAtTerm leftTerm owed true rows = (rows[leftTerm - 1]'(by omega)).left := by
  unfold leftAtTerm
  have hcond : ¬(leftTerm = 0 ∨ owed = 0 ∨ !true ∨ rows.length ≤ leftTerm) := by simp; omega
  rw [ite_eq_right hcond]
  rw [List.getElem?_eq_getElem (by omega)]
  rfl

/-- One calendar-year rollup (`Year` in `internal/kernel/loans/page.go:452`). -/
structure LoanYear where
  year : Nat
  interest : Int
  left : Nat
  count : Nat
  deriving DecidableEq, Repr

def loanYearsStep (acc : List LoanYear) (entry : Nat × TermRow) : List LoanYear :=
  let (yr, row) := entry
  match acc.reverse with
  | last :: initRev =>
    if last.year = yr then
      initRev.reverse ++ [⟨yr, last.interest + row.interest, row.left, last.count + 1⟩]
    else
      acc ++ [⟨yr, row.interest, row.left, 1⟩]
  | [] => [⟨yr, row.interest, row.left, 1⟩]

def loanYears (rows : List (Nat × TermRow)) : List LoanYear :=
  rows.foldl loanYearsStep []

private theorem loanYearsStep_sums (acc : List LoanYear) (entry : Nat × TermRow) :
    ((loanYearsStep acc entry).map LoanYear.interest).sum =
      (acc.map LoanYear.interest).sum + entry.2.interest ∧
    ((loanYearsStep acc entry).map LoanYear.count).sum =
      (acc.map LoanYear.count).sum + 1 ∧
    ((loanYearsStep acc entry).getLast?.map LoanYear.left) = some entry.2.left := by
  rcases entry with ⟨yr, row⟩
  unfold loanYearsStep
  cases hrev : acc.reverse with
  | nil =>
    have ha : acc = [] := by
      have := congrArg List.reverse hrev
      simpa using this
    subst ha
    simp
  | cons last initRev =>
    have ha : acc = initRev.reverse ++ [last] := by
      have := congrArg List.reverse hrev
      simpa using this
    by_cases hy : last.year = yr
    · simp only [hy, ↓reduceIte]
      rw [ha]
      simp only [List.map_append, List.map_cons, List.map_nil, List.sum_append, List.sum_cons,
        List.sum_nil, List.getLast?_append, List.getLast?_singleton]
      exact ⟨by omega, by omega, rfl⟩
    · simp only [hy, ↓reduceIte]
      simp only [List.map_append, List.map_cons, List.map_nil, List.sum_append, List.sum_cons,
        List.sum_nil, List.getLast?_append, List.getLast?_singleton]
      exact ⟨by omega, by omega, rfl⟩

/-- **Calendar-year rollups on Loans preserve total interest, total payment count, and ending
balance** (live counterpart to `DebtPay.aggregate_conserves`). -/
theorem loanYears_ties_out (rows : List (Nat × TermRow)) :
    ((loanYears rows).map LoanYear.interest).sum = (rows.map fun r => r.2.interest).sum ∧
    ((loanYears rows).map LoanYear.count).sum = rows.length ∧
    (∀ last, rows.getLast? = some last →
      (loanYears rows).getLast?.map LoanYear.left = some last.2.left) := by
  suffices h : ∀ acc,
      ((rows.foldl loanYearsStep acc).map LoanYear.interest).sum =
        (acc.map LoanYear.interest).sum + (rows.map fun r => r.2.interest).sum ∧
      ((rows.foldl loanYearsStep acc).map LoanYear.count).sum =
        (acc.map LoanYear.count).sum + rows.length ∧
      (∀ last, rows.getLast? = some last →
        (rows.foldl loanYearsStep acc).getLast?.map LoanYear.left = some last.2.left) by
    simpa [loanYears] using h []
  induction rows with
  | nil => intro acc; simp
  | cons entry rest ih =>
    intro acc
    obtain ⟨hi1, hc1, hl1⟩ := loanYearsStep_sums acc entry
    obtain ⟨hi2, hc2, hl2⟩ := ih (loanYearsStep acc entry)
    refine ⟨?_, ?_, ?_⟩
    · simp only [List.foldl_cons, List.map_cons, List.sum_cons]; omega
    · simp only [List.foldl_cons, List.length_cons]; omega
    · intro last hlast
      cases rest with
      | nil =>
        simp only [List.getLast?_singleton, Option.some.injEq] at hlast
        subst hlast
        simpa [List.foldl_cons] using hl1
      | cons e2 more =>
        have hlast' : (e2 :: more).getLast? = some last := by
          simpa [List.getLast?_cons_cons] using hlast
        exact hl2 last hlast'

/-! ### 2. Payment windows, due dates, and `Payments.On` vs `Payments.Done` (`repay/due.go`, `done.go`) -/

/-- Grace period after a due date (ADR 0002, rule 14; `repay.GraceDays = 5`). -/
def graceDays : Nat := 5

/-- Gregorian leap-year predicate for year `y` (`y ≥ 1`). -/
def isLeapYear (y : Nat) : Bool :=
  (y % 4 == 0 && y % 100 != 0) || y % 400 == 0

/-- Days in calendar month `m` (`1..12`) of year `y`. -/
def daysInMonth (y m : Nat) : Nat :=
  match m with
  | 1 => 31
  | 2 => if isLeapYear y then 29 else 28
  | 3 => 31
  | 4 => 30
  | 5 => 31
  | 6 => 30
  | 7 => 31
  | 8 => 31
  | 9 => 30
  | 10 => 31
  | 11 => 30
  | _ => 31

/-- Clamped due day in month `m` of year `y` (`bills.clampDay`). -/
def clampDay (y m d : Nat) : Nat :=
  min (max d 1) (daysInMonth y m)

/-- Cumulative days before month `m` (`1..12`) within year `y`. -/
def daysBeforeMonth (y m : Nat) : Nat :=
  match m with
  | 1 => 0
  | 2 => 31
  | 3 => if isLeapYear y then 60 else 59
  | 4 => if isLeapYear y then 91 else 90
  | 5 => if isLeapYear y then 121 else 120
  | 6 => if isLeapYear y then 152 else 151
  | 7 => if isLeapYear y then 182 else 181
  | 8 => if isLeapYear y then 213 else 212
  | 9 => if isLeapYear y then 244 else 243
  | 10 => if isLeapYear y then 274 else 273
  | 11 => if isLeapYear y then 305 else 304
  | _ => if isLeapYear y then 335 else 334

/-- Days in year `y`. -/
def daysInYear (y : Nat) : Nat :=
  if isLeapYear y then 366 else 365

/-- Cumulative days before year `y` (starting from year 0). -/
def daysBeforeYear : Nat → Nat
  | 0 => 0
  | y + 1 => daysBeforeYear y + daysInYear y

/-- Serial day index of `(y, m, d)` (monotone bijection for valid calendar dates). -/
def serialDay (y m d : Nat) : Nat :=
  daysBeforeYear y + daysBeforeMonth y m + d

/-- Due date in month index `ym = y * 12 + (m - 1)` for a debt due on `dueDay` (`1..31`). -/
def dueSerial (dueDay ym : Nat) : Nat :=
  let y := ym / 12
  let m := ym % 12 + 1
  serialDay y m (clampDay y m dueDay)

private theorem daysBeforeMonth_succ (y m : Nat) (hm : 1 ≤ m) (h11 : m ≤ 11) :
    daysBeforeMonth y (m + 1) = daysBeforeMonth y m + daysInMonth y m := by
  have hcases : m = 1 ∨ m = 2 ∨ m = 3 ∨ m = 4 ∨ m = 5 ∨ m = 6 ∨ m = 7 ∨ m = 8 ∨ m = 9 ∨ m = 10 ∨ m = 11 := by omega
  rcases hcases with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
    (unfold daysBeforeMonth daysInMonth; cases isLeapYear y <;> simp)

private theorem daysBeforeMonth_dec (y : Nat) :
    daysBeforeMonth y 12 + daysInMonth y 12 = daysInYear y := by
  unfold daysBeforeMonth daysInMonth daysInYear
  cases isLeapYear y <;> simp

private theorem daysInMonth_bounds (y m : Nat) (hm : 1 ≤ m) (h12 : m ≤ 12) :
    28 ≤ daysInMonth y m ∧ daysInMonth y m ≤ 31 := by
  have hcases : m = 1 ∨ m = 2 ∨ m = 3 ∨ m = 4 ∨ m = 5 ∨ m = 6 ∨ m = 7 ∨ m = 8 ∨ m = 9 ∨ m = 10 ∨ m = 11 ∨ m = 12 := by omega
  rcases hcases with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
    (unfold daysInMonth; cases isLeapYear y <;> simp)

/-- **Consecutive monthly due dates are always at least 25 days apart (strictly more than the 5
grace days)**, for EVERY due day `1..31` and EVERY month in the Gregorian calendar — including
Jan 31 → Feb 28 → Mar 31 and leap-year Feb 29. -/
theorem dueSerial_step_ge_25 (dueDay ym : Nat) (hd1 : 1 ≤ dueDay) (hd31 : dueDay ≤ 31) :
    dueSerial dueDay ym + 25 ≤ dueSerial dueDay (ym + 1) := by
  unfold dueSerial serialDay clampDay
  let y := ym / 12
  let r := ym % 12
  have hdiv : ym = 12 * y + r := by omega
  by_cases h11 : r < 11
  · have hy' : (ym + 1) / 12 = y := by omega
    have hr' : (ym + 1) % 12 = r + 1 := by omega
    rw [hy', hr']
    have hstep := daysBeforeMonth_succ y (r + 1) (by omega) (by omega)
    obtain ⟨hlo1, hhi1⟩ := daysInMonth_bounds y (r + 1) (by omega) (by omega)
    obtain ⟨hlo2, hhi2⟩ := daysInMonth_bounds y (r + 2) (by omega) (by omega)
    change daysBeforeYear y + daysBeforeMonth y (r + 1) + min (max dueDay 1) (daysInMonth y (r + 1)) + 25 ≤
      daysBeforeYear y + daysBeforeMonth y (r + 1 + 1) + min (max dueDay 1) (daysInMonth y (r + 2))
    rw [hstep]
    omega
  · have hr : r = 11 := by omega
    have hy' : (ym + 1) / 12 = y + 1 := by omega
    have hr' : (ym + 1) % 12 = 0 := by omega
    rw [hy', hr']
    have hdec := daysBeforeMonth_dec y
    have hm1 : daysBeforeMonth (y + 1) 1 = 0 := rfl
    have hjan : daysInMonth (y + 1) 1 = 31 := rfl
    have hdecD : daysInMonth y 12 = 31 := rfl
    change daysBeforeYear y + daysBeforeMonth y (r + 1) + min (max dueDay 1) (daysInMonth y (r + 1)) + 25 ≤
      daysBeforeYear (y + 1) + daysBeforeMonth (y + 1) 1 + min (max dueDay 1) (daysInMonth (y + 1) 1)
    rw [hr]
    change daysBeforeYear y + daysBeforeMonth y 12 + min (max dueDay 1) (daysInMonth y 12) + 25 ≤
      daysBeforeYear (y + 1) + daysBeforeMonth (y + 1) 1 + min (max dueDay 1) (daysInMonth (y + 1) 1)
    simp only [daysBeforeYear, hm1, hjan, hdecD]
    omega

theorem dueSerial_strict_mono (dueDay : Nat) (hd1 : 1 ≤ dueDay) (hd31 : dueDay ≤ 31) :
    ∀ {a b : Nat}, a < b → dueSerial dueDay a + graceDays < dueSerial dueDay b := by
  intro a b hlt
  have hstep : ∀ k, dueSerial dueDay a + 25 * (k + 1) ≤ dueSerial dueDay (a + k + 1) := by
    intro k
    induction k with
    | zero =>
      simpa using dueSerial_step_ge_25 dueDay a hd1 hd31
    | succ k ih =>
      have h1 := dueSerial_step_ge_25 dueDay (a + k + 1) hd1 hd31
      have : a + (k + 1) + 1 = (a + k + 1) + 1 := by omega
      rw [this]
      omega
  have hk := hstep (b - a - 1)
  have heq : a + (b - a - 1) + 1 = b := by omega
  rw [heq] at hk
  unfold graceDays
  omega

/-- First day on which a payment counts for a due date (`Payments.opens`, `repay/due.go:233`). -/
def opensDay (prevDue : Nat) (stmtClosed : Option Nat) : Nat :=
  let base := prevDue + graceDays
  let start := match stmtClosed with
    | some closed => if closed > base then closed else base
    | none => base
  start + 1

/-- Inclusive payment window `[From, To]` of `Payments.On` (`repay/due.go:159`). -/
def onWindow (prevDue due : Nat) (stmtClosed : Option Nat) : Nat × Nat :=
  (opensDay prevDue stmtClosed, due + graceDays)

def inClosed (w : Nat × Nat) (day : Nat) : Bool :=
  w.1 ≤ day && day ≤ w.2

/-- **One payment counts for one due date only in `Payments.On`**, for any two distinct months
`ym1 ≠ ym2`, any due day `1..31` (including day 31 across February and leap years), and any
statement closing days. -/
theorem onWindow_all_months_disjoint (dueDay : Nat) (hd1 : 1 ≤ dueDay) (hd31 : dueDay ≤ 31)
    (ym1 ym2 : Nat) (h1 : 0 < ym1) (h2 : 0 < ym2) (hne : ym1 ≠ ym2)
    (s1 s2 : Option Nat) (day : Nat) :
    ¬(inClosed (onWindow (dueSerial dueDay (ym1 - 1)) (dueSerial dueDay ym1) s1) day = true ∧
      inClosed (onWindow (dueSerial dueDay (ym2 - 1)) (dueSerial dueDay ym2) s2) day = true) := by
  have half : ∀ a b sa sb, 0 < a → 0 < b → a < b →
      ¬(inClosed (onWindow (dueSerial dueDay (a - 1)) (dueSerial dueDay a) sa) day = true ∧
        inClosed (onWindow (dueSerial dueDay (b - 1)) (dueSerial dueDay b) sb) day = true) := by
    intro a b sa sb _ _ hab ⟨ha, hb⟩
    unfold inClosed onWindow opensDay at ha hb
    simp only [Bool.and_eq_true, decide_eq_true_eq] at ha hb
    have hle : a ≤ b - 1 := by omega
    have hmon : dueSerial dueDay a ≤ dueSerial dueDay (b - 1) := by
      by_cases heq : a = b - 1
      · subst heq; exact Nat.le_refl _
      · have hlt := dueSerial_strict_mono dueDay hd1 hd31 (show a < b - 1 by omega)
        omega
    cases sb with
    | none => dsimp only at hb; omega
    | some c =>
      dsimp only at hb
      split at hb <;> omega
  by_cases hlt : ym1 < ym2
  · exact half ym1 ym2 s1 s2 h1 h2 hlt
  · intro ⟨ha, hb⟩
    exact half ym2 ym1 s2 s1 h2 h1 (by omega) ⟨hb, ha⟩

/-- **In `Payments.On`, any single payment contributes its amount to at most one due date across
any list of distinct months.** -/
def paymentInMonths (dueDay : Nat) (payDay payAmt : Nat) : List (Nat × Option Nat) → Nat
  | [] => 0
  | (ym, stmt) :: rest =>
    let hit := if inClosed (onWindow (dueSerial dueDay (ym - 1)) (dueSerial dueDay ym) stmt) payDay
               then payAmt else 0
    hit + paymentInMonths dueDay payDay payAmt rest

private theorem paymentInMonths_zero_of_hit (dueDay payDay payAmt : Nat)
    (hd1 : 1 ≤ dueDay) (hd31 : dueDay ≤ 31) (ym0 : Nat) (hy0 : 0 < ym0) (s0 : Option Nat)
    (hhit : inClosed (onWindow (dueSerial dueDay (ym0 - 1)) (dueSerial dueDay ym0) s0) payDay = true)
    (months : List (Nat × Option Nat))
    (hpos : ∀ m ∈ months, 0 < m.1)
    (hne : ∀ m ∈ months, m.1 ≠ ym0) :
    paymentInMonths dueDay payDay payAmt months = 0 := by
  induction months with
  | nil => rfl
  | cons hd tl ih =>
    rcases hd with ⟨ym, stmt⟩
    unfold paymentInMonths
    have hmpos := hpos (ym, stmt) (by simp)
    have hmne := hne (ym, stmt) (by simp)
    have hdisj := onWindow_all_months_disjoint dueDay hd1 hd31 ym0 ym hy0 hmpos (Ne.symm hmne) s0 stmt payDay
    have hfalse : inClosed (onWindow (dueSerial dueDay (ym - 1)) (dueSerial dueDay ym) stmt) payDay = false := by
      cases h : inClosed (onWindow (dueSerial dueDay (ym - 1)) (dueSerial dueDay ym) stmt) payDay with
      | false => rfl
      | true => exact False.elim (hdisj ⟨hhit, h⟩)
    simp only [hfalse, Bool.false_eq_true, ↓reduceIte, Nat.zero_add]
    exact ih (fun m hm => hpos m (by simp [hm])) (fun m hm => hne m (by simp [hm]))

theorem on_one_payment_sum_le_amount (dueDay payDay payAmt : Nat)
    (hd1 : 1 ≤ dueDay) (hd31 : dueDay ≤ 31) (months : List (Nat × Option Nat))
    (hpos : ∀ m ∈ months, 0 < m.1)
    (huniq : (months.map Prod.fst).Nodup) :
    paymentInMonths dueDay payDay payAmt months ≤ payAmt := by
  induction months with
  | nil => simp [paymentInMonths]
  | cons hd tl ih =>
    rcases hd with ⟨ym, stmt⟩
    simp only [List.map_cons, List.nodup_cons] at huniq
    unfold paymentInMonths
    cases h : inClosed (onWindow (dueSerial dueDay (ym - 1)) (dueSerial dueDay ym) stmt) payDay with
    | false =>
      simp only [Bool.false_eq_true, ↓reduceIte, Nat.zero_add]
      exact ih (fun m hm => hpos m (by simp [hm])) huniq.2
    | true =>
      simp only [↓reduceIte]
      have hrest := paymentInMonths_zero_of_hit dueDay payDay payAmt hd1 hd31 ym
        (hpos (ym, stmt) (by simp)) stmt h tl
        (fun m hm => hpos m (by simp [hm]))
        (fun m hm heq => huniq.1 (heq ▸ List.mem_map_of_mem hm))
      omega

/-- Verdict of `Payments.On` (`repay/due.go:22-36`). -/
inductive Verdict where
  | paid
  | missed
  | waiting
  | unsure
  | unjudged
  deriving DecidableEq, Repr

/-- Exact model of the verdict decision in `Payments.On` (`internal/repay/due.go:192-206`). -/
def onVerdict (marked : Bool) (paidAmt : Nat) (hasRecords : Bool) (firstDay fromDay dueDay toDay today : Nat)
    (known : Bool) (owedThen : Int) (unsureCount : Nat) : Verdict :=
  if marked || 0 < paidAmt then .paid
  else if !hasRecords || !(firstDay < fromDay) || !(dueDay < today) || (known && owedThen ≤ 0) then .unjudged
  else if 0 < unsureCount then .unsure
  else if !(toDay < today) then .waiting
  else .missed

/-- Exact model of `Due.DaysAfter` (`repay/due.go:54-59`). -/
def daysAfter (due booked : Nat) : Nat :=
  if booked > due then booked - due else 0

/-- **A payment booked within the 5-day grace period has `0 ≤ daysAfter ≤ 5` and verdict `Paid`.** -/
theorem on_grace_payment_paid (fromDay dueDay booked payAmt firstDay today unsureCount : Nat)
    (marked hasRecords known : Bool) (owedThen : Int)
    (hpay : 0 < payAmt) (hwin : booked ≤ dueDay + graceDays) :
    onVerdict marked payAmt hasRecords firstDay fromDay dueDay (dueDay + graceDays) today known owedThen unsureCount = .paid ∧
    daysAfter dueDay booked ≤ graceDays := by
  unfold onVerdict daysAfter
  have hp : (marked || decide (0 < payAmt)) = true := by simp [hpay]
  rw [ite_eq_left hp]
  constructor
  · rfl
  · split <;> omega

/-- **An unexplained credit never counts as `Paid` (ADR 0002, rule 15).** -/
theorem on_unsure_never_paid (firstDay fromDay dueDay today unsureCount : Nat)
    (known : Bool) (owedThen : Int)
    (hrec : firstDay < fromDay) (hpast : dueDay < today) (howed : !known ∨ 0 < owedThen)
    (hu : 0 < unsureCount) :
    onVerdict false 0 true firstDay fromDay dueDay (dueDay + graceDays) today known owedThen unsureCount = .unsure := by
  unfold onVerdict
  have hko : (known && decide (owedThen ≤ 0)) = false := by
    cases known <;> rcases howed with h | h <;> simp_all <;> omega
  have h2 : ((!true || !decide (firstDay < fromDay) || !decide (dueDay < today) || (known && decide (owedThen ≤ 0))) = true) → False := by
    simp [hrec, hpast, hko]
  rw [ite_eq_right (by simp), ite_eq_right h2, ite_eq_left (by simp [hu])]

/-- **A due date is `Missed` on day `due + 6` when nothing was paid and no credit is unsure**
(ADR 0002, rule 14). -/
theorem on_missed_on_sixth_day (firstDay fromDay dueDay : Nat) (known : Bool) (owedThen : Int)
    (hrec : firstDay < fromDay) (howed : !known ∨ 0 < owedThen) :
    onVerdict false 0 true firstDay fromDay dueDay (dueDay + graceDays) (dueDay + graceDays + 1) known owedThen 0 = .missed := by
  unfold onVerdict graceDays
  have hko : (known && decide (owedThen ≤ 0)) = false := by
    cases known <;> rcases howed with h | h <;> simp_all <;> omega
  have hdue : dueDay < dueDay + 5 + 1 := by omega
  have hto : dueDay + 5 < dueDay + 5 + 1 := by omega
  simp [hrec, hdue, hto, hko]

/-- Exact model of `purchases.refunds` (`internal/repay/credits.go:58-65`): a credit of `creditAmt`
on `creditDay` from the same normalized payee is a refund iff there is a purchase on `buyDay ≤ creditDay`
with `creditAmt ≤ buyAmt` (i.e. `-buyAmt + creditAmt ≤ 0`). -/
def isRefund (buys : List (Nat × Nat)) (creditDay creditAmt : Nat) : Bool :=
  buys.any fun (buyDay, buyAmt) => buyDay ≤ creditDay && creditAmt ≤ buyAmt

/-- **A refund is never more than what was bought and never comes before the purchase.** -/
theorem isRefund_iff (buys : List (Nat × Nat)) (creditDay creditAmt : Nat) :
    isRefund buys creditDay creditAmt = true ↔
      ∃ b ∈ buys, b.1 ≤ creditDay ∧ creditAmt ≤ b.2 := by
  unfold isRefund
  simp [List.any_eq_true]

/-- Exact model of `Payments.Done` (`repay/done.go`). A debt on which nothing is owed has nothing due, on days
that have passed as on days that come, so the day is no part of it. -/
def isDone (marked : Bool) (known : Bool) (owed : Int) (assigned least : Nat) : Bool :=
  if marked then true
  else if known && owed ≤ 0 then true
  else decide (0 < assigned ∧ least ≤ assigned)

/-- **Paying more never makes a due date un-done.** -/
theorem isDone_mono_paid (marked known : Bool) (owed : Int) (least : Nat)
    {p1 p2 : Nat} (h : p1 ≤ p2) :
    isDone marked known owed p1 least = true →
    isDone marked known owed p2 least = true := by
  unfold isDone
  split
  · intro _; rfl
  · split
    · intro _; rfl
    · simp only [decide_eq_true_eq]; omega

/-- **A due date of a debt that is owed (and that nobody marked) is done iff the money assigned to it is positive
and reaches the saved payment.** -/
theorem isDone_iff_assigned_reaches (known : Bool) (owed : Int) (assigned least : Nat)
    (howed : known = true → 0 < owed) :
    isDone false known owed assigned least = true ↔ (0 < assigned ∧ least ≤ assigned) := by
  unfold isDone
  have hcond : (known && decide (owed ≤ 0)) = false := by
    cases known with
    | false => rfl
    | true => have := howed rfl; simp; omega
  simp [hcond]

/-- **The open bills of a debt (`Household.payOff`, `repay/payoff.go`).** Each is paid on its day: `charge` is what
is booked with it when something is owed still (interest, and taxes), `ask` what it asks for by itself. It asks for
no more than what is owed then. The result is what each asks for, and what is owed after the last one. -/
def payOff (owed : Nat) : List (Nat × Nat) → List Nat × Nat
  | [] => ([], owed)
  | (charge, ask) :: rest =>
    let due := if owed = 0 then 0 else owed + charge
    let pay := min ask due
    let (pays, left) := payOff (due - pay) rest
    (pay :: pays, left)

/-- **Once a debt is paid off, no bill of it asks for anything.** -/
theorem payOff_zero : ∀ bills : List (Nat × Nat), payOff 0 bills = (bills.map fun _ => 0, 0)
  | [] => rfl
  | b :: rest => by simp [payOff, payOff_zero rest]

/-- **Together the bills ask for no more than what pays the debt off**, with everything that is booked by then. -/
theorem payOff_sum_le : ∀ (owed : Nat) (bills : List (Nat × Nat)),
    (payOff owed bills).1.sum + (payOff owed bills).2 ≤ owed + (bills.map Prod.fst).sum
  | _, [] => by simp [payOff]
  | owed, (charge, ask) :: rest => by
    have ih := payOff_sum_le ((if owed = 0 then 0 else owed + charge) - min ask (if owed = 0 then 0 else owed + charge)) rest
    simp only [payOff, List.sum_cons, List.map_cons]
    split at ih <;> split <;> omega

/-- **No bill asks for more than it asks for by itself.** -/
theorem payOff_le_ask : ∀ (owed : Nat) (bills : List (Nat × Nat)),
    ∀ p ∈ (payOff owed bills).1.zip (bills.map Prod.snd), p.1 ≤ p.2
  | _, [], p, h => by simp [payOff] at h
  | owed, (charge, ask) :: rest, p, h => by
    simp only [payOff, List.map_cons, List.zip_cons_cons, List.mem_cons] at h
    rcases h with rfl | h
    · exact Nat.min_le_left ..
    · exact payOff_le_ask _ rest p h

/-- **A debt that is owed after all of them left every bill as it was.** Only the one that pays it off is smaller. -/
theorem payOff_owed_asks_whole : ∀ (owed : Nat) (bills : List (Nat × Nat)),
    0 < (payOff owed bills).2 → (payOff owed bills).1 = bills.map Prod.snd
  | _, [], _ => by simp [payOff]
  | owed, (charge, ask) :: rest, h => by
    simp only [payOff, List.map_cons] at h ⊢
    by_cases hz : (if owed = 0 then 0 else owed + charge) ≤ ask
    · rw [Nat.min_eq_right hz, Nat.sub_self, payOff_zero] at h
      exact absurd h (by simp)
    · rw [payOff_owed_asks_whole _ rest h, Nat.min_eq_left (by omega)]

/-- One monthly step in `Payments.allocate` (`repay/assign.go`), partitioning `[due, nextDue)` into:
1. `[due, graceEnd]` — for `due`, eligible for `PaidOn`, or for `nextDue` once `due` is paid;
2. `[graceEnd + 1, nextOpens - 1]` — exclusively for `due`, late;
3. `[nextOpens, nextDue - 1]` — overlap zone: fills what is missing for `due` first, the rest goes to
   `nextDue`, or to the one after it once `nextDue` is paid. -/
structure DueSlot where
  due : Nat
  graceEnd : Nat
  nextOpens : Nat
  nextDue : Nat
  marked : Bool
  recordsCover : Bool
  owedPositive : Bool
  /-- The day of the payment with which a marked one was paid, or none when it was only marked. -/
  paidWith : Option Nat := none
  /-- The same for `nextDue`. -/
  nextPaidWith : Option Nat := none
  /-- The day on which the statement before `nextDue` is closed, and the one after it. None for a debt without
  statements, and a day that never comes when nobody knows it. -/
  closed : Option Nat := none
  nextClosed : Option Nat := none
  deriving DecidableEq, Repr

/-- Whether a day is after the payment that settled a due date. -/
def tooLate (settledOn : Option Nat) (day : Nat) : Bool :=
  match settledOn with
  | some on => decide (on < day)
  | none => false

/-- Assigned total, the part of it that came in the days of the due date, and the `PaidOn` day. -/
structure AssignedShare where
  paid : Nat := 0
  inDays : Nat := 0
  paidOn : Option Nat := none
  deriving DecidableEq, Repr, Inhabited

/-- Exact model of `assigning.give` (`repay/assign.go`). -/
def AssignedShare.add (s : AssignedShare) (target day amt : Nat) (inDays : Bool) : AssignedShare where
  paid := s.paid + amt
  inDays := if inDays then s.inDays + amt else s.inDays
  paidOn := match s.paidOn with
    | some d => some d
    | none => if inDays && decide (target ≤ s.inDays + amt) then some day else none

/-- Exact model of `assigning.full` (`repay/assign.go`) for one amount all the time: a due date was paid before
a day. Without an amount nobody knows whether it was paid in full. -/
def paidBefore (target : Nat) (settledOn : Option Nat) (s : AssignedShare) (day : Nat) : Bool :=
  decide (0 < s.paid) && (decide (0 < target ∧ target ≤ s.paid) || tooLate settledOn day)

/-- Whether the statement before a due date was closed before a day (`Payments.closed`). -/
def closedBefore (statement : Option Nat) (day : Nat) : Bool :=
  match statement with
  | some closed => decide (closed < day)
  | none => true

/-- What the due date of a slot, the next one and the one after that got, and the payments that came in the
days of a due date that was paid, each with that due date. -/
structure Given where
  cur : AssignedShare := {}
  nxt : AssignedShare := {}
  aft : AssignedShare := {}
  passed : List (Nat × Nat × Nat) := []
  deriving DecidableEq, Repr, Inhabited

/-- Everything that was given. -/
def Given.total (g : Given) : Nat := g.cur.paid + g.nxt.paid + g.aft.paid

/-- Exact model of `Payments.wantsLate` (`repay/assign.go`) for one amount all the time. -/
def wantsLate (slot : DueSlot) (paidSoFar target : Nat) : Bool :=
  if target = 0 && 0 < paidSoFar then false
  else if 0 < target && target ≤ paidSoFar then false
  else if paidSoFar = 0 && !slot.recordsCover then false
  else if !slot.owedPositive then false
  else !slot.marked || slot.paidWith.isSome

/-- Whether a payment of the days `[lo, hi)`. -/
def isIn (lo hi : Nat) (p : Nat × Nat) : Bool := decide (0 < p.2 ∧ lo ≤ p.1 ∧ p.1 < hi)

/-- Bands 1 and 2: the days `[due, nextOpens)`. -/
def stepOwn (slot : DueSlot) (target : Nat) (g : Given) (p : Nat × Nat) : Given :=
  if isIn slot.due slot.nextOpens p then
    if slot.graceEnd < p.1 then { g with cur := g.cur.add target p.1 p.2 false }
    else if closedBefore slot.closed p.1 && paidBefore target slot.paidWith g.cur p.1 then
      { g with nxt := g.nxt.add target p.1 p.2 true, passed := (slot.due, p) :: g.passed }
    else { g with cur := g.cur.add target p.1 p.2 true }
  else g

/-- What the due date of a slot still takes of a payment in the overlap zone (`assigning.fill`). -/
def forPrev (slot : DueSlot) (target : Nat) (wantsPrev : Bool) (g : Given) (p : Nat × Nat) : Nat :=
  if !wantsPrev || tooLate slot.paidWith p.1 then 0
  else if target = 0 then (if g.cur.paid = 0 then p.2 else 0)
  else min p.2 (target - g.cur.paid)

/-- Band 3: the overlap zone `[nextOpens, nextDue)`. Nothing from after the payment that settled `due` is for it. -/
def stepZone (slot : DueSlot) (target : Nat) (wantsPrev : Bool) (g : Given) (p : Nat × Nat) : Given :=
  if isIn slot.nextOpens slot.nextDue p then
    let late := forPrev slot target wantsPrev g p
    let g' := if late = 0 then g else { g with cur := g.cur.add target p.1 late false }
    if p.2 - late = 0 then g'
    else if closedBefore slot.nextClosed p.1 && paidBefore target slot.nextPaidWith g.nxt p.1 then
      { g' with aft := g.aft.add target p.1 (p.2 - late) true, passed := (slot.nextDue, p) :: g.passed }
    else { g' with nxt := g.nxt.add target p.1 (p.2 - late) true }
  else g

/-- One due date after the other: first its own days, then the overlap zone (`assigning.due`). -/
def assignDue (slot : DueSlot) (target : Nat) (g : Given) (pays : List (Nat × Nat)) : Given :=
  let own := pays.foldl (stepOwn slot target) g
  pays.foldl (stepZone slot target (wantsLate slot own.cur.paid target)) own

/-- Sum of payment amounts whose calendar day lies in `[lo, hi)`. -/
def inflowIn (lo hi : Nat) : List (Nat × Nat) → Nat
  | [] => 0
  | p :: rest => (if isIn lo hi p then p.2 else 0) + inflowIn lo hi rest

theorem stepOwn_total (slot : DueSlot) (target : Nat) (g : Given) (p : Nat × Nat) :
    (stepOwn slot target g p).total = g.total + (if isIn slot.due slot.nextOpens p then p.2 else 0) := by
  unfold stepOwn Given.total
  split
  · split
    · simp only [AssignedShare.add]; omega
    · split <;> simp only [AssignedShare.add] <;> omega
  · rfl

theorem forPrev_le (slot : DueSlot) (target : Nat) (wantsPrev : Bool) (g : Given) (p : Nat × Nat) :
    forPrev slot target wantsPrev g p ≤ p.2 := by
  unfold forPrev
  split
  · omega
  · split
    · split <;> omega
    · omega

theorem stepZone_total (slot : DueSlot) (target : Nat) (wantsPrev : Bool) (g : Given) (p : Nat × Nat) :
    (stepZone slot target wantsPrev g p).total = g.total + (if isIn slot.nextOpens slot.nextDue p then p.2 else 0) := by
  have hle := forPrev_le slot target wantsPrev g p
  unfold stepZone Given.total
  split
  · dsimp only
    generalize forPrev slot target wantsPrev g p = late at hle ⊢
    split <;> split <;> (try split) <;> (try simp only [AssignedShare.add]) <;> omega
  · rfl

private theorem fold_total (step : Given → Nat × Nat → Given) (lo hi : Nat)
    (h : ∀ g p, (step g p).total = g.total + (if isIn lo hi p then p.2 else 0)) (pays : List (Nat × Nat)) :
    ∀ g, (pays.foldl step g).total = g.total + inflowIn lo hi pays := by
  induction pays with
  | nil => intro g; rfl
  | cons p rest ih =>
    intro g
    rw [List.foldl_cons, ih, h,
      show inflowIn lo hi (p :: rest) = (if isIn lo hi p then p.2 else 0) + inflowIn lo hi rest from rfl]
    omega

private theorem inflowIn_split (lo mid hi : Nat) (h1 : lo ≤ mid) (h2 : mid ≤ hi)
    (pays : List (Nat × Nat)) :
    inflowIn lo mid pays + inflowIn mid hi pays = inflowIn lo hi pays := by
  induction pays with
  | nil => rfl
  | cons p rest ih =>
    unfold inflowIn isIn
    simp only [decide_eq_true_eq]
    split <;> split <;> split <;> omega

private theorem inflowIn_le_total (lo hi : Nat) (pays : List (Nat × Nat)) :
    inflowIn lo hi pays ≤ (pays.map Prod.snd).sum := by
  induction pays with
  | nil => simp [inflowIn]
  | cons p rest ih =>
    unfold inflowIn
    simp only [List.map_cons, List.sum_cons]
    split <;> omega

/-- **Everything that comes from one due date to the next is given, once.** -/
theorem assignDue_total (slot : DueSlot) (target : Nat) (g : Given) (pays : List (Nat × Nat))
    (h1 : slot.due ≤ slot.nextOpens) (h2 : slot.nextOpens ≤ slot.nextDue) :
    (assignDue slot target g pays).total = g.total + inflowIn slot.due slot.nextDue pays := by
  unfold assignDue
  dsimp only
  rw [fold_total _ _ _ (stepZone_total slot target _), fold_total _ _ _ (stepOwn_total slot target)]
  have := inflowIn_split slot.due slot.nextOpens slot.nextDue h1 h2 pays
  omega

/-- Single-pass oldest-first payment assignment across a contiguous chain of monthly due dates
(`Payments.allocate`, `repay/assign.go`): the shares of the slots, of the two due dates after them, and the
payments that were passed on. -/
def assignLoop (target : Nat) (pays : List (Nat × Nat)) :
    Given → List DueSlot → List AssignedShare × List (Nat × Nat × Nat)
  | g, [] => ([g.cur, g.nxt, g.aft], g.passed)
  | g, slot :: rest =>
    let done := assignDue slot target g pays
    let (shares, passed) := assignLoop target pays ⟨done.nxt, done.aft, {}, done.passed⟩ rest
    (done.cur :: shares, passed)

def assignSchedule (target : Nat) (pays : List (Nat × Nat)) (slots : List DueSlot) : List AssignedShare :=
  (assignLoop target pays {} slots).1

/-- Contiguity invariant of monthly due-date slots: each slot has `due ≤ nextOpens ≤ nextDue`,
and consecutive slots meet at `s1.nextDue = s2.due`. -/
def ContiguousSlots : Nat → List DueSlot → Prop
  | _, [] => True
  | start, s :: rest =>
    s.due = start ∧ s.due ≤ s.nextOpens ∧ s.nextOpens ≤ s.nextDue ∧ ContiguousSlots s.nextDue rest

private theorem assignLoop_le (target : Nat) (pays : List (Nat × Nat)) :
    ∀ (slots : List DueSlot) (start : Nat) (g : Given), ContiguousSlots start slots →
      ∃ stop, start ≤ stop ∧
        ((assignLoop target pays g slots).1.map AssignedShare.paid).sum = g.total + inflowIn start stop pays := by
  intro slots
  induction slots with
  | nil =>
    intro start g _
    refine ⟨start, Nat.le_refl _, ?_⟩
    have none : inflowIn start start pays = 0 := by
      have := inflowIn_split start start start (Nat.le_refl _) (Nat.le_refl _) pays
      omega
    simp [assignLoop, none, Given.total]
    omega
  | cons s rest ih =>
    intro start g ⟨hdue, h1, h2, hrest⟩
    subst hdue
    obtain ⟨stop, hle, hsum⟩ := ih s.nextDue ⟨(assignDue s target g pays).nxt, (assignDue s target g pays).aft, {}, (assignDue s target g pays).passed⟩ hrest
    refine ⟨stop, by omega, ?_⟩
    have hd := assignDue_total s target g pays h1 h2
    have hsp := inflowIn_split s.due s.nextDue stop (by omega) hle pays
    unfold assignLoop
    simp only [List.map_cons, List.sum_cons]
    simp only [Given.total] at hsum hd ⊢
    omega

/-- **Money given to different due dates adds up to at most what came in (nothing is given twice).** -/
theorem assignSchedule_sum_le_inflow (target : Nat) (pays : List (Nat × Nat))
    (start : Nat) (slots : List DueSlot) (hcont : ContiguousSlots start slots) :
    ((assignSchedule target pays slots).map AssignedShare.paid).sum ≤ (pays.map Prod.snd).sum := by
  obtain ⟨stop, _, h⟩ := assignLoop_le target pays slots start {} hcont
  have hle := inflowIn_le_total start stop pays
  have h0 : ({} : Given).total = 0 := rfl
  unfold assignSchedule
  omega

/-- Nothing of the overlap zone stays with a due date that wants none of it. -/
private theorem zone_free (slot : DueSlot) (target : Nat) (wantsPrev : Bool) (pays : List (Nat × Nat))
    (hfree : wantsPrev = false ∨ ∀ p ∈ pays, tooLate slot.paidWith p.1 = true) :
    ∀ g, (pays.foldl (stepZone slot target wantsPrev) g).cur = g.cur := by
  induction pays with
  | nil => intro g; rfl
  | cons p rest ih =>
    intro g
    rw [List.foldl_cons, ih (hfree.imp id fun h q hq => h q (List.mem_cons_of_mem _ hq))]
    have hz : forPrev slot target wantsPrev g p = 0 := by
      unfold forPrev
      have : (!wantsPrev || tooLate slot.paidWith p.1) = true := by
        rcases hfree with h | h
        · simp [h]
        · simp [h p (List.mem_cons_self ..)]
      simp [this]
    unfold stepZone
    simp only [hz, ↓reduceIte]
    split
    · split
      · rfl
      · split <;> rfl
    · rfl

private theorem zone_free_total (slot : DueSlot) (target : Nat) (wantsPrev : Bool) (pays : List (Nat × Nat))
    (hfree : wantsPrev = false ∨ ∀ p ∈ pays, tooLate slot.paidWith p.1 = true) (g : Given) :
    let res := pays.foldl (stepZone slot target wantsPrev) g
    res.cur = g.cur ∧ res.nxt.paid + res.aft.paid = g.nxt.paid + g.aft.paid + inflowIn slot.nextOpens slot.nextDue pays := by
  have hc := zone_free slot target wantsPrev pays hfree g
  have ht := fold_total _ _ _ (stepZone_total slot target wantsPrev) pays g
  dsimp only
  refine ⟨hc, ?_⟩
  simp only [Given.total, hc] at ht
  omega

/-- **Self-healing (mark paid):** marking `d(k)` as paid, when no payment came on that day, makes nothing missing for `d(k)`, so every
cent in the overlap zone `[opens(d(k+1)), d(k+1))` goes to the due dates after it. -/
theorem mark_ends_shift (slot : DueSlot) (g : Given) (target : Nat) (pays : List (Nat × Nat))
    (hmarked : slot.marked = true) (hno : slot.paidWith = none) :
    wantsLate slot g.cur.paid target = false ∧
    let res := pays.foldl (stepZone slot target (wantsLate slot g.cur.paid target)) g
    res.cur = g.cur ∧ res.nxt.paid + res.aft.paid = g.nxt.paid + g.aft.paid + inflowIn slot.nextOpens slot.nextDue pays := by
  have hwl : wantsLate slot g.cur.paid target = false := by
    unfold wantsLate
    repeat (first | rfl | split)
    simp [hmarked, hno]
  exact ⟨hwl, zone_free_total slot target _ pays (.inl hwl) g⟩

/-- **Money from after the payment that settled a due date is for those after it:** all of it. -/
theorem after_the_payment_is_free (slot : DueSlot) (on target : Nat) (g : Given) (pays : List (Nat × Nat))
    (hon : slot.paidWith = some on) (hafter : ∀ p ∈ pays, on < p.1) :
    let res := pays.foldl (stepZone slot target (wantsLate slot g.cur.paid target)) g
    res.cur = g.cur ∧ res.nxt.paid + res.aft.paid = g.nxt.paid + g.aft.paid + inflowIn slot.nextOpens slot.nextDue pays :=
  zone_free_total slot target _ pays (.inr fun p hp => by simp [tooLate, hon, hafter p hp]) g

/-- **A late payment that settled a due date does not pay the next one as well:** what it still asked for stays
with it, whether it was marked or not, and only the rest moves on. -/
theorem a_late_payment_stays (slot : DueSlot) (g : Given) (target day amt : Nat)
    (hon : slot.paidWith = some day) (howed : slot.owedPositive = true) (hrec : slot.recordsCover = true)
    (hleft : g.cur.paid < target) (hamt : 0 < amt) (hlo : slot.nextOpens ≤ day) (hhi : day < slot.nextDue) :
    let res := stepZone slot target (wantsLate slot g.cur.paid target) g (day, amt)
    res.cur.paid = min target (g.cur.paid + amt) ∧
    res.nxt.paid + res.aft.paid = g.nxt.paid + g.aft.paid + (g.cur.paid + amt - min target (g.cur.paid + amt)) := by
  have hwl : wantsLate slot g.cur.paid target = true := by
    unfold wantsLate
    simp [hon, howed, hrec, show ¬(target = 0) by omega, show ¬(target ≤ g.cur.paid) by omega]
  have hin : isIn slot.nextOpens slot.nextDue (day, amt) = true := by simp [isIn, hamt, hlo, hhi]
  have hfp : forPrev slot target true g (day, amt) = min amt (target - g.cur.paid) := by
    simp [forPrev, tooLate, hon, show ¬(target = 0) by omega]
  have ht := stepZone_total slot target (wantsLate slot g.cur.paid target) g (day, amt)
  rw [hin] at ht
  have hc : (stepZone slot target (wantsLate slot g.cur.paid target) g (day, amt)).cur.paid = min target (g.cur.paid + amt) := by
    rw [hwl]
    unfold stepZone
    simp only [hin, ↓reduceIte, hfp]
    rw [ite_eq_right (show ¬(min amt (target - g.cur.paid) = 0) by omega)]
    split
    · simp only [AssignedShare.add]; omega
    · split <;> simp only [AssignedShare.add] <;> omega
  dsimp only
  refine ⟨hc, ?_⟩
  simp only [Given.total, hc, ↓reduceIte] at ht
  omega

/-- **A due date that is paid by the end of its own days wants nothing of the overlap zone**, so every cent of it
goes to the due dates after it. -/
theorem paid_in_its_days_ends_shift (slot : DueSlot) (target : Nat) (g : Given) (pays : List (Nat × Nat))
    (hpaid : 0 < g.cur.paid ∧ target ≤ g.cur.paid) :
    wantsLate slot g.cur.paid target = false ∧
    let res := pays.foldl (stepZone slot target (wantsLate slot g.cur.paid target)) g
    res.cur = g.cur ∧ res.nxt.paid + res.aft.paid = g.nxt.paid + g.aft.paid + inflowIn slot.nextOpens slot.nextDue pays := by
  have hwl : wantsLate slot g.cur.paid target = false := by
    unfold wantsLate
    by_cases ht : target = 0
    · simp [ht, hpaid.1]
    · simp [ht, hpaid.2, show 0 < target by omega]
  exact ⟨hwl, zone_free_total slot target _ pays (.inl hwl) g⟩

/-- **Once a due date is paid, what comes next in its days belongs to the next one**, all of it, when nothing
has a statement that is still open. -/
theorem after_paid_is_for_the_next (slot : DueSlot) (target : Nat) (g : Given) (day amt : Nat)
    (hpaid : 0 < target ∧ target ≤ g.cur.paid) (hopen : slot.closed = none)
    (hamt : 0 < amt) (hlo : slot.due ≤ day) (hhi : day < slot.nextOpens) (hgrace : day ≤ slot.graceEnd) :
    let res := stepOwn slot target g (day, amt)
    res.cur = g.cur ∧ res.nxt.paid = g.nxt.paid + amt ∧ res.aft = g.aft := by
  have hin : isIn slot.due slot.nextOpens (day, amt) = true := by simp [isIn, hamt, hlo, hhi]
  simp [stepOwn, hin, Nat.not_lt.mpr hgrace, closedBefore, hopen, paidBefore, hpaid.1, hpaid.2,
    show 0 < g.cur.paid by omega, AssignedShare.add]

/-- **Without an amount nothing moves on:** nobody knows then whether a second payment is for the next due date,
so that one stays open, and is missed when nothing comes in its days. -/
theorem without_an_amount_nothing_moves_on (slot : DueSlot) (g : Given) (day amt : Nat) (hno : slot.paidWith = none) :
    (stepOwn slot 0 g (day, amt)).nxt = g.nxt := by
  unfold stepOwn
  split
  · split
    · rfl
    · simp [paidBefore, tooLate, hno]
  · rfl

/-- **It never goes further ahead than that:** in its own days nothing reaches the due date after the next. -/
theorem own_days_reach_only_the_next (slot : DueSlot) (target : Nat) (pays : List (Nat × Nat)) :
    ∀ g, (pays.foldl (stepOwn slot target) g).aft = g.aft := by
  induction pays with
  | nil => intro g; rfl
  | cons p rest ih =>
    intro g
    rw [List.foldl_cons, ih]
    unfold stepOwn
    split
    · split
      · rfl
      · split <;> rfl
    · rfl

/-- **As long as a due date is not paid, what comes in its days is its own:** a part never moves on. -/
theorem before_paid_is_its_own (slot : DueSlot) (target : Nat) (g : Given) (day amt : Nat)
    (hleft : g.cur.paid < target) (hno : slot.paidWith = none)
    (hamt : 0 < amt) (hlo : slot.due ≤ day) (hhi : day < slot.nextOpens) :
    let res := stepOwn slot target g (day, amt)
    res.cur.paid = g.cur.paid + amt ∧ res.nxt = g.nxt ∧ res.aft = g.aft := by
  have hin : isIn slot.due slot.nextOpens (day, amt) = true := by simp [isIn, hamt, hlo, hhi]
  have hnot : paidBefore target slot.paidWith g.cur day = false := by
    simp [paidBefore, tooLate, hno, show ¬(target ≤ g.cur.paid) by omega]
  unfold stepOwn
  simp only [hin, ↓reduceIte, hnot, Bool.and_false, Bool.false_eq_true]
  split <;> simp [AssignedShare.add]

/-- **No double-counting on a late payment (replaces the old overlap bug):**
When `d(k)` is judged (covered by records, owed positive, unmarked) and unpaid before `opens(d(k+1))`,
a single late payment of `least > 0` on day `d(k) + 6` gives `least` to `d(k)` (`Done(d(k)) = true`)
and `0` to `d(k+1)` (`Done(d(k+1)) = false`). -/
theorem late_single_payment_pays_one_due_only (dueDay ym least : Nat)
    (hd1 : 1 ≤ dueDay) (hd31 : dueDay ≤ 31) (hl : 0 < least) :
    let dCurr := dueSerial dueDay ym
    let dNext := dueSerial dueDay (ym + 1)
    let payDay := dCurr + graceDays + 1
    let slot : DueSlot := { due := dCurr, graceEnd := dCurr + graceDays, nextOpens := opensDay dCurr none, nextDue := dNext, marked := false, recordsCover := true, owedPositive := true }
    let res := assignDue slot least {} [(payDay, least)]
    res.cur.paid = least ∧ res.nxt.paid = 0 ∧
    isDone false true 1 res.cur.paid least = true ∧
    isDone false true 1 res.nxt.paid least = false := by
  have h12 := dueSerial_step_ge_25 dueDay ym hd1 hd31
  have hop : opensDay (dueSerial dueDay ym) none = dueSerial dueDay ym + graceDays + 1 := by
    simp [opensDay, graceDays]
  have hlt : dueSerial dueDay ym + graceDays + 1 < dueSerial dueDay (ym + 1) := by
    unfold graceDays; omega
  dsimp only
  rw [hop]
  generalize dueSerial dueDay ym = d at *
  generalize dueSerial dueDay (ym + 1) = e at *
  have h1 : isIn d (d + graceDays + 1) (d + graceDays + 1, least) = false := by simp [isIn]
  have h2 : isIn (d + graceDays + 1) e (d + graceDays + 1, least) = true := by simp [isIn, hl, hlt]
  simp [assignDue, stepOwn, stepZone, h1, h2, wantsLate, forPrev, tooLate, AssignedShare.add, isDone, hl,
    show ¬(least = 0) by omega, show ¬(least ≤ 0) by omega]

private theorem add_paidOn (s : AssignedShare) (target day amt : Nat) (inDays : Bool) (d : Nat)
    (h : (s.add target day amt inDays).paidOn = some d) : s.paidOn = some d ∨ inDays = true ∧ d = day := by
  unfold AssignedShare.add at h
  cases hp : s.paidOn with
  | some x => simp only [hp] at h; exact .inl h
  | none =>
    simp only [hp] at h
    split at h
    · rename_i hc
      simp only [Bool.and_eq_true] at hc
      exact .inr ⟨hc.1, (Option.some.inj h).symm⟩
    · cases h

/-- **Whenever `PaidOn` returns a day, a payment of the due date's own days `[From, To]` was made on it, or one
that came in the days of the due date before, which was paid.** -/
theorem assignDue_paidOn_in_window (slot : DueSlot) (target : Nat) (pays : List (Nat × Nat)) (g : Given)
    (hop : slot.due ≤ slot.nextOpens) :
    let res := assignDue slot target g pays
    (∀ d, res.cur.paidOn = some d → g.cur.paidOn = some d ∨ slot.due ≤ d ∧ d ≤ slot.graceEnd) ∧
    (∀ d, res.nxt.paidOn = some d → g.nxt.paidOn = some d ∨ slot.due ≤ d ∧ d < slot.nextDue ∨ slot.due ≤ d ∧ d ≤ slot.graceEnd) ∧
    (∀ d, res.aft.paidOn = some d → g.aft.paidOn = some d ∨ slot.nextOpens ≤ d ∧ d < slot.nextDue) := by
  let Holds (r : Given) : Prop :=
    (∀ d, r.cur.paidOn = some d → g.cur.paidOn = some d ∨ slot.due ≤ d ∧ d ≤ slot.graceEnd) ∧
    (∀ d, r.nxt.paidOn = some d → g.nxt.paidOn = some d ∨ slot.due ≤ d ∧ d < slot.nextDue ∨ slot.due ≤ d ∧ d ≤ slot.graceEnd) ∧
    (∀ d, r.aft.paidOn = some d → g.aft.paidOn = some d ∨ slot.nextOpens ≤ d ∧ d < slot.nextDue)
  have keep : ∀ (step : Given → Nat × Nat → Given), (∀ r p, Holds r → Holds (step r p)) →
      ∀ (ps : List (Nat × Nat)) r, Holds r → Holds (ps.foldl step r) := by
    intro step h ps
    induction ps with
    | nil => intro r hr; exact hr
    | cons p rest ih => intro r hr; exact ih _ (h r p hr)
  have own : ∀ r p, Holds r → Holds (stepOwn slot target r p) := by
    intro r p ⟨h1, h2, h3⟩
    unfold stepOwn
    split
    · rename_i hin
      simp only [isIn, decide_eq_true_eq] at hin
      split
      · refine ⟨fun d hd => ?_, h2, h3⟩
        rcases add_paidOn _ _ _ _ _ _ hd with h | h
        · exact h1 d h
        · cases h.1
      · rename_i hg
        split
        · refine ⟨h1, fun d hd => ?_, h3⟩
          rcases add_paidOn _ _ _ _ _ _ hd with h | h
          · exact h2 d h
          · exact .inr (.inr ⟨by omega, by omega⟩)
        · refine ⟨fun d hd => ?_, h2, h3⟩
          rcases add_paidOn _ _ _ _ _ _ hd with h | h
          · exact h1 d h
          · exact .inr ⟨by omega, by omega⟩
    · exact ⟨h1, h2, h3⟩
  have zone : ∀ w r p, Holds r → Holds (stepZone slot target w r p) := by
    intro w r p ⟨h1, h2, h3⟩
    unfold stepZone
    split
    · rename_i hin
      simp only [isIn, decide_eq_true_eq] at hin
      dsimp only
      have hcur : ∀ d, (if forPrev slot target w r p = 0 then r
          else { r with cur := r.cur.add target p.1 (forPrev slot target w r p) false }).cur.paidOn = some d →
          g.cur.paidOn = some d ∨ slot.due ≤ d ∧ d ≤ slot.graceEnd := by
        intro d hd
        split at hd
        · exact h1 d hd
        · rcases add_paidOn _ _ _ _ _ _ hd with h | h
          · exact h1 d h
          · cases h.1
      split
      · refine ⟨hcur, ?_, ?_⟩
        · intro d hd; apply h2; split at hd <;> exact hd
        · intro d hd; apply h3; split at hd <;> exact hd
      · split
        · refine ⟨hcur, ?_, fun d hd => ?_⟩
          · intro d hd; apply h2; dsimp only at hd; split at hd <;> exact hd
          · rcases add_paidOn _ _ _ _ _ _ hd with h | h
            · exact h3 d h
            · exact .inr ⟨by omega, by omega⟩
        · refine ⟨hcur, fun d hd => ?_, ?_⟩
          · rcases add_paidOn _ _ _ _ _ _ hd with h | h
            · exact h2 d h
            · exact .inr (.inl ⟨by omega, by omega⟩)
          · intro d hd; apply h3; dsimp only at hd; split at hd <;> exact hd
    · exact ⟨h1, h2, h3⟩
  exact keep _ (zone _) pays _ (keep _ own pays g ⟨fun _ h => .inl h, fun _ h => .inl h, fun _ h => .inl h⟩)

/-! ### 3. Loan interest/escrow booking, `Book.Missing`, `Restate`, `Anchor`, `PartMonths`, `PreviewTermsChange` -/

/-- Exact model of `Book.Charged` (`internal/repay/book.go:92-97`):
for negative stated values `is = -charge` and `stated = -est`, `is ≤ stated - is ∧ is - stated ≥ stated`
is equivalent to `est ≤ 2 * charge ∧ charge ≤ 2 * est` (from half to double). -/
def chargedMatch (charge est : Nat) : Bool :=
  0 < charge && 0 < est && decide (est ≤ 2 * charge ∧ charge ≤ 2 * est)

/-- Exact equivalence with the signed Go inequality `is ≤ stated - is ∧ is - stated ≥ stated`. -/
theorem chargedMatch_iff_signed (charge est : Nat) (hc : 0 < charge) (he : 0 < est) :
    let is_ : Int := -(charge : Int)
    let stated : Int := -(est : Int)
    chargedMatch charge est = true ↔ (is_ ≤ stated - is_ ∧ is_ - stated ≥ stated) := by
  unfold chargedMatch
  simp only [hc, he, decide_true, Bool.true_and, decide_eq_true_eq]
  omega

/-- Taxes and insurance once `payAmt` is paid for a due date (`Book.shares` in `internal/repay/included.go`):
less than the regular payment `max minPay inc` carries none. -/
def includedOf (minPay inc payAmt : Nat) : Nat :=
  if inc = 0 ∨ payAmt < max minPay inc then 0 else inc

/-- **Live payment-share bounds and monotonicity (replacing dead `DebtPay`):**
taxes/insurance never exceeds the payment, zero when none configured, and monotone in payment. -/
theorem includedOf_bounds_and_mono (minPay inc : Nat) {p1 p2 : Nat} (hle : p1 ≤ p2) :
    includedOf minPay inc p1 ≤ p1 ∧
    includedOf minPay inc p1 ≤ inc ∧
    includedOf minPay inc p1 ≤ includedOf minPay inc p2 := by
  unfold includedOf
  split <;> split <;> omega

/-- Which part of a loan payment (`repay.Part`). -/
inductive PartKind where
  | included
  | interest
  deriving DecidableEq, Repr

/-- Kind of transaction row on a loan account. -/
inductive RowKind where
  | payment
  | charge
  | share (k : PartKind)
  | other
  deriving DecidableEq, Repr

/-- One transaction row in `repay.Book.Rows`. -/
structure BookRow where
  id : Nat
  day : Nat
  month : Nat
  kind : RowKind
  stated : Int
  cleared : Bool := false
  isTransfer : Bool := false
  byPerson : Bool := false
  deriving DecidableEq, Repr

def isPaymentRow (r : BookRow) : Bool :=
  r.kind = .payment && r.isTransfer && decide (0 < r.stated)

def isChargeRow (r : BookRow) : Bool :=
  r.kind = .charge && !r.isTransfer && decide (r.stated < 0)

def isShareRow (k : PartKind) (m : Nat) (r : BookRow) : Bool :=
  r.kind = .share k && r.month = m

/-- Sorted unique insertion on `Nat` (matches `slices.Sorted(maps.Keys(...))`). -/
def insertMonth (m : Nat) : List Nat → List Nat
  | [] => [m]
  | x :: xs =>
    if m < x then m :: x :: xs
    else if m = x then x :: xs
    else x :: insertMonth m xs

theorem insertMonth_mem_iff (m y : Nat) (xs : List Nat) :
    y ∈ insertMonth m xs ↔ y = m ∨ y ∈ xs := by
  induction xs with
  | nil => simp [insertMonth]
  | cons x rest ih =>
    unfold insertMonth
    split
    · simp [List.mem_cons]
    · split
      · subst_vars
        simp only [List.mem_cons]
        constructor
        · rintro (rfl | h); exact Or.inl rfl; exact Or.inr (Or.inr h)
        · rintro (rfl | rfl | h); exact Or.inl rfl; exact Or.inl rfl; exact Or.inr h
      · simp only [List.mem_cons, ih]
        constructor
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)

theorem insertMonth_pairwise_lt (m : Nat) :
    ∀ xs : List Nat, List.Pairwise (· < ·) xs → List.Pairwise (· < ·) (insertMonth m xs) := by
  intro xs h
  induction h with
  | nil => simp [insertMonth]
  | @cons x rest hx _ ih =>
    unfold insertMonth
    split
    · rename_i hlt
      exact List.Pairwise.cons (by
        intro y hy
        rcases List.mem_cons.mp hy with rfl | hy'
        · exact hlt
        · exact Nat.lt_trans hlt (hx y hy')) (List.Pairwise.cons hx ‹_›)
    · split
      · exact List.Pairwise.cons hx ‹_›
      · rename_i h1 h2
        exact List.Pairwise.cons (by
          intro y hy
          rcases (insertMonth_mem_iff m y rest).mp hy with rfl | hy'
          · omega
          · exact hx y hy') ih

/-- Exact model of `Book.PartMonths` (`internal/repay/restate.go:30-40`). -/
def partMonths (rows : List BookRow) (k : PartKind) (earliest : Option Nat) (all : Bool) : List Nat :=
  if !all && earliest.isNone then []
  else
    rows.foldl (fun acc r =>
      match r.kind with
      | .share rk =>
        if rk = k && (all || match earliest with | some e => e ≤ r.month | none => false) then
          insertMonth r.month acc
        else acc
      | _ => acc) []

/-- **`PartMonths` returns strictly sorted, duplicate-free months.** -/
theorem partMonths_sorted (rows : List BookRow) (k : PartKind) (earliest : Option Nat) (all : Bool) :
    List.Pairwise (· < ·) (partMonths rows k earliest all) := by
  unfold partMonths
  split
  · exact List.Pairwise.nil
  · suffices h : ∀ acc, List.Pairwise (· < ·) acc →
        List.Pairwise (· < ·) (rows.foldl (fun acc r =>
          match r.kind with
          | .share rk =>
            if rk = k && (all || match earliest with | some e => e ≤ r.month | none => false) then
              insertMonth r.month acc
            else acc
          | _ => acc) acc) by
      exact h [] List.Pairwise.nil
    induction rows with
    | nil => intro acc hacc; exact hacc
    | cons r rest ih =>
      intro acc hacc
      rw [List.foldl_cons]
      apply ih
      cases hk : r.kind with
      | share rk =>
        dsimp only
        by_cases hc : (rk = k && (all || match earliest with | some e => decide (e ≤ r.month) | none => false)) = true
        · rw [ite_eq_left hc]
          exact insertMonth_pairwise_lt r.month acc hacc
        · rw [ite_eq_right hc]
          exact hacc
      | payment => exact hacc
      | charge => exact hacc
      | other => exact hacc

/-- **When `all = false` and `earliest = none`, `PartMonths` returns nothing.** -/
theorem partMonths_empty_when_none (rows : List BookRow) (k : PartKind) :
    partMonths rows k none false = [] := by
  simp [partMonths]

/-- **When `all = false` and `earliest = some e`, every month returned by `PartMonths` is `≥ e`.** -/
theorem partMonths_ge_earliest (rows : List BookRow) (k : PartKind) (e : Nat) :
    ∀ m ∈ partMonths rows k (some e) false, e ≤ m := by
  unfold partMonths
  simp only [Bool.not_false, Option.isNone_some, Bool.and_false, Bool.false_eq_true, ↓reduceIte,
    Bool.false_or]
  suffices h : ∀ acc, (∀ m ∈ acc, e ≤ m) →
      ∀ m ∈ rows.foldl (fun acc r =>
        match r.kind with
        | .share rk => if rk = k && decide (e ≤ r.month) then insertMonth r.month acc else acc
        | _ => acc) acc, e ≤ m by
    exact h [] (by simp)
  induction rows with
  | nil => intro acc hacc m hm; exact hacc m hm
  | cons r rest ih =>
    intro acc hacc
    rw [List.foldl_cons]
    apply ih
    intro m hm
    cases hk : r.kind with
    | share rk =>
      rw [hk] at hm
      dsimp only at hm
      by_cases hc : (rk = k && decide (e ≤ r.month)) = true
      · rw [ite_eq_left hc] at hm
        simp only [Bool.and_eq_true, decide_eq_true_eq] at hc
        rcases (insertMonth_mem_iff r.month m acc).mp hm with rfl | hm'
        · exact hc.2
        · exact hacc m hm'
      · rw [ite_eq_right hc] at hm
        exact hacc m hm
    | payment => rw [hk] at hm; exact hacc m hm
    | charge => rw [hk] at hm; exact hacc m hm
    | other => rw [hk] at hm; exact hacc m hm

/-- Lexicographic comparison matching `repay.ComparePayments` (`restate.go:63-65`): day, then id. -/
def payLt (x y : BookRow) : Bool :=
  x.day < y.day || (x.day = y.day && x.id < y.id)

def pickEarlier (cur : Option BookRow) (cand : BookRow) : Option BookRow :=
  match cur with
  | none => some cand
  | some best => if payLt cand best then some cand else some best

/-- What was paid in the month of `r` up to it, in the order of the payments. A loan without a payment day has
one due date in each calendar month, and its regular payment can come in parts (`Book.byMonth`). -/
def paidUpTo (rows : List BookRow) (r : BookRow) : Nat :=
  ((rows.filter fun x => isPaymentRow x && (x.month = r.month && !payLt r x)).map BookRow.stated).sum.toNat

/-- The payment that an entry goes with. For interest it is the first one of the month (`Book.Anchor`), for
taxes and insurance the one that completes the regular payment (`Book.paidDues`), for a loan without a payment
day. Loans with a due day follow their due dates (`CashFlux.Loans.recalcByDue`, `formal/loans/PaidAhead.tla`),
and taxes and insurance in advance or late are in `formal/loans/TaxesPerDue.tla`. -/
def anchorPayment (rows : List BookRow) (minPay inc : Nat) (k : PartKind) (month : Nat) : Option BookRow :=
  let (first, containing) := rows.foldl (fun (f, c) r =>
    if r.month != month || !isPaymentRow r then (f, c)
    else
      let f' := pickEarlier f r
      let c' := if k = .included && 0 < includedOf minPay inc (paidUpTo rows r)
                then pickEarlier c r else c
      (f', c')) (none, none)
  match containing with
  | some r => some r
  | none => first

/-- **`Anchor` always picks a payment row belonging to `month`.** -/
theorem anchor_is_payment_in_month (rows : List BookRow) (minPay inc : Nat) (k : PartKind) (month : Nat)
    (r : BookRow) (h : anchorPayment rows minPay inc k month = some r) :
    r ∈ rows ∧ r.month = month ∧ isPaymentRow r = true := by
  unfold anchorPayment at h
  suffices hinv : ∀ (rs : List BookRow) (f c : Option BookRow),
      (∀ x, f = some x → x ∈ rows ∧ x.month = month ∧ isPaymentRow x = true) →
      (∀ x, c = some x → x ∈ rows ∧ x.month = month ∧ isPaymentRow x = true) →
      (∀ x ∈ rs, x ∈ rows) →
      let res := rs.foldl (fun (f, c) r =>
        if r.month != month || !isPaymentRow r then (f, c)
        else
          let f' := pickEarlier f r
          let c' := if k = .included && 0 < includedOf minPay inc (paidUpTo rows r)
                    then pickEarlier c r else c
          (f', c')) (f, c)
      (∀ x, res.1 = some x → x ∈ rows ∧ x.month = month ∧ isPaymentRow x = true) ∧
      (∀ x, res.2 = some x → x ∈ rows ∧ x.month = month ∧ isPaymentRow x = true) by
    have ⟨hf, hc⟩ := hinv rows none none (by simp) (by simp) (fun _ hx => hx)
    dsimp only at h hf hc
    cases h2 : (rows.foldl _ (none, none)).2 with
    | some y =>
      rw [h2] at h
      simp only [Option.some.injEq] at h
      subst h
      exact hc y h2
    | none =>
      rw [h2] at h
      exact hf r h
  intro rs
  induction rs with
  | nil => intro f c hf hc _; exact ⟨hf, hc⟩
  | cons hd tl ih =>
    intro f c hf hc hsub
    rw [List.foldl_cons]
    by_cases hskip : (hd.month != month || !isPaymentRow hd) = true
    · simp only [hskip, ↓reduceIte]
      exact ih f c hf hc (fun x hx => hsub x (by simp [hx]))
    · have hkeep : hd.month = month ∧ isPaymentRow hd = true := by
        cases hpay : isPaymentRow hd <;> by_cases hm : hd.month = month <;> simp_all
      simp only [hskip, Bool.false_eq_true, ↓reduceIte]
      apply ih
      · intro x hx
        unfold pickEarlier at hx
        cases f with
        | none =>
          simp only [Option.some.injEq] at hx; subst hx
          exact ⟨hsub hd (by simp), hkeep.1, hkeep.2⟩
        | some b =>
          cases hlt : payLt hd b with
          | true =>
            simp only [hlt, ↓reduceIte, Option.some.injEq] at hx; subst hx
            exact ⟨hsub hd (by simp), hkeep.1, hkeep.2⟩
          | false =>
            simp only [hlt, Bool.false_eq_true, ↓reduceIte] at hx
            exact hf x hx
      · intro x hx
        by_cases hinc : (k = .included && decide (0 < includedOf minPay inc (paidUpTo rows hd))) = true
        · rw [ite_eq_left hinc] at hx
          unfold pickEarlier at hx
          cases c with
          | none =>
            simp only [Option.some.injEq] at hx; subst hx
            exact ⟨hsub hd (by simp), hkeep.1, hkeep.2⟩
          | some b =>
            cases hlt : payLt hd b with
            | true =>
              simp only [hlt, ↓reduceIte, Option.some.injEq] at hx; subst hx
              exact ⟨hsub hd (by simp), hkeep.1, hkeep.2⟩
            | false =>
              simp only [hlt, Bool.false_eq_true, ↓reduceIte] at hx
              exact hc x hx
        · rw [ite_eq_right hinc] at hx
          exact hc x hx
      · intro x hx; exact hsub x (by simp [hx])

/-- Exact model of `Book.Rows` with its loan configuration (supports dated/mid-month rate changes
via `rateOn : Nat → Nat` returning APR in basis points on any calendar day). -/
structure LoanBook where
  opening : Int -- signed stated opening balance (negative when money is owed)
  confirmedDay : Nat
  minPay : Nat
  includes : Nat
  rateOn : Nat → Nat -- calendar day -> APR in bps (0 = 0% or unknown)
  rows : List BookRow

/-- Stated balance through `throughDay` (matching `ledger.BalanceThrough`). -/
def balanceThrough (b : LoanBook) (throughDay : Nat) : Int :=
  b.opening + ((b.rows.filter fun r => r.day ≤ throughDay).map BookRow.stated).sum

/-- Total stated balance across all rows. -/
def totalBalance (b : LoanBook) : Int :=
  b.opening + (b.rows.map BookRow.stated).sum

/-- Current owed balance (`-statedBalance`, negative when overpaid / in favor). -/
def currentOwed (b : LoanBook) : Int :=
  -totalBalance b

/-- Exact model of `Book.Charged` on `b.rows` in `month`. -/
def bookCharged (b : LoanBook) (month est : Nat) : Bool :=
  b.rows.any fun r => r.month = month && isChargeRow r && chargedMatch (-r.stated).toNat est

/-- Latest prior payment day before `payDay` and after `b.confirmedDay` (or `b.confirmedDay`). -/
def priorSince (b : LoanBook) (payDay : Nat) : Nat × Nat :=
  b.rows.foldl (fun (bestDay, bestMonth) r =>
    if isPaymentRow r && r.day < payDay && bestDay < r.day then (r.day, r.month)
    else (bestDay, bestMonth)) (b.confirmedDay, if b.confirmedDay = 0 then 0 else b.confirmedDay / 100)

/-- Exact model of `Book.Interest` (`internal/repay/book.go:101-126`).
Here `monthOfDay` maps a day to its calendar month index (e.g. `ym = y*12 + (m-1)`), and
`confirmedMonth` is the calendar month index of `confirmedDay` when `confirmedDay > 0`. -/
def bookInterest (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow) : Nat :=
  let apr := b.rateOn pay.day
  if apr = 0 then 0
  else
    let before := balanceThrough b (pay.day - 1)
    let owed : Int := -before
    if owed ≤ 0 then 0
    else
      let (sinceDay, sinceMonth) := b.rows.foldl (fun (bestDay, bestMonth) r =>
        if isPaymentRow r && r.day < pay.day && bestDay < r.day then (r.day, r.month)
        else (bestDay, bestMonth)) (b.confirmedDay, confirmedMonth)
      let months := if sinceDay = 0 then 1 else max 1 (pay.month - sinceMonth)
      Loans.since apr 120000 months owed.toNat

/-- **Zero APR or zero owed always yields zero interest** (live counterpart to `DebtPay.amortized_zero_apr`
and `amortized_zero_balance`). -/
theorem bookInterest_zero_apr (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow)
    (hz : b.rateOn pay.day = 0) :
    bookInterest confirmedMonth b pay = 0 := by
  unfold bookInterest
  simp [hz]

theorem bookInterest_zero_owed (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow)
    (hbal : 0 ≤ balanceThrough b (pay.day - 1)) :
    bookInterest confirmedMonth b pay = 0 := by
  unfold bookInterest
  dsimp only
  by_cases ha : b.rateOn pay.day = 0
  · rw [ite_eq_left ha]
  · rw [ite_eq_right ha]
    have hle : -balanceThrough b (pay.day - 1) ≤ 0 := by omega
    rw [ite_eq_left hle]

/-- Exact model of `part.Of` (`InterestPart` or `IncludedPart`). -/
def partAmount (confirmedMonth : Nat) (k : PartKind) (b : LoanBook) (pay : BookRow) : Nat :=
  match k with
  | .included => includedOf b.minPay b.includes (paidUpTo b.rows pay)
  | .interest => bookInterest confirmedMonth b pay

/-- The amount of an entry that is brought up to date: interest is worked out anew, and taxes and insurance stay
as they were booked, because a new amount counts for the due dates after it (`Book.restateIncluded`). -/
def restatedAmount (confirmedMonth : Nat) (k : PartKind) (without : LoanBook) (entry pay : BookRow) : Nat :=
  match k with
  | .included => (-entry.stated).toNat
  | .interest => bookInterest confirmedMonth without pay

/-- Removes the first share row matching `(k, month)` from `rows`. -/
def removeShare (k : PartKind) (month : Nat) : List BookRow → List BookRow
  | [] => []
  | r :: rest =>
    if isShareRow k month r then rest else r :: removeShare k month rest

/-- Replaces the first share row matching `(k, month)` with `updated`. -/
def replaceShare (k : PartKind) (month : Nat) (updated : BookRow) : List BookRow → List BookRow
  | [] => []
  | r :: rest =>
    if isShareRow k month r then updated :: rest else r :: replaceShare k month updated rest

/-- Exact model of `Book.Restate` and `Book.restateIncluded` (`internal/repay`). Returns `(changed, newBook)`. An entry
that comes to nothing stays with an amount of zero, so that it comes back with the rate; only the charge
of the lender takes its place. -/
def restateMonth (confirmedMonth : Nat) (k : PartKind) (month : Nat) (b : LoanBook) : Bool × LoanBook :=
  match b.rows.find? (isShareRow k month) with
  | none => (false, b)
  | some entry =>
    if entry.cleared || entry.isTransfer || entry.byPerson || entry.day < b.confirmedDay then
      (false, b)
    else
      match anchorPayment b.rows b.minPay b.includes k month with
      | none => (false, b)
      | some pay =>
        if pay.day < b.confirmedDay then (false, b)
        else
          let without : LoanBook := { b with rows := removeShare k month b.rows }
          let amt := restatedAmount confirmedMonth k without entry pay
          if 0 < amt && bookCharged without month amt then
            (true, without)
          else
            let updated : BookRow := { entry with day := pay.day, stated := -(amt : Int) }
            if entry.stated = updated.stated && entry.day = updated.day then
              (false, b)
            else
              (true, { b with rows := replaceShare k month updated b.rows })

/-- **`Restate` never alters a protected entry** (statement-matched/cleared, converted to a transfer,
corrected by a person, or before the confirmed date). -/
theorem restate_preserves_protected (confirmedMonth : Nat) (k : PartKind) (month : Nat)
    (b : LoanBook) (entry : BookRow)
    (hfind : b.rows.find? (isShareRow k month) = some entry)
    (hprot : entry.cleared = true ∨ entry.isTransfer = true ∨ entry.byPerson = true ∨ entry.day < b.confirmedDay) :
    restateMonth confirmedMonth k month b = (false, b) := by
  unfold restateMonth
  rw [hfind]
  have hcond : (entry.cleared || entry.isTransfer || entry.byPerson || decide (entry.day < b.confirmedDay)) = true := by
    rcases hprot with h | h | h | h <;> simp [h]
  simp [hcond]

private theorem removeShare_replaceShare (k : PartKind) (month : Nat) (updated : BookRow)
    (hu : isShareRow k month updated = true) :
    ∀ rows : List BookRow, removeShare k month (replaceShare k month updated rows) = removeShare k month rows
  | [] => rfl
  | r :: rest => by
    unfold replaceShare
    cases h : isShareRow k month r with
    | true => simp [removeShare, hu, h]
    | false =>
      simp only [Bool.false_eq_true, ↓reduceIte, removeShare, h]
      exact congrArg (List.cons r) (removeShare_replaceShare k month updated hu rest)

private theorem find_replaceShare (k : PartKind) (month : Nat) (updated : BookRow)
    (hu : isShareRow k month updated = true) :
    ∀ (rows : List BookRow) (entry : BookRow),
      rows.find? (isShareRow k month) = some entry →
      (replaceShare k month updated rows).find? (isShareRow k month) = some updated
  | [], _, h => by simp at h
  | r :: rest, entry, h => by
    unfold replaceShare
    cases hr : isShareRow k month r with
    | true => simp [hu]
    | false =>
      simp only [List.find?, hr] at h
      simp only [Bool.false_eq_true, ↓reduceIte, List.find?, hr]
      exact find_replaceShare k month updated hu rest entry h

private theorem find_removeShare_none (k : PartKind) (month : Nat) :
    ∀ rows : List BookRow,
      (rows.filter (isShareRow k month)).length ≤ 1 →
      (removeShare k month rows).find? (isShareRow k month) = none
  | [], _ => rfl
  | r :: rest, hlen => by
    unfold removeShare
    cases hr : isShareRow k month r with
    | true =>
      simp only [List.filter_cons, hr, ↓reduceIte, List.length_cons] at hlen
      have hzero : (rest.filter (isShareRow k month)).length = 0 := by omega
      have hnil : rest.filter (isShareRow k month) = [] := List.eq_nil_of_length_eq_zero hzero
      simp only [↓reduceIte]
      cases hf : rest.find? (isShareRow k month) with
      | none => rfl
      | some x =>
        have hmem := List.mem_of_find?_eq_some hf
        have hpred := List.find?_some hf
        have hin : x ∈ rest.filter (isShareRow k month) := List.mem_filter.mpr ⟨hmem, hpred⟩
        rw [hnil] at hin
        cases hin
    | false =>
      simp only [List.filter_cons, hr, Bool.false_eq_true, ↓reduceIte] at hlen
      simp only [Bool.false_eq_true, ↓reduceIte, List.find?, hr]
      exact find_removeShare_none k month rest hlen

private theorem paidUpTo_replaceShare (k : PartKind) (month : Nat) (updated : BookRow)
    (hu : isPaymentRow updated = false) (rows : List BookRow)
    (hnp : ∀ r ∈ rows, isShareRow k month r = true → isPaymentRow r = false) (p : BookRow) :
    paidUpTo (replaceShare k month updated rows) p = paidUpTo rows p := by
  unfold paidUpTo
  suffices h : (replaceShare k month updated rows).filter
      (fun x => isPaymentRow x && (x.month = p.month && !payLt p x)) =
      rows.filter (fun x => isPaymentRow x && (x.month = p.month && !payLt p x)) by rw [h]
  induction rows with
  | nil => rfl
  | cons r rest ih =>
    unfold replaceShare
    cases hr : isShareRow k month r with
    | true => simp [hu, hnp r (by simp) hr]
    | false =>
      simp only [Bool.false_eq_true, ↓reduceIte, List.filter_cons]
      rw [ih (fun x hx => hnp x (by simp [hx]))]

private theorem anchor_replaceShare (minPay inc : Nat) (k : PartKind) (month : Nat)
    (updated : BookRow)
    (hu : isPaymentRow updated = false) :
    ∀ (rows : List BookRow),
      (∀ r ∈ rows, isShareRow k month r = true → isPaymentRow r = false) →
      anchorPayment (replaceShare k month updated rows) minPay inc k month =
        anchorPayment rows minPay inc k month := by
  intro rows hnp
  unfold anchorPayment
  simp only [paidUpTo_replaceShare k month updated hu rows hnp]
  suffices h : ∀ (rs : List BookRow) (st : Option BookRow × Option BookRow),
      (∀ r ∈ rs, isShareRow k month r = true → isPaymentRow r = false) →
      (replaceShare k month updated rs).foldl (fun (f, c) r =>
        if r.month != month || !isPaymentRow r then (f, c)
        else
          let f' := pickEarlier f r
          let c' := if k = .included && 0 < includedOf minPay inc (paidUpTo rows r)
                    then pickEarlier c r else c
          (f', c')) st =
      rs.foldl (fun (f, c) r =>
        if r.month != month || !isPaymentRow r then (f, c)
        else
          let f' := pickEarlier f r
          let c' := if k = .included && 0 < includedOf minPay inc (paidUpTo rows r)
                    then pickEarlier c r else c
          (f', c')) st by
    rw [h rows (none, none) hnp]
  intro rs
  induction rs with
  | nil => intro st _; rfl
  | cons r rest ih =>
    intro st hsub
    unfold replaceShare
    cases hr : isShareRow k month r with
    | true =>
      have hpr := hsub r (by simp) hr
      simp only [↓reduceIte, List.foldl_cons, hu, hpr, Bool.not_false, Bool.or_true]
    | false =>
      simp only [Bool.false_eq_true, ↓reduceIte, List.foldl_cons]
      exact ih _ (fun x hx => hsub x (by simp [hx]))

/-- **`Book.Restate` is idempotent**: calling `Restate` a second time immediately after the first
always returns `(false, b')` and leaves the book unchanged (when each `(part, month)` has at most
one share row, as guaranteed by `ShareID`). -/
theorem restate_idempotent (confirmedMonth : Nat) (k : PartKind) (month : Nat) (b : LoanBook)
    (huniq : (b.rows.filter (isShareRow k month)).length ≤ 1) :
    let (_, b1) := restateMonth confirmedMonth k month b
    restateMonth confirmedMonth k month b1 = (false, b1) := by
  unfold restateMonth
  cases hfind : b.rows.find? (isShareRow k month) with
  | none =>
    simp [hfind]
  | some entry =>
    dsimp only
    by_cases hprot : (entry.cleared || entry.isTransfer || entry.byPerson || decide (entry.day < b.confirmedDay)) = true
    · simp [hfind, hprot]
    · simp only [hprot, Bool.false_eq_true, ↓reduceIte]
      cases hanc : anchorPayment b.rows b.minPay b.includes k month with
      | none =>
        simp [hfind, hprot, hanc]
      | some pay =>
        dsimp only
        by_cases hpc : pay.day < b.confirmedDay
        · simp [hfind, hprot, hanc, hpc]
        · simp only [hpc, ↓reduceIte]
          let without : LoanBook := { b with rows := removeShare k month b.rows }
          let amt := restatedAmount confirmedMonth k without entry pay
          by_cases hdel : (decide (0 < amt) && bookCharged without month amt) = true
          · rw [ite_eq_left hdel]
            dsimp only
            have hnone : (removeShare k month b.rows).find? (isShareRow k month) = none :=
              find_removeShare_none k month b.rows huniq
            simp [hnone]
          · have hdelF : (decide (0 < amt) && bookCharged without month amt) = false := by
              cases h : (decide (0 < amt) && bookCharged without month amt) <;> simp_all
            rw [ite_eq_right hdel]
            let updated : BookRow := { entry with day := pay.day, stated := -(amt : Int) }
            by_cases hsame : (decide (entry.stated = updated.stated) && decide (entry.day = updated.day)) = true
            · rw [ite_eq_left hsame]
              dsimp only
              rw [hfind]
              dsimp only
              rw [ite_eq_right (by simp [hprot]), hanc]
              dsimp only
              rw [ite_eq_right hpc]
              rw [ite_eq_right hdel, ite_eq_left hsame]
            · have hsameF : (decide (entry.stated = updated.stated) && decide (entry.day = updated.day)) = false := by
                cases h : (decide (entry.stated = updated.stated) && decide (entry.day = updated.day)) <;> simp_all
              rw [ite_eq_right hsame]
              dsimp only
              have hentryShare : isShareRow k month entry = true := List.find?_some hfind
              have hupdShare : isShareRow k month updated = true := by
                unfold isShareRow at hentryShare ⊢; exact hentryShare
              have hnp : ∀ r ∈ b.rows, isShareRow k month r = true → isPaymentRow r = false := by
                intro r _ hrs
                unfold isShareRow at hrs
                simp only [Bool.and_eq_true, decide_eq_true_eq] at hrs
                unfold isPaymentRow
                rw [hrs.1]
                simp
              have hupdNP : isPaymentRow updated = false := by
                unfold isShareRow at hupdShare
                simp only [Bool.and_eq_true, decide_eq_true_eq] at hupdShare
                unfold isPaymentRow
                rw [hupdShare.1]
                simp
              have hfind2 := find_replaceShare k month updated hupdShare b.rows entry hfind
              have hrem2 := removeShare_replaceShare k month updated hupdShare b.rows
              have hanc2 := anchor_replaceShare b.minPay b.includes k month updated hupdNP b.rows hnp
              have hprot2 : (updated.cleared || updated.isTransfer || updated.byPerson || decide (updated.day < b.confirmedDay)) = false := by
                simp only [Bool.or_eq_true, decide_eq_true_eq, not_or] at hprot
                have hcl : updated.cleared = false := by
                  cases hc : entry.cleared <;> simp_all [updated]
                have htr : updated.isTransfer = false := by
                  cases ht : entry.isTransfer <;> simp_all [updated]
                have hbp : updated.byPerson = false := by
                  cases hb : entry.byPerson <;> simp_all [updated]
                have hday : ¬(updated.day < b.confirmedDay) := hpc
                simp [hcl, htr, hbp, hday]
              rw [hfind2]
              dsimp only
              rw [hprot2]
              simp only [Bool.false_eq_true, ↓reduceIte]
              rw [hanc2, hanc]
              simp only [hpc, ↓reduceIte]
              have hwo2 : ({ b with rows := removeShare k month (replaceShare k month updated b.rows) } : LoanBook) = without := by
                simp [without, hrem2]
              rw [hwo2]
              have hamt2 : restatedAmount confirmedMonth k without updated pay = amt := by
                cases k with
                | included => simp only [restatedAmount, updated, amt]; omega
                | interest => rfl
              rw [hamt2]
              rw [ite_eq_right hdel]
              have hsame2 : (decide (updated.stated = -(amt : Int)) && decide (updated.day = pay.day)) = true := by
                simp [updated]
              rw [ite_eq_left hsame2]

/-- Runs `Restate` across a list of months for one part. -/
def restatePart (confirmedMonth : Nat) (k : PartKind) (months : List Nat) (b : LoanBook) : LoanBook :=
  months.foldl (fun cur m => (restateMonth confirmedMonth k m cur).2) b

/-- Runs `Restate` for the interest of `PartMonths`, exactly as BOTH `repay.PreviewTermsChange` AND
`loans/booking.go:bookShares` on `SetTerms` do. Taxes and insurance stay as they are booked. -/
def restateTerms (confirmedMonth : Nat) (recalcFrom : Option Nat) (recalcAll : Bool) (b : LoanBook) : LoanBook :=
  restatePart confirmedMonth .interest (partMonths b.rows .interest recalcFrom recalcAll) b

private theorem find_other_part (m month : Nat) (upd : BookRow) (hupd : isShareRow .included m upd = false) :
    ∀ rows : List BookRow,
      (removeShare .interest month rows).find? (isShareRow .included m) = rows.find? (isShareRow .included m) ∧
      (replaceShare .interest month upd rows).find? (isShareRow .included m) = rows.find? (isShareRow .included m)
  | [] => ⟨rfl, rfl⟩
  | r :: rest => by
    have ih := find_other_part m month upd hupd rest
    unfold removeShare replaceShare
    cases hr : isShareRow .interest month r with
    | true =>
      have hn : isShareRow .included m r = false := by
        unfold isShareRow at hr ⊢
        simp only [Bool.and_eq_true, decide_eq_true_eq] at hr
        simp [hr.1]
      simp [List.find?, hn, hupd]
    | false =>
      simp only [Bool.false_eq_true, ↓reduceIte, List.find?]
      cases isShareRow .included m r <;> simp [ih.1, ih.2]

/-- **New terms never change taxes and insurance that are booked**: neither the rate nor another payment, nor
another amount for them. Earlier months stay as they are, and a new amount counts for the due dates after it. -/
theorem terms_leave_booked_taxes (confirmedMonth : Nat) (recalcFrom : Option Nat) (recalcAll : Bool)
    (b : LoanBook) (m : Nat) :
    (restateTerms confirmedMonth recalcFrom recalcAll b).rows.find? (isShareRow .included m) =
      b.rows.find? (isShareRow .included m) := by
  unfold restateTerms restatePart
  generalize partMonths b.rows .interest recalcFrom recalcAll = months
  induction months generalizing b with
  | nil => rfl
  | cons mo rest ih =>
    rw [List.foldl_cons, ih]
    unfold restateMonth
    cases hf : b.rows.find? (isShareRow .interest mo) with
    | none => rfl
    | some entry =>
      have he : entry.kind = .share .interest := by
        have := List.find?_some hf
        unfold isShareRow at this
        simp only [Bool.and_eq_true, decide_eq_true_eq] at this
        exact this.1
      dsimp only
      split
      · rfl
      · cases anchorPayment b.rows b.minPay b.includes .interest mo with
        | none => rfl
        | some pay =>
          dsimp only
          split
          · rfl
          · split
            · exact (find_other_part m mo entry (by simp [isShareRow, he]) b.rows).1
            · split
              · rfl
              · exact (find_other_part m mo _ (by simp [isShareRow, he]) b.rows).2

/-- **Taxes and insurance that are brought up to date keep their amount**: only their day follows the payment. -/
theorem restated_taxes_keep_their_amount (confirmedMonth : Nat) (without : LoanBook) (entry pay : BookRow)
    (h : entry.stated ≤ 0) :
    -(restatedAmount confirmedMonth .included without entry pay : Int) = entry.stated := by
  simp only [restatedAmount]; omega

/-- **Parts count together, and what comes on top changes nothing**: once a regular payment is complete in a
month, it is so at every later payment of that month. -/
theorem complete_stays_complete (rows : List BookRow) (minPay inc : Nat) (x y : BookRow)
    (hm : x.month = y.month) (hpos : ∀ r ∈ rows, isPaymentRow r = true → 0 ≤ r.stated)
    (hord : ∀ r ∈ rows, payLt x r = false → payLt y r = false)
    (hc : 0 < includedOf minPay inc (paidUpTo rows x)) :
    includedOf minPay inc (paidUpTo rows y) = includedOf minPay inc (paidUpTo rows x) := by
  have hmono : paidUpTo rows x ≤ paidUpTo rows y := by
    unfold paidUpTo
    apply Int.toNat_le_toNat
    clear hc
    induction rows with
    | nil => simp
    | cons r rest ih =>
      have ih := ih (fun q hq => hpos q (by simp [hq])) (fun q hq => hord q (by simp [hq]))
      have h0 := hpos r (by simp)
      have h1 := hord r (by simp)
      simp only [List.filter_cons, hm] at ih ⊢
      cases hp : isPaymentRow r <;> cases hx : payLt x r <;> cases hy : payLt y r <;>
        by_cases hmm : r.month = y.month <;> simp_all <;> omega
  unfold includedOf at hc ⊢
  by_cases h : inc = 0 ∨ paidUpTo rows x < max minPay inc
  · rw [ite_eq_left h] at hc; omega
  · rw [ite_eq_right h, ite_eq_right (by omega)]

/-- Share rows' stated values by `(PartKind, month)` (for `PreviewTermsChange` diffing). -/
def shareStated (rows : List BookRow) (k : PartKind) (m : Nat) : Int :=
  match rows.find? (isShareRow k m) with
  | some r => r.stated
  | none => 0

/-- Exact model of `PreviewTermsChange` (`internal/repay/terms.go:121-169`):
returns `(changedMonthsCount, owedDelta)` where `owedDelta = owedAfter - owedBefore`. -/
def previewTermsChange (confirmedMonth : Nat) (recalcFrom : Option Nat) (recalcAll : Bool)
    (bAfter : LoanBook) : Nat × Int :=
  let origShares := bAfter.rows.filter fun r => match r.kind with | .share _ => true | _ => false
  let final := restateTerms confirmedMonth recalcFrom recalcAll bAfter
  let (changedMonths, owedDelta) := origShares.foldl (fun (ms, delta) r =>
    match r.kind with
    | .share k =>
      let newStated := shareStated final.rows k r.month
      if newStated = r.stated then (ms, delta)
      else (insertMonth r.month ms, delta + (r.stated - newStated))
    | _ => (ms, delta)) ([], (0 : Int))
  (changedMonths.length, owedDelta)

/-- Exact model of saving a terms change via `SetTerms` + `bookShares`: applies the identical
`restateTerms` pass and measures the real change in `currentOwed` and changed share months. -/
def savedTermsOutcome (confirmedMonth : Nat) (recalcFrom : Option Nat) (recalcAll : Bool)
    (bAfter : LoanBook) : Nat × Int :=
  let origShares := bAfter.rows.filter fun r => match r.kind with | .share _ => true | _ => false
  let final := restateTerms confirmedMonth recalcFrom recalcAll bAfter
  let changedMonths := origShares.foldl (fun ms r =>
    match r.kind with
    | .share k =>
      if shareStated final.rows k r.month = r.stated then ms
      else insertMonth r.month ms
    | _ => ms) []
  (changedMonths.length, currentOwed final - currentOwed bAfter)

/-- Key invariant on a loan book: at most one share row per `(PartKind, month)` (enforced by
`ShareID` uniqueness in the kernel). -/
def UniqueShares (rows : List BookRow) : Prop :=
  ∀ k m, (rows.filter (isShareRow k m)).length ≤ 1

private theorem uniqueShares_tail {r : BookRow} {rest : List BookRow}
    (hu : UniqueShares (r :: rest)) : UniqueShares rest := by
  intro k m
  have h := hu k m
  rw [List.filter_cons] at h
  cases hsr : isShareRow k m r with
  | false => simp only [hsr, Bool.false_eq_true, ↓reduceIte] at h; exact h
  | true => simp only [hsr, ↓reduceIte, List.length_cons] at h; omega

private theorem removeShare_unique (k : PartKind) (month : Nat) (rows : List BookRow)
    (hu : UniqueShares rows) : UniqueShares (removeShare k month rows) := by
  intro k' m'
  have hle : ∀ xs : List BookRow, ((removeShare k month xs).filter (isShareRow k' m')).length ≤ (xs.filter (isShareRow k' m')).length := by
    intro xs
    induction xs with
    | nil => simp [removeShare]
    | cons r rest ih =>
      unfold removeShare
      cases isShareRow k month r with
      | true =>
        simp only [↓reduceIte, List.filter_cons]
        cases isShareRow k' m' r <;> simp <;> omega
      | false =>
        simp only [Bool.false_eq_true, ↓reduceIte, List.filter_cons]
        cases isShareRow k' m' r <;> simp <;> omega
  exact Nat.le_trans (hle rows) (hu k' m')

private theorem replaceShare_unique (k : PartKind) (month : Nat) (upd : BookRow)
    (hupd : isShareRow k month upd = true) (rows : List BookRow)
    (hu : UniqueShares rows) : UniqueShares (replaceShare k month upd rows) := by
  intro k' m'
  have hle : ∀ xs : List BookRow, ((replaceShare k month upd xs).filter (isShareRow k' m')).length = (xs.filter (isShareRow k' m')).length := by
    intro xs
    induction xs with
    | nil => simp [replaceShare]
    | cons r rest ih =>
      unfold replaceShare
      cases hr : isShareRow k month r with
      | true =>
        simp only [↓reduceIte, List.filter_cons]
        have heq : isShareRow k' m' upd = isShareRow k' m' r := by
          unfold isShareRow at hr hupd ⊢
          simp only [Bool.and_eq_true, decide_eq_true_eq] at hr hupd
          rw [hr.1, hr.2, hupd.1, hupd.2]
        rw [heq]
        cases isShareRow k' m' r <;> simp
      | false =>
        simp only [Bool.false_eq_true, ↓reduceIte, List.filter_cons]
        cases isShareRow k' m' r <;> simp [ih]
  rw [hle rows]
  exact hu k' m'

private theorem restateMonth_unique (confirmedMonth : Nat) (k : PartKind) (month : Nat) (b : LoanBook)
    (hu : UniqueShares b.rows) : UniqueShares (restateMonth confirmedMonth k month b).2.rows := by
  unfold restateMonth
  cases hfind : b.rows.find? (isShareRow k month) with
  | none => exact hu
  | some entry =>
    dsimp only
    split
    · exact hu
    · cases anchorPayment b.rows b.minPay b.includes k month with
      | none => exact hu
      | some pay =>
        dsimp only
        split
        · exact hu
        · split
          · exact removeShare_unique k month b.rows hu
          · split
            · exact hu
            · have hupd : isShareRow k month { entry with day := pay.day, stated := -(restatedAmount confirmedMonth k { b with rows := removeShare k month b.rows } entry pay : Int) } = true := by
                have := List.find?_some hfind
                unfold isShareRow at this ⊢; exact this
              exact replaceShare_unique k month _ hupd b.rows hu

private theorem restateMonth_opening (confirmedMonth : Nat) (k : PartKind) (month : Nat) (b : LoanBook) :
    (restateMonth confirmedMonth k month b).2.opening = b.opening := by
  unfold restateMonth
  cases b.rows.find? (isShareRow k month) with
  | none => rfl
  | some _ =>
    dsimp only; split
    · rfl
    · cases anchorPayment b.rows b.minPay b.includes k month with
      | none => rfl
      | some _ =>
        dsimp only; split
        · rfl
        · split
          · rfl
          · split <;> rfl

/-- Sum of `r.stated - shareStated finalRows k r.month` over all share rows `r` of `origRows`. -/
private theorem shares_sum_diff (rows : List BookRow) (finalRows : List BookRow) :
    let origShares := rows.filter fun r => match r.kind with | .share _ => true | _ => false
    (origShares.foldl (fun (delta : Int) r =>
      match r.kind with
      | .share k => delta + (r.stated - shareStated finalRows k r.month)
      | _ => delta) 0) =
      (origShares.map BookRow.stated).sum -
        (origShares.map fun r => match r.kind with | .share k => shareStated finalRows k r.month | _ => 0).sum := by
  have hfold : ∀ (xs : List BookRow) (acc : Int),
      xs.foldl (fun (delta : Int) r =>
        match r.kind with
        | .share k => delta + (r.stated - shareStated finalRows k r.month)
        | _ => delta) acc =
      acc + (xs.map fun r => match r.kind with | .share _ => r.stated | _ => 0).sum -
        (xs.map fun r => match r.kind with | .share k => shareStated finalRows k r.month | _ => 0).sum := by
    intro xs
    induction xs with
    | nil => intro acc; simp
    | cons r rest ih =>
      intro acc
      rw [List.foldl_cons, ih]
      cases hk : r.kind with
      | share k => simp only [List.map_cons, List.sum_cons, hk]; omega
      | payment => simp only [List.map_cons, List.sum_cons, hk]; omega
      | charge => simp only [List.map_cons, List.sum_cons, hk]; omega
      | other => simp only [List.map_cons, List.sum_cons, hk]; omega
  dsimp only
  rw [hfold]
  have hmap : ∀ xs : List BookRow,
      (∀ r ∈ xs, match r.kind with | .share _ => True | _ => False) →
      (xs.map fun r => match r.kind with | .share _ => r.stated | _ => 0) = xs.map BookRow.stated := by
    intro xs hxs
    induction xs with
    | nil => rfl
    | cons r rest ih =>
      have hr := hxs r (by simp)
      cases hk : r.kind with
      | share k =>
        simp only [List.map_cons, hk]
        exact congrArg (List.cons r.stated) (ih fun x hx => hxs x (by simp [hx]))
      | payment => rw [hk] at hr; cases hr
      | charge => rw [hk] at hr; cases hr
      | other => rw [hk] at hr; cases hr
  rw [hmap _ (fun r hr => by
    have hp := (List.mem_filter.mp hr).2
    cases hk : r.kind <;> rw [hk] at hp <;> simp at hp ⊢)]
  omega

private theorem nonShare_rows_unchanged (k : PartKind) (month : Nat) (upd : BookRow)
    (hupd : isShareRow k month upd = true) :
    (∀ rows : List BookRow,
      (removeShare k month rows).filter (fun r => match r.kind with | .share _ => false | _ => true) =
        rows.filter (fun r => match r.kind with | .share _ => false | _ => true)) ∧
    (∀ rows : List BookRow,
      (replaceShare k month upd rows).filter (fun r => match r.kind with | .share _ => false | _ => true) =
        rows.filter (fun r => match r.kind with | .share _ => false | _ => true)) := by
  constructor
  · intro rows
    induction rows with
    | nil => rfl
    | cons r rest ih =>
      unfold removeShare
      cases hr : isShareRow k month r with
      | true =>
        unfold isShareRow at hr
        simp only [Bool.and_eq_true, decide_eq_true_eq] at hr
        simp [hr.1]
      | false =>
        simp only [Bool.false_eq_true, ↓reduceIte, List.filter_cons]
        cases r.kind with
        | share _ => simpa using ih
        | payment => simpa using congrArg (List.cons r) ih
        | charge => simpa using congrArg (List.cons r) ih
        | other => simpa using congrArg (List.cons r) ih
  · intro rows
    induction rows with
    | nil => rfl
    | cons r rest ih =>
      unfold replaceShare
      cases hr : isShareRow k month r with
      | true =>
        unfold isShareRow at hr hupd
        simp only [Bool.and_eq_true, decide_eq_true_eq] at hr hupd
        simp [hr.1, hupd.1]
      | false =>
        simp only [Bool.false_eq_true, ↓reduceIte, List.filter_cons]
        cases r.kind with
        | share _ => simpa using ih
        | payment => simpa using congrArg (List.cons r) ih
        | charge => simpa using congrArg (List.cons r) ih
        | other => simpa using congrArg (List.cons r) ih

private theorem sum_partition_shares (rows : List BookRow) :
    (rows.map BookRow.stated).sum =
      ((rows.filter fun r => match r.kind with | .share _ => true | _ => false).map BookRow.stated).sum +
      ((rows.filter fun r => match r.kind with | .share _ => false | _ => true).map BookRow.stated).sum := by
  induction rows with
  | nil => simp
  | cons r rest ih =>
    cases hk : r.kind with
    | share _ => simp only [List.map_cons, List.sum_cons, List.filter_cons, hk, ↓reduceIte, Bool.false_eq_true]; omega
    | payment => simp only [List.map_cons, List.sum_cons, List.filter_cons, hk, ↓reduceIte, Bool.false_eq_true]; omega
    | charge => simp only [List.map_cons, List.sum_cons, List.filter_cons, hk, ↓reduceIte, Bool.false_eq_true]; omega
    | other => simp only [List.map_cons, List.sum_cons, List.filter_cons, hk, ↓reduceIte, Bool.false_eq_true]; omega

/-- Invariant: `b1` was reached from `b0` without changing `opening` or non-share rows, and every
share row in `b1` corresponds to a share `(k, m)` that already existed in `b0`. -/
def SharesSubset (b0 b1 : LoanBook) : Prop :=
  b1.opening = b0.opening ∧
  UniqueShares b1.rows ∧
  (b1.rows.filter fun r => match r.kind with | .share _ => false | _ => true) =
    (b0.rows.filter fun r => match r.kind with | .share _ => false | _ => true) ∧
  ∀ k m, b0.rows.find? (isShareRow k m) = none → b1.rows.find? (isShareRow k m) = none

private theorem sharesSubset_refl (b : LoanBook) (hu : UniqueShares b.rows) : SharesSubset b b :=
  ⟨rfl, hu, rfl, fun _ _ h => h⟩

private theorem sharesSubset_restateMonth (confirmedMonth : Nat) (k : PartKind) (month : Nat)
    (b0 b1 : LoanBook) (hsub : SharesSubset b0 b1) :
    SharesSubset b0 (restateMonth confirmedMonth k month b1).2 := by
  obtain ⟨hopen, hu1, hns, hno⟩ := hsub
  have hu2 := restateMonth_unique confirmedMonth k month b1 hu1
  have hopen2 := restateMonth_opening confirmedMonth k month b1
  refine ⟨by rw [hopen2, hopen], hu2, ?_, ?_⟩
  · have hns1 : (restateMonth confirmedMonth k month b1).2.rows.filter (fun r => match r.kind with | .share _ => false | _ => true) =
        b1.rows.filter (fun r => match r.kind with | .share _ => false | _ => true) := by
      unfold restateMonth
      cases hfind : b1.rows.find? (isShareRow k month) with
      | none => rfl
      | some entry =>
        dsimp only; split
        · rfl
        · cases anchorPayment b1.rows b1.minPay b1.includes k month with
          | none => rfl
          | some pay =>
            dsimp only; split
            · rfl
            · split
              · exact (nonShare_rows_unchanged k month entry (List.find?_some hfind)).1 b1.rows
              · split
                · rfl
                · have hupd : isShareRow k month { entry with day := pay.day, stated := -(restatedAmount confirmedMonth k { b1 with rows := removeShare k month b1.rows } entry pay : Int) } = true := by
                    have := List.find?_some hfind; unfold isShareRow at this ⊢; exact this
                  exact (nonShare_rows_unchanged k month _ hupd).2 b1.rows
    rw [hns1, hns]
  · intro k' m' hnone0
    have hnone1 := hno k' m' hnone0
    by_cases heq : k' = k ∧ m' = month
    · rcases heq with ⟨rfl, rfl⟩
      unfold restateMonth; simp [hnone1]
    · have hne : k' ≠ k ∨ m' ≠ month := by
        by_cases h1 : k' = k
        · right; intro h2; exact heq ⟨h1, h2⟩
        · left; exact h1
      have hrem : ∀ rows : List BookRow, rows.find? (isShareRow k' m') = none →
          (removeShare k month rows).find? (isShareRow k' m') = none := by
        intro rows hrn
        induction rows with
        | nil => rfl
        | cons r rest ih =>
          have hrf : isShareRow k' m' r = false := by
            have := List.find?_eq_none.mp hrn r (by simp); cases h : isShareRow k' m' r <;> simp_all
          have hrest : rest.find? (isShareRow k' m') = none := by
            simp only [List.find?, hrf] at hrn; exact hrn
          unfold removeShare
          split
          · exact hrest
          · simp only [List.find?, hrf]; exact ih hrest
      have hrep : ∀ (upd : BookRow) (rows : List BookRow), isShareRow k month upd = true →
          rows.find? (isShareRow k' m') = none →
          (replaceShare k month upd rows).find? (isShareRow k' m') = none := by
        intro upd rows hupd hrn
        have huf : isShareRow k' m' upd = false := by
          unfold isShareRow at hupd ⊢
          simp only [Bool.and_eq_true, decide_eq_true_eq] at hupd
          rcases hne with h | h
          · have hneq : RowKind.share k ≠ RowKind.share k' := fun heq => h (RowKind.share.inj heq).symm
            simp [hupd.1, hneq]
          · have hneq : month ≠ m' := Ne.symm h
            simp [hupd.2, hneq]
        induction rows with
        | nil => rfl
        | cons r rest ih =>
          have hrf : isShareRow k' m' r = false := by
            have := List.find?_eq_none.mp hrn r (by simp); cases h : isShareRow k' m' r <;> simp_all
          have hrest : rest.find? (isShareRow k' m') = none := by
            simp only [List.find?, hrf] at hrn; exact hrn
          unfold replaceShare
          split
          · simp only [List.find?, huf]; exact hrest
          · simp only [List.find?, hrf]; exact ih hrest
      unfold restateMonth
      cases hfind : b1.rows.find? (isShareRow k month) with
      | none => exact hnone1
      | some entry =>
        dsimp only; split
        · exact hnone1
        · cases anchorPayment b1.rows b1.minPay b1.includes k month with
          | none => exact hnone1
          | some pay =>
            dsimp only; split
            · exact hnone1
            · split
              · exact hrem b1.rows hnone1
              · split
                · exact hnone1
                · have hupd : isShareRow k month { entry with day := pay.day, stated := -(restatedAmount confirmedMonth k { b1 with rows := removeShare k month b1.rows } entry pay : Int) } = true := by
                    have := List.find?_some hfind; unfold isShareRow at this ⊢; exact this
                  exact hrep _ b1.rows hupd hnone1

private theorem sharesSubset_restatePart (confirmedMonth : Nat) (k : PartKind) (months : List Nat)
    (b0 : LoanBook) : ∀ b1, SharesSubset b0 b1 → SharesSubset b0 (restatePart confirmedMonth k months b1) := by
  induction months with
  | nil => intro b1 h; exact h
  | cons m rest ih =>
    intro b1 h
    exact ih _ (sharesSubset_restateMonth confirmedMonth k m b0 b1 h)

private theorem shareSum_eq_mapped_of_subset (b0 b1 : LoanBook) (hu0 : UniqueShares b0.rows)
    (hsub : SharesSubset b0 b1) :
    let origShares := b0.rows.filter fun r => match r.kind with | .share _ => true | _ => false
    (origShares.map fun r => match r.kind with | .share rk => shareStated b1.rows rk r.month | _ => 0).sum =
      ((b1.rows.filter fun r => match r.kind with | .share _ => true | _ => false).map BookRow.stated).sum := by
  obtain ⟨_, hu1, _, hno⟩ := hsub
  suffices hgen : ∀ (ys : List BookRow), UniqueShares ys →
      (∀ (xs : List BookRow), UniqueShares xs →
        (∀ r ∈ xs, match r.kind with | .share _ => True | _ => False) →
        (∀ r ∈ ys, match r.kind with | .share rk => xs.any (isShareRow rk r.month) = true | _ => True) →
        (xs.map fun r => match r.kind with | .share rk => shareStated ys rk r.month | _ => 0).sum =
          ((ys.filter fun r => match r.kind with | .share _ => true | _ => false).map BookRow.stated).sum) by
    apply hgen b1.rows hu1 (b0.rows.filter fun r => match r.kind with | .share _ => true | _ => false)
    · intro k m
      have hle : ∀ xs : List BookRow,
          ((xs.filter fun r => match r.kind with | .share _ => true | _ => false).filter (isShareRow k m)).length ≤
          (xs.filter (isShareRow k m)).length := by
        intro xs; induction xs with
        | nil => simp
        | cons r rest ih =>
          cases hk : r.kind with
          | share rk =>
            simp only [List.filter_cons, hk, ↓reduceIte]
            cases isShareRow k m r <;> simp only [↓reduceIte, Bool.false_eq_true, List.length_cons] <;> omega
          | payment =>
            have hf : isShareRow k m r = false := by simp [isShareRow, hk]
            simp only [List.filter_cons, hk, hf, Bool.false_eq_true, ↓reduceIte]
            exact ih
          | charge =>
            have hf : isShareRow k m r = false := by simp [isShareRow, hk]
            simp only [List.filter_cons, hk, hf, Bool.false_eq_true, ↓reduceIte]
            exact ih
          | other =>
            have hf : isShareRow k m r = false := by simp [isShareRow, hk]
            simp only [List.filter_cons, hk, hf, Bool.false_eq_true, ↓reduceIte]
            exact ih
      exact Nat.le_trans (hle b0.rows) (hu0 k m)
    · intro r hr
      have hp := (List.mem_filter.mp hr).2
      cases hk : r.kind <;> rw [hk] at hp <;> simp at hp ⊢
    · intro r hr
      cases hk : r.kind with
      | share rk =>
        dsimp only
        cases hf0 : b0.rows.find? (isShareRow rk r.month) with
        | none =>
          have hnone1 := hno rk r.month hf0
          have hfalse := List.find?_eq_none.mp hnone1 r hr
          simp [isShareRow, hk] at hfalse
        | some x =>
          have hxm := List.mem_of_find?_eq_some hf0
          have hxp := List.find?_some hf0
          have hxsh : (match x.kind with | .share _ => true | _ => false) = true := by
            unfold isShareRow at hxp; simp only [Bool.and_eq_true, decide_eq_true_eq] at hxp; rw [hxp.1]
          exact List.any_eq_true.mpr ⟨x, List.mem_filter.mpr ⟨hxm, hxsh⟩, hxp⟩
      | _ => trivial
  intro ys
  induction ys with
  | nil =>
    intro _ xs _ _ _
    simp only [List.filter_nil, List.map_nil, List.sum_nil]
    have hzero : ∀ zs : List BookRow,
        (zs.map fun r => match r.kind with | .share rk => shareStated [] rk r.month | _ => 0).sum = 0 := by
      intro zs
      induction zs with
      | nil => rfl
      | cons r rest ih =>
        cases hk : r.kind with
        | share rk =>
          simp only [List.map_cons, List.sum_cons, hk]
          have h0 : shareStated [] rk r.month = 0 := rfl
          rw [h0, ih]; rfl
        | payment => simp only [List.map_cons, List.sum_cons, hk]; rw [ih]; rfl
        | charge => simp only [List.map_cons, List.sum_cons, hk]; rw [ih]; rfl
        | other => simp only [List.map_cons, List.sum_cons, hk]; rw [ih]; rfl
    exact hzero xs
  | cons y rest ih =>
    intro huy xs huxs hall hcov
    have hurest : UniqueShares rest := uniqueShares_tail huy
    cases hyk : y.kind with
    | share yk =>
      have hyInXs : xs.any (isShareRow yk y.month) = true := by
        have hc := hcov y (by simp); rw [hyk] at hc; exact hc
      have hnoRest : rest.find? (isShareRow yk y.month) = none := by
        cases hf : rest.find? (isShareRow yk y.month) with
        | none => rfl
        | some z =>
          have hlen := huy yk y.month
          have hytrue : isShareRow yk y.month y = true := by simp [isShareRow, hyk]
          simp only [List.filter_cons, hytrue, ↓reduceIte, List.length_cons] at hlen
          have hzf : z ∈ rest.filter (isShareRow yk y.month) :=
            List.mem_filter.mpr ⟨List.mem_of_find?_eq_some hf, List.find?_some hf⟩
          have hpos : 0 < (rest.filter (isShareRow yk y.month)).length := List.length_pos_of_mem hzf
          omega
      have hrec := ih hurest xs huxs hall (fun r hr => hcov r (by simp [hr]))
      have hdelta : ∀ zs : List BookRow, UniqueShares zs →
          (zs.map fun r => match r.kind with | .share rk => shareStated (y :: rest) rk r.month | _ => 0).sum =
          (zs.map fun r => match r.kind with | .share rk => shareStated rest rk r.month | _ => 0).sum +
            (if zs.any (isShareRow yk y.month) then y.stated else 0) := by
        intro zs huzs
        induction zs with
        | nil => simp
        | cons z zrest ihz =>
          have huzr : UniqueShares zrest := uniqueShares_tail huzs
          have hihz := ihz huzr
          cases hzk : z.kind with
          | share zk =>
            by_cases hm : zk = yk ∧ z.month = y.month
            · have hzkeq : zk = yk := hm.1
              have hzmeq : z.month = y.month := hm.2
              have hztrue : isShareRow yk y.month z = true := by simp [isShareRow, hzk, hzkeq, hzmeq]
              have hytrue : isShareRow zk z.month y = true := by simp [isShareRow, hyk, hzkeq, hzmeq]
              have hnoRestZ : rest.find? (isShareRow zk z.month) = none := by rw [hzkeq, hzmeq]; exact hnoRest
              have hzno : zrest.any (isShareRow yk y.month) = false := by
                cases h : zrest.any (isShareRow yk y.month) with
                | false => rfl
                | true =>
                  rcases List.any_eq_true.mp h with ⟨w, hw, hwp⟩
                  have hlen := huzs yk y.month
                  simp only [List.filter_cons, hztrue, ↓reduceIte, List.length_cons] at hlen
                  have hwf : w ∈ zrest.filter (isShareRow yk y.month) := List.mem_filter.mpr ⟨hw, hwp⟩
                  have hpos : 0 < (zrest.filter (isShareRow yk y.month)).length := List.length_pos_of_mem hwf
                  omega
              rw [hzno] at hihz
              simp only [Bool.false_eq_true, ↓reduceIte, Int.add_zero] at hihz
              have hsh1 : shareStated (y :: rest) zk z.month = y.stated := by
                simp [shareStated, List.find?, hytrue]
              have hsh2 : shareStated rest zk z.month = 0 := by
                simp [shareStated, hnoRestZ]
              simp only [List.map_cons, List.sum_cons, hzk, List.any_cons, hztrue, Bool.true_or,
                ↓reduceIte, hsh1, hsh2]
              omega
            · have hzfalse : isShareRow yk y.month z = false := by
                unfold isShareRow; simp only [hzk, Bool.and_eq_false_iff, decide_eq_false_iff_not]
                by_cases h1 : zk = yk
                · right; intro h2; exact hm ⟨h1, h2⟩
                · left; exact fun heq => h1 (RowKind.share.inj heq)
              have hyfalse : isShareRow zk z.month y = false := by
                unfold isShareRow; simp only [hyk, Bool.and_eq_false_iff, decide_eq_false_iff_not]
                by_cases h1 : yk = zk
                · right; intro h2; exact hm ⟨h1.symm, h2.symm⟩
                · left; exact fun heq => h1 (RowKind.share.inj heq)
              have hsh : shareStated (y :: rest) zk z.month = shareStated rest zk z.month := by
                simp [shareStated, List.find?, hyfalse]
              simp only [List.map_cons, List.sum_cons, hzk, List.any_cons, hzfalse, Bool.false_or, hsh]
              omega
          | payment =>
            have hzfalse : isShareRow yk y.month z = false := by simp [isShareRow, hzk]
            simp only [List.map_cons, List.sum_cons, hzk, List.any_cons, hzfalse, Bool.false_or]; omega
          | charge =>
            have hzfalse : isShareRow yk y.month z = false := by simp [isShareRow, hzk]
            simp only [List.map_cons, List.sum_cons, hzk, List.any_cons, hzfalse, Bool.false_or]; omega
          | other =>
            have hzfalse : isShareRow yk y.month z = false := by simp [isShareRow, hzk]
            simp only [List.map_cons, List.sum_cons, hzk, List.any_cons, hzfalse, Bool.false_or]; omega
      rw [hdelta xs huxs, hyInXs, ite_eq_left rfl, hrec]
      simp only [List.filter_cons, hyk, ↓reduceIte, List.map_cons, List.sum_cons]
      omega
    | payment =>
      have hsame : ∀ zs : List BookRow,
          (zs.map fun r => match r.kind with | .share rk => shareStated (y :: rest) rk r.month | _ => 0) =
          (zs.map fun r => match r.kind with | .share rk => shareStated rest rk r.month | _ => 0) := by
        intro zs; apply List.map_congr_left; intro z _
        cases hzk : z.kind with
        | share zk =>
          have hyf : isShareRow zk z.month y = false := by simp [isShareRow, hyk]
          simp [shareStated, List.find?, hyf]
        | _ => rfl
      rw [hsame xs, ih hurest xs huxs hall (fun r hr => hcov r (by simp [hr]))]
      simp only [List.filter_cons, hyk, Bool.false_eq_true, ↓reduceIte]
    | charge =>
      have hsame : ∀ zs : List BookRow,
          (zs.map fun r => match r.kind with | .share rk => shareStated (y :: rest) rk r.month | _ => 0) =
          (zs.map fun r => match r.kind with | .share rk => shareStated rest rk r.month | _ => 0) := by
        intro zs; apply List.map_congr_left; intro z _
        cases hzk : z.kind with
        | share zk =>
          have hyf : isShareRow zk z.month y = false := by simp [isShareRow, hyk]
          simp [shareStated, List.find?, hyf]
        | _ => rfl
      rw [hsame xs, ih hurest xs huxs hall (fun r hr => hcov r (by simp [hr]))]
      simp only [List.filter_cons, hyk, Bool.false_eq_true, ↓reduceIte]
    | other =>
      have hsame : ∀ zs : List BookRow,
          (zs.map fun r => match r.kind with | .share rk => shareStated (y :: rest) rk r.month | _ => 0) =
          (zs.map fun r => match r.kind with | .share rk => shareStated rest rk r.month | _ => 0) := by
        intro zs; apply List.map_congr_left; intro z _
        cases hzk : z.kind with
        | share zk =>
          have hyf : isShareRow zk z.month y = false := by simp [isShareRow, hyk]
          simp [shareStated, List.find?, hyf]
        | _ => rfl
      rw [hsame xs, ih hurest xs huxs hall (fun r hr => hcov r (by simp [hr]))]
      simp only [List.filter_cons, hyk, Bool.false_eq_true, ↓reduceIte]

/-- An optional simultaneous balance confirmation sent with `Accounts.Edit` (`edit.Balance != nil`):
`confirmDay` and `confirmMonth` are today's calendar day/month (the new `BalanceAsOf`),
`checkpointDay` and `checkpointMonth` are the correction entry's day/month, and
`checkpointStated` is the replacement balance-adjustment amount (0 when no entry is needed). -/
structure BalanceConfirmation where
  confirmDay : Nat
  confirmMonth : Nat
  checkpointDay : Nat
  checkpointMonth : Nat
  checkpointStated : Int
  deriving DecidableEq, Repr

/-- Models `simulateCorrection` / `correct` in `internal/kernel/accounts/balance.go`: when an
account edit also confirms the balance, `BalanceAsOf` advances to at least `confirmDay` (so prior
months are protected) and any non-zero balance adjustment row is placed in the book before loan
share recalculation runs. -/
def applyBalanceConfirmation (confirmedMonth : Nat) (b : LoanBook)
    (bc : Option BalanceConfirmation) : Nat × LoanBook :=
  match bc with
  | none => (confirmedMonth, b)
  | some c =>
    let newConfirmedDay := max b.confirmedDay c.confirmDay
    let newConfirmedMonth := max confirmedMonth c.confirmMonth
    let rows' :=
      if c.checkpointStated = 0 then b.rows
      else b.rows ++ [{ id := 0, day := c.checkpointDay, month := c.checkpointMonth,
                        kind := .other, stated := c.checkpointStated,
                        cleared := false, isTransfer := false, byPerson := false }]
    (newConfirmedMonth, { b with confirmedDay := newConfirmedDay, rows := rows' })

/-- Exact model of `Accounts.PreviewEdit` and `Loans.PreviewTerms` (including an optional
simultaneous balance confirmation `bc`): simulates `applyBalanceConfirmation` before calling
`previewTermsChange`. -/
def previewAccountEdit (confirmedMonth : Nat) (recalcFrom : Option Nat) (recalcAll : Bool)
    (bAfter : LoanBook) (bc : Option BalanceConfirmation) : Nat × Int :=
  let (cm, b') := applyBalanceConfirmation confirmedMonth bAfter bc
  previewTermsChange cm recalcFrom (recalcAll || bc.isSome) b'

/-- Exact model of saving `Accounts.Edit` or `Loans.SetTerms` + `bookShares`: commits the
simultaneous balance confirmation `bc` (if any) before running `savedTermsOutcome`. -/
def savedAccountEdit (confirmedMonth : Nat) (recalcFrom : Option Nat) (recalcAll : Bool)
    (bAfter : LoanBook) (bc : Option BalanceConfirmation) : Nat × Int :=
  let (cm, b') := applyBalanceConfirmation confirmedMonth bAfter bc
  savedTermsOutcome cm recalcFrom (recalcAll || bc.isSome) b'

private theorem uniqueShares_append_other (rows : List BookRow) (r : BookRow)
    (ho : r.kind = .other) (hu : UniqueShares rows) : UniqueShares (rows ++ [r]) := by
  intro k m
  rw [List.filter_append]
  have hf : isShareRow k m r = false := by simp [isShareRow, ho]
  simp [hf, hu k m]

private theorem applyBalanceConfirmation_unique (confirmedMonth : Nat) (b : LoanBook)
    (bc : Option BalanceConfirmation) (hu : UniqueShares b.rows) :
    UniqueShares (applyBalanceConfirmation confirmedMonth b bc).2.rows := by
  cases bc with
  | none => exact hu
  | some c =>
    unfold applyBalanceConfirmation
    dsimp only
    split
    · exact hu
    · exact uniqueShares_append_other b.rows _ rfl hu

private theorem previewTermsChange_eq_savedTermsOutcome (confirmedMonth : Nat) (recalcFrom : Option Nat) (recalcAll : Bool)
    (bAfter : LoanBook) (hu : UniqueShares bAfter.rows) :
    previewTermsChange confirmedMonth recalcFrom recalcAll bAfter =
      savedTermsOutcome confirmedMonth recalcFrom recalcAll bAfter := by
  let final := restateTerms confirmedMonth recalcFrom recalcAll bAfter
  have hsub : SharesSubset bAfter final :=
    sharesSubset_restatePart confirmedMonth .interest _ bAfter bAfter (sharesSubset_refl bAfter hu)
  have hpair : ∀ (xs : List BookRow) (ms : List Nat) (d : Int),
      xs.foldl (fun (p : List Nat × Int) r =>
        match r.kind with
        | .share k =>
          let newStated := shareStated final.rows k r.month
          if newStated = r.stated then p
          else (insertMonth r.month p.1, p.2 + (r.stated - newStated))
        | _ => p) (ms, d) =
      (xs.foldl (fun ms' r =>
        match r.kind with
        | .share k =>
          if shareStated final.rows k r.month = r.stated then ms'
          else insertMonth r.month ms'
        | _ => ms') ms,
       xs.foldl (fun (delta : Int) r =>
        match r.kind with
        | .share k => delta + (r.stated - shareStated final.rows k r.month)
        | _ => delta) d) := by
    intro xs
    induction xs with
    | nil => intro ms d; rfl
    | cons r rest ih =>
      intro ms d
      cases hk : r.kind with
      | share k =>
        by_cases hsame : shareStated final.rows k r.month = r.stated
        · simp only [List.foldl_cons, hk, hsame, ↓reduceIte, Int.sub_self, Int.add_zero]
          exact ih ms d
        · simp only [List.foldl_cons, hk, hsame, ↓reduceIte]
          exact ih (insertMonth r.month ms) (d + (r.stated - shareStated final.rows k r.month))
      | _ =>
        simp only [List.foldl_cons, hk]
        exact ih ms d
  unfold previewTermsChange savedTermsOutcome
  dsimp only
  rw [hpair]
  dsimp only
  congr 1
  rw [shares_sum_diff bAfter.rows final.rows]
  rw [shareSum_eq_mapped_of_subset bAfter final hu hsub]
  obtain ⟨hopen, _, hns, _⟩ := hsub
  have hp0 := sum_partition_shares bAfter.rows
  have hp1 := sum_partition_shares final.rows
  unfold currentOwed totalBalance
  rw [hopen, hp0, hp1, hns]
  omega

/-- **The preview of a changed rate (or terms edit, with or without a simultaneous balance
confirmation) equals what is saved**: both the count of changed months AND the exact `OwedChange`
returned by `Accounts.PreviewEdit` / `Loans.PreviewTerms` equal what `Accounts.Edit` /
`Loans.SetTerms` + `bookShares` actually saves. -/
theorem preview_equals_saved (confirmedMonth : Nat) (recalcFrom : Option Nat) (recalcAll : Bool)
    (bAfter : LoanBook) (bc : Option BalanceConfirmation) (hu : UniqueShares bAfter.rows) :
    previewAccountEdit confirmedMonth recalcFrom recalcAll bAfter bc =
      savedAccountEdit confirmedMonth recalcFrom recalcAll bAfter bc :=
  previewTermsChange_eq_savedTermsOutcome
    (applyBalanceConfirmation confirmedMonth bAfter bc).1
    recalcFrom
    (recalcAll || bc.isSome)
    (applyBalanceConfirmation confirmedMonth bAfter bc).2
    (applyBalanceConfirmation_unique confirmedMonth bAfter bc hu)

private theorem restatePart_noop_before_confirmed (confirmedMonth : Nat) (k : PartKind)
    (months : List Nat) (b : LoanBook)
    (hall : ∀ r ∈ b.rows, (match r.kind with | .share _ => True | _ => False) → r.day < b.confirmedDay) :
    restatePart confirmedMonth k months b = b := by
  induction months with
  | nil => rfl
  | cons m rest ih =>
    unfold restatePart at ih ⊢
    simp only [List.foldl_cons]
    have hstep : (restateMonth confirmedMonth k m b).2 = b := by
      cases hf : b.rows.find? (isShareRow k m) with
      | none => simp [restateMonth, hf]
      | some entry =>
        have hmem := List.mem_of_find?_eq_some hf
        have hpred := List.find?_some hf
        have hsh : match entry.kind with | .share _ => True | _ => False := by
          unfold isShareRow at hpred
          simp only [Bool.and_eq_true, decide_eq_true_eq] at hpred
          rw [hpred.1]; trivial
        have hlt := hall entry hmem hsh
        have hprot := restate_preserves_protected confirmedMonth k m b entry hf (Or.inr (Or.inr (Or.inr hlt)))
        rw [hprot]
    rw [hstep]
    exact ih

/-- **Confirming a balance protects every earlier booked month in both preview and save**:
when an edit confirms the balance on `c.confirmDay` and every existing share row is strictly
before `c.confirmDay`, neither `previewAccountEdit` nor `savedAccountEdit` rewrites any month. -/
theorem balance_confirmation_protects_prior_shares (confirmedMonth : Nat) (recalcFrom : Option Nat)
    (recalcAll : Bool) (bAfter : LoanBook) (c : BalanceConfirmation)
    (hu : UniqueShares bAfter.rows)
    (hprior : ∀ r ∈ bAfter.rows, (match r.kind with | .share _ => True | _ => False) → r.day < c.confirmDay) :
    previewAccountEdit confirmedMonth recalcFrom recalcAll bAfter (some c) = (0, 0) ∧
      savedAccountEdit confirmedMonth recalcFrom recalcAll bAfter (some c) = (0, 0) := by
  have heq := preview_equals_saved confirmedMonth recalcFrom recalcAll bAfter (some c) hu
  suffices hs : savedAccountEdit confirmedMonth recalcFrom recalcAll bAfter (some c) = (0, 0) by
    exact ⟨heq.trans hs, hs⟩
  let cm := (applyBalanceConfirmation confirmedMonth bAfter (some c)).1
  let b' := (applyBalanceConfirmation confirmedMonth bAfter (some c)).2
  have hall : ∀ r ∈ b'.rows, (match r.kind with | .share _ => True | _ => False) → r.day < b'.confirmedDay := by
    intro r hr hsh
    have hcb : c.confirmDay ≤ b'.confirmedDay := Nat.le_max_right bAfter.confirmedDay c.confirmDay
    have hmem : r ∈ bAfter.rows := by
      dsimp only [b', applyBalanceConfirmation] at hr
      split at hr
      · exact hr
      · rcases List.mem_append.mp hr with h1 | h2
        · exact h1
        · simp at h2; rw [h2] at hsh; cases hsh
    exact Nat.lt_of_lt_of_le (hprior r hmem hsh) hcb
  have hrestate : restateTerms cm recalcFrom (recalcAll || true) b' = b' := by
    unfold restateTerms
    exact restatePart_noop_before_confirmed cm .interest (partMonths b'.rows .interest recalcFrom (recalcAll || true)) b' hall
  have hu' := applyBalanceConfirmation_unique confirmedMonth bAfter (some c) hu
  have hshareSelf : ∀ r ∈ b'.rows, ∀ k, r.kind = .share k → shareStated b'.rows k r.month = r.stated := by
    intro r hr k hk
    unfold shareStated
    cases hf : b'.rows.find? (isShareRow k r.month) with
    | none =>
      have hfalse := List.find?_eq_none.mp hf r hr
      simp [isShareRow, hk] at hfalse
    | some x =>
      have hxmem := List.mem_of_find?_eq_some hf
      have hxpred := List.find?_some hf
      have hrpred : isShareRow k r.month r = true := by simp [isShareRow, hk]
      have hlen := hu' k r.month
      have heqRow : x = r := by
        have hfil : ∀ (xs : List BookRow), (xs.filter (isShareRow k r.month)).length ≤ 1 →
            x ∈ xs → r ∈ xs → isShareRow k r.month x = true → isShareRow k r.month r = true → x = r := by
          intro xs
          induction xs with
          | nil => intro _ hx; cases hx
          | cons y ys ih =>
            intro hl hx hr' hxp hrp
            rcases List.mem_cons.mp hx with rfl | hxt
            · rcases List.mem_cons.mp hr' with rfl | hrt
              · rfl
              · simp only [List.filter_cons, hxp, ↓reduceIte, List.length_cons] at hl
                have hpos : 0 < (ys.filter (isShareRow k r.month)).length :=
                  List.length_pos_of_mem (List.mem_filter.mpr ⟨hrt, hrp⟩)
                omega
            · rcases List.mem_cons.mp hr' with rfl | hrt
              · simp only [List.filter_cons, hrp, ↓reduceIte, List.length_cons] at hl
                have hpos : 0 < (ys.filter (isShareRow k r.month)).length :=
                  List.length_pos_of_mem (List.mem_filter.mpr ⟨hxt, hxp⟩)
                omega
              · simp only [List.filter_cons] at hl
                split at hl
                · simp only [List.length_cons] at hl
                  have hpos : 0 < (ys.filter (isShareRow k r.month)).length :=
                    List.length_pos_of_mem (List.mem_filter.mpr ⟨hxt, hxp⟩)
                  omega
                · exact ih hl hxt hrt hxp hrp
        exact hfil b'.rows hlen hxmem hr hxpred hrpred
      rw [heqRow]
  have hms : ∀ (xs : List BookRow), (∀ r ∈ xs, r ∈ b'.rows) →
      xs.foldl (fun ms r =>
        match r.kind with
        | .share k => if shareStated b'.rows k r.month = r.stated then ms else insertMonth r.month ms
        | _ => ms) [] = [] := by
    intro xs hxs
    induction xs with
    | nil => rfl
    | cons r rest ih =>
      simp only [List.foldl_cons]
      cases hk : r.kind with
      | share k =>
        dsimp only
        rw [hshareSelf r (hxs r (by simp)) k hk]
        simp only [↓reduceIte]
        exact ih (fun y hy => hxs y (by simp [hy]))
      | _ => exact ih (fun y hy => hxs y (by simp [hy]))
  unfold savedAccountEdit savedTermsOutcome
  dsimp only [Option.isSome]
  change ((b'.rows.filter fun r => match r.kind with | .share _ => true | _ => false).foldl (fun ms r =>
    match r.kind with
    | .share k => if shareStated (restateTerms cm recalcFrom (recalcAll || true) b').rows k r.month = r.stated then ms else insertMonth r.month ms
    | _ => ms) [] |>.length, currentOwed (restateTerms cm recalcFrom (recalcAll || true) b') - currentOwed b') = (0, 0)
  rw [hrestate, hms _ (fun r hr => (List.mem_filter.mp hr).1)]
  simp

/-! #### Transfer-to-loan preview (`repay.PreviewAdded` / `Accounts.PreviewTransfer` + `loans.bookShares`) -/

/-- The payment that a new entry goes with when `pay` was added: `pay` for interest, and for taxes and
insurance the one that now completes the regular payment, which is a later one when `pay` is a part before it. -/
def bookedAt (k : PartKind) (b : LoanBook) (pay : BookRow) : BookRow :=
  match k with
  | .interest => pay
  | .included => (anchorPayment b.rows b.minPay b.includes .included pay.month).getD pay

/-- Whether the regular payment of a month was made, whole or in parts. -/
def wholeMonth (b : LoanBook) (month : Nat) : Bool :=
  b.rows.any fun r => r.month = month && isPaymentRow r && 0 < includedOf b.minPay b.includes (paidUpTo b.rows r)

/-- Exact model of adding one share entry for a fresh transfer payment `pay` (`Book.bookFor` and
`Book.bookIncluded` in `internal/repay`). `had` says that the month had its first payment before, or for taxes and
insurance its regular one. -/
def addPartForTransfer (confirmedMonth : Nat) (k : PartKind) (hadExistingPayInMonth : Bool)
    (b : LoanBook) (pay : BookRow) : LoanBook :=
  if (b.rows.find? (isShareRow k pay.month)).isSome || (bookedAt k b pay).day < b.confirmedDay || hadExistingPayInMonth then
    b
  else
    let amt := partAmount confirmedMonth k b (bookedAt k b pay)
    if amt = 0 || bookCharged b pay.month amt then
      b
    else
      { b with rows := b.rows ++ [{ id := 0, day := (bookedAt k b pay).day, month := pay.month,
                                    kind := .share k, stated := -(amt : Int),
                                    cleared := false, isTransfer := false, byPerson := false }] }

/-- Exact model of `Book.Follow` (`internal/repay/follow.go`), which `loans.bookShares` and
`repay.PreviewAdded` both call, when a single new transfer payment `pay` has been inserted into `b.rows`: visits every existing share month
`≥ pay.month` together with `pay.month` in ascending order, restating existing share entries and
booking a new entry for `pay.month` when none exists yet. -/
def followPartAdded (confirmedMonth : Nat) (k : PartKind) (hadExistingPayInMonth : Bool)
    (b : LoanBook) (pay : BookRow) : LoanBook :=
  let months := insertMonth pay.month (partMonths b.rows k (some pay.month) false)
  months.foldl (fun acc m =>
    if (acc.rows.find? (isShareRow k m)).isSome then
      (restateMonth confirmedMonth k m acc).2
    else if m = pay.month then
      addPartForTransfer confirmedMonth k hadExistingPayInMonth acc pay
    else
      acc) b

/-- Exact model of the loan book after a transfer payment `pay` is inserted and `loans.bookShares`
runs (`IncludedPart` first, then `InterestPart`). -/
def bookTransferShares (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow) : LoanBook :=
  let hadExistingPay := b.rows.any fun r => r.month = pay.month && isPaymentRow r
  let bWithPay : LoanBook := { b with rows := b.rows ++ [pay] }
  let bInc := followPartAdded confirmedMonth .included (wholeMonth b pay.month) bWithPay pay
  followPartAdded confirmedMonth .interest hadExistingPay bInc pay

/-- Transfer preview on a loan account (`Accounts.PreviewTransfer` via `repay.PreviewAdded`):
returns `(before, change, after)` through `max today pay.day`. -/
def previewTransferToLoan (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow) (today : Nat) :
    Int × Int × Int :=
  let through := max today pay.day
  let before := balanceThrough b through
  let after := balanceThrough (bookTransferShares confirmedMonth b pay) through
  (before, after - before, after)

/-- What `Book.Follow` reports it did, for `loans.bookShares` to write down (`repay.Booked`): one entry
put in place (booked anew, or worked out anew), or one taken back. -/
inductive ShareWrite where
  | put (k : PartKind) (month : Nat) (r : BookRow)
  | drop (k : PartKind) (month : Nat)

/-- One write to the saved entries, which are found by id: the part, the loan and the month. -/
def applyWrite (rows : List BookRow) : ShareWrite → List BookRow
  | .put k m r => if (rows.find? (isShareRow k m)).isSome then replaceShare k m r rows else rows ++ [r]
  | .drop k m => removeShare k m rows

/-- The writes of `Book.Restate` (its `before` and `after`). -/
def restateWrites (confirmedMonth : Nat) (k : PartKind) (month : Nat) (b : LoanBook) : List ShareWrite :=
  match b.rows.find? (isShareRow k month) with
  | none => []
  | some entry =>
    if entry.cleared || entry.isTransfer || entry.byPerson || entry.day < b.confirmedDay then []
    else
      match anchorPayment b.rows b.minPay b.includes k month with
      | none => []
      | some pay =>
        if pay.day < b.confirmedDay then []
        else
          let without : LoanBook := { b with rows := removeShare k month b.rows }
          let amt := restatedAmount confirmedMonth k without entry pay
          if 0 < amt && bookCharged without month amt then [.drop k month]
          else if entry.stated = -(amt : Int) && entry.day = pay.day then []
          else [.put k month { entry with day := pay.day, stated := -(amt : Int) }]

/-- The writes of `Book.bookFor` and `Book.bookIncluded`. -/
def addWrites (confirmedMonth : Nat) (k : PartKind) (hadExistingPayInMonth : Bool)
    (b : LoanBook) (pay : BookRow) : List ShareWrite :=
  if (b.rows.find? (isShareRow k pay.month)).isSome || (bookedAt k b pay).day < b.confirmedDay || hadExistingPayInMonth then []
  else
    let amt := partAmount confirmedMonth k b (bookedAt k b pay)
    if amt = 0 || bookCharged b pay.month amt then []
    else [.put k pay.month { id := 0, day := (bookedAt k b pay).day, month := pay.month, kind := .share k,
                             stated := -(amt : Int), cleared := false, isTransfer := false, byPerson := false }]

/-- `Book.Follow` with what it reports: the book in memory goes on from month to month, and the writes
are collected. -/
def followWrites (confirmedMonth : Nat) (k : PartKind) (hadExistingPayInMonth : Bool)
    (b : LoanBook) (pay : BookRow) : List ShareWrite :=
  let months := insertMonth pay.month (partMonths b.rows k (some pay.month) false)
  (months.foldl (fun (acc : LoanBook × List ShareWrite) m =>
    if (acc.1.rows.find? (isShareRow k m)).isSome then
      ((restateMonth confirmedMonth k m acc.1).2, acc.2 ++ restateWrites confirmedMonth k m acc.1)
    else if m = pay.month then
      (addPartForTransfer confirmedMonth k hadExistingPayInMonth acc.1 pay,
        acc.2 ++ addWrites confirmedMonth k hadExistingPayInMonth acc.1 pay)
    else acc) (b, [])).2

/-- The entries in the store after `Accounts.Transfer` saved `pay` and `loans.bookShares` wrote down
what `Follow` reported, first for the escrow and then for the interest. The store never sees the book
in memory: it holds what it held, `pay`, and the writes. -/
def savedRows (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow) : List BookRow :=
  let hadExistingPay := b.rows.any fun r => r.month = pay.month && isPaymentRow r
  let withPay : LoanBook := { b with rows := b.rows ++ [pay] }
  let escrow := followWrites confirmedMonth .included (wholeMonth b pay.month) withPay pay
  let interest := followWrites confirmedMonth .interest hadExistingPay
    (followPartAdded confirmedMonth .included (wholeMonth b pay.month) withPay pay) pay
  interest.foldl applyWrite (escrow.foldl applyWrite (b.rows ++ [pay]))

/-- What a person reads on the loan after saving: `(before, change, after)` through `max today pay.day`,
from the entries in the store. -/
def savedTransferToLoan (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow) (today : Nat) :
    Int × Int × Int :=
  let through := max today pay.day
  let before := balanceThrough b through
  let after := balanceThrough { b with rows := savedRows confirmedMonth b pay } through
  (before, after - before, after)

private theorem balanceThrough_append_row (b : LoanBook) (r : BookRow) (throughDay : Nat) :
    balanceThrough { b with rows := b.rows ++ [r] } throughDay =
      balanceThrough b throughDay + if r.day ≤ throughDay then r.stated else 0 := by
  unfold balanceThrough
  simp only [List.filter_append, List.map_append, List.sum_append, List.filter_cons, List.filter_nil]
  by_cases h : r.day ≤ throughDay
  · simp [h, Int.add_assoc]
  · simp [h]

private theorem bookInterest_append_same_day_payment (confirmedMonth : Nat) (b : LoanBook)
    (pay : BookRow) (hpos : 0 < pay.day) :
    bookInterest confirmedMonth { b with rows := b.rows ++ [pay] } pay =
      bookInterest confirmedMonth b pay := by
  unfold bookInterest
  have hnotle : ¬ (pay.day ≤ pay.day - 1) := by omega
  have hbal : balanceThrough { b with rows := b.rows ++ [pay] } (pay.day - 1) =
      balanceThrough b (pay.day - 1) := by
    rw [balanceThrough_append_row, ite_eq_right hnotle, Int.add_zero]
  have hnotlt : ¬ (pay.day < pay.day) := Nat.lt_irrefl pay.day
  have hfold :
      (b.rows ++ [pay]).foldl (fun (bestDay, bestMonth) r =>
        if isPaymentRow r && r.day < pay.day && bestDay < r.day then (r.day, r.month)
        else (bestDay, bestMonth)) (b.confirmedDay, confirmedMonth) =
      b.rows.foldl (fun (bestDay, bestMonth) r =>
        if isPaymentRow r && r.day < pay.day && bestDay < r.day then (r.day, r.month)
        else (bestDay, bestMonth)) (b.confirmedDay, confirmedMonth) := by
    rw [List.foldl_append, List.foldl_cons, List.foldl_nil]
    simp [hnotlt]
  simp only [hbal, hfold]

private theorem bookCharged_append_payment (b : LoanBook) (pay : BookRow) (month est : Nat)
    (hpay : pay.kind = .payment) :
    bookCharged { b with rows := b.rows ++ [pay] } month est = bookCharged b month est := by
  unfold bookCharged
  simp [List.any_append, isChargeRow, hpay]

/-- **Inserting a fresh transfer payment into a clean month leaves the exact balance reduced by
`pay.stated - interest`**: proves that running `loans.bookShares` after inserting `pay` computes the
same interest as on the pre-transfer book `b` and reduces the ending loan balance by the exact
payment minus that month's interest. -/
theorem transfer_first_payment_exact_after (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow)
    (today : Nat)
    (hpay : pay.kind = .payment)
    (hday : 0 < pay.day)
    (hconf : b.confirmedDay ≤ pay.day)
    (hnoInc : b.includes = 0)
    (hnoPay : (b.rows.any fun r => r.month = pay.month && isPaymentRow r) = false)
    (hnoIncShares : partMonths (b.rows ++ [pay]) .included (some pay.month) false = [])
    (hnoIntShares : partMonths (b.rows ++ [pay]) .interest (some pay.month) false = [])
    (hnoIncHere : (b.rows ++ [pay]).find? (isShareRow .included pay.month) = none)
    (hnoIntHere : (b.rows ++ [pay]).find? (isShareRow .interest pay.month) = none)
    (hnoCharge : bookCharged b pay.month (bookInterest confirmedMonth b pay) = false) :
    (previewTransferToLoan confirmedMonth b pay today).2.2 =
      balanceThrough b (max today pay.day) + pay.stated - (bookInterest confirmedMonth b pay : Int) := by
  have hle : pay.day ≤ max today pay.day := Nat.le_max_right today pay.day
  have hnotlt : ¬ (pay.day < b.confirmedDay) := Nat.not_lt.mpr hconf
  have hinc0 : ∀ at_, partAmount confirmedMonth .included { b with rows := b.rows ++ [pay] } at_ = 0 := by
    intro at_
    unfold partAmount includedOf
    simp [hnoInc]
  have hwhole : wholeMonth b pay.month = false := by simp [wholeMonth, includedOf, hnoInc]
  have hincBook :
      followPartAdded confirmedMonth .included false { b with rows := b.rows ++ [pay] } pay =
        { b with rows := b.rows ++ [pay] } := by
    unfold followPartAdded
    rw [hnoIncShares]
    simp only [insertMonth, List.foldl_cons, List.foldl_nil, hnoIncHere, Option.isSome_none,
      Bool.false_eq_true, ↓reduceIte, addPartForTransfer, Bool.or_false,
      hinc0, decide_true, Bool.true_or, ite_self]
  unfold previewTransferToLoan bookTransferShares
  dsimp only
  rw [hnoPay, hwhole, hincBook]
  unfold followPartAdded
  rw [hnoIntShares]
  simp only [insertMonth, List.foldl_cons, List.foldl_nil, hnoIntHere, Option.isSome_none,
    Bool.false_eq_true, ↓reduceIte, addPartForTransfer, bookedAt, hnotlt, decide_false, Bool.or_false,
    partAmount, bookInterest_append_same_day_payment confirmedMonth b pay hday,
    bookCharged_append_payment b pay pay.month _ hpay, hnoCharge]
  by_cases hz : bookInterest confirmedMonth b pay = 0
  · simp only [hz, decide_true, ↓reduceIte]
    rw [balanceThrough_append_row, ite_eq_left hle]
    omega
  · simp only [hz, decide_false, Bool.false_eq_true, ↓reduceIte]
    have h1 := balanceThrough_append_row { b with rows := b.rows ++ [pay] }
      { id := 0, day := pay.day, month := pay.month, kind := .share .interest,
        stated := -(bookInterest confirmedMonth b pay : Int),
        cleared := false, isTransfer := false, byPerson := false }
      (max today pay.day)
    rw [h1, ite_eq_left hle, balanceThrough_append_row, ite_eq_left hle]
    dsimp only
    omega

/-- **Several transfers in one month never double-book interest or escrow**: when `b` already has a
payment in `pay.month` and no share row exists for `(k, pay.month)` or later, `followPartAdded`
leaves the book unchanged. -/
theorem transfer_second_payment_no_new_share (confirmedMonth : Nat) (k : PartKind) (b : LoanBook)
    (pay : BookRow)
    (hnoShares : partMonths b.rows k (some pay.month) false = [])
    (hnoHere : b.rows.find? (isShareRow k pay.month) = none) :
    followPartAdded confirmedMonth k true b pay = b := by
  unfold followPartAdded
  rw [hnoShares]
  simp only [insertMonth, List.foldl_cons, List.foldl_nil, hnoHere, Option.isSome_none,
    Bool.false_eq_true, ↓reduceIte, addPartForTransfer, Bool.or_true]

/-- **A loan without a rate (`rateOn pay.day = 0`) books zero interest on a transfer** when no
existing interest share exists in `pay.month` or later. -/
theorem transfer_zero_apr_no_interest (confirmedMonth : Nat) (hadExisting : Bool) (b : LoanBook)
    (pay : BookRow)
    (hz : b.rateOn pay.day = 0)
    (hnoShares : partMonths b.rows .interest (some pay.month) false = [])
    (hnoHere : b.rows.find? (isShareRow .interest pay.month) = none) :
    followPartAdded confirmedMonth .interest hadExisting b pay = b := by
  unfold followPartAdded
  rw [hnoShares]
  simp only [insertMonth, List.foldl_cons, List.foldl_nil, hnoHere, Option.isSome_none,
    Bool.false_eq_true, ↓reduceIte, addPartForTransfer, bookedAt, partAmount,
    bookInterest_zero_apr confirmedMonth b pay hz, decide_true, Bool.true_or]
  split <;> rfl

private theorem addPartForTransfer_preserves_find (confirmedMonth : Nat) (k : PartKind)
    (hadExisting : Bool) (b : LoanBook) (pay : BookRow) (m : Nat) (entry : BookRow)
    (hfind : b.rows.find? (isShareRow k m) = some entry) :
    (addPartForTransfer confirmedMonth k hadExisting b pay).rows.find? (isShareRow k m) = some entry := by
  unfold addPartForTransfer
  split
  · exact hfind
  · dsimp only
    split
    · exact hfind
    · dsimp only
      rw [List.find?_append, hfind]
      rfl

/-- **A protected share (e.g. corrected by a person `byPerson`, cleared, transfer, or before
`confirmedDay`) is never changed or deleted by any transfer** in the same or an earlier month. -/
theorem transfer_preserves_protected_share (confirmedMonth : Nat) (k : PartKind)
    (hadExisting : Bool) (b : LoanBook) (pay : BookRow) (m : Nat) (entry : BookRow)
    (hfind : b.rows.find? (isShareRow k m) = some entry)
    (hprot : entry.cleared = true ∨ entry.isTransfer = true ∨ entry.byPerson = true ∨ entry.day < b.confirmedDay) :
    (followPartAdded confirmedMonth k hadExisting b pay).rows.find? (isShareRow k m) = some entry := by
  have hstep : ∀ (ms : List Nat) (acc : LoanBook),
      acc.confirmedDay = b.confirmedDay →
      acc.rows.find? (isShareRow k m) = some entry →
      (ms.foldl (fun a mo =>
        if (a.rows.find? (isShareRow k mo)).isSome then (restateMonth confirmedMonth k mo a).2
        else if mo = pay.month then addPartForTransfer confirmedMonth k hadExisting a pay
        else a) acc).rows.find? (isShareRow k m) = some entry := by
    intro ms
    induction ms with
    | nil => intro acc _ hf; exact hf
    | cons mo rest ih =>
      intro acc hcd hf
      simp only [List.foldl_cons]
      by_cases hex : (acc.rows.find? (isShareRow k mo)).isSome
      · simp only [hex, ↓reduceIte]
        have hcd' : (restateMonth confirmedMonth k mo acc).2.confirmedDay = b.confirmedDay := by
          unfold restateMonth
          cases acc.rows.find? (isShareRow k mo) with
          | none => exact hcd
          | some e =>
            dsimp only
            split
            · exact hcd
            · cases anchorPayment acc.rows acc.minPay acc.includes k mo with
              | none => exact hcd
              | some p =>
                dsimp only
                split
                · exact hcd
                · split
                  · exact hcd
                  · split <;> exact hcd
        have hf' : (restateMonth confirmedMonth k mo acc).2.rows.find? (isShareRow k m) = some entry := by
          by_cases hmeq : mo = m
          · subst hmeq
            have hprot' : entry.cleared = true ∨ entry.isTransfer = true ∨ entry.byPerson = true ∨ entry.day < acc.confirmedDay := by
              rw [hcd]; exact hprot
            rw [restate_preserves_protected confirmedMonth k mo acc entry hf hprot']
            exact hf
          · unfold restateMonth
            cases hfo : acc.rows.find? (isShareRow k mo) with
            | none => exact hf
            | some e =>
              dsimp only
              split
              · exact hf
              · cases anchorPayment acc.rows acc.minPay acc.includes k mo with
                | none => exact hf
                | some p =>
                  dsimp only
                  split
                  · exact hf
                  · split
                    · dsimp only
                      have hrem : ∀ xs, xs.find? (isShareRow k m) = some entry →
                          (removeShare k mo xs).find? (isShareRow k m) = some entry := by
                        intro xs
                        induction xs with
                        | nil => intro h; cases h
                        | cons y ys ihy =>
                          intro h
                          unfold removeShare
                          by_cases hyo : isShareRow k mo y = true
                          · have hym : isShareRow k m y = false := by
                              unfold isShareRow at hyo ⊢
                              simp only [Bool.and_eq_true, decide_eq_true_eq] at hyo
                              simp [hyo.1, hyo.2, hmeq]
                            rw [List.find?_cons_of_neg (by simp [hym])] at h
                            simpa [hyo] using h
                          · rw [ite_eq_right hyo]
                            cases hym : isShareRow k m y
                            · rw [List.find?_cons_of_neg (by simp [hym])] at h ⊢
                              exact ihy h
                            · rw [List.find?_cons_of_pos hym] at h ⊢
                              exact h
                      exact hrem acc.rows hf
                    · split
                      · exact hf
                      · dsimp only
                        have hrep : ∀ xs upd, xs.find? (isShareRow k m) = some entry →
                            upd.kind = e.kind → upd.month = e.month →
                            (replaceShare k mo upd xs).find? (isShareRow k m) = some entry := by
                          intro xs upd
                          induction xs with
                          | nil => intro h; cases h
                          | cons y ys ihy =>
                            intro h huk hum
                            unfold replaceShare
                            by_cases hyo : isShareRow k mo y = true
                            · have hym : isShareRow k m y = false := by
                                unfold isShareRow at hyo ⊢
                                simp only [Bool.and_eq_true, decide_eq_true_eq] at hyo
                                simp [hyo.1, hyo.2, hmeq]
                              have hupm : isShareRow k m upd = false := by
                                have hep := List.find?_some hfo
                                unfold isShareRow at hep ⊢
                                simp only [Bool.and_eq_true, decide_eq_true_eq] at hep
                                simp [huk, hum, hep.1, hep.2, hmeq]
                              rw [List.find?_cons_of_neg (by simp [hym])] at h
                              rw [ite_eq_left hyo, List.find?_cons_of_neg (by simp [hupm])]
                              exact h
                            · rw [ite_eq_right hyo]
                              cases hym : isShareRow k m y
                              · rw [List.find?_cons_of_neg (by simp [hym])] at h ⊢
                                exact ihy h huk hum
                              · rw [List.find?_cons_of_pos hym] at h ⊢
                                exact h
                        exact hrep acc.rows _ hf rfl rfl
        exact ih _ hcd' hf'
      · simp only [hex]
        by_cases hmp : mo = pay.month
        · simp only [hmp, ↓reduceIte]
          have hcd' : (addPartForTransfer confirmedMonth k hadExisting acc pay).confirmedDay = b.confirmedDay := by
            unfold addPartForTransfer
            split
            · exact hcd
            · dsimp only
              split <;> exact hcd
          exact ih _ hcd' (addPartForTransfer_preserves_find confirmedMonth k hadExisting acc pay m entry hf)
        · simp only [hmp, ↓reduceIte]
          exact ih acc hcd hf
  exact hstep _ b rfl hfind

private theorem restateWrites_apply (confirmedMonth : Nat) (k : PartKind) (month : Nat) (b : LoanBook) :
    (restateWrites confirmedMonth k month b).foldl applyWrite b.rows =
      (restateMonth confirmedMonth k month b).2.rows := by
  unfold restateWrites restateMonth
  cases hf : b.rows.find? (isShareRow k month) with
  | none => rfl
  | some entry =>
    dsimp only
    split
    · rfl
    · cases anchorPayment b.rows b.minPay b.includes k month with
      | none => rfl
      | some pay =>
        dsimp only
        split
        · rfl
        · split
          · rfl
          · split
            · rfl
            · simp only [List.foldl_cons, List.foldl_nil, applyWrite, hf, Option.isSome_some, ↓reduceIte]

private theorem addWrites_apply (confirmedMonth : Nat) (k : PartKind) (had : Bool) (b : LoanBook) (pay : BookRow) :
    (addWrites confirmedMonth k had b pay).foldl applyWrite b.rows =
      (addPartForTransfer confirmedMonth k had b pay).rows := by
  unfold addWrites addPartForTransfer
  cases hf : (b.rows.find? (isShareRow k pay.month)).isSome with
  | true => rfl
  | false =>
    split
    · rfl
    · dsimp only
      split
      · rfl
      · simp only [List.foldl_cons, List.foldl_nil, applyWrite, hf, Bool.false_eq_true, ↓reduceIte]

private theorem addPartForTransfer_opening (confirmedMonth : Nat) (k : PartKind) (had : Bool) (b : LoanBook)
    (pay : BookRow) : (addPartForTransfer confirmedMonth k had b pay).opening = b.opening := by
  unfold addPartForTransfer
  split
  · rfl
  · dsimp only
    split <;> rfl

private theorem followPartAdded_opening (confirmedMonth : Nat) (k : PartKind) (had : Bool) (b : LoanBook)
    (pay : BookRow) : (followPartAdded confirmedMonth k had b pay).opening = b.opening := by
  unfold followPartAdded
  generalize insertMonth pay.month (partMonths b.rows k (some pay.month) false) = months
  induction months generalizing b with
  | nil => rfl
  | cons m rest ih =>
    simp only [List.foldl_cons]
    rw [ih]
    split
    · exact restateMonth_opening confirmedMonth k m b
    · split
      · exact addPartForTransfer_opening confirmedMonth k had b pay
      · rfl

/-- **What `Follow` reports is all that it did**: replaying its writes on the entries it started from
gives the entries of its book. -/
theorem followWrites_apply (confirmedMonth : Nat) (k : PartKind) (had : Bool) (b : LoanBook) (pay : BookRow) :
    (followWrites confirmedMonth k had b pay).foldl applyWrite b.rows =
      (followPartAdded confirmedMonth k had b pay).rows := by
  have hstep : ∀ (ms : List Nat) (acc : LoanBook × List ShareWrite),
      acc.2.foldl applyWrite b.rows = acc.1.rows →
      (ms.foldl (fun (acc : LoanBook × List ShareWrite) m =>
        if (acc.1.rows.find? (isShareRow k m)).isSome then
          ((restateMonth confirmedMonth k m acc.1).2, acc.2 ++ restateWrites confirmedMonth k m acc.1)
        else if m = pay.month then
          (addPartForTransfer confirmedMonth k had acc.1 pay, acc.2 ++ addWrites confirmedMonth k had acc.1 pay)
        else acc) acc).2.foldl applyWrite b.rows =
      (ms.foldl (fun a m =>
        if (a.rows.find? (isShareRow k m)).isSome then (restateMonth confirmedMonth k m a).2
        else if m = pay.month then addPartForTransfer confirmedMonth k had a pay
        else a) acc.1).rows := by
    intro ms
    induction ms with
    | nil => intro acc h; exact h
    | cons m rest ih =>
      intro acc h
      simp only [List.foldl_cons]
      split
      · exact ih _ (by dsimp only; rw [List.foldl_append, h]; exact restateWrites_apply confirmedMonth k m acc.1)
      · split
        · exact ih _ (by dsimp only; rw [List.foldl_append, h]; exact addWrites_apply confirmedMonth k had acc.1 pay)
        · exact ih acc h
  exact hstep _ (b, []) rfl

/-- **The preview of a payment to a loan is what saving leaves on it**, with the interest and the escrow
that saving books and the later months that it works out anew. The preview reads the book in memory; the
saved balance is read from the store, which only got the payment and the writes. -/
theorem previewTransfer_equals_savedTransfer (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow)
    (today : Nat) :
    previewTransferToLoan confirmedMonth b pay today = savedTransferToLoan confirmedMonth b pay today := by
  have hrows : savedRows confirmedMonth b pay = (bookTransferShares confirmedMonth b pay).rows := by
    unfold savedRows bookTransferShares
    dsimp only
    rw [followWrites_apply confirmedMonth .included _ { b with rows := b.rows ++ [pay] } pay, followWrites_apply]
  have hopen : (bookTransferShares confirmedMonth b pay).opening = b.opening := by
    unfold bookTransferShares
    dsimp only
    rw [followPartAdded_opening, followPartAdded_opening]
  unfold previewTransferToLoan savedTransferToLoan
  dsimp only
  rw [hrows]
  unfold balanceThrough
  rw [hopen]

/-- **Preview equals saved, interest included**, for both ways to change what is owed on a loan: an edit
of the account or its terms, and a payment. -/
theorem preview_equals_saved_with_interest (confirmedMonth : Nat) (recalcFrom : Option Nat)
    (recalcAll : Bool) (b : LoanBook) (bc : Option BalanceConfirmation) (pay : BookRow)
    (today : Nat) (hu : UniqueShares b.rows) :
    previewAccountEdit confirmedMonth recalcFrom recalcAll b bc =
      savedAccountEdit confirmedMonth recalcFrom recalcAll b bc ∧
    previewTransferToLoan confirmedMonth b pay today = savedTransferToLoan confirmedMonth b pay today :=
  ⟨preview_equals_saved confirmedMonth recalcFrom recalcAll b bc hu,
   previewTransfer_equals_savedTransfer confirmedMonth b pay today⟩

/-- Exact model of `Book.Missing` (`internal/repay/book.go:141-178`, including the fix for an extra
payment in an already-confirmed month) over a chronologically sorted list of payment rows `payments`
after `b.confirmedDay` and `≤ today`, returning both the total missing interest and the list of
newly booked share rows. -/
def missingFold (confirmedMonth : Nat) (confirmedMonths : List Nat) (today : Nat) :
    LoanBook → Option Nat → List BookRow → Nat × List BookRow
  | _, _, [] => (0, [])
  | full, prevMonth, pay :: rest =>
    if pay.day ≤ full.confirmedDay ∨ today < pay.day ∨ !isPaymentRow pay then
      missingFold confirmedMonth confirmedMonths today full prevMonth rest
    else if confirmedMonths.contains pay.month ∨ prevMonth = some pay.month ∨
        (full.rows.find? (isShareRow .interest pay.month)).isSome then
      missingFold confirmedMonth confirmedMonths today full (some pay.month) rest
    else
      let amt := bookInterest confirmedMonth full pay
      if amt = 0 ∨ bookCharged full pay.month amt then
        missingFold confirmedMonth confirmedMonths today full (some pay.month) rest
      else
        let entry : BookRow :=
          { id := 0, day := pay.day, month := pay.month, kind := .share .interest, stated := -(amt : Int) }
        let full' := { full with rows := full.rows ++ [entry] }
        let (restTot, restRows) := missingFold confirmedMonth confirmedMonths today full' (some pay.month) rest
        (amt + restTot, entry :: restRows)

/-- Booking all missing interest entries returned by `missingFold` into `b`. -/
def applyMissing (b : LoanBook) (booked : List BookRow) : LoanBook :=
  { b with rows := b.rows ++ booked }

private theorem find_append_some (p : BookRow → Bool) (xs ys : List BookRow) (y : BookRow)
    (hy : y ∈ ys) (hp : p y = true) :
    ((xs ++ ys).find? p).isSome = true := by
  cases hf : (xs ++ ys).find? p with
  | some _ => rfl
  | none =>
    have hnone := List.find?_eq_none.mp hf y (List.mem_append_right xs hy)
    simp [hp] at hnone

/-- **At 0% interest (when `rateOn` is 0 for every payment day), `Book.Missing` always returns 0.** -/
theorem missing_zero_apr (confirmedMonth : Nat) (confirmedMonths : List Nat) (today : Nat)
    (b : LoanBook) (hzero : ∀ d, b.rateOn d = 0) :
    ∀ prev payments,
      (missingFold confirmedMonth confirmedMonths today b prev payments).1 = 0 ∧
      (missingFold confirmedMonth confirmedMonths today b prev payments).2 = [] := by
  intro prev payments
  induction payments generalizing prev with
  | nil => simp [missingFold]
  | cons pay rest ih =>
    unfold missingFold
    split
    · exact ih prev
    · split
      · exact ih (some pay.month)
      · have hi : bookInterest confirmedMonth b pay = 0 := bookInterest_zero_apr confirmedMonth b pay (hzero pay.day)
        simp only [hi, true_or, ↓reduceIte]
        exact ih (some pay.month)

/-- Helper: if every active month in `payments` already has an interest share row (or is in
`confirmedMonths`, or equals `prevMonth`), `missingFold` returns `(0, [])`. -/
private theorem missingFold_zero_when_covered (confirmedMonth : Nat) (confirmedMonths : List Nat) (today : Nat) :
    ∀ (payments : List BookRow) (full : LoanBook) (prev : Option Nat),
      (∀ p ∈ payments, p.day > full.confirmedDay → p.day ≤ today → isPaymentRow p = true →
        (full.rows.find? (isShareRow .interest p.month)).isSome = true ∨
        confirmedMonths.contains p.month = true) →
      (missingFold confirmedMonth confirmedMonths today full prev payments).1 = 0 ∧
      (missingFold confirmedMonth confirmedMonths today full prev payments).2 = [] := by
  intro payments
  induction payments with
  | nil => intro _ _ _; simp [missingFold]
  | cons pay rest ih =>
    intro full prev hcov
    unfold missingFold
    by_cases hskip : pay.day ≤ full.confirmedDay ∨ today < pay.day ∨ !isPaymentRow pay
    · rw [ite_eq_left hskip]
      exact ih full prev (fun p hp => hcov p (by simp [hp]))
    · rw [ite_eq_right hskip]
      have h1 : pay.day > full.confirmedDay := by omega
      have h2 : pay.day ≤ today := by omega
      have h3 : isPaymentRow pay = true := by
        cases hb : isPaymentRow pay <;> simp_all
      have hc := hcov pay (by simp) h1 h2 h3
      have hcond : confirmedMonths.contains pay.month = true ∨ prev = some pay.month ∨
          (full.rows.find? (isShareRow .interest pay.month)).isSome = true := by
        rcases hc with h | h
        · exact Or.inr (Or.inr h)
        · exact Or.inl h
      rw [ite_eq_left hcond]
      exact ih full (some pay.month) (fun p hp => hcov p (by simp [hp]))

/-- Appending interest share rows with `day ≥ pay.day` never changes `bookInterest` or `bookCharged`
for `pay` (when `0 < pay.day`, because `balanceThrough` only reads days `≤ pay.day - 1`, and share
rows are neither payment rows nor lender charges). -/
private theorem bookInterest_append_later_shares (confirmedMonth : Nat) (b : LoanBook) (pay : BookRow)
    (hpos : 0 < pay.day) (added : List BookRow)
    (hsh : ∀ r ∈ added, r.kind = .share .interest ∧ pay.day ≤ r.day) :
    bookInterest confirmedMonth { b with rows := b.rows ++ added } pay =
      bookInterest confirmedMonth b pay ∧
    ∀ est, bookCharged { b with rows := b.rows ++ added } pay.month est =
      bookCharged b pay.month est := by
  have hfilt : (b.rows ++ added).filter (fun r => r.day ≤ pay.day - 1) =
      b.rows.filter (fun r => r.day ≤ pay.day - 1) := by
    rw [List.filter_append]
    have hempty : added.filter (fun r => r.day ≤ pay.day - 1) = [] := by
      apply List.filter_eq_nil_iff.mpr
      intro r hr
      have hge := (hsh r hr).2
      simp; omega
    rw [hempty, List.append_nil]
  have hbal : balanceThrough { b with rows := b.rows ++ added } (pay.day - 1) =
      balanceThrough b (pay.day - 1) := by
    unfold balanceThrough; simp [hfilt]
  have hfold : ∀ (st : Nat × Nat),
      (b.rows ++ added).foldl (fun (bestDay, bestMonth) r =>
        if isPaymentRow r && r.day < pay.day && bestDay < r.day then (r.day, r.month)
        else (bestDay, bestMonth)) st =
      b.rows.foldl (fun (bestDay, bestMonth) r =>
        if isPaymentRow r && r.day < pay.day && bestDay < r.day then (r.day, r.month)
        else (bestDay, bestMonth)) st := by
    intro st
    rw [List.foldl_append]
    suffices hnoop : ∀ (xs : List BookRow) (s : Nat × Nat),
        (∀ r ∈ xs, r.kind = .share .interest) →
        xs.foldl (fun (bestDay, bestMonth) r =>
          if isPaymentRow r && r.day < pay.day && bestDay < r.day then (r.day, r.month)
          else (bestDay, bestMonth)) s = s by
      exact hnoop added _ (fun r hr => (hsh r hr).1)
    intro xs
    induction xs with
    | nil => intro s _; rfl
    | cons r rest ih =>
      intro s hrs
      have hk := hrs r (by simp)
      have hnp : isPaymentRow r = false := by simp [isPaymentRow, hk]
      simp only [List.foldl_cons, hnp, Bool.false_and, Bool.false_eq_true, ↓reduceIte]
      exact ih s (fun x hx => hrs x (by simp [hx]))
  constructor
  · unfold bookInterest
    dsimp only
    rw [hbal, hfold]
  · intro est
    unfold bookCharged
    simp only [List.any_append]
    have hnone : added.any (fun r => r.month = pay.month && isChargeRow r && chargedMatch (-r.stated).toNat est) = false := by
      cases h : added.any (fun r => r.month = pay.month && isChargeRow r && chargedMatch (-r.stated).toNat est) with
      | false => rfl
      | true =>
        rcases List.any_eq_true.mp h with ⟨r, hr, hpred⟩
        have hk := (hsh r hr).1
        have hnc : isChargeRow r = false := by simp [isChargeRow, hk]
        simp [hnc] at hpred
    rw [hnone, Bool.or_false]

private theorem missingFold_entries_ge (confirmedMonth : Nat) (confirmedMonths : List Nat) (today : Nat) :
    ∀ (payments : List BookRow) (full : LoanBook) (prev : Option Nat) (minDay : Nat),
      (∀ p ∈ payments, minDay ≤ p.day) →
      ∀ r ∈ (missingFold confirmedMonth confirmedMonths today full prev payments).2,
        r.kind = .share .interest ∧ minDay ≤ r.day := by
  intro payments
  induction payments with
  | nil => intro _ _ _ _ r hr; simp [missingFold] at hr
  | cons pay rest ih =>
    intro full prev minDay hmin r hr
    have hpayMin : minDay ≤ pay.day := hmin pay (by simp)
    have hrestMin : ∀ p ∈ rest, minDay ≤ p.day := fun p hp => hmin p (by simp [hp])
    unfold missingFold at hr
    split at hr
    · exact ih full prev minDay hrestMin r hr
    · split at hr
      · exact ih full (some pay.month) minDay hrestMin r hr
      · dsimp only at hr
        split at hr
        · exact ih full (some pay.month) minDay hrestMin r hr
        · dsimp only at hr
          simp only [List.mem_cons] at hr
          rcases hr with rfl | hmem
          · exact ⟨rfl, hpayMin⟩
          · exact ih _ (some pay.month) minDay hrestMin r hmem

private theorem missingFold_idempotent_aux (confirmedMonth : Nat) (confirmedMonths : List Nat) (today : Nat) :
    ∀ (payments : List BookRow) (full : LoanBook) (prev : Option Nat),
      List.Pairwise (fun x y => x.day ≤ y.day) payments →
      ∀ (later : List BookRow),
        (∀ r ∈ later, r.kind = .share .interest ∧ ∀ p ∈ payments, p.day ≤ r.day) →
        (missingFold confirmedMonth confirmedMonths today
          { full with rows := full.rows ++ (missingFold confirmedMonth confirmedMonths today full prev payments).2 ++ later } prev payments).1 = 0 ∧
        (missingFold confirmedMonth confirmedMonths today
          { full with rows := full.rows ++ (missingFold confirmedMonth confirmedMonths today full prev payments).2 ++ later } prev payments).2 = [] := by
  intro payments
  induction payments with
  | nil => intro _ _ _ _ _; simp [missingFold]
  | cons pay rest ih =>
    intro full prev hpair later hlater
    have hpairRest : List.Pairwise (fun x y => x.day ≤ y.day) rest := (List.pairwise_cons.mp hpair).2
    have hpayLeRest : ∀ p ∈ rest, pay.day ≤ p.day := (List.pairwise_cons.mp hpair).1
    have hlaterRest : ∀ r ∈ later, r.kind = .share .interest ∧ ∀ p ∈ rest, p.day ≤ r.day :=
      fun r hr => ⟨(hlater r hr).1, fun p hp => (hlater r hr).2 p (by simp [hp])⟩
    by_cases hskip : pay.day ≤ full.confirmedDay ∨ today < pay.day ∨ !isPaymentRow pay
    · have hbooked : (missingFold confirmedMonth confirmedMonths today full prev (pay :: rest)).2 =
          (missingFold confirmedMonth confirmedMonths today full prev rest).2 := by
        conv => lhs; unfold missingFold
        rw [ite_eq_left hskip]
      rw [hbooked]
      have hstep : missingFold confirmedMonth confirmedMonths today
          { full with rows := full.rows ++ (missingFold confirmedMonth confirmedMonths today full prev rest).2 ++ later } prev (pay :: rest) =
          missingFold confirmedMonth confirmedMonths today
          { full with rows := full.rows ++ (missingFold confirmedMonth confirmedMonths today full prev rest).2 ++ later } prev rest := by
        conv => lhs; unfold missingFold
        rw [ite_eq_left hskip]
      rw [hstep]
      exact ih full prev hpairRest later hlaterRest
    · have hpayPos : 0 < pay.day := by omega
      by_cases hseen : confirmedMonths.contains pay.month = true ∨ prev = some pay.month ∨
          (full.rows.find? (isShareRow .interest pay.month)).isSome = true
      · have hbooked : (missingFold confirmedMonth confirmedMonths today full prev (pay :: rest)).2 =
            (missingFold confirmedMonth confirmedMonths today full (some pay.month) rest).2 := by
          conv => lhs; unfold missingFold
          rw [ite_eq_right hskip, ite_eq_left hseen]
        rw [hbooked]
        have hseen' : confirmedMonths.contains pay.month = true ∨ prev = some pay.month ∨
            ((full.rows ++ (missingFold confirmedMonth confirmedMonths today full (some pay.month) rest).2 ++ later).find?
              (isShareRow .interest pay.month)).isSome = true := by
          rcases hseen with h | h | h
          · exact Or.inl h
          · exact Or.inr (Or.inl h)
          · right; right
            cases hf : full.rows.find? (isShareRow .interest pay.month) with
            | none => rw [hf] at h; cases h
            | some x =>
              rw [List.append_assoc]
              cases hf2 : (full.rows ++ ((missingFold confirmedMonth confirmedMonths today full (some pay.month) rest).2 ++ later)).find?
                  (isShareRow .interest pay.month) with
              | some _ => rfl
              | none =>
                have hnone := List.find?_eq_none.mp hf2 x (List.mem_append_left _ (List.mem_of_find?_eq_some hf))
                have hxp := List.find?_some hf
                simp [hxp] at hnone
        have hstep : missingFold confirmedMonth confirmedMonths today
            { full with rows := full.rows ++ (missingFold confirmedMonth confirmedMonths today full (some pay.month) rest).2 ++ later } prev (pay :: rest) =
            missingFold confirmedMonth confirmedMonths today
            { full with rows := full.rows ++ (missingFold confirmedMonth confirmedMonths today full (some pay.month) rest).2 ++ later } (some pay.month) rest := by
          conv => lhs; unfold missingFold
          rw [ite_eq_right hskip, ite_eq_left hseen']
        rw [hstep]
        exact ih full (some pay.month) hpairRest later hlaterRest
      · let amt := bookInterest confirmedMonth full pay
        by_cases hzero : amt = 0 ∨ bookCharged full pay.month amt = true
        · have hbooked : (missingFold confirmedMonth confirmedMonths today full prev (pay :: rest)).2 =
              (missingFold confirmedMonth confirmedMonths today full (some pay.month) rest).2 := by
            conv => lhs; unfold missingFold
            rw [ite_eq_right hskip, ite_eq_right hseen]
            dsimp only; rw [ite_eq_left hzero]
          rw [hbooked]
          let restBooked := (missingFold confirmedMonth confirmedMonths today full (some pay.month) rest).2
          have hadded : ∀ r ∈ restBooked ++ later, r.kind = .share .interest ∧ pay.day ≤ r.day := by
            intro r hr
            rcases List.mem_append.mp hr with hrb | hl
            · exact missingFold_entries_ge confirmedMonth confirmedMonths today rest full (some pay.month) pay.day hpayLeRest r hrb
            · exact ⟨(hlater r hl).1, (hlater r hl).2 pay (by simp)⟩
          have hsame := bookInterest_append_later_shares confirmedMonth full pay hpayPos (restBooked ++ later) hadded
          have hstep : missingFold confirmedMonth confirmedMonths today
              { full with rows := full.rows ++ restBooked ++ later } prev (pay :: rest) =
              missingFold confirmedMonth confirmedMonths today
              { full with rows := full.rows ++ restBooked ++ later } (some pay.month) rest := by
            conv => lhs; unfold missingFold
            rw [ite_eq_right hskip]
            by_cases hseen2 : confirmedMonths.contains pay.month = true ∨ prev = some pay.month ∨
                ((full.rows ++ restBooked ++ later).find? (isShareRow .interest pay.month)).isSome = true
            · rw [ite_eq_left hseen2]
            · rw [ite_eq_right hseen2]
              dsimp only
              have heqRows : full.rows ++ restBooked ++ later = full.rows ++ (restBooked ++ later) := List.append_assoc _ _ _
              have hbi : bookInterest confirmedMonth { full with rows := full.rows ++ restBooked ++ later } pay = amt := by
                rw [heqRows]; exact hsame.1
              have hbc : bookCharged { full with rows := full.rows ++ restBooked ++ later } pay.month amt =
                  bookCharged full pay.month amt := by
                rw [heqRows]; exact hsame.2 amt
              rw [hbi, hbc, ite_eq_left hzero]
          rw [hstep]
          exact ih full (some pay.month) hpairRest later hlaterRest
        · let entry : BookRow :=
            { id := 0, day := pay.day, month := pay.month, kind := .share .interest, stated := -(amt : Int) }
          let full' := { full with rows := full.rows ++ [entry] }
          let restBooked := (missingFold confirmedMonth confirmedMonths today full' (some pay.month) rest).2
          have hbooked : (missingFold confirmedMonth confirmedMonths today full prev (pay :: rest)).2 =
              entry :: restBooked := by
            conv => lhs; unfold missingFold
            rw [ite_eq_right hskip, ite_eq_right hseen]
            dsimp only; rw [ite_eq_right hzero]
          rw [hbooked]
          have hentryFind : ((full.rows ++ (entry :: restBooked) ++ later).find? (isShareRow .interest pay.month)).isSome = true := by
            have hmem : entry ∈ (entry :: restBooked) ++ later := List.mem_append_left _ (List.mem_cons_self ..)
            have hpred : isShareRow .interest pay.month entry = true := by simp [isShareRow, entry]
            rw [List.append_assoc]
            exact find_append_some (isShareRow .interest pay.month) full.rows ((entry :: restBooked) ++ later) entry hmem hpred
          have hstep : missingFold confirmedMonth confirmedMonths today
              { full with rows := full.rows ++ (entry :: restBooked) ++ later } prev (pay :: rest) =
              missingFold confirmedMonth confirmedMonths today
              { full with rows := full.rows ++ (entry :: restBooked) ++ later } (some pay.month) rest := by
            conv => lhs; unfold missingFold
            rw [ite_eq_right hskip, ite_eq_left (Or.inr (Or.inr hentryFind))]
          rw [hstep]
          have hassoc : full.rows ++ (entry :: restBooked) ++ later = full'.rows ++ restBooked ++ later := by
            simp [full', List.append_assoc]
          rw [hassoc]
          exact ih full' (some pay.month) hpairRest later hlaterRest

/-- **Missing interest is booked once, however often it is asked for** — including after dated and
mid-month rate changes, day 31, 0% interest, the last payment, or loans in yen/dinars. -/
theorem missing_booked_once (confirmedMonth : Nat) (confirmedMonths : List Nat) (today : Nat)
    (b : LoanBook) (payments : List BookRow)
    (hsorted : List.Pairwise (fun x y => x.day ≤ y.day) payments) :
    let (_, booked) := missingFold confirmedMonth confirmedMonths today b none payments
    let after := applyMissing b booked
    (missingFold confirmedMonth confirmedMonths today after none payments).1 = 0 ∧
    (missingFold confirmedMonth confirmedMonths today after none payments).2 = [] := by
  have h := missingFold_idempotent_aux confirmedMonth confirmedMonths today payments b none hsorted [] (by simp)
  simpa [applyMissing, List.append_nil] using h

/-- **An extra payment in an already-confirmed month adds zero missing interest** (our fix for
`Book.Missing` matching `loans/booking.go`'s once-per-month rule). -/
theorem missing_skips_confirmed_month (confirmedMonth : Nat) (confirmedMonths : List Nat) (today : Nat)
    (b : LoanBook) (pay : BookRow) (hconf : confirmedMonths.contains pay.month = true) :
    (missingFold confirmedMonth confirmedMonths today b none [pay]).1 = 0 := by
  unfold missingFold
  split
  · rfl
  · rw [ite_eq_left (Or.inl hconf)]
    rfl

/-- **Paid plus owed equals borrowed plus interest (plus escrow/charges) at every point.**
Models any chronological sequence of loan ledger events:
- `pay amt`: payment reducing owed by `amt`
- `interest amt`: interest charge/booking increasing owed by `amt`
- `escrow amt`: taxes/insurance share booking increasing owed by `amt`
- `restateInt delta`: restatement adjusting booked interest by signed `delta` (`Int`)
- `restateEscrow delta`: restatement adjusting booked escrow by signed `delta` (`Int`). -/
inductive LoanEvent where
  | pay (amt : Nat)
  | interest (amt : Nat)
  | escrow (amt : Nat)
  | restateInt (delta : Int)
  | restateEscrow (delta : Int)
  deriving DecidableEq, Repr

structure LedgerTotals where
  owed : Int
  paid : Int
  interest : Int
  escrow : Int
  deriving DecidableEq, Repr

def applyEvent (s : LedgerTotals) : LoanEvent → LedgerTotals
  | .pay a => { s with owed := s.owed - a, paid := s.paid + a }
  | .interest a => { s with owed := s.owed + a, interest := s.interest + a }
  | .escrow a => { s with owed := s.owed + a, escrow := s.escrow + a }
  | .restateInt d => { s with owed := s.owed + d, interest := s.interest + d }
  | .restateEscrow d => { s with owed := s.owed + d, escrow := s.escrow + d }

def runEvents (borrowed : Int) (events : List LoanEvent) : LedgerTotals :=
  events.foldl applyEvent ⟨borrowed, 0, 0, 0⟩

/-- **At every point in a loan's history (including after overpayments, mid-month rate changes,
re-statements, and escrow bookings), `paid + owed = borrowed + interest + escrow`.** -/
theorem loan_ledger_conservation (borrowed : Int) (events : List LoanEvent) :
    let t := runEvents borrowed events
    t.paid + t.owed = borrowed + t.interest + t.escrow := by
  suffices h : ∀ s : LedgerTotals,
      s.paid + s.owed = borrowed + s.interest + s.escrow →
      let t := events.foldl applyEvent s
      t.paid + t.owed = borrowed + t.interest + t.escrow by
    exact h ⟨borrowed, 0, 0, 0⟩ (by dsimp only; omega)
  induction events with
  | nil => intro s hs; exact hs
  | cons ev rest ih =>
    intro s hs
    rw [List.foldl_cons]
    apply ih
    cases ev <;> simp only [applyEvent] <;> omega

/-! ### 4. Credit page totals & payments (`kernel/credit`) and Reconciliation (`reconcile`) -/

/-- One card's payment tally (`CardPayments` in `internal/kernel/credit/service.go:313-366`). -/
structure CardTally where
  paid : Nat
  judged : Nat
  unsure : Nat
  deriving DecidableEq, Repr

def addVerdict (t : CardTally) : Verdict → CardTally
  | .paid => ⟨t.paid + 1, t.judged + 1, t.unsure⟩
  | .missed => ⟨t.paid, t.judged + 1, t.unsure⟩
  | .unsure => ⟨t.paid, t.judged, t.unsure + 1⟩
  | .waiting => t
  | .unjudged => t

def tallyCard (vs : List Verdict) : CardTally :=
  vs.foldl addVerdict ⟨0, 0, 0⟩

def tallyAll (cards : List CardTally) : CardTally :=
  cards.foldl (fun a c => ⟨a.paid + c.paid, a.judged + c.judged, a.unsure + c.unsure⟩) ⟨0, 0, 0⟩

/-- **What cannot be told is not judged (ADR 0002, rule 15):** for every card, `paid ≤ judged`,
`judged` counts only `Paid` and `Missed` verdicts, and `unsure` counts only `Unsure` verdicts. -/
theorem tallyCard_conserves (vs : List Verdict) :
    let t := tallyCard vs
    t.paid ≤ t.judged ∧
    t.paid = (vs.filter (· == .paid)).length ∧
    t.judged = (vs.filter fun v => v == .paid || v == .missed).length ∧
    t.unsure = (vs.filter (· == .unsure)).length := by
  suffices h : ∀ acc : CardTally,
      let t := vs.foldl addVerdict acc
      t.paid = acc.paid + (vs.filter (· == .paid)).length ∧
      t.judged = acc.judged + (vs.filter fun v => v == .paid || v == .missed).length ∧
      t.unsure = acc.unsure + (vs.filter (· == .unsure)).length by
    obtain ⟨hp, hj, hu⟩ := h ⟨0, 0, 0⟩
    have hle : (vs.filter (· == .paid)).length ≤ (vs.filter fun v => v == .paid || v == .missed).length := by
      clear hp hj hu h
      induction vs with
      | nil => simp
      | cons v rest ih =>
        cases v with
        | paid =>
          have hf1 : (Verdict.paid :: rest).filter (· == .paid) = .paid :: rest.filter (· == .paid) := rfl
          have hf2 : (Verdict.paid :: rest).filter (fun v => v == .paid || v == .missed) = .paid :: rest.filter (fun v => v == .paid || v == .missed) := rfl
          rw [hf1, hf2]; simp only [List.length_cons]; omega
        | missed =>
          have hf1 : (Verdict.missed :: rest).filter (· == .paid) = rest.filter (· == .paid) := rfl
          have hf2 : (Verdict.missed :: rest).filter (fun v => v == .paid || v == .missed) = .missed :: rest.filter (fun v => v == .paid || v == .missed) := rfl
          rw [hf1, hf2]; simp only [List.length_cons]; omega
        | waiting =>
          have hf1 : (Verdict.waiting :: rest).filter (· == .paid) = rest.filter (· == .paid) := rfl
          have hf2 : (Verdict.waiting :: rest).filter (fun v => v == .paid || v == .missed) = rest.filter (fun v => v == .paid || v == .missed) := rfl
          rw [hf1, hf2]; omega
        | unsure =>
          have hf1 : (Verdict.unsure :: rest).filter (· == .paid) = rest.filter (· == .paid) := rfl
          have hf2 : (Verdict.unsure :: rest).filter (fun v => v == .paid || v == .missed) = rest.filter (fun v => v == .paid || v == .missed) := rfl
          rw [hf1, hf2]; omega
        | unjudged =>
          have hf1 : (Verdict.unjudged :: rest).filter (· == .paid) = rest.filter (· == .paid) := rfl
          have hf2 : (Verdict.unjudged :: rest).filter (fun v => v == .paid || v == .missed) = rest.filter (fun v => v == .paid || v == .missed) := rfl
          rw [hf1, hf2]; omega
    exact ⟨by simp [tallyCard, hp, hj]; exact hle, by simpa [tallyCard] using hp,
      by simpa [tallyCard] using hj, by simpa [tallyCard] using hu⟩
  induction vs with
  | nil => intro acc; simp
  | cons v rest ih =>
    intro acc
    rw [List.foldl_cons]
    obtain ⟨hp, hj, hu⟩ := ih (addVerdict acc v)
    cases v with
    | paid =>
      dsimp only [addVerdict] at hp hj hu ⊢
      have hf1 : (Verdict.paid :: rest).filter (· == .paid) = .paid :: rest.filter (· == .paid) := rfl
      have hf2 : (Verdict.paid :: rest).filter (fun v => v == .paid || v == .missed) = .paid :: rest.filter (fun v => v == .paid || v == .missed) := rfl
      have hf3 : (Verdict.paid :: rest).filter (· == .unsure) = rest.filter (· == .unsure) := rfl
      rw [hf1, hf2, hf3]; simp only [List.length_cons]; omega
    | missed =>
      dsimp only [addVerdict] at hp hj hu ⊢
      have hf1 : (Verdict.missed :: rest).filter (· == .paid) = rest.filter (· == .paid) := rfl
      have hf2 : (Verdict.missed :: rest).filter (fun v => v == .paid || v == .missed) = .missed :: rest.filter (fun v => v == .paid || v == .missed) := rfl
      have hf3 : (Verdict.missed :: rest).filter (· == .unsure) = rest.filter (· == .unsure) := rfl
      rw [hf1, hf2, hf3]; simp only [List.length_cons]; omega
    | waiting =>
      dsimp only [addVerdict] at hp hj hu ⊢
      have hf1 : (Verdict.waiting :: rest).filter (· == .paid) = rest.filter (· == .paid) := rfl
      have hf2 : (Verdict.waiting :: rest).filter (fun v => v == .paid || v == .missed) = rest.filter (fun v => v == .paid || v == .missed) := rfl
      have hf3 : (Verdict.waiting :: rest).filter (· == .unsure) = rest.filter (· == .unsure) := rfl
      rw [hf1, hf2, hf3]; omega
    | unsure =>
      dsimp only [addVerdict] at hp hj hu ⊢
      have hf1 : (Verdict.unsure :: rest).filter (· == .paid) = rest.filter (· == .paid) := rfl
      have hf2 : (Verdict.unsure :: rest).filter (fun v => v == .paid || v == .missed) = rest.filter (fun v => v == .paid || v == .missed) := rfl
      have hf3 : (Verdict.unsure :: rest).filter (· == .unsure) = .unsure :: rest.filter (· == .unsure) := rfl
      rw [hf1, hf2, hf3]; simp only [List.length_cons]; omega
    | unjudged =>
      dsimp only [addVerdict] at hp hj hu ⊢
      have hf1 : (Verdict.unjudged :: rest).filter (· == .paid) = rest.filter (· == .paid) := rfl
      have hf2 : (Verdict.unjudged :: rest).filter (fun v => v == .paid || v == .missed) = rest.filter (fun v => v == .paid || v == .missed) := rfl
      have hf3 : (Verdict.unjudged :: rest).filter (· == .unsure) = rest.filter (· == .unsure) := rfl
      rw [hf1, hf2, hf3]; omega

/-- **Credit page payment totals are the exact sum of the cards' tallies, and `paid ≤ judged`.** -/
theorem tallyAll_conserves (cards : List CardTally) (h : ∀ c ∈ cards, c.paid ≤ c.judged) :
    let t := tallyAll cards
    t.paid = (cards.map CardTally.paid).sum ∧
    t.judged = (cards.map CardTally.judged).sum ∧
    t.unsure = (cards.map CardTally.unsure).sum ∧
    t.paid ≤ t.judged := by
  suffices hgen : ∀ acc : CardTally, acc.paid ≤ acc.judged →
      let t := cards.foldl (fun a c => ⟨a.paid + c.paid, a.judged + c.judged, a.unsure + c.unsure⟩) acc
      t.paid = acc.paid + (cards.map CardTally.paid).sum ∧
      t.judged = acc.judged + (cards.map CardTally.judged).sum ∧
      t.unsure = acc.unsure + (cards.map CardTally.unsure).sum ∧
      t.paid ≤ t.judged by
    simpa [tallyAll] using hgen ⟨0, 0, 0⟩ (Nat.le_refl 0)
  induction cards with
  | nil => intro acc hacc; simp [hacc]
  | cons c rest ih =>
    intro acc hacc
    have hc := h c (by simp)
    have hnext : (⟨acc.paid + c.paid, acc.judged + c.judged, acc.unsure + c.unsure⟩ : CardTally).paid ≤
        (⟨acc.paid + c.paid, acc.judged + c.judged, acc.unsure + c.unsure⟩ : CardTally).judged := by
      dsimp only; omega
    obtain ⟨hp, hj, hu, hle⟩ := ih (fun x hx => h x (by simp [hx])) _ hnext
    dsimp only at hp hj hu hle ⊢
    simp only [List.foldl_cons, List.map_cons, List.sum_cons]
    exact ⟨by omega, by omega, by omega, hle⟩

/-- Overall credit-page answer case (`Case` in `internal/kernel/credit/api.go`). -/
inductive CreditCase where
  | unknown
  | needsRate
  | noLimits
  | nothing
  | low
  | high
  deriving DecidableEq, Repr

/-- Exact model of the Low/High percentage cap and pay sum in `credit/service.go:275-294`. -/
def creditPercentAndPay (owedSum limitSum paySum aboveCount : Nat) : CreditCase × Nat × Nat :=
  let pct := Credit.percent owedSum limitSum
  if aboveCount = 0 then (.low, min pct 30, 0)
  else (.high, pct, paySum)

/-- **When no counted card is above 30% (`aboveCount = 0`), the Credit page answer is `Low`,
capped at `30%`, and asks to pay `0`.** -/
theorem credit_low_capped (owedSum limitSum paySum : Nat) :
    let (k, pct, pay) := creditPercentAndPay owedSum limitSum paySum 0
    k = .low ∧ pct ≤ 30 ∧ pay = 0 := by
  unfold creditPercentAndPay
  exact ⟨rfl, Nat.min_le_right _ 30, rfl⟩

/-- One transaction row as seen by `reconcile.Holds` (`internal/reconcile/holds.go:20-43`). -/
structure RecRow where
  accountId : Nat
  day : Nat
  clearedAt : Nat
  amount : Int
  cleared : Bool
  isCheckpoint : Bool
  deriving DecidableEq, Repr

/-- Exact model of `reconcile.Covers` (`internal/reconcile/holds.go:40-43`). -/
def recCovers (throughDay : Nat) (r : RecRow) : Bool :=
  r.cleared && !r.isCheckpoint && decide (r.day ≤ throughDay)

/-- One step of `reconcile.Holds`'s accumulator `(thenSum, nowSum)`. -/
def recStep (accountId throughDay matchAt : Nat) (st : Int × Int) (r : RecRow) : Int × Int :=
  if r.accountId != accountId || !recCovers throughDay r then st
  else (if r.clearedAt ≤ matchAt then st.1 + r.amount else st.1, st.2 + r.amount)

/-- Exact model of `reconcile.Holds` (`internal/reconcile/holds.go:20-36`). -/
def recHolds (accountId : Nat) (opening : Int) (positiveOwed : Bool)
    (throughDay matchAt : Nat) (stmtBal diffMinor : Int) (rows : List RecRow) : Bool :=
  let (thenSum, nowSum) := rows.foldl (recStep accountId throughDay matchAt) (opening, opening)
  let raw := stmtBal - diffMinor
  let matched := if positiveOwed then -raw else raw
  thenSum == matched || nowSum == matched

/-- **`reconcile.Holds` ignores rows of other accounts and entries dated after the statement.** -/
theorem recHolds_ignores_irrelevant (accountId : Nat) (opening : Int) (positiveOwed : Bool)
    (throughDay matchAt : Nat) (stmtBal diffMinor : Int) (rows : List RecRow) (r : RecRow)
    (hirr : r.accountId ≠ accountId ∨ throughDay < r.day ∨ !r.cleared ∨ r.isCheckpoint) :
    recHolds accountId opening positiveOwed throughDay matchAt stmtBal diffMinor (rows ++ [r]) =
      recHolds accountId opening positiveOwed throughDay matchAt stmtBal diffMinor rows := by
  have hskip : (r.accountId != accountId || !recCovers throughDay r) = true := by
    unfold recCovers
    rcases hirr with h | h | h | h
    · simp [h]
    · have hle : ¬(r.day ≤ throughDay) := by omega
      simp [hle]
    · simp [h]
    · simp [h]
  unfold recHolds
  rw [List.foldl_append, List.foldl_cons, List.foldl_nil]
  unfold recStep
  rw [ite_eq_left hskip]

/-- **Clearing an entry AFTER `matchAt` (e.g. a check written earlier and cashed next month)
never breaks a match that held at `matchAt`.** -/
theorem recHolds_preserved_by_later_cleared (accountId : Nat) (opening : Int) (positiveOwed : Bool)
    (throughDay matchAt : Nat) (stmtBal diffMinor : Int) (rows : List RecRow) (r : RecRow)
    (hlater : matchAt < r.clearedAt)
    (hthen :
      (rows.foldl (recStep accountId throughDay matchAt) (opening, opening)).1 =
        if positiveOwed then -(stmtBal - diffMinor) else stmtBal - diffMinor) :
    recHolds accountId opening positiveOwed throughDay matchAt stmtBal diffMinor (rows ++ [r]) = true := by
  unfold recHolds
  rw [List.foldl_append, List.foldl_cons, List.foldl_nil]
  have hfst : (recStep accountId throughDay matchAt
      (rows.foldl (recStep accountId throughDay matchAt) (opening, opening)) r).1 =
      (rows.foldl (recStep accountId throughDay matchAt) (opening, opening)).1 := by
    unfold recStep
    have hnotle : ¬(r.clearedAt ≤ matchAt) := by omega
    by_cases hskip : (r.accountId != accountId || !recCovers throughDay r) = true
    · rw [ite_eq_left hskip]
    · rw [ite_eq_right hskip, ite_eq_right hnotle]
  dsimp only
  rw [hfst, hthen]
  simp

/-- Maximum reconciliation history length (`reconcile.MaxHistory = 36`). -/
def maxHistory : Nat := 36

/-- Exact model of `reconcile.Record` (`internal/reconcile/history.go:21-31`) on statement through-days:
inserts `ev` after all entries `≤ ev`, keeping ascending order and dropping oldest past `maxHistory`. -/
def insertHistory (ev : Nat) : List Nat → List Nat
  | [] => [ev]
  | x :: xs => if ev < x then ev :: x :: xs else x :: insertHistory ev xs

def recordHistory (h : List Nat) (ev : Nat) : List Nat :=
  let ins := insertHistory ev h
  if ins.length > maxHistory then ins.drop (ins.length - maxHistory) else ins

/-- Exact model of `reconcile.Undo` (`internal/reconcile/history.go:38-45`): removes the newest
(last) entry. -/
def undoHistory : List Nat → Option (List Nat × Nat)
  | [] => none
  | [x] => some ([], x)
  | x :: y :: rest =>
    match undoHistory (y :: rest) with
    | some (init, last) => some (x :: init, last)
    | none => none

private theorem insertHistory_length (ev : Nat) (h : List Nat) :
    (insertHistory ev h).length = h.length + 1 := by
  induction h with
  | nil => rfl
  | cons x rest ih =>
    unfold insertHistory; split <;> simp [ih]

private theorem insertHistory_sorted (ev : Nat) :
    ∀ h : List Nat, List.Pairwise (· ≤ ·) h → List.Pairwise (· ≤ ·) (insertHistory ev h) := by
  intro h hs
  induction hs with
  | nil => simp [insertHistory]
  | @cons x rest hx hrest ih =>
    unfold insertHistory
    split
    · rename_i hlt
      exact List.Pairwise.cons (by
        intro y hy
        rcases List.mem_cons.mp hy with rfl | hy'
        · omega
        · exact Nat.le_trans (Nat.le_of_lt hlt) (hx y hy')) (List.Pairwise.cons hx hrest)
    · rename_i hge
      have hmem : ∀ y, y ∈ insertHistory ev rest → y = ev ∨ y ∈ rest := by
        clear hx hrest ih hge
        induction rest with
        | nil => intro y hy; simp [insertHistory] at hy; exact Or.inl hy
        | cons z zs ihz =>
          intro y hy
          unfold insertHistory at hy
          split at hy
          · simp only [List.mem_cons] at hy
            rcases hy with rfl | rfl | hy'
            · exact Or.inl rfl
            · exact Or.inr (List.mem_cons_self ..)
            · exact Or.inr (List.mem_cons_of_mem z hy')
          · simp only [List.mem_cons] at hy
            rcases hy with rfl | hy'
            · exact Or.inr (List.mem_cons_self ..)
            · rcases ihz y hy' with rfl | hzs
              · exact Or.inl rfl
              · exact Or.inr (List.mem_cons_of_mem z hzs)
      exact List.Pairwise.cons (by
        intro y hy
        rcases hmem y hy with rfl | hy'
        · omega
        · exact hx y hy') ih

private theorem pairwise_drop {α : Type} {R : α → α → Prop} :
    ∀ (k : Nat) (xs : List α), List.Pairwise R xs → List.Pairwise R (xs.drop k)
  | 0, _, h => h
  | _ + 1, [], _ => List.Pairwise.nil
  | k + 1, _ :: rest, h => pairwise_drop k rest (List.pairwise_cons.mp h).2

/-- **`reconcile.Record` preserves oldest-first ordering and caps length at `maxHistory = 36`.** -/
theorem recordHistory_sorted_and_capped (h : List Nat) (ev : Nat) (hs : List.Pairwise (· ≤ ·) h) :
    List.Pairwise (· ≤ ·) (recordHistory h ev) ∧ (recordHistory h ev).length ≤ maxHistory := by
  unfold recordHistory
  dsimp only
  have h1 := insertHistory_sorted ev h hs
  split
  · rename_i hgt
    refine ⟨pairwise_drop _ _ h1, ?_⟩
    simp only [List.length_drop]
    omega
  · rename_i hle
    exact ⟨h1, by omega⟩

private theorem insertHistory_append_end (ev : Nat) :
    ∀ h : List Nat, (∀ x ∈ h, x ≤ ev) → insertHistory ev h = h ++ [ev]
  | [], _ => rfl
  | x :: rest, hall => by
    have hx := hall x (by simp)
    have hnotlt : ¬(ev < x) := by omega
    unfold insertHistory
    rw [ite_eq_right hnotlt, insertHistory_append_end ev rest (fun y hy => hall y (by simp [hy]))]
    rfl

private theorem undoHistory_append (ev : Nat) :
    ∀ h : List Nat, undoHistory (h ++ [ev]) = some (h, ev)
  | [] => rfl
  | [x] => rfl
  | x :: y :: rest => by
    have ih := undoHistory_append ev (y :: rest)
    simp only [List.cons_append] at ih ⊢
    unfold undoHistory
    rw [ih]

/-- **`reconcile.Undo` is the exact inverse of `reconcile.Record`** whenever the history was below
the 36-statement cap and the new statement is at least as recent as prior entries. -/
theorem undo_record_roundtrip (h : List Nat) (ev : Nat)
    (hlen : h.length < maxHistory) (hnewest : ∀ x ∈ h, x ≤ ev) :
    undoHistory (recordHistory h ev) = some (h, ev) := by
  unfold recordHistory
  have hl : (insertHistory ev h).length = h.length + 1 := insertHistory_length ev h
  have hnotgt : ¬((insertHistory ev h).length > maxHistory) := by omega
  rw [ite_eq_right hnotgt, insertHistory_append_end ev h hnewest, undoHistory_append ev h]

/-- **Charging fewer months on the first payment (due-date counting `months = 1` instead of calendar-month
counting `months = 2` after an early payment) never costs more total interest and never takes longer.** -/
theorem termsWith_fewer_first_months_never_costs_more (p q owed m1 m2 want : Nat) (settle : Bool) (n : Nat)
    (hm : m1 ≤ m2) (hm2 : 1 ≤ m2) (hpos : 0 < owed) (hn : 1 < n)
    (hcov2 : Amortize.interest (p * m2) q owed < want) :
    let r1 := termsWith p q owed m1 0 want want settle n
    let r2 := termsWith p q owed m2 0 want want settle n
    termsWithInterest r1 ≤ termsWithInterest r2 ∧ r1.length ≤ r2.length := by
  have hi_le : Amortize.interest (p * m1) q owed ≤ Amortize.interest (p * m2) q owed := by
    unfold Amortize.interest
    have hmul : owed * (p * m1) ≤ owed * (p * m2) :=
      Nat.mul_le_mul_left owed (Nat.mul_le_mul_left p hm)
    exact Nat.div_le_div_right (by omega)
  have hcov1 : Amortize.interest (p * m1) q owed < want := Nat.lt_of_le_of_lt hi_le hcov2
  have h1le2 : Amortize.interest p q owed ≤ Amortize.interest (p * m2) q owed := by
    unfold Amortize.interest
    have hmul : owed * p ≤ owed * (p * m2) := by
      have : p ≤ p * m2 := Nat.le_mul_of_pos_right p (by omega)
      exact Nat.mul_le_mul_left owed this
    exact Nat.div_le_div_right (by omega)
  have hcovp : Amortize.interest p q owed < want := Nat.lt_of_le_of_lt h1le2 hcov2
  unfold termsWith
  have hne : ¬(owed = 0 ∨ n = 0) := by omega
  have hn1 : (n == 1) = false := by
    cases n with
    | zero => omega
    | succ k =>
      cases k with
      | zero => omega
      | succ _ => rfl
  simp only [hne, ↓reduceIte, hn1, Bool.and_false, Int.add_zero]
  generalize hi1 : Amortize.interest (p * m1) q owed = i1 at hi_le hcov1 ⊢
  generalize hi2 : Amortize.interest (p * m2) q owed = i2 at hi_le hcov2 ⊢
  generalize ho1 : firstOff owed i1 want false = off1
  generalize ho2 : firstOff owed i2 want false = off2
  have hoff1 : off1 = min (owed : Int) ((want : Int) - i1) := by
    rw [← ho1]; unfold firstOff; simp only [Bool.false_eq_true, false_or]; split <;> omega
  have hoff2 : off2 = min (owed : Int) ((want : Int) - i2) := by
    rw [← ho2]; unfold firstOff; simp only [Bool.false_eq_true, false_or]; split <;> omega
  generalize hb1 : ((owed : Int) - off1).toNat = b1
  generalize hb2 : ((owed : Int) - off2).toNat = b2
  have hb_le : b1 ≤ b2 := by omega
  have hb2_le : b2 ≤ owed := by omega
  have hsub2 : Amortize.interest p q b2 < want :=
    Nat.lt_of_le_of_lt (Amortize.interest_mono p q hb2_le) hcovp
  have hsub1 : Amortize.interest p q b1 < want :=
    Nat.lt_of_le_of_lt (Amortize.interest_mono p q hb_le) hsub2
  have hnot1 : ¬((m1 = 1 ∧ True ∧ True ∧ (want : Int) ≤ i1) ∨
      (0 < b1 ∧ 1 < n ∧ want ≤ Amortize.interest p q b1)) := by omega
  have hnot2 : ¬((m2 = 1 ∧ True ∧ True ∧ (want : Int) ≤ i2) ∨
      (0 < b2 ∧ 1 < n ∧ want ≤ Amortize.interest p q b2)) := by omega
  simp only [hnot1, hnot2, ↓reduceIte, termsWithInterest, List.map_cons, List.sum_cons, List.length_cons,
    List.length_map]
  have htail := Loans.more_never_costs_more p q settle (n - 1) want want b2 b1 (Nat.le_refl _) hb_le hsub2
  obtain ⟨_, hms1, _, _⟩ := map_row_sums (Amortize.pay p q want settle (n - 1) b1)
  obtain ⟨_, hms2, _, _⟩ := map_row_sums (Amortize.pay p q want settle (n - 1) b2)
  unfold termsWithInterest at hms1 hms2
  rw [hms1, hms2]
  omega

/-- Concrete check of the $200,000 6% mortgage ($1,500/mo) on the remaining $199,500 after paying
January 10 early on December 29: the first open payment (February 10) carries `months = 1` ($997.50)
under due-date interest instead of `months = 2` ($1,995.00) under calendar-month counting. -/
theorem mortgage_feb10_first_row_one_month :
    (termsWith 600 120000 19950000 1 0 150000 150000 false 2).head?.map TermRow.interest = some 99750 ∧
    (termsWith 600 120000 19950000 2 0 150000 150000 false 2).head?.map TermRow.interest = some 199500 := by
  decide

end CashFlux.LoanPages

