/-
SPDX-License-Identifier: MIT

The figures of an event: what its transactions cost, which of them count today, the plan with what is
left of it, the figure at the top of the page and the days of the course.
Go: internal/kernel/events (view.go, plan.go, course.go, choose.go).

What linked refunds take off a purchase is in `EventsRefunds.lean`. The lists here have the amounts
after that. Days are numbers, one more for each day.
-/
import CashFlux.Conversion

namespace CashFlux.Events

/-- What counts of a transaction. `own` is in minor units of its currency: negative for money out, as
ADR 0002, rule 1, has it. `rate` is what one of these is worth in minor units of the household's
currency, numerator and divisor, and `none` without an exchange rate. `taken` says that the event has it,
`leftOut` that it is left out of reports, and `correction` that it only corrects a balance. -/
structure Entry where
  id : Nat
  own : Int
  currency : Nat
  rate : Option (Nat × Nat)
  day : Int
  taken : Bool
  transfer : Bool
  leftOut : Bool
  correction : Bool
  deriving DecidableEq, Repr

/-- The amount in the household's currency, rounded once. Without a rate it is nothing. -/
def Entry.value (e : Entry) : Int :=
  match e.rate with
  | some (num, den) => convert num den e.own
  | none => 0

/-- Whether the event has `e` in its list: transfers between own accounts are not in it. -/
def Entry.listed (e : Entry) : Bool := e.taken && !e.transfer

/-- Whether `e` counts today: listed, its day has come, not left out of reports and no correction. -/
def Entry.counts (e : Entry) (today : Int) : Bool :=
  e.listed && decide (e.day ≤ today) && !e.leftOut && !e.correction

/-- What `e` adds to `net`. -/
def Entry.counted (e : Entry) (today : Int) : Int := if e.counts today then e.value else 0

/-- Whether `e` makes the total incomplete: it counts, is not zero and has no exchange rate. Matches
`kernel.Summer.Add` (zero needs no rate). -/
def Entry.missingRate (e : Entry) (today : Int) : Bool :=
  e.counts today && e.rate.isNone && decide (e.own ≠ 0)

/-- Signed total in the household's currency (`Row.Net.Amount` and `Cost`): negative for spending, positive
when more came in than went out. -/
def net (today : Int) (entries : List Entry) : Int := (entries.map (·.counted today)).sum

/-- What the event cost (`costOf(Row.Net)` and `CourseDay.Total`): positive for spending, negative when
more came back than went out. -/
def cost (today : Int) (entries : List Entry) : Int := -(net today entries)

/-- Whether an exchange rate is missing (`!Row.Net.Complete()`). -/
def incomplete (today : Int) (entries : List Entry) : Bool := entries.any (·.missingRate today)

/-- What went out, as a positive number. -/
def expenses (today : Int) (entries : List Entry) : Int :=
  (entries.map fun e => if e.counts today && decide (e.value < 0) then -e.value else 0).sum

/-- What came in. -/
def refunds (today : Int) (entries : List Entry) : Int :=
  (entries.map fun e => if e.counts today && decide (0 ≤ e.value) then e.value else 0).sum

/-- How many transactions the event has (`Row.Transactions`). -/
def tagged (entries : List Entry) : Nat := entries.countP (·.listed)

/-- How many of them count today. -/
def countedNow (today : Int) (entries : List Entry) : Nat := entries.countP (·.counts today)

/-- How many wait for their day (`Row.Later`), also when they are left out of reports. -/
def later (today : Int) (entries : List Entry) : Nat :=
  entries.countP fun e => e.listed && decide (today < e.day)

/-- How many are left out of reports (`Row.LeftOut`). A correction is not one of them. -/
def leftOutNow (today : Int) (entries : List Entry) : Nat :=
  entries.countP fun e => e.listed && decide (e.day ≤ today) && e.leftOut && !e.correction

/-- How many only correct a balance. The page does not name them. -/
def corrections (today : Int) (entries : List Entry) : Nat :=
  entries.countP fun e => e.listed && decide (e.day ≤ today) && e.correction

/-- Clamped non-negative net spending (refunds reduce `spent` without pushing it below 0). -/
def spent (today : Int) (entries : List Entry) : Int := max (cost today entries) 0

/-- Clamped non-negative net gain when refunds or inflows exceed expenses. -/
def gained (today : Int) (entries : List Entry) : Int := max (net today entries) 0

/-- Whether the event brought in more than it cost (`Focus.Gained`). -/
def focusGained (today : Int) (entries : List Entry) : Bool := decide (0 < net today entries)

/-- Non-negative focus headline figure (`Focus.Amount`): net gain when `focusGained`, else cost. -/
def focusAmount (today : Int) (entries : List Entry) : Int :=
  if 0 < net today entries then net today entries else -(net today entries)

/-- Signed remainder of the planned budget in base currency (`Row.Left`): positive when under plan,
negative when over plan. -/
def left (planned c : Int) : Int := planned - c

/-- Non-negative room still available under the planned budget. -/
def remaining (planned c : Int) : Int := max (planned - c) 0

/-- Non-negative amount by which net cost exceeds the planned budget. -/
def over (planned c : Int) : Int := max (c - planned) 0

/-- Upper cap on whole-percent progress, matching `math.MaxInt32` in `budgeting.PercentSpent`. -/
def maxUsedPct : Nat := 2147483647

/-- Whole percent of `planned` spent (`Row.Used = max(budgeting.PercentSpent(cost, planned), 0)`).
Truncated toward zero, capped at `maxUsedPct`, 0 when `cost ≤ 0`, and 100 for any positive cost
against a zero plan. -/
def usedPct (planned c : Int) : Nat :=
  if planned ≤ 0 then
    if c > planned then 100 else 0
  else if c ≤ 0 then
    0
  else
    min ((c.toNat * 100) / planned.toNat) maxUsedPct

/-! ### Filtering, netting, and order independence -/

theorem net_cons (today : Int) (e : Entry) (rest : List Entry) :
    net today (e :: rest) = e.counted today + net today rest := by
  simp [net]

theorem cost_cons (today : Int) (e : Entry) (rest : List Entry) :
    cost today (e :: rest) = -e.counted today + cost today rest := by
  unfold cost
  rw [net_cons]
  omega

theorem net_append (today : Int) (a b : List Entry) :
    net today (a ++ b) = net today a + net today b := by
  unfold net
  rw [List.map_append, List.sum_append]

theorem cost_append (today : Int) (a b : List Entry) :
    cost today (a ++ b) = cost today a + cost today b := by
  unfold cost
  rw [net_append]
  omega

/-- Zero is worth zero at any rate. -/
theorem round_zero (d : Nat) : round 0 d = 0 := by
  have h := round_neg 0 d
  simp only [Int.neg_zero] at h
  omega

/-- A larger amount is never worth less. -/
theorem convert_mono (num den : Nat) {a b : Int} (h : a ≤ b) : convert num den a ≤ convert num den b :=
  round_mono den (Int.mul_le_mul_of_nonneg_right h (Int.natCast_nonneg num))

theorem convert_nothing (num den : Nat) : convert num den 0 = 0 := by
  simp [convert, round_zero]

/-- Money out is worth nothing or less, and money in nothing or more. -/
theorem value_direction (e : Entry) : (e.own ≤ 0 → e.value ≤ 0) ∧ (0 ≤ e.own → 0 ≤ e.value) := by
  unfold Entry.value
  split
  · rename_i num den _
    refine ⟨fun h => ?_, fun h => ?_⟩
    · have := convert_mono num den h; rw [convert_nothing] at this; exact this
    · have := convert_mono num den h; rw [convert_nothing] at this; exact this
  · omega

/-- **What does not count changes nothing**, neither a figure nor whether the total is whole. -/
theorem uncounted_excluded (today : Int) (e : Entry) (h : e.counts today = false) (rest : List Entry) :
    net today (e :: rest) = net today rest ∧ cost today (e :: rest) = cost today rest ∧
    spent today (e :: rest) = spent today rest ∧ incomplete today (e :: rest) = incomplete today rest := by
  have hv : e.counted today = 0 := by simp [Entry.counted, h]
  have hn : net today (e :: rest) = net today rest := by rw [net_cons, hv]; omega
  have hcost : cost today (e :: rest) = cost today rest := by unfold cost; rw [hn]
  refine ⟨hn, hcost, by unfold spent; rw [hcost], ?_⟩
  simp [incomplete, Entry.missingRate, h]

/-- **Transfers never count**, also when the event has them. -/
theorem transfer_excluded (today : Int) (e : Entry) (h : e.transfer = true) (rest : List Entry) :
    net today (e :: rest) = net today rest ∧ cost today (e :: rest) = cost today rest ∧
    spent today (e :: rest) = spent today rest ∧ incomplete today (e :: rest) = incomplete today rest :=
  uncounted_excluded today e (by simp [Entry.counts, Entry.listed, h]) rest

/-- **What the event does not have never counts.** -/
theorem untaken_excluded (today : Int) (e : Entry) (h : e.taken = false) (rest : List Entry) :
    net today (e :: rest) = net today rest ∧ cost today (e :: rest) = cost today rest ∧
    spent today (e :: rest) = spent today rest ∧ incomplete today (e :: rest) = incomplete today rest :=
  uncounted_excluded today e (by simp [Entry.counts, Entry.listed, h]) rest

/-- **What is left out of reports does not count.** -/
theorem left_out_excluded (today : Int) (e : Entry) (h : e.leftOut = true) (rest : List Entry) :
    net today (e :: rest) = net today rest ∧ cost today (e :: rest) = cost today rest ∧
    spent today (e :: rest) = spent today rest ∧ incomplete today (e :: rest) = incomplete today rest :=
  uncounted_excluded today e (by simp [Entry.counts, h]) rest

/-- **What is dated after today does not count yet.** -/
theorem later_excluded (today : Int) (e : Entry) (h : today < e.day) (rest : List Entry) :
    net today (e :: rest) = net today rest ∧ cost today (e :: rest) = cost today rest ∧
    spent today (e :: rest) = spent today rest ∧ incomplete today (e :: rest) = incomplete today rest :=
  uncounted_excluded today e (by simp [Entry.counts, show ¬ e.day ≤ today by omega]) rest

/-- **The correction of a balance is no spending.** -/
theorem correction_excluded (today : Int) (e : Entry) (h : e.correction = true) (rest : List Entry) :
    net today (e :: rest) = net today rest ∧ cost today (e :: rest) = cost today rest ∧
    spent today (e :: rest) = spent today rest ∧ incomplete today (e :: rest) = incomplete today rest :=
  uncounted_excluded today e (by simp [Entry.counts, h]) rest

/-- **An amount without an exchange rate is never counted at face value and never dropped silently** (ADR
0002, rule 6): it adds nothing, and the total says that it is incomplete. -/
theorem unrated_excluded (today : Int) (e : Entry) (h : e.rate = none) (rest : List Entry) :
    net today (e :: rest) = net today rest ∧ cost today (e :: rest) = cost today rest ∧
    (e.counts today = true → e.own ≠ 0 → incomplete today (e :: rest) = true) := by
  have hv : e.counted today = 0 := by simp [Entry.counted, Entry.value, h]
  have hn : net today (e :: rest) = net today rest := by rw [net_cons, hv]; omega
  refine ⟨hn, by unfold cost; rw [hn], ?_⟩
  intro hc hnz
  simp [incomplete, Entry.missingRate, hc, h, hnz]

/-- **Nobody is lost**: what counts, what is left out, what comes later and the corrections are all that the
event has. -/
theorem tally_parts (today : Int) (entries : List Entry) :
    countedNow today entries + leftOutNow today entries + later today entries +
      corrections today entries = tagged entries := by
  unfold countedNow leftOutNow later corrections tagged Entry.counts
  induction entries with
  | nil => rfl
  | cons e rest ih =>
    simp only [List.countP_cons]
    cases e.listed <;> cases e.leftOut <;> cases e.correction <;> by_cases hd : e.day ≤ today <;>
      simp [hd, Int.not_lt.mpr, show today < e.day ↔ ¬ e.day ≤ today by omega] at ih ⊢ <;> omega

/-- **The three numbers of the page are the whole** when nothing corrects a balance. -/
theorem tally_whole (today : Int) (entries : List Entry) (h : ∀ e ∈ entries, e.correction = false) :
    countedNow today entries + leftOutNow today entries + later today entries = tagged entries := by
  have hz : corrections today entries = 0 := by
    unfold corrections
    rw [List.countP_eq_zero]
    intro e he
    simp [h e he]
  have := tally_parts today entries
  omega

/-- **Event cost is net linked expenses minus linked refunds** (excluding transfers, untaken items,
and unrated currencies). -/
theorem cost_eq_expenses_minus_refunds (today : Int) (entries : List Entry) :
    cost today entries = expenses today entries - refunds today entries := by
  induction entries with
  | nil => simp [cost, net, expenses, refunds]
  | cons e rest ih =>
    unfold expenses refunds at *
    rw [cost_cons]
    simp only [List.map_cons, List.sum_cons]
    unfold Entry.counted
    by_cases hc : e.counts today = true
    · by_cases hlt : e.value < 0
      · have h1 : (e.counts today && decide (e.value < 0)) = true := by simp [hc, hlt]
        have h2 : ¬ ((e.counts today && decide (0 ≤ e.value)) = true) := by simp [hc]; omega
        rw [ite_eq_left hc, ite_eq_left h1, ite_eq_right h2]; omega
      · have h1 : ¬ ((e.counts today && decide (e.value < 0)) = true) := by simp [hc, hlt]
        have h2 : (e.counts today && decide (0 ≤ e.value)) = true := by simp [hc]; omega
        rw [ite_eq_left hc, ite_eq_right h1, ite_eq_left h2]; omega
    · have hcf : e.counts today = false := by
        cases h : e.counts today
        · rfl
        · exact absurd h hc
      have h1 : ¬ ((e.counts today && decide (e.value < 0)) = true) := by simp [hcf]
      have h2 : ¬ ((e.counts today && decide (0 ≤ e.value)) = true) := by simp [hcf]
      rw [ite_eq_right hc, ite_eq_right h1, ite_eq_right h2]; omega

/-- Both expense and refund totals are non-negative. -/
theorem expenses_refunds_nonneg (today : Int) (entries : List Entry) :
    0 ≤ expenses today entries ∧ 0 ≤ refunds today entries := by
  induction entries with
  | nil => simp [expenses, refunds]
  | cons e rest ih =>
    unfold expenses refunds at *
    simp only [List.map_cons, List.sum_cons]
    by_cases hc : e.counts today = true
    · by_cases hlt : e.value < 0
      · have h1 : (e.counts today && decide (e.value < 0)) = true := by simp [hc, hlt]
        have h2 : ¬ ((e.counts today && decide (0 ≤ e.value)) = true) := by simp [hc]; omega
        rw [ite_eq_left h1, ite_eq_right h2]; omega
      · have h1 : ¬ ((e.counts today && decide (e.value < 0)) = true) := by simp [hc, hlt]
        have h2 : (e.counts today && decide (0 ≤ e.value)) = true := by simp [hc]; omega
        rw [ite_eq_right h1, ite_eq_left h2]; omega
    · have hcf : e.counts today = false := by
        cases h : e.counts today
        · rfl
        · exact absurd h hc
      have h1 : ¬ ((e.counts today && decide (e.value < 0)) = true) := by simp [hcf]
      have h2 : ¬ ((e.counts today && decide (0 ≤ e.value)) = true) := by simp [hcf]
      rw [ite_eq_right h1, ite_eq_right h2]; omega

theorem net_perm (today : Int) {a b : List Entry} (h : a.Perm b) : net today a = net today b := by
  induction h with
  | nil => rfl
  | cons _ _ ih => rw [net_cons, net_cons, ih]
  | swap _ _ _ => rw [net_cons, net_cons, net_cons, net_cons]; omega
  | trans _ _ ih₁ ih₂ => exact ih₁.trans ih₂

/-- **Summation order does not affect event totals**: Page (sorted by ID), Choosing, Cost, and
Course (grouped by day) always agree on net, cost, and spent. -/
theorem order_does_not_matter (today : Int) {a b : List Entry} (h : a.Perm b) :
    net today a = net today b ∧ cost today a = cost today b ∧ spent today a = spent today b := by
  have hn := net_perm today h
  have hc : cost today a = cost today b := by unfold cost; rw [hn]
  have hs : spent today a = spent today b := by unfold spent; rw [hc]
  exact ⟨hn, hc, hs⟩

/-! ### Plan conservation, remaining/over-budget, and focus sign -/

/-- **Plan conservation**: net cost plus signed left always equals the planned budget. -/
theorem left_conserves (planned c : Int) : c + left planned c = planned := by
  unfold left; omega

/-- Signed left equals planned budget plus signed net total. -/
theorem left_eq_planned_add_net (today : Int) (planned : Int) (entries : List Entry) :
    left planned (cost today entries) = planned + net today entries := by
  unfold left cost; omega

/-- **Remaining and over-budget reconcile**: `remaining - over = planned - cost = left`. -/
theorem remaining_sub_over (planned c : Int) :
    remaining planned c - over planned c = planned - c ∧
    remaining planned c - over planned c = left planned c := by
  unfold remaining over left; omega

/-- Remaining and over-budget are non-negative and never both positive. -/
theorem remaining_over_bounds (planned c : Int) :
    0 ≤ remaining planned c ∧ 0 ≤ over planned c ∧
    (remaining planned c = 0 ∨ over planned c = 0) := by
  unfold remaining over; omega

/-- Clamped spent and gained reconcile to signed net cost and are mutually exclusive. -/
theorem spent_sub_gained (today : Int) (entries : List Entry) :
    spent today entries - gained today entries = cost today entries ∧
    0 ≤ spent today entries ∧ 0 ≤ gained today entries ∧
    (spent today entries = 0 ∨ gained today entries = 0) := by
  unfold spent gained cost; omega

/-- Focus amount is never negative and recovers net gain or cost according to `focusGained`. -/
theorem focus_nonneg_and_recovers (today : Int) (entries : List Entry) :
    0 ≤ focusAmount today entries ∧
    (focusGained today entries = true → focusAmount today entries = net today entries) ∧
    (focusGained today entries = false → focusAmount today entries = cost today entries) := by
  unfold focusAmount focusGained cost
  by_cases h : 0 < net today entries
  · rw [ite_eq_left h]
    refine ⟨by omega, fun _ => rfl, ?_⟩
    intro hf
    simp [h] at hf
  · rw [ite_eq_right h]
    refine ⟨by omega, ?_, fun _ => rfl⟩
    intro ht
    simp [h] at ht

/-! ### Percent used and monotonicity -/

/-- Zero or negative cost (net gain) uses 0% of a non-negative plan. -/
theorem usedPct_zero_cost (planned c : Int) (hp : 0 ≤ planned) (hc : c ≤ 0) :
    usedPct planned c = 0 := by
  unfold usedPct
  by_cases h0 : planned ≤ 0
  · rw [ite_eq_left h0, ite_eq_right (by omega)]
  · rw [ite_eq_right h0, ite_eq_left hc]

/-- Any positive cost uses up a plan of zero (100%); zero or negative cost uses 0%. -/
theorem usedPct_zero_plan (c : Int) :
    usedPct 0 c = if c > 0 then 100 else 0 := by
  unfold usedPct
  rw [ite_eq_left (by omega)]

/-- Percent used is monotonically non-decreasing in cost. -/
theorem usedPct_mono (planned c₁ c₂ : Int) (h : c₁ ≤ c₂) :
    usedPct planned c₁ ≤ usedPct planned c₂ := by
  unfold usedPct
  by_cases h0 : planned ≤ 0
  · rw [ite_eq_left h0, ite_eq_left h0]
    by_cases h1 : c₁ > planned <;> by_cases h2 : c₂ > planned
    · rw [ite_eq_left h1, ite_eq_left h2]; omega
    · omega
    · rw [ite_eq_right h1, ite_eq_left h2]; omega
    · rw [ite_eq_right h1, ite_eq_right h2]; omega
  · rw [ite_eq_right h0, ite_eq_right h0]
    by_cases hc1 : c₁ ≤ 0
    · rw [ite_eq_left hc1]; omega
    · have hc2 : ¬ (c₂ ≤ 0) := by omega
      rw [ite_eq_right hc1, ite_eq_right hc2]
      have hdiv : (c₁.toNat * 100) / planned.toNat ≤ (c₂.toNat * 100) / planned.toNat :=
        Nat.div_le_div_right (by omega)
      omega

/-- Reaching or exceeding a positive plan reports at least 100%. -/
theorem usedPct_over_plan (planned c : Int) (hp : 0 < planned) (h : planned ≤ c) :
    100 ≤ usedPct planned c := by
  unfold usedPct maxUsedPct
  rw [ite_eq_right (by omega), ite_eq_right (by omega)]
  have hpNat : 0 < planned.toNat := by omega
  have hdiv : 100 ≤ (c.toNat * 100) / planned.toNat := by
    rw [Nat.le_div_iff_mul_le hpNat]
    omega
  omega

/-- Staying strictly below a positive plan reports strictly below 100% (truncated whole percent). -/
theorem usedPct_under_plan (planned c : Int) (hp : 0 < planned) (h : c < planned) :
    usedPct planned c < 100 := by
  unfold usedPct maxUsedPct
  rw [ite_eq_right (by omega)]
  by_cases hc : c ≤ 0
  · rw [ite_eq_left hc]; omega
  · rw [ite_eq_right hc]
    have hpNat : 0 < planned.toNat := by omega
    have hdiv : (c.toNat * 100) / planned.toNat < 100 := by
      rw [Nat.div_lt_iff_lt_mul hpNat]
      omega
    omega

theorem counted_expense_nonpos (today : Int) (e : Entry) (h : e.own ≤ 0) : e.counted today ≤ 0 := by
  have hv := (value_direction e).1 h
  unfold Entry.counted
  by_cases hc : e.counts today = true
  · rw [ite_eq_left hc]; omega
  · rw [ite_eq_right hc]; omega

theorem counted_refund_nonneg (today : Int) (e : Entry) (h : 0 ≤ e.own) : 0 ≤ e.counted today := by
  have hv := (value_direction e).2 h
  unfold Entry.counted
  by_cases hc : e.counts today = true
  · rw [ite_eq_left hc]; omega
  · rw [ite_eq_right hc]; omega

/-- **Adding an expense** (`e.own ≤ 0`) never decreases `cost`, `spent`, `over`, or `usedPct`,
and never increases `left` or `remaining`. -/
theorem add_expense_mono (today : Int) (planned : Int) (e : Entry) (he : e.own ≤ 0) (entries : List Entry) :
    cost today entries ≤ cost today (e :: entries) ∧
    spent today entries ≤ spent today (e :: entries) ∧
    left planned (cost today (e :: entries)) ≤ left planned (cost today entries) ∧
    remaining planned (cost today (e :: entries)) ≤ remaining planned (cost today entries) ∧
    over planned (cost today entries) ≤ over planned (cost today (e :: entries)) ∧
    usedPct planned (cost today entries) ≤ usedPct planned (cost today (e :: entries)) := by
  have hcnt := counted_expense_nonpos today e he
  have hcost : cost today entries ≤ cost today (e :: entries) := by rw [cost_cons]; omega
  refine ⟨hcost, ?_, ?_, ?_, ?_, usedPct_mono planned _ _ hcost⟩
  · unfold spent; omega
  · unfold left; omega
  · unfold remaining; omega
  · unfold over; omega

/-- **Adding a linked refund** (`0 ≤ e.own`) never increases `cost`, `spent`, `over`, or
`usedPct`, keeps `0 ≤ spent` (never going below 0), and never decreases `left` or `remaining`. -/
theorem add_refund_mono (today : Int) (planned : Int) (e : Entry) (he : 0 ≤ e.own) (entries : List Entry) :
    cost today (e :: entries) ≤ cost today entries ∧
    spent today (e :: entries) ≤ spent today entries ∧
    0 ≤ spent today (e :: entries) ∧
    left planned (cost today entries) ≤ left planned (cost today (e :: entries)) ∧
    remaining planned (cost today entries) ≤ remaining planned (cost today (e :: entries)) ∧
    over planned (cost today (e :: entries)) ≤ over planned (cost today entries) ∧
    usedPct planned (cost today (e :: entries)) ≤ usedPct planned (cost today entries) := by
  have hcnt := counted_refund_nonneg today e he
  have hcost : cost today (e :: entries) ≤ cost today entries := by rw [cost_cons]; omega
  refine ⟨hcost, ?_, ?_, ?_, ?_, ?_, usedPct_mono planned _ _ hcost⟩
  · unfold spent; omega
  · unfold spent; omega
  · unfold left; omega
  · unfold remaining; omega
  · unfold over; omega

/-- **A matching refund cancels its expense**, restoring exact net, cost, left, and percent used. -/
theorem refund_cancels_expense (today : Int) (planned : Int) (e : Entry) (entries : List Entry) :
    let refund : Entry := { e with own := -e.own }
    net today (refund :: e :: entries) = net today entries ∧
    cost today (refund :: e :: entries) = cost today entries ∧
    left planned (cost today (refund :: e :: entries)) = left planned (cost today entries) ∧
    usedPct planned (cost today (refund :: e :: entries)) = usedPct planned (cost today entries) := by
  intro refund
  have hcounts : refund.counts today = e.counts today := rfl
  have hamt : refund.value = -e.value := by
    show Entry.value { e with own := -e.own } = _
    unfold Entry.value
    cases hr : e.rate with
    | none => simp
    | some r => simp [convert, Int.neg_mul, round_neg]
  have hsum : refund.counted today + e.counted today = 0 := by
    unfold Entry.counted
    rw [hcounts, hamt]
    by_cases hc : e.counts today = true
    · rw [ite_eq_left hc, ite_eq_left hc]; omega
    · rw [ite_eq_right hc, ite_eq_right hc]; omega
  have hn : net today (refund :: e :: entries) = net today entries := by
    rw [net_cons, net_cons]; omega
  have hc : cost today (refund :: e :: entries) = cost today entries := by
    unfold cost; rw [hn]
  exact ⟨hn, hc, by rw [hc], by rw [hc]⟩

/-! ### Day-by-day course rollup conservation -/

/-- Daily cost of one day's entries (`CourseDay.Cost`). -/
def dayCost (today : Int) (day : List Entry) : Int := cost today day

/-- Flattens day buckets into a single list of entries. -/
def allEntries : List (List Entry) → List Entry
  | [] => []
  | d :: ds => d ++ allEntries ds

/-- Cumulative event cost after each day, starting from `acc`. -/
def runningCostsFrom (today acc : Int) : List (List Entry) → List Int
  | [] => []
  | d :: ds =>
    let next := acc + dayCost today d
    next :: runningCostsFrom today next ds

/-- Day-by-day cumulative event cost (`CourseDay.Total`). -/
def runningCosts (today : Int) (days : List (List Entry)) : List Int := runningCostsFrom today 0 days

/-- Last element of a list, or 0 when empty. -/
def lastOrZero : List Int → Int
  | [] => 0
  | [x] => x
  | _ :: rest => lastOrZero rest

theorem lastOrZero_cons_cons (x y : Int) (ys : List Int) :
    lastOrZero (x :: y :: ys) = lastOrZero (y :: ys) := rfl

/-- **Daily course conservation**: the sum of daily costs equals the event's total cost. -/
theorem days_sum_eq_allEntries_cost (today : Int) (days : List (List Entry)) :
    (days.map (dayCost today)).sum = cost today (allEntries days) := by
  induction days with
  | nil => simp [allEntries, cost, net]
  | cons d ds ih =>
    have ha : allEntries (d :: ds) = d ++ allEntries ds := rfl
    have hd : dayCost today d = cost today d := rfl
    rw [List.map_cons, List.sum_cons, ha, cost_append, hd, ih]

theorem lastOrZero_runningCostsFrom (today : Int) (acc : Int) (d : List Entry) (ds : List (List Entry)) :
    lastOrZero (runningCostsFrom today acc (d :: ds)) = acc + ((d :: ds).map (dayCost today)).sum := by
  induction ds generalizing acc d with
  | nil =>
    simp [runningCostsFrom, lastOrZero]
  | cons d2 rest ih =>
    have h1 : runningCostsFrom today acc (d :: d2 :: rest) =
        (acc + dayCost today d) :: (acc + dayCost today d + dayCost today d2) ::
          runningCostsFrom today (acc + dayCost today d + dayCost today d2) rest := rfl
    have h2 : runningCostsFrom today (acc + dayCost today d) (d2 :: rest) =
        (acc + dayCost today d + dayCost today d2) ::
          runningCostsFrom today (acc + dayCost today d + dayCost today d2) rest := rfl
    rw [h1, lastOrZero_cons_cons, ← h2, ih (acc + dayCost today d) d2]
    simp only [List.map_cons, List.sum_cons]
    omega

/-- **The course ends with the event's cost**: the last cumulative total equals `-Row.Net`. -/
theorem runningCosts_last (today : Int) (days : List (List Entry)) :
    lastOrZero (runningCosts today days) = cost today (allEntries days) := by
  cases days with
  | nil => simp [runningCosts, runningCostsFrom, lastOrZero, allEntries, cost, net]
  | cons d ds =>
    have h := lastOrZero_runningCostsFrom today 0 d ds
    have hd := days_sum_eq_allEntries_cost today (d :: ds)
    unfold runningCosts
    omega

/-- **Empty days are neutral**: adding a day with no entries does not change total daily cost. -/
theorem empty_day_neutral (today : Int) (before after : List (List Entry)) :
    ((before ++ [] :: after).map (dayCost today)).sum = ((before ++ after).map (dayCost today)).sum := by
  have he : dayCost today [] = 0 := by simp [dayCost, cost, net]
  rw [List.map_append, List.sum_append, List.map_cons, List.sum_cons, he,
      List.map_append, List.sum_append]
  omega

/-- What the event cost on one day. -/
def costOn (today : Int) (entries : List Entry) (d : Int) : Int := cost today (entries.filter (·.day == d))

theorem costOn_cons (today : Int) (e : Entry) (rest : List Entry) (d : Int) :
    costOn today (e :: rest) d = (if e.day = d then -e.counted today else 0) + costOn today rest d := by
  unfold costOn
  by_cases h : e.day = d
  · simp [h, cost_cons]
  · simp [h]

theorem sum_only (x day : Int) (days : List Int) (hd : days.Nodup) :
    (days.map fun d => if day = d then x else 0).sum = if day ∈ days then x else 0 := by
  induction days with
  | nil => simp
  | cons d rest ih =>
    obtain ⟨hn, hr⟩ := List.nodup_cons.mp hd
    simp only [List.map_cons, List.sum_cons, ih hr, List.mem_cons]
    by_cases h : day = d
    · subst h; simp [hn]
    · simp [h]

theorem sum_add {α : Type} (l : List α) (f g : α → Int) :
    (l.map fun a => f a + g a).sum = (l.map f).sum + (l.map g).sum := by
  induction l with
  | nil => simp
  | cons a rest ih => simp only [List.map_cons, List.sum_cons, ih]; omega

/-- **The days of the course add up to the cost.** The course may leave out only days on which nothing
counts. -/
theorem course_total (today : Int) (days : List Int) (hd : days.Nodup) (entries : List Entry)
    (h : ∀ e ∈ entries, e.counts today = true → e.day ∈ days) :
    (days.map (costOn today entries)).sum = cost today entries := by
  induction entries with
  | nil =>
    have hz : costOn today [] = fun _ => 0 := by funext d; simp [costOn, cost, net]
    have : ∀ l : List Int, (l.map fun _ => (0 : Int)).sum = 0 := by
      intro l
      induction l with
      | nil => rfl
      | cons _ _ ih => simp only [List.map_cons, List.sum_cons, ih]; omega
    rw [hz, this]; simp [cost, net]
  | cons e rest ih =>
    have hf : costOn today (e :: rest) =
        fun d => (if e.day = d then -e.counted today else 0) + costOn today rest d := by
      funext d; exact costOn_cons today e rest d
    rw [hf, sum_add, sum_only _ _ _ hd, ih fun x hx => h x (List.mem_cons_of_mem _ hx), cost_cons]
    split
    · rfl
    · rename_i hout
      have hc : e.counts today = false := by
        cases hcc : e.counts today
        · rfl
        · exact absurd (h e List.mem_cons_self hcc) hout
      simp [Entry.counted, hc]

end CashFlux.Events
