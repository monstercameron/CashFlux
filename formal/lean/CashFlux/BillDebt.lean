/-
SPDX-License-Identifier: MIT

Which loan or card a bill pays, and which debts then need no line of their own.
Go: DebtPaidBy in internal/txnclassify/recurring_payment.go, PayersOf and Merge in internal/bills/payers.go.
-/
namespace CashFlux.BillDebt

/-- A debt with its minimum payment. `usable` is false for one that is closed, or that is no debt. -/
structure Debt where
  id : Nat
  least : Nat
  usable : Bool

/-- A bill: its amount, how often it comes in a year, and what somebody said that it pays. `fits` are the
debts that its amount and its name suggest. -/
structure Bill where
  amount : Nat
  times : Nat
  link : Option Nat
  paysNone : Bool
  fits : List Nat

def usable (debts : List Debt) (id : Nat) : Bool := debts.any fun d => d.id == id && d.usable

/-- The debt that a bill pays: the link decides, then somebody's word that it pays none, and only then a
guess, when there is one debt to guess. -/
def paidBy (debts : List Debt) (b : Bill) : Option Nat :=
  if b.paysNone then none
  else match b.link with
    | some id => if usable debts id then some id else none
    | none => match b.fits with
      | [id] => some id
      | _ => none

/-- **With a link the amount does not matter**, nor what else the bill looks like. -/
theorem link_decides (debts : List Debt) (b : Bill) (id amount : Nat) (fits : List Nat)
    (hl : b.link = some id) :
    paidBy debts { b with amount := amount, fits := fits } = paidBy debts b := by
  unfold paidBy; simp [hl]

/-- **Between two debts that fit alike nobody guesses.** -/
theorem never_of_two (debts : List Debt) (b : Bill) (x y : Nat) (more : List Nat)
    (hl : b.link = none) (hf : b.fits = x :: y :: more) : paidBy debts b = none := by
  unfold paidBy; simp [hl, hf]

/-- **What is paid is a debt in use**, when somebody chose it. -/
theorem linked_is_usable (debts : List Debt) (b : Bill) (id to : Nat) (hl : b.link = some to)
    (h : paidBy debts b = some id) : id = to ∧ usable debts id = true := by
  unfold paidBy at h
  rw [hl] at h
  split at h
  · cases h
  · dsimp only at h
    split at h
    · rename_i hu; cases h; exact ⟨rfl, hu⟩
    · cases h

/-- Whether a bill counts towards the payment of a debt: it is linked to it and comes at least once a month. -/
def towards (debts : List Debt) (id : Nat) (b : Bill) : Bool :=
  b.link.isSome && paidBy debts b == some id && decide (12 ≤ b.times)

/-- What the bills of a debt come to in a year. -/
def yearly (debts : List Debt) (bills : List Bill) (id : Nat) : Nat :=
  ((bills.filter (towards debts id)).map fun b => b.amount * b.times).sum

/-- The bills of a debt stand for its payment when there are some and they come to its minimum. -/
def covered (debts : List Debt) (bills : List Bill) (d : Debt) : Bool :=
  !(bills.filter (towards debts d.id)).isEmpty && decide (d.least * 12 ≤ yearly debts bills d.id)

/-- What a debt asks for in a month by itself. -/
def own (debts : List Debt) (bills : List Bill) (d : Debt) : Nat :=
  if covered debts bills d then 0 else d.least

/-- What a month asks for: every bill that comes in it, and every debt that has a line of its own. All bills
come once a month here. -/
def month (debts : List Debt) (bills : List Bill) : Nat :=
  (bills.map Bill.amount).sum + (debts.map (own debts bills)).sum

/-- **A bill never takes the place of a debt that it does not pay**: without a bill that is linked to it, a
debt asks for its minimum, whatever the others are. -/
theorem others_change_nothing (debts : List Debt) (bills : List Bill) (d : Debt)
    (h : ∀ b ∈ bills, towards debts d.id b = false) : own debts bills d = d.least := by
  have : bills.filter (towards debts d.id) = [] := by
    apply List.filter_eq_nil_iff.mpr
    intro b hb; simp [h b hb]
  unfold own covered
  simp [this]

/-- **A debt that its bills stand for is counted once**: with one loan and one bill for it of at least the
minimum, the month asks for the bill, and not for the minimum on top. -/
theorem counted_once (d : Debt) (b : Bill) (hu : d.usable = true) (hn : b.paysNone = false)
    (hl : b.link = some d.id) (ht : b.times = 12) (ha : d.least ≤ b.amount) :
    month [d] [b] = b.amount := by
  have hp : paidBy [d] b = some d.id := by unfold paidBy usable; simp [hn, hl, hu]
  have hw : towards [d] d.id b = true := by unfold towards; simp [hl, hp, ht]
  have hc : covered [d] [b] d = true := by
    unfold covered yearly
    simp [hw, ht]
    omega
  unfold month own
  simp [hc]

private theorem yearly_raise (debts : List Debt) (before after : List Bill) (b : Bill) (more id : Nat)
    (hl : b.link.isSome = true) :
    yearly debts (before ++ b :: after) id ≤ yearly debts (before ++ { b with amount := b.amount + more } :: after) id := by
  obtain ⟨to, hto⟩ := Option.isSome_iff_exists.mp hl
  have same : towards debts id { b with amount := b.amount + more } = towards debts id b := by
    have := link_decides debts b to (b.amount + more) b.fits hto
    unfold towards; simp only [this]
  unfold yearly
  simp only [List.filter_append, List.filter_cons, List.map_append, List.sum_append, same]
  split
  · simp only [List.map_cons, List.sum_cons]
    have : b.amount * b.times ≤ (b.amount + more) * b.times := Nat.mul_le_mul_right _ (by omega)
    omega
  · exact Nat.le_refl _

/-- **Paying more never brings the minimum back**: when the bills of a debt stand for its payment, they still
do after one of them that has a link costs more. -/
theorem more_still_covers (debts : List Debt) (before after : List Bill) (b : Bill) (more : Nat) (d : Debt)
    (hl : b.link.isSome = true) (h : covered debts (before ++ b :: after) d = true) :
    covered debts (before ++ { b with amount := b.amount + more } :: after) d = true := by
  obtain ⟨to, hto⟩ := Option.isSome_iff_exists.mp hl
  have same : towards debts d.id { b with amount := b.amount + more } = towards debts d.id b := by
    have := link_decides debts b to (b.amount + more) b.fits hto
    unfold towards; simp only [this]
  have raise := yearly_raise debts before after b more d.id hl
  unfold covered at h ⊢
  simp only [Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq] at h ⊢
  refine ⟨?_, Nat.le_trans h.2 raise⟩
  have h1 := h.1
  simp only [List.filter_append, List.filter_cons, same] at h1 ⊢
  cases ht : towards debts d.id b <;> simp_all

/-- **Nothing is left out**: the bills that stand for a debt come to its minimum. -/
theorem covered_reaches (debts : List Debt) (bills : List Bill) (d : Debt)
    (h : covered debts bills d = true) : d.least * 12 ≤ yearly debts bills d.id := by
  unfold covered at h
  simp only [Bool.and_eq_true, decide_eq_true_eq] at h
  exact h.2

end CashFlux.BillDebt
