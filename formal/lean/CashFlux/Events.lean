/-
SPDX-License-Identifier: MIT

The arithmetic of events: net spending and refunds across linked transactions, excluding transfers
and unchosen entries, missing-rate tracking, planned budget conservation and percent used, focus
display sign, and day-by-day course rollups.
Go: internal/kernel/events (view.go, plan.go, course.go, choose.go).
-/
namespace CashFlux.Events

/-- One transaction considered for an event, already expressed in the household's base currency
when a rate is available. Following ADR 0002 Rule 1, `amount` is negative for spending (outflow)
and positive for refunds or inflows. -/
structure Entry where
  amount : Int
  taken : Bool
  transfer : Bool
  knownRate : Bool
  deriving DecidableEq, Repr

/-- Whether `e` contributes to the event's base-currency total: it must be taken into the event,
not a transfer between the household's own accounts, and have an exchange rate. -/
def Entry.counts (e : Entry) : Bool := e.taken && !e.transfer && e.knownRate

/-- What `e` adds to `net`. Excluded entries contribute nothing. -/
def Entry.counted (e : Entry) : Int := if e.counts then e.amount else 0

/-- Whether `e` causes the event's total to be incomplete: taken, not a transfer, non-zero, and
lacking an exchange rate. Matches `kernel.Summer.Add` (zero amounts need no rate). -/
def Entry.missingRate (e : Entry) : Bool :=
  e.taken && !e.transfer && !e.knownRate && decide (e.amount ≠ 0)

/-- Signed net total in base currency (`Row.Net.Amount` and `Cost`): negative for typical spending,
positive when refunds or inflows exceed expenses. -/
def net (entries : List Entry) : Int := (entries.map Entry.counted).sum

/-- Net event cost (`costOf(Row.Net)` and `CourseDay.Total`): positive for spending, negative when
more came back than went out. -/
def cost (entries : List Entry) : Int := -(net entries)

/-- Whether any taken non-transfer non-zero entry lacked an exchange rate (`!Row.Net.Complete()`). -/
def incomplete (entries : List Entry) : Bool := entries.any Entry.missingRate

/-- Total positive magnitude of counted expenses (entries with `amount < 0`). -/
def expenses (entries : List Entry) : Int :=
  (entries.map fun e => if e.counts && decide (e.amount < 0) then -e.amount else 0).sum

/-- Total positive magnitude of counted refunds and inflows (entries with `0 ≤ amount`). -/
def refunds (entries : List Entry) : Int :=
  (entries.map fun e => if e.counts && decide (0 ≤ e.amount) then e.amount else 0).sum

/-- Clamped non-negative net spending (refunds reduce `spent` without pushing it below 0). -/
def spent (entries : List Entry) : Int := max (cost entries) 0

/-- Clamped non-negative net gain when refunds or inflows exceed expenses. -/
def gained (entries : List Entry) : Int := max (net entries) 0

/-- Whether the event brought in more than it cost (`Focus.Gained`). -/
def focusGained (entries : List Entry) : Bool := decide (0 < net entries)

/-- Non-negative focus headline figure (`Focus.Amount`): net gain when `focusGained`, else cost. -/
def focusAmount (entries : List Entry) : Int :=
  if 0 < net entries then net entries else -(net entries)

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

theorem net_cons (e : Entry) (rest : List Entry) :
    net (e :: rest) = e.counted + net rest := by
  simp [net]

theorem cost_cons (e : Entry) (rest : List Entry) :
    cost (e :: rest) = -e.counted + cost rest := by
  unfold cost
  rw [net_cons]
  omega

theorem net_append (a b : List Entry) :
    net (a ++ b) = net a + net b := by
  unfold net
  rw [List.map_append, List.sum_append]

theorem cost_append (a b : List Entry) :
    cost (a ++ b) = cost a + cost b := by
  unfold cost
  rw [net_append]
  omega

/-- **Transfers never count**: a transfer between own accounts leaves net, cost, spent, and
completeness unchanged, even if linked. -/
theorem transfer_excluded (e : Entry) (h : e.transfer = true) (rest : List Entry) :
    net (e :: rest) = net rest ∧ cost (e :: rest) = cost rest ∧
    spent (e :: rest) = spent rest ∧ incomplete (e :: rest) = incomplete rest := by
  have hc : e.counts = false := by simp [Entry.counts, h]
  have hm : e.missingRate = false := by simp [Entry.missingRate, h]
  have hv : e.counted = 0 := by simp [Entry.counted, hc]
  have hn : net (e :: rest) = net rest := by rw [net_cons, hv]; omega
  have hcost : cost (e :: rest) = cost rest := by unfold cost; rw [hn]
  have hsp : spent (e :: rest) = spent rest := by unfold spent; rw [hcost]
  have hi : incomplete (e :: rest) = incomplete rest := by
    unfold incomplete
    simp [hm]
  exact ⟨hn, hcost, hsp, hi⟩

/-- **Unchosen or left-out transactions never count**: an untaken entry leaves net, cost, spent,
and completeness unchanged. -/
theorem untaken_excluded (e : Entry) (h : e.taken = false) (rest : List Entry) :
    net (e :: rest) = net rest ∧ cost (e :: rest) = cost rest ∧
    spent (e :: rest) = spent rest ∧ incomplete (e :: rest) = incomplete rest := by
  have hc : e.counts = false := by simp [Entry.counts, h]
  have hm : e.missingRate = false := by simp [Entry.missingRate, h]
  have hv : e.counted = 0 := by simp [Entry.counted, hc]
  have hn : net (e :: rest) = net rest := by rw [net_cons, hv]; omega
  have hcost : cost (e :: rest) = cost rest := by unfold cost; rw [hn]
  have hsp : spent (e :: rest) = spent rest := by unfold spent; rw [hcost]
  have hi : incomplete (e :: rest) = incomplete rest := by
    unfold incomplete
    simp [hm]
  exact ⟨hn, hcost, hsp, hi⟩

/-- **Missing exchange rates are never counted at face value and never dropped silently** (ADR 0002
Rule 6): an unrated entry adds nothing to net/cost and marks the total incomplete when taken,
non-transfer, and non-zero. -/
theorem unrated_excluded (e : Entry) (h : e.knownRate = false) (rest : List Entry) :
    net (e :: rest) = net rest ∧ cost (e :: rest) = cost rest ∧
    (e.taken = true → e.transfer = false → e.amount ≠ 0 → incomplete (e :: rest) = true) := by
  have hc : e.counts = false := by simp [Entry.counts, h]
  have hv : e.counted = 0 := by simp [Entry.counted, hc]
  have hn : net (e :: rest) = net rest := by rw [net_cons, hv]; omega
  have hcost : cost (e :: rest) = cost rest := by unfold cost; rw [hn]
  refine ⟨hn, hcost, ?_⟩
  intro ht htr hnz
  have hm : e.missingRate = true := by simp [Entry.missingRate, ht, htr, h, hnz]
  unfold incomplete
  simp [hm]

/-- **Event cost is net linked expenses minus linked refunds** (excluding transfers, untaken items,
and unrated currencies). -/
theorem cost_eq_expenses_minus_refunds (entries : List Entry) :
    cost entries = expenses entries - refunds entries := by
  induction entries with
  | nil => simp [cost, net, expenses, refunds]
  | cons e rest ih =>
    unfold expenses refunds at *
    rw [cost_cons]
    simp only [List.map_cons, List.sum_cons]
    unfold Entry.counted
    by_cases hc : e.counts = true
    · by_cases hlt : e.amount < 0
      · have h1 : (e.counts && decide (e.amount < 0)) = true := by simp [hc, hlt]
        have h2 : ¬ ((e.counts && decide (0 ≤ e.amount)) = true) := by simp [hc]; omega
        rw [ite_eq_left hc, ite_eq_left h1, ite_eq_right h2]; omega
      · have h1 : ¬ ((e.counts && decide (e.amount < 0)) = true) := by simp [hc, hlt]
        have h2 : (e.counts && decide (0 ≤ e.amount)) = true := by simp [hc]; omega
        rw [ite_eq_left hc, ite_eq_right h1, ite_eq_left h2]; omega
    · have hcf : e.counts = false := by
        cases h : e.counts
        · rfl
        · exact absurd h hc
      have h1 : ¬ ((e.counts && decide (e.amount < 0)) = true) := by simp [hcf]
      have h2 : ¬ ((e.counts && decide (0 ≤ e.amount)) = true) := by simp [hcf]
      rw [ite_eq_right hc, ite_eq_right h1, ite_eq_right h2]; omega

/-- Both expense and refund totals are non-negative. -/
theorem expenses_refunds_nonneg (entries : List Entry) :
    0 ≤ expenses entries ∧ 0 ≤ refunds entries := by
  induction entries with
  | nil => simp [expenses, refunds]
  | cons e rest ih =>
    unfold expenses refunds at *
    simp only [List.map_cons, List.sum_cons]
    by_cases hc : e.counts = true
    · by_cases hlt : e.amount < 0
      · have h1 : (e.counts && decide (e.amount < 0)) = true := by simp [hc, hlt]
        have h2 : ¬ ((e.counts && decide (0 ≤ e.amount)) = true) := by simp [hc]; omega
        rw [ite_eq_left h1, ite_eq_right h2]; omega
      · have h1 : ¬ ((e.counts && decide (e.amount < 0)) = true) := by simp [hc, hlt]
        have h2 : (e.counts && decide (0 ≤ e.amount)) = true := by simp [hc]; omega
        rw [ite_eq_right h1, ite_eq_left h2]; omega
    · have hcf : e.counts = false := by
        cases h : e.counts
        · rfl
        · exact absurd h hc
      have h1 : ¬ ((e.counts && decide (e.amount < 0)) = true) := by simp [hcf]
      have h2 : ¬ ((e.counts && decide (0 ≤ e.amount)) = true) := by simp [hcf]
      rw [ite_eq_right h1, ite_eq_right h2]; omega

theorem net_perm {a b : List Entry} (h : a.Perm b) : net a = net b := by
  induction h with
  | nil => rfl
  | cons _ _ ih => rw [net_cons, net_cons, ih]
  | swap _ _ _ => rw [net_cons, net_cons, net_cons, net_cons]; omega
  | trans _ _ ih₁ ih₂ => exact ih₁.trans ih₂

/-- **Summation order does not affect event totals**: Page (sorted by ID), Choosing, Cost, and
Course (grouped by day) always agree on net, cost, and spent. -/
theorem order_does_not_matter {a b : List Entry} (h : a.Perm b) :
    net a = net b ∧ cost a = cost b ∧ spent a = spent b := by
  have hn := net_perm h
  have hc : cost a = cost b := by unfold cost; rw [hn]
  have hs : spent a = spent b := by unfold spent; rw [hc]
  exact ⟨hn, hc, hs⟩

/-! ### Plan conservation, remaining/over-budget, and focus sign -/

/-- **Plan conservation**: net cost plus signed left always equals the planned budget. -/
theorem left_conserves (planned c : Int) : c + left planned c = planned := by
  unfold left; omega

/-- Signed left equals planned budget plus signed net total. -/
theorem left_eq_planned_add_net (planned : Int) (entries : List Entry) :
    left planned (cost entries) = planned + net entries := by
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
theorem spent_sub_gained (entries : List Entry) :
    spent entries - gained entries = cost entries ∧
    0 ≤ spent entries ∧ 0 ≤ gained entries ∧
    (spent entries = 0 ∨ gained entries = 0) := by
  unfold spent gained cost; omega

/-- Focus amount is never negative and recovers net gain or cost according to `focusGained`. -/
theorem focus_nonneg_and_recovers (entries : List Entry) :
    0 ≤ focusAmount entries ∧
    (focusGained entries = true → focusAmount entries = net entries) ∧
    (focusGained entries = false → focusAmount entries = cost entries) := by
  unfold focusAmount focusGained cost
  by_cases h : 0 < net entries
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

theorem counted_expense_nonpos (e : Entry) (h : e.amount ≤ 0) : e.counted ≤ 0 := by
  unfold Entry.counted
  by_cases hc : e.counts = true
  · rw [ite_eq_left hc]; omega
  · rw [ite_eq_right hc]; omega

theorem counted_refund_nonneg (e : Entry) (h : 0 ≤ e.amount) : 0 ≤ e.counted := by
  unfold Entry.counted
  by_cases hc : e.counts = true
  · rw [ite_eq_left hc]; omega
  · rw [ite_eq_right hc]; omega

/-- **Adding an expense** (`e.amount ≤ 0`) never decreases `cost`, `spent`, `over`, or `usedPct`,
and never increases `left` or `remaining`. -/
theorem add_expense_mono (planned : Int) (e : Entry) (he : e.amount ≤ 0) (entries : List Entry) :
    cost entries ≤ cost (e :: entries) ∧
    spent entries ≤ spent (e :: entries) ∧
    left planned (cost (e :: entries)) ≤ left planned (cost entries) ∧
    remaining planned (cost (e :: entries)) ≤ remaining planned (cost entries) ∧
    over planned (cost entries) ≤ over planned (cost (e :: entries)) ∧
    usedPct planned (cost entries) ≤ usedPct planned (cost (e :: entries)) := by
  have hcnt := counted_expense_nonpos e he
  have hcost : cost entries ≤ cost (e :: entries) := by rw [cost_cons]; omega
  refine ⟨hcost, ?_, ?_, ?_, ?_, usedPct_mono planned _ _ hcost⟩
  · unfold spent; omega
  · unfold left; omega
  · unfold remaining; omega
  · unfold over; omega

/-- **Adding a linked refund** (`0 ≤ e.amount`) never increases `cost`, `spent`, `over`, or
`usedPct`, keeps `0 ≤ spent` (never going below 0), and never decreases `left` or `remaining`. -/
theorem add_refund_mono (planned : Int) (e : Entry) (he : 0 ≤ e.amount) (entries : List Entry) :
    cost (e :: entries) ≤ cost entries ∧
    spent (e :: entries) ≤ spent entries ∧
    0 ≤ spent (e :: entries) ∧
    left planned (cost entries) ≤ left planned (cost (e :: entries)) ∧
    remaining planned (cost entries) ≤ remaining planned (cost (e :: entries)) ∧
    over planned (cost (e :: entries)) ≤ over planned (cost entries) ∧
    usedPct planned (cost (e :: entries)) ≤ usedPct planned (cost entries) := by
  have hcnt := counted_refund_nonneg e he
  have hcost : cost (e :: entries) ≤ cost entries := by rw [cost_cons]; omega
  refine ⟨hcost, ?_, ?_, ?_, ?_, ?_, usedPct_mono planned _ _ hcost⟩
  · unfold spent; omega
  · unfold spent; omega
  · unfold left; omega
  · unfold remaining; omega
  · unfold over; omega

/-- **A matching refund cancels its expense**, restoring exact net, cost, left, and percent used. -/
theorem refund_cancels_expense (planned : Int) (e : Entry) (entries : List Entry) :
    let refund : Entry := { e with amount := -e.amount }
    net (refund :: e :: entries) = net entries ∧
    cost (refund :: e :: entries) = cost entries ∧
    left planned (cost (refund :: e :: entries)) = left planned (cost entries) ∧
    usedPct planned (cost (refund :: e :: entries)) = usedPct planned (cost entries) := by
  intro refund
  have hcounts : refund.counts = e.counts := rfl
  have hamt : refund.amount = -e.amount := rfl
  have hsum : refund.counted + e.counted = 0 := by
    unfold Entry.counted
    rw [hcounts, hamt]
    by_cases hc : e.counts = true
    · rw [ite_eq_left hc, ite_eq_left hc]; omega
    · rw [ite_eq_right hc, ite_eq_right hc]; omega
  have hn : net (refund :: e :: entries) = net entries := by
    rw [net_cons, net_cons]; omega
  have hc : cost (refund :: e :: entries) = cost entries := by
    unfold cost; rw [hn]
  exact ⟨hn, hc, by rw [hc], by rw [hc]⟩

/-! ### Day-by-day course rollup conservation -/

/-- Daily cost of one day's entries (`CourseDay.Cost`). -/
def dayCost (day : List Entry) : Int := cost day

/-- Flattens day buckets into a single list of entries. -/
def allEntries : List (List Entry) → List Entry
  | [] => []
  | d :: ds => d ++ allEntries ds

/-- Cumulative event cost after each day, starting from `acc`. -/
def runningCostsFrom (acc : Int) : List (List Entry) → List Int
  | [] => []
  | d :: ds =>
    let next := acc + dayCost d
    next :: runningCostsFrom next ds

/-- Day-by-day cumulative event cost (`CourseDay.Total`). -/
def runningCosts (days : List (List Entry)) : List Int := runningCostsFrom 0 days

/-- Last element of a list, or 0 when empty. -/
def lastOrZero : List Int → Int
  | [] => 0
  | [x] => x
  | _ :: rest => lastOrZero rest

theorem lastOrZero_cons_cons (x y : Int) (ys : List Int) :
    lastOrZero (x :: y :: ys) = lastOrZero (y :: ys) := rfl

/-- **Daily course conservation**: the sum of daily costs equals the event's total cost. -/
theorem days_sum_eq_allEntries_cost (days : List (List Entry)) :
    (days.map dayCost).sum = cost (allEntries days) := by
  induction days with
  | nil => simp [allEntries, cost, net]
  | cons d ds ih =>
    have ha : allEntries (d :: ds) = d ++ allEntries ds := rfl
    have hd : dayCost d = cost d := rfl
    rw [List.map_cons, List.sum_cons, ha, cost_append, hd, ih]

theorem lastOrZero_runningCostsFrom (acc : Int) (d : List Entry) (ds : List (List Entry)) :
    lastOrZero (runningCostsFrom acc (d :: ds)) = acc + ((d :: ds).map dayCost).sum := by
  induction ds generalizing acc d with
  | nil =>
    simp [runningCostsFrom, lastOrZero]
  | cons d2 rest ih =>
    have h1 : runningCostsFrom acc (d :: d2 :: rest) =
        (acc + dayCost d) :: (acc + dayCost d + dayCost d2) ::
          runningCostsFrom (acc + dayCost d + dayCost d2) rest := rfl
    have h2 : runningCostsFrom (acc + dayCost d) (d2 :: rest) =
        (acc + dayCost d + dayCost d2) ::
          runningCostsFrom (acc + dayCost d + dayCost d2) rest := rfl
    rw [h1, lastOrZero_cons_cons, ← h2, ih (acc + dayCost d) d2]
    simp only [List.map_cons, List.sum_cons]
    omega

/-- **The course ends with the event's cost**: the last cumulative total equals `-Row.Net`. -/
theorem runningCosts_last (days : List (List Entry)) :
    lastOrZero (runningCosts days) = cost (allEntries days) := by
  cases days with
  | nil => simp [runningCosts, runningCostsFrom, lastOrZero, allEntries, cost, net]
  | cons d ds =>
    have h := lastOrZero_runningCostsFrom 0 d ds
    have hd := days_sum_eq_allEntries_cost (d :: ds)
    unfold runningCosts
    omega

/-- **Empty days are neutral**: adding a day with no entries does not change total daily cost. -/
theorem empty_day_neutral (before after : List (List Entry)) :
    ((before ++ [] :: after).map dayCost).sum = ((before ++ after).map dayCost).sum := by
  have he : dayCost [] = 0 := by simp [dayCost, cost, net]
  rw [List.map_append, List.sum_append, List.map_cons, List.sum_cons, he,
      List.map_append, List.sum_append]
  omega

end CashFlux.Events
