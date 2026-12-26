/-
SPDX-License-Identifier: MIT

Fix My Finances step judgment, savings target and shortfall math, debt classification
and priority ranking, and plan progression invariants.
Go: internal/kernelread/fixstep (judge.go, debts.go, read.go) and internal/kernel/fixplan.
-/
namespace CashFlux.FixPlan

/-! ### Savings steps (`Starter` and `Reserve`) -/

/-- Months of typical spending required for the Reserve step (`reserveMonths` in Go). -/
def reserveMonths : Nat := 3

/-- Starter target in US cents (`starterDollars` in Go: $1,000.00). -/
def starterDollars : Int := 100000

/-- Target amount for the Reserve step given an average monthly cost. -/
def reserveTarget (monthCost : Int) : Int :=
  max 0 monthCost * (reserveMonths : Int)

/-- Shortfall still needed to reach `targetAmt` from `cash`: zero once `cash` meets `targetAmt`. -/
def savingsShort (targetAmt cash : Int) : Int :=
  max 0 (targetAmt - cash)

/-- Progress toward `targetAmt`, floored to a whole percent in `[0, 100]` so that 100 is
reached only when the target is met. Zero when `cash ≤ 0` or `targetAmt ≤ 0`. -/
def savingsPercent (cash targetAmt : Int) : Nat :=
  if targetAmt ≤ 0 then 0
  else if targetAmt ≤ cash then 100
  else if cash ≤ 0 then 0
  else (cash.toNat * 100) / targetAmt.toNat

/-- How long `cash` lasts in tenths of a month, floored so that it reaches 30 (3.0 months)
no earlier than the Reserve step is Done. Zero when `cash ≤ 0` or `monthCost ≤ 0`. -/
def reserveTenths (cash monthCost : Int) : Nat :=
  if cash ≤ 0 ∨ monthCost ≤ 0 then 0
  else (cash.toNat * 10) / monthCost.toNat

inductive StepState where
  | done | todo | ask | findOut | unknown | noEnd
  deriving DecidableEq, Repr

/-- Judged state of a savings step (`Starter` or `Reserve`) when its target is known and cash
accounts are readable. Known cash meeting the target settles as `done` even with unpriced FX
accounts; otherwise missing FX rates make the step `unknown`. -/
def judgeSavingsState (cash targetAmt : Int) (cashComplete : Bool) : StepState :=
  if targetAmt ≤ cash then .done
  else if cashComplete then .todo
  else .unknown

theorem reserveTarget_eq (monthCost : Int) (h : 0 ≤ monthCost) :
    reserveTarget monthCost = monthCost * 3 := by
  unfold reserveTarget reserveMonths
  change max 0 monthCost * 3 = monthCost * 3
  omega

theorem reserveTarget_nonneg (monthCost : Int) :
    0 ≤ reserveTarget monthCost := by
  unfold reserveTarget reserveMonths
  change 0 ≤ max 0 monthCost * 3
  omega

theorem savingsShort_nonneg (targetAmt cash : Int) :
    0 ≤ savingsShort targetAmt cash := by
  unfold savingsShort
  omega

/-- **Shortfall is zero if and only if cash meets or exceeds the target.** -/
theorem savingsShort_zero_iff (targetAmt cash : Int) :
    savingsShort targetAmt cash = 0 ↔ targetAmt ≤ cash := by
  unfold savingsShort
  omega

/-- **Shortfall conservation**: whenever `cash ≤ targetAmt`, cash plus shortfall equals the
target to the cent. -/
theorem savingsShort_conserves (targetAmt cash : Int) (h : cash ≤ targetAmt) :
    cash + savingsShort targetAmt cash = targetAmt := by
  unfold savingsShort
  omega

theorem savingsShort_ge_target (targetAmt cash : Int) :
    targetAmt ≤ cash + savingsShort targetAmt cash := by
  unfold savingsShort
  omega

/-- **Progress percentage never exceeds 100.** -/
theorem savingsPercent_le_hundred (cash targetAmt : Int) :
    savingsPercent cash targetAmt ≤ 100 := by
  unfold savingsPercent
  by_cases ht : targetAmt ≤ 0
  · rw [ite_eq_left ht]; omega
  · rw [ite_eq_right ht]
    by_cases hdone : targetAmt ≤ cash
    · rw [ite_eq_left hdone]; omega
    · rw [ite_eq_right hdone]
      by_cases hc : cash ≤ 0
      · rw [ite_eq_left hc]; omega
      · rw [ite_eq_right hc]
        have hlt : cash.toNat < targetAmt.toNat := by omega
        have hpos : 0 < targetAmt.toNat := by omega
        have hdiv : (cash.toNat * 100) / targetAmt.toNat < 100 :=
          (Nat.div_lt_iff_lt_mul hpos).mpr (by omega)
        omega

/-- **Even one minor unit short never reads as 100%.** -/
theorem savingsPercent_lt_hundred_of_short (cash targetAmt : Int)
    (ht : 0 < targetAmt) (hshort : cash < targetAmt) :
    savingsPercent cash targetAmt < 100 := by
  unfold savingsPercent
  rw [ite_eq_right (by omega), ite_eq_right (by omega)]
  by_cases hc : cash ≤ 0
  · rw [ite_eq_left hc]; omega
  · rw [ite_eq_right hc]
    have hlt : cash.toNat < targetAmt.toNat := by omega
    have hpos : 0 < targetAmt.toNat := by omega
    exact (Nat.div_lt_iff_lt_mul hpos).mpr (by omega)

/-- **Progress reaches 100% if and only if cash meets or exceeds the target.** -/
theorem savingsPercent_full_iff (cash targetAmt : Int) (ht : 0 < targetAmt) :
    savingsPercent cash targetAmt = 100 ↔ targetAmt ≤ cash := by
  constructor
  · intro h
    by_cases hle : targetAmt ≤ cash
    · exact hle
    · have hlt := savingsPercent_lt_hundred_of_short cash targetAmt ht (by omega)
      omega
  · intro h
    unfold savingsPercent
    rw [ite_eq_right (by omega), ite_eq_left h]

theorem reserveTenths_of_pos_month (cash monthCost : Int) (hm : 0 < monthCost) :
    reserveTenths cash monthCost = (cash.toNat * 10) / monthCost.toNat := by
  unfold reserveTenths
  by_cases hc : cash ≤ 0
  · rw [ite_eq_left (Or.inl hc)]
    have h0 : cash.toNat * 10 = 0 := by omega
    rw [h0]
    exact (Nat.div_eq_of_lt (by omega : 0 < monthCost.toNat)).symm
  · rw [ite_eq_right (by omega)]

/-- **Exact floor division bounds for reserve runway in tenths of a month.** -/
theorem reserveTenths_bounds (cash monthCost : Int)
    (hc : 0 ≤ cash) (hm : 0 < monthCost) :
    (reserveTenths cash monthCost : Int) * monthCost ≤ cash * 10 ∧
      cash * 10 < ((reserveTenths cash monthCost : Int) + 1) * monthCost := by
  rw [reserveTenths_of_pos_month cash monthCost hm]
  have hpos : 0 < monthCost.toNat := by omega
  have hlo : cash.toNat * 10 / monthCost.toNat * monthCost.toNat ≤ cash.toNat * 10 :=
    Nat.div_mul_le_self (cash.toNat * 10) monthCost.toNat
  have hhi : cash.toNat * 10 <
      cash.toNat * 10 / monthCost.toNat * monthCost.toNat + monthCost.toNat :=
    Nat.lt_div_mul_add hpos
  have hcastC : (cash.toNat : Int) = cash := by omega
  have hcastM : (monthCost.toNat : Int) = monthCost := by omega
  have hcastC10 : ((cash.toNat * 10 : Nat) : Int) = cash * 10 :=
    Eq.trans (Int.natCast_mul cash.toNat 10) (congrArg (· * (10 : Int)) hcastC)
  have hmul : ((cash.toNat * 10 / monthCost.toNat * monthCost.toNat : Nat) : Int) =
      ((cash.toNat * 10 / monthCost.toNat : Nat) : Int) * monthCost := by
    rw [Int.natCast_mul, hcastM]
  have hadd : (((cash.toNat * 10 / monthCost.toNat : Nat) : Int) + 1) * monthCost =
      ((cash.toNat * 10 / monthCost.toNat : Nat) : Int) * monthCost + monthCost := by
    rw [Int.add_mul, Int.one_mul]
  rw [hadd]
  omega

/-- **Runway reaches 30 tenths (3.0 months) if and only if Reserve is Done.** -/
theorem reserveTenths_done_iff (cash monthCost : Int)
    (hc : 0 ≤ cash) (hm : 0 < monthCost) :
    30 ≤ reserveTenths cash monthCost ↔ reserveTarget monthCost ≤ cash := by
  rw [reserveTenths_of_pos_month cash monthCost hm, reserveTarget_eq monthCost (by omega)]
  have hd : 0 < monthCost.toNat := by omega
  rw [Nat.le_div_iff_mul_le hd]
  have hcastC : (cash.toNat : Int) = cash := by omega
  have hcastM : (monthCost.toNat : Int) = monthCost := by omega
  omega

/-- **A household even one cent short of Reserve never reads 3.0 months (30 tenths).** -/
theorem reserveTenths_lt_thirty_of_short (cash monthCost : Int)
    (hc : 0 ≤ cash) (hm : 0 < monthCost) (hshort : cash < reserveTarget monthCost) :
    reserveTenths cash monthCost < 30 := by
  have hiff := reserveTenths_done_iff cash monthCost hc hm
  omega

theorem judgeSavingsState_done_iff (cash targetAmt : Int) (cashComplete : Bool) :
    judgeSavingsState cash targetAmt cashComplete = .done ↔ targetAmt ≤ cash := by
  unfold judgeSavingsState
  by_cases h : targetAmt ≤ cash
  · simp [h]
  · rw [ite_eq_right h]
    cases cashComplete <;> simp [h]

/-- **No guessing when FX rates are missing**: a shortfall with incomplete FX cash is always
`unknown`, whereas cash already meeting the target stays `done` regardless of missing FX. -/
theorem judgeSavingsState_no_guessing (cash targetAmt : Int) :
    (targetAmt ≤ cash → judgeSavingsState cash targetAmt false = .done) ∧
    (cash < targetAmt → judgeSavingsState cash targetAmt false = .unknown) := by
  constructor
  · intro h
    unfold judgeSavingsState
    rw [ite_eq_left h]
  · intro h
    unfold judgeSavingsState
    rw [ite_eq_right (by omega), ite_eq_right (by decide)]

/-- **Adding non-negative cash (such as converting unpriced accounts) preserves `done`.** -/
theorem judgeSavingsState_done_mono (cash extra targetAmt : Int) (c1 c2 : Bool)
    (he : 0 ≤ extra) (h : judgeSavingsState cash targetAmt c1 = .done) :
    judgeSavingsState (cash + extra) targetAmt c2 = .done := by
  rw [judgeSavingsState_done_iff] at h ⊢
  omega

/-! ### Debt classification, conservation, and priority ranking (`debts.go`) -/

/-- Yearly APR threshold in hundredths of a percent (`6% = 600 bps`) for expensive debt. -/
def expensiveBps : Nat := 600

/-- A readable debt account in the household's base currency.
- `id`: deterministic tie-break key (account order).
- `base`: base-currency amount owed (`≥ 1` when `rated = true`, `0` when `rated = false`).
- `aprBps`: valid non-negative yearly rate in basis points, or `none` when unset/invalid/overdrawn.
- `overdrawn`: asset account with a negative balance (always expensive, no rate).
- `mortgage`: mortgage account.
- `rated`: whether the currency has an exchange rate to the base currency. -/
structure DebtItem where
  id : Nat
  base : Nat
  aprBps : Option Nat
  overdrawn : Bool
  mortgage : Bool
  rated : Bool
  deriving DecidableEq, Repr

/-- Whether a debt is known to be expensive: overdrawn or APR ≥ 6.00%. -/
def DebtItem.isExpensive (d : DebtItem) : Bool :=
  d.overdrawn || match d.aprBps with
    | some r => decide (expensiveBps ≤ r)
    | none => false

/-- Whether a non-overdrawn, non-mortgage debt lacks a valid interest rate. -/
def DebtItem.isOpen (d : DebtItem) : Bool :=
  !d.overdrawn && !d.mortgage && d.aprBps.isNone

/-- Effective APR used in ranking: `0` when no valid rate is recorded. -/
def DebtItem.rankApr (d : DebtItem) : Nat :=
  d.aprBps.getD 0

inductive DebtStep where
  | expensive | allDebts | cheap | home
  deriving DecidableEq, Repr

/-- Whether a debt belongs to a debt-payoff step (`owing.belongs` in Go). -/
def DebtItem.belongs (step : DebtStep) (d : DebtItem) : Bool :=
  match step with
  | .expensive => !d.mortgage && (d.isExpensive || d.aprBps.isNone)
  | .allDebts => !d.mortgage
  | .cheap => d.mortgage || (!d.overdrawn && match d.aprBps with
      | some r => decide (r < expensiveBps)
      | none => false)
  | .home => d.mortgage

/-- Total base-currency debt across a list of debts. -/
def totalOwed (ds : List DebtItem) : Nat :=
  (ds.map DebtItem.base).sum

/-- Debts belonging to `step`. -/
def stepDebts (step : DebtStep) (ds : List DebtItem) : List DebtItem :=
  ds.filter (DebtItem.belongs step)

/-- **Baby Steps exact partition**: every debt belongs to either `AllDebts` or `Home`, never both. -/
theorem babySteps_debt_partition (d : DebtItem) :
    d.belongs .allDebts = !d.belongs .home := by
  simp [DebtItem.belongs]

/-- **Baby Steps debt conservation**: total debt in `AllDebts` plus `Home` equals total debt. -/
theorem babySteps_totalOwed_conserves (ds : List DebtItem) :
    totalOwed (stepDebts .allDebts ds) + totalOwed (stepDebts .home ds) = totalOwed ds := by
  induction ds with
  | nil => simp [totalOwed, stepDebts]
  | cons d _ ih =>
    simp only [stepDebts, List.filter_cons, totalOwed, List.map_cons, List.sum_cons] at ih ⊢
    cases hm : d.mortgage <;> simp [DebtItem.belongs, hm] <;> omega

/-- **Order of Operations exact partition**: every resolved debt (known rate, overdrawn, or
mortgage) belongs to either `ExpensiveDebt` or `CheapDebt`, never both. -/
theorem foo_debt_partition (d : DebtItem) (h : d.isOpen = false) :
    d.belongs .expensive = !d.belongs .cheap := by
  cases hm : d.mortgage
  · cases ho : d.overdrawn
    · cases hr : d.aprBps with
      | none =>
        simp [DebtItem.isOpen, hm, ho, hr] at h
      | some r =>
        unfold DebtItem.belongs DebtItem.isExpensive
        rw [hm, ho, hr]
        dsimp only
        by_cases hge : expensiveBps ≤ r
        · have hlt : ¬ r < expensiveBps := by omega
          simp [hge, hlt]
        · have hlt : r < expensiveBps := by omega
          simp [hge, hlt]
    · simp [DebtItem.belongs, DebtItem.isExpensive, hm, ho]
  · simp [DebtItem.belongs, hm]

/-- **Order of Operations debt conservation**: when every debt has a resolved rate, total debt in
`ExpensiveDebt` plus `CheapDebt` equals total debt. -/
theorem foo_totalOwed_conserves (ds : List DebtItem)
    (h : ∀ d ∈ ds, d.isOpen = false) :
    totalOwed (stepDebts .expensive ds) + totalOwed (stepDebts .cheap ds) = totalOwed ds := by
  induction ds with
  | nil => simp [totalOwed, stepDebts]
  | cons d _ ih =>
    have hd := foo_debt_partition d (h d List.mem_cons_self)
    have hrest := ih (fun x hx => h x (List.mem_cons_of_mem _ hx))
    simp only [stepDebts, List.filter_cons, totalOwed, List.map_cons, List.sum_cons] at hrest ⊢
    cases hc : d.belongs .cheap
    · simp [hd, hc]; omega
    · simp [hd, hc]; omega

/-- Priority tier of a debt (lower comes first):
- 0: overdrawn accounts
- 1: rated-FX non-overdrawn debts (under Avalanche, those with a known APR)
- 2: under Avalanche, rated-FX non-overdrawn debts with no APR
- 3: non-overdrawn debts without an exchange rate (come last) -/
def debtTier (avalanche : Bool) (d : DebtItem) : Nat :=
  if d.overdrawn then 0
  else if !d.rated then 3
  else if avalanche && d.aprBps.isNone then 2
  else 1

/-- Four-component lexicographic ranking key matching `fixstep.household.sorted`. -/
def debtKey (avalanche : Bool) (d : DebtItem) : Int × Int × Int × Int :=
  if debtTier avalanche d = 0 then
    (0, -(d.base : Int), 0, (d.id : Int))
  else if debtTier avalanche d = 3 then
    (3, 0, 0, (d.id : Int))
  else if avalanche then
    ((debtTier avalanche d : Int), -(d.rankApr : Int), (d.base : Int), (d.id : Int))
  else
    ((debtTier avalanche d : Int), (d.base : Int), -(d.rankApr : Int), (d.id : Int))

/-- Lexicographic non-strict order on 4-tuples of integers. -/
def lexLe : Int × Int × Int × Int → Int × Int × Int × Int → Bool
  | (x1, x2, x3, x4), (y1, y2, y3, y4) =>
    if x1 ≠ y1 then decide (x1 < y1)
    else if x2 ≠ y2 then decide (x2 < y2)
    else if x3 ≠ y3 then decide (x3 < y3)
    else decide (x4 ≤ y4)

/-- Priority comparator matching `fixstep.household.sorted` + `payoff.Focus`. -/
def debtBefore (avalanche : Bool) (a b : DebtItem) : Bool :=
  lexLe (debtKey avalanche a) (debtKey avalanche b)

/-- Ranks debts into the household's payoff order. -/
def rankDebts (avalanche : Bool) (ds : List DebtItem) : List DebtItem :=
  ds.mergeSort (debtBefore avalanche)

theorem totalOwed_perm {a b : List DebtItem} (h : a.Perm b) : totalOwed a = totalOwed b := by
  induction h with
  | nil => rfl
  | cons _ _ ih => simp only [totalOwed, List.map_cons, List.sum_cons] at *; omega
  | swap _ _ _ => simp only [totalOwed, List.map_cons, List.sum_cons]; omega
  | trans _ _ ih1 ih2 => omega

theorem perm_length {α : Type} {a b : List α} (h : a.Perm b) : a.length = b.length := by
  induction h with
  | nil => rfl
  | cons _ _ ih => simp only [List.length_cons]; omega
  | swap _ _ _ => simp only [List.length_cons]
  | trans _ _ ih1 ih2 => omega

/-- **Ranking conserves total debt owed**: no debt is dropped, duplicated, or altered. -/
theorem rankDebts_totalOwed (avalanche : Bool) (ds : List DebtItem) :
    totalOwed (rankDebts avalanche ds) = totalOwed ds :=
  totalOwed_perm (List.mergeSort_perm ds (debtBefore avalanche))

/-- **Ranking preserves debt count.** -/
theorem rankDebts_length (avalanche : Bool) (ds : List DebtItem) :
    (rankDebts avalanche ds).length = ds.length :=
  perm_length (List.mergeSort_perm ds (debtBefore avalanche))

theorem debtTier_overdrawn (avalanche : Bool) (d : DebtItem) (h : d.overdrawn = true) :
    debtTier avalanche d = 0 := by
  unfold debtTier
  rw [ite_eq_left h]

theorem debtTier_pos_of_not_overdrawn (avalanche : Bool) (d : DebtItem) (h : d.overdrawn = false) :
    0 < debtTier avalanche d := by
  unfold debtTier
  rw [ite_eq_right (by rw [h]; decide)]
  split
  · omega
  · split <;> omega

theorem debtTier_unrated (avalanche : Bool) (d : DebtItem)
    (ho : d.overdrawn = false) (hr : d.rated = false) :
    debtTier avalanche d = 3 := by
  unfold debtTier
  rw [ite_eq_right (by rw [ho]; decide)]
  rw [ite_eq_left (by rw [hr]; rfl)]

theorem debtTier_rated_lt_three (avalanche : Bool) (d : DebtItem) (hr : d.rated = true) :
    debtTier avalanche d < 3 := by
  unfold debtTier
  split
  · omega
  · rw [ite_eq_right (by rw [hr]; decide)]
    split <;> omega

theorem debtKey_fst (avalanche : Bool) (d : DebtItem) :
    (debtKey avalanche d).1 = (debtTier avalanche d : Int) := by
  unfold debtKey
  by_cases h0 : debtTier avalanche d = 0
  · rw [ite_eq_left h0, h0]; rfl
  · rw [ite_eq_right h0]
    by_cases h3 : debtTier avalanche d = 3
    · rw [ite_eq_left h3, h3]; rfl
    · rw [ite_eq_right h3]
      cases avalanche
      · rw [ite_eq_right (by decide)]
      · rw [ite_eq_left rfl]

theorem debtKey_id (avalanche : Bool) (d : DebtItem) :
    (debtKey avalanche d).2.2.2 = (d.id : Int) := by
  unfold debtKey
  split
  · rfl
  · split
    · rfl
    · split <;> rfl

theorem lexLe_refl (x : Int × Int × Int × Int) : lexLe x x = true := by
  rcases x with ⟨_, _, _, _⟩
  dsimp only [lexLe]
  rw [ite_eq_right (by omega), ite_eq_right (by omega), ite_eq_right (by omega)]
  simp only [decide_eq_true_eq]
  omega

theorem lexLe_total (x y : Int × Int × Int × Int) :
    lexLe x y = true ∨ lexLe y x = true := by
  rcases x with ⟨x1, x2, x3, x4⟩
  rcases y with ⟨y1, y2, y3, y4⟩
  dsimp only [lexLe]
  by_cases h1 : x1 ≠ y1
  · rw [ite_eq_left h1, ite_eq_left (by omega : y1 ≠ x1)]
    by_cases h : x1 < y1
    · left; simp only [decide_eq_true_eq]; exact h
    · right; simp only [decide_eq_true_eq]; omega
  · rw [ite_eq_right h1, ite_eq_right (by omega : ¬ y1 ≠ x1)]
    by_cases h2 : x2 ≠ y2
    · rw [ite_eq_left h2, ite_eq_left (by omega : y2 ≠ x2)]
      by_cases h : x2 < y2
      · left; simp only [decide_eq_true_eq]; exact h
      · right; simp only [decide_eq_true_eq]; omega
    · rw [ite_eq_right h2, ite_eq_right (by omega : ¬ y2 ≠ x2)]
      by_cases h3 : x3 ≠ y3
      · rw [ite_eq_left h3, ite_eq_left (by omega : y3 ≠ x3)]
        by_cases h : x3 < y3
        · left; simp only [decide_eq_true_eq]; exact h
        · right; simp only [decide_eq_true_eq]; omega
      · rw [ite_eq_right h3, ite_eq_right (by omega : ¬ y3 ≠ x3)]
        by_cases h : x4 ≤ y4
        · left; simp only [decide_eq_true_eq]; exact h
        · right; simp only [decide_eq_true_eq]; omega

theorem lexLe_antisymm (x y : Int × Int × Int × Int)
    (hxy : lexLe x y = true) (hyx : lexLe y x = true) :
    x = y := by
  rcases x with ⟨x1, x2, x3, x4⟩
  rcases y with ⟨y1, y2, y3, y4⟩
  dsimp only [lexLe] at hxy hyx
  by_cases h1 : x1 ≠ y1
  · rw [ite_eq_left h1] at hxy
    rw [ite_eq_left (by omega : y1 ≠ x1)] at hyx
    simp only [decide_eq_true_eq] at hxy hyx
    omega
  · rw [ite_eq_right h1] at hxy
    rw [ite_eq_right (by omega : ¬ y1 ≠ x1)] at hyx
    by_cases h2 : x2 ≠ y2
    · rw [ite_eq_left h2] at hxy
      rw [ite_eq_left (by omega : y2 ≠ x2)] at hyx
      simp only [decide_eq_true_eq] at hxy hyx
      omega
    · rw [ite_eq_right h2] at hxy
      rw [ite_eq_right (by omega : ¬ y2 ≠ x2)] at hyx
      by_cases h3 : x3 ≠ y3
      · rw [ite_eq_left h3] at hxy
        rw [ite_eq_left (by omega : y3 ≠ x3)] at hyx
        simp only [decide_eq_true_eq] at hxy hyx
        omega
      · rw [ite_eq_right h3] at hxy
        rw [ite_eq_right (by omega : ¬ y3 ≠ x3)] at hyx
        simp only [decide_eq_true_eq] at hxy hyx
        have e1 : x1 = y1 := by omega
        have e2 : x2 = y2 := by omega
        have e3 : x3 = y3 := by omega
        have e4 : x4 = y4 := by omega
        subst e1; subst e2; subst e3; subst e4
        rfl

theorem lexLe_trans (x y z : Int × Int × Int × Int)
    (hxy : lexLe x y = true) (hyz : lexLe y z = true) :
    lexLe x z = true := by
  rcases x with ⟨x1, x2, x3, x4⟩
  rcases y with ⟨y1, y2, y3, y4⟩
  rcases z with ⟨z1, z2, z3, z4⟩
  dsimp only [lexLe] at hxy hyz ⊢
  have hxyle : x1 ≤ y1 := by
    by_cases h : x1 ≠ y1
    · rw [ite_eq_left h] at hxy; simp only [decide_eq_true_eq] at hxy; omega
    · omega
  have hyzle : y1 ≤ z1 := by
    by_cases h : y1 ≠ z1
    · rw [ite_eq_left h] at hyz; simp only [decide_eq_true_eq] at hyz; omega
    · omega
  by_cases hxz1 : x1 ≠ z1
  · rw [ite_eq_left hxz1]; simp only [decide_eq_true_eq]; omega
  · rw [ite_eq_right hxz1]
    rw [ite_eq_right (by omega : ¬ x1 ≠ y1)] at hxy
    rw [ite_eq_right (by omega : ¬ y1 ≠ z1)] at hyz
    have hxyle2 : x2 ≤ y2 := by
      by_cases h : x2 ≠ y2
      · rw [ite_eq_left h] at hxy; simp only [decide_eq_true_eq] at hxy; omega
      · omega
    have hyzle2 : y2 ≤ z2 := by
      by_cases h : y2 ≠ z2
      · rw [ite_eq_left h] at hyz; simp only [decide_eq_true_eq] at hyz; omega
      · omega
    by_cases hxz2 : x2 ≠ z2
    · rw [ite_eq_left hxz2]; simp only [decide_eq_true_eq]; omega
    · rw [ite_eq_right hxz2]
      rw [ite_eq_right (by omega : ¬ x2 ≠ y2)] at hxy
      rw [ite_eq_right (by omega : ¬ y2 ≠ z2)] at hyz
      have hxyle3 : x3 ≤ y3 := by
        by_cases h : x3 ≠ y3
        · rw [ite_eq_left h] at hxy; simp only [decide_eq_true_eq] at hxy; omega
        · omega
      have hyzle3 : y3 ≤ z3 := by
        by_cases h : y3 ≠ z3
        · rw [ite_eq_left h] at hyz; simp only [decide_eq_true_eq] at hyz; omega
        · omega
      by_cases hxz3 : x3 ≠ z3
      · rw [ite_eq_left hxz3]; simp only [decide_eq_true_eq]; omega
      · rw [ite_eq_right hxz3]
        rw [ite_eq_right (by omega : ¬ x3 ≠ y3)] at hxy
        rw [ite_eq_right (by omega : ¬ y3 ≠ z3)] at hyz
        simp only [decide_eq_true_eq] at hxy hyz ⊢
        omega

theorem lexLe_of_fst_lt (x y : Int × Int × Int × Int) (h : x.1 < y.1) :
    lexLe x y = true ∧ lexLe y x = false := by
  rcases x with ⟨_, _, _, _⟩
  rcases y with ⟨_, _, _, _⟩
  dsimp only at h
  dsimp only [lexLe]
  constructor
  · rw [ite_eq_left (by omega)]
    simp only [decide_eq_true_eq]
    exact h
  · rw [ite_eq_left (by omega)]
    simp only [decide_eq_false_iff_not]
    omega

/-- **Debt priority order is reflexive, total, transitive, and deterministic on distinct IDs.** -/
theorem debtBefore_refl (avalanche : Bool) (a : DebtItem) :
    debtBefore avalanche a a = true :=
  lexLe_refl (debtKey avalanche a)

theorem debtBefore_total (avalanche : Bool) (a b : DebtItem) :
    debtBefore avalanche a b = true ∨ debtBefore avalanche b a = true :=
  lexLe_total (debtKey avalanche a) (debtKey avalanche b)

theorem debtBefore_trans (avalanche : Bool) (a b c : DebtItem)
    (hab : debtBefore avalanche a b = true) (hbc : debtBefore avalanche b c = true) :
    debtBefore avalanche a c = true :=
  lexLe_trans (debtKey avalanche a) (debtKey avalanche b) (debtKey avalanche c) hab hbc

theorem debtBefore_antisymm_id (avalanche : Bool) (a b : DebtItem)
    (hab : debtBefore avalanche a b = true) (hba : debtBefore avalanche b a = true) :
    a.id = b.id := by
  have heq := lexLe_antisymm (debtKey avalanche a) (debtKey avalanche b) hab hba
  have hid := congrArg (fun k => k.2.2.2) heq
  rw [debtKey_id, debtKey_id] at hid
  omega

theorem debtBefore_of_tier_lt (avalanche : Bool) (a b : DebtItem)
    (hlt : debtTier avalanche a < debtTier avalanche b) :
    debtBefore avalanche a b = true ∧ debtBefore avalanche b a = false := by
  unfold debtBefore
  apply lexLe_of_fst_lt
  rw [debtKey_fst, debtKey_fst]
  omega

/-- **Overdrawn accounts always rank ahead of non-overdrawn debts**, under every strategy. -/
theorem debtBefore_overdrawn_first (avalanche : Bool) (a b : DebtItem)
    (ha : a.overdrawn = true) (hb : b.overdrawn = false) :
    debtBefore avalanche a b = true ∧ debtBefore avalanche b a = false := by
  have hta := debtTier_overdrawn avalanche a ha
  have htb := debtTier_pos_of_not_overdrawn avalanche b hb
  exact debtBefore_of_tier_lt avalanche a b (by omega)

/-- **Debts with a known exchange rate always rank ahead of non-overdrawn debts without one.** -/
theorem debtBefore_rated_before_unrated (avalanche : Bool) (a b : DebtItem)
    (ha : a.rated = true) (hbo : b.overdrawn = false) (hbr : b.rated = false) :
    debtBefore avalanche a b = true ∧ debtBefore avalanche b a = false := by
  have hta := debtTier_rated_lt_three avalanche a ha
  have htb := debtTier_unrated avalanche b hbo hbr
  exact debtBefore_of_tier_lt avalanche a b (by omega)

/-- **Under Avalanche, debts with a known interest rate rank ahead of unrated debts.** -/
theorem debtBefore_avalanche_known_rate_first (a b : DebtItem)
    (hao : a.overdrawn = false) (har : a.rated = true) (hap : a.aprBps.isNone = false)
    (hbo : b.overdrawn = false) (hbr : b.rated = true) (hbp : b.aprBps.isNone = true) :
    debtBefore true a b = true ∧ debtBefore true b a = false := by
  have hta : debtTier true a = 1 := by
    unfold debtTier
    rw [ite_eq_right (by rw [hao]; decide)]
    rw [ite_eq_right (by rw [har]; decide)]
    rw [ite_eq_right (by rw [hap]; decide)]
  have htb : debtTier true b = 2 := by
    unfold debtTier
    rw [ite_eq_right (by rw [hbo]; decide)]
    rw [ite_eq_right (by rw [hbr]; decide)]
    rw [ite_eq_left (by rw [hbp]; rfl)]
  exact debtBefore_of_tier_lt true a b (by omega)

/-! ### Debt step judgment (`judgeDebts`) -/

/-- Judged state of a debt step given whether a belonging debt is certain, whether any relevant
account has an unread balance, whether any open debt lacks an interest rate, and whether rates
matter for the step (`ExpensiveDebt` and `CheapDebt`). -/
def judgeDebtState (certain hasUnread hasUnrated rateMatters : Bool) : StepState :=
  if certain then .todo
  else if hasUnread then .unknown
  else if rateMatters && hasUnrated then .unknown
  else .done

/-- Judged state of a debt step when all balances are readable. -/
def judgeDebtStep (step : DebtStep) (ds : List DebtItem) : StepState :=
  let certain := ds.any fun d =>
    d.belongs step && match step with
      | .expensive => !d.isOpen
      | _ => true
  let hasUnrated := ds.any DebtItem.isOpen
  let rateMatters := match step with
    | .expensive | .cheap => true
    | .allDebts | .home => false
  judgeDebtState certain false hasUnrated rateMatters

/-- **A known belonging debt makes the step `ToDo` regardless of unread or unrated debts.** -/
theorem judgeDebtState_certain (hasUnread hasUnrated rateMatters : Bool) :
    judgeDebtState true hasUnread hasUnrated rateMatters = .todo := rfl

theorem judgeDebtState_done_iff (certain hasUnread hasUnrated rateMatters : Bool) :
    judgeDebtState certain hasUnread hasUnrated rateMatters = .done ↔
      certain = false ∧ hasUnread = false ∧ (rateMatters = false ∨ hasUnrated = false) := by
  cases certain <;> cases hasUnread <;> cases rateMatters <;> cases hasUnrated <;>
    simp [judgeDebtState]

/-! ### Plan progression, current step, questions, and `Book.ToDo` -/

inductive StepKind where
  | deductibles | matchStep | expensiveDebt | allDebts | cheapDebt | home
  | starter | reserve | rothAndHealth | limits | quarter | fifteen | ahead | college | give
  deriving DecidableEq, Repr

inductive StepAnswer where
  | openAns | yes | no | unsure | notMine
  deriving DecidableEq, Repr

structure StepEntry where
  kind : StepKind
  state : StepState
  deriving DecidableEq, Repr

/-- Judged state of a user-answered step (`ask` in Go). -/
def judgeAnswerState (allowUnsure : Bool) (a : StepAnswer) : StepState :=
  match a with
  | .yes | .notMine => .done
  | .no => .todo
  | .unsure => if allowUnsure then .findOut else .ask
  | .openAns => .ask

/-- Judged state of `Deductibles`: a `Yes` resets to `Ask` when there is zero complete cash. -/
def judgeDeductiblesState (a : StepAnswer) (cash : Int) (cashComplete : Bool) : StepState :=
  if a = .yes ∧ cashComplete = true ∧ cash = 0 then .ask
  else judgeAnswerState true a

/-- Number of steps in `steps` that are `done` (`Book.Done`). -/
def doneCount : List StepEntry → Nat
  | [] => 0
  | s :: rest => (if s.state = .done then 1 else 0) + doneCount rest

/-- Index of the first step that is not `done`, or `steps.length` when all are `done` (`Book.Now`). -/
def nowIndex : List StepEntry → Nat
  | [] => 0
  | s :: rest => if s.state = .done then nowIndex rest + 1 else 0

/-- Number of consecutive `ask` steps starting from the beginning of a suffix. -/
def leadingAsk : List StepEntry → Nat
  | [] => 0
  | s :: rest => if s.state = .ask then leadingAsk rest + 1 else 0

/-- Number of consecutive `ask` steps starting at `nowIndex steps` (`Book.Questions`). -/
def questionsCount (steps : List StepEntry) : Nat :=
  leadingAsk (steps.drop (nowIndex steps))

/-- Whether `Book.ToDo` skips a step when choosing where leftover money goes. -/
def skipForToDo (s : StepEntry) : Bool :=
  match s.state, s.kind with
  | .done, _ => true
  | .unknown, _ => true
  | _, .matchStep => true
  | .todo, .deductibles => false
  | _, .deductibles => true
  | _, _ => false

/-- First step in a suffix where leftover money goes (`Book.ToDo`). -/
def findToDo : List StepEntry → Option StepEntry
  | [] => none
  | s :: rest =>
    if skipForToDo s then findToDo rest
    else if s.state = .noEnd then none
    else some s

/-- The step where leftover money goes (`Book.ToDo`). -/
def todoStep (steps : List StepEntry) : Option StepEntry :=
  findToDo (steps.drop (nowIndex steps))

/-- Builds the judged steps of Order of Operations (9 steps) or Baby Steps (7 steps). -/
def buildPlanSteps (babySteps : Bool) (cash monthCost : Int) (cashComplete : Bool)
    (ds : List DebtItem) (a0 a1 a2 a3 : StepAnswer) : List StepEntry :=
  let reserveSt := judgeSavingsState cash (reserveTarget monthCost) cashComplete
  if babySteps then
    [ ⟨.starter, judgeSavingsState cash starterDollars cashComplete⟩
    , ⟨.allDebts, judgeDebtStep .allDebts ds⟩
    , ⟨.reserve, reserveSt⟩
    , ⟨.fifteen, judgeAnswerState false a0⟩
    , ⟨.college, judgeAnswerState false a1⟩
    , ⟨.home, judgeDebtStep .home ds⟩
    , ⟨.give, .noEnd⟩
    ]
  else
    [ ⟨.deductibles, judgeDeductiblesState a0 cash cashComplete⟩
    , ⟨.matchStep, judgeAnswerState true a1⟩
    , ⟨.expensiveDebt, judgeDebtStep .expensive ds⟩
    , ⟨.reserve, reserveSt⟩
    , ⟨.rothAndHealth, judgeAnswerState false a2⟩
    , ⟨.limits, judgeAnswerState false a3⟩
    , ⟨.quarter, judgeAnswerState false a2⟩
    , ⟨.ahead, judgeAnswerState false a3⟩
    , ⟨.cheapDebt, judgeDebtStep .cheap ds⟩
    ]

theorem doneCount_le_length (steps : List StepEntry) :
    doneCount steps ≤ steps.length := by
  induction steps with
  | nil => simp [doneCount]
  | cons _ _ ih => unfold doneCount; simp only [List.length_cons]; split <;> omega

/-- **At least `Now` steps are done** (every step before `Now` is done). -/
theorem nowIndex_le_doneCount (steps : List StepEntry) :
    nowIndex steps ≤ doneCount steps := by
  induction steps with
  | nil => simp [nowIndex, doneCount]
  | cons s _ ih =>
    unfold nowIndex doneCount
    by_cases h : s.state = .done
    · rw [ite_eq_left h, ite_eq_left h]; omega
    · rw [ite_eq_right h, ite_eq_right h]; omega

theorem nowIndex_le_length (steps : List StepEntry) :
    nowIndex steps ≤ steps.length := by
  have h1 := nowIndex_le_doneCount steps
  have h2 := doneCount_le_length steps
  omega

/-- **The plan is complete (`Now = len`) if and only if every step is Done.** -/
theorem all_done_iff (steps : List StepEntry) :
    nowIndex steps = steps.length ↔ doneCount steps = steps.length := by
  induction steps with
  | nil => simp [nowIndex, doneCount]
  | cons s rest ih =>
    have hdl := doneCount_le_length rest
    unfold nowIndex doneCount
    simp only [List.length_cons]
    by_cases h : s.state = .done
    · rw [ite_eq_left h, ite_eq_left h]; omega
    · rw [ite_eq_right h, ite_eq_right h]; omega

/-- **Every step before `Now` is `Done`.** -/
theorem before_now_done (steps : List StepEntry) :
    ∀ (i : Nat) (s : StepEntry), i < nowIndex steps → steps[i]? = some s → s.state = .done := by
  induction steps with
  | nil => intro _ _ hi _; simp [nowIndex] at hi
  | cons a _ ih =>
    intro i s hi hget
    unfold nowIndex at hi
    by_cases ha : a.state = .done
    · rw [ite_eq_left ha] at hi
      cases i with
      | zero =>
        simp only [List.getElem?_cons_zero, Option.some.injEq] at hget
        subst hget; exact ha
      | succ j =>
        simp only [List.getElem?_cons_succ] at hget
        exact ih j s (by omega) hget
    · rw [ite_eq_right ha] at hi
      omega

/-- **The step at `Now` (when the plan is not complete) is never `Done`.** -/
theorem at_now_not_done (steps : List StepEntry) :
    ∀ s, steps[nowIndex steps]? = some s → s.state ≠ .done := by
  induction steps with
  | nil => intro _ h; simp [nowIndex] at h
  | cons a _ ih =>
    intro s h
    unfold nowIndex at h
    by_cases ha : a.state = .done
    · rw [ite_eq_left ha] at h
      simp only [List.getElem?_cons_succ] at h
      exact ih s h
    · rw [ite_eq_right ha] at h
      simp only [List.getElem?_cons_zero, Option.some.injEq] at h
      subst h; exact ha

theorem leadingAsk_le_length (steps : List StepEntry) :
    leadingAsk steps ≤ steps.length := by
  induction steps with
  | nil => simp [leadingAsk]
  | cons _ _ ih => unfold leadingAsk; simp only [List.length_cons]; split <;> omega

theorem drop_length {α : Type} : ∀ (n : Nat) (xs : List α), (xs.drop n).length = xs.length - n
  | 0, _ => by simp
  | _ + 1, [] => by simp
  | n + 1, _ :: rest => by
    have ih := drop_length n rest
    change (rest.drop n).length = (rest.length + 1) - (n + 1)
    omega

theorem drop_eq_nil_of_le {α : Type} : ∀ (n : Nat) (xs : List α), xs.length ≤ n → xs.drop n = []
  | 0, [], _ => rfl
  | 0, _ :: _, h => by simp at h
  | _ + 1, [], _ => rfl
  | n + 1, _ :: rest, h => by
    simp only [List.length_cons] at h
    change rest.drop n = []
    exact drop_eq_nil_of_le n rest (by omega)

/-- **`Now + Questions` never exceeds the number of steps in the plan.** -/
theorem questions_bound (steps : List StepEntry) :
    nowIndex steps + questionsCount steps ≤ steps.length := by
  unfold questionsCount
  have h1 := leadingAsk_le_length (steps.drop (nowIndex steps))
  have h2 := drop_length (nowIndex steps) steps
  have h3 := nowIndex_le_length steps
  omega

theorem questions_zero_when_all_done (steps : List StepEntry) (h : doneCount steps = steps.length) :
    questionsCount steps = 0 := by
  have hnow : nowIndex steps = steps.length := (all_done_iff steps).mpr h
  have hbound := questions_bound steps
  omega

theorem findToDo_valid (steps : List StepEntry) :
    ∀ s, findToDo steps = some s →
      (s.state = .todo ∨ s.state = .ask ∨ s.state = .findOut) ∧
      s.kind ≠ .matchStep ∧
      (s.kind = .deductibles → s.state = .todo) := by
  induction steps with
  | nil => intro _ h; simp [findToDo] at h
  | cons a _ ih =>
    intro s h
    unfold findToDo at h
    by_cases hskip : skipForToDo a = true
    · rw [ite_eq_left hskip] at h
      exact ih s h
    · rw [ite_eq_right hskip] at h
      by_cases hno : a.state = .noEnd
      · rw [ite_eq_left hno] at h
        cases h
      · rw [ite_eq_right hno] at h
        simp only [Option.some.injEq] at h
        subst h
        cases hs : a.state with
        | done =>
          exfalso; apply hskip; simp [skipForToDo, hs]
        | unknown =>
          exfalso; apply hskip; simp [skipForToDo, hs]
        | noEnd =>
          exact absurd hs hno
        | todo =>
          refine ⟨Or.inl rfl, ?_, fun _ => rfl⟩
          intro c; apply hskip; simp [skipForToDo, hs, c]
        | ask =>
          refine ⟨Or.inr (Or.inl rfl), ?_, ?_⟩
          · intro c; apply hskip; simp [skipForToDo, hs, c]
          · intro c; exfalso; apply hskip; simp [skipForToDo, hs, c]
        | findOut =>
          refine ⟨Or.inr (Or.inr rfl), ?_, ?_⟩
          · intro c; apply hskip; simp [skipForToDo, hs, c]
          · intro c; exfalso; apply hskip; simp [skipForToDo, hs, c]

/-- **`Book.ToDo` only names an actionable step (`ToDo`, `Ask`, or `FindOut`), never `Match`,
never `Done`/`Unknown`/`NoEnd`, and `Deductibles` only when `ToDo`.** -/
theorem todoStep_valid (steps : List StepEntry) (s : StepEntry) (h : todoStep steps = some s) :
    (s.state = .todo ∨ s.state = .ask ∨ s.state = .findOut) ∧
    s.kind ≠ .matchStep ∧
    (s.kind = .deductibles → s.state = .todo) :=
  findToDo_valid (steps.drop (nowIndex steps)) s h

theorem todoStep_none_when_all_done (steps : List StepEntry) (h : doneCount steps = steps.length) :
    todoStep steps = none := by
  have hnow : nowIndex steps = steps.length := (all_done_iff steps).mpr h
  simp [todoStep, drop_eq_nil_of_le (nowIndex steps) steps (by omega), findToDo]

theorem buildPlanSteps_length (babySteps : Bool) (cash monthCost : Int) (cashComplete : Bool)
    (ds : List DebtItem) (a0 a1 a2 a3 : StepAnswer) :
    (buildPlanSteps babySteps cash monthCost cashComplete ds a0 a1 a2 a3).length =
      if babySteps then 7 else 9 := by
  cases babySteps <;> rfl

theorem doneCount_append_not_done (xs : List StepEntry) (s : StepEntry) (h : s.state ≠ .done) :
    doneCount (xs ++ [s]) ≤ xs.length := by
  induction xs with
  | nil =>
    simp [doneCount, ite_eq_right h]
  | cons _ _ ih =>
    simp only [List.cons_append, List.length_cons]
    unfold doneCount
    split <;> omega

/-- **Baby Steps ends with `Give` (`NoEnd`), so fewer than all 7 steps are ever `Done`.** -/
theorem babySteps_never_all_done (cash monthCost : Int) (cashComplete : Bool)
    (ds : List DebtItem) (a0 a1 a2 a3 : StepAnswer) :
    doneCount (buildPlanSteps true cash monthCost cashComplete ds a0 a1 a2 a3) < 7 := by
  have h := doneCount_append_not_done
    [ ⟨.starter, judgeSavingsState cash starterDollars cashComplete⟩
    , ⟨.allDebts, judgeDebtStep .allDebts ds⟩
    , ⟨.reserve, judgeSavingsState cash (reserveTarget monthCost) cashComplete⟩
    , ⟨.fifteen, judgeAnswerState false a0⟩
    , ⟨.college, judgeAnswerState false a1⟩
    , ⟨.home, judgeDebtStep .home ds⟩
    ] ⟨.give, .noEnd⟩ (by decide)
  simp only [List.length_cons, List.length_nil] at h
  exact Nat.lt_of_le_of_lt h (by decide)

end CashFlux.FixPlan
