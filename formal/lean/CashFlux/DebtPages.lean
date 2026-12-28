/-
SPDX-License-Identifier: MIT

Calculations of the Debt page:
- paid-ahead with taxes and insurance (`Debts.plan`, `repay.Household.Opening`) and month-1 budget available for
  other debts (`payoff.newRun`, `payoff.payMonth`);
- missing exchange rates named in plan classification and totals (`Debts.plan`, `Debts.AddTo`, `books.total`);
- debts in several currencies that share one budget, each in its own (`payoff.Debt.Worth`), and calendar-year
  rollups (`detail.years`);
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

/-! ### Currency conversion for non-negative debt amounts (`Debts.plan`, `payoff.Debt.In`) -/

/-- Converts a non-negative amount in a debt's own currency (`ownScale` minor units per major unit,
rate `r = num / den` base major units per own major unit) into base minor units (`baseScale` per
major unit), rounded half away from zero. Matches `Rates.Convert(m, base)`. -/
def toBaseNat (r : Worth) (ownScale baseScale amount : Nat) : Nat :=
  roundNat (amount * (r.num * baseScale)) (r.den * ownScale)

/-- Converts a positive owed balance or minimum payment to base currency with the 1-minor-unit floor
(`max(1, converted)` in `Debts.plan`, `internal/kernelread/debtplan.go:114`). -/
def toBaseFloor (r : Worth) (ownScale baseScale amount : Nat) : Nat :=
  max 1 (toBaseNat r ownScale baseScale amount)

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

/-! ### Paid-ahead, taxes & insurance, and month-1 money for other debts (`Debts.plan`, `payoff`) -/

/-- What `Debts.plan` takes for paid ahead when `found` came in for a due date without taxes being booked. -/
def aheadOf (payment includes found : Nat) (done : Bool) : Int :=
  paidAhead payment (restOf payment includes found done).1 (restOf payment includes found done).2

/-- Paid-ahead on an ordinary due date. Once it has everything the plan begins with the one after it. -/
def aheadAt (payment includes found : Nat) : Nat :=
  if found ≥ payment + includes then 0 else min payment found

theorem aheadAt_eq (payment includes found : Nat) :
    aheadOf payment includes found (decide (found ≥ payment + includes)) = aheadAt payment includes found := by
  unfold aheadOf aheadAt restOf
  by_cases h : found ≥ payment + includes
  · simp only [h, decide_true, ↓reduceIte]; exact paidAhead_whole payment includes
  · simp only [h, decide_false, Bool.false_eq_true, ↓reduceIte]
    exact paidAhead_part payment includes found (by omega)

/-- **Paid-ahead never exceeds the P&I minimum**, and each extra cent paid raises it by 1 cent at most. -/
theorem aheadAt_step_bounds (payment includes found : Nat) :
    aheadAt payment includes (found + 1) ≤ aheadAt payment includes found + 1 ∧
    aheadAt payment includes found ≤ payment ∧
    aheadAt payment includes (found + 1) ≤ payment := by
  unfold aheadAt
  split <;> split <;> omega

/-- **Even after FX conversion with the 1-unit minimum floor, paying up to the full scheduled payment
never makes `InBase.Ahead` exceed `InBase.MinPayment`.** -/
theorem aheadInBase_le_minInBase (r : Worth) (ownScale baseScale payment includes found : Nat) :
    toBaseNat r ownScale baseScale (aheadAt payment includes found) ≤
      toBaseFloor r ownScale baseScale payment := by
  have hle : aheadAt payment includes found ≤ payment := by
    unfold aheadAt; split <;> omega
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
    (_hfound : found < payment + includes) (hbal : 1 ≤ balance) (hother : otherAhead ≤ otherMins) :
    availForOthers extra payment (aheadAt payment includes found) balance rate q otherMins otherAhead ≤
      availForOthers extra payment (aheadAt payment includes (found + 1)) (balance - 1) rate q otherMins otherAhead := by
  obtain ⟨hstep, ha0, ha1⟩ := aheadAt_step_bounds payment includes found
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
    (_hfound : found < payment + includes) (hother : otherAhead ≤ otherMins)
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
  have ha0 := aheadInBase_le_minInBase r ownScale baseScale payment includes found
  have ha1 := aheadInBase_le_minInBase r ownScale baseScale payment includes (found + 1)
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

/-- Exact model of one step of `books.total` + `Debts.AddTo`. Every entry owes something (`Debts.PlannedDebts` lists no
other), so the step of `Debts.AddTo` for an amount of zero, which needs no rate, is not part of it. -/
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

/-! ### Debts in several currencies with one budget (`payoff.Debt.Worth` and `detail.years`)

Every debt is charged and paid in its own currency. Only the money that debts share is in the base currency. -/

/-- One month of a debt's schedule in its own currency (`payoff.DebtMonth`). -/
structure OwnRow where
  interest : Nat
  paid : Nat
  left : Nat
  deriving DecidableEq, Repr

/-- A debt of a plan with its amounts in its own currency (`payoff.Debt` with a `Worth`). -/
structure OwnDebt where
  id : Nat
  balance : Nat
  rate : Nat
  minimum : Nat
  fx : Worth
  scale : Nat

/-- What an amount that is owed or paid takes of the budget (`payoff.Debt.costs`): never nothing. -/
def costs (r : Worth) (ownScale baseScale amount : Nat) : Nat :=
  if amount = 0 then 0 else toBaseFloor r ownScale baseScale amount

/-- How much of a debt an amount of the budget pays at most (`payoff.Debt.buys`), rounded down. -/
def buys (r : Worth) (ownScale baseScale amount : Nat) : Nat :=
  amount * (r.den * ownScale) / (r.num * baseScale)

theorem costs_mono (r : Worth) (ownScale baseScale : Nat) {a b : Nat} (h : a ≤ b) :
    costs r ownScale baseScale a ≤ costs r ownScale baseScale b := by
  have hm := toBaseNat_mono r ownScale baseScale h
  unfold costs toBaseFloor
  split <;> split <;> omega

theorem costs_pos (r : Worth) (ownScale baseScale : Nat) {a : Nat} (h : 0 < a) :
    0 < costs r ownScale baseScale a := by
  have := toBaseFloor_ge_one r ownScale baseScale a
  unfold costs
  split <;> omega

/-- **What an amount buys never costs more than the amount.** -/
theorem costs_buys_le (r : Worth) (ownScale baseScale amount : Nat) (hd : 0 < r.den) (hs : 0 < ownScale) :
    costs r ownScale baseScale (buys r ownScale baseScale amount) ≤ amount := by
  unfold costs
  split
  · omega
  · rename_i hne
    have hpos : 0 < amount := by
      rcases Nat.eq_zero_or_pos amount with h | h
      · subst h; exact absurd (by simp [buys]) hne
      · exact h
    have hD : 0 < r.den * ownScale := Nat.mul_pos hd hs
    have hle : buys r ownScale baseScale amount * (r.num * baseScale) ≤ amount * (r.den * ownScale) :=
      Nat.div_mul_le_self _ _
    have hround : toBaseNat r ownScale baseScale (buys r ownScale baseScale amount) ≤ amount := by
      unfold toBaseNat roundNat
      apply Nat.le_of_lt_succ
      apply Nat.div_lt_of_lt_mul
      have hexp : 2 * (r.den * ownScale) * (amount + 1) =
          2 * (amount * (r.den * ownScale)) + 2 * (r.den * ownScale) := by
        rw [Nat.mul_add, Nat.mul_one, Nat.mul_assoc, Nat.mul_comm (r.den * ownScale) amount]
      show _ < 2 * (r.den * ownScale) * (amount + 1)
      rw [hexp]
      omega
    unfold toBaseFloor
    omega

/-- What is owed on a debt once a month of interest is added. -/
def dueOwn (q : Nat) (d : OwnDebt) : Nat := d.balance + Amortize.interest d.rate q d.balance

/-- Its minimum payment of a month, and never more than what is owed. -/
def minPaid (q : Nat) (d : OwnDebt) : Nat := min d.minimum (dueOwn q d)

def OwnDebt.cost (baseScale : Nat) (d : OwnDebt) (amount : Nat) : Nat := costs d.fx d.scale baseScale amount

/-- What one debt gets of the money beyond the minimums, and the money that is left (`owing.extra`). -/
def giveExtra (baseScale money : Nat) (d : OwnDebt) : Nat × Nat :=
  if d.cost baseScale d.balance ≤ money then (d.balance, money - d.cost baseScale d.balance)
  else (min d.balance (buys d.fx d.scale baseScale money), 0)

/-- Gives the money to one debt after another. It returns the debts and what the payments cost. -/
def pourOwn (baseScale : Nat) : Nat → List OwnDebt → List OwnDebt × Nat
  | _, [] => ([], 0)
  | money, d :: rest =>
    let pay := giveExtra baseScale money d
    let out := pourOwn baseScale pay.2 rest
    ({ d with balance := d.balance - pay.1 } :: out.1, d.cost baseScale pay.1 + out.2)

/-- Which of two debts gets money first, by what they are worth in the base currency (`Strategy.first`). -/
def beforeOwn (avalanche : Bool) (baseScale : Nat) (a b : OwnDebt) : Bool :=
  let plain (d : OwnDebt) : Debt := ⟨d.id, d.cost baseScale d.balance, d.rate, 0⟩
  before avalanche (plain a) (plain b)

/-- What the minimum payments of a month cost. -/
def minCosts (q baseScale : Nat) (debts : List OwnDebt) : Nat :=
  (debts.map fun d => d.cost baseScale (minPaid q d)).sum

/-- One month of the plan: interest and the minimum of every debt in its own currency, and then the rest of the
budget. It returns the debts and what was paid in the base currency. -/
def monthOwn (avalanche : Bool) (q baseScale budget : Nat) (debts : List OwnDebt) : List OwnDebt × Nat :=
  let after := debts.map fun d => { d with balance := dueOwn q d - minPaid q d }
  let out := pourOwn baseScale (budget - minCosts q baseScale debts) (after.mergeSort (beforeOwn avalanche baseScale))
  (out.1, minCosts q baseScale debts + out.2)

theorem giveExtra_spec (baseScale money : Nat) (d : OwnDebt) (hd : 0 < d.fx.den) (hs : 0 < d.scale) :
    (giveExtra baseScale money d).1 ≤ d.balance ∧
      d.cost baseScale (giveExtra baseScale money d).1 + (giveExtra baseScale money d).2 ≤ money := by
  unfold giveExtra
  split
  · exact ⟨Nat.le_refl _, by dsimp only; omega⟩
  · refine ⟨Nat.min_le_left _ _, ?_⟩
    have h1 : costs d.fx d.scale baseScale (min d.balance (buys d.fx d.scale baseScale money)) ≤
        costs d.fx d.scale baseScale (buys d.fx d.scale baseScale money) :=
      costs_mono _ _ _ (Nat.min_le_right _ _)
    have h2 := costs_buys_le d.fx d.scale baseScale money hd hs
    simp only [OwnDebt.cost]
    omega

theorem pourOwn_within (baseScale : Nat) (debts : List OwnDebt) :
    (∀ d ∈ debts, 0 < d.fx.den ∧ 0 < d.scale) → ∀ money, (pourOwn baseScale money debts).2 ≤ money := by
  induction debts with
  | nil => intro _ m; exact Nat.zero_le _
  | cons d rest ih =>
    intro h m
    have hd := h d (List.mem_cons_self ..)
    have h1 := (giveExtra_spec baseScale m d hd.1 hd.2).2
    have h2 := ih (fun e he => h e (List.mem_cons_of_mem d he)) (giveExtra baseScale m d).2
    simp only [pourOwn]
    omega

theorem minCosts_le (q baseScale : Nat) (debts : List OwnDebt) :
    minCosts q baseScale debts ≤ (debts.map fun d => d.cost baseScale d.minimum).sum := by
  induction debts with
  | nil => exact Nat.le_refl _
  | cons d rest ih =>
    have h : d.cost baseScale (minPaid q d) ≤ d.cost baseScale d.minimum :=
      costs_mono _ _ _ (Nat.min_le_left _ _)
    simp only [minCosts, List.map_cons, List.sum_cons] at *
    omega

/-- **No month takes more than the budget**, in whatever currencies the debts are, when the budget is at least all
minimum payments. -/
theorem monthOwn_within (avalanche : Bool) (q baseScale extra : Nat) (debts : List OwnDebt)
    (h : ∀ d ∈ debts, 0 < d.fx.den ∧ 0 < d.scale) :
    (monthOwn avalanche q baseScale (extra + (debts.map fun d => d.cost baseScale d.minimum).sum) debts).2 ≤
      extra + (debts.map fun d => d.cost baseScale d.minimum).sum := by
  have h1 := minCosts_le q baseScale debts
  have h2 := pourOwn_within baseScale
    ((debts.map fun d => { d with balance := dueOwn q d - minPaid q d }).mergeSort (beforeOwn avalanche baseScale))
    (by
      intro e he
      have he' := (List.mergeSort_perm _ _).mem_iff.mp he
      obtain ⟨d, hd, rfl⟩ := List.mem_map.mp he'
      exact h d hd)
    (extra + (debts.map fun d => d.cost baseScale d.minimum).sum - minCosts q baseScale debts)
  simp only [monthOwn]
  omega

theorem pourOwn_mem (baseScale : Nat) (debts : List OwnDebt) :
    ∀ money, ∀ e ∈ (pourOwn baseScale money debts).1, ∃ d ∈ debts, e.id = d.id ∧ e.balance ≤ d.balance := by
  induction debts with
  | nil => intro m e he; simp [pourOwn] at he
  | cons d rest ih =>
    intro m e he
    simp only [pourOwn, List.mem_cons] at he
    rcases he with rfl | he
    · exact ⟨d, List.mem_cons_self .., rfl, Nat.sub_le _ _⟩
    · obtain ⟨x, hx, h1, h2⟩ := ih _ e he
      exact ⟨x, List.mem_cons_of_mem d hx, h1, h2⟩

/-- **A payment never takes more than is owed with the interest of the month**, and no debt gets what is another's:
each debt after a month is one from before it that owes no more. -/
theorem monthOwn_mem (avalanche : Bool) (q baseScale budget : Nat) (debts : List OwnDebt) :
    ∀ e ∈ (monthOwn avalanche q baseScale budget debts).1, ∃ d ∈ debts, e.id = d.id ∧ e.balance ≤ dueOwn q d := by
  intro e he
  obtain ⟨x, hx, h1, h2⟩ := pourOwn_mem baseScale _ _ e he
  obtain ⟨d, hd, rfl⟩ := List.mem_map.mp ((List.mergeSort_perm _ _).mem_iff.mp hx)
  exact ⟨d, hd, h1, Nat.le_trans h2 (Nat.sub_le _ _)⟩

/-- Finds a debt by id. -/
def ownById (id : Nat) (debts : List OwnDebt) : Option OwnDebt := debts.find? (·.id = id)

/-- The months of one debt in its own currency while the plan runs, until it is paid off (`DebtOutcome.Own`). By
`monthOwn_mem` it never owes more after a month than before its payment, so the smaller of the two is what it owes. -/
def traceOwn (avalanche : Bool) (q baseScale budget id : Nat) : Nat → List OwnDebt → List OwnRow
  | 0, _ => []
  | fuel + 1, debts =>
    match ownById id debts with
    | none => []
    | some d =>
      if d.balance = 0 then []
      else
        let next := (monthOwn avalanche q baseScale budget debts).1
        let left := min (dueOwn q d) (((ownById id next).map OwnDebt.balance).getD 0)
        ⟨Amortize.interest d.rate q d.balance, dueOwn q d - left, left⟩ ::
          traceOwn avalanche q baseScale budget id fuel next

/-- Balance remaining in the debt's own currency after executing `rows` from `owed`. -/
def ownLastLeft : List OwnRow → Nat → Nat
  | [], owed => owed
  | r :: rest, _ => ownLastLeft rest r.left

/-- A row that starts from what was owed: interest is added and the payment taken off. -/
def Follows : List OwnRow → Nat → Prop
  | [], _ => True
  | r :: rest, owed => r.paid + r.left = owed + r.interest ∧ Follows rest r.left

/-- **Rows that follow each other tie out.** What is paid plus what is still owed equals what was owed at the start
plus all interest charged, to the last minor unit of the debt's own currency. -/
theorem follows_ties_out (rows : List OwnRow) :
    ∀ owed, Follows rows owed →
      (rows.map OwnRow.paid).sum + ownLastLeft rows owed = owed + (rows.map OwnRow.interest).sum := by
  induction rows with
  | nil => intro owed _; simp [ownLastLeft]
  | cons r rest ih =>
    intro owed ⟨h1, h2⟩
    have := ih r.left h2
    simp only [List.map_cons, List.sum_cons, ownLastLeft]
    omega

/-- **Each month of a debt in the plan takes the interest and the payment in its own currency**, to the unit. -/
theorem traceOwn_row (avalanche : Bool) (q baseScale budget id fuel : Nat) (debts : List OwnDebt) (d : OwnDebt)
    (hd : ownById id debts = some d) (hb : d.balance ≠ 0) :
    ∃ r rest, traceOwn avalanche q baseScale budget id (fuel + 1) debts = r :: rest ∧
      r.interest = Amortize.interest d.rate q d.balance ∧ r.paid + r.left = d.balance + r.interest := by
  refine ⟨_, _, by simp only [traceOwn, hd, hb, ite_false]; rfl, rfl, ?_⟩
  simp only [dueOwn]
  omega

/-- The debt after a month in which only its own minimum is paid. -/
def onlyMinimum (q : Nat) (d : OwnDebt) : OwnDebt := { d with balance := dueOwn q d - minPaid q d }

/-- With no money beyond its minimum, a debt by itself pays its minimum. -/
theorem monthOwn_alone (avalanche : Bool) (q baseScale : Nat) (d : OwnDebt) :
    (monthOwn avalanche q baseScale (d.cost baseScale d.minimum) [d]).1 = [onlyMinimum q d] := by
  have hsort : ([onlyMinimum q d] : List OwnDebt).mergeSort (beforeOwn avalanche baseScale) = [onlyMinimum q d] := by
    simp
  simp only [monthOwn, List.map_cons, List.map_nil]
  change (pourOwn baseScale _ (([onlyMinimum q d] : List OwnDebt).mergeSort (beforeOwn avalanche baseScale))).1 = _
  rw [hsort]
  simp only [pourOwn, minCosts, List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero]
  by_cases h : d.minimum ≤ dueOwn q d
  · -- all of the minimum is paid, so no money is left
    have hpaid : minPaid q d = d.minimum := Nat.min_eq_left h
    have hzero : (giveExtra baseScale (d.cost baseScale d.minimum - d.cost baseScale (minPaid q d)) (onlyMinimum q d)).1 = 0 := by
      rw [hpaid, Nat.sub_self]
      unfold giveExtra
      split
      · rename_i hc
        rcases Nat.eq_zero_or_pos (onlyMinimum q d).balance with h0 | h0
        · exact h0
        · have := costs_pos (onlyMinimum q d).fx (onlyMinimum q d).scale baseScale h0
          simp only [OwnDebt.cost] at hc
          omega
      · simp [buys]
    rw [hzero, Nat.sub_zero]
  · -- everything is paid
    have hz : (onlyMinimum q d).balance = 0 := by
      simp only [onlyMinimum, minPaid]; omega
    have : (onlyMinimum q d).balance - (giveExtra baseScale (d.cost baseScale d.minimum - d.cost baseScale (minPaid q d)) (onlyMinimum q d)).1 = (onlyMinimum q d).balance := by omega
    rw [this]

/-- **A debt by itself is the schedule of its loan**, in its own currency and whatever the base currency is: Debt
shows what Loans shows (`Amortize.pay`). -/
theorem traceOwn_alone (avalanche : Bool) (q baseScale : Nat) (fuel : Nat) :
    ∀ d : OwnDebt, Amortize.interest d.rate q d.balance < d.minimum →
      traceOwn avalanche q baseScale (d.cost baseScale d.minimum) d.id fuel [d] =
        (Amortize.pay d.rate q d.minimum false fuel d.balance).map fun r => ⟨r.interest, r.paid, r.left⟩ := by
  induction fuel with
  | zero => intro d _; rfl
  | succ n ih =>
    intro d hlt
    have hfind : ownById d.id [d] = some d := by simp [ownById]
    unfold traceOwn Amortize.pay
    rw [hfind]
    dsimp only
    by_cases hb : d.balance = 0
    · simp [hb]
    · simp only [hb, ite_false]
      rw [monthOwn_alone]
      have hfind' : ownById d.id [onlyMinimum q d] = some (onlyMinimum q d) := by simp [ownById, onlyMinimum]
      rw [hfind']
      have hnext := ih (onlyMinimum q d) (by
        have hle : (onlyMinimum q d).balance ≤ d.balance := by
          simp only [onlyMinimum, minPaid, dueOwn]; omega
        have := Amortize.interest_mono d.rate q hle
        simp only [onlyMinimum] at *
        omega)
      have hid : (onlyMinimum q d).id = d.id := rfl
      have hcost : (onlyMinimum q d).cost baseScale (onlyMinimum q d).minimum = d.cost baseScale d.minimum := rfl
      rw [hid, hcost] at hnext
      rw [hnext]
      have hoff : d.balance - Amortize.part d.minimum (Amortize.interest d.rate q d.balance) d.balance (false && n == 0) =
          (onlyMinimum q d).balance := by
        simp only [Amortize.part, onlyMinimum, minPaid, dueOwn, Bool.false_and, Bool.false_or, decide_eq_true_eq]
        split <;> omega
      have hpart : Amortize.part d.minimum (Amortize.interest d.rate q d.balance) d.balance (false && n == 0) ≤ d.balance :=
        Amortize.part_le _ _ _ _ hlt
      simp only [List.map_cons, Option.map_some, Option.getD_some]
      rw [hoff]
      have hle : (onlyMinimum q d).balance ≤ dueOwn q d := by simp only [onlyMinimum]; omega
      rw [Nat.min_eq_right hle]
      have hrow : dueOwn q d - (onlyMinimum q d).balance =
          Amortize.part d.minimum (Amortize.interest d.rate q d.balance) d.balance (false && n == 0) +
            Amortize.interest d.rate q d.balance := by
        simp only [dueOwn]; omega
      rw [hrow]
      rfl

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
