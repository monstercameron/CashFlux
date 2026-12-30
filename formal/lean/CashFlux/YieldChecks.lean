/-
SPDX-License-Identifier: MIT

Yield and cash-drag checks:
- Realized annual rate and shortfall detection (`internal/realizedrate`: Measure, Shortfall)
- Idle cash opportunity cost (`internal/idlecash`: Evaluate)
-/
import CashFlux.Rounding

namespace CashFlux.YieldChecks

/-! ### 1. Realized annual rate (`realizedrate.Measure`, `realizedrate.Shortfall`) -/

/-- Minimum interest postings required before a rate is reported (`realizedrate.MinPostings`). -/
def minPostings : Nat := 3

/-- Minimum accrual span in days (`realizedrate.MinDays`). -/
def minDays : Nat := 90

/-- One interest payment (`realizedrate.Posting`), with day as integer offset from an epoch. -/
structure Posting where
  day : Int
  amount : Int
  deriving DecidableEq, Repr

/-- One balance movement (`realizedrate.Change`), with day as integer offset from an epoch. -/
structure Change where
  day : Int
  delta : Int
  deriving DecidableEq, Repr

/-- Exact rational realized-rate outcome (`realizedrate.Result`).
When `known = true`, the exact annual percentage is `rateNum / rateDen`. -/
structure MeasureResult where
  known : Bool
  rateNum : Nat
  rateDen : Nat
  totalMinor : Nat
  postings : Nat
  days : Nat
  deriving DecidableEq, Repr

/-- Empty/unknown result (`Result{}`). -/
def unknownResult : MeasureResult := ⟨false, 0, 0, 0, 0, 0⟩

/-- Filter postings on or before `today`. -/
def eligiblePostings (today : Int) (ps : List Posting) : List Posting :=
  ps.filter fun p => decide (p.day ≤ today)

/-- Earliest day among a non-empty list of postings. -/
def minDay : List Posting → Int
  | [] => 0
  | [p] => p.day
  | p :: rest => min p.day (minDay rest)

/-- Latest day among a non-empty list of postings. -/
def maxDay : List Posting → Int
  | [] => 0
  | [p] => p.day
  | p :: rest => max p.day (maxDay rest)

/-- Total magnitude of interest paid across postings. -/
def totalInterest (ps : List Posting) : Nat :=
  (ps.map fun p => p.amount.natAbs).sum

/-- Closing balance on calendar day `d`, applying every change on or before `d`. -/
def balAtDay (opening : Int) (changes : List Change) (d : Int) : Int :=
  opening + ((changes.filter fun c => decide (c.day ≤ d)).map Change.delta).sum

/-- Sum of positive daily closing balances over `[fromDay, endDay)` (`realizedrate.dayBalances`).
Days with balance ≤ 0 contribute 0, as in Regulation DD. -/
def dayBalances (opening : Int) (changes : List Change) (fromDay endDay : Int) : Nat :=
  if endDay ≤ fromDay then 0
  else
    ((List.range (endDay - fromDay).toNat).map fun (i : Nat) =>
      let b := balAtDay opening changes (fromDay + (i : Int))
      if 0 < b then b.toNat else 0).sum

/-- End of the accrual span: `today` when the next payment is overdue by more than half a gap,
else `last`. -/
def measureEndDay (today last : Int) (gap : Nat) : Int :=
  if 2 * (today - last) > 3 * (gap : Int) then today else last

/-- Realized annual rate model mirroring `realizedrate.Measure`. -/
def measure (ps : List Posting) (opening : Int) (changes : List Change) (today : Int) : MeasureResult :=
  let elig := eligiblePostings today ps
  let count := elig.length
  if count < minPostings then unknownResult
  else
    let first := minDay elig
    let last := maxDay elig
    let total := totalInterest elig
    let gaps := count - 1
    let spanBetween := (last - first).toNat
    let gap := roundNat spanBetween gaps
    let fromDay := first - (gap : Int)
    let endDay := measureEndDay today last gap
    let days := (endDay - fromDay).toNat
    if days < minDays then unknownResult
    else
      let bals := dayBalances opening changes fromDay endDay
      if bals = 0 then unknownResult
      else ⟨true, total * 365 * 100, bals, total, count, days⟩

/-- Exact shortfall test mirroring `realizedrate.Shortfall`: true when `r.known`, `stated > 0`,
and `(stated - realized) / stated * 100 ≥ 25`, i.e., `4 * realized ≤ 3 * stated`. -/
def isShortfall (r : MeasureResult) (statedNum statedDen : Nat) : Bool :=
  r.known && decide (0 < statedNum) && decide (0 < statedDen) &&
    decide (4 * r.rateNum * statedDen ≤ 3 * statedNum * r.rateDen)

private theorem sum_int_perm {a b : List Int} (h : a.Perm b) : a.sum = b.sum := by
  induction h with
  | nil => rfl
  | cons _ _ ih => simp only [List.sum_cons]; omega
  | swap _ _ _ => simp only [List.sum_cons]; omega
  | trans _ _ ih1 ih2 => omega

private theorem sum_nat_perm {a b : List Nat} (h : a.Perm b) : a.sum = b.sum := by
  induction h with
  | nil => rfl
  | cons _ _ ih => simp only [List.sum_cons]; omega
  | swap _ _ _ => simp only [List.sum_cons]; omega
  | trans _ _ ih1 ih2 => omega

private theorem minDay_cons (p : Posting) (rest : List Posting) (hne : rest ≠ []) :
    minDay (p :: rest) = min p.day (minDay rest) := by
  cases rest with
  | nil => contradiction
  | cons q tail => rfl

private theorem maxDay_cons (p : Posting) (rest : List Posting) (hne : rest ≠ []) :
    maxDay (p :: rest) = max p.day (maxDay rest) := by
  cases rest with
  | nil => contradiction
  | cons q tail => rfl

private theorem minDay_perm {a b : List Posting} (h : a.Perm b) : minDay a = minDay b := by
  induction h with
  | nil => rfl
  | cons p h' ih =>
    rename_i l1 l2
    cases l1 with
    | nil =>
      have hl2 : l2 = [] := (List.Perm.nil_eq h').symm
      subst hl2; rfl
    | cons x xs =>
      have hl2 : l2 ≠ [] := by
        intro heq; subst heq
        have := h'.length_eq; simp at this
      rw [minDay_cons p (x :: xs) (by simp), minDay_cons p l2 hl2, ih]
  | swap p q l =>
    cases l with
    | nil => simp [minDay]; omega
    | cons r rs =>
      rw [minDay_cons q (p :: r :: rs) (by simp), minDay_cons p (r :: rs) (by simp),
          minDay_cons p (q :: r :: rs) (by simp), minDay_cons q (r :: rs) (by simp)]
      omega
  | trans _ _ ih1 ih2 => omega

private theorem maxDay_perm {a b : List Posting} (h : a.Perm b) : maxDay a = maxDay b := by
  induction h with
  | nil => rfl
  | cons p h' ih =>
    rename_i l1 l2
    cases l1 with
    | nil =>
      have hl2 : l2 = [] := (List.Perm.nil_eq h').symm
      subst hl2; rfl
    | cons x xs =>
      have hl2 : l2 ≠ [] := by
        intro heq; subst heq
        have := h'.length_eq; simp at this
      rw [maxDay_cons p (x :: xs) (by simp), maxDay_cons p l2 hl2, ih]
  | swap p q l =>
    cases l with
    | nil => simp [maxDay]; omega
    | cons r rs =>
      rw [maxDay_cons q (p :: r :: rs) (by simp), maxDay_cons p (r :: rs) (by simp),
          maxDay_cons p (q :: r :: rs) (by simp), maxDay_cons q (r :: rs) (by simp)]
      omega
  | trans _ _ ih1 ih2 => omega

/-- **Posting order independence.** Permuting the input postings leaves `measure` identical. -/
theorem measure_postings_perm {p1 p2 : List Posting} (hp : p1.Perm p2)
    (opening : Int) (changes : List Change) (today : Int) :
    measure p1 opening changes today = measure p2 opening changes today := by
  have he : (eligiblePostings today p1).Perm (eligiblePostings today p2) := hp.filter _
  have hlen : (eligiblePostings today p1).length = (eligiblePostings today p2).length := he.length_eq
  have hmin : minDay (eligiblePostings today p1) = minDay (eligiblePostings today p2) := minDay_perm he
  have hmax : maxDay (eligiblePostings today p1) = maxDay (eligiblePostings today p2) := maxDay_perm he
  have htot : totalInterest (eligiblePostings today p1) = totalInterest (eligiblePostings today p2) :=
    sum_nat_perm (he.map _)
  unfold measure
  simp only [hlen, hmin, hmax, htot]

/-- **Change order independence.** Permuting balance changes (including same-day changes) leaves
every day's closing balance and `dayBalances` identical. -/
theorem dayBalances_changes_perm (opening : Int) {c1 c2 : List Change} (hc : c1.Perm c2)
    (fromDay endDay : Int) :
    dayBalances opening c1 fromDay endDay = dayBalances opening c2 fromDay endDay := by
  have hbal : ∀ d, balAtDay opening c1 d = balAtDay opening c2 d := by
    intro d
    unfold balAtDay
    rw [sum_int_perm ((hc.filter _).map _)]
  unfold dayBalances
  split
  · rfl
  · congr 1
    apply List.map_congr_left
    intro i _
    rw [hbal]

/-- **Measure is independent of change order.** -/
theorem measure_changes_perm (ps : List Posting) (opening : Int) {c1 c2 : List Change}
    (hc : c1.Perm c2) (today : Int) :
    measure ps opening c1 today = measure ps opening c2 today := by
  unfold measure
  simp only [dayBalances_changes_perm opening hc]

/-- **Changes on or after `endDay` do not affect `dayBalances`.** ("Money that arrived today
earned nothing yet.") -/
theorem dayBalances_future_change (opening : Int) (c : Change) (rest : List Change)
    (fromDay endDay : Int) (hfut : endDay ≤ c.day) :
    dayBalances opening (c :: rest) fromDay endDay = dayBalances opening rest fromDay endDay := by
  unfold dayBalances
  split
  · rfl
  · congr 1
    apply List.map_congr_left
    intro i hi
    have hlt : i < (endDay - fromDay).toNat := List.mem_range.mp hi
    have hle : ¬(c.day ≤ fromDay + (i : Int)) := by omega
    have hbal : balAtDay opening (c :: rest) (fromDay + (i : Int)) =
        balAtDay opening rest (fromDay + (i : Int)) := by
      unfold balAtDay
      simp [hle]
    rw [hbal]

/-- **Constant balance formula.** With no changes, `dayBalances` is `max(0, opening) * (end - from)`. -/
theorem dayBalances_nil (opening : Int) (fromDay endDay : Int) :
    dayBalances opening [] fromDay endDay =
      if endDay ≤ fromDay then 0
      else (endDay - fromDay).toNat * (if 0 < opening then opening.toNat else 0) := by
  have hconst : ∀ (n v : Nat), ((List.range n).map fun (_ : Nat) => v).sum = n * v := by
    intro n v
    induction n with
    | zero => simp
    | succ k ih =>
      rw [List.range_succ, List.map_append, List.sum_append, ih]
      simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero]
      rw [Nat.succ_mul]
  unfold dayBalances
  split
  · rfl
  · have hbal : ∀ d, balAtDay opening [] d = opening := fun d => by simp [balAtDay]
    simp only [hbal]
    exact hconst _ _

/-- **Empty or overdrawn account has no measurable rate.** -/
theorem measure_nonpos_constant_unknown (ps : List Posting) (opening : Int) (today : Int)
    (hnonpos : opening ≤ 0) :
    (measure ps opening [] today).known = false := by
  have hzero : ∀ f e, dayBalances opening [] f e = 0 := by
    intro f e
    rw [dayBalances_nil]
    have hnotpos : ¬(0 < opening) := by omega
    rw [ite_eq_right hnotpos]
    split <;> simp
  unfold measure
  dsimp only
  by_cases h1 : (eligiblePostings today ps).length < minPostings
  · simp [h1, unknownResult]
  · simp only [h1, ↓reduceIte, hzero]
    split <;> rfl

/-- **Thin evidence yields unknown.** Fewer than 3 eligible postings never produces a rate. -/
theorem measure_few_postings_unknown (ps : List Posting) (opening : Int) (changes : List Change)
    (today : Int) (hfew : (eligiblePostings today ps).length < minPostings) :
    measure ps opening changes today = unknownResult := by
  unfold measure
  dsimp only
  rw [ite_eq_left hfew]

/-- **Known-result invariants.** Whenever `measure` reports `known = true`, all evidence floors hold,
`rateDen > 0`, and `rateNum = totalMinor * 36500`. -/
theorem measure_known_invariants (ps : List Posting) (opening : Int) (changes : List Change)
    (today : Int) (hk : (measure ps opening changes today).known = true) :
    let r := measure ps opening changes today
    minPostings ≤ r.postings ∧ minDays ≤ r.days ∧ 0 < r.rateDen ∧ r.rateNum = r.totalMinor * 36500 := by
  unfold measure at hk ⊢
  dsimp only at hk ⊢
  split at hk
  · simp [unknownResult] at hk
  · rename_i h1
    split at hk
    · simp [unknownResult] at hk
    · rename_i h2
      split at hk
      · simp [unknownResult] at hk
      · rename_i h3
        rw [ite_eq_right h1, ite_eq_right h2, ite_eq_right h3]
        dsimp only
        refine ⟨by omega, by omega, by omega, by omega⟩

/-- **Unknown result or non-positive stated rate is never a shortfall.** -/
theorem isShortfall_unknown_or_zero (r : MeasureResult) (statedNum statedDen : Nat)
    (h : r.known = false ∨ statedNum = 0 ∨ statedDen = 0) :
    isShortfall r statedNum statedDen = false := by
  unfold isShortfall
  rcases h with h | h | h <;> simp [h]

/-- **Paying at least the stated rate is never a shortfall.** -/
theorem isShortfall_beating_false (r : MeasureResult) (statedNum statedDen : Nat)
    (hpos : 0 < statedNum ∧ 0 < r.rateDen)
    (hbeat : statedNum * r.rateDen ≤ r.rateNum * statedDen) :
    isShortfall r statedNum statedDen = false := by
  unfold isShortfall
  have hgt : ¬(4 * r.rateNum * statedDen ≤ 3 * statedNum * r.rateDen) := by
    have h1 : 4 * r.rateNum * statedDen = 4 * (r.rateNum * statedDen) := by ac_rfl
    have h2 : 3 * statedNum * r.rateDen = 3 * (statedNum * r.rateDen) := by ac_rfl
    have hprod : 0 < statedNum * r.rateDen := Nat.mul_pos hpos.1 hpos.2
    omega
  simp [hgt]

/-- **Shortfall is relative (scale invariant).** Multiplying both the realized rate and the stated
rate by the same positive factor `k` does not change `isShortfall`. -/
theorem isShortfall_scale_invariant (r : MeasureResult) (statedNum statedDen k : Nat) (hk : 0 < k) :
    isShortfall { r with rateNum := k * r.rateNum } (k * statedNum) statedDen =
      isShortfall r statedNum statedDen := by
  unfold isShortfall
  have hpos : (0 < k * statedNum) ↔ (0 < statedNum) := by
    constructor
    · intro h; exact Nat.pos_of_mul_pos_left h
    · intro h; exact Nat.mul_pos hk h
  have hineq : (4 * (k * r.rateNum) * statedDen ≤ 3 * (k * statedNum) * r.rateDen) ↔
      (4 * r.rateNum * statedDen ≤ 3 * statedNum * r.rateDen) := by
    have h1 : 4 * (k * r.rateNum) * statedDen = k * (4 * r.rateNum * statedDen) := by ac_rfl
    have h2 : 3 * (k * statedNum) * r.rateDen = k * (3 * statedNum * r.rateDen) := by ac_rfl
    rw [h1, h2]
    exact Nat.mul_le_mul_left_iff hk
  simp [hpos, hineq]

/-! ### 2. Idle cash opportunity cost (`idlecash.Evaluate`) -/

/-- Default idle threshold in minor units ($500.00 = 50000). Mirrors `idlecash.DefaultThresholdMinor`. -/
def defaultThreshold : Nat := 50000

/-- Maximum signed 64-bit integer (`math.MaxInt64`), used for saturation in `forgoneAnnualMinor`. -/
def maxInt64 : Nat := 2 ^ 63 - 1

/-- Inputs to `idlecash.Evaluate`. Benchmark APR percent is given as an exact non-negative fraction
`benchNum / benchDen` (with `benchNum = 0` or `benchDen = 0` representing disabled/non-positive/NaN). -/
structure IdleInputs where
  liquid : Int
  committed : Int
  benchNum : Nat
  benchDen : Nat
  threshold : Int
  deriving DecidableEq, Repr

/-- Breakdown produced by `idlecash.Evaluate`. -/
structure IdleResult where
  committedOut : Nat
  idle : Nat
  forgoneAnnual : Nat
  forgoneMonthly : Nat
  flag : Bool
  deriving DecidableEq, Repr

/-- Non-negative committed amount (`max 0 committed`). -/
def clampCommitted (committed : Int) : Nat :=
  if committed < 0 then 0 else committed.toNat

/-- Idle cash beyond committed obligations (`max 0 (liquid - committedOut)`). -/
def idleAmount (liquid committed : Int) : Nat :=
  let c := clampCommitted committed
  if liquid > (c : Int) then (liquid - (c : Int)).toNat else 0

/-- Forgone annual yield in minor units (`idle * benchNum / (benchDen * 100)`), capped at `maxInt64`. -/
def forgoneAnnual (idle benchNum benchDen : Nat) : Nat :=
  if idle = 0 || benchNum = 0 || benchDen = 0 then 0
  else min maxInt64 (idle * benchNum / (benchDen * 100))

/-- Exact idle-cash model mirroring `idlecash.Evaluate` and `forgoneAnnualMinor`. -/
def evaluateIdle (inp : IdleInputs) : IdleResult :=
  let committedOut := clampCommitted inp.committed
  let idle := idleAmount inp.liquid inp.committed
  let benchPos : Bool := decide (0 < inp.benchNum ∧ 0 < inp.benchDen)
  let annual := forgoneAnnual idle inp.benchNum inp.benchDen
  let monthly := annual / 12
  let flagged : Bool :=
    if inp.threshold < 0 then decide (0 < idle)
    else if inp.threshold = 0 then decide (defaultThreshold ≤ idle)
    else decide (inp.threshold.toNat ≤ idle)
  ⟨committedOut, idle, annual, monthly, flagged && benchPos⟩

/-- **Liquid conservation.** When `0 ≤ committed ≤ liquid`, `idle + committedOut = liquid`. -/
theorem idle_conservation (inp : IdleInputs) (hc : 0 ≤ inp.committed) (hle : inp.committed ≤ inp.liquid) :
    ((evaluateIdle inp).idle : Int) + ((evaluateIdle inp).committedOut : Int) = inp.liquid := by
  unfold evaluateIdle idleAmount clampCommitted
  have hnc : ¬(inp.committed < 0) := by omega
  simp only [hnc, ↓reduceIte]
  split <;> omega

/-- **Exact floor bounds on forgone annual yield** (when uncapped below `maxInt64`). -/
theorem forgoneAnnual_bounds (inp : IdleInputs)
    (hb : 0 < inp.benchNum ∧ 0 < inp.benchDen)
    (hcap : (evaluateIdle inp).idle * inp.benchNum < maxInt64 * (inp.benchDen * 100)) :
    (evaluateIdle inp).forgoneAnnual * (inp.benchDen * 100) ≤ (evaluateIdle inp).idle * inp.benchNum ∧
    (evaluateIdle inp).idle * inp.benchNum < ((evaluateIdle inp).forgoneAnnual + 1) * (inp.benchDen * 100) := by
  have hd : 0 < inp.benchDen * 100 := by omega
  have hbn : inp.benchNum ≠ 0 := by omega
  have hbd : inp.benchDen ≠ 0 := by omega
  unfold evaluateIdle forgoneAnnual at hcap ⊢
  dsimp only at hcap ⊢
  by_cases hi : idleAmount inp.liquid inp.committed = 0
  · simp [hi]; omega
  · simp only [hi, hbn, hbd, decide_false, Bool.or_false, Bool.false_eq_true, ↓reduceIte]
    have hlt : idleAmount inp.liquid inp.committed * inp.benchNum / (inp.benchDen * 100) < maxInt64 :=
      (Nat.div_lt_iff_lt_mul hd).mpr hcap
    rw [Nat.min_eq_right (Nat.le_of_lt hlt)]
    exact ⟨Nat.div_mul_le_self _ _, by rw [Nat.add_mul, Nat.one_mul]; exact Nat.lt_div_mul_add hd⟩

/-- **Monthly forgone yield never overstates annual.** -/
theorem forgoneMonthly_bounds (inp : IdleInputs) :
    12 * (evaluateIdle inp).forgoneMonthly ≤ (evaluateIdle inp).forgoneAnnual ∧
    (evaluateIdle inp).forgoneAnnual < 12 * ((evaluateIdle inp).forgoneMonthly + 1) := by
  unfold evaluateIdle
  dsimp only
  omega

/-- **Zero benchmark disables forgone yield and flag.** -/
theorem evaluateIdle_zero_bench (inp : IdleInputs) (hb : inp.benchNum = 0 ∨ inp.benchDen = 0) :
    (evaluateIdle inp).forgoneAnnual = 0 ∧
    (evaluateIdle inp).forgoneMonthly = 0 ∧
    (evaluateIdle inp).flag = false := by
  unfold evaluateIdle forgoneAnnual
  rcases hb with h | h <;> simp [h]

/-- **Zero idle cash is never flagged**, even with a negative threshold. -/
theorem evaluateIdle_zero_idle (inp : IdleInputs) (hle : inp.liquid ≤ max 0 inp.committed) :
    (evaluateIdle inp).idle = 0 ∧
    (evaluateIdle inp).forgoneAnnual = 0 ∧
    (evaluateIdle inp).forgoneMonthly = 0 ∧
    (evaluateIdle inp).flag = false := by
  have hidle : idleAmount inp.liquid inp.committed = 0 := by
    unfold idleAmount clampCommitted
    by_cases hc : inp.committed < 0
    · simp only [hc, ↓reduceIte]; split <;> omega
    · simp only [hc, ↓reduceIte]; split <;> omega
  unfold evaluateIdle forgoneAnnual
  simp only [hidle]
  refine ⟨by simp, by simp, by simp, ?_⟩
  by_cases ht : inp.threshold < 0
  · simp [ht]
  · by_cases ht0 : inp.threshold = 0
    · simp [ht0, defaultThreshold]
    · have hpos : ¬(inp.threshold.toNat ≤ 0) := by omega
      simp [ht, ht0, hpos]

/-- **Monotonicity in liquid cash.** More liquid cash never reduces idle cash or forgone yield. -/
theorem evaluateIdle_mono_liquid (inp : IdleInputs) {l1 l2 : Int} (h : l1 ≤ l2) :
    (evaluateIdle { inp with liquid := l1 }).idle ≤ (evaluateIdle { inp with liquid := l2 }).idle ∧
    (evaluateIdle { inp with liquid := l1 }).forgoneAnnual ≤ (evaluateIdle { inp with liquid := l2 }).forgoneAnnual ∧
    (evaluateIdle { inp with liquid := l1 }).forgoneMonthly ≤ (evaluateIdle { inp with liquid := l2 }).forgoneMonthly := by
  have hidle : idleAmount l1 inp.committed ≤ idleAmount l2 inp.committed := by
    unfold idleAmount
    by_cases h1 : l1 > (clampCommitted inp.committed : Int) <;>
    by_cases h2 : l2 > (clampCommitted inp.committed : Int)
    · simp only [h1, h2, ↓reduceIte]; omega
    · omega
    · simp only [h1, h2, ↓reduceIte]; exact Nat.zero_le _
    · simp only [h1, h2, ↓reduceIte]; exact Nat.le_refl _
  have hann : forgoneAnnual (idleAmount l1 inp.committed) inp.benchNum inp.benchDen ≤
      forgoneAnnual (idleAmount l2 inp.committed) inp.benchNum inp.benchDen := by
    unfold forgoneAnnual
    by_cases h0 : inp.benchNum = 0 ∨ inp.benchDen = 0
    · rcases h0 with h0 | h0 <;> simp [h0]
    · obtain ⟨hbn, hbd⟩ : inp.benchNum ≠ 0 ∧ inp.benchDen ≠ 0 := by omega
      by_cases hi1 : idleAmount l1 inp.committed = 0
      · simp [hi1]
      · have hi2 : idleAmount l2 inp.committed ≠ 0 := by omega
        simp only [hi1, hi2, hbn, hbd, decide_false, Bool.or_false, Bool.false_eq_true, ↓reduceIte]
        have hdiv := Nat.div_le_div_right (c := inp.benchDen * 100) (Nat.mul_le_mul_right inp.benchNum hidle)
        omega
  exact ⟨hidle, hann, Nat.div_le_div_right hann⟩

/-- **Antitonicity in committed cash.** Higher committed obligations never increase idle cash or
forgone yield. -/
theorem evaluateIdle_anti_committed (inp : IdleInputs) {c1 c2 : Int} (h : c1 ≤ c2) :
    (evaluateIdle { inp with committed := c2 }).idle ≤ (evaluateIdle { inp with committed := c1 }).idle := by
  have hclamp : clampCommitted c1 ≤ clampCommitted c2 := by
    unfold clampCommitted
    by_cases h1 : c1 < 0 <;> by_cases h2 : c2 < 0 <;> simp only [h1, h2, ↓reduceIte] <;> omega
  unfold evaluateIdle idleAmount
  dsimp only
  by_cases h2 : inp.liquid > (clampCommitted c2 : Int) <;>
  by_cases h1 : inp.liquid > (clampCommitted c1 : Int)
  · simp only [h1, h2, ↓reduceIte]; omega
  · omega
  · simp only [h1, h2, ↓reduceIte]; exact Nat.zero_le _
  · simp only [h1, h2, ↓reduceIte]; exact Nat.le_refl _

end CashFlux.YieldChecks
