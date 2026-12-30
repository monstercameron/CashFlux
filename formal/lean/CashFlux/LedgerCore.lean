/-
SPDX-License-Identifier: MIT

Live core ledger arithmetic (verified linked into cmd/cashflux-web):
- internal/ledger: BalanceThrough, ClearedBalanceThrough, PeriodTotals, SavingsRate, Utilization
- internal/kernel/transactions/answer.go: (*books).balances (running balances)
- shared signed-baseline percentChange helper imported by CashFlux.NetWorthChange
-/
import CashFlux.Conversion
import CashFlux.Rounding

namespace CashFlux.LedgerCore

open CashFlux

/-! ### Account balances through a cutoff day (`BalanceThrough`, `ClearedBalanceThrough`) -/

/-- A ledger transaction on a single account in the account's native minor units. -/
structure Txn where
  acctId : Nat
  day : Int
  amount : Int
  cleared : Bool
  deriving DecidableEq, Repr

/-- Whether `t` is on or before an optional cutoff day (`none` matches all days, mirroring
`through.IsZero()` in Go). -/
def onOrBefore (cutoff : Option Int) (t : Txn) : Bool :=
  match cutoff with
  | none => true
  | some c => decide (t.day ≤ c)

/-- Full account balance: opening balance plus all transactions for `acctId`. -/
def balance (acctId : Nat) (opening : Int) (txns : List Txn) : Int :=
  opening + ((txns.filter fun t => decide (t.acctId = acctId)).map Txn.amount).sum

/-- Account balance through an optional cutoff day (inclusive).
Mirrors `ledger.BalanceThrough`. -/
def balanceThrough (acctId : Nat) (opening : Int) (cutoff : Option Int) (txns : List Txn) : Int :=
  opening + ((txns.filter fun t => decide (t.acctId = acctId) && onOrBefore cutoff t).map Txn.amount).sum

/-- Cleared account balance through an optional cutoff day (inclusive).
Mirrors `ledger.ClearedBalanceThrough`. -/
def clearedBalanceThrough (acctId : Nat) (opening : Int) (cutoff : Option Int) (txns : List Txn) : Int :=
  opening + ((txns.filter fun t => decide (t.acctId = acctId) && t.cleared && onOrBefore cutoff t).map Txn.amount).sum

/-- Uncleared transactions on or before an optional cutoff day. -/
def unclearedThrough (acctId : Nat) (cutoff : Option Int) (txns : List Txn) : Int :=
  ((txns.filter fun t => decide (t.acctId = acctId) && !t.cleared && onOrBefore cutoff t).map Txn.amount).sum

/-- **Zero cutoff includes all transactions.** -/
theorem balanceThrough_none (acctId : Nat) (opening : Int) (txns : List Txn) :
    balanceThrough acctId opening none txns = balance acctId opening txns := by
  simp [balanceThrough, balance, onOrBefore]

/-- **Cleared plus uncleared equals balance through any cutoff day.** -/
theorem clearedBalanceThrough_add_uncleared (acctId : Nat) (opening : Int)
    (cutoff : Option Int) (txns : List Txn) :
    clearedBalanceThrough acctId opening cutoff txns + unclearedThrough acctId cutoff txns =
      balanceThrough acctId opening cutoff txns := by
  unfold clearedBalanceThrough unclearedThrough balanceThrough
  suffices h :
      ((txns.filter fun t => decide (t.acctId = acctId) && t.cleared && onOrBefore cutoff t).map Txn.amount).sum +
      ((txns.filter fun t => decide (t.acctId = acctId) && !t.cleared && onOrBefore cutoff t).map Txn.amount).sum =
      ((txns.filter fun t => decide (t.acctId = acctId) && onOrBefore cutoff t).map Txn.amount).sum by
    omega
  induction txns with
  | nil => simp
  | cons t rest ih =>
    cases hc : t.cleared <;> cases ha : decide (t.acctId = acctId) <;> cases hb : onOrBefore cutoff t <;>
      simp [hc, ha, hb] <;> omega

/-- Helper: filtering and summing amounts is invariant under list permutations. -/
private theorem filter_sum_perm (p : Txn → Bool) {l m : List Txn} (h : l.Perm m) :
    ((l.filter p).map Txn.amount).sum = ((m.filter p).map Txn.amount).sum := by
  induction h with
  | nil => simp
  | cons t _ ih =>
    cases hp : p t <;> simp [hp, ih]
  | swap x y rest =>
    cases hx : p x <;> cases hy : p y <;> simp [hx, hy] <;> omega
  | trans _ _ ih1 ih2 => exact ih1.trans ih2

/-- **Order independence of balances.** Reordering transactions does not change
`balanceThrough` or `clearedBalanceThrough`. -/
theorem through_perm (acctId : Nat) (opening : Int) (cutoff : Option Int)
    {l m : List Txn} (h : l.Perm m) :
    balanceThrough acctId opening cutoff l = balanceThrough acctId opening cutoff m ∧
    clearedBalanceThrough acctId opening cutoff l = clearedBalanceThrough acctId opening cutoff m := by
  refine ⟨?_, ?_⟩
  · unfold balanceThrough
    rw [filter_sum_perm _ h]
  · unfold clearedBalanceThrough
    rw [filter_sum_perm _ h]

/-- **Account isolation.** A transaction on another account changes neither balance. -/
theorem other_account_ignored (acctId : Nat) (opening : Int) (cutoff : Option Int)
    (t : Txn) (hne : t.acctId ≠ acctId) (txns : List Txn) :
    balanceThrough acctId opening cutoff (t :: txns) = balanceThrough acctId opening cutoff txns ∧
    clearedBalanceThrough acctId opening cutoff (t :: txns) = clearedBalanceThrough acctId opening cutoff txns := by
  refine ⟨?_, ?_⟩
  · simp [balanceThrough, hne]
  · simp [clearedBalanceThrough, hne]

/-! ### Running balances (`kernel/transactions/answer.go:balances`) -/

/-- Walk transactions for `acctId` in chronological order, emitting the cumulative balance
after each matching row. -/
def runningWalk (acctId : Nat) : Int → List Txn → List Int
  | _, [] => []
  | bal, t :: rest =>
    if t.acctId = acctId then
      let next := bal + t.amount
      next :: runningWalk acctId next rest
    else
      runningWalk acctId bal rest

/-- Cumulative balance after each of the account's transactions, in oldest-first order.
Mirrors `(*books).balances` in `internal/kernel/transactions/answer.go`. -/
def runningBalances (acctId : Nat) (opening : Int) (txns : List Txn) : List Int :=
  runningWalk acctId opening txns

/-- **Length matches the account's transaction count.** -/
theorem runningBalances_length (acctId : Nat) (opening : Int) (txns : List Txn) :
    (runningBalances acctId opening txns).length =
      (txns.filter fun t => decide (t.acctId = acctId)).length := by
  unfold runningBalances
  induction txns generalizing opening with
  | nil => simp [runningWalk]
  | cons t rest ih =>
    unfold runningWalk
    by_cases ha : t.acctId = acctId <;> simp [ha, ih]

private theorem runningWalk_last (acctId : Nat) (bal : Int) (txns : List Txn) :
    (runningWalk acctId bal txns).getLast? =
      match (txns.filter fun t => decide (t.acctId = acctId)) with
      | [] => none
      | matched => some (bal + (matched.map Txn.amount).sum) := by
  induction txns generalizing bal with
  | nil => simp [runningWalk]
  | cons t rest ih =>
    unfold runningWalk
    by_cases ha : t.acctId = acctId
    · simp only [ha, ↓reduceIte, List.filter_cons, decide_true]
      have hrec := ih (bal + t.amount)
      cases hf : rest.filter (fun t => decide (t.acctId = acctId)) with
      | nil =>
        have hlen : (runningWalk acctId (bal + t.amount) rest).length = 0 := by
          have := runningBalances_length acctId (bal + t.amount) rest
          unfold runningBalances at this
          rw [hf] at this
          exact this
        have hnil : runningWalk acctId (bal + t.amount) rest = [] := List.eq_nil_of_length_eq_zero hlen
        simp [hnil]
      | cons r rs =>
        rw [hf] at hrec
        cases hwalk : runningWalk acctId (bal + t.amount) rest with
        | nil => simp [hwalk] at hrec
        | cons w ws =>
          rw [hwalk] at hrec
          simp only [List.getLast?_cons_cons] at hrec ⊢
          rw [hrec]
          simp only [List.map_cons, List.sum_cons]
          congr 1; omega
    · simp only [ha, ↓reduceIte, List.filter_cons, decide_false]
      exact ih bal

/-- **Last running balance equals final balance.** When the account has at least one transaction,
the final entry of `runningBalances` is `balance`; when it has none, the list is empty. -/
theorem runningBalances_last_eq_balance (acctId : Nat) (opening : Int) (txns : List Txn) :
    (runningBalances acctId opening txns).getLast? =
      if (txns.filter fun t => decide (t.acctId = acctId)).isEmpty then none
      else some (balance acctId opening txns) := by
  unfold runningBalances balance
  rw [runningWalk_last]
  cases txns.filter (fun t => decide (t.acctId = acctId)) <;> simp

private theorem runningWalk_getElem? (acctId : Nat) (bal : Int) (txns : List Txn) (k : Nat) :
    (runningWalk acctId bal txns)[k]? =
      if k < (txns.filter fun t => decide (t.acctId = acctId)).length then
        some (bal + (((txns.filter fun t => decide (t.acctId = acctId)).take (k + 1)).map Txn.amount).sum)
      else none := by
  induction txns generalizing bal k with
  | nil => simp [runningWalk]
  | cons t rest ih =>
    unfold runningWalk
    by_cases ha : t.acctId = acctId
    · simp only [ha, ↓reduceIte, List.filter_cons, decide_true]
      cases k with
      | zero => simp
      | succ j =>
        simp only [List.getElem?_cons_succ, List.length_cons, List.take_succ_cons,
          List.map_cons, List.sum_cons]
        rw [ih (bal + t.amount) j]
        by_cases hj : j < (rest.filter fun t => decide (t.acctId = acctId)).length
        · have hlt : j + 1 < (rest.filter fun t => decide (t.acctId = acctId)).length + 1 := by omega
          simp only [hj, hlt, ↓reduceIte]
          congr 1; omega
        · have hge : ¬(j + 1 < (rest.filter fun t => decide (t.acctId = acctId)).length + 1) := by omega
          simp only [hj, hge, ↓reduceIte]
    · simp only [ha, ↓reduceIte, List.filter_cons, decide_false]
      exact ih bal k

/-- **Every running entry is the exact prefix sum.** Entry `k` equals `opening` plus the sum of
the first `k + 1` transactions on `acctId`. -/
theorem runningBalances_prefix (acctId : Nat) (opening : Int) (txns : List Txn) (k : Nat)
    (hk : k < (txns.filter fun t => decide (t.acctId = acctId)).length) :
    (runningBalances acctId opening txns)[k]? =
      some (opening + (((txns.filter fun t => decide (t.acctId = acctId)).take (k + 1)).map Txn.amount).sum) := by
  unfold runningBalances
  rw [runningWalk_getElem?]
  simp [hk]

/-! ### Period income and expense totals (`PeriodTotals`) -/

/-- A transaction considered by `PeriodTotals`, carrying its exact exchange rate `rateNum / rateDen`
to the base currency (with `rateDen > 0` and `rateNum > 0`, guaranteed by `currency.Rates`). -/
structure ReportTxn where
  day : Int
  amount : Int
  rateNum : Nat
  rateDen : Nat
  isTransfer : Bool
  countsInReports : Bool
  moneyBack : Bool := false
  deriving DecidableEq, Repr

/-- Whether `t` is eligible for `PeriodTotals` over `[start, finish)`. -/
def ReportTxn.eligible (start finish : Int) (t : ReportTxn) : Bool :=
  !t.isTransfer && t.countsInReports && decide (start ≤ t.day) && decide (t.day < finish)

/-- Converted base-currency amount of a report transaction. -/
def ReportTxn.converted (t : ReportTxn) : Int :=
  convert (t.rateNum : Int) t.rateDen t.amount

/-- Total income and total expense over `[start, finish)`. An eligible positive transaction
marked `moneyBack` lowers expense instead of adding to income (#922). Mirrors `ledger.PeriodTotals`. -/
def periodTotals (start finish : Int) : List ReportTxn → Int × Int
  | [] => (0, 0)
  | t :: rest =>
    let (inc, exp) := periodTotals start finish rest
    if !t.eligible start finish then (inc, exp)
    else
      let conv := t.converted
      if t.moneyBack && decide (0 < t.amount) then (inc, exp - conv)
      else if 0 < t.amount then (inc + conv, exp)
      else if t.amount < 0 then (inc, exp + (conv.natAbs : Int))
      else (inc, exp)

/-- Net converted amount of all eligible transactions in `[start, finish)`. -/
def periodNet (start finish : Int) (txns : List ReportTxn) : Int :=
  ((txns.filter (ReportTxn.eligible start finish)).map ReportTxn.converted).sum

private theorem convert_nonneg (num : Nat) (den : Nat) (amount : Int) (ha : 0 ≤ amount) :
    0 ≤ convert (num : Int) den amount := by
  unfold convert round
  have hp : 0 ≤ amount * (num : Int) := Int.mul_nonneg ha (Int.natCast_nonneg num)
  have hnot : ¬(amount * (num : Int) < 0) := by omega
  simp [hnot]

private theorem convert_nonpos (num : Nat) (den : Nat) (amount : Int) (ha : amount ≤ 0) :
    convert (num : Int) den amount ≤ 0 := by
  unfold convert round
  have hle : amount * (num : Int) ≤ 0 := Int.mul_nonpos_of_nonpos_of_nonneg ha (Int.natCast_nonneg num)
  split
  · omega
  · have hz : amount * (num : Int) = 0 := by omega
    rw [hz]
    unfold roundNat
    by_cases hd : den = 0
    · simp [hd]
    · simp only [Int.natAbs_zero]
      have hdiv : (2 * 0 + den) / (2 * den) = 0 := Nat.div_eq_of_lt (by omega)
      rw [hdiv]
      omega

/-- **Income non-negativity and conservation of `PeriodTotals`.** Income is always non-negative
and `income - expense` equals the exact sum of converted eligible transactions, including
unlinked `moneyBack` entries (which lower expense rather than raising income). -/
theorem periodTotals_conservation (start finish : Int) (txns : List ReportTxn)
    (hden : ∀ t ∈ txns, 0 < t.rateDen) :
    let (inc, exp) := periodTotals start finish txns
    0 ≤ inc ∧ inc - exp = periodNet start finish txns := by
  induction txns with
  | nil => simp [periodTotals, periodNet]
  | cons t rest ih =>
    have hrest := ih fun r hr => hden r (List.mem_cons_of_mem _ hr)
    have hdt : 0 < t.rateDen := hden t List.mem_cons_self
    unfold periodTotals periodNet
    cases he : t.eligible start finish
    · simpa [he, periodNet] using hrest
    · simp only [he, Bool.not_true, Bool.false_eq_true, ↓reduceIte, List.filter_cons,
        List.map_cons, List.sum_cons]
      by_cases hmb : t.moneyBack = true ∧ 0 < t.amount
      · simp only [hmb.1, hmb.2, decide_true, Bool.and_self, ↓reduceIte]
        have := hrest; simp only [periodNet] at this; omega
      · have hmbF : (t.moneyBack && decide (0 < t.amount)) = false := by
          cases h1 : t.moneyBack
          · simp
          · have hnp : ¬(0 < t.amount) := fun hp => hmb ⟨h1, hp⟩
            simp [hnp]
        simp only [hmbF, Bool.false_eq_true, ↓reduceIte]
        by_cases hpos : 0 < t.amount
        · have hc : 0 ≤ t.converted := convert_nonneg t.rateNum t.rateDen t.amount (by omega)
          simp only [hpos, ↓reduceIte]
          have := hrest; simp only [periodNet] at this; omega
        · by_cases hneg : t.amount < 0
          · have hc : t.converted ≤ 0 := convert_nonpos t.rateNum t.rateDen t.amount (by omega)
            have habs : (t.converted.natAbs : Int) = -t.converted := by omega
            simp only [hpos, hneg, ↓reduceIte]
            have := hrest; simp only [periodNet] at this; omega
          · have hzero : t.amount = 0 := by omega
            have hcz : t.converted = 0 := by
              unfold ReportTxn.converted; rw [hzero]; exact convert_zero _ _ hdt
            simp only [hpos, hneg, ↓reduceIte]
            have := hrest; simp only [periodNet] at this; omega

/-- **Expense non-negativity without money-back entries.** When no transaction is marked
`moneyBack`, total expense is also non-negative. -/
theorem periodTotals_exp_nonneg (start finish : Int) (txns : List ReportTxn)
    (hnoMB : ∀ t ∈ txns, t.moneyBack = false) :
    0 ≤ (periodTotals start finish txns).2 := by
  induction txns with
  | nil => simp [periodTotals]
  | cons t rest ih =>
    have hrest := ih fun r hr => hnoMB r (List.mem_cons_of_mem _ hr)
    have ht := hnoMB t List.mem_cons_self
    unfold periodTotals
    cases he : t.eligible start finish
    · simpa [he] using hrest
    · simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte, ht, Bool.false_and]
      by_cases hpos : 0 < t.amount
      · simp only [hpos, ↓reduceIte]; exact hrest
      · by_cases hneg : t.amount < 0
        · simp only [hpos, hneg, ↓reduceIte]; omega
        · simp only [hpos, hneg, ↓reduceIte]; exact hrest

/-- **Exclusions.** Transfers, excluded-from-reports entries, and out-of-range dates add nothing. -/
theorem periodTotals_excludes (start finish : Int) (t : ReportTxn) (rest : List ReportTxn)
    (hexcl : t.isTransfer = true ∨ t.countsInReports = false ∨ t.day < start ∨ finish ≤ t.day) :
    periodTotals start finish (t :: rest) = periodTotals start finish rest := by
  have hne : t.eligible start finish = false := by
    unfold ReportTxn.eligible
    rcases hexcl with h | h | h | h
    · simp [h]
    · simp [h]
    · have : decide (start ≤ t.day) = false := by simp; omega
      simp [this]
    · have : decide (t.day < finish) = false := by simp; omega
      simp [this]
  simp [periodTotals, hne]

/-- **Additivity across adjacent periods (ADR 0002 Rule 8).** Splitting `[start, finish)` at
any `mid` with `start ≤ mid ≤ finish` partitions both income and expense with no gap or overlap. -/
theorem periodTotals_split_range (start mid finish : Int)
    (h1 : start ≤ mid) (h2 : mid ≤ finish) (txns : List ReportTxn) :
    (periodTotals start mid txns).1 + (periodTotals mid finish txns).1 =
      (periodTotals start finish txns).1 ∧
    (periodTotals start mid txns).2 + (periodTotals mid finish txns).2 =
      (periodTotals start finish txns).2 := by
  induction txns with
  | nil => simp [periodTotals]
  | cons t rest ih =>
    unfold periodTotals
    cases ht : t.isTransfer
    · cases hc : t.countsInReports
      · have e1 : t.eligible start mid = false := by simp [ReportTxn.eligible, hc]
        have e2 : t.eligible mid finish = false := by simp [ReportTxn.eligible, hc]
        have e3 : t.eligible start finish = false := by simp [ReportTxn.eligible, hc]
        simp only [e1, e2, e3, Bool.not_false, ↓reduceIte]
        exact ih
      · by_cases hs : start ≤ t.day
        · by_cases hm : t.day < mid
          · have hf : t.day < finish := by omega
            have hnotm : ¬(mid ≤ t.day) := by omega
            have e1 : t.eligible start mid = true := by simp [ReportTxn.eligible, ht, hc, hs, hm]
            have e2 : t.eligible mid finish = false := by simp [ReportTxn.eligible, hnotm]
            have e3 : t.eligible start finish = true := by simp [ReportTxn.eligible, ht, hc, hs, hf]
            simp only [e1, e2, e3, Bool.not_true, Bool.not_false, Bool.false_eq_true, ↓reduceIte]
            cases t.moneyBack <;> by_cases hp : 0 < t.amount <;> by_cases hn : t.amount < 0 <;> simp [hp, hn] <;> omega
          · by_cases hf : t.day < finish
            · have hmge : mid ≤ t.day := by omega
              have e1 : t.eligible start mid = false := by simp [ReportTxn.eligible, hm]
              have e2 : t.eligible mid finish = true := by simp [ReportTxn.eligible, ht, hc, hmge, hf]
              have e3 : t.eligible start finish = true := by simp [ReportTxn.eligible, ht, hc, hs, hf]
              simp only [e1, e2, e3, Bool.not_true, Bool.not_false, Bool.false_eq_true, ↓reduceIte]
              cases t.moneyBack <;> by_cases hp : 0 < t.amount <;> by_cases hn : t.amount < 0 <;> simp [hp, hn] <;> omega
            · have e1 : t.eligible start mid = false := by simp [ReportTxn.eligible, hm]
              have e2 : t.eligible mid finish = false := by simp [ReportTxn.eligible, hf]
              have e3 : t.eligible start finish = false := by simp [ReportTxn.eligible, hf]
              simp only [e1, e2, e3, Bool.not_false, ↓reduceIte]
              exact ih
        · have hnotm : ¬(mid ≤ t.day) := by omega
          have e1 : t.eligible start mid = false := by simp [ReportTxn.eligible, hs]
          have e2 : t.eligible mid finish = false := by simp [ReportTxn.eligible, hnotm]
          have e3 : t.eligible start finish = false := by simp [ReportTxn.eligible, hs]
          simp only [e1, e2, e3, Bool.not_false, ↓reduceIte]
          exact ih
    · have e1 : t.eligible start mid = false := by simp [ReportTxn.eligible, ht]
      have e2 : t.eligible mid finish = false := by simp [ReportTxn.eligible, ht]
      have e3 : t.eligible start finish = false := by simp [ReportTxn.eligible, ht]
      simp only [e1, e2, e3, Bool.not_false, ↓reduceIte]
      exact ih

/-! ### Savings rate (`SavingsRate`) -/

/-- Whole-percent share of income kept (rounded half away from zero); 0 when `income ≤ 0`.
Mirrors `ledger.SavingsRate`. -/
def savingsRate (income expense : Int) : Int :=
  if income ≤ 0 then 0
  else round ((income - expense) * 100) income.toNat

/-- Non-positive income always yields 0%. -/
theorem savingsRate_nonpos_income (income expense : Int) (h : income ≤ 0) :
    savingsRate income expense = 0 := by
  simp [savingsRate, h]

/-- **Accuracy.** For positive income, `savingsRate` is within half a percentage point of
`(income - expense) * 100 / income`. -/
theorem savingsRate_accurate (income expense : Int) (hi : 0 < income) :
    2 * (savingsRate income expense * income - (income - expense) * 100) ≤ income ∧
    -income ≤ 2 * (savingsRate income expense * income - (income - expense) * 100) := by
  have hnot : ¬(income ≤ 0) := by omega
  have hnat : (income.toNat : Int) = income := by omega
  have hpos : 0 < income.toNat := by omega
  unfold savingsRate
  rw [ite_eq_right hnot]
  have h := round_accurate ((income - expense) * 100) income.toNat hpos
  rwa [hnat] at h

/-- **Boundary identities.** Spending nothing yields 100%; spending all income yields 0%. -/
theorem savingsRate_identities (income : Int) (hi : 0 < income) :
    savingsRate income 0 = 100 ∧ savingsRate income income = 0 := by
  have hnot : ¬(income ≤ 0) := by omega
  have hpos : 0 < income.toNat := by omega
  have hnat : (income.toNat : Int) = income := by omega
  simp only [savingsRate, hnot, ↓reduceIte]
  constructor
  · have h1 : (income - 0) * 100 = 100 * (income.toNat : Int) := by rw [hnat]; omega
    rw [h1]
    exact round_exact 100 income.toNat hpos
  · have h2 : (income - income) * 100 = 0 * (income.toNat : Int) := by omega
    rw [h2]
    exact round_exact 0 income.toNat hpos

/-- **Sign and antitonicity.** Keeping money gives a non-negative rate; overspending gives a
non-positive rate; more spending never raises the savings rate. -/
theorem savingsRate_anti_expense (income e1 e2 : Int) (h : e1 ≤ e2) :
    savingsRate income e2 ≤ savingsRate income e1 := by
  unfold savingsRate
  split
  · exact Int.le_refl 0
  · exact round_mono income.toNat (by omega)

theorem savingsRate_sign (income expense : Int) (hi : 0 < income) :
    (expense ≤ income → 0 ≤ savingsRate income expense) ∧
    (income ≤ expense → savingsRate income expense ≤ 0) := by
  have eq0 := (savingsRate_identities income hi).2
  constructor
  · intro h; rw [← eq0]; exact savingsRate_anti_expense income expense income h
  · intro h; rw [← eq0]; exact savingsRate_anti_expense income income expense h

/-! ### Credit utilization (`Utilization`) -/

/-- Whole-percent credit utilization `|balance| * 100 / limit`, rounded half away from zero;
`none` when `limit ≤ 0`. Mirrors `ledger.Utilization`. -/
def utilization (balance limit : Int) : Option Nat :=
  if limit ≤ 0 then none
  else some (roundNat (balance.natAbs * 100) limit.toNat)

/-- Non-positive credit limit produces no utilization. -/
theorem utilization_nonpos_limit (balance limit : Int) (hl : limit ≤ 0) :
    utilization balance limit = none := by
  simp [utilization, hl]

/-- **Accuracy.** For positive limit, utilization rounds `|balance| * 100 / limit` half away
from zero. -/
theorem utilization_accurate (balance limit : Int) (hl : 0 < limit) :
    ∃ pct, utilization balance limit = some pct ∧
      2 * limit.toNat * pct ≤ 2 * (balance.natAbs * 100) + limit.toNat ∧
      2 * (balance.natAbs * 100) < 2 * limit.toNat * pct + limit.toNat := by
  have hnot : ¬(limit ≤ 0) := by omega
  have hpos : 0 < limit.toNat := by omega
  refine ⟨roundNat (balance.natAbs * 100) limit.toNat, ?_, roundNat_bounds _ _ hpos⟩
  simp [utilization, hnot]

/-- **Sign invariance.** Positive and negative balances of equal magnitude yield the same
utilization. -/
theorem utilization_sign_invariant (balance limit : Int) :
    utilization (-balance) limit = utilization balance limit := by
  simp [utilization, Int.natAbs_neg]

/-- **Zero and full-limit identities.** Zero balance is 0%; balance equal to `±limit` is 100%. -/
theorem utilization_identities (limit : Int) (hl : 0 < limit) :
    utilization 0 limit = some 0 ∧
    utilization limit limit = some 100 ∧
    utilization (-limit) limit = some 100 := by
  have hnot : ¬(limit ≤ 0) := by omega
  have hpos : 0 < limit.toNat := by omega
  have hlnat : limit.natAbs = limit.toNat := by omega
  have hneg : (-limit).natAbs = limit.toNat := by rw [Int.natAbs_neg]; exact hlnat
  have h0 : roundNat 0 limit.toNat = 0 := by
    unfold roundNat; exact Nat.div_eq_of_lt (by omega)
  have h100 : roundNat (limit.toNat * 100) limit.toNat = 100 := by
    unfold roundNat
    have heq : 2 * (limit.toNat * 100) + limit.toNat =
        2 * limit.toNat * 100 + limit.toNat := by omega
    rw [heq, Nat.mul_add_div (by omega : 0 < 2 * limit.toNat)]
    have : limit.toNat / (2 * limit.toNat) = 0 := Nat.div_eq_of_lt (by omega)
    omega
  refine ⟨?_, ?_, ?_⟩
  · simp [utilization, hnot, h0]
  · simp [utilization, hnot, hlnat, h100]
  · simp [utilization, hnot, hneg, h100]

/-- **Monotonicity in owed magnitude.** A larger balance magnitude never gives lower utilization. -/
theorem utilization_mono (b1 b2 limit : Int) (h : b1.natAbs ≤ b2.natAbs) :
    roundNat (b1.natAbs * 100) limit.toNat ≤ roundNat (b2.natAbs * 100) limit.toNat := by
  unfold roundNat
  exact Nat.div_le_div_right (by omega)

/-! ### Shared signed-baseline percentage change helper (used by `CashFlux.NetWorthChange`) -/

/-- Whole-percent change `(curr - prev) * 100 / |prev|` truncated toward zero; `none` when
`prev = 0`. Shared mathematical helper imported by `CashFlux.NetWorthChange`. -/
def percentChange (curr prev : Int) : Option Int :=
  if prev = 0 then none
  else some (Int.tdiv ((curr - prev) * 100) (prev.natAbs : Int))

private theorem tdiv_bounds_nonneg (n : Int) (d : Nat) (hn : 0 ≤ n) (hd : 0 < d) :
    0 ≤ Int.tdiv n d ∧ Int.tdiv n d * d ≤ n ∧ n < (Int.tdiv n d + 1) * d := by
  have hnat : (n.natAbs : Int) = n := by omega
  have hdiv : Int.tdiv n d = ((n.natAbs / d : Nat) : Int) := by
    have h0 : Int.tdiv (n.natAbs : Int) (d : Int) = ((n.natAbs / d : Nat) : Int) := by
      rw [Int.tdiv_eq_ediv_of_nonneg (Int.natCast_nonneg _), ← Int.natCast_ediv]
    rwa [hnat] at h0
  rw [hdiv]
  have h1 : (n.natAbs / d) * d + n.natAbs % d = n.natAbs := by
    have := Nat.div_add_mod n.natAbs d; rw [Nat.mul_comm] at this; exact this
  have h2 : n.natAbs % d < d := Nat.mod_lt n.natAbs hd
  refine ⟨Int.natCast_nonneg _, ?_, ?_⟩
  · have hle : (n.natAbs / d) * d ≤ n.natAbs := by omega
    rw [← hnat]
    exact_mod_cast hle
  · have hlt : n.natAbs < (n.natAbs / d + 1) * d := by
      rw [Nat.add_mul, Nat.one_mul]; omega
    rw [← hnat]
    exact_mod_cast hlt

private theorem tdiv_bounds_nonpos (n : Int) (d : Nat) (hn : n ≤ 0) (hd : 0 < d) :
    Int.tdiv n d ≤ 0 ∧ (Int.tdiv n d - 1) * d < n ∧ n ≤ Int.tdiv n d * d := by
  have hpos := tdiv_bounds_nonneg (-n) d (by omega) hd
  have hneg : Int.tdiv (-n) d = -Int.tdiv n d := Int.neg_tdiv n d
  rw [hneg] at hpos
  have h1 : (-Int.tdiv n d) * (d : Int) = -(Int.tdiv n d * d) := Int.neg_mul ..
  have h2 : (-Int.tdiv n d + 1) * (d : Int) = -((Int.tdiv n d - 1) * d) := by
    rw [Int.add_mul, Int.sub_mul, Int.neg_mul, Int.one_mul]; omega
  omega

theorem percentChange_bounds (curr prev : Int) (hp : prev ≠ 0) :
    let pct := Int.tdiv ((curr - prev) * 100) (prev.natAbs : Int)
    (prev ≤ curr → 0 ≤ pct ∧ pct * prev.natAbs ≤ (curr - prev) * 100 ∧
      (curr - prev) * 100 < (pct + 1) * prev.natAbs) ∧
    (curr ≤ prev → pct ≤ 0 ∧ (pct - 1) * prev.natAbs < (curr - prev) * 100 ∧
      (curr - prev) * 100 ≤ pct * prev.natAbs) := by
  have hd : 0 < prev.natAbs := Int.natAbs_pos.mpr hp
  constructor
  · intro hle
    exact tdiv_bounds_nonneg ((curr - prev) * 100) prev.natAbs (by omega) hd
  · intro hle
    exact tdiv_bounds_nonpos ((curr - prev) * 100) prev.natAbs (by omega) hd

theorem percentChange_neg_both (curr prev : Int) :
    percentChange (-curr) (-prev) = (percentChange curr prev).map (- ·) := by
  by_cases hp : prev = 0
  · subst hp; simp [percentChange]
  · have hnp : -prev ≠ 0 := by omega
    unfold percentChange
    rw [ite_eq_right hnp, ite_eq_right hp]
    simp only [Option.map_some, Int.natAbs_neg]
    congr 1
    have hnum : (-curr - -prev) * 100 = -((curr - prev) * 100) := by omega
    rw [hnum, Int.neg_tdiv]

end CashFlux.LedgerCore
