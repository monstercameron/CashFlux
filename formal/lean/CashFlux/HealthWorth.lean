/-
SPDX-License-Identifier: MIT

How net worth changed in six months, as the Health page judges it: from the accounts and their entries to the
change in tenths of a percent, whether that is good, and what is missing.

Go: internal/healthscore/figures.go (`measureWorth`, `finishWorth`, `share`), internal/balancesheet
(`Series`), internal/ledger (`Convertible`, `FirstDay`).
-/
import CashFlux.Health

namespace CashFlux.HealthWorth

/-- An account in use. `above` is a debt that stores what is owed above zero. Entries are days and amounts as
stored; days count from today. -/
structure Account where
  above : Bool
  counts : Bool
  rated : Bool
  opening : Int
  entries : List (Int × Int)
  deriving Repr

inductive Why where
  | counted | noRate | noStart | below
  deriving DecidableEq, Repr

def inSum (a : Account) : Bool := a.counts && a.rated

/-- What an account is worth with the entries of the days before one. -/
def worthBefore (day : Int) (a : Account) : Int :=
  let stored := a.opening + (a.entries.map fun e => if e.1 < day then e.2 else 0).sum
  if a.above then -stored else stored

def netBefore (day : Int) (accounts : List Account) : Int := ((accounts.filter inSum).map (worthBefore day)).sum

/-- The day of the first entry of an account that counts, up to today. -/
def first (accounts : List Account) : Option Int :=
  (((accounts.filter inSum).flatMap (·.entries)).map Prod.fst).min?

/-- The window begins on the first of the month five months before this one. -/
def why (since : Int) (accounts : List Account) : Why :=
  let counted := accounts.filter inSum
  if counted.isEmpty && accounts.any (fun a => a.counts && !a.rated) then .noRate
  else match first accounts with
    | none => .noStart
    | some day => if since < day then .noStart else if netBefore since accounts ≤ 0 then .below else .counted

/-- The change in tenths of a percent, to the nearest one. A change that is not 5% never reads as 5%, and a
small one never as none. -/
def growth (before change : Int) : Int :=
  let n := change.natAbs * 1000
  let w := before.toNat
  let near : Int := (n / w : Nat)
  let far : Int := ((n + w - 1) / w : Nat)
  let half : Int := ((2 * n + w) / (2 * w) : Nat)
  if change < 0 then
    if near = far then -half else if half = 0 then -(near + far - half) else -half
  else
    let value := if near = far then half else if half = 50 then near + far - half else half
    if value = 0 ∧ 0 < change then 1 else value

def good (before net : Int) : Bool := decide (50 ≤ growth before (net - before))

def short (before net : Int) : Int := CashFlux.Health.toReach net 105 before.toNat

private theorem halves (n w : Nat) (hw : 0 < w) :
    ∃ q r, n = w * q + r ∧ r < w ∧ n / w = q ∧ (n + w - 1) / w = (if r = 0 then q else q + 1)
      ∧ (2 * n + w) / (2 * w) = (if 2 * r < w then q else q + 1) := by
  refine ⟨n / w, n % w, (Nat.div_add_mod n w).symm, Nat.mod_lt n hw, rfl, ?_, ?_⟩
  all_goals
    have hq := Nat.div_add_mod n w
    have hr := Nat.mod_lt n hw
    generalize n / w = q at hq ⊢
    generalize n % w = r at hq hr ⊢
  · split
    · apply Nat.div_eq_of_lt_le
      · rw [Nat.mul_comm]; omega
      · rw [Nat.succ_mul, Nat.mul_comm]; omega
    · apply Nat.div_eq_of_lt_le
      · rw [Nat.succ_mul, Nat.mul_comm]; omega
      · rw [Nat.succ_mul, Nat.succ_mul, Nat.mul_comm q w]; omega
  · have hq2 : q * (2 * w) = 2 * (w * q) := by rw [Nat.mul_left_comm, Nat.mul_comm q]
    split
    · apply Nat.div_eq_of_lt_le
      · rw [hq2]; omega
      · rw [Nat.add_mul q 1, hq2]; omega
    · apply Nat.div_eq_of_lt_le
      · rw [Nat.add_mul q 1, hq2]; omega
      · rw [Nat.add_mul (q + 1) 1, Nat.add_mul q 1, hq2]; omega

/-- **The page calls it good exactly when net worth is at least 5% higher**, and not when 4.96% rounds up to it. -/
theorem good_iff (before net : Int) (hb : 0 < before) : good before net = true ↔ before * 105 ≤ net * 100 := by
  unfold good
  rw [decide_eq_true_iff]
  generalize hc : net - before = change
  unfold growth
  dsimp only
  have hw : 0 < before.toNat := by omega
  obtain ⟨q, r, hn, hr, h1, h2, h3⟩ := halves (change.natAbs * 1000) before.toNat hw
  rw [h1, h2, h3]
  have hbw : (before.toNat : Int) = before := by omega
  generalize before.toNat = w at *
  by_cases hneg : change < 0
  · simp only [hneg, ite_true]
    constructor
    · intro h; exfalso
      split at h
      · split at h <;> omega
      · split at h <;> split at h <;> omega
    · intro h; exfalso; omega
  · simp only [hneg, ite_false]
    have hca : (change.natAbs : Int) = change := by omega
    have hgoal : before * 105 ≤ net * 100 ↔ 50 * w ≤ change.natAbs * 1000 := by omega
    rw [hgoal, hn]
    have hq50 : 50 * w ≤ w * q + r ↔ 50 ≤ q := by
      constructor
      · intro h
        rcases Nat.lt_or_ge q 50 with h' | h'
        · exfalso
          have : w * (q + 1) ≤ w * 50 := Nat.mul_le_mul_left _ h'
          rw [Nat.mul_succ] at this; omega
        · exact h'
      · intro h
        have : w * 50 ≤ w * q := Nat.mul_le_mul_left _ h
        omega
    rw [hq50]
    by_cases h0 : r = 0
    · have : 2 * r < w := by omega
      simp only [h0, ite_true]
      have h20 : 2 * 0 < w := by omega
      simp only [h20, ite_true]
      split <;> omega
    · by_cases h4 : 2 * r < w <;> simp only [h0, h4, ite_true, ite_false] <;>
        (repeat' split) <;> omega

/-- **Reaching what is said to be missing is good, and one cent less is not.** -/
theorem short_is_enough (before net more : Int) (hb : 0 < before) :
    good before (net + more) = true ↔ short before net ≤ more := by
  rw [good_iff _ _ hb]
  unfold short CashFlux.Health.toReach
  omega

/-- **An account that was left out, or that nobody can convert, changes nothing about the change.** -/
theorem left_out_changes_nothing (day : Int) (a : Account) (rest : List Account) (h : inSum a = false) :
    netBefore day (a :: rest) = netBefore day rest := by
  unfold netBefore; rw [List.filter_cons]; simp [h]

/-- **A debt counts the same whichever way it is stored.** -/
theorem stored_either_way (day : Int) (a : Account) :
    worthBefore day { a with above := !a.above, opening := -a.opening, entries := a.entries.map fun e => (e.1, -e.2) }
      = worthBefore day a := by
  have hs : ((a.entries.map fun e => (e.1, -e.2)).map fun e : Int × Int => if e.1 < day then e.2 else 0).sum
      = -(a.entries.map fun e => if e.1 < day then e.2 else 0).sum := by
    induction a.entries with
    | nil => rfl
    | cons e rest ih =>
      simp only [List.map_cons, List.sum_cons, ih]
      split <;> omega
  unfold worthBefore
  dsimp only
  rw [hs]
  cases a.above <;> simp <;> omega

end CashFlux.HealthWorth
