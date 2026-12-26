/-
SPDX-License-Identifier: MIT

Schedule C business expense grouping, tax-year form line mapping, tax gathering buckets,
net business profit conservation, exclusion invariance, and deduction-rate rounding bounds.
Go: internal/schedulec (Form, LineOf, Group) and internal/taxgather (Gather, GatherWithLinks,
NetIncomeWithLinks).
-/
import CashFlux.Rounding

namespace CashFlux.ScheduleC

/-! ### Schedule C form-line taxonomy by tax year -/

/-- The 22 Schedule C line slots on the 2018-2025 forms (key 8, vehicle loan interest,
did not have its own line and merged into slot 9, other interest). -/
def slotsBefore2026 : List Nat :=
  [1, 2, 3, 4, 5, 6, 7, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23]

/-- The 23 Schedule C line slots from 2026 onward (key 8 is line 16b, vehicle loan interest;
key 9 shifts to line 16c, other interest). -/
def slotsFrom2026 : List Nat :=
  [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23]

/-- Ordered Schedule C form slots for `year`, matching `schedulec.Form`. -/
def formSlots (year : Nat) : List Nat :=
  if year < 2026 then slotsBefore2026 else slotsFrom2026

/-- Maps a category's stored Schedule C key (`1..23`, or `0` / out-of-range when unassigned)
to the form slot of `year` (`0` means unassigned). Matching `schedulec.LineOf`:
before 2026, key `8` (`16-vehicle`) lands on slot `9` (`16b`, other interest). -/
def formSlot (key year : Nat) : Nat :=
  if 1 ≤ key ∧ key ≤ 23 then
    if key = 8 ∧ year < 2026 then 9 else key
  else 0

/-- Number of times `target` appears in `ks`. -/
def countEq (target : Nat) : List Nat → Nat
  | [] => 0
  | s :: rest => (if target = s then 1 else 0) + countEq target rest

theorem countEq_zero_slotsBefore2026 : countEq 0 slotsBefore2026 = 0 := rfl

theorem countEq_zero_slotsFrom2026 : countEq 0 slotsFrom2026 = 0 := rfl

theorem countEq_zero_formSlots (year : Nat) : countEq 0 (formSlots year) = 0 := by
  unfold formSlots
  by_cases h : year < 2026
  · rw [ite_eq_left h]; exact countEq_zero_slotsBefore2026
  · rw [ite_eq_right h]; exact countEq_zero_slotsFrom2026

theorem countEq_slotsBefore2026 : ∀ s, 1 ≤ s ∧ s ≤ 23 ∧ s ≠ 8 → countEq s slotsBefore2026 = 1
  | 0, h => by omega
  | 1, _ => rfl | 2, _ => rfl | 3, _ => rfl | 4, _ => rfl | 5, _ => rfl | 6, _ => rfl | 7, _ => rfl
  | 8, h => by omega
  | 9, _ => rfl | 10, _ => rfl | 11, _ => rfl | 12, _ => rfl | 13, _ => rfl | 14, _ => rfl
  | 15, _ => rfl | 16, _ => rfl | 17, _ => rfl | 18, _ => rfl | 19, _ => rfl | 20, _ => rfl
  | 21, _ => rfl | 22, _ => rfl | 23, _ => rfl
  | _ + 24, h => by omega

theorem countEq_slotsFrom2026 : ∀ s, 1 ≤ s ∧ s ≤ 23 → countEq s slotsFrom2026 = 1
  | 0, h => by omega
  | 1, _ => rfl | 2, _ => rfl | 3, _ => rfl | 4, _ => rfl | 5, _ => rfl | 6, _ => rfl | 7, _ => rfl
  | 8, _ => rfl | 9, _ => rfl | 10, _ => rfl | 11, _ => rfl | 12, _ => rfl | 13, _ => rfl
  | 14, _ => rfl | 15, _ => rfl | 16, _ => rfl | 17, _ => rfl | 18, _ => rfl | 19, _ => rfl
  | 20, _ => rfl | 21, _ => rfl | 22, _ => rfl | 23, _ => rfl
  | _ + 24, h => by omega

theorem countEq_formSlot_valid (key year : Nat) (hk : 1 ≤ key ∧ key ≤ 23) :
    countEq (formSlot key year) (formSlots year) = 1 := by
  unfold formSlot formSlots
  rw [ite_eq_left hk]
  by_cases hy : year < 2026
  · rw [ite_eq_left hy]
    by_cases h8 : key = 8
    · rw [ite_eq_left ⟨h8, hy⟩]
      exact countEq_slotsBefore2026 9 (by omega)
    · rw [ite_eq_right (fun hc => h8 hc.1)]
      exact countEq_slotsBefore2026 key (by omega)
  · rw [ite_eq_right hy, ite_eq_right (fun hc => hy hc.2)]
    exact countEq_slotsFrom2026 key hk

theorem formSlot_ne_zero (key year : Nat) (hk : 1 ≤ key ∧ key ≤ 23) :
    formSlot key year ≠ 0 := by
  unfold formSlot
  rw [ite_eq_left hk]
  by_cases h : key = 8 ∧ year < 2026
  · rw [ite_eq_left h]; omega
  · rw [ite_eq_right h]; omega

theorem formSlot_invalid (key year : Nat) (hk : ¬ (1 ≤ key ∧ key ≤ 23)) :
    formSlot key year = 0 := by
  unfold formSlot
  rw [ite_eq_right hk]

theorem indicatorSum_eq_count (ks : List Nat) (target : Nat) (v : Int) :
    (ks.map fun s => if target = s then v else 0).sum = (countEq target ks : Int) * v := by
  induction ks with
  | nil => simp [countEq]
  | cons s rest ih =>
    simp only [List.map_cons, List.sum_cons, countEq, ih]
    by_cases h : target = s
    · rw [ite_eq_left h, ite_eq_left h]
      have h1 : ((1 : Nat) : Int) = 1 := rfl
      rw [Int.natCast_add, h1, Int.add_mul, Int.one_mul]
    · rw [ite_eq_right h, ite_eq_right h, Nat.zero_add, Int.zero_add]

theorem sum_zero_map {α : Type} (l : List α) : (l.map fun _ => (0 : Int)).sum = 0 := by
  induction l with
  | nil => rfl
  | cons _ rest ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    omega

theorem sum_map_add {α : Type} (l : List α) (f g : α → Int) :
    (l.map fun x => f x + g x).sum = (l.map f).sum + (l.map g).sum := by
  induction l with
  | nil => simp
  | cons x rest ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    omega

theorem map_congr_sum {α : Type} (l : List α) (f g : α → Int) (h : ∀ x, f x = g x) :
    (l.map f).sum = (l.map g).sum := by
  induction l with
  | nil => rfl
  | cons x rest ih =>
    simp only [List.map_cons, List.sum_cons, h x, ih]

theorem sum_map_nonneg {α : Type} (l : List α) (f : α → Int) (h : ∀ x, 0 ≤ f x) :
    0 ≤ (l.map f).sum := by
  induction l with
  | nil => simp
  | cons x rest ih =>
    have hx := h x
    simp only [List.map_cons, List.sum_cons]
    omega

/-! ### Ledger entries, income, deductions, Schedule C lines, and tax gathering -/

/-- Classification of a ledger entry for Schedule C and tax-gathering rollups.
Only `income` and `expense` are reportable movements in the tax window; transfers,
report-excluded entries, balance checkpoints, and out-of-window entries never count. -/
inductive EntryKind where
  | income
  | expense
  | transfer
  | excluded
  | checkpoint
  | outOfWindow
  deriving DecidableEq, Repr

/-- Whether an entry kind is a reportable movement inside the tax window. -/
def isReportable : EntryKind → Bool
  | .income => true
  | .expense => true
  | .transfer => false
  | .excluded => false
  | .checkpoint => false
  | .outOfWindow => false

/-- One ledger entry (in base-currency minor units, after refund netting). -/
structure Entry where
  kind : EntryKind
  amount : Int
  deductible : Bool
  lineKey : Nat
  charitable : Bool
  interest : Bool
  hasReceipt : Bool
  deriving DecidableEq, Repr

/-- Positive income magnitude (`0` for non-positive amounts). -/
def incomeMag (amount : Int) : Int :=
  if 0 < amount then amount else 0

/-- Positive spending magnitude (`0` for non-negative amounts). -/
def spendMag (amount : Int) : Int :=
  if amount < 0 then -amount else 0

theorem incomeMag_nonneg (amount : Int) : 0 ≤ incomeMag amount := by
  unfold incomeMag
  by_cases h : 0 < amount
  · rw [ite_eq_left h]; omega
  · rw [ite_eq_right h]; omega

theorem spendMag_nonneg (amount : Int) : 0 ≤ spendMag amount := by
  unfold spendMag
  by_cases h : amount < 0
  · rw [ite_eq_left h]; omega
  · rw [ite_eq_right h]; omega

/-- Contribution of one entry to gross reportable income (`taxgather.NetIncome.IncomeMinor`). -/
def incomeContribution (e : Entry) : Int :=
  match e.kind with
  | .income => incomeMag e.amount
  | _ => 0

/-- Contribution of one entry to total deductible expenses (`taxgather.NetIncome.DeductibleMinor`,
`taxgather.Summary.Deductible.Total`, and `schedulec.Group`). -/
def deductibleContribution (e : Entry) : Int :=
  match e.kind, e.deductible with
  | .expense, true => spendMag e.amount
  | _, _ => 0

/-- Contribution of one entry to charitable donations (`taxgather.Summary.Charitable.Total`). -/
def charitableContribution (e : Entry) : Int :=
  match e.kind, e.charitable with
  | .expense, true => spendMag e.amount
  | _, _ => 0

/-- Contribution of one entry to interest paid (`taxgather.Summary.InterestPaid.Total`). -/
def interestContribution (e : Entry) : Int :=
  match e.kind, e.interest with
  | .expense, true => spendMag e.amount
  | _, _ => 0

/-- Contribution of one entry to missing-receipt gaps (`taxgather.Summary.Gaps`):
the union of deductible or charitable spending when no receipt is attached, counted once. -/
def gapContribution (e : Entry) : Int :=
  match e.kind, e.hasReceipt, e.deductible, e.charitable with
  | .expense, false, true, _ => spendMag e.amount
  | .expense, false, false, true => spendMag e.amount
  | _, _, _, _ => 0

/-- Gross reportable income across all entries. -/
def grossIncome (es : List Entry) : Int :=
  (es.map incomeContribution).sum

/-- Total deductible expenses across all entries. -/
def totalDeductions (es : List Entry) : Int :=
  (es.map deductibleContribution).sum

/-- Net profit (or loss when negative): gross income minus total deductions. -/
def netProfit (es : List Entry) : Int :=
  grossIncome es - totalDeductions es

/-- Contribution of one entry to Schedule C line `slot` in `year`. -/
def lineContribution (year slot : Nat) (e : Entry) : Int :=
  if formSlot e.lineKey year = slot then deductibleContribution e else 0

/-- Total deductible spending grouped onto Schedule C line `slot` in `year`. -/
def lineTotal (year slot : Nat) (es : List Entry) : Int :=
  (es.map (lineContribution year slot)).sum

/-- Sum of all classified Schedule C form lines for `year` (`schedulec.Summary.Total`). -/
def classifiedTotal (year : Nat) (es : List Entry) : Int :=
  ((formSlots year).map fun slot => lineTotal year slot es).sum

/-- Deductible spending in categories without a valid Schedule C line
(`schedulec.Summary.UnassignedMinor`). -/
def unassignedTotal (year : Nat) (es : List Entry) : Int :=
  lineTotal year 0 es

/-- Charitable donations total and distinct entry count. -/
def charitableTotal (es : List Entry) : Int :=
  (es.map charitableContribution).sum

def charitableCount (es : List Entry) : Nat :=
  (es.filter fun e => decide (0 < charitableContribution e)).length

/-- Interest paid total and distinct entry count. -/
def interestTotal (es : List Entry) : Int :=
  (es.map interestContribution).sum

def interestCount (es : List Entry) : Nat :=
  (es.filter fun e => decide (0 < interestContribution e)).length

/-- Missing-receipt gap total and distinct entry count. -/
def gapTotal (es : List Entry) : Int :=
  (es.map gapContribution).sum

def gapCount (es : List Entry) : Nat :=
  (es.filter fun e => decide (0 < gapContribution e)).length

/-! ### Conservation theorems -/

/-- **Net profit conservation**: net profit equals gross income minus total deductions. -/
theorem netProfit_eq_gross_sub_deductions (es : List Entry) :
    netProfit es = grossIncome es - totalDeductions es := rfl

/-- **Net profit reconciliation**: net profit plus total deductions recovers gross income,
to the cent. -/
theorem netProfit_reconciles (es : List Entry) :
    netProfit es + totalDeductions es = grossIncome es := by
  unfold netProfit
  omega

theorem lineTotal_cons (year slot : Nat) (e : Entry) (rest : List Entry) :
    lineTotal year slot (e :: rest) = lineContribution year slot e + lineTotal year slot rest := by
  unfold lineTotal
  simp only [List.map_cons, List.sum_cons]

theorem classifiedTotal_nil (year : Nat) : classifiedTotal year [] = 0 := by
  unfold classifiedTotal lineTotal
  simp only [List.map_nil, List.sum_nil]
  exact sum_zero_map (formSlots year)

theorem classifiedTotal_cons (year : Nat) (e : Entry) (rest : List Entry) :
    classifiedTotal year (e :: rest) =
      ((formSlots year).map fun slot => lineContribution year slot e).sum +
        classifiedTotal year rest := by
  unfold classifiedTotal
  rw [map_congr_sum (formSlots year) _ _ (fun slot => lineTotal_cons year slot e rest)]
  exact sum_map_add (formSlots year) _ _

theorem entry_classified_eq (year : Nat) (e : Entry) :
    ((formSlots year).map fun slot => lineContribution year slot e).sum =
      if 1 ≤ e.lineKey ∧ e.lineKey ≤ 23 then deductibleContribution e else 0 := by
  unfold lineContribution
  rw [indicatorSum_eq_count (formSlots year) (formSlot e.lineKey year) (deductibleContribution e)]
  by_cases hk : 1 ≤ e.lineKey ∧ e.lineKey ≤ 23
  · rw [countEq_formSlot_valid e.lineKey year hk, ite_eq_left hk]
    have h1 : ((1 : Nat) : Int) = 1 := rfl
    rw [h1]; omega
  · rw [formSlot_invalid e.lineKey year hk, countEq_zero_formSlots year, ite_eq_right hk]
    have h0 : ((0 : Nat) : Int) = 0 := rfl
    rw [h0]; omega

theorem entry_unassigned_eq (year : Nat) (e : Entry) :
    lineContribution year 0 e =
      if 1 ≤ e.lineKey ∧ e.lineKey ≤ 23 then 0 else deductibleContribution e := by
  unfold lineContribution
  by_cases hk : 1 ≤ e.lineKey ∧ e.lineKey ≤ 23
  · rw [ite_eq_right (formSlot_ne_zero e.lineKey year hk), ite_eq_left hk]
  · rw [formSlot_invalid e.lineKey year hk, ite_eq_left rfl, ite_eq_right hk]

theorem entry_classified_add_unassigned (year : Nat) (e : Entry) :
    ((formSlots year).map fun slot => lineContribution year slot e).sum +
      lineContribution year 0 e = deductibleContribution e := by
  rw [entry_classified_eq, entry_unassigned_eq]
  by_cases hk : 1 ≤ e.lineKey ∧ e.lineKey ≤ 23
  · rw [ite_eq_left hk, ite_eq_left hk]; omega
  · rw [ite_eq_right hk, ite_eq_right hk]; omega

/-- **Schedule C line conservation**: the sum of all classified Schedule C line totals plus
unassigned deductible spending equals total deductions, to the cent. -/
theorem totalDeductions_eq_classified_add_unassigned (year : Nat) (es : List Entry) :
    classifiedTotal year es + unassignedTotal year es = totalDeductions es := by
  induction es with
  | nil =>
    rw [classifiedTotal_nil]
    simp [unassignedTotal, lineTotal, totalDeductions]
  | cons e rest ih =>
    rw [classifiedTotal_cons]
    unfold unassignedTotal totalDeductions at ih ⊢
    rw [lineTotal_cons]
    simp only [List.map_cons, List.sum_cons]
    have he := entry_classified_add_unassigned year e
    omega

/-- **Complete-assignment conservation**: when every deductible entry carries a valid Schedule C
line key, `totalDeductions` equals the sum of the Schedule C form line totals. -/
theorem totalDeductions_eq_sum_lines (year : Nat) (es : List Entry)
    (hassigned : ∀ e ∈ es, deductibleContribution e = 0 ∨ (1 ≤ e.lineKey ∧ e.lineKey ≤ 23)) :
    totalDeductions es = ((formSlots year).map fun slot => lineTotal year slot es).sum := by
  have hun : unassignedTotal year es = 0 := by
    unfold unassignedTotal lineTotal
    induction es with
    | nil => simp
    | cons e rest ih =>
      have he := hassigned e List.mem_cons_self
      have hrest := ih (fun x hx => hassigned x (List.mem_cons_of_mem _ hx))
      simp only [List.map_cons, List.sum_cons, entry_unassigned_eq]
      rcases he with hz | hk
      · by_cases hvalid : 1 ≤ e.lineKey ∧ e.lineKey ≤ 23
        · rw [ite_eq_left hvalid]; omega
        · rw [ite_eq_right hvalid, hz]; omega
      · rw [ite_eq_left hk]; omega
  have hcons := totalDeductions_eq_classified_add_unassigned year es
  unfold classifiedTotal at hcons
  omega

/-- **Tax-year reclassification conservation**: changing the form year (such as splitting vehicle
loan interest off line 16b in 2026 or renumbering 27a to 27b in 2025) preserves both classified
and unassigned deductible totals identically. -/
theorem year_reclassification_conserves (y1 y2 : Nat) (es : List Entry) :
    classifiedTotal y1 es = classifiedTotal y2 es ∧
      unassignedTotal y1 es = unassignedTotal y2 es := by
  induction es with
  | nil =>
    rw [classifiedTotal_nil, classifiedTotal_nil]
    simp [unassignedTotal, lineTotal]
  | cons e rest ih =>
    rw [classifiedTotal_cons, classifiedTotal_cons]
    rw [entry_classified_eq y1 e, entry_classified_eq y2 e]
    unfold unassignedTotal at ih ⊢
    rw [lineTotal_cons, lineTotal_cons, entry_unassigned_eq y1 e, entry_unassigned_eq y2 e]
    omega

theorem formSlot_eq_9_before_2026 (key year : Nat) (hy : year < 2026) :
    formSlot key year = 9 ↔ key = 8 ∨ key = 9 := by
  unfold formSlot
  by_cases hk : 1 ≤ key ∧ key ≤ 23
  · rw [ite_eq_left hk]
    by_cases h8 : key = 8
    · rw [ite_eq_left ⟨h8, hy⟩]
      exact ⟨fun _ => Or.inl h8, fun _ => rfl⟩
    · rw [ite_eq_right (fun hc => h8 hc.1)]
      exact ⟨fun h9 => Or.inr h9, fun h => by rcases h with h | h <;> omega⟩
  · rw [ite_eq_right hk]
    exact ⟨fun hc => by omega, fun h => by rcases h with h | h <;> omega⟩

/-- Before 2026, vehicle loan interest (key 8) merges into other interest (slot 9, line 16b). -/
theorem vehicleLoan_merges_before_2026 (year : Nat) (hy : year < 2026) (es : List Entry) :
    lineTotal year 9 es =
      (es.map fun e => if e.lineKey = 8 ∨ e.lineKey = 9 then deductibleContribution e else 0).sum := by
  unfold lineTotal
  apply map_congr_sum
  intro e
  unfold lineContribution
  by_cases h : e.lineKey = 8 ∨ e.lineKey = 9
  · rw [ite_eq_left ((formSlot_eq_9_before_2026 e.lineKey year hy).mpr h), ite_eq_left h]
  · have hne : formSlot e.lineKey year ≠ 9 :=
      fun heq => h ((formSlot_eq_9_before_2026 e.lineKey year hy).mp heq)
    rw [ite_eq_right hne, ite_eq_right h]

/-- From 2026 onward, vehicle loan interest (slot 8, line 16b) and other interest (slot 9, line 16c)
separate cleanly and conserve their combined total. -/
theorem vehicleLoan_splits_from_2026 (year : Nat) (hy : 2026 ≤ year) (es : List Entry) :
    lineTotal year 8 es + lineTotal year 9 es =
      (es.map fun e => if e.lineKey = 8 ∨ e.lineKey = 9 then deductibleContribution e else 0).sum := by
  unfold lineTotal
  rw [← sum_map_add]
  apply map_congr_sum
  intro e
  unfold lineContribution formSlot
  by_cases hk : 1 ≤ e.lineKey ∧ e.lineKey ≤ 23
  · rw [ite_eq_left hk, ite_eq_right (by omega : ¬ (e.lineKey = 8 ∧ year < 2026))]
    by_cases h8 : e.lineKey = 8
    · rw [ite_eq_left h8, ite_eq_right (by omega : ¬ e.lineKey = 9), ite_eq_left (Or.inl h8)]
      omega
    · by_cases h9 : e.lineKey = 9
      · rw [ite_eq_right h8, ite_eq_left h9, ite_eq_left (Or.inr h9)]
        omega
      · rw [ite_eq_right h8, ite_eq_right h9, ite_eq_right (by omega : ¬ (e.lineKey = 8 ∨ e.lineKey = 9))]
        omega
  · rw [ite_eq_right hk, ite_eq_right (by omega : ¬ (0 : Nat) = 8), ite_eq_right (by omega : ¬ (0 : Nat) = 9)]
    rw [ite_eq_right (by omega : ¬ (e.lineKey = 8 ∨ e.lineKey = 9))]
    omega

/-! ### Non-negativity and bucket / gap bounds -/

theorem incomeContribution_nonneg (e : Entry) : 0 ≤ incomeContribution e := by
  obtain ⟨kind, amount, _, _, _, _, _⟩ := e
  have hmag := incomeMag_nonneg amount
  unfold incomeContribution
  cases kind <;> dsimp only <;> omega

theorem deductibleContribution_nonneg (e : Entry) : 0 ≤ deductibleContribution e := by
  obtain ⟨kind, amount, deductible, _, _, _, _⟩ := e
  have hmag := spendMag_nonneg amount
  unfold deductibleContribution
  cases kind <;> cases deductible <;> dsimp only <;> omega

theorem charitableContribution_nonneg (e : Entry) : 0 ≤ charitableContribution e := by
  obtain ⟨kind, amount, _, _, charitable, _, _⟩ := e
  have hmag := spendMag_nonneg amount
  unfold charitableContribution
  cases kind <;> cases charitable <;> dsimp only <;> omega

theorem interestContribution_nonneg (e : Entry) : 0 ≤ interestContribution e := by
  obtain ⟨kind, amount, _, _, _, interest, _⟩ := e
  have hmag := spendMag_nonneg amount
  unfold interestContribution
  cases kind <;> cases interest <;> dsimp only <;> omega

theorem gapContribution_nonneg (e : Entry) : 0 ≤ gapContribution e := by
  obtain ⟨kind, amount, deductible, _, charitable, _, hasReceipt⟩ := e
  have hmag := spendMag_nonneg amount
  unfold gapContribution
  cases kind <;> cases hasReceipt <;> cases deductible <;> cases charitable <;> dsimp only <;> omega

theorem lineContribution_nonneg (year slot : Nat) (e : Entry) : 0 ≤ lineContribution year slot e := by
  have hded := deductibleContribution_nonneg e
  unfold lineContribution
  by_cases h : formSlot e.lineKey year = slot
  · rw [ite_eq_left h]; exact hded
  · rw [ite_eq_right h]; omega

/-- **Non-negativity of gross receipts.** -/
theorem grossIncome_nonneg (es : List Entry) : 0 ≤ grossIncome es :=
  sum_map_nonneg es incomeContribution incomeContribution_nonneg

/-- **Non-negativity of total deductions.** -/
theorem totalDeductions_nonneg (es : List Entry) : 0 ≤ totalDeductions es :=
  sum_map_nonneg es deductibleContribution deductibleContribution_nonneg

/-- **Non-negativity of every Schedule C expense line total.** -/
theorem lineTotal_nonneg (year slot : Nat) (es : List Entry) : 0 ≤ lineTotal year slot es :=
  sum_map_nonneg es (lineContribution year slot) (lineContribution_nonneg year slot)

/-- **Non-negativity of classified Schedule C total.** -/
theorem classifiedTotal_nonneg (year : Nat) (es : List Entry) : 0 ≤ classifiedTotal year es :=
  sum_map_nonneg (formSlots year) (fun slot => lineTotal year slot es)
    (fun slot => lineTotal_nonneg year slot es)

/-- **Non-negativity of unassigned deductible spending.** -/
theorem unassignedTotal_nonneg (year : Nat) (es : List Entry) : 0 ≤ unassignedTotal year es :=
  lineTotal_nonneg year 0 es

/-- **Non-negativity of charitable and interest buckets and receipt gaps.** -/
theorem charitableTotal_nonneg (es : List Entry) : 0 ≤ charitableTotal es :=
  sum_map_nonneg es charitableContribution charitableContribution_nonneg

theorem interestTotal_nonneg (es : List Entry) : 0 ≤ interestTotal es :=
  sum_map_nonneg es interestContribution interestContribution_nonneg

theorem gapTotal_nonneg (es : List Entry) : 0 ≤ gapTotal es :=
  sum_map_nonneg es gapContribution gapContribution_nonneg

theorem gapContribution_le_sum (e : Entry) :
    gapContribution e ≤ deductibleContribution e + charitableContribution e := by
  obtain ⟨kind, amount, deductible, _, charitable, _, hasReceipt⟩ := e
  have hmag := spendMag_nonneg amount
  unfold gapContribution deductibleContribution charitableContribution
  cases kind <;> cases hasReceipt <;> cases deductible <;> cases charitable <;> dsimp only <;> omega

/-- **Gap union bound**: receipt gaps count the union of deductible and charitable expenses once
per transaction, so total missing-receipt gap amount never exceeds `totalDeductions + charitableTotal`. -/
theorem gapTotal_le_union_bound (es : List Entry) :
    gapTotal es ≤ totalDeductions es + charitableTotal es := by
  induction es with
  | nil => simp [gapTotal, totalDeductions, charitableTotal]
  | cons e rest ih =>
    have he := gapContribution_le_sum e
    unfold gapTotal totalDeductions charitableTotal at ih ⊢
    simp only [List.map_cons, List.sum_cons]
    omega

/-- Net profit never exceeds gross income, and is bounded below by `-totalDeductions`. -/
theorem netProfit_bounds (es : List Entry) :
    -totalDeductions es ≤ netProfit es ∧ netProfit es ≤ grossIncome es := by
  have hg := grossIncome_nonneg es
  have hd := totalDeductions_nonneg es
  unfold netProfit
  omega

/-! ### Exclusion invariance (transfers, excluded, checkpoints, out-of-window, personal) -/

theorem nonReportable_zero_contributions (e : Entry) (h : isReportable e.kind = false) :
    incomeContribution e = 0 ∧
    deductibleContribution e = 0 ∧
    charitableContribution e = 0 ∧
    interestContribution e = 0 ∧
    gapContribution e = 0 := by
  obtain ⟨kind, _, _, _, _, _, _⟩ := e
  unfold isReportable at h
  unfold incomeContribution deductibleContribution charitableContribution interestContribution gapContribution
  cases kind
  · cases h
  · cases h
  · exact ⟨rfl, rfl, rfl, rfl, rfl⟩
  · exact ⟨rfl, rfl, rfl, rfl, rfl⟩
  · exact ⟨rfl, rfl, rfl, rfl, rfl⟩
  · exact ⟨rfl, rfl, rfl, rfl, rfl⟩

theorem filter_reportable_sum (f : Entry → Int)
    (hzero : ∀ e, isReportable e.kind = false → f e = 0)
    (es : List Entry) :
    ((es.filter fun e => isReportable e.kind).map f).sum = (es.map f).sum := by
  induction es with
  | nil => simp
  | cons e rest ih =>
    cases hr : isReportable e.kind
    · have hz := hzero e hr
      simp only [List.filter_cons, hr]
      simp [hz, ih]
    · simp only [List.filter_cons, hr]
      simp [ih]

/-- Excluding transfers, report-excluded entries, checkpoints, and out-of-window entries never
changes gross income. -/
theorem filter_reportable_grossIncome (es : List Entry) :
    grossIncome (es.filter fun e => isReportable e.kind) = grossIncome es :=
  filter_reportable_sum incomeContribution (fun e h => (nonReportable_zero_contributions e h).1) es

/-- Excluding transfers, report-excluded entries, checkpoints, and out-of-window entries never
changes total deductions. -/
theorem filter_reportable_totalDeductions (es : List Entry) :
    totalDeductions (es.filter fun e => isReportable e.kind) = totalDeductions es :=
  filter_reportable_sum deductibleContribution (fun e h => (nonReportable_zero_contributions e h).2.1) es

/-- **Exclusion invariance of business net profit**: filtering out transfers, excluded entries,
balance checkpoints, and out-of-window entries leaves net profit identically unchanged. -/
theorem filter_reportable_netProfit (es : List Entry) :
    netProfit (es.filter fun e => isReportable e.kind) = netProfit es := by
  unfold netProfit
  rw [filter_reportable_grossIncome, filter_reportable_totalDeductions]

/-- Filtering out non-reportable entries leaves every Schedule C line total unchanged. -/
theorem filter_reportable_lineTotal (year slot : Nat) (es : List Entry) :
    lineTotal year slot (es.filter fun e => isReportable e.kind) = lineTotal year slot es := by
  apply filter_reportable_sum
  intro e h
  have hd := (nonReportable_zero_contributions e h).2.1
  unfold lineContribution
  rw [hd]
  by_cases hs : formSlot e.lineKey year = slot
  · rw [ite_eq_left hs]
  · rw [ite_eq_right hs]

/-- Filtering out non-reportable entries leaves the classified Schedule C total unchanged. -/
theorem filter_reportable_classifiedTotal (year : Nat) (es : List Entry) :
    classifiedTotal year (es.filter fun e => isReportable e.kind) = classifiedTotal year es := by
  unfold classifiedTotal
  apply map_congr_sum
  intro slot
  exact filter_reportable_lineTotal year slot es

theorem sum_insert_zero (f : Entry → Int) (before after : List Entry) (e : Entry) (hz : f e = 0) :
    ((before ++ e :: after).map f).sum = ((before ++ after).map f).sum := by
  simp only [List.map_append, List.map_cons, List.sum_append, List.sum_cons, hz]
  omega

/-- **Transfer / non-reportable insertion invariance**: inserting or removing any transfer,
report-excluded entry, balance checkpoint, or out-of-window entry anywhere in the ledger never
alters business net profit. -/
theorem insert_nonReportable_netProfit (before after : List Entry) (e : Entry)
    (h : isReportable e.kind = false) :
    netProfit (before ++ e :: after) = netProfit (before ++ after) := by
  obtain ⟨hinc, hded, _, _, _⟩ := nonReportable_zero_contributions e h
  unfold netProfit grossIncome totalDeductions
  rw [sum_insert_zero incomeContribution before after e hinc]
  rw [sum_insert_zero deductibleContribution before after e hded]

/-- **Personal / non-deductible expense invariance**: inserting or removing a non-deductible
expense (even one carrying a Schedule C tax line) never alters business net profit. -/
theorem insert_nonDeductible_expense_netProfit (before after : List Entry) (e : Entry)
    (hk : e.kind = .expense) (hd : e.deductible = false) :
    netProfit (before ++ e :: after) = netProfit (before ++ after) := by
  have hinc : incomeContribution e = 0 := by unfold incomeContribution; rw [hk]
  have hded : deductibleContribution e = 0 := by unfold deductibleContribution; rw [hk, hd]
  unfold netProfit grossIncome totalDeductions
  rw [sum_insert_zero incomeContribution before after e hinc]
  rw [sum_insert_zero deductibleContribution before after e hded]

/-! ### Exact integer rounding bounds for deduction rates, 50% meals, and SE tax -/

/-- Exact half-away-from-zero percentage share of a non-negative amount: `round(amount * num / den)`,
matching `money.MulDiv(amount, num, den, money.RoundHalfAwayFromZero)`. -/
def rateShare (amount num den : Nat) : Nat :=
  CashFlux.roundNat (amount * num) den

/-- 50% deductible share of business meals spending (IRS Schedule C Line 24b note),
rounded half away from zero. -/
def mealsDeductible (spent : Nat) : Nat :=
  rateShare spent 50 100

/-- Self-employment tax earnings base: 92.35% (`9235 / 10000`, IRS Schedule SE Line 4a)
of positive net profit, zero when net profit is zero or a loss. -/
def seTaxBase (net : Int) : Nat :=
  if 0 < net then rateShare net.natAbs 9235 10000 else 0

/-- Self-employment tax estimate: 15.3% (`153 / 1000`, 12.4% OASDI + 2.9% Medicare)
of the SE tax base, rounded half away from zero. -/
def seTax (net : Int) : Nat :=
  rateShare (seTaxBase net) 153 1000

/-- **Exact rounding bounds for any deduction or tax rate**: `rateShare` stays within half a minor
unit of the exact rational `amount * num / den`, with exact halves rounded away from zero. -/
theorem rateShare_bounds (amount num den : Nat) (hd : 0 < den) :
    2 * den * rateShare amount num den ≤ 2 * (amount * num) + den ∧
    2 * (amount * num) < 2 * den * rateShare amount num den + den :=
  CashFlux.roundNat_bounds (amount * num) den hd

theorem rateShare_zero_amount (num den : Nat) (hd : 0 < den) :
    rateShare 0 num den = 0 := by
  unfold rateShare CashFlux.roundNat
  have hz : 2 * (0 * num) + den = den := by simp
  rw [hz]
  exact Nat.div_eq_of_lt (by omega : den < 2 * den)

theorem rateShare_full (amount den : Nat) (hd : 0 < den) :
    rateShare amount den den = amount := by
  unfold rateShare CashFlux.roundNat
  have heq : 2 * (amount * den) + den = den + amount * (2 * den) := by
    rw [Nat.add_comm, ← Nat.mul_assoc, Nat.mul_comm 2 amount, Nat.mul_assoc]
  rw [heq, Nat.add_mul_div_right den amount (by omega : 0 < 2 * den)]
  rw [Nat.div_eq_of_lt (by omega : den < 2 * den), Nat.zero_add]

theorem rateShare_mono_amount {a1 a2 : Nat} (num den : Nat) (h : a1 ≤ a2) :
    rateShare a1 num den ≤ rateShare a2 num den := by
  unfold rateShare CashFlux.roundNat
  have hm : a1 * num ≤ a2 * num := Nat.mul_le_mul_right num h
  exact Nat.div_le_div_right (by omega)

theorem rateShare_mono_num (amount : Nat) {n1 n2 : Nat} (den : Nat) (h : n1 ≤ n2) :
    rateShare amount n1 den ≤ rateShare amount n2 den := by
  unfold rateShare CashFlux.roundNat
  have hm : amount * n1 ≤ amount * n2 := Nat.mul_le_mul_left amount h
  exact Nat.div_le_div_right (by omega)

/-- **Rate cap**: any deduction rate of at most 100% (`num ≤ den`) never exceeds the original
amount. -/
theorem rateShare_le_amount (amount num den : Nat) (hd : 0 < den) (hle : num ≤ den) :
    rateShare amount num den ≤ amount := by
  have h := rateShare_mono_num amount den hle
  rw [rateShare_full amount den hd] at h
  exact h

/-- **50% meals closed form**: half-away-from-zero 50% of `spent` equals `(spent + 1) / 2`. -/
theorem mealsDeductible_eq_half (spent : Nat) :
    mealsDeductible spent = (spent + 1) / 2 := by
  unfold mealsDeductible rateShare CashFlux.roundNat
  omega

/-- **50% meals exact integer bounds**: `spent ≤ 2 * mealsDeductible ≤ spent + 1`, and never
exceeds `spent`. -/
theorem mealsDeductible_bounds (spent : Nat) :
    2 * mealsDeductible spent ≤ spent + 1 ∧
    spent ≤ 2 * mealsDeductible spent ∧
    mealsDeductible spent ≤ spent := by
  rw [mealsDeductible_eq_half]
  omega

/-- Non-positive net profit (break-even or loss) owes zero self-employment tax. -/
theorem seTaxBase_nonpos (net : Int) (h : net ≤ 0) : seTaxBase net = 0 := by
  unfold seTaxBase
  rw [ite_eq_right (by omega)]

theorem seTax_nonpos (net : Int) (h : net ≤ 0) : seTax net = 0 := by
  unfold seTax
  rw [seTaxBase_nonpos net h]
  exact rateShare_zero_amount 153 1000 (by omega)

/-- The 92.35% SE tax base never exceeds net profit, and the 15.3% SE tax never exceeds its base. -/
theorem seTaxBase_le_net (net : Int) (h : 0 < net) : (seTaxBase net : Int) ≤ net := by
  unfold seTaxBase
  rw [ite_eq_left h]
  have hle := rateShare_le_amount net.natAbs 9235 10000 (by omega) (by omega)
  omega

theorem seTax_le_base (net : Int) : seTax net ≤ seTaxBase net := by
  unfold seTax
  exact rateShare_le_amount (seTaxBase net) 153 1000 (by omega) (by omega)

/-- **Exact rounding bounds for the 92.35% SE tax earnings base.** -/
theorem seTaxBase_bounds (net : Int) (h : 0 < net) :
    20000 * seTaxBase net ≤ 2 * (net.natAbs * 9235) + 10000 ∧
    2 * (net.natAbs * 9235) < 20000 * seTaxBase net + 10000 := by
  unfold seTaxBase
  rw [ite_eq_left h]
  have hb := rateShare_bounds net.natAbs 9235 10000 (by omega)
  omega

/-- **Exact rounding bounds for the 15.3% SE tax.** -/
theorem seTax_bounds (net : Int) :
    2000 * seTax net ≤ 2 * (seTaxBase net * 153) + 1000 ∧
    2 * (seTaxBase net * 153) < 2000 * seTax net + 1000 := by
  unfold seTax
  have hb := rateShare_bounds (seTaxBase net) 153 1000 (by omega)
  omega

end CashFlux.ScheduleC
