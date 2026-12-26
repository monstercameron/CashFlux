/-
SPDX-License-Identifier: MIT

Virtual spare-change round-ups, accrual over transaction streams, observed monthly rate, and goal
acceleration in exact integer minor units.
Go: internal/roundups (Delta, ExpenseDelta, Accrue, AccrueStep, MonthlyRateCents, MonthsSooner,
Rule.Waiting).
-/
namespace CashFlux.RoundUps

/-! ### Single-amount round-up math -/

/-- Spare-change minor units needed to round a non-negative spend `spent` up to the next multiple
of `step`. Returns `0` when `step = 0` or `spent` is already an exact multiple of `step`. -/
def roundUpNat (spent step : Nat) : Nat :=
  if step = 0 then 0
  else if spent % step = 0 then 0
  else step - spent % step

/-- Spare-change minor units needed to round the magnitude of signed minor-unit `amount` up to the
next multiple of `step`. Exact multiples and non-positive steps return `0`.
Matches `roundups.Delta`. -/
def roundUp (amount step : Int) : Int :=
  if step ≤ 0 then 0
  else (roundUpNat amount.natAbs step.natAbs : Int)

/-- **Strict upper bound on natural round-up.** For every positive `step`, the added spare change
is strictly less than one full step (`0 ≤ roundUpNat spent step < step`). -/
theorem roundUpNat_bounds (spent step : Nat) (h : 0 < step) :
    roundUpNat spent step < step := by
  unfold roundUpNat
  rw [ite_eq_right (by omega)]
  by_cases hz : spent % step = 0
  · rw [ite_eq_left hz]
    exact h
  · rw [ite_eq_right hz]
    have hmod := Nat.mod_lt spent h
    omega

/-- **Exact multiple.** Adding the round-up delta to `spent` produces an exact multiple of `step`. -/
theorem roundUpNat_reaches (spent step : Nat) (h : 0 < step) :
    (spent + roundUpNat spent step) % step = 0 := by
  unfold roundUpNat
  rw [ite_eq_right (by omega)]
  by_cases hz : spent % step = 0
  · rw [ite_eq_left hz, Nat.add_zero]
    exact hz
  · rw [ite_eq_right hz]
    have hmod := Nat.mod_lt spent h
    have whole : spent + (step - spent % step) = step * (spent / step + 1) := by
      have := Nat.div_add_mod spent step
      rw [Nat.mul_add, Nat.mul_one]
      omega
    rw [whole, Nat.mul_mod_right]

/-- **Zero on exact multiples.** A spend already divisible by `step` adds no spare change. -/
theorem roundUpNat_exact_zero (spent step : Nat) (h : spent % step = 0) :
    roundUpNat spent step = 0 := by
  unfold roundUpNat
  by_cases hs : step = 0
  · rw [ite_eq_left hs]
  · rw [ite_eq_right hs, ite_eq_left h]

/-- For a positive `step`, the round-up delta is zero if and only if `spent` is already a multiple
of `step`. -/
theorem roundUpNat_zero_iff (spent step : Nat) (h : 0 < step) :
    roundUpNat spent step = 0 ↔ spent % step = 0 := by
  constructor
  · intro hz
    unfold roundUpNat at hz
    rw [ite_eq_right (by omega)] at hz
    by_cases hm : spent % step = 0
    · exact hm
    · rw [ite_eq_right hm] at hz
      have hmod := Nat.mod_lt spent h
      omega
  · exact roundUpNat_exact_zero spent step

/-- **Idempotence.** Rounding an already-rounded amount adds zero. -/
theorem roundUpNat_idempotent (spent step : Nat) (h : 0 < step) :
    roundUpNat (spent + roundUpNat spent step) step = 0 :=
  roundUpNat_exact_zero (spent + roundUpNat spent step) step (roundUpNat_reaches spent step h)

/-- Non-positive steps always return zero. -/
theorem roundUp_nonpos_step (amount step : Int) (h : step ≤ 0) :
    roundUp amount step = 0 := by
  unfold roundUp
  rw [ite_eq_left h]

/-- **Signed round-up bounds.** For every positive `step` and any signed `amount` (including
`-2^63`), `0 ≤ roundUp amount step < step`. -/
theorem roundUp_bounds (amount step : Int) (h : 0 < step) :
    0 ≤ roundUp amount step ∧ roundUp amount step < step := by
  have hs : 0 < step.natAbs := by omega
  have hlt := roundUpNat_bounds amount.natAbs step.natAbs hs
  unfold roundUp
  rw [ite_eq_right (by omega)]
  omega

/-- Round-up spare change is never negative, for any `amount` and `step`. -/
theorem roundUp_nonneg (amount step : Int) : 0 ≤ roundUp amount step := by
  unfold roundUp
  by_cases h : step ≤ 0
  · rw [ite_eq_left h]
    omega
  · rw [ite_eq_right h]
    omega

/-- **Sign symmetry.** Rounding depends only on the magnitude of `amount`. -/
theorem roundUp_neg (amount step : Int) : roundUp (-amount) step = roundUp amount step := by
  unfold roundUp
  rw [Int.natAbs_neg]

/-- Zero amount always rounds up by zero. -/
theorem roundUp_zero (step : Int) : roundUp 0 step = 0 := by
  unfold roundUp
  by_cases h : step ≤ 0
  · rw [ite_eq_left h]
  · rw [ite_eq_right h]
    have h0 : roundUpNat (0 : Int).natAbs step.natAbs = 0 :=
      roundUpNat_exact_zero 0 step.natAbs (Nat.zero_mod step.natAbs)
    rw [h0]
    rfl

/-- A 0-decimal currency (`step = 1`, e.g. JPY) always produces zero spare change. -/
theorem roundUp_step_one (amount : Int) : roundUp amount 1 = 0 := by
  unfold roundUp
  rw [ite_eq_right (by omega)]
  have h0 : roundUpNat amount.natAbs (1 : Int).natAbs = 0 :=
    roundUpNat_exact_zero amount.natAbs 1 (by omega)
  rw [h0]
  rfl

/-- **Zero on signed exact multiples.** Any integer multiple `k * step` produces zero spare change. -/
theorem roundUp_multiple_zero (k step : Int) : roundUp (k * step) step = 0 := by
  unfold roundUp
  by_cases h : step ≤ 0
  · rw [ite_eq_left h]
  · rw [ite_eq_right h]
    have hmod : (k * step).natAbs % step.natAbs = 0 := by
      rw [Int.natAbs_mul, Nat.mul_comm, Nat.mul_mod_right]
    rw [roundUpNat_exact_zero _ _ hmod]
    rfl

/-- Adding the round-up delta to `|amount|` always yields an exact multiple of `step`. -/
theorem roundUp_reaches_nat (amount step : Int) (h : 0 < step) :
    (amount.natAbs + (roundUp amount step).natAbs) % step.natAbs = 0 := by
  have hs : 0 < step.natAbs := by omega
  unfold roundUp
  rw [ite_eq_right (by omega), Int.natAbs_natCast]
  exact roundUpNat_reaches amount.natAbs step.natAbs hs

/-- **Exact multiple for non-negative amounts.** For `0 ≤ amount` and `0 < step`,
`amount + roundUp amount step` is an exact integer multiple of `step`. -/
theorem roundUp_reaches_nonneg (amount step : Int) (ha : 0 ≤ amount) (h : 0 < step) :
    ∃ k : Nat, amount + roundUp amount step = (k : Int) * step := by
  have hs : 0 < step.natAbs := by omega
  have hreach := roundUpNat_reaches amount.natAbs step.natAbs hs
  have hdm := Nat.div_add_mod (amount.natAbs + roundUpNat amount.natAbs step.natAbs) step.natAbs
  rw [hreach, Nat.add_zero] at hdm
  refine ⟨(amount.natAbs + roundUpNat amount.natAbs step.natAbs) / step.natAbs, ?_⟩
  have hcast :
      ((step.natAbs * ((amount.natAbs + roundUpNat amount.natAbs step.natAbs) / step.natAbs) : Nat) : Int) =
      ((amount.natAbs + roundUpNat amount.natAbs step.natAbs : Nat) : Int) :=
    congrArg (fun n : Nat => (n : Int)) hdm
  rw [Int.natCast_mul, Int.natCast_add] at hcast
  have ha' : (amount.natAbs : Int) = amount := by omega
  have hs' : (step.natAbs : Int) = step := by omega
  unfold roundUp
  rw [ite_eq_right (by omega)]
  rw [ha', hs', Int.mul_comm] at hcast
  exact hcast.symm

/-- **Exact multiple for signed expenses.** For `amount ≤ 0` and `0 < step`, rounding the expense
further away from zero (`amount - roundUp amount step`) lands on an exact multiple of `step`. -/
theorem roundUp_reaches_expense (amount step : Int) (ha : amount ≤ 0) (h : 0 < step) :
    ∃ k : Nat, amount - roundUp amount step = -((k : Int) * step) := by
  obtain ⟨k, hk⟩ := roundUp_reaches_nonneg (-amount) step (by omega) h
  rw [roundUp_neg] at hk
  exact ⟨k, by omega⟩

/-! ### Signed expense round-ups and non-expense exclusion -/

/-- Spare change accrued by a signed transaction amount at rounding granularity `step`.
Only negative amounts (expenses) accrue spare change; income (`amount > 0`) and zero return `0`.
Matches `roundups.ExpenseDelta`. -/
def expenseRoundUp (amount step : Int) : Int :=
  if amount < 0 then roundUp amount step else 0

theorem expenseRoundUp_nonneg (amount step : Int) : 0 ≤ expenseRoundUp amount step := by
  unfold expenseRoundUp
  by_cases h : amount < 0
  · rw [ite_eq_left h]
    exact roundUp_nonneg amount step
  · rw [ite_eq_right h]
    omega

/-- **Expense round-up bounds.** For `0 < step`, `0 ≤ expenseRoundUp amount step < step`. -/
theorem expenseRoundUp_bounds (amount step : Int) (h : 0 < step) :
    0 ≤ expenseRoundUp amount step ∧ expenseRoundUp amount step < step := by
  unfold expenseRoundUp
  by_cases ha : amount < 0
  · rw [ite_eq_left ha]
    exact roundUp_bounds amount step h
  · rw [ite_eq_right ha]
    omega

/-- **Non-expense exclusion.** Income (`amount > 0`) and zero never accrue spare change. -/
theorem expenseRoundUp_excludes_nonexpense (amount step : Int) (h : 0 ≤ amount) :
    expenseRoundUp amount step = 0 := by
  unfold expenseRoundUp
  rw [ite_eq_right (by omega)]

/-- Exact multiples accrue zero spare change even when negative. -/
theorem expenseRoundUp_multiple_zero (k step : Int) :
    expenseRoundUp (k * step) step = 0 := by
  unfold expenseRoundUp
  by_cases h : k * step < 0
  · rw [ite_eq_left h]
    exact roundUp_multiple_zero k step
  · rw [ite_eq_right h]

/-- Rounding an expense magnitude up by `expenseRoundUp` lands on an exact multiple of `step`. -/
theorem expenseRoundUp_reaches (amount step : Int) (ha : amount < 0) (h : 0 < step) :
    ∃ k : Nat, -amount + expenseRoundUp amount step = (k : Int) * step := by
  unfold expenseRoundUp
  rw [ite_eq_left ha]
  obtain ⟨k, hk⟩ := roundUp_reaches_nonneg (-amount) step (by omega) h
  rw [roundUp_neg] at hk
  exact ⟨k, hk⟩

/-! ### Transaction-stream accrual, sum conservation, and bounds -/

/-- A transaction entry as seen by spare-change round-up accrual.
`amount` is signed minor units (`< 0` for expenses).
`included` captures non-amount eligibility checks (not a transfer, not a balance checkpoint,
participating account, inside the window, and not refund-paired or already counted). -/
structure Txn where
  amount : Int
  included : Bool
  deriving DecidableEq, Repr

/-- Spare change contributed by one transaction under step size `step`. -/
def txnRoundUp (step : Int) (t : Txn) : Int :=
  if t.included then expenseRoundUp t.amount step else 0

/-- Positive spare-change contributions emitted by the accrual pass (exact multiples, non-expenses,
and excluded transactions are omitted). -/
def contributions (step : Int) : List Txn → List Int
  | [] => []
  | t :: rest =>
    if 0 < txnRoundUp step t then txnRoundUp step t :: contributions step rest
    else contributions step rest

/-- Total spare change accrued across `txns` at rounding granularity `step`. -/
def accrueTotal (step : Int) (txns : List Txn) : Int :=
  (txns.map (txnRoundUp step)).sum

theorem txnRoundUp_nonneg (step : Int) (t : Txn) : 0 ≤ txnRoundUp step t := by
  unfold txnRoundUp
  cases t.included
  · simp only [Bool.false_eq_true, ite_false]
    omega
  · simp only [ite_true]
    exact expenseRoundUp_nonneg t.amount step

theorem txnRoundUp_bounds (step : Int) (h : 0 < step) (t : Txn) :
    0 ≤ txnRoundUp step t ∧ txnRoundUp step t < step := by
  unfold txnRoundUp
  cases t.included
  · simp only [Bool.false_eq_true, ite_false]
    omega
  · simp only [ite_true]
    exact expenseRoundUp_bounds t.amount step h

theorem txnRoundUp_excluded (step : Int) (t : Txn) (h : t.included = false) :
    txnRoundUp step t = 0 := by
  unfold txnRoundUp
  simp only [h, Bool.false_eq_true, ite_false]

theorem txnRoundUp_nonexpense (step : Int) (t : Txn) (h : 0 ≤ t.amount) :
    txnRoundUp step t = 0 := by
  unfold txnRoundUp
  cases t.included
  · simp only [Bool.false_eq_true, ite_false]
  · simp only [ite_true]
    exact expenseRoundUp_excludes_nonexpense t.amount step h

/-- **Non-negativity across a transaction stream.** The accrued jar total is never negative. -/
theorem accrueTotal_nonneg (step : Int) (txns : List Txn) :
    0 ≤ accrueTotal step txns := by
  induction txns with
  | nil => simp [accrueTotal]
  | cons t rest ih =>
    have ht := txnRoundUp_nonneg step t
    unfold accrueTotal at *
    simp only [List.map_cons, List.sum_cons]
    omega

/-- **Sum conservation.** Omitting zero-delta entries changes nothing: the accrued jar total equals
the exact sum of the emitted positive contributions. -/
theorem accrueTotal_eq_contributions_sum (step : Int) (txns : List Txn) :
    accrueTotal step txns = (contributions step txns).sum := by
  induction txns with
  | nil => rfl
  | cons t rest ih =>
    have hnn := txnRoundUp_nonneg step t
    unfold accrueTotal at *
    simp only [List.map_cons, List.sum_cons, contributions]
    by_cases hpos : 0 < txnRoundUp step t
    · rw [ite_eq_left hpos, List.sum_cons, ih]
    · rw [ite_eq_right hpos, ← ih]
      omega

/-- **Additive conservation across transaction windows.** Accruing over concatenated streams equals
the sum of accruing each stream separately. -/
theorem accrueTotal_append (step : Int) (xs ys : List Txn) :
    accrueTotal step (xs ++ ys) = accrueTotal step xs + accrueTotal step ys := by
  unfold accrueTotal
  simp only [List.map_append, List.sum_append]

/-- Every emitted contribution is strictly positive and strictly below `step` when `0 < step`. -/
theorem contributions_bounds (step : Int) (txns : List Txn) (d : Int)
    (hd : d ∈ contributions step txns) :
    0 < d ∧ (0 < step → d < step) := by
  induction txns with
  | nil => simp [contributions] at hd
  | cons t rest ih =>
    simp only [contributions] at hd
    by_cases hpos : 0 < txnRoundUp step t
    · rw [ite_eq_left hpos] at hd
      rcases List.mem_cons.mp hd with rfl | hrest
      · exact ⟨hpos, fun hs => (txnRoundUp_bounds step hs t).2⟩
      · exact ih hrest
    · rw [ite_eq_right hpos] at hd
      exact ih hd

/-- The number of emitted contributions never exceeds the number of input transactions. -/
theorem contributions_length_le (step : Int) (txns : List Txn) :
    (contributions step txns).length ≤ txns.length := by
  induction txns with
  | nil => exact Nat.le_refl 0
  | cons t rest ih =>
    simp only [contributions, List.length_cons]
    by_cases hpos : 0 < txnRoundUp step t
    · rw [ite_eq_left hpos, List.length_cons]
      omega
    · rw [ite_eq_right hpos]
      omega

/-- **Per-contribution upper bound.** The accrued total is at most `count * (step - 1)`. -/
theorem contributions_upper_bound (step : Int) (h : 0 < step) (txns : List Txn) :
    accrueTotal step txns ≤ ((contributions step txns).length : Int) * (step - 1) := by
  induction txns with
  | nil => simp [accrueTotal, contributions]
  | cons t rest ih =>
    obtain ⟨hnn, hlt⟩ := txnRoundUp_bounds step h t
    unfold accrueTotal at *
    simp only [List.map_cons, List.sum_cons, contributions]
    by_cases hpos : 0 < txnRoundUp step t
    · rw [ite_eq_left hpos, List.length_cons]
      push_cast
      rw [Int.add_mul, Int.one_mul]
      omega
    · rw [ite_eq_right hpos]
      omega

/-- **Stream upper bound.** The accrued total is at most `txns.length * (step - 1)`. -/
theorem accrueTotal_upper_bound (step : Int) (h : 0 < step) (txns : List Txn) :
    accrueTotal step txns ≤ (txns.length : Int) * (step - 1) := by
  induction txns with
  | nil => simp [accrueTotal]
  | cons t rest ih =>
    have hlt := (txnRoundUp_bounds step h t).2
    unfold accrueTotal at *
    simp only [List.map_cons, List.sum_cons, List.length_cons]
    push_cast
    rw [Int.add_mul, Int.one_mul]
    omega

/-- Non-positive steps accrue zero across any transaction stream. -/
theorem accrueTotal_nonpos_step (step : Int) (h : step ≤ 0) (txns : List Txn) :
    accrueTotal step txns = 0 := by
  induction txns with
  | nil => simp [accrueTotal]
  | cons t rest ih =>
    have ht : txnRoundUp step t = 0 := by
      unfold txnRoundUp expenseRoundUp
      cases t.included
      · simp only [Bool.false_eq_true, ite_false]
      · simp only [ite_true]
        by_cases ha : t.amount < 0
        · rw [ite_eq_left ha]
          exact roundUp_nonpos_step t.amount step h
        · rw [ite_eq_right ha]
    unfold accrueTotal at *
    simp only [List.map_cons, List.sum_cons, ht, ih]
    omega

/-- Step size 1 (0-decimal currencies) accrues zero across any transaction stream. -/
theorem accrueTotal_step_one (txns : List Txn) :
    accrueTotal 1 txns = 0 := by
  induction txns with
  | nil => simp [accrueTotal]
  | cons t rest ih =>
    have ht : txnRoundUp 1 t = 0 := by
      unfold txnRoundUp expenseRoundUp
      cases t.included
      · simp only [Bool.false_eq_true, ite_false]
      · simp only [ite_true]
        by_cases ha : t.amount < 0
        · rw [ite_eq_left ha]
          exact roundUp_step_one t.amount
        · rw [ite_eq_right ha]
    unfold accrueTotal at *
    simp only [List.map_cons, List.sum_cons, ht, ih]
    omega

/-- Inserting a non-expense leaves the accrued total unchanged. -/
theorem accrueTotal_skip_nonexpense (step : Int) (t : Txn) (rest : List Txn) (h : 0 ≤ t.amount) :
    accrueTotal step (t :: rest) = accrueTotal step rest := by
  unfold accrueTotal
  simp only [List.map_cons, List.sum_cons, txnRoundUp_nonexpense step t h]
  omega

/-- Inserting an excluded transaction (transfer, checkpoint, outside window, or refund-paired)
leaves the accrued total unchanged. -/
theorem accrueTotal_skip_excluded (step : Int) (t : Txn) (rest : List Txn) (h : t.included = false) :
    accrueTotal step (t :: rest) = accrueTotal step rest := by
  unfold accrueTotal
  simp only [List.map_cons, List.sum_cons, txnRoundUp_excluded step t h]
  omega

/-! ### Observed monthly rate and goal acceleration -/

/-- Minimum observation window in days before projecting a monthly round-up rate (`MinRateDays`). -/
def minRateDays : Nat := 60

/-- Minimum number of contributing transactions required (`MinRateDays / 10 = 6`). -/
def minRateCount : Nat := 6

/-- Observed monthly spare-change rate in minor units (`total * 30 / days`), or `0` when the
window is too short, the jar is empty, or there are too few contributions.
Matches `Accrual.MonthlyRateCents`. -/
def monthlyRate (total : Int) (count days : Nat) : Int :=
  if days < minRateDays ∨ total ≤ 0 ∨ count < minRateCount then 0
  else ((total.natAbs * 30 / days : Nat) : Int)

/-- **Observed monthly rate bounds.** Because at least 60 days of history are required, the
projected 30-day rate is always non-negative and at most half the observed jar total (so it never
exceeds the int64 range of `total`). -/
theorem monthlyRate_bounds (total : Int) (count days : Nat) (ht : 0 ≤ total) :
    0 ≤ monthlyRate total count days ∧ 2 * monthlyRate total count days ≤ total := by
  unfold monthlyRate
  by_cases h : days < minRateDays ∨ total ≤ 0 ∨ count < minRateCount
  · rw [ite_eq_left h]
    omega
  · rw [ite_eq_right h]
    have hdays : 60 ≤ days := by
      unfold minRateDays at h
      omega
    have hdm := Nat.div_add_mod (total.natAbs * 30) days
    have h60 : 60 * (total.natAbs * 30 / days) ≤ days * (total.natAbs * 30 / days) :=
      Nat.mul_le_mul_right (total.natAbs * 30 / days) hdays
    have hle : 2 * (total.natAbs * 30 / days) ≤ total.natAbs := by omega
    omega

/-- Ceiling division for positive natural numbers (`ceil(a / b)`). -/
def ceilDivNat (a b : Nat) : Nat :=
  if a = 0 ∨ b = 0 then 0 else (a - 1) / b + 1

/-- Whole months earlier a goal lands when `rate` is added to `monthly` for `remaining` minor
units. Matches `roundups.MonthsSooner`. -/
def monthsSooner (remaining monthly rate : Int) : Nat :=
  if remaining ≤ 0 ∨ monthly ≤ 0 ∨ rate ≤ 0 then 0
  else ceilDivNat remaining.natAbs monthly.natAbs -
    ceilDivNat remaining.natAbs (monthly.natAbs + rate.natAbs)

theorem ceilDivNat_pos (a b : Nat) (ha : 0 < a) (hb : 0 < b) :
    1 ≤ ceilDivNat a b := by
  unfold ceilDivNat
  rw [ite_eq_right (by omega)]
  exact Nat.le_add_left 1 _

/-- Exact specification of ceiling division for positive `a` and `b`. -/
theorem ceilDivNat_spec (a b : Nat) (ha : 0 < a) (hb : 0 < b) :
    (ceilDivNat a b - 1) * b < a ∧ a ≤ ceilDivNat a b * b := by
  unfold ceilDivNat
  rw [ite_eq_right (by omega)]
  have hdm := Nat.div_add_mod (a - 1) b
  have hmod := Nat.mod_lt (a - 1) hb
  have h1 : ((a - 1) / b + 1 - 1) * b = b * ((a - 1) / b) := by
    rw [Nat.add_sub_cancel, Nat.mul_comm]
  have h2 : ((a - 1) / b + 1) * b = b * ((a - 1) / b) + b := by
    rw [Nat.mul_comm, Nat.mul_add, Nat.mul_one]
  rw [h1, h2]
  omega

/-- A larger monthly contribution never takes more months to reach the same goal. -/
theorem ceilDivNat_anti_mono (a b1 b2 : Nat) (hb1 : 0 < b1) (hle : b1 ≤ b2) :
    ceilDivNat a b2 ≤ ceilDivNat a b1 := by
  by_cases ha : a = 0
  · subst ha
    unfold ceilDivNat
    rw [ite_eq_left (Or.inl rfl), ite_eq_left (Or.inl rfl)]
    exact Nat.le_refl 0
  · have ha' : 0 < a := by omega
    have hb2 : 0 < b2 := by omega
    obtain ⟨hlo2, _⟩ := ceilDivNat_spec a b2 ha' hb2
    obtain ⟨_, hhi1⟩ := ceilDivNat_spec a b1 ha' hb1
    have hmul : ceilDivNat a b1 * b1 ≤ ceilDivNat a b1 * b2 :=
      Nat.mul_le_mul_left (ceilDivNat a b1) hle
    have hlt : (ceilDivNat a b2 - 1) * b2 < ceilDivNat a b1 * b2 := by omega
    have hdiv : ceilDivNat a b2 - 1 < ceilDivNat a b1 := by
      by_cases hge : ceilDivNat a b1 ≤ ceilDivNat a b2 - 1
      · have := Nat.mul_le_mul_right b2 hge
        omega
      · omega
    omega

/-- **Exact acceleration accounting.** The months saved plus the accelerated duration equal the
original duration (`monthsSooner + after = before`). -/
theorem monthsSooner_add_after (remaining monthly rate : Int)
    (hr : 0 < remaining) (hm : 0 < monthly) (hk : 0 < rate) :
    monthsSooner remaining monthly rate +
        ceilDivNat remaining.natAbs (monthly.natAbs + rate.natAbs) =
      ceilDivNat remaining.natAbs monthly.natAbs := by
  unfold monthsSooner
  rw [ite_eq_right (by omega)]
  have hle := ceilDivNat_anti_mono remaining.natAbs monthly.natAbs
    (monthly.natAbs + rate.natAbs) (by omega) (by omega)
  omega

/-- **Positive remaining duration.** Even with an arbitrarily large round-up rate, a goal with a
positive remaining balance still takes at least 1 month, so `monthsSooner < before`. -/
theorem monthsSooner_lt_before (remaining monthly rate : Int)
    (hr : 0 < remaining) (hm : 0 < monthly) (hk : 0 < rate) :
    monthsSooner remaining monthly rate < ceilDivNat remaining.natAbs monthly.natAbs := by
  unfold monthsSooner
  rw [ite_eq_right (by omega)]
  have hbefore := ceilDivNat_pos remaining.natAbs monthly.natAbs (by omega) (by omega)
  have hafter := ceilDivNat_pos remaining.natAbs (monthly.natAbs + rate.natAbs) (by omega) (by omega)
  omega

end CashFlux.RoundUps
