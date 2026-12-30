/-
SPDX-License-Identifier: MIT

The parts of a payment in another currency. Go: internal/counted, shares.

The payment is converted and rounded once. A part is what the running total of the parts gains by
it, so that the parts add up to the payment whatever the rate and whatever their signs.
-/
import CashFlux.Conversion

namespace CashFlux.Counted

/-- The converted parts, given the total of the parts before them. -/
def shares (num : Int) (den : Nat) (before : Int) : List Int → List Int
  | [] => []
  | a :: rest => (convert num den (before + a) - convert num den before) :: shares num den (before + a) rest

theorem shares_from (num : Int) (den : Nat) (parts : List Int) :
    ∀ before, (shares num den before parts).sum = convert num den (before + parts.sum) - convert num den before := by
  induction parts with
  | nil => intro before; simp [shares]
  | cons a rest ih =>
    intro before
    simp only [shares, List.sum_cons, ih (before + a)]
    rw [show before + a + rest.sum = before + (a + rest.sum) by omega]
    omega

/-- **The parts are the whole.** They add up to the converted payment, to the cent. -/
theorem shares_sum (num : Int) (den : Nat) (h : 0 < den) (parts : List Int) :
    (shares num den 0 parts).sum = convert num den parts.sum := by
  rw [shares_from, convert_zero num den h]
  simp

/-- **No part is off by more than a minor unit** from its exact value. -/
theorem share_near (num : Int) (den : Nat) (h : 0 < den) (before a : Int) :
    (convert num den (before + a) - convert num den before) * den - a * num ≤ den ∧
    -(den : Int) ≤ (convert num den (before + a) - convert num den before) * den - a * num := by
  obtain ⟨u1, l1⟩ := round_accurate ((before + a) * num) den h
  obtain ⟨u2, l2⟩ := round_accurate (before * num) den h
  unfold convert
  rw [Int.sub_mul]
  rw [Int.add_mul] at *
  constructor <;> omega

/-- **A part keeps its direction**: money out never turns into money in, nor the other way round. -/
theorem share_direction (num : Int) (den : Nat) (hn : 0 ≤ num) (before a : Int) :
    (0 ≤ a → 0 ≤ convert num den (before + a) - convert num den before) ∧
    (a ≤ 0 → convert num den (before + a) - convert num den before ≤ 0) := by
  unfold convert
  constructor
  · intro ha
    have := round_mono den (Int.mul_le_mul_of_nonneg_right (show before ≤ before + a by omega) hn)
    omega
  · intro ha
    have := round_mono den (Int.mul_le_mul_of_nonneg_right (show before + a ≤ before by omega) hn)
    omega

/-- In the payment's own currency nothing changes. -/
theorem share_same (den : Nat) (h : 0 < den) (before a : Int) :
    convert den den (before + a) - convert den den before = a := by
  rw [convert_one _ _ h, convert_one _ _ h]
  omega

/-! ### Classification (`Counter.kindOf`) and linked vs unlinked money back (#922) -/

/-- What a transaction counts as. Mirrors `counted.Kind`. -/
inductive Kind where
  | nothing
  | spent
  | income
  | moved
  deriving DecidableEq, Repr

/-- Inputs to `Counter.kindOf` and `Counter.Count` netting.
`backAdj` is the refund-pair adjustment from `txnlinks.NetAdjustmentsAsOf`:
positive on a purchase (lowering its negative magnitude), negative on a linked refund
(lowering its positive amount), and zero when unlinked. -/
structure TxnInput where
  amount : Int
  isTransfer : Bool
  excludeFromReports : Bool
  isCheckpoint : Bool
  moneyBack : Bool
  backAdj : Int
  deriving DecidableEq, Repr

/-- Whether `t` is marked as money back on a reportable positive non-transfer entry.
Mirrors `domain.Transaction.IsMoneyBack`. -/
def TxnInput.isMoneyBack (t : TxnInput) : Bool :=
  t.moneyBack && !t.isTransfer && !t.isCheckpoint && decide (0 < t.amount)

/-- Classification of a transaction. Mirrors `counted.Counter.kindOf`. -/
def kindOf (t : TxnInput) : Kind :=
  if t.excludeFromReports || t.isCheckpoint then .nothing
  else if t.isTransfer then .moved
  else if t.amount < 0 then .spent
  else if t.isMoneyBack && !(decide (t.backAdj < 0)) then .spent
  else .income

/-- Effective own-currency amount after linked-refund netting (`t.Amount.Add(back[t.ID])`). -/
def effectiveOwn (t : TxnInput) : Int :=
  t.amount + t.backAdj

/-- **Unlinked money back counts as spending** (with its positive amount lowering spending on its
own day) rather than income. -/
theorem kindOf_moneyBack_unlinked (t : TxnInput)
    (hxf : t.isTransfer = false)
    (hex : t.excludeFromReports = false)
    (hcp : t.isCheckpoint = false)
    (hpos : 0 < t.amount)
    (hmb : t.moneyBack = true)
    (hunlinked : ¬(t.backAdj < 0)) :
    kindOf t = .spent := by
  unfold kindOf TxnInput.isMoneyBack
  have hnotneg : ¬(t.amount < 0) := by omega
  simp [hxf, hex, hcp, hpos, hmb, hunlinked, hnotneg]

/-- **Linked money back switches to the linked-refund rule**: once linked to a purchase (`backAdj < 0`),
the refund side is no longer classified as `.spent`, so it is never counted twice. -/
theorem kindOf_moneyBack_linked_not_spent (t : TxnInput)
    (hxf : t.isTransfer = false)
    (hex : t.excludeFromReports = false)
    (hcp : t.isCheckpoint = false)
    (hpos : 0 < t.amount)
    (hmb : t.moneyBack = true)
    (hlinked : t.backAdj < 0) :
    kindOf t = .income := by
  unfold kindOf TxnInput.isMoneyBack
  have hnotneg : ¬(t.amount < 0) := by omega
  simp [hxf, hex, hcp, hpos, hmb, hlinked, hnotneg]

/-- **Linked refund conservation without double counting**: linking a refund `r > 0` (even when
marked `moneyBack = true`) to a purchase `p < 0` with netted amount `adj` (`0 < adj ≤ r`) leaves
the purchase in `.spent` at `p + adj`, puts the refund in `.income` at `r - adj` (zero unless the
refund exceeds the purchase), and conserves `p + r`. -/
theorem linked_refund_no_double_count (p r adj : Int) (mb : Bool)
    (hp : p < 0) (hr : 0 < r) (hadj : 0 < adj) :
    let purchase : TxnInput := ⟨p, false, false, false, false, adj⟩
    let refund : TxnInput := ⟨r, false, false, false, mb, -adj⟩
    kindOf purchase = .spent ∧
    kindOf refund = .income ∧
    effectiveOwn purchase + effectiveOwn refund = p + r := by
  have hnotneg : ¬(r < 0) := by omega
  dsimp only
  refine ⟨?_, ?_, ?_⟩
  · unfold kindOf; simp [hp]
  · unfold kindOf TxnInput.isMoneyBack; cases mb <;> simp [hr, hnotneg, hadj]
  · simp only [effectiveOwn]; omega

/-- **Reportable transfers ignore `moneyBack`** and always count as `.moved`. -/
theorem kindOf_transfer_ignores_moneyBack (t : TxnInput)
    (hex : t.excludeFromReports = false) (hcp : t.isCheckpoint = false)
    (hxf : t.isTransfer = true) :
    kindOf t = .moved := by
  unfold kindOf; simp [hex, hcp, hxf]

/-- **Excluded entries and checkpoints ignore `moneyBack`** and count as `.nothing`. -/
theorem kindOf_excluded_or_checkpoint (t : TxnInput)
    (hskip : t.excludeFromReports = true ∨ t.isCheckpoint = true) :
    kindOf t = .nothing := by
  unfold kindOf
  rcases hskip with h | h <;> simp [h]

end CashFlux.Counted
