/-
SPDX-License-Identifier: MIT

What the Health page counts before it judges: which accounts are cash and savings, which debts and cards are
in the sums, what an amount without an exchange rate does, and what is missing until a figure is good.
`CashFlux.Health` has the two formulas for what is missing, and `CashFlux.HealthScoreModel` the points.

Go: internal/healthscore/figures.go (`measureReserve`, `measurePayments`, `measureCards`, `share`),
internal/healthscore/target.go, internal/carduse/carduse.go, internal/cashflow/typical.go (`MonthsCovered`).
-/
import CashFlux.Health

namespace CashFlux.HealthPages

open CashFlux.Health (toReach toStay)

inductive Kind where
  | cash | locked | invested | card | loan
  deriving DecidableEq, Repr

/-- An account in use. `amount` is as a person reads it, below zero for what is owed. Without a rate only
whether it is nothing matters. `counts` is false when somebody left the account out of the totals. -/
structure Account where
  kind : Kind
  amount : Int
  rated : Bool
  payment : Nat
  limit : Nat
  counts : Bool
  deriving DecidableEq, Repr

/-- Nothing is worth nothing, whatever the exchange rate. -/
def Account.valued (a : Account) : Bool := a.rated || a.amount == 0

inductive Why where
  | counted | noRate | noSpending | noPayments | noCards | noLimits
  deriving DecidableEq, Repr

def total (f : Account → Nat) (p : Account → Bool) (accounts : List Account) : Nat :=
  (accounts.map fun a => if p a then f a else 0).sum

theorem total_cons (f : Account → Nat) (p : Account → Bool) (a : Account) (rest : List Account) :
    total f p (a :: rest) = (if p a then f a else 0) + total f p rest := by simp [total]

/-! ### 1. How long cash and savings last -/

def isFund (a : Account) : Bool := a.counts && a.kind == .cash && a.valued && decide (0 ≤ a.amount)
def isUnratedCash (a : Account) : Bool := a.counts && a.kind == .cash && !a.valued

def cash (accounts : List Account) : Nat := total (fun a => a.amount.toNat) isFund accounts

/-- In tenths of a month, cut off. -/
def tenths (has cost : Nat) : Nat := has * 10 / cost

def reserveWhy (accounts : List Account) (cost : Nat) : Why :=
  if !accounts.any isFund && accounts.any isUnratedCash then .noRate
  else if cost = 0 then .noSpending else .counted

/-- **Three months are covered exactly when cash is three times what a month costs**: 2.96 months never
read as 3. -/
theorem reserve_good_iff (has cost : Nat) (h : 0 < cost) : 30 ≤ tenths has cost ↔ 3 * cost ≤ has := by
  unfold tenths
  rw [Nat.le_div_iff_mul_le h]
  omega

/-- **What is said to be missing is enough, and one unit less is not.** -/
theorem reserve_short (has cost more : Nat) (h : 0 < cost) :
    30 ≤ tenths (has + more) cost ↔ toReach has 300 cost ≤ more := by
  rw [reserve_good_iff _ _ h]; unfold toReach; omega

/-- **Locked, invested, overdrawn and left out accounts add nothing to cash, and take nothing off it.** -/
theorem cash_leaves_out (a : Account) (rest : List Account)
    (h : a.kind ≠ .cash ∨ a.counts = false ∨ a.amount < 0 ∨ a.valued = false) :
    cash (a :: rest) = cash rest := by
  have : isFund a = false := by
    unfold isFund
    rcases h with h | h | h | h
    · simp [h]
    · simp [h]
    · have : ¬ 0 ≤ a.amount := by omega
      simp [this]
    · simp [h]
  unfold cash; rw [total_cons, this]; simp

/-! ### 2. What debts take of the income -/

def isDebt (a : Account) : Bool := (a.kind == .card || a.kind == .loan) && !(a.valued && decide (0 ≤ a.amount))

/-- A debt whose payment cannot be converted. Its currency is named and it is in no sum. -/
def isUnratedPayment (a : Account) : Bool := isDebt a && !a.rated && a.payment != 0
def isListed (a : Account) : Bool := isDebt a && !isUnratedPayment a
def isPaid (a : Account) : Bool := isListed a && a.payment != 0

def payments (accounts : List Account) : Nat := total (·.payment) isPaid accounts

/-- The share of `whole` in percent, to the nearest one. A share that is not `target` never reads as it. -/
def share (part whole target : Nat) : Nat :=
  let near := part * 100 / whole
  let far := (part * 100 + whole - 1) / whole
  let value := roundNat' (part * 100) whole
  if near = far then value else if value = target then near + far - value else value
where
  /-- Half up. -/
  roundNat' (n d : Nat) : Nat := (2 * n + d) / (2 * d)

def paymentsWhy (accounts : List Account) : Why :=
  if !accounts.any isPaid && accounts.any isUnratedPayment then .noRate
  else if accounts.any isListed && !accounts.any isPaid then .noPayments else .counted

/-- **The page calls the payments good exactly when they are at most 36% of the income**, not when the
rounded percentage is: 36.3% reads 37 and is not good, 35.7% reads 35 and is. -/
theorem share_within_iff (part whole target : Nat) (h : 0 < whole) :
    share part whole target ≤ target ↔ part * 100 ≤ target * whole := by
  unfold share share.roundNat'
  dsimp only
  generalize hn : part * 100 = n
  have hq := Nat.div_add_mod n whole
  have hr := Nat.mod_lt n h
  generalize hq' : n / whole = q at hq
  generalize hr' : n % whole = r at hq hr
  have hfar : (n + whole - 1) / whole = if r = 0 then q else q + 1 := by
    split
    · apply Nat.div_eq_of_lt_le
      · rw [Nat.mul_comm]; omega
      · rw [Nat.succ_mul, Nat.mul_comm]; omega
    · apply Nat.div_eq_of_lt_le
      · rw [Nat.succ_mul, Nat.mul_comm]; omega
      · rw [Nat.succ_mul, Nat.succ_mul, Nat.mul_comm q whole]; omega
  have hq2 : q * (2 * whole) = 2 * (whole * q) := by rw [Nat.mul_left_comm, Nat.mul_comm q]
  have hval : (2 * n + whole) / (2 * whole) = if 2 * r < whole then q else q + 1 := by
    split
    · apply Nat.div_eq_of_lt_le
      · rw [hq2]; omega
      · rw [Nat.add_mul q 1, hq2]; omega
    · apply Nat.div_eq_of_lt_le
      · rw [Nat.add_mul q 1, hq2]; omega
      · rw [Nat.add_mul (q + 1) 1, Nat.add_mul q 1, hq2]; omega
  rw [hfar, hval]
  have hiff : n ≤ target * whole ↔ q < target ∨ q = target ∧ r = 0 := by
    constructor
    · intro hle
      rcases Nat.lt_trichotomy q target with h1 | h1 | h1
      · exact Or.inl h1
      · subst h1; rw [Nat.mul_comm] at hle; exact Or.inr ⟨rfl, by omega⟩
      · exfalso
        have : (target + 1) * whole ≤ q * whole := Nat.mul_le_mul_right _ h1
        rw [Nat.succ_mul, Nat.mul_comm q whole] at this; omega
    · rintro (h1 | ⟨h1, h2⟩)
      · have : (q + 1) * whole ≤ target * whole := Nat.mul_le_mul_right _ h1
        rw [Nat.succ_mul, Nat.mul_comm q whole] at this; omega
      · subst h1; rw [Nat.mul_comm]; omega
  rw [hiff]
  by_cases h0 : r = 0
  · have h2 : 2 * r < whole := by omega
    rw [ite_eq_left h0, ite_eq_left h2, ite_eq_left rfl]
    omega
  · rw [ite_eq_right h0]
    by_cases h2 : 2 * r < whole
    · rw [ite_eq_left h2, ite_eq_right (by omega)]; split <;> omega
    · rw [ite_eq_right h2, ite_eq_right (by omega)]; split <;> omega

/-- **Paying that much less a month is enough, and one unit less is not.** -/
theorem payments_short (month income less : Nat) (hi : 0 < income) (hl : less ≤ month) :
    share (month - less) income 36 ≤ 36 ↔ toStay month 36 income ≤ less := by
  rw [share_within_iff _ _ _ hi]; unfold toStay; omega

/-- **One more debt never lowers what debts take.** -/
theorem payments_grow (a : Account) (rest : List Account) : payments rest ≤ payments (a :: rest) := by
  unfold payments; rw [total_cons]; omega

/-- **An account with nothing in it asks for no exchange rate**, whatever its kind: it is neither cash nor a
debt that cannot be converted. -/
theorem nothing_asks_for_no_rate (a : Account) (h : a.amount = 0) :
    isUnratedCash a = false ∧ isUnratedPayment a = false := by
  simp [isUnratedCash, isUnratedPayment, isDebt, Account.valued, h]

/-- **A card or a loan on which nothing is owed asks for nothing**, whatever payment was entered for it. -/
theorem nothing_owed_asks_nothing (a : Account) (rest : List Account) (hr : a.valued = true) (h : 0 ≤ a.amount) :
    payments (a :: rest) = payments rest := by
  unfold payments
  rw [total_cons]
  have : isPaid a = false := by simp [isPaid, isListed, isDebt, hr, h]
  rw [this]; simp

/-! ### 3. How much of the limits is in use -/

def isLimited (a : Account) : Bool := a.kind == .card && a.rated && a.limit != 0

def owed (accounts : List Account) : Nat := total (fun a => (-a.amount).toNat) isLimited accounts
def limits (accounts : List Account) : Nat := total (·.limit) isLimited accounts

def used (o l : Nat) : Nat :=
  let near := (2 * (o * 100) + l) / (2 * l)
  if near = 0 ∧ 0 < o ∨ near = 30 ∧ l * 30 / 100 < o ∨ near = 100 ∧ l < o then near + 1 else near

/-- A card that says nothing about the use of limits for want of a rate: its limit needs one even when
nothing is owed on it. -/
def isUnratedCard (a : Account) : Bool := a.kind == .card && !a.rated && (!a.valued || a.limit != 0)

def cardsWhy (accounts : List Account) : Why :=
  if !accounts.any (fun a => a.kind == .card) then .noCards
  else if limits accounts ≠ 0 then .counted
  else if accounts.any isUnratedCard then .noRate else .noLimits

/-- **The page calls it good exactly when at most 30% of the limits are in use.** -/
theorem used_good_iff (o l : Nat) (h : 0 < l) : used o l ≤ 30 ↔ o * 100 ≤ 30 * l := by
  unfold used
  dsimp only
  generalize hp : (2 * (o * 100) + l) / (2 * l) = p
  have h1 := Nat.div_add_mod (2 * (o * 100) + l) (2 * l)
  have h2 := Nat.mod_lt (2 * (o * 100) + l) (show 0 < 2 * l by omega)
  rw [hp] at h1
  generalize (2 * (o * 100) + l) % (2 * l) = r at h1 h2
  rcases Nat.lt_trichotomy p 30 with hp30 | hp30 | hp30
  · have hm : 2 * l * (p + 1) ≤ 2 * l * 30 := Nat.mul_le_mul_left _ hp30
    rw [Nat.mul_succ] at hm
    constructor
    · intro; omega
    · intro; split <;> omega
  · subst hp30
    split <;> omega
  · have hm : 2 * l * 31 ≤ 2 * l * p := Nat.mul_le_mul_left _ hp30
    constructor
    · intro hu; exfalso; split at hu <;> omega
    · intro; exfalso; omega

/-- **Owing that much less is enough, and one unit less is not.** -/
theorem cards_short (o l less : Nat) (h : 0 < l) (hl : less ≤ o) :
    used (o - less) l ≤ 30 ↔ toStay o 30 l ≤ less := by
  rw [used_good_iff _ _ h]; unfold toStay; omega

/-- **An overpaid card uses nothing, and lends nothing to another card**: with it no more and no less is
owed on all cards, and its own limit counts. -/
theorem overpaid_card (a : Account) (rest : List Account) (h : 0 ≤ a.amount) :
    owed (a :: rest) = owed rest ∧ limits rest ≤ limits (a :: rest) := by
  unfold owed limits
  rw [total_cons, total_cons]
  have : (-a.amount).toNat = 0 := by omega
  constructor
  · rw [this]; split <;> omega
  · omega

end CashFlux.HealthPages
