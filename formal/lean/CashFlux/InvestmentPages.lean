/-
SPDX-License-Identifier: MIT

Calculations of the Investments, Net worth, Accounts and Home pages:
- time-weighted return (`holdings.TimeWeighted`), share (`holdings.Share`), and period return
  accounting (`kernel/investments` `result`);
- money-weighted return (`holdings.MoneyWeighted`): exact underlying integer polynomial, Abel
  summation-by-parts proof that paid-in money is never growth (even with withdrawals, zero worth in
  between, and selling everything and buying back again), strict monotonicity for non-negative
  pre-end flows, refusal when no positive root exists, and exact rational bisection bounds
  (documenting what is exact vs the `float64` root search in Go);
- mix distance and move direction (`holdings.Mix`, `kernel/investments` `divide`), extending
  `CashFlux.Investments` with negative/zero refusals and no-target handling;
- next milestone projection (`balancesheet.projectNext`, `nextRoundAbove`, `decadeOf`) and
  balance-sheet shares (`balancesheet.Shares`);
- account shares (`kernel/accounts` `shares`, `portion`) and multi-currency net worth with missing
  exchange rates named (`balancesheet.Series`, `ledger.Convertible`, `kernel/networth`,
  `kernel/dashboard` `worth`, `kernel/accounts` `opening`).

Go: internal/holdings/returns.go, internal/holdings/mix.go, internal/kernel/investments/result.go,
internal/balancesheet/balancesheet.go, internal/kernel/accounts/shares.go,
internal/kernel/accounts/lists.go, internal/kernel/networth/page.go,
internal/kernel/dashboard/worth.go.
-/
import CashFlux.Investments
import CashFlux.CurrencyConvert
import CashFlux.NetWorth

namespace CashFlux.InvestmentPages
open CashFlux CashFlux.MainCurrency CashFlux.CurrencyConvert CashFlux.Allocation CashFlux.Accounts CashFlux.NetWorth

/-! ### 1. Time-weighted return (`holdings.TimeWeighted`), share (`holdings.Share`), and period accounting -/

/-- A valuation at the end of a calendar day (`holdings.Worth`). -/
structure WorthPt where
  day : Int
  amount : Int
  deriving DecidableEq, Repr

/-- A cash flow on a calendar day, positive paid in and negative taken out (`holdings.Flow`). -/
structure FlowPt where
  day : Int
  amount : Int
  deriving DecidableEq, Repr

/-- Outcome of `holdings.TimeWeighted`. -/
inductive TWRResult where
  | ok (tenths : Int)
  | notMeasurable
  | gap
  deriving DecidableEq, Repr

/-- Skips flows on or before the opening valuation day (already included in the opening worth). -/
def dropInitialFlows (firstDay : Int) : List FlowPt → List FlowPt
  | [] => []
  | f :: rest => if f.day ≤ firstDay then dropInitialFlows firstDay rest else f :: rest

/-- Consumes all flows on `targetDay`, summing their amounts. Returns `none` (`ErrGap`) if an
earlier flow falls strictly before `targetDay` without a matching valuation day. -/
def takeDayFlows (targetDay : Int) : List FlowPt → Option (Int × List FlowPt)
  | [] => some (0, [])
  | f :: rest =>
    if targetDay < f.day then some (0, f :: rest)
    else if f.day < targetDay then none
    else
      match takeDayFlows targetDay rest with
      | none => none
      | some (s, rem) => some (f.amount + s, rem)

/-- Exact loop of `holdings.TimeWeighted`, accumulating the exact rational product `num / den`. -/
def twrLoop (prev : Int) (num den : Nat) (measured : Bool) : List WorthPt → List FlowPt → TWRResult
  | [], _ =>
    if !measured then .notMeasurable
    else .ok (round ((num * 1000 : Nat) : Int) den - 1000)
  | w :: rest, fs =>
    match takeDayFlows w.day fs with
    | none => .gap
    | some (dayFlow, fs') =>
      let now := w.amount - dayFlow
      if prev = 0 then
        twrLoop w.amount num den measured rest fs'
      else if prev < 0 || now < 0 then
        .notMeasurable
      else
        twrLoop w.amount (num * now.toNat) (den * prev.toNat) true rest fs'

/-- Exact model of `holdings.TimeWeighted`. -/
def timeWeighted (worths : List WorthPt) (flows : List FlowPt) : TWRResult :=
  match worths with
  | [] => .notMeasurable
  | [_] => .notMeasurable
  | w0 :: w1 :: rest => twrLoop w0.amount 1 1 false (w1 :: rest) (dropInitialFlows w0.day flows)

/-- **A single valuation (or none) has no return.** -/
theorem twr_single_valuation (w : WorthPt) (flows : List FlowPt) :
    timeWeighted [w] flows = .notMeasurable ∧ timeWeighted [] flows = .notMeasurable :=
  ⟨rfl, rfl⟩

/-- **Flows on or before the first valuation day do not change `TimeWeighted`.** -/
theorem twr_first_day_flow_ignored (w0 w1 : WorthPt) (rest : List WorthPt)
    (f : FlowPt) (flows : List FlowPt) (h : f.day ≤ w0.day) :
    timeWeighted (w0 :: w1 :: rest) (f :: flows) = timeWeighted (w0 :: w1 :: rest) flows := by
  simp [timeWeighted, dropInitialFlows, h]

/-- **Two flows on the same day act identically to one combined flow on that day** (for the
day's net cash flow and remaining flow list). -/
theorem takeDayFlows_coalesce (targetDay : Int) (d a b : Int) (rest : List FlowPt)
    (hday : d = targetDay) :
    takeDayFlows targetDay (⟨d, a⟩ :: ⟨d, b⟩ :: rest) = takeDayFlows targetDay (⟨d, a + b⟩ :: rest) := by
  subst hday
  have h1 : ¬(d < d) := by omega
  simp only [takeDayFlows, h1, ↓reduceIte]
  cases takeDayFlows d rest with
  | none => rfl
  | some p => simp [Int.add_assoc]

/-- Predicate expressing that every remaining valuation equals the previous valuation plus the
day's net cash flow (pure deposits and withdrawals, zero market gain or loss), with no gaps,
no negative balances, and at least one interval starting from a positive worth (`prev > 0`). -/
def purePaidIn (prev : Int) (measured : Bool) : List WorthPt → List FlowPt → Prop
  | [], _ => measured = true
  | w :: rest, fs =>
    ∃ dayFlow fs',
      takeDayFlows w.day fs = some (dayFlow, fs') ∧
      0 ≤ prev ∧
      w.amount = prev + dayFlow ∧
      purePaidIn w.amount (measured || decide (0 < prev)) rest fs'

private theorem twrLoop_purePaidIn (prev : Int) (num den : Nat) (measured : Bool)
    (ws : List WorthPt) (fs : List FlowPt)
    (hden : 0 < den) (heq : num = den) (hpure : purePaidIn prev measured ws fs) :
    twrLoop prev num den measured ws fs = .ok 0 := by
  induction ws generalizing prev num den measured fs with
  | nil =>
    unfold purePaidIn at hpure
    subst hpure
    rw [heq]
    unfold twrLoop
    simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte]
    have hmul : ((den * 1000 : Nat) : Int) = (1000 : Int) * (den : Nat) := by
      rw [Int.natCast_mul, Int.mul_comm]; rfl
    rw [hmul, round_exact 1000 den hden]
    rfl
  | cons w rest ih =>
    obtain ⟨dayFlow, fs', htake, hnonneg, hw, hrest⟩ := hpure
    unfold twrLoop
    rw [htake]
    dsimp only
    by_cases h0 : prev = 0
    · simp only [h0, ↓reduceIte]
      have hm : (measured || decide (0 < prev)) = measured := by rw [h0]; simp
      rw [hm] at hrest
      exact ih w.amount num den measured fs' hden heq hrest
    · simp only [h0, ↓reduceIte]
      have hpos : 0 < prev := by omega
      have hnow : w.amount - dayFlow = prev := by omega
      have hnotneg : (decide (prev < 0) || decide (w.amount - dayFlow < 0)) = false := by
        rw [hnow]
        have : ¬(prev < 0) := by omega
        simp [this]
      simp only [hnotneg, Bool.false_eq_true, ↓reduceIte]
      have hpt : 0 < prev.toNat := by omega
      have hnt : (w.amount - dayFlow).toNat = prev.toNat := by rw [hnow]
      have hm : (measured || decide (0 < prev)) = true := by simp [hpos]
      rw [hm] at hrest
      exact ih w.amount (num * (w.amount - dayFlow).toNat) (den * prev.toNat) true fs'
        (Nat.mul_pos hden hpt) (by rw [heq, hnt]) hrest

/-- **Money paid in is never shown as growth (`TimeWeighted`).**
For any sequence of valuations and flows where every change in worth comes solely from cash paid
in or taken out (including payments on the first day, worths of zero in between, everything sold
and bought again, and multiple payments on one day), `TimeWeighted` returns exactly `0` (0.0%). -/
theorem twr_paid_in_is_zero (w0 w1 : WorthPt) (rest : List WorthPt) (flows : List FlowPt)
    (hpure : purePaidIn w0.amount false (w1 :: rest) (dropInitialFlows w0.day flows)) :
    timeWeighted (w0 :: w1 :: rest) flows = .ok 0 :=
  twrLoop_purePaidIn w0.amount 1 1 false (w1 :: rest) (dropInitialFlows w0.day flows)
    (by decide) rfl hpure

/-- **A payment larger than the worth is refused when `before > 0`.** -/
theorem twr_payment_exceeds_worth_refused (w0 w1 : WorthPt) (rest : List WorthPt)
    (flows : List FlowPt) (dayFlow : Int) (fs' : List FlowPt)
    (htake : takeDayFlows w1.day (dropInitialFlows w0.day flows) = some (dayFlow, fs'))
    (hpos : 0 < w0.amount) (hgt : w1.amount < dayFlow) :
    timeWeighted (w0 :: w1 :: rest) flows = .notMeasurable := by
  change twrLoop w0.amount 1 1 false (w1 :: rest) (dropInitialFlows w0.day flows) = .notMeasurable
  unfold twrLoop
  rw [htake]
  dsimp only
  have hne : w0.amount ≠ 0 := by omega
  have hcond : (decide (w0.amount < 0) || decide (w1.amount - dayFlow < 0)) = true := by
    simp only [Bool.or_eq_true, decide_eq_true_eq]; omega
  simp [hne, hcond]

/-- **Losing everything (`before > 0`, `now = 0`) yields `-1000` (-100.0%).** -/
theorem twr_all_lost (w0 w1 : WorthPt) (flows : List FlowPt) (dayFlow : Int) (fs' : List FlowPt)
    (htake : takeDayFlows w1.day (dropInitialFlows w0.day flows) = some (dayFlow, fs'))
    (hpos : 0 < w0.amount) (hlost : w1.amount = dayFlow) :
    timeWeighted [w0, w1] flows = .ok (-1000) := by
  change twrLoop w0.amount 1 1 false [w1] (dropInitialFlows w0.day flows) = .ok (-1000)
  unfold twrLoop
  rw [htake]
  dsimp only
  have hne : w0.amount ≠ 0 := by omega
  have hnot0 : ¬(w0.amount < 0) := by omega
  have hden : 0 < w0.amount.toNat := by omega
  have hz : round 0 w0.amount.toNat = 0 := by
    simpa using round_exact 0 w0.amount.toNat hden
  simp [hne, hnot0, hlost, twrLoop, hz]

/-- Exact model of `holdings.Share(part, whole, units)`. -/
def shareOf (part whole units : Int) : Option Int :=
  if whole ≤ 0 then none else some (round (part * units) whole.toNat)

/-- **Accuracy of `holdings.Share`.** When `whole > 0`, the returned share is within half a unit
of `part * units / whole`, and `part = whole` yields `units` exactly. -/
theorem shareOf_spec (part whole units : Int) (hw : 0 < whole) :
    ∃ s, shareOf part whole units = some s ∧
      2 * (s * whole - part * units) ≤ whole ∧
      -whole ≤ 2 * (s * whole - part * units) := by
  have hnot : ¬(whole ≤ 0) := by omega
  have hwt : 0 < whole.toNat := by omega
  have hcast : (whole.toNat : Int) = whole := by omega
  refine ⟨round (part * units) whole.toNat, by simp [shareOf, hnot], ?_⟩
  have hacc := round_accurate (part * units) whole.toNat hwt
  rw [hcast] at hacc
  exact hacc

theorem shareOf_whole (whole units : Int) (hw : 0 < whole) :
    shareOf whole whole units = some units := by
  have hnot : ¬(whole ≤ 0) := by omega
  have hwt : 0 < whole.toNat := by omega
  have hcast : (whole.toNat : Int) = whole := by omega
  unfold shareOf
  simp only [hnot, ↓reduceIte, Option.some.injEq]
  rw [Int.mul_comm, ← hcast]
  exact round_exact units whole.toNat hwt

/-- **Investments page period return identity (`kernel/investments` `result.go`).**
`paid = start + in - out`, `earned = now - paid`, `prices = earned - income + fees`
always satisfies `start + in - out + income + prices - fees = now` to the cent. -/
theorem investments_result_conserves (start inAmt outAmt incomeAmt feesAmt nowAmt : Int) :
    let paid := start + inAmt - outAmt
    let earned := nowAmt - paid
    let prices := earned - incomeAmt + feesAmt
    start + inAmt - outAmt + incomeAmt + prices - feesAmt = nowAmt ∧
    earned = incomeAmt + prices - feesAmt := by
  dsimp only; omega

/-! ### 2. Money-weighted return (`holdings.MoneyWeighted`) — exact polynomial and rational bounds

`holdings.MoneyWeighted` solves
  `short(g) = start * g + ∑_{start < d_i ≤ end} flow_i * g^{(end - d_i)/span} - end = 0`
using `float64` (`math.Pow`, geometric search by `1.02` for 700 steps, 100 bisection steps, and
`math.Round`).

What is exact vs what is not:
- Exact: setting `x = g^{1/span}` turns `short(x^span) = 0` into the exact integer-coefficient
  polynomial `mwrPoly(p, q) = 0` with `x = p / q`. At `g = 1` (`p = q = 1`), `mwrPoly(1, 1)` is
  exact (`start + ∑ flows - end`), and by Abel summation by parts, paid-in money with non-negative
  running capital has `g = 1` (0.0%) as its unique positive root even with withdrawals and
  sell-all/buy-back. For non-negative pre-end flows, `mwrPoly` is strictly increasing, refuses
  `end ≤ endDayFlows`, and exact rational bisection bounds the root `g* = (x*)^span` and its
  tenths-of-percent return to an exact integer bracket `[loTenths, hiTenths]`.
- Not exact in Go: `MoneyWeighted` evaluates `short` in `float64` (exact for integers up to `2^53`,
  approximate `math.Pow` and `float64` division for fractional exponents, and geometric bracket
  limited to `[1.02^{-700}, 1.02^{700}]`).
-/

/-- Active flows for `MoneyWeighted`: those with `startDay < f.day ≤ endDay`, stored as
`(remainingDays, amount)` where `remainingDays = (endDay - f.day).toNat`. -/
def activeFlows (startDay endDay : Int) (flows : List FlowPt) : List (Nat × Int) :=
  (flows.filter fun f => decide (startDay < f.day) && decide (f.day ≤ endDay)).map fun f =>
    ((endDay - f.day).toNat, f.amount)

/-- Exact integer-cleared polynomial `q^span * short((p / q)^span)` for `x = p / q > 0`. -/
def mwrPoly (span : Nat) (start end_ : Int) (flows : List (Nat × Int)) (p q : Nat) : Int :=
  start * ((p ^ span : Nat) : Int) +
    (flows.map fun f => f.2 * ((p ^ f.1 * q ^ (span - f.1) : Nat) : Int)).sum -
    end_ * ((q ^ span : Nat) : Int)

/-- **Flows on or before `startDay`, or strictly after `endDay`, are ignored by `MoneyWeighted`.** -/
theorem mwr_inactive_flow_ignored (startDay endDay : Int) (f : FlowPt) (flows : List FlowPt)
    (hout : f.day ≤ startDay ∨ endDay < f.day) :
    activeFlows startDay endDay (f :: flows) = activeFlows startDay endDay flows := by
  unfold activeFlows
  have hf : (decide (startDay < f.day) && decide (f.day ≤ endDay)) = false := by
    rcases hout with h | h
    · have : ¬(startDay < f.day) := by omega
      simp [this]
    · have : ¬(f.day ≤ endDay) := by omega
      simp [this]
  simp [hf]

/-- **Two flows on the same day coalesce identically in `mwrPoly`.** -/
theorem mwrPoly_same_day_coalesce (span : Nat) (start end_ : Int) (d : Nat) (a b : Int)
    (rest : List (Nat × Int)) (p q : Nat) :
    mwrPoly span start end_ ((d, a) :: (d, b) :: rest) p q =
      mwrPoly span start end_ ((d, a + b) :: rest) p q := by
  unfold mwrPoly
  simp only [List.map_cons, List.sum_cons, Int.add_mul]
  omega

/-- **At `g = 1` (`p = q = 1`), `mwrPoly` is exact: `start + sum(flows) - end`.** -/
theorem mwrPoly_at_one (span : Nat) (start end_ : Int) (flows : List (Nat × Int)) :
    mwrPoly span start end_ flows 1 1 = start + (flows.map Prod.snd).sum - end_ := by
  unfold mwrPoly
  have hsum : (flows.map fun f => f.2 * ((1 ^ f.1 * 1 ^ (span - f.1) : Nat) : Int)).sum =
      (flows.map Prod.snd).sum := by
    induction flows with
    | nil => rfl
    | cons _ _ ih => simp only [List.map_cons, List.sum_cons, ih]; simp
  rw [hsum]
  simp

/-- **Money paid in has `g = 1` (0.0% return) as an exact root.** -/
theorem mwr_paid_in_root_at_one (span : Nat) (start : Int) (flows : List (Nat × Int)) :
    mwrPoly span start (start + (flows.map Prod.snd).sum) flows 1 1 = 0 := by
  rw [mwrPoly_at_one]; omega

/-- Abel summation-by-parts form of `mwrPoly` over chronologically ordered flows (`prevD ≥ d_1 ≥ ... ≥ 0`),
tracking running paid-in capital `cap`. -/
def abelSum (span : Nat) (cap : Int) (prevD : Nat) : List (Nat × Int) → Nat → Nat → Int
  | [], p, q =>
    cap * (((p ^ prevD * q ^ (span - prevD) : Nat) : Int) - ((q ^ span : Nat) : Int))
  | (d, a) :: rest, p, q =>
    cap * (((p ^ prevD * q ^ (span - prevD) : Nat) : Int) - ((p ^ d * q ^ (span - d) : Nat) : Int)) +
      abelSum span (cap + a) d rest p q

private theorem abel_identity_aux (span : Nat) (end_ : Int) (p q : Nat) :
    ∀ (cap : Int) (prevD : Nat) (flows : List (Nat × Int)),
      cap * ((p ^ prevD * q ^ (span - prevD) : Nat) : Int) +
        (flows.map fun f => f.2 * ((p ^ f.1 * q ^ (span - f.1) : Nat) : Int)).sum -
        end_ * ((q ^ span : Nat) : Int) =
      (cap + (flows.map Prod.snd).sum - end_) * ((q ^ span : Nat) : Int) +
        abelSum span cap prevD flows p q := by
  intro cap prevD flows
  induction flows generalizing cap prevD with
  | nil =>
    simp only [abelSum, List.map_nil, List.sum_nil, Int.add_zero]
    rw [Int.sub_mul, Int.mul_sub]
    omega
  | cons f rest ih =>
    rcases f with ⟨d, a⟩
    have hsub := ih (cap + a) d
    simp only [abelSum, List.map_cons, List.sum_cons] at hsub ⊢
    have h1 : (cap + a) * ((p ^ d * q ^ (span - d) : Nat) : Int) =
        cap * ((p ^ d * q ^ (span - d) : Nat) : Int) + a * ((p ^ d * q ^ (span - d) : Nat) : Int) :=
      Int.add_mul ..
    have h2 : cap * (((p ^ prevD * q ^ (span - prevD) : Nat) : Int) - ((p ^ d * q ^ (span - d) : Nat) : Int)) =
        cap * ((p ^ prevD * q ^ (span - prevD) : Nat) : Int) - cap * ((p ^ d * q ^ (span - d) : Nat) : Int) :=
      Int.mul_sub ..
    have hsumEq : cap + (a + (rest.map Prod.snd).sum) - end_ =
        cap + a + (rest.map Prod.snd).sum - end_ := by omega
    rw [hsumEq, h2]
    omega

/-- **Abel's summation-by-parts identity for `mwrPoly`.** -/
theorem mwrPoly_eq_abel (span : Nat) (start end_ : Int) (flows : List (Nat × Int)) (p q : Nat) :
    mwrPoly span start end_ flows p q =
      (start + (flows.map Prod.snd).sum - end_) * ((q ^ span : Nat) : Int) +
        abelSum span start span flows p q := by
  have h := abel_identity_aux span end_ p q start span flows
  simp only [Nat.sub_self, Nat.pow_zero, Nat.mul_one] at h
  exact h

private theorem pow_term_lt_of_lt (span d1 d2 p q : Nat)
    (hd : d1 < d2) (h2 : d2 ≤ span) (hpq : q < p) (hq : 0 < q) :
    p ^ d1 * q ^ (span - d1) < p ^ d2 * q ^ (span - d2) := by
  have hsplit1 : span - d1 = (d2 - d1) + (span - d2) := by omega
  have hsplit2 : d2 = d1 + (d2 - d1) := by omega
  have hpow : q ^ (d2 - d1) < p ^ (d2 - d1) := Nat.pow_lt_pow_left hpq (by omega)
  have hpPos : 0 < p ^ d1 := Nat.pow_pos (by omega)
  have hqPos : 0 < q ^ (span - d2) := Nat.pow_pos hq
  have hmul : p ^ d1 * q ^ (d2 - d1) * q ^ (span - d2) <
      p ^ d1 * p ^ (d2 - d1) * q ^ (span - d2) :=
    Nat.mul_lt_mul_of_pos_right (Nat.mul_lt_mul_of_pos_left hpow hpPos) hqPos
  have heq1 : p ^ d1 * q ^ (span - d1) = p ^ d1 * q ^ (d2 - d1) * q ^ (span - d2) := by
    rw [hsplit1, Nat.pow_add, Nat.mul_assoc]
  have hpd2 : p ^ d2 = p ^ d1 * p ^ (d2 - d1) := by
    conv => lhs; rw [hsplit2, Nat.pow_add]
  have heq2 : p ^ d2 * q ^ (span - d2) = p ^ d1 * p ^ (d2 - d1) * q ^ (span - d2) := by
    rw [hpd2]
  rw [heq1, heq2]
  exact hmul

/-- Predicate: chronologically ordered flows (`prevD ≥ d_1 ≥ ... ≥ 0`), running capital `cap ≥ 0`
on every interval, and `hasPos = true` once some positive-duration interval had strictly positive
capital `cap > 0`. -/
def nonnegCapital (span : Nat) (cap : Int) (prevD : Nat) (hasPos : Bool) : List (Nat × Int) → Prop
  | [] => prevD ≤ span ∧ 0 ≤ cap ∧ (hasPos = true ∨ (0 < cap ∧ 0 < prevD))
  | (d, a) :: rest =>
    prevD ≤ span ∧ d ≤ prevD ∧ 0 ≤ cap ∧
      nonnegCapital span (cap + a) d (hasPos || decide (0 < cap && d < prevD)) rest

private theorem abelSum_sign_aux (span : Nat) (p q : Nat) :
    ∀ (cap : Int) (prevD : Nat) (hasPos : Bool) (flows : List (Nat × Int)),
      nonnegCapital span cap prevD hasPos flows →
      (q < p → 0 < q →
        (hasPos = false → 0 < abelSum span cap prevD flows p q) ∧
        0 ≤ abelSum span cap prevD flows p q) ∧
      (p < q → 0 < p →
        (hasPos = false → abelSum span cap prevD flows p q < 0) ∧
        abelSum span cap prevD flows p q ≤ 0) := by
  intro cap prevD hasPos flows hnc
  induction flows generalizing cap prevD hasPos with
  | nil =>
    obtain ⟨hple, hcap, hpos⟩ := hnc
    unfold abelSum
    constructor
    · intro hpq hq
      have hterm : (q ^ span : Nat) ≤ p ^ prevD * q ^ (span - prevD) := by
        by_cases h0 : prevD = 0
        · subst h0; simp
        · exact Nat.le_of_lt (by simpa using pow_term_lt_of_lt span 0 prevD p q (by omega) hple hpq hq)
      have hnn : 0 ≤ cap * (((p ^ prevD * q ^ (span - prevD) : Nat) : Int) - ((q ^ span : Nat) : Int)) :=
        Int.mul_nonneg hcap (by omega)
      refine ⟨fun hf => ?_, hnn⟩
      rcases hpos with ht | ⟨hcp, hdp⟩
      · rw [hf] at ht; cases ht
      · have hlt := pow_term_lt_of_lt span 0 prevD p q hdp hple hpq hq
        simp only [Nat.pow_zero, Nat.one_mul, Nat.sub_zero] at hlt
        exact Int.mul_pos hcp (by omega)
    · intro hpq hp
      have hterm : p ^ prevD * q ^ (span - prevD) ≤ q ^ span := by
        by_cases h0 : prevD = 0
        · subst h0; simp
        · have hlt := pow_term_lt_of_lt span (span - prevD) span q p (by omega) (Nat.le_refl _) hpq hp
          simp only [Nat.sub_self, Nat.pow_zero, Nat.mul_one] at hlt
          have hsub : span - (span - prevD) = prevD := by omega
          rw [hsub, Nat.mul_comm] at hlt
          exact Nat.le_of_lt hlt
      have hnp : cap * (((p ^ prevD * q ^ (span - prevD) : Nat) : Int) - ((q ^ span : Nat) : Int)) ≤ 0 :=
        Int.mul_nonpos_of_nonneg_of_nonpos hcap (by omega)
      refine ⟨fun hf => ?_, hnp⟩
      rcases hpos with ht | ⟨hcp, hdp⟩
      · rw [hf] at ht; cases ht
      · have hlt := pow_term_lt_of_lt span (span - prevD) span q p (by omega) (Nat.le_refl _) hpq hp
        simp only [Nat.sub_self, Nat.pow_zero, Nat.mul_one] at hlt
        have hsub : span - (span - prevD) = prevD := by omega
        rw [hsub, Nat.mul_comm] at hlt
        exact Int.mul_neg_of_pos_of_neg hcp (by omega)
  | cons f rest ih =>
    rcases f with ⟨d, a⟩
    obtain ⟨hple, hdle, hcap, hrest⟩ := hnc
    have hih := ih (cap + a) d (hasPos || decide (0 < cap && d < prevD)) hrest
    unfold abelSum
    constructor
    · intro hpq hq
      obtain ⟨hstrict, hnonneg⟩ := hih.1 hpq hq
      have hstepNN : 0 ≤ cap * (((p ^ prevD * q ^ (span - prevD) : Nat) : Int) -
          ((p ^ d * q ^ (span - d) : Nat) : Int)) := by
        by_cases heq : d = prevD
        · subst heq; simp
        · have hlt := pow_term_lt_of_lt span d prevD p q (by omega) hple hpq hq
          exact Int.mul_nonneg hcap (by omega)
      refine ⟨fun hf => ?_, by omega⟩
      by_cases hnow : 0 < cap ∧ d < prevD
      · have hlt := pow_term_lt_of_lt span d prevD p q hnow.2 hple hpq hq
        have hdiff : (0 : Int) < ((p ^ prevD * q ^ (span - prevD) : Nat) : Int) -
            ((p ^ d * q ^ (span - d) : Nat) : Int) := by omega
        have hstepPos := Int.mul_pos hnow.1 hdiff
        omega
      · have hflag : (hasPos || decide (0 < cap && d < prevD)) = false := by
          rw [hf]; simp only [Bool.false_or, decide_eq_false_iff_not, Bool.and_eq_true,
            decide_eq_true_eq]; exact hnow
        have hposRest := hstrict hflag
        omega
    · intro hpq hp
      obtain ⟨hstrict, hnonpos⟩ := hih.2 hpq hp
      have hstepNP : cap * (((p ^ prevD * q ^ (span - prevD) : Nat) : Int) -
          ((p ^ d * q ^ (span - d) : Nat) : Int)) ≤ 0 := by
        by_cases heq : d = prevD
        · subst heq; simp
        · have hlt := pow_term_lt_of_lt span (span - prevD) (span - d) q p (by omega) (by omega) hpq hp
          have h1 : span - (span - prevD) = prevD := by omega
          have h2 : span - (span - d) = d := by omega
          rw [h1, h2, Nat.mul_comm (q ^ (span - prevD)), Nat.mul_comm (q ^ (span - d))] at hlt
          exact Int.mul_nonpos_of_nonneg_of_nonpos hcap (by omega)
      refine ⟨fun hf => ?_, by omega⟩
      by_cases hnow : 0 < cap ∧ d < prevD
      · have hlt := pow_term_lt_of_lt span (span - prevD) (span - d) q p (by omega) (by omega) hpq hp
        have h1 : span - (span - prevD) = prevD := by omega
        have h2 : span - (span - d) = d := by omega
        rw [h1, h2, Nat.mul_comm (q ^ (span - prevD)), Nat.mul_comm (q ^ (span - d))] at hlt
        have hdiff : ((p ^ prevD * q ^ (span - prevD) : Nat) : Int) -
            ((p ^ d * q ^ (span - d) : Nat) : Int) < 0 := by omega
        have hstepNeg := Int.mul_neg_of_pos_of_neg hnow.1 hdiff
        omega
      · have hflag : (hasPos || decide (0 < cap && d < prevD)) = false := by
          rw [hf]; simp only [Bool.false_or, decide_eq_false_iff_not, Bool.and_eq_true,
            decide_eq_true_eq]; exact hnow
        have hnegRest := hstrict hflag
        omega

/-- **Money paid in is never shown as growth (`MoneyWeighted`, unique positive root at `g = 1`).**
Whenever `end = start + sum(active flows)` and the running paid-in capital stays non-negative and
positive on at least one interval (covering arbitrary deposits, withdrawals, zero balance in
between, and selling everything and buying back again):
1. `mwrPoly ... 1 1 = 0` (exact 0.0% root);
2. `mwrPoly ... p q > 0` for EVERY `p > q > 0` (in particular `short(1.02) > 0`, so `around`
   takes the `(1, 1, true)` branch and returns `0`);
3. `mwrPoly ... p q < 0` for EVERY `0 < p < q`.
Hence `g = 1` (0.0% return) is the unique positive root. -/
theorem mwr_paid_in_unique_root (span : Nat) (start : Int) (flows : List (Nat × Int))
    (hnc : nonnegCapital span start span false flows) :
    let end_ := start + (flows.map Prod.snd).sum
    mwrPoly span start end_ flows 1 1 = 0 ∧
    (∀ p q : Nat, 0 < q → q < p → 0 < mwrPoly span start end_ flows p q) ∧
    (∀ p q : Nat, 0 < p → p < q → mwrPoly span start end_ flows p q < 0) := by
  refine ⟨mwr_paid_in_root_at_one span start flows, ?_, ?_⟩
  · intro p q hq hpq
    rw [mwrPoly_eq_abel]
    have h0 : start + (flows.map Prod.snd).sum - (start + (flows.map Prod.snd).sum) = 0 := by omega
    rw [h0, Int.zero_mul, Int.zero_add]
    exact ((abelSum_sign_aux span p q start span false flows hnc).1 hpq hq).1 rfl
  · intro p q hp hpq
    rw [mwrPoly_eq_abel]
    have h0 : start + (flows.map Prod.snd).sum - (start + (flows.map Prod.snd).sum) = 0 := by omega
    rw [h0, Int.zero_mul, Int.zero_add]
    exact ((abelSum_sign_aux span p q start span false flows hnc).2 hpq hp).1 rfl

/-- Sum of flows landing on `end.day` (`remDays = 0`). -/
def endDayFlowSum (flows : List (Nat × Int)) : Int :=
  (flows.map fun f => if f.1 = 0 then f.2 else 0).sum

/-- **No positive root exists when `end ≤ endDayFlowSum` (for non-negative pre-end flows).**
Covers both "all lost" (`end = 0`) and "payment on the last day larger than the worth"
(`end < endDayFlowSum`): `mwrPoly > 0` for all `p, q > 0`, so `MoneyWeighted` must refuse. -/
theorem mwr_no_positive_root_when_end_le_end_flows (span : Nat) (start end_ : Int)
    (flows : List (Nat × Int))
    (hstart : 0 ≤ start)
    (hflows : ∀ f ∈ flows, f.1 ≤ span ∧ (0 < f.1 → 0 ≤ f.2))
    (hpos : (0 < start ∧ 0 < span) ∨ ∃ f ∈ flows, 0 < f.1 ∧ 0 < f.2)
    (hend : end_ ≤ endDayFlowSum flows)
    (p q : Nat) (hp : 0 < p) (hq : 0 < q) :
    0 < mwrPoly span start end_ flows p q := by
  have hflowSum : ∀ (fs : List (Nat × Int)),
      (∀ f ∈ fs, f.1 ≤ span ∧ (0 < f.1 → 0 ≤ f.2)) →
      endDayFlowSum fs * ((q ^ span : Nat) : Int) ≤
        (fs.map fun f => f.2 * ((p ^ f.1 * q ^ (span - f.1) : Nat) : Int)).sum ∧
      ((∃ f ∈ fs, 0 < f.1 ∧ 0 < f.2) →
        endDayFlowSum fs * ((q ^ span : Nat) : Int) <
          (fs.map fun f => f.2 * ((p ^ f.1 * q ^ (span - f.1) : Nat) : Int)).sum) := by
    intro fs hfs
    induction fs with
    | nil =>
      refine ⟨by simp [endDayFlowSum], fun ⟨_, h, _⟩ => by cases h⟩
    | cons fl rest ih =>
      have hf := hfs fl List.mem_cons_self
      obtain ⟨hle, hlt⟩ := ih (fun x hx => hfs x (List.mem_cons_of_mem _ hx))
      simp only [endDayFlowSum, List.map_cons, List.sum_cons, Int.add_mul] at hle hlt ⊢
      by_cases h0 : fl.1 = 0
      · simp only [h0, ↓reduceIte, Nat.pow_zero, Nat.one_mul, Nat.sub_zero]
        refine ⟨by omega, ?_⟩
        rintro ⟨x, hx, hx1, hx2⟩
        rcases List.mem_cons.mp hx with rfl | hx'
        · omega
        · have := hlt ⟨x, hx', hx1, hx2⟩; omega
      · simp only [h0, ↓reduceIte, Int.zero_mul, Int.zero_add]
        have hfnn : 0 ≤ fl.2 := hf.2 (by omega)
        have htermPos : (0 : Int) < ((p ^ fl.1 * q ^ (span - fl.1) : Nat) : Int) := by
          have : 0 < p ^ fl.1 * q ^ (span - fl.1) := Nat.mul_pos (Nat.pow_pos hp) (Nat.pow_pos hq)
          omega
        have htermNN : 0 ≤ fl.2 * ((p ^ fl.1 * q ^ (span - fl.1) : Nat) : Int) :=
          Int.mul_nonneg hfnn (by omega)
        refine ⟨by omega, ?_⟩
        rintro ⟨x, hx, hx1, hx2⟩
        rcases List.mem_cons.mp hx with rfl | hx'
        · have htermGt : 0 < x.2 * ((p ^ x.1 * q ^ (span - x.1) : Nat) : Int) :=
            Int.mul_pos hx2 htermPos
          omega
        · have := hlt ⟨x, hx', hx1, hx2⟩; omega
  obtain ⟨hge, hgt⟩ := hflowSum flows hflows
  have hqsPos : (0 : Int) < ((q ^ span : Nat) : Int) := by
    have : 0 < q ^ span := Nat.pow_pos hq; omega
  have hpsPos : (0 : Int) < ((p ^ span : Nat) : Int) := by
    have : 0 < p ^ span := Nat.pow_pos hp; omega
  have hendMul : end_ * ((q ^ span : Nat) : Int) ≤ endDayFlowSum flows * ((q ^ span : Nat) : Int) :=
    Int.mul_le_mul_of_nonneg_right hend (by omega)
  unfold mwrPoly
  rcases hpos with ⟨hs, _⟩ | hex
  · have hstartPos : 0 < start * ((p ^ span : Nat) : Int) := Int.mul_pos hs hpsPos
    omega
  · have hstartNN : 0 ≤ start * ((p ^ span : Nat) : Int) := Int.mul_nonneg hstart (by omega)
    have := hgt hex
    omega

/-- **Only an end-day payment (`start = 0`, all flows on `end.day`, `end = endDayFlowSum`) makes
`mwrPoly` identically zero** for every `p, q`, so no unique growth rate exists. -/
theorem mwr_only_end_day_identically_zero (span : Nat) (flows : List (Nat × Int))
    (hall : ∀ f ∈ flows, f.1 = 0) (p q : Nat) :
    mwrPoly span 0 (endDayFlowSum flows) flows p q = 0 := by
  have hsum : (flows.map fun f => f.2 * ((p ^ f.1 * q ^ (span - f.1) : Nat) : Int)).sum =
      endDayFlowSum flows * ((q ^ span : Nat) : Int) := by
    induction flows with
    | nil => simp [endDayFlowSum]
    | cons fl rest ih =>
      have hf := hall fl List.mem_cons_self
      have hrest := ih (fun x hx => hall x (List.mem_cons_of_mem _ hx))
      simp only [endDayFlowSum, List.map_cons, List.sum_cons, hf, ↓reduceIte, Nat.pow_zero,
        Nat.one_mul, Nat.sub_zero, Int.add_mul] at hrest ⊢
      omega
  unfold mwrPoly
  rw [hsum]
  simp

/-- **Strict monotonicity of `mwrPoly` when `start ≥ 0` and all pre-end flows are non-negative.**
For `0 < p1 / q1 < p2 / q2`, `mwrPoly(p1, q1) / q1^span < mwrPoly(p2, q2) / q2^span`. -/
theorem mwrPoly_strict_mono (span : Nat) (start end_ : Int) (flows : List (Nat × Int))
    (hstart : 0 ≤ start)
    (hflows : ∀ f ∈ flows, f.1 ≤ span ∧ (0 < f.1 → 0 ≤ f.2))
    (hpos : (0 < start ∧ 0 < span) ∨ ∃ f ∈ flows, 0 < f.1 ∧ 0 < f.2)
    (p1 q1 p2 q2 : Nat) (hq1 : 0 < q1) (hq2 : 0 < q2)
    (hlt : p1 * q2 < p2 * q1) :
    mwrPoly span start end_ flows p1 q1 * ((q2 ^ span : Nat) : Int) <
      mwrPoly span start end_ flows p2 q2 * ((q1 ^ span : Nat) : Int) := by
  have hterm : ∀ d : Nat, d ≤ span →
      p1 ^ d * q1 ^ (span - d) * q2 ^ span ≤ p2 ^ d * q2 ^ (span - d) * q1 ^ span ∧
      (0 < d → p1 ^ d * q1 ^ (span - d) * q2 ^ span < p2 ^ d * q2 ^ (span - d) * q1 ^ span) := by
    intro d hd
    have hsplit : span = d + (span - d) := by omega
    have hq2split : q2 ^ span = q2 ^ d * q2 ^ (span - d) := by
      conv => lhs; rw [hsplit, Nat.pow_add]
    have hq1split : q1 ^ span = q1 ^ d * q1 ^ (span - d) := by
      conv => lhs; rw [hsplit, Nat.pow_add]
    have h1 : p1 ^ d * q1 ^ (span - d) * q2 ^ span =
        (p1 * q2) ^ d * (q1 ^ (span - d) * q2 ^ (span - d)) := by
      rw [hq2split, Nat.mul_pow]; ac_rfl
    have h2 : p2 ^ d * q2 ^ (span - d) * q1 ^ span =
        (p2 * q1) ^ d * (q1 ^ (span - d) * q2 ^ (span - d)) := by
      rw [hq1split, Nat.mul_pow]; ac_rfl
    rw [h1, h2]
    have hqPos : 0 < q1 ^ (span - d) * q2 ^ (span - d) :=
      Nat.mul_pos (Nat.pow_pos hq1) (Nat.pow_pos hq2)
    refine ⟨Nat.mul_le_mul_right _ (Nat.pow_le_pow_left (Nat.le_of_lt hlt) d), fun hdpos => ?_⟩
    exact Nat.mul_lt_mul_of_pos_right (Nat.pow_lt_pow_left hlt (by omega)) hqPos
  have hflowMono : ∀ (fs : List (Nat × Int)),
      (∀ f ∈ fs, f.1 ≤ span ∧ (0 < f.1 → 0 ≤ f.2)) →
      (fs.map fun f => f.2 * ((p1 ^ f.1 * q1 ^ (span - f.1) : Nat) : Int)).sum * ((q2 ^ span : Nat) : Int) ≤
        (fs.map fun f => f.2 * ((p2 ^ f.1 * q2 ^ (span - f.1) : Nat) : Int)).sum * ((q1 ^ span : Nat) : Int) ∧
      ((∃ f ∈ fs, 0 < f.1 ∧ 0 < f.2) →
        (fs.map fun f => f.2 * ((p1 ^ f.1 * q1 ^ (span - f.1) : Nat) : Int)).sum * ((q2 ^ span : Nat) : Int) <
          (fs.map fun f => f.2 * ((p2 ^ f.1 * q2 ^ (span - f.1) : Nat) : Int)).sum * ((q1 ^ span : Nat) : Int)) := by
    intro fs hfs
    induction fs with
    | nil => refine ⟨by simp, fun ⟨_, h, _⟩ => by cases h⟩
    | cons fl rest ih =>
      have hf := hfs fl List.mem_cons_self
      obtain ⟨hle, hltR⟩ := ih (fun x hx => hfs x (List.mem_cons_of_mem _ hx))
      simp only [List.map_cons, List.sum_cons, Int.add_mul]
      by_cases h0 : fl.1 = 0
      · have heq : fl.2 * ((p1 ^ fl.1 * q1 ^ (span - fl.1) : Nat) : Int) * ((q2 ^ span : Nat) : Int) =
            fl.2 * ((p2 ^ fl.1 * q2 ^ (span - fl.1) : Nat) : Int) * ((q1 ^ span : Nat) : Int) := by
          simp only [h0, Nat.pow_zero, Nat.one_mul, Nat.sub_zero]
          rw [Int.mul_assoc, Int.mul_assoc, Int.mul_comm ((q1 ^ span : Nat) : Int)]
        refine ⟨by omega, ?_⟩
        rintro ⟨x, hx, hx1, hx2⟩
        rcases List.mem_cons.mp hx with rfl | hx'
        · omega
        · have := hltR ⟨x, hx', hx1, hx2⟩; omega
      · have hfnn : 0 ≤ fl.2 := hf.2 (by omega)
        obtain ⟨htle, htlt⟩ := hterm fl.1 hf.1
        have hltD := htlt (by omega)
        have hstepLE : fl.2 * ((p1 ^ fl.1 * q1 ^ (span - fl.1) : Nat) : Int) * ((q2 ^ span : Nat) : Int) ≤
            fl.2 * ((p2 ^ fl.1 * q2 ^ (span - fl.1) : Nat) : Int) * ((q1 ^ span : Nat) : Int) := by
          rw [Int.mul_assoc, Int.mul_assoc, ← Int.natCast_mul, ← Int.natCast_mul]
          exact Int.mul_le_mul_of_nonneg_left (by omega) hfnn
        refine ⟨by omega, ?_⟩
        rintro ⟨x, hx, hx1, hx2⟩
        rcases List.mem_cons.mp hx with rfl | hx'
        · have hstepLT : x.2 * ((p1 ^ x.1 * q1 ^ (span - x.1) : Nat) : Int) * ((q2 ^ span : Nat) : Int) <
              x.2 * ((p2 ^ x.1 * q2 ^ (span - x.1) : Nat) : Int) * ((q1 ^ span : Nat) : Int) := by
            rw [Int.mul_assoc, Int.mul_assoc, ← Int.natCast_mul, ← Int.natCast_mul]
            exact Int.mul_lt_mul_of_pos_left (by omega) hx2
          omega
        · have := hltR ⟨x, hx', hx1, hx2⟩; omega
  obtain ⟨hfle, hflt⟩ := hflowMono flows hflows
  obtain ⟨hsle, hslt⟩ := hterm span (Nat.le_refl span)
  simp only [Nat.sub_self, Nat.pow_zero, Nat.mul_one] at hsle hslt
  have hstartLE : start * ((p1 ^ span : Nat) : Int) * ((q2 ^ span : Nat) : Int) ≤
      start * ((p2 ^ span : Nat) : Int) * ((q1 ^ span : Nat) : Int) := by
    rw [Int.mul_assoc, Int.mul_assoc, ← Int.natCast_mul, ← Int.natCast_mul]
    exact Int.mul_le_mul_of_nonneg_left (by omega) hstart
  have hendEq : end_ * ((q1 ^ span : Nat) : Int) * ((q2 ^ span : Nat) : Int) =
      end_ * ((q2 ^ span : Nat) : Int) * ((q1 ^ span : Nat) : Int) := by
    rw [Int.mul_assoc, Int.mul_assoc, Int.mul_comm ((q1 ^ span : Nat) : Int)]
  unfold mwrPoly
  rw [Int.sub_mul, Int.sub_mul, Int.add_mul, Int.add_mul]
  rcases hpos with ⟨hsp, hspan⟩ | hex
  · have hstartLT : start * ((p1 ^ span : Nat) : Int) * ((q2 ^ span : Nat) : Int) <
        start * ((p2 ^ span : Nat) : Int) * ((q1 ^ span : Nat) : Int) := by
      rw [Int.mul_assoc, Int.mul_assoc, ← Int.natCast_mul, ← Int.natCast_mul]
      have hslt' := hslt hspan
      exact Int.mul_lt_mul_of_pos_left (by omega) hsp
    omega
  · have := hflt hex
    omega

/-- Exact rational bisection on `mwrPoly` over fixed denominator `q`, stepping `steps` times from
`[lo, hi]` with `lo ≤ hi`. -/
def mwrBisect (span : Nat) (start end_ : Int) (flows : List (Nat × Int)) (q : Nat) :
    Nat → Nat → Nat → Nat × Nat
  | 0, lo, hi => (lo, hi)
  | steps + 1, lo, hi =>
    let mid := (lo + hi) / 2
    if mwrPoly span start end_ flows mid q ≤ 0 then
      mwrBisect span start end_ flows q steps mid hi
    else
      mwrBisect span start end_ flows q steps lo mid

/-- **Exact rational bisection preserves the root bracket** `mwrPoly(lo, q) ≤ 0 ≤ mwrPoly(hi, q)`
and contracts the width to `(hi - lo) ≤ (hi₀ - lo₀) / 2^steps + 1`. -/
theorem mwrBisect_preserves_bracket (span : Nat) (start end_ : Int) (flows : List (Nat × Int))
    (q steps : Nat) :
    ∀ lo hi : Nat, lo ≤ hi →
      mwrPoly span start end_ flows lo q ≤ 0 →
      0 ≤ mwrPoly span start end_ flows hi q →
      let res := mwrBisect span start end_ flows q steps lo hi
      lo ≤ res.1 ∧ res.1 ≤ res.2 ∧ res.2 ≤ hi ∧
      mwrPoly span start end_ flows res.1 q ≤ 0 ∧
      0 ≤ mwrPoly span start end_ flows res.2 q ∧
      (res.2 - res.1) * 2 ^ steps ≤ hi - lo + 2 ^ steps - 1 := by
  induction steps with
  | zero =>
    intro lo hi hle hlo hhi
    simp only [mwrBisect, Nat.pow_zero, Nat.mul_one]
    exact ⟨Nat.le_refl _, hle, Nat.le_refl _, hlo, hhi, by omega⟩
  | succ k ih =>
    intro lo hi hle hlo hhi
    unfold mwrBisect
    dsimp only
    have hpow : 2 ^ (k + 1) = 2 * 2 ^ k := by rw [Nat.pow_succ]; omega
    have hpowPos : 1 ≤ 2 ^ k := Nat.one_le_pow k 2 (by decide)
    by_cases hmid : mwrPoly span start end_ flows ((lo + hi) / 2) q ≤ 0
    · rw [ite_eq_left hmid]
      obtain ⟨h1, h2, h3, h4, h5, h6⟩ := ih ((lo + hi) / 2) hi (by omega) hmid hhi
      refine ⟨by omega, h2, h3, h4, h5, ?_⟩
      let r := mwrBisect span start end_ flows q k ((lo + hi) / 2) hi
      have h6' : (r.2 - r.1) * 2 ^ k ≤ hi - (lo + hi) / 2 + 2 ^ k - 1 := h6
      have hmul2 : (r.2 - r.1) * (2 * 2 ^ k) = 2 * ((r.2 - r.1) * 2 ^ k) := by ac_rfl
      rw [hpow]
      change (r.2 - r.1) * (2 * 2 ^ k) ≤ _
      rw [hmul2]
      omega
    · rw [ite_eq_right hmid]
      obtain ⟨h1, h2, h3, h4, h5, h6⟩ := ih lo ((lo + hi) / 2) (by omega) hlo (by omega)
      refine ⟨h1, h2, by omega, h4, h5, ?_⟩
      let r := mwrBisect span start end_ flows q k lo ((lo + hi) / 2)
      have h6' : (r.2 - r.1) * 2 ^ k ≤ (lo + hi) / 2 - lo + 2 ^ k - 1 := h6
      have hmul2 : (r.2 - r.1) * (2 * 2 ^ k) = 2 * ((r.2 - r.1) * 2 ^ k) := by ac_rfl
      rw [hpow]
      change (r.2 - r.1) * (2 * 2 ^ k) ≤ _
      rw [hmul2]
      omega

/-- Exact tenths-of-percent return for growth factor `(p / q)^span`, rounded half away from zero. -/
def tenthsOfPower (span p q : Nat) : Int :=
  round (((p ^ span * 1000 : Nat) : Int)) (q ^ span) - 1000

/-- **Bracket monotonicity for tenths-of-percent return.** Whenever `lo ≤ hi`,
`tenthsOfPower span lo q ≤ tenthsOfPower span hi q`. -/
theorem tenthsOfPower_mono (span q lo hi : Nat) (h : lo ≤ hi) :
    tenthsOfPower span lo q ≤ tenthsOfPower span hi q := by
  unfold tenthsOfPower
  have hpow : lo ^ span ≤ hi ^ span := Nat.pow_le_pow_left h span
  have hmul : (((lo ^ span * 1000 : Nat) : Int)) ≤ (((hi ^ span * 1000 : Nat) : Int)) := by
    have := Nat.mul_le_mul_right 1000 hpow; omega
  have hr := round_mono (q ^ span) hmul
  omega

/-- Exact cases of `holdings.Yearly` (under 365 days refused, `< -1000` refused,
`365 days .. 1 calendar year` identity, `growth = 0` stays `0`, `growth = -1000` stays `-1000`). -/
def yearlyExact (growth : Int) (days : Nat) (withinOneYear : Bool) : Option Int :=
  if days < 365 || growth < -1000 then none
  else if withinOneYear then some growth
  else if growth = 0 then some 0
  else if growth = -1000 then some (-1000)
  else none

/-- **Zero growth stays zero when annualized, and less than 365 days is always refused.** -/
theorem yearlyExact_laws (growth : Int) (days : Nat) (withinOneYear : Bool) :
    (days < 365 → yearlyExact growth days withinOneYear = none) ∧
    (growth < -1000 → yearlyExact growth days withinOneYear = none) ∧
    (365 ≤ days → yearlyExact 0 days withinOneYear = some 0) ∧
    (365 ≤ days → yearlyExact (-1000) days withinOneYear = some (-1000)) := by
  refine ⟨?_, ?_, ?_, ?_⟩
  · intro h; unfold yearlyExact; simp [h]
  · intro h; unfold yearlyExact; simp [h]
  · intro h; unfold yearlyExact
    have h1 : ¬(days < 365) := by omega
    cases withinOneYear <;> simp [h1]
  · intro h; unfold yearlyExact
    have h1 : ¬(days < 365) := by omega
    cases withinOneYear <;> simp [h1]

/-! ### 3. Mix distance & direction (`holdings.Mix`, `kernel/investments` `divide`)

Extends `CashFlux.Investments` (`percents`, `moves`, `offs`, `off_accurate`,
`off_move_same_direction`) with `holdings.Mix`'s negative/zero refusals and no-targets handling.
-/

/-- Result of `holdings.Mix(values, targets)`. -/
structure MixPart where
  value : Nat
  percent : Nat
  off : Int
  move : Int
  deriving DecidableEq, Repr

/-- Exact model of `holdings.Mix(values, targets)` (when `targets` is empty or has positive sum). -/
def mixChecked (values : List Int) (targets : List Nat) : Option (List MixPart) :=
  if values.any (fun v => decide (v < 0)) then none
  else
    let nats := values.map Int.toNat
    if nats.sum = 0 then none
    else
      let pcts := CashFlux.Investments.percents nats
      if targets.length ≠ nats.length then
        some (List.zipWith (fun v p => ⟨v, p, 0, 0⟩) nats pcts)
      else
        let mvs := CashFlux.Investments.moves nats targets
        let ofs := CashFlux.Investments.offs nats targets
        some (List.zipWith (fun (vp : Nat × Nat) (om : Int × Int) => ⟨vp.1, vp.2, om.1, om.2⟩)
          (nats.zip pcts) (ofs.zip mvs))

/-- **A negative value or zero total is refused by `holdings.Mix`.** -/
theorem mixChecked_refuses (values : List Int) (targets : List Nat)
    (hbad : (∃ v ∈ values, v < 0) ∨ (values.map Int.toNat).sum = 0) :
    mixChecked values targets = none := by
  unfold mixChecked
  rcases hbad with ⟨v, hv, hlt⟩ | hzero
  · have hany : values.any (fun x => decide (x < 0)) = true :=
      List.any_eq_true.mpr ⟨v, hv, decide_eq_true hlt⟩
    simp [hany]
  · by_cases hany : values.any (fun x => decide (x < 0)) = true
    · simp [hany]
    · simp [hany, hzero]

/-- **Valid `holdings.Mix` percentages add up to 100, moves add up to 0, and `Off` and `Move`
never disagree in direction (R7-specialist-16-2).** -/
theorem mixChecked_properties (values : List Nat) (targets : List Nat)
    (hw : 0 < values.sum) (ht : 0 < targets.sum) (hlen : targets.length = values.length) :
    (CashFlux.Investments.percents values).sum = 100 ∧
    (CashFlux.Investments.moves values targets).sum = 0 ∧
    ∀ (i v t : Nat), values[i]? = some v → targets[i]? = some t →
      ∃ o m, (CashFlux.Investments.offs values targets)[i]? = some o ∧
        (CashFlux.Investments.moves values targets)[i]? = some m ∧ 0 ≤ o * m :=
  ⟨CashFlux.Investments.percents_total values hw,
   CashFlux.Investments.moves_total values targets ht hlen,
   fun i v t hv hti => CashFlux.Investments.off_move_same_direction values targets hw ht i v t hv hti⟩

/-! ### 4. Next milestone projection (`balancesheet.projectNext`, `nextRoundAbove`, `decadeOf`, `Shares`) -/

/-- Largest power of 10 not exceeding `n` (with bounded recursion sufficient for all 64-bit integers).
Matches `decadeOf` in `internal/balancesheet/balancesheet.go:478`. -/
def decadeStep (figure : Nat) : Nat → Nat → Nat
  | 0, decade => decade
  | fuel + 1, decade =>
    if figure / decade ≥ 10 then decadeStep figure fuel (decade * 10)
    else decade

def decadeOf (figure : Nat) : Nat := decadeStep figure 20 1

private theorem decadeStep_range (figure fuel decade : Nat)
    (hd : 0 < decade) (hle : decade ≤ figure) (hfuel : figure < decade * 10 ^ (fuel + 1)) :
    decadeStep figure fuel decade ≤ figure ∧
    figure < 10 * decadeStep figure fuel decade ∧
    decade ≤ decadeStep figure fuel decade := by
  induction fuel generalizing decade with
  | zero =>
    unfold decadeStep
    have h10 : decade * 10 ^ (0 + 1) = 10 * decade := by
      rw [Nat.zero_add, Nat.pow_one, Nat.mul_comm]
    exact ⟨hle, by omega, Nat.le_refl _⟩
  | succ k ih =>
    unfold decadeStep
    by_cases hge : figure / decade ≥ 10
    · rw [ite_eq_left hge]
      have hd10 : 0 < decade * 10 := by omega
      have hle10 : decade * 10 ≤ figure := by
        have hdm := Nat.div_mul_le_self figure decade
        have h10 := Nat.mul_le_mul_right decade hge
        omega
      have hpow : decade * 10 * 10 ^ (k + 1) = decade * 10 ^ (k + 1 + 1) := by
        rw [Nat.pow_succ 10 (k + 1)]; ac_rfl
      obtain ⟨h1, h2, h3⟩ := ih (decade * 10) hd10 hle10 (by rw [hpow]; exact hfuel)
      exact ⟨h1, h2, by omega⟩
    · rw [ite_eq_right hge]
      have hlt : figure < 10 * decade := by
        have hdm := Nat.div_add_mod figure decade
        have hmod := Nat.mod_lt figure hd
        have h9 : figure / decade ≤ 9 := by omega
        have hmul := Nat.mul_le_mul_right decade h9
        have hcomm : decade * (figure / decade) = figure / decade * decade := Nat.mul_comm ..
        omega
      exact ⟨hle, hlt, Nat.le_refl _⟩

/-- **For every positive 64-bit figure (`1 ≤ figure < 10^20`), `decadeOf figure` is positive,
at most `figure`, and strictly above `figure / 10`.** -/
theorem decadeOf_bounds (figure : Nat) (hpos : 0 < figure) (h64 : figure < 10 ^ 20) :
    decadeOf figure ≤ figure ∧ figure < 10 * decadeOf figure ∧ 1 ≤ decadeOf figure := by
  unfold decadeOf
  have hlt : figure < 1 * 10 ^ (20 + 1) := by
    have : 10 ^ 20 ≤ 1 * 10 ^ (20 + 1) := by decide
    omega
  exact decadeStep_range figure 20 1 (by decide) hpos hlt

theorem decadeOf_ge_ten (figure : Nat) (h10 : 10 ≤ figure) (h64 : figure < 10 ^ 20) :
    10 ≤ decadeOf figure := by
  unfold decadeOf
  unfold decadeStep
  have hge : figure / 1 ≥ 10 := by omega
  rw [ite_eq_left hge]
  have hlt : figure < 1 * 10 * 10 ^ (19 + 1) := by
    have : 10 ^ 20 ≤ 1 * 10 * 10 ^ (19 + 1) := by decide
    omega
  exact (decadeStep_range figure 19 (1 * 10) (by decide) (by omega) hlt).2.2

/-- Exact model of `nextRoundAbove` (`internal/balancesheet/balancesheet.go:1032`).
`maxInt64 = 9223372036854775807` matches Go's `money.Mul` overflow check. -/
def maxInt64 : Nat := 9223372036854775807

def nextRoundAbove (now : Int) : Int :=
  if now ≤ 0 then 0
  else
    let n := now.toNat
    let step := decadeOf n / 2
    if step = 0 then 0
    else
      let nxt := (n / step + 1) * step
      if maxInt64 < nxt then 0 else (nxt : Int)

/-- **For `10 ≤ now < 10^20` (within int64 without overflow), `nextRoundAbove now` is strictly
above `now` and at most half of `now` ahead.** -/
theorem nextRoundAbove_above_and_bounded (now : Nat)
    (h10 : 10 ≤ now) (h64 : now < 10 ^ 20)
    (hfit : (now / (decadeOf now / 2) + 1) * (decadeOf now / 2) ≤ maxInt64) :
    let target := nextRoundAbove (now : Int)
    (now : Int) < target ∧ target - (now : Int) ≤ (now / 2 : Nat) := by
  obtain ⟨hd1, _, _⟩ := decadeOf_bounds now (by omega) h64
  have hdec10 : 10 ≤ decadeOf now := decadeOf_ge_ten now h10 h64
  have hstepPos : 0 < decadeOf now / 2 := by omega
  have hnotPos : ¬((now : Int) ≤ 0) := by omega
  have hstepNe : decadeOf now / 2 ≠ 0 := by omega
  have hnotOver : ¬(maxInt64 < (now / (decadeOf now / 2) + 1) * (decadeOf now / 2)) := by omega
  unfold nextRoundAbove
  simp only [hnotPos, ↓reduceIte, Int.toNat_natCast, hstepNe, hnotOver]
  have hdm := Nat.div_add_mod now (decadeOf now / 2)
  have hmod := Nat.mod_lt now hstepPos
  have hstepLe : decadeOf now / 2 ≤ now / 2 := Nat.div_le_div_right hd1
  have hexp : (now / (decadeOf now / 2) + 1) * (decadeOf now / 2) =
      now / (decadeOf now / 2) * (decadeOf now / 2) + decadeOf now / 2 := by
    rw [Nat.add_mul, Nat.one_mul]
  rw [hexp]
  have hmulComm : now / (decadeOf now / 2) * (decadeOf now / 2) =
      (decadeOf now / 2) * (now / (decadeOf now / 2)) := Nat.mul_comm ..
  constructor <;> omega

/-- Exact ceiling division `ceil(a / b)` for `0 < b` (`money.CeilDiv` for positive inputs). -/
def ceilDivNat (a b : Nat) : Nat := (a + b - 1) / b

/-- **`ceilDivNat a b` is the smallest natural number `m` such that `a ≤ m * b`.** -/
theorem ceilDivNat_first (a b : Nat) (ha : 0 < a) (hb : 0 < b) :
    let m := ceilDivNat a b
    1 ≤ m ∧
    a ≤ m * b ∧
    (m - 1) * b < a ∧
    ∀ k : Nat, m ≤ k ↔ a ≤ k * b := by
  unfold ceilDivNat
  have hdm := Nat.div_add_mod (a + b - 1) b
  have hmod := Nat.mod_lt (a + b - 1) hb
  have hm1 : 1 ≤ (a + b - 1) / b := by
    have : b ≤ a + b - 1 := by omega
    have hdiv := Nat.div_le_div_right (c := b) this
    rwa [Nat.div_self hb] at hdiv
  have hcomm : b * ((a + b - 1) / b) = (a + b - 1) / b * b := Nat.mul_comm ..
  have hreach : a ≤ (a + b - 1) / b * b := by omega
  have hprev : ((a + b - 1) / b - 1) * b < a := by
    rw [Nat.sub_mul, Nat.one_mul]; omega
  refine ⟨hm1, hreach, hprev, fun k => ⟨?_, ?_⟩⟩
  · intro hmk
    have := Nat.mul_le_mul_right b hmk
    omega
  · intro hak
    by_cases hle : (a + b - 1) / b ≤ k
    · exact hle
    · exfalso
      have hk : k ≤ (a + b - 1) / b - 1 := by omega
      have := Nat.mul_le_mul_right b hk
      omega

/-- One dated net-worth point `(monthIndex, day, netMinor)` where `monthIndex = year * 12 + (month - 1)` and
`day` counts the days since a fixed one. -/
structure NetPt where
  monthIdx : Nat
  day : Nat
  net : Int
  deriving DecidableEq, Repr

/-- Result of `balancesheet.projectNext`. -/
structure PaceNext where
  valueMinor : Int
  months : Nat
  ok : Bool
  stalled : Bool
  perMonth : Int
  lookbackMonths : Nat
  deriving DecidableEq, Repr

def paceRecentMonths : Nat := 12
def paceMaxProjection : Nat := 60

private def findFromRev (lastMonth : Nat) (best : NetPt) : List NetPt → NetPt
  | [] => best
  | p :: rest =>
    if lastMonth - p.monthIdx ≤ paceRecentMonths then findFromRev lastMonth p rest
    else best

/-- What a change over some days comes to in a month, of which twelve are 365 days. The first and the last
month of a history are seldom whole, so days are counted and not the names of months. -/
def paceOf (gained : Int) (days : Nat) : Int := round (gained * 365) (12 * days)

/-- How many months those days are, to the nearest one, and twelve at most. -/
def paceSpan (days : Nat) : Nat := min paceRecentMonths (roundNat (12 * days) 365)

/-- The days of the shortest month. A shorter history has no whole month, and says nothing about one. -/
def shortestMonth : Nat := 28

/-- **Whatever says a pace names between one and twelve months.** -/
theorem paceSpan_bounds (days : Nat) (h : ¬(days < shortestMonth)) :
    1 ≤ paceSpan days ∧ paceSpan days ≤ paceRecentMonths := by
  unfold shortestMonth at h
  unfold paceSpan paceRecentMonths roundNat
  omega

/-- A fraction whose two parts are multiplied by the same number is rounded to the same. -/
theorem round_scale (n : Int) (d k : Nat) (hk : 0 < k) : round (n * k) (d * k) = round n d := by
  have h : ∀ m : Nat, roundNat (m * k) (d * k) = roundNat m d := by
    intro m
    unfold roundNat
    rw [show 2 * (m * k) + d * k = (2 * m + d) * k by rw [Nat.add_mul, Nat.mul_assoc],
      show 2 * (d * k) = 2 * d * k by rw [Nat.mul_assoc]]
    exact Nat.mul_div_mul_right _ _ hk
  have hk' : (0 : Int) < k := by omega
  unfold round
  rw [Int.natAbs_mul, Int.natAbs_natCast, h]
  by_cases hn : n < 0
  · rw [ite_eq_left hn, ite_eq_left (Int.mul_neg_of_neg_of_pos hn hk')]
  · rw [ite_eq_right hn, ite_eq_right (by have := Int.mul_nonneg (show (0 : Int) ≤ n by omega) (Int.le_of_lt hk'); omega)]

/-- **Over a year the pace is a twelfth of the change**, rounded once. -/
theorem paceOf_year (gained : Int) : paceOf gained 365 = round gained 12 := by
  unfold paceOf
  exact round_scale gained 12 365 (by decide)

/-- Exact model of `balancesheet.projectNext` (`internal/balancesheet/balancesheet.go:978`). -/
def projectNext (pts : List NetPt) : PaceNext :=
  match pts.reverse with
  | [] => ⟨0, 0, false, false, 0, 0⟩
  | last :: earlierRev =>
    if last.net ≤ 0 then ⟨0, 0, false, false, 0, 0⟩
    else
      let fromPt := findFromRev last.monthIdx last earlierRev
      let days := last.day - fromPt.day
      if days < shortestMonth then ⟨0, 0, false, false, 0, 0⟩
      else
        let gained := last.net - fromPt.net
        let perMonth := paceOf gained (last.day - fromPt.day)
        if perMonth ≤ 0 then ⟨0, 0, false, true, perMonth, paceSpan (last.day - fromPt.day)⟩
        else
          let target := nextRoundAbove last.net
          if target ≤ 0 then ⟨0, 0, false, false, perMonth, paceSpan (last.day - fromPt.day)⟩
          else
            let away := ceilDivNat (target - last.net).toNat perMonth.toNat
            if paceMaxProjection < away then ⟨0, 0, false, false, perMonth, paceSpan (last.day - fromPt.day)⟩
            else ⟨target, away, true, false, perMonth, paceSpan (last.day - fromPt.day)⟩

private theorem nextRoundAbove_gt_of_pos (now : Int) (hgt0 : 0 < nextRoundAbove now) :
    now < nextRoundAbove now := by
  unfold nextRoundAbove at hgt0 ⊢
  by_cases hnow : now ≤ 0
  · simp [hnow] at hgt0
  simp only [hnow, ↓reduceIte] at hgt0 ⊢
  by_cases hs0 : decadeOf now.toNat / 2 = 0
  · simp [hs0] at hgt0
  simp only [hs0, ↓reduceIte] at hgt0 ⊢
  by_cases hover : maxInt64 < (now.toNat / (decadeOf now.toNat / 2) + 1) * (decadeOf now.toNat / 2)
  · simp [hover] at hgt0
  simp only [hover, ↓reduceIte] at hgt0 ⊢
  have hstepPos : 0 < decadeOf now.toNat / 2 := by omega
  have hdm := Nat.div_add_mod now.toNat (decadeOf now.toNat / 2)
  have hmod := Nat.mod_lt now.toNat hstepPos
  have hcomm : (decadeOf now.toNat / 2) * (now.toNat / (decadeOf now.toNat / 2)) =
      now.toNat / (decadeOf now.toNat / 2) * (decadeOf now.toNat / 2) := Nat.mul_comm ..
  rw [Nat.add_mul, Nat.one_mul]
  omega

/-- **The month named for the next milestone is the exact FIRST month that reaches it.**
Whenever `projectNext pts` returns `ok = true`, `1 ≤ r.months ≤ 60`, `0 < r.perMonth`,
`last.net < r.valueMinor`, month `r.months` reaches `r.valueMinor`, month `r.months - 1` does NOT
reach it, and for every `m : Nat`, `r.months ≤ m ↔ r.valueMinor ≤ last.net + m * r.perMonth`. -/
theorem projectNext_first_month_reaching (pts : List NetPt) (last : NetPt) (earlierRev : List NetPt)
    (hrev : pts.reverse = last :: earlierRev)
    (hok : (projectNext pts).ok = true) :
    let r := projectNext pts
    1 ≤ r.months ∧ r.months ≤ paceMaxProjection ∧
    0 < r.perMonth ∧ last.net < r.valueMinor ∧
    r.valueMinor ≤ last.net + (r.months : Int) * r.perMonth ∧
    last.net + ((r.months - 1 : Nat) : Int) * r.perMonth < r.valueMinor ∧
    ∀ m : Nat, r.months ≤ m ↔ r.valueMinor ≤ last.net + (m : Int) * r.perMonth := by
  unfold projectNext at hok ⊢
  rw [hrev] at hok ⊢
  dsimp only at hok ⊢
  by_cases hnow : last.net ≤ 0
  · simp [hnow] at hok
  simp only [hnow, ↓reduceIte] at hok ⊢
  let fromPt := findFromRev last.monthIdx last earlierRev
  let days := last.day - fromPt.day
  by_cases hm0 : days < shortestMonth
  · simp [fromPt, days, hm0] at hok
  simp only [show ¬(last.day - (findFromRev last.monthIdx last earlierRev).day < shortestMonth) from hm0,
    ↓reduceIte] at hok ⊢
  let perMonth := paceOf (last.net - fromPt.net) (last.day - fromPt.day)
  by_cases hpm : perMonth ≤ 0
  · simp [fromPt, perMonth, hpm] at hok
  simp only [show ¬(paceOf (last.net - (findFromRev last.monthIdx last earlierRev).net)
    (last.day - (findFromRev last.monthIdx last earlierRev).day) ≤ 0) from hpm,
    ↓reduceIte] at hok ⊢
  let target := nextRoundAbove last.net
  by_cases ht0 : target ≤ 0
  · simp [target, ht0] at hok
  simp only [show ¬(nextRoundAbove last.net ≤ 0) from ht0, ↓reduceIte] at hok ⊢
  let away := ceilDivNat (target - last.net).toNat perMonth.toNat
  by_cases hcap : paceMaxProjection < away
  · simp [fromPt, perMonth, target, away, hcap] at hok
  have hcap' : ¬(paceMaxProjection < ceilDivNat (nextRoundAbove last.net - last.net).toNat
      (paceOf (last.net - (findFromRev last.monthIdx last earlierRev).net)
        (last.day - (findFromRev last.monthIdx last earlierRev).day)).toNat) := hcap
  simp only [hcap', ↓reduceIte] at hok ⊢
  have htargetGt : last.net < target := nextRoundAbove_gt_of_pos last.net (by omega)
  have hgapPos : 0 < (target - last.net).toNat := by omega
  have hpmPos : 0 < perMonth.toNat := by omega
  obtain ⟨ha1, hreach, hprev, hiff⟩ := ceilDivNat_first (target - last.net).toNat perMonth.toNat hgapPos hpmPos
  have hgapCast : ((target - last.net).toNat : Int) = target - last.net := by omega
  have hpmCast : (perMonth.toNat : Int) = perMonth := by omega
  have hreach' : (target - last.net).toNat ≤ away * perMonth.toNat := hreach
  have hprev' : (away - 1) * perMonth.toNat < (target - last.net).toNat := hprev
  have hpmPosInt : 0 < perMonth := by omega
  refine ⟨ha1, show away ≤ paceMaxProjection by omega, hpmPosInt, htargetGt, ?_, ?_, ?_⟩
  · have hmul : ((target - last.net).toNat : Int) ≤ ((away * perMonth.toNat : Nat) : Int) := by omega
    rw [hgapCast, Int.natCast_mul, hpmCast] at hmul
    exact (by omega : target ≤ last.net + (away : Int) * perMonth)
  · have hmul : (((away - 1) * perMonth.toNat : Nat) : Int) < ((target - last.net).toNat : Int) := by omega
    rw [hgapCast, Int.natCast_mul, hpmCast] at hmul
    exact (by omega : last.net + ((away - 1 : Nat) : Int) * perMonth < target)
  · intro m
    rw [hiff m]
    constructor
    · intro h
      have hmul : ((target - last.net).toNat : Int) ≤ ((m * perMonth.toNat : Nat) : Int) := by omega
      rw [hgapCast, Int.natCast_mul, hpmCast] at hmul
      exact (by omega : target ≤ last.net + (m : Int) * perMonth)
    · intro h
      have h' : target ≤ last.net + (m : Int) * perMonth := h
      have hmul : ((target - last.net).toNat : Int) ≤ ((m * perMonth.toNat : Nat) : Int) := by
        rw [hgapCast, Int.natCast_mul, hpmCast]; omega
      omega

/-- **None is named when the milestone is never reached (stalled or beyond the 60-month horizon).** -/
theorem projectNext_none_when_never_reached (pts : List NetPt) (last : NetPt) (earlierRev : List NetPt)
    (hrev : pts.reverse = last :: earlierRev) :
    let r := projectNext pts
    (last.net ≤ 0 → r.ok = false) ∧
    (r.stalled = true → r.ok = false ∧ r.perMonth ≤ 0 ∧
      ∀ m : Nat, last.net + (m : Int) * r.perMonth ≤ last.net) ∧
    (0 < last.net → 0 < r.perMonth → 0 < nextRoundAbove last.net →
      last.net + (paceMaxProjection : Int) * r.perMonth < nextRoundAbove last.net →
      r.ok = false) := by
  unfold projectNext
  rw [hrev]
  dsimp only
  refine ⟨fun h => by simp [h], ?_, ?_⟩
  · by_cases hnow : last.net ≤ 0
    · simp [hnow]
    simp only [hnow, ↓reduceIte]
    let fromPt := findFromRev last.monthIdx last earlierRev
    let days := last.day - fromPt.day
    by_cases hm0 : days < shortestMonth
    · simp [fromPt, days, hm0]
    simp only [show ¬(last.day - (findFromRev last.monthIdx last earlierRev).day < shortestMonth) from hm0,
      ↓reduceIte]
    let perMonth := paceOf (last.net - fromPt.net) (last.day - fromPt.day)
    by_cases hpm : perMonth ≤ 0
    · simp only [show paceOf (last.net - (findFromRev last.monthIdx last earlierRev).net)
        (last.day - (findFromRev last.monthIdx last earlierRev).day) ≤ 0 from hpm, ↓reduceIte]
      intro _
      refine ⟨trivial, trivial, fun m => ?_⟩
      have hmle : (m : Int) * perMonth ≤ 0 := Int.mul_nonpos_of_nonneg_of_nonpos (by omega) hpm
      exact (by omega : last.net + (m : Int) * perMonth ≤ last.net)
    · simp only [show ¬(paceOf (last.net - (findFromRev last.monthIdx last earlierRev).net)
        (last.day - (findFromRev last.monthIdx last earlierRev).day) ≤ 0) from hpm, ↓reduceIte]
      split
      · simp
      · split <;> simp
  · intro hnowPos hpmPos htPos htooFar
    have hnow : ¬(last.net ≤ 0) := by omega
    simp only [hnow, ↓reduceIte] at hpmPos htooFar ⊢
    let fromPt := findFromRev last.monthIdx last earlierRev
    let days := last.day - fromPt.day
    by_cases hm0 : days < shortestMonth
    · simp [fromPt, days, hm0]
    simp only [show ¬(last.day - (findFromRev last.monthIdx last earlierRev).day < shortestMonth) from hm0,
      ↓reduceIte] at hpmPos htooFar ⊢
    let perMonth := paceOf (last.net - fromPt.net) (last.day - fromPt.day)
    by_cases hpm : perMonth ≤ 0
    · simp only [show paceOf (last.net - (findFromRev last.monthIdx last earlierRev).net)
        (last.day - (findFromRev last.monthIdx last earlierRev).day) ≤ 0 from hpm, ↓reduceIte] at hpmPos
      exact absurd hpmPos (by exact (by omega : ¬(0 < perMonth)))
    simp only [show ¬(paceOf (last.net - (findFromRev last.monthIdx last earlierRev).net)
      (last.day - (findFromRev last.monthIdx last earlierRev).day) ≤ 0) from hpm, ↓reduceIte] at hpmPos htooFar ⊢
    have htNot : ¬(nextRoundAbove last.net ≤ 0) := by omega
    simp only [htNot, ↓reduceIte] at hpmPos htooFar ⊢
    have hpmEq : (if paceMaxProjection < ceilDivNat (nextRoundAbove last.net - last.net).toNat perMonth.toNat
        then PaceNext.mk 0 0 false false perMonth (paceSpan (last.day - fromPt.day))
        else ⟨nextRoundAbove last.net, ceilDivNat (nextRoundAbove last.net - last.net).toNat perMonth.toNat,
          true, false, perMonth, paceSpan (last.day - fromPt.day)⟩).perMonth = perMonth := by
      split <;> rfl
    change last.net + (paceMaxProjection : Int) * _ < nextRoundAbove last.net at htooFar
    rw [hpmEq] at htooFar
    have hgt : last.net < nextRoundAbove last.net := nextRoundAbove_gt_of_pos last.net htPos
    have hgapPos : 0 < (nextRoundAbove last.net - last.net).toNat := by omega
    have hpmNatPos : 0 < perMonth.toNat := by omega
    obtain ⟨_, _, _, hiff⟩ := ceilDivNat_first (nextRoundAbove last.net - last.net).toNat perMonth.toNat hgapPos hpmNatPos
    have hgt60 : paceMaxProjection < ceilDivNat (nextRoundAbove last.net - last.net).toNat perMonth.toNat := by
      by_cases hle : ceilDivNat (nextRoundAbove last.net - last.net).toNat perMonth.toNat ≤ paceMaxProjection
      · exfalso
        have hreach := (hiff paceMaxProjection).mp hle
        have hmul : ((nextRoundAbove last.net - last.net).toNat : Int) ≤
            ((paceMaxProjection * perMonth.toNat : Nat) : Int) := by omega
        have hgc : ((nextRoundAbove last.net - last.net).toNat : Int) = nextRoundAbove last.net - last.net := by omega
        have hpc : (perMonth.toNat : Int) = perMonth := by omega
        rw [hgc, Int.natCast_mul, hpc] at hmul
        omega
      · omega
    have hgt60' : paceMaxProjection < ceilDivNat (nextRoundAbove last.net - last.net).toNat
        (paceOf (last.net - (findFromRev last.monthIdx last earlierRev).net)
          (last.day - (findFromRev last.monthIdx last earlierRev).day)).toNat := hgt60
    simp [hgt60']

/-- Exact model of `balancesheet.Shares(parts, total)` (`internal/balancesheet/balancesheet.go:510`). -/
def bsShares (parts : List Int) (total : Int) : List Int :=
  if total ≤ 0 then parts.map fun _ => 0
  else if !parts.any (fun p => decide (p < 0)) && parts.sum == total then
    (Allocation.allocate 100 (parts.map Int.toNat)).map Int.ofNat
  else
    parts.map fun p => Int.tdiv (p * 100) total

private theorem map_ofNat_any_neg (l : List Nat) :
    (l.map Int.ofNat).any (fun p => decide (p < 0)) = false := by
  induction l with
  | nil => rfl
  | cons x xs ih =>
    simp only [List.map_cons, List.any_cons, Bool.or_eq_false_iff, decide_eq_false_iff_not]
    exact ⟨by change ¬((x : Int) < 0); omega, ih⟩

private theorem map_ofNat_sum (l : List Nat) : (l.map Int.ofNat).sum = (l.sum : Int) := by
  induction l with
  | nil => rfl
  | cons x xs ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    change (x : Int) + (xs.sum : Int) = ((x + xs.sum : Nat) : Int)
    omega

private theorem map_ofNat_toNat (l : List Nat) : (l.map Int.ofNat).map Int.toNat = l := by
  induction l with
  | nil => rfl
  | cons x xs ih => simp only [List.map_cons, ih]; rfl

/-- **An exhaustive non-negative split in `balancesheet.Shares` sums to exactly 100.** -/
theorem bsShares_exhaustive_sum_100 (parts : List Nat) (hpos : 0 < parts.sum) :
    (bsShares (parts.map Int.ofNat) (parts.sum : Int)).sum = 100 := by
  have hnot : ¬((parts.sum : Int) ≤ 0) := by omega
  unfold bsShares
  simp only [hnot, map_ofNat_any_neg, map_ofNat_sum, beq_self_eq_true, Bool.not_false,
    Bool.and_self, ↓reduceIte, map_ofNat_toNat]
  rw [Allocation.allocate_total 100 parts hpos]
  rfl

/-! ### 5. Account shares (`kernel/accounts` `shares`, `portion`) and multi-currency net worth
(`balancesheet.Series`, `ledger.Convertible`, `kernel/networth`, `kernel/dashboard` `worth`,
`kernel/accounts` `opening`) -/

/-- One side entry passed to `kernel/accounts` `portion` (already sorted: rated descending, then
unrated). `amount` is the converted base-currency amount for rated entries, or native for unrated. -/
structure ShareItem where
  id : Nat
  amount : Nat
  noRate : Bool
  deriving DecidableEq, Repr

/-- Exact model of `kernel/accounts.portion` (`internal/kernel/accounts/shares.go:78`). -/
def portionSide (side : List ShareItem) : List Nat :=
  let weights := (side.filter fun s => !s.noRate).map ShareItem.amount
  if weights.sum = 0 then side.map fun _ => 0
  else
    let pcts := Allocation.allocate 100 weights
    pcts ++ List.replicate (side.length - pcts.length) 0

/-- Predicate: `side` has all rated items before all unrated items (as sorted by `books.shares`). -/
def ratedFirst : List ShareItem → Prop
  | [] => True
  | s :: rest => (s.noRate = true → ∀ x ∈ rest, x.noRate = true) ∧ ratedFirst rest

private theorem filter_rated_length_le (side : List ShareItem) :
    (side.filter fun s => !s.noRate).length ≤ side.length :=
  List.length_filter_le _ _

private theorem allocate_length (amount : Nat) (weights : List Nat) :
    (Allocation.allocate amount weights).length = weights.length := by
  simp [Allocation.allocate, CashFlux.Investments.awards_length, Allocation.floors]

private theorem sum_replicate_zero (n : Nat) : (List.replicate n 0).sum = 0 := by
  induction n with
  | zero => rfl
  | succ k ih => simp [List.replicate_succ, ih]

/-- **Account shares on a side add up to 100** whenever at least one rated account has a positive
base amount; unrated accounts always get 0%, and an all-zero or all-unrated side gets all 0%. -/
theorem portionSide_sum_100 (side : List ShareItem)
    (hpos : 0 < ((side.filter fun s => !s.noRate).map ShareItem.amount).sum) :
    (portionSide side).sum = 100 := by
  unfold portionSide
  have hne : ((side.filter fun s => !s.noRate).map ShareItem.amount).sum ≠ 0 := by omega
  simp only [hne, ↓reduceIte, List.sum_append, sum_replicate_zero, Nat.add_zero]
  exact Allocation.allocate_total 100 _ hpos

private theorem map_zero_sum {α : Type} (l : List α) : (l.map (fun _ => (0 : Nat))).sum = 0 := by
  induction l with
  | nil => rfl
  | cons _ _ ih => simp [ih]

theorem portionSide_all_zero_when_unrated_or_zero (side : List ShareItem)
    (h0 : ((side.filter fun s => !s.noRate).map ShareItem.amount).sum = 0) :
    portionSide side = side.map (fun _ => 0) ∧ (portionSide side).sum = 0 := by
  unfold portionSide
  simp only [h0, ↓reduceIte]
  exact ⟨trivial, map_zero_sum side⟩

theorem portionSide_length (side : List ShareItem) :
    (portionSide side).length = side.length := by
  unfold portionSide
  by_cases h0 : ((side.filter fun s => !s.noRate).map ShareItem.amount).sum = 0
  · simp [h0]
  · simp only [h0, ↓reduceIte, List.length_append, List.length_replicate, allocate_length, List.length_map]
    have hle := filter_rated_length_le side
    omega

/-- **Every unrated account (sitting after all rated accounts) receives 0%.** -/
theorem portionSide_unrated_zero (side : List ShareItem) (i : Nat)
    (hrf : ratedFirst side) (hs : (side[i]?).map ShareItem.noRate = some true) :
    (portionSide side)[i]? = some 0 := by
  have hlen : i < side.length := by
    cases h : side[i]? with
    | none => simp [h] at hs
    | some _ => exact (List.getElem?_eq_some_iff.mp h).1
  unfold portionSide
  by_cases h0 : ((side.filter fun s => !s.noRate).map ShareItem.amount).sum = 0
  · simp only [h0, ↓reduceIte, List.getElem?_map]
    cases h : side[i]? with
    | none => simp [h] at hs
    | some _ => simp
  · simp only [h0, ↓reduceIte]
    have hcountLe : ∀ (l : List ShareItem) (k : Nat), ratedFirst l →
        (l[k]?).map ShareItem.noRate = some true → (l.filter fun s => !s.noRate).length ≤ k := by
      intro l
      induction l with
      | nil => intro k _ hk; simp at hk
      | cons x xs ih =>
        intro k ⟨hx, hxs⟩ hk
        cases k with
        | zero =>
          simp only [List.getElem?_cons_zero, Option.map_some, Option.some.injEq] at hk
          have hall : ∀ y ∈ xs, y.noRate = true := hx hk
          have hfilt : (xs.filter fun s => !s.noRate) = [] := by
            apply List.filter_eq_nil_iff.mpr
            intro y hy; simp [hall y hy]
          simp [hk, hfilt]
        | succ k' =>
          simp only [List.getElem?_cons_succ] at hk
          have hsub := ih k' hxs hk
          unfold List.filter
          split <;> simp <;> omega
    have hle : (Allocation.allocate 100 ((side.filter fun s => !s.noRate).map ShareItem.amount)).length ≤ i := by
      rw [allocate_length, List.length_map]
      exact hcountLe side i hrf hs
    rw [List.getElem?_append_right hle, List.getElem?_replicate]
    have hlt : i - (Allocation.allocate 100 ((side.filter fun s => !s.noRate).map ShareItem.amount)).length <
        side.length - (Allocation.allocate 100 ((side.filter fun s => !s.noRate).map ShareItem.amount)).length := by
      omega
    simp [hlt]

/-- Sorted, duplicate-free currency insertion (currencies indexed in lexicographic code order). -/
def insertCurrency (c : Nat) : List Nat → List Nat
  | [] => [c]
  | x :: xs =>
    if c < x then c :: x :: xs
    else if c = x then x :: xs
    else x :: insertCurrency c xs

theorem insertCurrency_mem_iff (c y : Nat) (xs : List Nat) :
    y ∈ insertCurrency c xs ↔ y = c ∨ y ∈ xs := by
  induction xs with
  | nil => simp [insertCurrency]
  | cons x rest ih =>
    unfold insertCurrency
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

theorem insertCurrency_pairwise_lt (c : Nat) :
    ∀ xs : List Nat, List.Pairwise (· < ·) xs → List.Pairwise (· < ·) (insertCurrency c xs) := by
  intro xs h
  induction h with
  | nil => simp [insertCurrency]
  | @cons x rest hx _ ih =>
    unfold insertCurrency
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
          rcases (insertCurrency_mem_iff c y rest).mp hy with rfl | hy'
          · omega
          · exact hx y hy') ih

/-- One household account in a multi-currency balance sheet.
- `counts`: `!Archived && !ExcludeFromNetWorth` (`account.CountsInNetWorth()`)
- `isLiability`: `account.IsLiability()`
- `owedStoredPos`: `account.InflowSign() < 0` (`LiabilityPositiveOwed`)
- `nativeBalance`: booked balance in the account's currency
- `currency`: currency index in lexicographic order
- `scale`: minor units per major unit (1 for JPY, 100 for USD/EUR, 1000 for KWD)
- `rate`: `none` when no exchange rate is known, `some w` otherwise. -/
structure MCAccount where
  counts : Bool
  isLiability : Bool
  owedStoredPos : Bool
  nativeBalance : Int
  currency : Nat
  scale : Nat
  rate : Option Worth
  deriving DecidableEq, Repr

/-- Multi-currency balance sheet result matching `balancesheet.Series` + `ledger.Convertible` +
`kernel/networth` + `kernel/dashboard` `worth` + `kernel/accounts` `opening`. -/
structure MCWorth where
  assets : Int
  debts : Int
  net : Int
  missing : List Nat
  deriving DecidableEq, Repr

/-- Contribution of one rated account in base currency. -/
def mcContribution (baseScale : Nat) (a : MCAccount) (w : Worth) : Int :=
  flip a.owedStoredPos (convertCross w one a.scale baseScale a.nativeBalance)

/-- Fold one account into `MCWorth`. -/
def mcStep (baseScale : Nat) (acc : MCWorth) (a : MCAccount) : MCWorth :=
  if !a.counts then acc
  else
    match a.rate with
    | none => { acc with missing := insertCurrency a.currency acc.missing }
    | some w =>
      let contrib := mcContribution baseScale a w
      if isOwned (a.isLiability, contrib) then
        let assets' := acc.assets + contrib
        { acc with assets := assets', net := assets' - acc.debts }
      else
        let debts' := acc.debts + (-contrib)
        { acc with debts := debts', net := acc.assets - debts' }

/-- Exact multi-currency net worth across all accounts in a household. -/
def mcNetWorth (baseScale : Nat) (accounts : List MCAccount) : MCWorth :=
  accounts.foldl (mcStep baseScale) ⟨0, 0, 0, []⟩

/-- Sum of converted signed contributions of all counting rated accounts. -/
def ratedContribSum (baseScale : Nat) (accounts : List MCAccount) : Int :=
  (accounts.map fun a =>
    if !a.counts then 0
    else match a.rate with
      | none => 0
      | some w => mcContribution baseScale a w).sum

private theorem mcNetWorth_foldl_inv (baseScale : Nat) (accounts : List MCAccount) :
    ∀ acc : MCWorth,
      acc.assets - acc.debts = acc.net →
      0 ≤ acc.assets →
      0 ≤ acc.debts →
      List.Pairwise (· < ·) acc.missing →
      let res := accounts.foldl (mcStep baseScale) acc
      res.assets - res.debts = res.net ∧
      0 ≤ res.assets ∧
      0 ≤ res.debts ∧
      res.net = acc.net + ratedContribSum baseScale accounts ∧
      List.Pairwise (· < ·) res.missing ∧
      (∀ c, c ∈ res.missing ↔ c ∈ acc.missing ∨ ∃ a ∈ accounts, a.counts = true ∧ a.rate = none ∧ a.currency = c) := by
  induction accounts with
  | nil =>
    intro acc hnet ha hd hpw
    simp [ratedContribSum, hnet, ha, hd, hpw]
  | cons a rest ih =>
    intro acc hnet ha hd hpw
    rw [List.foldl_cons]
    cases hc : a.counts
    · have hstep : mcStep baseScale acc a = acc := by unfold mcStep; simp [hc]
      rw [hstep]
      have hsub := ih acc hnet ha hd hpw
      refine ⟨hsub.1, hsub.2.1, hsub.2.2.1, ?_, hsub.2.2.2.2.1, ?_⟩
      · simp [ratedContribSum, hc, hsub.2.2.2.1]
      · intro c
        rw [hsub.2.2.2.2.2 c]
        constructor
        · rintro (hm | ⟨x, hx, h1, h2, h3⟩)
          · exact Or.inl hm
          · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3⟩
        · rintro (hm | ⟨x, hx, h1, h2, h3⟩)
          · exact Or.inl hm
          · rcases List.mem_cons.mp hx with rfl | hx'
            · rw [hc] at h1; cases h1
            · exact Or.inr ⟨x, hx', h1, h2, h3⟩
    · cases hr : a.rate with
      | none =>
        have hstep : mcStep baseScale acc a = { acc with missing := insertCurrency a.currency acc.missing } := by
          unfold mcStep; simp [hc, hr]
        rw [hstep]
        have hpw' := insertCurrency_pairwise_lt a.currency acc.missing hpw
        have hsub := ih { acc with missing := insertCurrency a.currency acc.missing } hnet ha hd hpw'
        refine ⟨hsub.1, hsub.2.1, hsub.2.2.1, ?_, hsub.2.2.2.2.1, ?_⟩
        · simp [ratedContribSum, hc, hr, hsub.2.2.2.1]
        · intro c
          rw [hsub.2.2.2.2.2 c, insertCurrency_mem_iff]
          constructor
          · rintro ((rfl | hm) | ⟨x, hx, h1, h2, h3⟩)
            · exact Or.inr ⟨a, List.mem_cons_self, hc, hr, rfl⟩
            · exact Or.inl hm
            · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3⟩
          · rintro (hm | ⟨x, hx, h1, h2, h3⟩)
            · exact Or.inl (Or.inr hm)
            · rcases List.mem_cons.mp hx with rfl | hx'
              · exact Or.inl (Or.inl h3.symm)
              · exact Or.inr ⟨x, hx', h1, h2, h3⟩
      | some w =>
        let contrib := mcContribution baseScale a w
        cases hown : isOwned (a.isLiability, contrib)
        · have hstep : mcStep baseScale acc a =
              { acc with debts := acc.debts + (-contrib), net := acc.assets - (acc.debts + (-contrib)) } := by
            unfold mcStep; simp [hc, hr, contrib, hown]
          rw [hstep]
          have hle : contrib ≤ 0 := by simp [isOwned] at hown; omega
          have hsub := ih { acc with debts := acc.debts + (-contrib), net := acc.assets - (acc.debts + (-contrib)) }
            rfl ha (by dsimp only; omega) hpw
          refine ⟨hsub.1, hsub.2.1, hsub.2.2.1, ?_, hsub.2.2.2.2.1, ?_⟩
          · have hnetSub := hsub.2.2.2.1
            simp only [ratedContribSum, List.map_cons, List.sum_cons, hc, hr, Bool.not_true,
              Bool.false_eq_true, ↓reduceIte]
            dsimp only [ratedContribSum, contrib] at hnetSub ⊢
            omega
          · intro c
            rw [hsub.2.2.2.2.2 c]
            constructor
            · rintro (hm | ⟨x, hx, h1, h2, h3⟩)
              · exact Or.inl hm
              · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3⟩
            · rintro (hm | ⟨x, hx, h1, h2, h3⟩)
              · exact Or.inl hm
              · rcases List.mem_cons.mp hx with rfl | hx'
                · rw [hr] at h2; cases h2
                · exact Or.inr ⟨x, hx', h1, h2, h3⟩
        · have hstep : mcStep baseScale acc a =
              { acc with assets := acc.assets + contrib, net := acc.assets + contrib - acc.debts } := by
            unfold mcStep; simp [hc, hr, contrib, hown]
          rw [hstep]
          have hge : 0 ≤ contrib := by simp [isOwned] at hown; omega
          have hsub := ih { acc with assets := acc.assets + contrib, net := acc.assets + contrib - acc.debts }
            rfl (by dsimp only; omega) hd hpw
          refine ⟨hsub.1, hsub.2.1, hsub.2.2.1, ?_, hsub.2.2.2.2.1, ?_⟩
          · have hnetSub := hsub.2.2.2.1
            simp only [ratedContribSum, List.map_cons, List.sum_cons, hc, hr, Bool.not_true,
              Bool.false_eq_true, ↓reduceIte]
            dsimp only [ratedContribSum, contrib] at hnetSub ⊢
            omega
          · intro c
            rw [hsub.2.2.2.2.2 c]
            constructor
            · rintro (hm | ⟨x, hx, h1, h2, h3⟩)
              · exact Or.inl hm
              · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3⟩
            · rintro (hm | ⟨x, hx, h1, h2, h3⟩)
              · exact Or.inl hm
              · rcases List.mem_cons.mp hx with rfl | hx'
                · rw [hr] at h2; cases h2
                · exact Or.inr ⟨x, hx', h1, h2, h3⟩

/-- **Assets less debts is net worth, with every missing exchange rate named.**
For any household of accounts across 0-, 2-, and 3-decimal currencies, overdrawn assets, overpaid
debts, excluded/archived accounts, and missing exchange rates:
1. `assets - debts = net`, with `0 ≤ assets` and `0 ≤ debts`;
2. `net` equals the exact sum of converted signed contributions of all counting rated accounts;
3. `missing` is strictly sorted and deduplicated;
4. a currency is in `missing` if and only if some counting account in that currency lacks a rate. -/
theorem mcNetWorth_assets_sub_debts_and_missing (baseScale : Nat) (accounts : List MCAccount) :
    let res := mcNetWorth baseScale accounts
    res.assets - res.debts = res.net ∧
    0 ≤ res.assets ∧
    0 ≤ res.debts ∧
    res.net = ratedContribSum baseScale accounts ∧
    List.Pairwise (· < ·) res.missing ∧
    (∀ c, c ∈ res.missing ↔ ∃ a ∈ accounts, a.counts = true ∧ a.rate = none ∧ a.currency = c) := by
  have h := mcNetWorth_foldl_inv baseScale accounts ⟨0, 0, 0, []⟩ rfl (Int.le_refl 0) (Int.le_refl 0) List.Pairwise.nil
  unfold mcNetWorth
  dsimp only at h ⊢
  refine ⟨h.1, h.2.1, h.2.2.1, by simpa using h.2.2.2.1, h.2.2.2.2.1, ?_⟩
  intro c
  simpa using h.2.2.2.2.2 c

/-- **A missing exchange rate is never silently counted as zero:** `missing = []` iff every
counting account has an exchange rate. -/
theorem mcNetWorth_complete_iff (baseScale : Nat) (accounts : List MCAccount) :
    (mcNetWorth baseScale accounts).missing = [] ↔
      ∀ a ∈ accounts, a.counts = true → a.rate ≠ none := by
  have hmem := (mcNetWorth_assets_sub_debts_and_missing baseScale accounts).2.2.2.2.2
  constructor
  · intro hnil a ha hc hr
    have h := (hmem a.currency).mpr ⟨a, ha, hc, hr, rfl⟩
    rw [hnil] at h
    cases h
  · intro hall
    cases hm : (mcNetWorth baseScale accounts).missing with
    | nil => rfl
    | cons c rest =>
      have h := (hmem c).mp (by rw [hm]; exact List.mem_cons_self)
      obtain ⟨a, ha, hc, hr, _⟩ := h
      exact absurd hr (hall a ha hc)

/-- **An unrated account never alters `assets`, `debts`, or `net`, and always names its currency.** -/
theorem mcStep_missing_leaves_totals (baseScale : Nat) (acc : MCWorth) (a : MCAccount)
    (hc : a.counts = true) (hr : a.rate = none) :
    (mcStep baseScale acc a).assets = acc.assets ∧
    (mcStep baseScale acc a).debts = acc.debts ∧
    (mcStep baseScale acc a).net = acc.net ∧
    a.currency ∈ (mcStep baseScale acc a).missing := by
  have hstep : mcStep baseScale acc a = { acc with missing := insertCurrency a.currency acc.missing } := by
    unfold mcStep; simp [hc, hr]
  rw [hstep]
  exact ⟨rfl, rfl, rfl, (insertCurrency_mem_iff a.currency a.currency acc.missing).mpr (Or.inl rfl)⟩

/-- **An archived or excluded account (`counts = false`) leaves `assets`, `debts`, `net`, and
`missing` completely untouched.** -/
theorem mcStep_excluded_ignored (baseScale : Nat) (acc : MCWorth) (a : MCAccount)
    (hc : a.counts = false) :
    mcStep baseScale acc a = acc := by
  unfold mcStep
  simp [hc]

/-- Missing currencies reported by `kernel.Summer.Add` (`kernel/accounts` `opening`), which skips
zero amounts (0 in any currency is 0 in base) and names every unrated non-zero counting account. -/
def mcMissingNonZero (accounts : List MCAccount) : List Nat :=
  accounts.foldl (fun acc a =>
    if a.counts && a.nativeBalance != 0 && a.rate.isNone then insertCurrency a.currency acc
    else acc) []

/-- **Every counting account with a non-zero balance and missing rate is named in
`mcMissingNonZero`**, which is strictly sorted, deduplicated, and a subset of `mcNetWorth.missing`. -/
theorem mcMissingNonZero_spec (baseScale : Nat) (accounts : List MCAccount) :
    List.Pairwise (· < ·) (mcMissingNonZero accounts) ∧
    (∀ c, c ∈ mcMissingNonZero accounts ↔
      ∃ a ∈ accounts, a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none ∧ a.currency = c) ∧
    (∀ c, c ∈ mcMissingNonZero accounts → c ∈ (mcNetWorth baseScale accounts).missing) := by
  have hfold : ∀ (l : List MCAccount) (acc : List Nat),
      List.Pairwise (· < ·) acc →
      let res := l.foldl (fun s a =>
        if a.counts && a.nativeBalance != 0 && a.rate.isNone then insertCurrency a.currency s
        else s) acc
      List.Pairwise (· < ·) res ∧
      (∀ c, c ∈ res ↔ c ∈ acc ∨ ∃ a ∈ l, a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none ∧ a.currency = c) := by
    intro l
    induction l with
    | nil => intro acc hpw; exact ⟨hpw, fun c => by simp⟩
    | cons a rest ih =>
      intro acc hpw
      rw [List.foldl_cons]
      by_cases hcond : (a.counts && a.nativeBalance != 0 && a.rate.isNone) = true
      · simp only [hcond, ↓reduceIte]
        have ⟨hc, hnz, hr⟩ : a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none := by
          simp only [Bool.and_eq_true, bne_iff_ne, Option.isNone_iff_eq_none] at hcond
          exact ⟨hcond.1.1, hcond.1.2, hcond.2⟩
        obtain ⟨hpw', hmem⟩ := ih (insertCurrency a.currency acc) (insertCurrency_pairwise_lt a.currency acc hpw)
        refine ⟨hpw', fun c => ?_⟩
        rw [hmem c, insertCurrency_mem_iff]
        constructor
        · rintro ((rfl | hm) | ⟨x, hx, h1, h2, h3, h4⟩)
          · exact Or.inr ⟨a, List.mem_cons_self, hc, hnz, hr, rfl⟩
          · exact Or.inl hm
          · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4⟩
        · rintro (hm | ⟨x, hx, h1, h2, h3, h4⟩)
          · exact Or.inl (Or.inr hm)
          · rcases List.mem_cons.mp hx with rfl | hx'
            · exact Or.inl (Or.inl h4.symm)
            · exact Or.inr ⟨x, hx', h1, h2, h3, h4⟩
      · simp only [hcond, Bool.false_eq_true, ↓reduceIte]
        obtain ⟨hpw', hmem⟩ := ih acc hpw
        refine ⟨hpw', fun c => ?_⟩
        rw [hmem c]
        constructor
        · rintro (hm | ⟨x, hx, h1, h2, h3, h4⟩)
          · exact Or.inl hm
          · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4⟩
        · rintro (hm | ⟨x, hx, h1, h2, h3, h4⟩)
          · exact Or.inl hm
          · rcases List.mem_cons.mp hx with rfl | hx'
            · exfalso
              apply hcond
              simp [h1, h2, h3]
            · exact Or.inr ⟨x, hx', h1, h2, h3, h4⟩
  obtain ⟨hpw, hmem⟩ := hfold accounts [] List.Pairwise.nil
  have hmem0 : ∀ c, c ∈ mcMissingNonZero accounts ↔
      ∃ a ∈ accounts, a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none ∧ a.currency = c := by
    intro c; simpa [mcMissingNonZero] using hmem c
  refine ⟨hpw, hmem0, fun c hc => ?_⟩
  obtain ⟨a, ha, h1, _, h3, h4⟩ := (hmem0 c).mp hc
  exact ((mcNetWorth_assets_sub_debts_and_missing baseScale accounts).2.2.2.2.2 c).mpr ⟨a, ha, h1, h3, h4⟩

/-- Missing exchange-rate currencies split by balance-sheet side (`own`, `owe`, and their union
`net`), skipping zero-balance and non-counting accounts. Matches `balancesheet.MissingFrom`,
`kernel/accounts` `opening`, `kernel/networth` `Page`, and `kernel/dashboard` `Tiles.Worth`. -/
structure MCMissing where
  own : List Nat
  owe : List Nat
  net : List Nat
  deriving DecidableEq, Repr

/-- Fold one account into per-side missing currencies. -/
def mcMissingStep (acc : MCMissing) (a : MCAccount) : MCMissing :=
  let stated := flip a.owedStoredPos a.nativeBalance
  if !a.counts || stated == 0 || a.rate.isSome then acc
  else if isOwned (a.isLiability, stated) then
    { acc with own := insertCurrency a.currency acc.own, net := insertCurrency a.currency acc.net }
  else
    { acc with owe := insertCurrency a.currency acc.owe, net := insertCurrency a.currency acc.net }

/-- Per-side missing exchange rates across all accounts in a household. -/
def mcMissingBySide (accounts : List MCAccount) : MCMissing :=
  accounts.foldl mcMissingStep ⟨[], [], []⟩

private theorem flip_eq_zero_iff (b : Bool) (n : Int) : Accounts.flip b n = 0 ↔ n = 0 := by
  cases b <;> simp [Accounts.flip]

/-- **Per-side missing exchange rates are strictly sorted, exact per side, and union to `net`.**
1. `own`, `owe`, and `net` are each strictly sorted and deduplicated;
2. `c ∈ own` iff some counting, non-zero, unrated account in currency `c` stands on the owned side;
3. `c ∈ owe` iff some counting, non-zero, unrated account in currency `c` stands on the owed side;
4. `c ∈ net ↔ c ∈ own ∨ c ∈ owe` (and `c ∈ net ↔ c ∈ mcMissingNonZero accounts`). -/
theorem mcMissingBySide_spec (accounts : List MCAccount) :
    let res := mcMissingBySide accounts
    List.Pairwise (· < ·) res.own ∧
    List.Pairwise (· < ·) res.owe ∧
    List.Pairwise (· < ·) res.net ∧
    (∀ c, c ∈ res.own ↔
      ∃ a ∈ accounts, a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none ∧
        isOwned (a.isLiability, flip a.owedStoredPos a.nativeBalance) = true ∧ a.currency = c) ∧
    (∀ c, c ∈ res.owe ↔
      ∃ a ∈ accounts, a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none ∧
        isOwned (a.isLiability, flip a.owedStoredPos a.nativeBalance) = false ∧ a.currency = c) ∧
    (∀ c, c ∈ res.net ↔ c ∈ res.own ∨ c ∈ res.owe) := by
  have hfold : ∀ (l : List MCAccount) (acc : MCMissing),
      List.Pairwise (· < ·) acc.own →
      List.Pairwise (· < ·) acc.owe →
      List.Pairwise (· < ·) acc.net →
      let res := l.foldl mcMissingStep acc
      List.Pairwise (· < ·) res.own ∧
      List.Pairwise (· < ·) res.owe ∧
      List.Pairwise (· < ·) res.net ∧
      (∀ c, c ∈ res.own ↔ c ∈ acc.own ∨
        ∃ a ∈ l, a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none ∧
          isOwned (a.isLiability, flip a.owedStoredPos a.nativeBalance) = true ∧ a.currency = c) ∧
      (∀ c, c ∈ res.owe ↔ c ∈ acc.owe ∨
        ∃ a ∈ l, a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none ∧
          isOwned (a.isLiability, flip a.owedStoredPos a.nativeBalance) = false ∧ a.currency = c) ∧
      (∀ c, c ∈ res.net ↔ c ∈ acc.net ∨
        ∃ a ∈ l, a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none ∧ a.currency = c) := by
    intro l
    induction l with
    | nil =>
      intro acc ho hd hn
      exact ⟨ho, hd, hn, fun c => by simp, fun c => by simp, fun c => by simp⟩
    | cons a rest ih =>
      intro acc ho hd hn
      rw [List.foldl_cons]
      let stated := flip a.owedStoredPos a.nativeBalance
      by_cases hskip : (!a.counts || stated == 0 || a.rate.isSome) = true
      · have hstep : mcMissingStep acc a = acc := by unfold mcMissingStep; simp [stated, hskip]
        rw [hstep]
        obtain ⟨ho', hd', hn', hown, howe, hnet⟩ := ih acc ho hd hn
        have hnot : ¬(a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none) := by
          intro ⟨h1, h2, h3⟩
          have hst : stated ≠ 0 := fun hz => h2 ((flip_eq_zero_iff a.owedStoredPos a.nativeBalance).mp hz)
          simp [h1, h3, beq_iff_eq, hst] at hskip
        refine ⟨ho', hd', hn', fun c => ?_, fun c => ?_, fun c => ?_⟩
        · rw [hown c]; constructor
          · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
            · exact Or.inl hm
            · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4, h5⟩
          · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
            · exact Or.inl hm
            · rcases List.mem_cons.mp hx with rfl | hx'
              · exact absurd ⟨h1, h2, h3⟩ hnot
              · exact Or.inr ⟨x, hx', h1, h2, h3, h4, h5⟩
        · rw [howe c]; constructor
          · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
            · exact Or.inl hm
            · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4, h5⟩
          · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
            · exact Or.inl hm
            · rcases List.mem_cons.mp hx with rfl | hx'
              · exact absurd ⟨h1, h2, h3⟩ hnot
              · exact Or.inr ⟨x, hx', h1, h2, h3, h4, h5⟩
        · rw [hnet c]; constructor
          · rintro (hm | ⟨x, hx, h1, h2, h3, h4⟩)
            · exact Or.inl hm
            · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4⟩
          · rintro (hm | ⟨x, hx, h1, h2, h3, h4⟩)
            · exact Or.inl hm
            · rcases List.mem_cons.mp hx with rfl | hx'
              · exact absurd ⟨h1, h2, h3⟩ hnot
              · exact Or.inr ⟨x, hx', h1, h2, h3, h4⟩
      · have hact : a.counts = true ∧ a.nativeBalance ≠ 0 ∧ a.rate = none := by
          have hfalse : (!a.counts || stated == 0 || a.rate.isSome) = false :=
            Bool.eq_false_iff.mpr hskip
          simp only [Bool.or_eq_false_iff, Bool.not_eq_false', beq_eq_false_iff_ne,
            Option.isSome_eq_false_iff, Option.isNone_iff_eq_none] at hfalse
          exact ⟨hfalse.1.1, fun hz => hfalse.1.2 ((flip_eq_zero_iff a.owedStoredPos a.nativeBalance).mpr hz), hfalse.2⟩
        cases hside : isOwned (a.isLiability, stated)
        · have hstep : mcMissingStep acc a =
              { acc with owe := insertCurrency a.currency acc.owe, net := insertCurrency a.currency acc.net } := by
            unfold mcMissingStep; simp [stated, hskip, hside]
          rw [hstep]
          obtain ⟨ho', hd', hn', hown, howe, hnet⟩ := ih
            { acc with owe := insertCurrency a.currency acc.owe, net := insertCurrency a.currency acc.net }
            ho (insertCurrency_pairwise_lt a.currency acc.owe hd) (insertCurrency_pairwise_lt a.currency acc.net hn)
          refine ⟨ho', hd', hn', fun c => ?_, fun c => ?_, fun c => ?_⟩
          · rw [hown c]; constructor
            · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
              · exact Or.inl hm
              · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4, h5⟩
            · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
              · exact Or.inl hm
              · rcases List.mem_cons.mp hx with rfl | hx'
                · dsimp only [stated] at hside; rw [hside] at h4; cases h4
                · exact Or.inr ⟨x, hx', h1, h2, h3, h4, h5⟩
          · rw [howe c, insertCurrency_mem_iff]; constructor
            · rintro ((rfl | hm) | ⟨x, hx, h1, h2, h3, h4, h5⟩)
              · exact Or.inr ⟨a, List.mem_cons_self, hact.1, hact.2.1, hact.2.2, hside, rfl⟩
              · exact Or.inl hm
              · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4, h5⟩
            · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
              · exact Or.inl (Or.inr hm)
              · rcases List.mem_cons.mp hx with rfl | hx'
                · exact Or.inl (Or.inl h5.symm)
                · exact Or.inr ⟨x, hx', h1, h2, h3, h4, h5⟩
          · rw [hnet c, insertCurrency_mem_iff]; constructor
            · rintro ((rfl | hm) | ⟨x, hx, h1, h2, h3, h4⟩)
              · exact Or.inr ⟨a, List.mem_cons_self, hact.1, hact.2.1, hact.2.2, rfl⟩
              · exact Or.inl hm
              · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4⟩
            · rintro (hm | ⟨x, hx, h1, h2, h3, h4⟩)
              · exact Or.inl (Or.inr hm)
              · rcases List.mem_cons.mp hx with rfl | hx'
                · exact Or.inl (Or.inl h4.symm)
                · exact Or.inr ⟨x, hx', h1, h2, h3, h4⟩
        · have hstep : mcMissingStep acc a =
              { acc with own := insertCurrency a.currency acc.own, net := insertCurrency a.currency acc.net } := by
            unfold mcMissingStep; simp [stated, hskip, hside]
          rw [hstep]
          obtain ⟨ho', hd', hn', hown, howe, hnet⟩ := ih
            { acc with own := insertCurrency a.currency acc.own, net := insertCurrency a.currency acc.net }
            (insertCurrency_pairwise_lt a.currency acc.own ho) hd (insertCurrency_pairwise_lt a.currency acc.net hn)
          refine ⟨ho', hd', hn', fun c => ?_, fun c => ?_, fun c => ?_⟩
          · rw [hown c, insertCurrency_mem_iff]; constructor
            · rintro ((rfl | hm) | ⟨x, hx, h1, h2, h3, h4, h5⟩)
              · exact Or.inr ⟨a, List.mem_cons_self, hact.1, hact.2.1, hact.2.2, hside, rfl⟩
              · exact Or.inl hm
              · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4, h5⟩
            · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
              · exact Or.inl (Or.inr hm)
              · rcases List.mem_cons.mp hx with rfl | hx'
                · exact Or.inl (Or.inl h5.symm)
                · exact Or.inr ⟨x, hx', h1, h2, h3, h4, h5⟩
          · rw [howe c]; constructor
            · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
              · exact Or.inl hm
              · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4, h5⟩
            · rintro (hm | ⟨x, hx, h1, h2, h3, h4, h5⟩)
              · exact Or.inl hm
              · rcases List.mem_cons.mp hx with rfl | hx'
                · dsimp only [stated] at hside; rw [hside] at h4; cases h4
                · exact Or.inr ⟨x, hx', h1, h2, h3, h4, h5⟩
          · rw [hnet c, insertCurrency_mem_iff]; constructor
            · rintro ((rfl | hm) | ⟨x, hx, h1, h2, h3, h4⟩)
              · exact Or.inr ⟨a, List.mem_cons_self, hact.1, hact.2.1, hact.2.2, rfl⟩
              · exact Or.inl hm
              · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, h1, h2, h3, h4⟩
            · rintro (hm | ⟨x, hx, h1, h2, h3, h4⟩)
              · exact Or.inl (Or.inr hm)
              · rcases List.mem_cons.mp hx with rfl | hx'
                · exact Or.inl (Or.inl h4.symm)
                · exact Or.inr ⟨x, hx', h1, h2, h3, h4⟩
  obtain ⟨ho, hd, hn, hown, howe, hnet⟩ := hfold accounts ⟨[], [], []⟩ List.Pairwise.nil List.Pairwise.nil List.Pairwise.nil
  unfold mcMissingBySide
  dsimp only at ho hd hn hown howe hnet ⊢
  refine ⟨ho, hd, hn, fun c => by simpa using hown c, fun c => by simpa using howe c, fun c => ?_⟩
  rw [hnet c, hown c, howe c]
  simp only [List.not_mem_nil, false_or]
  constructor
  · rintro ⟨a, ha, h1, h2, h3, h4⟩
    cases hs : isOwned (a.isLiability, flip a.owedStoredPos a.nativeBalance)
    · exact Or.inr ⟨a, ha, h1, h2, h3, hs, h4⟩
    · exact Or.inl ⟨a, ha, h1, h2, h3, hs, h4⟩
  · rintro (⟨a, ha, h1, h2, h3, _, h4⟩ | ⟨a, ha, h1, h2, h3, _, h4⟩) <;>
      exact ⟨a, ha, h1, h2, h3, h4⟩

end CashFlux.InvestmentPages
