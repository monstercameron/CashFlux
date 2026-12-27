/-
SPDX-License-Identifier: MIT

Subscription cadence normalization, monthly/annual totals, selected cancellation savings,
row share and trailing-spending share percentages, and financial summary assembly.
Go: internal/subscriptions (financial.go: MonthlyAmountChecked, AnnualAmountChecked,
MonthlyTotalChecked, AnnualTotalChecked, AnnualSavingsChecked, SharePercentChecked,
SpendingSharePercentChecked, BuildFinancialSummary).
-/
namespace CashFlux.Subscriptions

/-! ### Cadence and per-subscription amounts -/

/-- Recurrence cadence of a detected subscription (`subscriptions.Cadence`). -/
inductive Cadence where
  | weekly
  | monthly
  | yearly
  deriving DecidableEq, Repr

/-- One subscription record for financial calculation (amount is signed minor units, whose
magnitude is taken by `subscriptionMagnitude`). -/
structure Sub where
  name : String
  cadence : Cadence
  amount : Int
  deriving DecidableEq, Repr

/-- Normalized monthly amount matching `Subscription.MonthlyAmountChecked` in `financial.go`,
including the exact overflow-safe weekly decomposition `(a / 3) * 13 + (a % 3) * 13 / 3`. -/
def monthlyAmount (c : Cadence) (amount : Int) : Nat :=
  let a := amount.natAbs
  match c with
  | .yearly => a / 12
  | .weekly => (a / 3) * 13 + (a % 3) * 13 / 3
  | .monthly => a

/-- Annualized cost matching `Subscription.AnnualAmountChecked` in `financial.go`. -/
def annualAmount (c : Cadence) (amount : Int) : Nat :=
  let a := amount.natAbs
  match c with
  | .yearly => a
  | .weekly => a * 52
  | .monthly => a * 12

/-- **Weekly is 52/12 of a month without loss**: the overflow-avoiding decomposition
`(a / 3) * 13 + (a % 3) * 13 / 3` equals `a * 52 / 12` (and `a * 13 / 3`) for every amount `a`. -/
theorem weekly_monthly_eq_52_div_12 (amount : Int) :
    monthlyAmount .weekly amount = amount.natAbs * 52 / 12 ∧
    monthlyAmount .weekly amount = amount.natAbs * 13 / 3 := by
  unfold monthlyAmount
  dsimp only
  let a := amount.natAbs
  have h12 : a * 52 / 12 = a * 13 / 3 := by
    have hnum : a * 52 = (a * 13) * 4 := by omega
    have hden : (12 : Nat) = 3 * 4 := rfl
    rw [hnum, hden, Nat.mul_div_mul_right _ _ (by decide : 0 < 4)]
  have hdm := Nat.div_add_mod a 3
  have hmod : a % 3 < 3 := Nat.mod_lt a (by decide)
  have h13 : a * 13 = (a % 3) * 13 + (a / 3 * 13) * 3 := by
    have := congrArg (· * 13) hdm
    rw [Nat.add_mul] at this
    omega
  have h3 : a * 13 / 3 = (a / 3) * 13 + (a % 3) * 13 / 3 := by
    rw [h13, Nat.add_mul_div_right _ _ (by decide : 0 < 3)]
    omega
  exact ⟨by rw [h12, h3], h3.symm⟩

/-- **Sign symmetry**: `monthlyAmount` and `annualAmount` depend only on magnitude. -/
theorem amounts_neg (c : Cadence) (amount : Int) :
    monthlyAmount c (-amount) = monthlyAmount c amount ∧
    annualAmount c (-amount) = annualAmount c amount := by
  unfold monthlyAmount annualAmount
  rw [Int.natAbs_neg]
  exact ⟨rfl, rfl⟩

/-- **Zero amount gives zero monthly and annual cost** for every cadence. -/
theorem amounts_zero (c : Cadence) :
    monthlyAmount c 0 = 0 ∧ annualAmount c 0 = 0 := by
  cases c <;> simp [monthlyAmount, annualAmount]

/-- **Monthly-to-annual exact floor bounds**: for every cadence (weekly, monthly, yearly),
`monthlyAmount` is the exact floor of `annualAmount / 12`. -/
theorem monthly_eq_annual_div_12 (c : Cadence) (amount : Int) :
    monthlyAmount c amount = annualAmount c amount / 12 ∧
    12 * monthlyAmount c amount ≤ annualAmount c amount ∧
    annualAmount c amount < 12 * (monthlyAmount c amount + 1) := by
  have heq : monthlyAmount c amount = annualAmount c amount / 12 := by
    cases c with
    | yearly => rfl
    | monthly =>
      unfold monthlyAmount annualAmount
      exact (Nat.mul_div_cancel _ (by decide : 0 < 12)).symm
    | weekly =>
      exact (weekly_monthly_eq_52_div_12 amount).1
  rw [heq]
  have hdm := Nat.div_add_mod (annualAmount c amount) 12
  have hlt := Nat.mod_lt (annualAmount c amount) (by decide : 0 < 12)
  exact ⟨rfl, by omega, by omega⟩

/-- **Monotonicity in magnitude**: a larger charge magnitude never lowers monthly or annual cost. -/
theorem amounts_mono (c : Cadence) {a b : Int} (h : a.natAbs ≤ b.natAbs) :
    monthlyAmount c a ≤ monthlyAmount c b ∧ annualAmount c a ≤ annualAmount c b := by
  have hAnn : annualAmount c a ≤ annualAmount c b := by
    cases c <;> (unfold annualAmount; dsimp only; omega)
  have hMon : monthlyAmount c a ≤ monthlyAmount c b := by
    rw [(monthly_eq_annual_div_12 c a).1, (monthly_eq_annual_div_12 c b).1]
    exact Nat.div_le_div_right hAnn
  exact ⟨hMon, hAnn⟩

/-! ### Totals and selected savings (`MonthlyTotalChecked`, `AnnualTotalChecked`, `AnnualSavingsChecked`) -/

/-- Sum of normalized monthly costs across subscriptions (`MonthlyTotalChecked`). -/
def monthlyTotal (subs : List Sub) : Nat :=
  (subs.map fun s => monthlyAmount s.cadence s.amount).sum

/-- Sum of annualized costs across subscriptions (`AnnualTotalChecked`). -/
def annualTotal (subs : List Sub) : Nat :=
  (subs.map fun s => annualAmount s.cadence s.amount).sum

/-- Sum of annualized costs for subscriptions whose name satisfies `sel` (`AnnualSavingsChecked`). -/
def annualSavings (subs : List Sub) (sel : String → Bool) : Nat :=
  ((subs.filter fun s => sel s.name).map fun s => annualAmount s.cadence s.amount).sum

/-- **Totals reconciliation**: `12 * monthlyTotal ≤ annualTotal`, and the truncation gap across
`n` subscriptions is strictly less than `12 * n` (0 when empty). -/
theorem totals_monthly_annual_bounds (subs : List Sub) :
    12 * monthlyTotal subs ≤ annualTotal subs ∧
    annualTotal subs ≤ 12 * monthlyTotal subs + 11 * subs.length := by
  induction subs with
  | nil => simp [monthlyTotal, annualTotal]
  | cons s rest ih =>
    obtain ⟨_, hlo, hhi⟩ := monthly_eq_annual_div_12 s.cadence s.amount
    simp only [monthlyTotal, annualTotal, List.map_cons, List.sum_cons, List.length_cons] at ih ⊢
    omega

/-- **Savings partition conservation**: selected annual savings plus unselected annual cost equals
total annual cost, to the cent. -/
theorem annualSavings_partition (subs : List Sub) (sel : String → Bool) :
    annualSavings subs sel + annualSavings subs (fun name => !sel name) = annualTotal subs := by
  induction subs with
  | nil => simp [annualSavings, annualTotal]
  | cons s rest ih =>
    unfold annualSavings annualTotal at ih ⊢
    dsimp only at ih
    cases hs : sel s.name <;> simp [hs] <;> omega

/-- **Savings bounds**: selected savings never exceed the total annual cost of `subs`, equal `0`
when nothing is selected, and equal `annualTotal subs` when everything is selected. -/
theorem annualSavings_bounds (subs : List Sub) (sel : String → Bool) :
    annualSavings subs sel ≤ annualTotal subs ∧
    annualSavings subs (fun _ => false) = 0 ∧
    annualSavings subs (fun _ => true) = annualTotal subs := by
  have hfalse : ∀ l : List Sub, annualSavings l (fun _ => false) = 0 := by
    intro l; induction l <;> simp_all [annualSavings]
  have htrue : ∀ l : List Sub, annualSavings l (fun _ => true) = annualTotal l := by
    intro l; induction l <;> simp_all [annualSavings, annualTotal]
  have hpart := annualSavings_partition subs sel
  exact ⟨by omega, hfalse subs, htrue subs⟩

/-- **Subset monotonicity of totals**: filtering a list of subscriptions (e.g. `counted` from
`active`) never increases monthly or annual totals. -/
theorem totals_filter_le (subs : List Sub) (p : Sub → Bool) :
    monthlyTotal (subs.filter p) ≤ monthlyTotal subs ∧
    annualTotal (subs.filter p) ≤ annualTotal subs := by
  induction subs with
  | nil => simp [monthlyTotal, annualTotal]
  | cons s rest ih =>
    unfold monthlyTotal annualTotal at ih ⊢
    cases hp : p s <;> simp [hp] <;> omega

/-! ### Share percentages (`SharePercentChecked`, `SpendingSharePercentChecked`) -/

/-- Whole-percent share `floor(part * 100 / total)` for positive `total` (`SharePercentChecked`). -/
def sharePercent (part total : Nat) : Nat :=
  part * 100 / total

/-- Monthly recurring burden as a whole percent of trailing average monthly expense:
`floor(monthly * (trailingMonths * 100) / trailingExpense)` (`SpendingSharePercentChecked`). -/
def spendingSharePercent (monthly trailingExpense trailingMonths : Nat) : Nat :=
  monthly * (trailingMonths * 100) / trailingExpense

/-- **Exact floor bounds for `sharePercent`**. -/
theorem sharePercent_bounds (part total : Nat) (ht : 0 < total) :
    sharePercent part total * total ≤ part * 100 ∧
    part * 100 < (sharePercent part total + 1) * total := by
  unfold sharePercent
  have hdm := Nat.div_add_mod (part * 100) total
  have hlt := Nat.mod_lt (part * 100) ht
  have hmul : (part * 100 / total) * total = total * (part * 100 / total) := Nat.mul_comm _ _
  rw [Nat.add_mul, Nat.one_mul, hmul]
  omega

/-- Exact endpoints for `sharePercent`: zero part gives `0`, whole gives `100`. -/
theorem sharePercent_endpoints (total : Nat) (ht : 0 < total) :
    sharePercent 0 total = 0 ∧ sharePercent total total = 100 := by
  unfold sharePercent
  exact ⟨by simp, Nat.mul_div_cancel_left 100 ht⟩

/-- **Monotonicity and `[0, 100]` cap for `sharePercent`**. -/
theorem sharePercent_mono_and_le_100 {a b total : Nat} (ht : 0 < total)
    (hab : a ≤ b) (hbt : b ≤ total) :
    sharePercent a total ≤ sharePercent b total ∧ sharePercent b total ≤ 100 := by
  have hm : sharePercent a total ≤ sharePercent b total :=
    Nat.div_le_div_right (Nat.mul_le_mul_right 100 hab)
  have hle : sharePercent b total ≤ sharePercent total total :=
    Nat.div_le_div_right (Nat.mul_le_mul_right 100 hbt)
  rw [(sharePercent_endpoints total ht).2] at hle
  exact ⟨hm, hle⟩

/-- **Sum of row shares never exceeds 100**: for any list of subscriptions with positive
`monthlyTotal`, summing their truncated whole-percent shares never exceeds `100`. -/
theorem sharePercent_sum_le_100 (subs : List Sub) (ht : 0 < monthlyTotal subs) :
    (subs.map fun s => sharePercent (monthlyAmount s.cadence s.amount) (monthlyTotal subs)).sum ≤ 100 := by
  have hmul : ∀ (l : List Sub) (tot : Nat), 0 < tot →
      (l.map fun s => sharePercent (monthlyAmount s.cadence s.amount) tot).sum * tot ≤
        monthlyTotal l * 100 := by
    intro l tot htot
    induction l with
    | nil => simp [monthlyTotal]
    | cons s rest ih =>
      have hb := (sharePercent_bounds (monthlyAmount s.cadence s.amount) tot htot).1
      simp only [monthlyTotal, List.map_cons, List.sum_cons, Nat.add_mul] at ih ⊢
      omega
  have h1 := hmul subs (monthlyTotal subs) ht
  have hlt : (subs.map fun s => sharePercent (monthlyAmount s.cadence s.amount) (monthlyTotal subs)).sum *
      monthlyTotal subs < 101 * monthlyTotal subs := by omega
  have h2 := Nat.lt_of_mul_lt_mul_right hlt
  omega

/-- **Exact floor bounds for `spendingSharePercent`**. -/
theorem spendingSharePercent_bounds (monthly trailingExpense trailingMonths : Nat)
    (he : 0 < trailingExpense) :
    spendingSharePercent monthly trailingExpense trailingMonths * trailingExpense ≤
      monthly * (trailingMonths * 100) ∧
    monthly * (trailingMonths * 100) <
      (spendingSharePercent monthly trailingExpense trailingMonths + 1) * trailingExpense := by
  unfold spendingSharePercent
  have hdm := Nat.div_add_mod (monthly * (trailingMonths * 100)) trailingExpense
  have hlt := Nat.mod_lt (monthly * (trailingMonths * 100)) he
  have hmul : (monthly * (trailingMonths * 100) / trailingExpense) * trailingExpense =
      trailingExpense * (monthly * (trailingMonths * 100) / trailingExpense) := Nat.mul_comm _ _
  rw [Nat.add_mul, Nat.one_mul, hmul]
  omega

/-- **Exact average-month equivalence**: when `trailingExpense = trailingMonths * avgMonth`
(with `0 < trailingMonths`), `spendingSharePercent` equals `sharePercent monthly avgMonth` with
zero rounding loss from dividing the trailing total first. -/
theorem spendingSharePercent_exact_avg (monthly avgMonth trailingMonths : Nat)
    (hm : 0 < trailingMonths) :
    spendingSharePercent monthly (trailingMonths * avgMonth) trailingMonths =
      sharePercent monthly avgMonth := by
  unfold spendingSharePercent sharePercent
  have hnum : monthly * (trailingMonths * 100) = (monthly * 100) * trailingMonths := by ac_rfl
  have hden : trailingMonths * avgMonth = avgMonth * trailingMonths := Nat.mul_comm _ _
  rw [hnum, hden, Nat.mul_div_mul_right _ _ hm]

/-- **Monotonicity of `spendingSharePercent`**: higher monthly burden or more trailing months
(for the same pooled expense) never lowers the share; higher pooled expense never raises it. -/
theorem spendingSharePercent_mono {m1 m2 e1 e2 k1 k2 : Nat}
    (hm : m1 ≤ m2) (he1 : 0 < e1) (he : e1 ≤ e2) (hk : k1 ≤ k2) :
    spendingSharePercent m1 e2 k1 ≤ spendingSharePercent m2 e1 k2 := by
  unfold spendingSharePercent
  have hnum : m1 * (k1 * 100) ≤ m2 * (k2 * 100) :=
    Nat.mul_le_mul hm (Nat.mul_le_mul_right 100 hk)
  have h1 : m1 * (k1 * 100) / e2 ≤ m2 * (k2 * 100) / e2 := Nat.div_le_div_right hnum
  have h2 : m2 * (k2 * 100) / e2 ≤ m2 * (k2 * 100) / e1 := Nat.div_le_div_left he he1
  omega

/-! ### Financial summary (`BuildFinancialSummary`) -/

/-- Financial summary produced by `BuildFinancialSummary`. -/
structure FinancialSummary where
  activeMonthly : Nat
  countedMonthly : Nat
  countedAnnual : Nat
  selectedAnnual : Nat
  rowMonthlies : List (String × Nat)
  rowShares : List (String × Nat)
  spendingShare : Nat
  hasSpendingShare : Bool
  deriving DecidableEq, Repr

/-- Assembles all subscription financial facts in one pass. Mirrors `BuildFinancialSummary`. -/
def buildFinancialSummary (active counted : List Sub) (sel : String → Bool)
    (trailingExpense trailingMonths : Nat) : FinancialSummary :=
  let activeM := monthlyTotal active
  let countedM := monthlyTotal counted
  let countedA := annualTotal counted
  let selectedA := annualSavings active sel
  let rowMs := active.map fun s => (s.name, monthlyAmount s.cadence s.amount)
  let rowShs :=
    if 0 < activeM then
      active.map fun s => (s.name, min 100 (sharePercent (monthlyAmount s.cadence s.amount) activeM))
    else []
  let hasSp := decide (0 < trailingMonths ∧ 0 < trailingExpense)
  let spPct := if hasSp then spendingSharePercent countedM trailingExpense trailingMonths else 0
  ⟨activeM, countedM, countedA, selectedA, rowMs, rowShs, spPct, hasSp⟩

/-- **BuildFinancialSummary invariants**:
1. `rowMonthlies` sum to `activeMonthly`;
2. `12 * countedMonthly ≤ countedAnnual ≤ 12 * countedMonthly + 11 * counted.length`;
3. `selectedAnnual ≤ annualTotal active`;
4. every row share lies in `[0, 100]` and the clamp `min 100` never alters any active row;
5. row shares sum to at most `100`;
6. `hasSpendingShare = true ↔ 0 < trailingMonths ∧ 0 < trailingExpense`. -/
theorem buildFinancialSummary_invariants (active counted : List Sub) (sel : String → Bool)
    (trailingExpense trailingMonths : Nat) :
    let f := buildFinancialSummary active counted sel trailingExpense trailingMonths
    (f.rowMonthlies.map Prod.snd).sum = f.activeMonthly ∧
    12 * f.countedMonthly ≤ f.countedAnnual ∧
    f.countedAnnual ≤ 12 * f.countedMonthly + 11 * counted.length ∧
    f.selectedAnnual ≤ annualTotal active ∧
    (∀ p ∈ f.rowShares, p.2 ≤ 100) ∧
    (f.rowShares.map Prod.snd).sum ≤ 100 ∧
    (f.hasSpendingShare = true ↔ 0 < trailingMonths ∧ 0 < trailingExpense) := by
  have hmem_le : ∀ (s : Sub) (l : List Sub), s ∈ l →
      monthlyAmount s.cadence s.amount ≤ monthlyTotal l := by
    intro s l hs
    induction l with
    | nil => simp at hs
    | cons a rest ih =>
      simp only [monthlyTotal, List.map_cons, List.sum_cons]
      rcases List.mem_cons.mp hs with rfl | hs'
      · omega
      · have := ih hs'; unfold monthlyTotal at this; omega
  obtain ⟨hlo, hhi⟩ := totals_monthly_annual_bounds counted
  have hsav := (annualSavings_bounds active sel).1
  unfold buildFinancialSummary
  dsimp only
  refine ⟨?_, hlo, hhi, hsav, ?_, ?_, ?_⟩
  · rw [List.map_map]; rfl
  · intro p hp
    by_cases ha : 0 < monthlyTotal active
    · rw [ite_eq_left ha] at hp
      obtain ⟨s, _, rfl⟩ := List.mem_map.mp hp
      exact Nat.min_le_left _ _
    · rw [ite_eq_right ha] at hp; simp at hp
  · by_cases ha : 0 < monthlyTotal active
    · rw [ite_eq_left ha, List.map_map]
      have heq : (active.map (Prod.snd ∘ fun s =>
          (s.name, min 100 (sharePercent (monthlyAmount s.cadence s.amount) (monthlyTotal active))))) =
          active.map fun s => sharePercent (monthlyAmount s.cadence s.amount) (monthlyTotal active) := by
        apply List.map_congr_left
        intro s hs
        dsimp only [Function.comp]
        have hle := hmem_le s active hs
        have h100 := (sharePercent_mono_and_le_100 ha (Nat.le_refl _) hle).2
        exact Nat.min_eq_right h100
      rw [heq]
      exact sharePercent_sum_le_100 active ha
    · rw [ite_eq_right ha]; simp
  · simp

/-- **Counted-subset dominance**: when `counted = active.filter p` (the screen policy excluding
review-tier rows), `countedMonthly ≤ activeMonthly` and `countedAnnual ≤ annualTotal active`. -/
theorem buildFinancialSummary_counted_le_active (active : List Sub) (p : Sub → Bool)
    (sel : String → Bool) (trailingExpense trailingMonths : Nat) :
    let f := buildFinancialSummary active (active.filter p) sel trailingExpense trailingMonths
    f.countedMonthly ≤ f.activeMonthly ∧ f.countedAnnual ≤ annualTotal active :=
  totals_filter_le active p

end CashFlux.Subscriptions
