/-
SPDX-License-Identifier: MIT

Virtual spare-change round-ups for live functions in internal/roundups (verified linked into
cmd/cashflux-web): Delta / upToWhole and Rule.Waiting.
-/
namespace CashFlux.RoundUps

/-! ### Single-amount round-up math (`roundups.Delta`, `roundups.upToWhole`) -/

/-- Spare-change minor units needed to round a non-negative spend `spent` up to the next multiple
of `step`. Returns `0` when `step = 0` or `spent` is already an exact multiple of `step`. -/
def roundUpNat (spent step : Nat) : Nat :=
  if step = 0 then 0
  else if spent % step = 0 then 0
  else step - spent % step

/-- Spare-change minor units needed to round the magnitude of signed minor-unit `amount` up to the
next multiple of `step`. Exact multiples and non-positive steps return `0`.
Matches `roundups.Delta` and `roundups.upToWhole`. -/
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

/-- **Exact multiple for signed expenses.** For `amount ≤ 0` and `0 < step`, rounding the expense
further away from zero (`amount - roundUp amount step`) lands on an exact multiple of `step`. -/
theorem roundUp_reaches_expense (amount step : Int) (ha : amount ≤ 0) (h : 0 < step) :
    ∃ k : Nat, amount - roundUp amount step = -((k : Int) * step) := by
  have hs : 0 < step.natAbs := by omega
  have hreach := roundUpNat_reaches (-amount).natAbs step.natAbs hs
  have hdm := Nat.div_add_mod ((-amount).natAbs + roundUpNat (-amount).natAbs step.natAbs) step.natAbs
  rw [hreach, Nat.add_zero] at hdm
  refine ⟨((-amount).natAbs + roundUpNat (-amount).natAbs step.natAbs) / step.natAbs, ?_⟩
  have hcast :
      ((step.natAbs * (((-amount).natAbs + roundUpNat (-amount).natAbs step.natAbs) / step.natAbs) : Nat) : Int) =
      (((-amount).natAbs + roundUpNat (-amount).natAbs step.natAbs : Nat) : Int) :=
    congrArg (fun n : Nat => (n : Int)) hdm
  rw [Int.natCast_mul, Int.natCast_add] at hcast
  have ha' : ((-amount).natAbs : Int) = -amount := by omega
  have hs' : (step.natAbs : Int) = step := by omega
  rw [← roundUp_neg]
  unfold roundUp
  rw [ite_eq_right (by omega)]
  rw [ha', hs', Int.mul_comm] at hcast
  omega

/-! ### Waiting spare-change stream (`Rule.Waiting`) -/

/-- A transaction entry as seen by `Rule.Waiting`.
`amount` is signed minor units (`< 0` for expenses).
`included` captures non-amount eligibility checks (inside `[from, today]`, participating account,
not a balance checkpoint, not refunded, and not already counted on `from`). -/
structure Txn where
  amount : Int
  included : Bool
  deriving DecidableEq, Repr

/-- Spare change contributed by one transaction under `Rule.Waiting` at currency unit `step`.
Only negative amounts (expenses) on eligible transactions accrue spare change. -/
def waitingDelta (step : Int) (t : Txn) : Int :=
  if t.included && decide (t.amount < 0) then roundUp t.amount step else 0

/-- Positive spare-change amounts emitted by `Rule.Waiting`. -/
def waitingChange (step : Int) : List Txn → List Int
  | [] => []
  | t :: rest =>
    if 0 < waitingDelta step t then waitingDelta step t :: waitingChange step rest
    else waitingChange step rest

/-- Total spare change across `txns` under `Rule.Waiting`. -/
def waitingTotal (step : Int) (txns : List Txn) : Int :=
  (txns.map (waitingDelta step)).sum

theorem waitingDelta_nonneg (step : Int) (t : Txn) : 0 ≤ waitingDelta step t := by
  unfold waitingDelta
  split
  · exact roundUp_nonneg t.amount step
  · omega

theorem waitingDelta_bounds (step : Int) (h : 0 < step) (t : Txn) :
    0 ≤ waitingDelta step t ∧ waitingDelta step t < step := by
  unfold waitingDelta
  split
  · exact roundUp_bounds t.amount step h
  · omega

/-- **Sum conservation.** Omitting zero-delta entries changes nothing: the total waiting spare
change equals the exact sum of the emitted positive amounts. -/
theorem waitingTotal_eq_change_sum (step : Int) (txns : List Txn) :
    waitingTotal step txns = (waitingChange step txns).sum := by
  induction txns with
  | nil => rfl
  | cons t rest ih =>
    have hnn := waitingDelta_nonneg step t
    unfold waitingTotal at *
    simp only [List.map_cons, List.sum_cons, waitingChange]
    by_cases hpos : 0 < waitingDelta step t
    · rw [ite_eq_left hpos, List.sum_cons, ih]
    · rw [ite_eq_right hpos, ← ih]
      omega

/-- Every emitted waiting amount is strictly positive and strictly below `step` when `0 < step`. -/
theorem waitingChange_bounds (step : Int) (txns : List Txn) (d : Int)
    (hd : d ∈ waitingChange step txns) :
    0 < d ∧ (0 < step → d < step) := by
  induction txns with
  | nil => simp [waitingChange] at hd
  | cons t rest ih =>
    simp only [waitingChange] at hd
    by_cases hpos : 0 < waitingDelta step t
    · rw [ite_eq_left hpos] at hd
      rcases List.mem_cons.mp hd with rfl | hrest
      · exact ⟨hpos, fun hs => (waitingDelta_bounds step hs t).2⟩
      · exact ih hrest
    · rw [ite_eq_right hpos] at hd
      exact ih hd

/-- Step size 1 (0-decimal currencies like JPY) emits no waiting spare change. -/
theorem waitingChange_step_one (txns : List Txn) : waitingChange 1 txns = [] := by
  induction txns with
  | nil => rfl
  | cons t rest ih =>
    have ht : waitingDelta 1 t = 0 := by
      unfold waitingDelta
      split
      · exact roundUp_step_one t.amount
      · rfl
    simp [waitingChange, ht, ih]

/-- Non-expenses and excluded transactions are skipped without changing the waiting list. -/
theorem waitingChange_skip (step : Int) (t : Txn) (rest : List Txn)
    (h : t.included = false ∨ 0 ≤ t.amount) :
    waitingChange step (t :: rest) = waitingChange step rest := by
  have ht : waitingDelta step t = 0 := by
    unfold waitingDelta
    rcases h with he | ha
    · simp [he]
    · have : decide (t.amount < 0) = false := by simp; omega
      simp [this]
  simp [waitingChange, ht]

end CashFlux.RoundUps
