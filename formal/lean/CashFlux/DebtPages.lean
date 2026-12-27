/-
SPDX-License-Identifier: MIT

Calculations of the Debt page:
- paid-ahead with taxes and insurance (`Debts.ahead`, `Debts.plan`) and month-1 budget available for
  other debts (`payoff.newRun`, `payoff.payMonth`);
- missing exchange rates named in plan classification and totals (`Debts.plan`, `Debts.AddTo`, `books.total`);
- a debt's schedule in its own currency (`books.own`) and calendar-year rollups (`detail.years`);
- monthly amount needed to clear (`books.needed` bisection), road sampling (`road.points`),
  consolidation budget partition and direction (`books.combine`, `way`), truncated plan prefix
  (`payoff.Months`), and credit-card excess over limit (`carduse.Excess`).

Go: internal/kernelread/debtplan.go, internal/kernelread/debts.go, internal/kernel/debt/books.go,
internal/kernel/debt/page.go, internal/kernel/debt/detail.go, internal/kernel/debt/road.go,
internal/kernel/debt/worksheets.go, internal/payoff/strategy.go, internal/carduse/carduse.go.
-/
import CashFlux.Debt
import CashFlux.CurrencyConvert

namespace CashFlux.DebtPages
open CashFlux CashFlux.MainCurrency CashFlux.Amortize CashFlux.PayoffPlan CashFlux.Debt

/-! ### Currency conversion for non-negative debt amounts (`Debts.plan`, `books.own`) -/

/-- Converts a non-negative amount in a debt's own currency (`ownScale` minor units per major unit,
rate `r = num / den` base major units per own major unit) into base minor units (`baseScale` per
major unit), rounded half away from zero. Matches `Rates.Convert(m, base)`. -/
def toBaseNat (r : Worth) (ownScale baseScale amount : Nat) : Nat :=
  roundNat (amount * (r.num * baseScale)) (r.den * ownScale)

/-- Converts a positive owed balance or minimum payment to base currency with the 1-minor-unit floor
(`max(1, converted)` in `Debts.plan`, `internal/kernelread/debtplan.go:114`). -/
def toBaseFloor (r : Worth) (ownScale baseScale amount : Nat) : Nat :=
  max 1 (toBaseNat r ownScale baseScale amount)

/-- Converts a non-negative base-currency payment back into the debt's own currency. Matches
`Rates.Convert(b.amount(row.Paid), d.Account.Currency)` in `books.own`. -/
def fromBaseNat (r : Worth) (ownScale baseScale amount : Nat) : Nat :=
  roundNat (amount * (r.den * ownScale)) (r.num * baseScale)

theorem toBaseNat_mono (r : Worth) (ownScale baseScale : Nat) {a b : Nat} (h : a ≤ b) :
    toBaseNat r ownScale baseScale a ≤ toBaseNat r ownScale baseScale b := by
  unfold toBaseNat roundNat
  have hm : a * (r.num * baseScale) ≤ b * (r.num * baseScale) := Nat.mul_le_mul_right _ h
  exact Nat.div_le_div_right (by omega)

theorem toBaseFloor_ge_one (r : Worth) (ownScale baseScale amount : Nat) :
    1 ≤ toBaseFloor r ownScale baseScale amount := by
  unfold toBaseFloor; omega

theorem toBaseNat_self (scale amount : Nat) (hs : 0 < scale) :
    toBaseNat one scale scale amount = amount := by
  unfold toBaseNat one
  simp only [Nat.one_mul]
  have hre := round_exact (amount : Int) scale hs
  unfold round at hre
  rw [← Int.natCast_mul, ite_eq_right (by omega), Int.natAbs_natCast] at hre
  omega

theorem toBaseNat_zero (r : Worth) (ownScale baseScale : Nat) (hd : 0 < r.den) (hs : 0 < ownScale) :
    toBaseNat r ownScale baseScale 0 = 0 := by
  unfold toBaseNat roundNat
  have hpos : 0 < r.den * ownScale := Nat.mul_pos hd hs
  exact Nat.div_eq_of_lt (by omega)

theorem fromBaseNat_zero (r : Worth) (ownScale baseScale : Nat) (hn : 0 < r.num) (hs : 0 < baseScale) :
    fromBaseNat r ownScale baseScale 0 = 0 := by
  unfold fromBaseNat roundNat
  have hpos : 0 < r.num * baseScale := Nat.mul_pos hn hs
  exact Nat.div_eq_of_lt (by omega)

/-! ### Paid-ahead, taxes & insurance, and month-1 money for other debts (`Debts.ahead`, `payoff`) -/

/-- Exact model of `Debts.ahead` (`internal/kernelread/debtplan.go:125`):
- `payment`: principal-and-interest minimum (`terms.Payment`)
- `includes`: taxes and insurance (`Includes(account)`)
- `found`: total amount paid toward the next due date (`found.Amount`)
- `done`: whether nothing is left to pay on that due date (`d.Done`). -/
def aheadOf (payment includes found : Nat) (done : Bool) : Nat :=
  if done then
    max (found - includes) payment
  else if found ≥ payment + includes then
    0
  else
    found - includes

/-- **Taxes and insurance inside a payment never count as paid ahead.** Adding `includes` to both
the scheduled payment and what came in leaves the paid-ahead amount unchanged, whether the due date
is done or still open. -/
theorem aheadOf_excludes_taxes_and_insurance (payment includes toward : Nat) (done : Bool) :
    aheadOf payment includes (toward + includes) done = aheadOf payment 0 toward done := by
  unfold aheadOf
  cases done with
  | true => simp
  | false =>
    simp only [Bool.false_eq_true, ↓reduceIte, Nat.add_sub_cancel, Nat.sub_zero, Nat.add_zero]
    by_cases h : toward ≥ payment
    · have h1 : toward + includes ≥ payment + includes := by omega
      simp [h, h1]
    · have h1 : ¬(toward + includes ≥ payment + includes) := by omega
      simp [h, h1]

/-- **Paying no more than taxes and insurance counts nothing as paid ahead** while the payment day
is still open. -/
theorem aheadOf_escrow_only_zero (payment includes found : Nat) (h : found ≤ includes) :
    aheadOf payment includes found false = 0 := by
  unfold aheadOf
  simp only [Bool.false_eq_true, ↓reduceIte]
  split <;> omega

/-- **Paying the full scheduled payment (including taxes and insurance) counts only the
principal-and-interest minimum as paid ahead.** -/
theorem aheadOf_full_payment_is_minimum (payment includes : Nat) :
    aheadOf payment includes (payment + includes) true = payment := by
  unfold aheadOf
  simp

/-- Paid-ahead on an ordinary due date (done iff `found ≥ payment + includes`). -/
def aheadAt (payment includes found : Nat) : Nat :=
  aheadOf payment includes found (decide (found ≥ payment + includes))

/-- **Up to the full scheduled payment, paid-ahead never exceeds the P&I minimum**, and each extra
cent paid raises paid-ahead by 0 or 1 cent. -/
theorem aheadAt_step_bounds (payment includes found : Nat) (h : found < payment + includes) :
    aheadAt payment includes found ≤ aheadAt payment includes (found + 1) ∧
    aheadAt payment includes (found + 1) ≤ aheadAt payment includes found + 1 ∧
    aheadAt payment includes found ≤ payment ∧
    aheadAt payment includes (found + 1) ≤ payment := by
  unfold aheadAt aheadOf
  by_cases h1 : found + 1 ≥ payment + includes
  · have h0 : ¬(found ≥ payment + includes) := by omega
    simp only [h0, decide_false, Bool.false_eq_true, ↓reduceIte, h1, decide_true]
    omega
  · have h0 : ¬(found ≥ payment + includes) := by omega
    simp only [h0, decide_false, Bool.false_eq_true, ↓reduceIte, h1]
    omega

/-- **Even after FX conversion with the 1-unit minimum floor, paying up to the full scheduled payment
never makes `InBase.Ahead` exceed `InBase.MinPayment`.** -/
theorem aheadInBase_le_minInBase (r : Worth) (ownScale baseScale payment includes found : Nat)
    (h : found ≤ payment + includes) :
    toBaseNat r ownScale baseScale (aheadAt payment includes found) ≤
      toBaseFloor r ownScale baseScale payment := by
  have hle : aheadAt payment includes found ≤ payment := by
    unfold aheadAt aheadOf
    by_cases hge : found ≥ payment + includes
    · simp only [hge, decide_true, ↓reduceIte]; omega
    · simp only [hge, decide_false, Bool.false_eq_true, ↓reduceIte]; omega
  have hm := toBaseNat_mono r ownScale baseScale hle
  unfold toBaseFloor
  omega

/-- Month-1 money available for all OTHER debts (their minimums plus all extra) after debt 0 takes
its month-1 minimum payment `due0`. Matches `newRun` + `payMonth` month 1 in
`internal/payoff/strategy.go` when debt 0 does not reach its final balloon `Term` in month 1. -/
def availForOthers (extra minimum ahead balance rate q otherMins otherAhead : Nat) : Nat :=
  let budget := extra + minimum + otherMins
  let first := max (budget - ahead - otherAhead) ((minimum - ahead) + (otherMins - otherAhead))
  let due0 := min (minimum - ahead) (balance + Amortize.interest rate q balance)
  first - due0

/-- **One more cent paid never lowers what the plan has for other debts (base currency, all
balances).** Paying one more cent on debt 0 (`found → found + 1`, reducing its remaining balance
from `balance` to `balance - 1`, up to the full scheduled payment `payment + includes`) never lowers
the month-1 money available for all other debts — even when debt 0 is smaller than its minimum and
clears in month 1. -/
theorem one_more_cent_never_lowers_others
    (extra payment includes found balance rate q otherMins otherAhead : Nat)
    (hfound : found < payment + includes) (hbal : 1 ≤ balance) (hother : otherAhead ≤ otherMins) :
    availForOthers extra payment (aheadAt payment includes found) balance rate q otherMins otherAhead ≤
      availForOthers extra payment (aheadAt payment includes (found + 1)) (balance - 1) rate q otherMins otherAhead := by
  obtain ⟨_, hstep, ha0, ha1⟩ := aheadAt_step_bounds payment includes found hfound
  have hint : Amortize.interest rate q (balance - 1) ≤ Amortize.interest rate q balance :=
    Amortize.interest_mono rate q (by omega)
  unfold availForOthers
  dsimp only
  omega

/-- **One more cent paid never lowers what the plan has for other debts (any currency and exchange
rate).** Whenever debt 0's base balance plus month-1 interest covers its remaining base minimum,
the month-1 money available for all other debts equals `extra + (otherMins - otherAhead)` both
before and after paying one more cent — unchanged across the escrow and full-payment boundaries. -/
theorem one_more_cent_never_lowers_others_fx
    (r : Worth) (ownScale baseScale extra payment includes found bal0 bal1 rate q otherMins otherAhead : Nat)
    (hfound : found < payment + includes) (hother : otherAhead ≤ otherMins)
    (hcov0 : toBaseFloor r ownScale baseScale payment - toBaseNat r ownScale baseScale (aheadAt payment includes found) ≤
      bal0 + Amortize.interest rate q bal0)
    (hcov1 : toBaseFloor r ownScale baseScale payment - toBaseNat r ownScale baseScale (aheadAt payment includes (found + 1)) ≤
      bal1 + Amortize.interest rate q bal1) :
    availForOthers extra (toBaseFloor r ownScale baseScale payment)
        (toBaseNat r ownScale baseScale (aheadAt payment includes found)) bal0 rate q otherMins otherAhead =
      extra + (otherMins - otherAhead) ∧
    availForOthers extra (toBaseFloor r ownScale baseScale payment)
        (toBaseNat r ownScale baseScale (aheadAt payment includes (found + 1))) bal1 rate q otherMins otherAhead =
      extra + (otherMins - otherAhead) := by
  have ha0 := aheadInBase_le_minInBase r ownScale baseScale payment includes found (by omega)
  have ha1 := aheadInBase_le_minInBase r ownScale baseScale payment includes (found + 1) (by omega)
  unfold availForOthers
  dsimp only
  constructor <;> omega

/-- **Even an arbitrary overpayment on one debt never lowers other debts below their remaining
minimums.** -/
theorem overpayment_keeps_other_minimums
    (extra minimum ahead balance rate q otherMins otherAhead : Nat) :
    otherMins - otherAhead ≤
      availForOthers extra minimum ahead balance rate q otherMins otherAhead := by
  unfold availForOthers
  dsimp only
  omega

/-- Month-1 payment directed to a second debt (e.g. a higher-APR card) when debt 0 is not the focus
target and has `ahead ≤ minimum`: debt 1 gets its remaining minimum plus all available money left
after debt 0's minimum, capped at debt 1's own balance plus interest. -/
def otherDebtMonth1Pay (extra min0 ahead0 bal0 rate0 min1 ahead1 bal1 rate1 q : Nat) : Nat :=
  let avail := availForOthers extra min0 ahead0 bal0 rate0 q min1 ahead1
  let due1 := bal1 + Amortize.interest rate1 q bal1
  min avail due1

/-- **One more cent paid on debt 0 never lowers what the plan pays on debt 1 in month 1.** -/
theorem one_more_cent_never_lowers_other_debt_pay
    (extra payment includes found bal0 rate0 min1 ahead1 bal1 rate1 q : Nat)
    (hfound : found < payment + includes) (hbal : 1 ≤ bal0) (hother : ahead1 ≤ min1) :
    otherDebtMonth1Pay extra payment (aheadAt payment includes found) bal0 rate0 min1 ahead1 bal1 rate1 q ≤
      otherDebtMonth1Pay extra payment (aheadAt payment includes (found + 1)) (bal0 - 1) rate0 min1 ahead1 bal1 rate1 q := by
  have h := one_more_cent_never_lowers_others extra payment includes found bal0 rate0 q min1 ahead1 hfound hbal hother
  unfold otherDebtMonth1Pay
  dsimp only
  omega

/-! ### Missing exchange rates named and never counted as nothing (`Debts.plan`, `Debts.AddTo`) -/

/-- Exact reason a debt is outside the plan (`Outside` in `internal/kernelread/debtplan.go:19`). -/
inductive Outside where
  | inPlan
  | leftOut
  | overdrawn
  | damaged
  | chosen
  | mortgage
  | noRateNorLeast
  | noRate
  | noLeast
  | noExchange
  deriving DecidableEq, Repr

/-- Exact classification logic of `Debts.plan` (`internal/kernelread/debtplan.go:75-115`). -/
def classifyDebt (excludeFromNetWorth isLiability known hasIncludeChoice includeChoice
    includedByDefault hasRate : Bool) (payment : Nat) (hasFX : Bool) : Outside :=
  if excludeFromNetWorth then .leftOut
  else if known && !isLiability then .overdrawn
  else if !known then .damaged
  else if hasIncludeChoice && !includeChoice then .chosen
  else if !includedByDefault then .mortgage
  else if !hasRate && payment = 0 then .noRateNorLeast
  else if !hasRate then .noRate
  else if payment = 0 then .noLeast
  else if !hasFX then .noExchange
  else .inPlan

/-- **A debt without an exchange rate is never put into the plan.** -/
theorem missing_fx_never_in_plan (exclude isLiab known hasInc inc defInc hasRate : Bool)
    (payment : Nat) :
    classifyDebt exclude isLiab known hasInc inc defInc hasRate payment false ≠ .inPlan := by
  unfold classifyDebt
  repeat (first | split | decide | simp_all)

/-- **An otherwise-eligible debt without an exchange rate is explicitly classified as `noExchange`**
(so the page names the missing currency rather than treating it as zero). -/
theorem missing_fx_named_noExchange (hasInc inc : Bool) (payment : Nat)
    (hinc : !(hasInc && !inc)) (hpay : 0 < payment) :
    classifyDebt false true true hasInc inc true true payment false = .noExchange := by
  unfold classifyDebt
  have hne : payment ≠ 0 := by omega
  cases hasInc <;> cases inc <;> simp_all

/-- Sorted, duplicate-free insertion matching `slices.BinarySearch` + `slices.Insert` in
`Debts.AddTo` (`internal/kernelread/debts.go:412-415`). Currencies are encoded as `Nat` in
lexicographic code order. -/
def insertSorted (c : Nat) : List Nat → List Nat
  | [] => [c]
  | x :: xs =>
    if c < x then c :: x :: xs
    else if c = x then x :: xs
    else x :: insertSorted c xs

theorem insertSorted_mem_iff (c y : Nat) (xs : List Nat) :
    y ∈ insertSorted c xs ↔ y = c ∨ y ∈ xs := by
  induction xs with
  | nil => simp [insertSorted]
  | cons x rest ih =>
    unfold insertSorted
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

theorem insertSorted_pairwise_lt (c : Nat) :
    ∀ xs : List Nat, List.Pairwise (· < ·) xs → List.Pairwise (· < ·) (insertSorted c xs) := by
  intro xs h
  induction h with
  | nil => simp [insertSorted]
  | @cons x rest hx _ ih =>
    unfold insertSorted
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
          rcases (insertSorted_mem_iff c y rest).mp hy with rfl | hy'
          · omega
          · exact hx y hy') ih

theorem insertSorted_ne_nil (c : Nat) (xs : List Nat) : insertSorted c xs ≠ [] := by
  cases xs with
  | nil => simp [insertSorted]
  | cons x rest =>
    unfold insertSorted
    split
    · simp
    · split <;> simp

/-- A multi-currency total (`kernel.Total`): summed base minor units plus sorted unique missing
currency codes. -/
structure DebtTotal where
  amount : Nat
  missing : List Nat
  deriving DecidableEq, Repr

/-- One debt entry passed to `books.total` (`internal/kernel/debt/page.go:160`) and `Debts.AddTo`. -/
structure TotalEntry where
  outside : Outside
  known : Bool
  owed : Nat
  currency : Nat
  hasFX : Bool
  fx : Worth
  ownScale : Nat
  deriving DecidableEq, Repr

/-- Exact model of one step of `books.total` + `Debts.AddTo`. -/
def addTotalEntry (baseScale : Nat) (t : DebtTotal) (e : TotalEntry) : DebtTotal :=
  if e.outside = .leftOut || !e.known then t
  else if !e.hasFX then { t with missing := insertSorted e.currency t.missing }
  else { t with amount := t.amount + toBaseNat e.fx e.ownScale baseScale e.owed }

/-- Total over a list of debt entries (`books.total`). -/
def totalDebts (baseScale : Nat) (entries : List TotalEntry) : DebtTotal :=
  entries.foldl (addTotalEntry baseScale) ⟨0, []⟩

private theorem addTotalEntry_missing_mono (baseScale : Nat) (t : DebtTotal) (e : TotalEntry) (c : Nat)
    (hc : c ∈ t.missing) : c ∈ (addTotalEntry baseScale t e).missing := by
  unfold addTotalEntry
  split
  · exact hc
  · split
    · exact (insertSorted_mem_iff e.currency c t.missing).mpr (Or.inr hc)
    · exact hc

private theorem foldl_missing_mono (baseScale : Nat) (entries : List TotalEntry) :
    ∀ t c, c ∈ t.missing → c ∈ (entries.foldl (addTotalEntry baseScale) t).missing := by
  induction entries with
  | nil => intro t c hc; exact hc
  | cons e rest ih =>
    intro t c hc
    exact ih (addTotalEntry baseScale t e) c (addTotalEntry_missing_mono baseScale t e c hc)

private theorem foldl_missing_mem (baseScale : Nat) (entries : List TotalEntry) :
    ∀ t c, c ∈ (entries.foldl (addTotalEntry baseScale) t).missing ↔
      c ∈ t.missing ∨
        ∃ e ∈ entries, e.outside ≠ .leftOut ∧ e.known = true ∧ e.hasFX = false ∧ e.currency = c := by
  induction entries with
  | nil =>
    intro t c
    simp
  | cons e rest ih =>
    intro t c
    rw [List.foldl_cons, ih]
    by_cases hskip : e.outside = .leftOut ∨ e.known = false
    · have hite : (decide (e.outside = .leftOut) || !e.known) = true := by
        rcases hskip with ha | hb
        · simp [ha]
        · simp [hb]
      have hstep : addTotalEntry baseScale t e = t := by
        unfold addTotalEntry
        simp [hite]
      rw [hstep]
      constructor
      · rintro (hm | ⟨x, hx, h1, h2, h3, h4⟩)
        · exact Or.inl hm
        · exact Or.inr ⟨x, List.mem_cons_of_mem e hx, h1, h2, h3, h4⟩
      · rintro (hm | ⟨x, hx, h1, h2, h3, h4⟩)
        · exact Or.inl hm
        · rcases List.mem_cons.mp hx with rfl | hx'
          · rcases hskip with ha | hb
            · exact absurd ha h1
            · rw [hb] at h2; cases h2
          · exact Or.inr ⟨x, hx', h1, h2, h3, h4⟩
    · have h1 : e.outside ≠ .leftOut := fun h => hskip (Or.inl h)
      have h2 : e.known = true := by cases hk : e.known <;> simp_all
      have hite : (decide (e.outside = .leftOut) || !e.known) = false := by simp [h1, h2]
      cases hfx : e.hasFX
      · have hstep : addTotalEntry baseScale t e = { t with missing := insertSorted e.currency t.missing } := by
          unfold addTotalEntry
          simp [h1, h2, hfx]
        rw [hstep]
        simp only [insertSorted_mem_iff]
        constructor
        · rintro ((rfl | hm) | ⟨x, hx, a, b, d, f⟩)
          · exact Or.inr ⟨e, List.mem_cons_self .., h1, h2, hfx, rfl⟩
          · exact Or.inl hm
          · exact Or.inr ⟨x, List.mem_cons_of_mem e hx, a, b, d, f⟩
        · rintro (hm | ⟨x, hx, a, b, d, f⟩)
          · exact Or.inl (Or.inr hm)
          · rcases List.mem_cons.mp hx with rfl | hx'
            · exact Or.inl (Or.inl f.symm)
            · exact Or.inr ⟨x, hx', a, b, d, f⟩
      · have hstep : addTotalEntry baseScale t e = { t with amount := t.amount + toBaseNat e.fx e.ownScale baseScale e.owed } := by
          unfold addTotalEntry
          simp [h1, h2, hfx]
        rw [hstep]
        constructor
        · rintro (hm | ⟨x, hx, a, b, d, f⟩)
          · exact Or.inl hm
          · exact Or.inr ⟨x, List.mem_cons_of_mem e hx, a, b, d, f⟩
        · rintro (hm | ⟨x, hx, a, b, d, f⟩)
          · exact Or.inl hm
          · rcases List.mem_cons.mp hx with rfl | hx'
            · rw [hfx] at d; cases d
            · exact Or.inr ⟨x, hx', a, b, d, f⟩

/-- **A missing exchange rate is always named in the total.** Every counted debt without an
exchange rate has its currency recorded in `(totalDebts baseScale entries).missing`. -/
theorem totalDebts_missing_named (baseScale : Nat) (entries : List TotalEntry) (e : TotalEntry)
    (he : e ∈ entries) (hout : e.outside ≠ .leftOut) (hknown : e.known = true) (hfx : e.hasFX = false) :
    e.currency ∈ (totalDebts baseScale entries).missing := by
  unfold totalDebts
  rw [foldl_missing_mem]
  exact Or.inr ⟨e, he, hout, hknown, hfx, rfl⟩

/-- **A missing exchange rate is never silently counted as nothing.** The total has no missing
currencies if and only if every counted debt has a known exchange rate. -/
theorem totalDebts_complete_iff (baseScale : Nat) (entries : List TotalEntry) :
    (totalDebts baseScale entries).missing = [] ↔
      ∀ e ∈ entries, e.outside ≠ .leftOut → e.known = true → e.hasFX = true := by
  constructor
  · intro hnil e he hout hknown
    cases hfx : e.hasFX with
    | true => rfl
    | false =>
      have hmem := totalDebts_missing_named baseScale entries e he hout hknown hfx
      rw [hnil] at hmem
      cases hmem
  · intro hall
    cases hm : (totalDebts baseScale entries).missing with
    | nil => rfl
    | cons c rest =>
      have hmem : c ∈ (totalDebts baseScale entries).missing := by rw [hm]; exact List.mem_cons_self ..
      unfold totalDebts at hmem
      rw [foldl_missing_mem] at hmem
      rcases hmem with h0 | ⟨e, he, hout, hknown, hfx, _⟩
      · cases h0
      · have := hall e he hout hknown
        rw [hfx] at this; cases this

/-- **Missing currencies in a total are strictly sorted and deduplicated.** -/
theorem totalDebts_missing_sorted (baseScale : Nat) (entries : List TotalEntry) :
    List.Pairwise (· < ·) (totalDebts baseScale entries).missing := by
  suffices h : ∀ t : DebtTotal, List.Pairwise (· < ·) t.missing →
      List.Pairwise (· < ·) (entries.foldl (addTotalEntry baseScale) t).missing by
    exact h ⟨0, []⟩ List.Pairwise.nil
  induction entries with
  | nil => intro t ht; exact ht
  | cons e rest ih =>
    intro t ht
    rw [List.foldl_cons]
    apply ih
    unfold addTotalEntry
    split
    · exact ht
    · split
      · exact insertSorted_pairwise_lt e.currency t.missing ht
      · exact ht

/-- **Adding an entry with a missing exchange rate never alters `amount` and always leaves
`missing` non-empty.** -/
theorem addTotalEntry_missing_leaves_amount (baseScale : Nat) (t : DebtTotal) (e : TotalEntry)
    (hout : e.outside ≠ .leftOut) (hknown : e.known = true) (hfx : e.hasFX = false) :
    (addTotalEntry baseScale t e).amount = t.amount ∧
    (addTotalEntry baseScale t e).missing ≠ [] ∧
    e.currency ∈ (addTotalEntry baseScale t e).missing := by
  have hstep : addTotalEntry baseScale t e = { t with missing := insertSorted e.currency t.missing } := by
    unfold addTotalEntry
    simp [hout, hknown, hfx]
  rw [hstep]
  exact ⟨rfl, insertSorted_ne_nil e.currency t.missing, (insertSorted_mem_iff e.currency e.currency t.missing).mpr (Or.inl rfl)⟩

/-! ### A debt's schedule in its own currency (`books.own` and `detail.years`) -/

/-- One month of a base-currency debt schedule as input to `books.own`. -/
structure BaseRow where
  paid : Nat
  left : Nat
  deriving DecidableEq, Repr

/-- One month of a debt's schedule in its own currency (`payoff.DebtMonth`). -/
structure OwnRow where
  interest : Nat
  paid : Nat
  left : Nat
  deriving DecidableEq, Repr

/-- Exact model of `books.own` (`internal/kernel/debt/books.go:290-316`):
each month accrues interest in the debt's own currency, converts the base-currency payment into the
debt's own currency, caps it at `owed + interest`, and on any month where the base-currency plan
reached `row.left = 0`, clears the full remaining `owed + interest`. -/
def ownSchedule (p q : Nat) (r : Worth) (ownScale baseScale : Nat) : Nat → List BaseRow → List OwnRow
  | _, [] => []
  | owed, row :: rest =>
    let interest := Amortize.interest p q owed
    let due := owed + interest
    let converted := fromBaseNat r ownScale baseScale row.paid
    let pay := if row.left = 0 then due else min converted due
    let nextOwed := due - pay
    ⟨interest, pay, nextOwed⟩ :: ownSchedule p q r ownScale baseScale nextOwed rest

/-- Balance remaining in the debt's own currency after executing `rows` from `owed`. -/
def ownLastLeft : List OwnRow → Nat → Nat
  | [], owed => owed
  | r :: rest, _ => ownLastLeft rest r.left

theorem ownSchedule_length (p q : Nat) (r : Worth) (ownScale baseScale : Nat) (rows : List BaseRow) :
    ∀ owed, (ownSchedule p q r ownScale baseScale owed rows).length = rows.length := by
  induction rows with
  | nil => intro _; rfl
  | cons row rest ih =>
    intro owed
    simp only [ownSchedule, List.length_cons, ih]

/-- **Every month and the whole schedule in another currency tie out.** What is paid plus what is
still owed equals what was owed at the start plus all interest charged, to the last minor unit. -/
theorem ownSchedule_ties_out (p q : Nat) (r : Worth) (ownScale baseScale : Nat) (rows : List BaseRow) :
    ∀ owed,
      ((ownSchedule p q r ownScale baseScale owed rows).map OwnRow.paid).sum +
        ownLastLeft (ownSchedule p q r ownScale baseScale owed rows) owed =
      owed + ((ownSchedule p q r ownScale baseScale owed rows).map OwnRow.interest).sum := by
  induction rows with
  | nil => intro owed; simp [ownSchedule, ownLastLeft]
  | cons row rest ih =>
    intro owed
    unfold ownSchedule
    dsimp only
    simp only [List.map_cons, List.sum_cons, ownLastLeft]
    let i := Amortize.interest p q owed
    let due := owed + i
    let pay := if row.left = 0 then due else min (fromBaseNat r ownScale baseScale row.paid) due
    have hle : pay ≤ due := by
      dsimp only [pay]
      split <;> omega
    have hrest := ih (due - pay)
    change pay + ((ownSchedule p q r ownScale baseScale (due - pay) rest).map OwnRow.paid).sum +
        ownLastLeft (ownSchedule p q r ownScale baseScale (due - pay) rest) (due - pay) =
      owed + (i + ((ownSchedule p q r ownScale baseScale (due - pay) rest).map OwnRow.interest).sum)
    omega

/-- Once a debt in its own currency reaches zero, every remaining month accrues zero interest,
pays zero, and leaves zero. -/
theorem ownSchedule_zero_stays_zero (p q : Nat) (r : Worth) (ownScale baseScale : Nat)
    (hq : 0 < q) (rows : List BaseRow) :
    ownLastLeft (ownSchedule p q r ownScale baseScale 0 rows) 0 = 0 ∧
    ∀ m ∈ ownSchedule p q r ownScale baseScale 0 rows, m.interest = 0 ∧ m.paid = 0 ∧ m.left = 0 := by
  induction rows with
  | nil => simp [ownSchedule, ownLastLeft]
  | cons row rest ih =>
    have hi : Amortize.interest p q 0 = 0 := by
      unfold Amortize.interest roundNat
      exact Nat.div_eq_of_lt (by omega)
    have hpay : (if row.left = 0 then 0 else min (fromBaseNat r ownScale baseScale row.paid) 0) = 0 := by
      split <;> omega
    unfold ownSchedule
    simp only [hi, Nat.add_zero, hpay, Nat.sub_zero, ownLastLeft, List.mem_cons]
    refine ⟨ih.1, ?_⟩
    rintro m (rfl | hm)
    · exact ⟨rfl, rfl, rfl⟩
    · exact ih.2 m hm

/-- **A debt in another currency ends at zero** whenever the base-currency plan clears it (some row
in the base schedule reaches `left = 0`). -/
theorem ownSchedule_ends_at_zero (p q : Nat) (r : Worth) (ownScale baseScale : Nat)
    (hq : 0 < q) (rows : List BaseRow) :
    ∀ owed, (∃ row ∈ rows, row.left = 0) →
      ownLastLeft (ownSchedule p q r ownScale baseScale owed rows) owed = 0 := by
  induction rows with
  | nil =>
    intro _ ⟨_, h, _⟩
    cases h
  | cons row rest ih =>
    intro owed ⟨target, hmem, hzero⟩
    unfold ownSchedule
    dsimp only
    simp only [ownLastLeft]
    by_cases h0 : row.left = 0
    · simp only [h0, ↓reduceIte, Nat.sub_self]
      exact (ownSchedule_zero_stays_zero p q r ownScale baseScale hq rest).1
    · rcases List.mem_cons.mp hmem with rfl | hrest
      · exact absurd hzero h0
      · exact ih _ ⟨target, hrest, hzero⟩

/-- **A debt in another currency ends at zero, and what is paid equals what was owed plus
interest.** -/
theorem ownSchedule_cleared_paid_eq_owed_plus_interest (p q : Nat) (r : Worth) (ownScale baseScale : Nat)
    (hq : 0 < q) (rows : List BaseRow) (owed : Nat) (hclears : ∃ row ∈ rows, row.left = 0) :
    ownLastLeft (ownSchedule p q r ownScale baseScale owed rows) owed = 0 ∧
    ((ownSchedule p q r ownScale baseScale owed rows).map OwnRow.paid).sum =
      owed + ((ownSchedule p q r ownScale baseScale owed rows).map OwnRow.interest).sum := by
  have hend := ownSchedule_ends_at_zero p q r ownScale baseScale hq rows owed hclears
  have htie := ownSchedule_ties_out p q r ownScale baseScale rows owed
  exact ⟨hend, by omega⟩

/-- Finds a debt's balance by id in a list of debts (0 if absent). -/
def balanceOf (id : Nat) (debts : List Debt) : Nat :=
  ((debts.find? (·.id = id)).map Debt.balance).getD 0

/-- Extracts one debt's base-currency monthly rows `(paid, left)` while running the multi-debt
base-currency plan (`month` in `PayoffPlan.lean`), stopping as soon as that debt reaches 0. -/
def traceBaseRows (avalanche : Bool) (q budget targetId : Nat) : Nat → List Debt → List BaseRow
  | 0, _ => []
  | fuel + 1, debts =>
    let b := balanceOf targetId debts
    if b = 0 then []
    else
      let grown := accrue q debts
      let bGrown := balanceOf targetId grown
      let next := (month avalanche q budget debts).1
      let bAfter := balanceOf targetId next
      let paid := bGrown - bAfter
      ⟨paid, bAfter⟩ :: traceBaseRows avalanche q budget targetId fuel next

/-- **If the tracked debt clears within `fuel` months, its traced base-currency rows contain a
clearing row (`left = 0`)**, so `ownSchedule_cleared_paid_eq_owed_plus_interest` applies directly. -/
theorem traceBaseRows_has_zero_when_cleared (avalanche : Bool) (q budget targetId : Nat) (fuel : Nat) :
    ∀ debts, 0 < balanceOf targetId debts →
      (match (traceBaseRows avalanche q budget targetId fuel debts).getLast? with
       | some r => r.left = 0
       | none => False) →
      ∃ row ∈ traceBaseRows avalanche q budget targetId fuel debts, row.left = 0 := by
  intro debts _ hlast
  cases h : (traceBaseRows avalanche q budget targetId fuel debts).getLast? with
  | none => rw [h] at hlast; exact False.elim hlast
  | some r =>
    rw [h] at hlast
    exact ⟨r, List.mem_of_getLast? h, hlast⟩

/-- One calendar-year rollup (`Year` in `internal/kernel/debt/detail.go:99`). -/
structure YearSummary where
  year : Nat
  paid : Nat
  interest : Nat
  left : Nat
  deriving DecidableEq, Repr

/-- Exact model of `years` (`internal/kernel/debt/detail.go:99-118`) grouping dated months by year. -/
def groupYearsStep (acc : List YearSummary) (entry : Nat × OwnRow) : List YearSummary :=
  let (yr, row) := entry
  match acc.reverse with
  | last :: initRev =>
    if last.year = yr then
      (initRev.reverse) ++ [⟨yr, last.paid + row.paid, last.interest + row.interest, row.left⟩]
    else
      acc ++ [⟨yr, row.paid, row.interest, row.left⟩]
  | [] => [⟨yr, row.paid, row.interest, row.left⟩]

def groupYears (rows : List (Nat × OwnRow)) : List YearSummary :=
  rows.foldl groupYearsStep []

private theorem groupYearsStep_sums (acc : List YearSummary) (entry : Nat × OwnRow) :
    ((groupYearsStep acc entry).map YearSummary.paid).sum =
      (acc.map YearSummary.paid).sum + entry.2.paid ∧
    ((groupYearsStep acc entry).map YearSummary.interest).sum =
      (acc.map YearSummary.interest).sum + entry.2.interest ∧
    ((groupYearsStep acc entry).getLast?.map YearSummary.left) = some entry.2.left := by
  rcases entry with ⟨yr, row⟩
  unfold groupYearsStep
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

/-- **Calendar-year rollups preserve total paid, total interest, and ending balance.** -/
theorem groupYears_ties_out (rows : List (Nat × OwnRow)) :
    ((groupYears rows).map YearSummary.paid).sum = (rows.map (fun r => r.2.paid)).sum ∧
    ((groupYears rows).map YearSummary.interest).sum = (rows.map (fun r => r.2.interest)).sum ∧
    (∀ last, rows.getLast? = some last →
      (groupYears rows).getLast?.map YearSummary.left = some last.2.left) := by
  suffices h : ∀ acc,
      ((rows.foldl groupYearsStep acc).map YearSummary.paid).sum =
        (acc.map YearSummary.paid).sum + (rows.map (fun r => r.2.paid)).sum ∧
      ((rows.foldl groupYearsStep acc).map YearSummary.interest).sum =
        (acc.map YearSummary.interest).sum + (rows.map (fun r => r.2.interest)).sum ∧
      (∀ last, rows.getLast? = some last →
        (rows.foldl groupYearsStep acc).getLast?.map YearSummary.left = some last.2.left) by
    have h0 := h []
    simpa [groupYears] using h0
  induction rows with
  | nil =>
    intro acc
    simp
  | cons entry rest ih =>
    intro acc
    obtain ⟨hp1, hi1, hl1⟩ := groupYearsStep_sums acc entry
    obtain ⟨hp2, hi2, hl2⟩ := ih (groupYearsStep acc entry)
    refine ⟨?_, ?_, ?_⟩
    · simp only [List.foldl_cons, List.map_cons, List.sum_cons]; omega
    · simp only [List.foldl_cons, List.map_cons, List.sum_cons]; omega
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

/-! ### Exact monthly amount needed (`books.needed` bisection) -/

/-- Exact binary search of `books.needed` (`internal/kernel/debt/books.go:276-283`). -/
def bisect (clears : Nat → Bool) : Nat → Nat → Nat → Nat
  | 0, low, _ => low
  | fuel + 1, low, high =>
    if high - low ≤ 1 then low
    else
      let mid := low + (high - low) / 2
      if clears mid then bisect clears fuel low mid
      else bisect clears fuel mid high

/-- **Bisection finds the exact boundary** where `ans` does not clear and `ans + 1` does clear. -/
theorem bisect_bracket (clears : Nat → Bool) (fuel : Nat) :
    ∀ low high, low < high → high - low ≤ 2 ^ fuel →
      clears low = false → clears high = true →
      let ans := bisect clears fuel low high
      clears ans = false ∧ clears (ans + 1) = true ∧ low ≤ ans ∧ ans < high := by
  induction fuel with
  | zero =>
    intro low high hlt hpow hlo hhi
    simp only [Nat.pow_zero] at hpow
    have heq : high = low + 1 := by omega
    subst heq
    simp only [bisect]
    exact ⟨hlo, hhi, Nat.le_refl _, by omega⟩
  | succ fuel ih =>
    intro low high hlt hpow hlo hhi
    unfold bisect
    by_cases hdone : high - low ≤ 1
    · rw [ite_eq_left hdone]
      have heq : high = low + 1 := by omega
      subst heq
      exact ⟨hlo, hhi, Nat.le_refl _, by omega⟩
    · rw [ite_eq_right hdone]
      dsimp only
      have hpow' : 2 ^ (fuel + 1) = 2 * 2 ^ fuel := by rw [Nat.pow_succ]; omega
      let mid := low + (high - low) / 2
      have hmid1 : low < mid := by omega
      have hmid2 : mid < high := by omega
      cases hcm : clears mid
      · simp only [Bool.false_eq_true, ↓reduceIte]
        have hgap : high - mid ≤ 2 ^ fuel := by omega
        obtain ⟨a, b, c, d⟩ := ih mid high hmid2 hgap hcm hhi
        exact ⟨a, b, Nat.le_trans (Nat.le_of_lt hmid1) c, d⟩
      · simp only [↓reduceIte]
        have hgap : mid - low ≤ 2 ^ fuel := by omega
        obtain ⟨a, b, c, d⟩ := ih low mid hmid1 hgap hlo hcm
        exact ⟨a, b, c, Nat.lt_trans d hmid2⟩

/-- **For any monotone clearing predicate, `least + bisect` is the exact highest monthly amount
that never clears, and one cent more always clears.** -/
theorem bisect_threshold (clears : Nat → Bool) (fuel low high : Nat)
    (hmono : ∀ a b, a ≤ b → clears a = true → clears b = true)
    (hlt : low < high) (hpow : high - low ≤ 2 ^ fuel)
    (hlo : clears low = false) (hhi : clears high = true) :
    let ans := bisect clears fuel low high
    (∀ x, x ≤ ans → clears x = false) ∧ (∀ x, ans < x → clears x = true) := by
  obtain ⟨ha, ha1, _, _⟩ := bisect_bracket clears fuel low high hlt hpow hlo hhi
  dsimp only
  constructor
  · intro x hx
    cases hcx : clears x
    · rfl
    · have := hmono x _ hx hcx
      rw [ha] at this; cases this
  · intro x hx
    exact hmono _ x (by omega) ha1

/-! ### Road sampling (`points` in `internal/kernel/debt/road.go:89`) -/

/-- Descending loop of `points(months, most)` (`internal/kernel/debt/road.go:92-94`). -/
def pointsDown (step : Nat) : Nat → Nat → List Nat
  | 0, _ => []
  | _ + 1, 0 => []
  | fuel + 1, k => k :: pointsDown step fuel (k - step)

/-- Exact model of `points(months, most)` (`internal/kernel/debt/road.go:89-97`). -/
def roadPoints (months most : Nat) : List Nat :=
  if months = 0 || most = 0 then []
  else
    let step := max 1 ((months + most - 1) / most)
    (pointsDown step months months).reverse

private theorem pointsDown_head_and_bounds (step : Nat) (hstep : 0 < step) :
    ∀ fuel k, k ≤ fuel →
      (∀ x ∈ pointsDown step fuel k, 1 ≤ x ∧ x ≤ k) ∧
      List.Pairwise (· > ·) (pointsDown step fuel k) ∧
      (0 < k → (pointsDown step fuel k).head? = some k) ∧
      (pointsDown step fuel k).length * step < k + step := by
  intro fuel
  induction fuel with
  | zero =>
    intro k hk
    have hk0 : k = 0 := by omega
    subst hk0
    simp [pointsDown, hstep]
  | succ fuel ih =>
    intro k hk
    cases k with
    | zero => simp [pointsDown, hstep]
    | succ k' =>
      have hksub : k' + 1 - step ≤ fuel := by omega
      obtain ⟨hb, hp, _, hlen⟩ := ih (k' + 1 - step) hksub
      unfold pointsDown
      refine ⟨?_, ?_, ?_, ?_⟩
      · intro x hx
        rcases List.mem_cons.mp hx with rfl | hx'
        · omega
        · obtain ⟨h1, h2⟩ := hb x hx'
          omega
      · refine List.Pairwise.cons ?_ hp
        intro x hx
        obtain ⟨_, h2⟩ := hb x hx
        omega
      · intro _; rfl
      · simp only [List.length_cons]
        rw [Nat.succ_mul]
        by_cases hge : step ≤ k' + 1
        · omega
        · have hz : k' + 1 - step = 0 := by omega
          rw [hz]
          cases fuel <;> simp [pointsDown] <;> omega

/-- **Road sampling always ends on the final month, stays within `most` points, lies in `1..months`,
and is strictly increasing.** -/
theorem roadPoints_spec (months most : Nat) (hm : 0 < months) (hc : 0 < most) :
    let pts := roadPoints months most
    pts.getLast? = some months ∧
    pts.length ≤ most ∧
    (∀ x ∈ pts, 1 ≤ x ∧ x ≤ months) ∧
    List.Pairwise (· < ·) pts := by
  have hcond : (decide (months = 0) || decide (most = 0)) = false := by
    have h1 : months ≠ 0 := by omega
    have h2 : most ≠ 0 := by omega
    simp [h1, h2]
  let step := max 1 ((months + most - 1) / most)
  have hstep : 0 < step := by omega
  obtain ⟨hb, hp, hhead, hlen⟩ := pointsDown_head_and_bounds step hstep months months (Nat.le_refl _)
  have hrevLast : (pointsDown step months months).reverse.getLast? = (pointsDown step months months).head? := by
    rw [List.getLast?_reverse]
  have hmostStep : months ≤ most * step := by
    have hq : (months + most - 1) / most ≤ step := by omega
    have hdiv : months + most - 1 < ((months + most - 1) / most) * most + most := by
      have h0 := Nat.lt_div_mul_add (a := months + most - 1) hc
      omega
    have hmul : ((months + most - 1) / most) * most ≤ step * most := Nat.mul_le_mul_right most hq
    rw [Nat.mul_comm step most] at hmul
    omega
  have hlenLe : (pointsDown step months months).length ≤ most := by
    apply Nat.le_of_not_lt
    intro hgt
    have hge : most + 1 ≤ (pointsDown step months months).length := by omega
    have hmul : (most + 1) * step ≤ (pointsDown step months months).length * step :=
      Nat.mul_le_mul_right step hge
    rw [Nat.add_mul, Nat.one_mul] at hmul
    omega
  have hpw : List.Pairwise (· < ·) (pointsDown step months months).reverse := by
    rw [List.pairwise_reverse]
    exact hp
  have hdef : roadPoints months most = (pointsDown step months months).reverse := by
    unfold roadPoints
    simp [hcond, step]
  dsimp only
  rw [hdef]
  refine ⟨?_, ?_, ?_, hpw⟩
  · rw [hrevLast]; exact hhead hm
  · rw [List.length_reverse]; exact hlenLe
  · intro x hx
    exact hb x (List.mem_reverse.mp hx)

/-! ### Consolidation budget partition and direction (`books.combine`, `way`) -/

/-- Exact budget split of `books.combine` (`internal/kernel/debt/worksheets.go:97-105`):
returns `(extraAfter, above)` where `extraAfter = max(0, before - after)` and
`above = max(0, after - before)`. -/
def combineBudget (before after : Nat) : Nat × Nat :=
  (before - after, after - before)

/-- **Budget partition.** Either the new loan fits inside the saved monthly budget (`above = 0` and
`after + extraAfter = before`), or it raises the monthly budget by `above` (`extraAfter = 0` and
`after = before + above`). -/
theorem combineBudget_partition (before after : Nat) :
    let (extraAfter, above) := combineBudget before after
    after + extraAfter = before + above ∧ (extraAfter = 0 ∨ above = 0) := by
  unfold combineBudget
  dsimp only
  omega

/-- Direction of a difference (`Way` in `internal/kernel/debt/api.go:397`). -/
inductive Way where
  | less
  | equal
  | more
  deriving DecidableEq, Repr

/-- Exact model of `way` (`internal/kernel/debt/worksheets.go:147-157`). -/
def wayOf (diff : Int) : Way × Nat :=
  if diff < 0 then (.less, diff.natAbs)
  else if diff > 0 then (.more, diff.natAbs)
  else (.equal, 0)

def signedWay (w : Way) (size : Nat) : Int :=
  match w with
  | .less => -(size : Int)
  | .equal => 0
  | .more => (size : Int)

/-- **`way` preserves sign and magnitude losslessly.** -/
theorem wayOf_roundtrip (diff : Int) :
    let (w, s) := wayOf diff
    signedWay w s = diff ∧
    (w = .less ↔ diff < 0) ∧
    (w = .equal ↔ diff = 0) ∧
    (w = .more ↔ diff > 0) := by
  by_cases h1 : diff < 0
  · simp only [wayOf, h1, ↓reduceIte, signedWay]
    exact ⟨by omega, by simp, by simp; omega, by simp; omega⟩
  · by_cases h2 : diff > 0
    · simp only [wayOf, h1, h2, ↓reduceIte, signedWay]
      exact ⟨by omega, by simp, by simp; omega, by simp⟩
    · simp only [wayOf, h1, h2, ↓reduceIte, signedWay]
      exact ⟨by omega, by simp, by simp; omega, by simp⟩

/-! ### Truncated payoff prefix (`payoff.Months`) -/

/-- **A truncated payoff run ties out even when the plan never clears.** Directly applies
`Debt.runPlan_ties_out` for any `months` prefix (`payoff.Months`, `internal/payoff/strategy.go:220`). -/
theorem months_prefix_ties_out (avalanche : Bool) (q budget goneAhead : Nat)
    (ahead minimum term : Nat → Nat) (months : Nat) (debts : List Debt) :
    (runPlan avalanche q budget goneAhead ahead minimum term months debts).paid +
        owed (runPlan avalanche q budget goneAhead ahead minimum term months debts).debts =
      owed debts + (runPlan avalanche q budget goneAhead ahead minimum term months debts).interest :=
  runPlan_ties_out avalanche q budget goneAhead ahead minimum term months debts

/-! ### Credit-card excess over limit (`carduse.Excess`) -/

/-- Exact model of `carduse.Excess` (`internal/carduse/carduse.go:43-48`). -/
def cardExcess (owed limit : Int) : Nat :=
  if limit ≤ 0 then 0
  else (max 0 (max 0 owed - limit)).toNat

/-- **Excess is positive if and only if more than the limit is owed, and paying it brings the
balance down to the limit.** -/
theorem cardExcess_spec (owed limit : Int) :
    (limit ≤ 0 → cardExcess owed limit = 0) ∧
    (0 < limit →
      (0 < cardExcess owed limit ↔ limit < owed) ∧
      owed - (cardExcess owed limit : Int) ≤ limit ∧
      (limit < owed → (cardExcess owed limit : Int) + limit = owed)) := by
  unfold cardExcess
  constructor
  · intro h; rw [ite_eq_left h]
  · intro h
    have hnot : ¬(limit ≤ 0) := by omega
    rw [ite_eq_right hnot]
    refine ⟨?_, ?_, ?_⟩ <;> omega

end CashFlux.DebtPages
