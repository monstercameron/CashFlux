/-
SPDX-License-Identifier: MIT

Setting aside for several goals at once: what came together by rounding up purchases, and what of it was set
aside already; how much the plan sets aside, and what is lacking; what a goal gives back when it is finished;
and how much sooner or later another amount a month reaches it.

Go: internal/roundups/rule.go (`Waiting`, `Starting`), internal/kernel/goals/roundups.go (`waiting`,
`counted`), proposal.go (`row`, `roundUp`, `finish`), life.go (`freed`), outcome.go (`compare`).
-/
import CashFlux.RoundUps

namespace CashFlux.GoalRounds

/-! ### 1. Round-ups count once -/

/-- A purchase with what it lacks to a whole unit. Days are any count of days. -/
structure Buy where
  id : Nat
  day : Int
  change : Nat
  deriving Repr, DecidableEq

/-- The rule waits from a day on. `counted` are the purchases of that day that were set aside already. -/
structure Rule where
  since : Int
  counted : List Nat
  deriving Repr

def waits (r : Rule) (today : Int) (b : Buy) : Bool :=
  decide (r.since ≤ b.day) && decide (b.day ≤ today) && !(decide (b.day = r.since) && r.counted.contains b.id)

def waiting (r : Rule) (today : Int) (buys : List Buy) : Nat :=
  (buys.map fun b => if waits r today b then b.change else 0).sum

/-- After setting it aside the rule begins again with today, without the purchases of today it has seen. -/
def after (r : Rule) (today : Int) (buys : List Buy) : Rule :=
  ⟨today, (buys.filter fun b => decide (r.since ≤ b.day) && decide (b.day = today)).map (·.id)⟩

/-- **A purchase that was seen counts once**: it is in what was set aside or in what waits afterwards, and in
never both. One that is dated ahead waits until its day. -/
theorem seen_counts_once (r : Rule) (t t' : Int) (buys : List Buy) (hr : r.since ≤ t) (ht : t ≤ t')
    (hu : ∀ a ∈ buys, ∀ b ∈ buys, a.id = b.id → a = b) (b : Buy) (hb : b ∈ buys) :
    (if waits r t b then b.change else 0) + (if waits (after r t buys) t' b then b.change else 0)
      = if waits r t' b then b.change else 0 := by
  have hc : (after r t buys).counted.contains b.id = true ↔ (r.since ≤ b.day ∧ b.day = t) := by
    simp only [after, List.contains_eq_mem, List.mem_map, List.mem_filter, Bool.and_eq_true, decide_eq_true_eq]
    constructor
    · rintro ⟨a, ⟨ha, h1⟩, he⟩
      have := hu a ha b hb he
      subst this
      exact h1
    · intro h; exact ⟨b, ⟨hb, h⟩, rfl⟩
  have hs : (after r t buys).since = t := rfl
  by_cases h1 : r.since ≤ b.day
  · by_cases h2 : b.day ≤ t
    · -- seen, and set aside unless it had been before
      have hafter : waits (after r t buys) t' b = false := by
        unfold waits
        rw [hs]
        by_cases h3 : b.day = t
        · have := hc.mpr ⟨h1, h3⟩
          rw [this]; simp [h3]
        · have : ¬ t ≤ b.day := by omega
          simp [this]
      have hsame : waits r t' b = waits r t b := by
        unfold waits
        have : b.day ≤ t' := by omega
        simp [h2, this]
      rw [hafter, hsame]; simp
    · -- dated ahead of the day it was set aside
      have h3 : t ≤ b.day := by omega
      have h4 : b.day ≠ t := by omega
      have h5 : b.day ≠ r.since := by omega
      have hfirst : waits r t b = false := by unfold waits; simp [h2]
      have hsame : waits (after r t buys) t' b = waits r t' b := by
        unfold waits
        rw [hs]
        simp [h1, h3, h4, h5]
      rw [hfirst, hsame]; simp
  · have h2 : ¬ t ≤ b.day := by omega
    have a1 : waits r t b = false := by unfold waits; simp [h1]
    have a2 : waits r t' b = false := by unfold waits; simp [h1]
    have a3 : waits (after r t buys) t' b = false := by unfold waits; rw [hs]; simp [h2]
    rw [a1, a2, a3]; simp

/-! ### 2. The plan for all goals -/

structure Plan where
  gets : List Nat
  total : Nat
  roundUp : Bool
  deriving Repr, DecidableEq

/-- Each goal in its order gets what it needs, as far as the account and the household have it. -/
def give : Nat → Nat → List Nat → List Nat
  | _, _, [] => []
  | left, free, need :: rest =>
    let got := min need (min left free)
    got :: give (left - got) (free - got) rest

theorem give_within (needs : List Nat) : ∀ left free, (give left free needs).sum ≤ left ∧ (give left free needs).sum ≤ free := by
  induction needs with
  | nil => intro left free; simp [give]
  | cons need rest ih =>
    intro left free
    have h := ih (left - min need (min left free)) (free - min need (min left free))
    simp only [give, List.sum_cons]
    omega

/-- The round-ups come last, and only when all of them are still free. -/
def plan (left free ups : Nat) (needs : List Nat) : Plan :=
  let gets := give left free needs
  let with_ := decide (0 < ups) && decide (ups + gets.sum ≤ left) && decide (ups + gets.sum ≤ free)
  ⟨gets, gets.sum + (if with_ then ups else 0), with_⟩

/-- **The plan never sets aside more than the account or the household has free**, round-ups included. -/
theorem plan_within (left free ups : Nat) (needs : List Nat) :
    (plan left free ups needs).total ≤ left ∧ (plan left free ups needs).total ≤ free := by
  have h := give_within needs left free
  unfold plan
  dsimp only
  split
  · rename_i hw
    simp only [Bool.and_eq_true, decide_eq_true_eq] at hw
    omega
  · omega

def lacking (free : Nat) (needs : List Nat) : Nat := needs.sum - free

/-- **Nothing is lacking exactly when what is free reaches for all.** -/
theorem lacking_none_iff (free : Nat) (needs : List Nat) : lacking free needs = 0 ↔ needs.sum ≤ free := by
  unfold lacking; omega

/-! ### 3. Another amount a month -/

/-- How many months after this one the goal is reached, with the first amount this month. -/
def monthsTo (missing each : Nat) : Nat := (missing + each - 1) / each - 1

/-- **More a month is never later.** -/
theorem more_is_never_later (missing a b : Nat) (ha : 0 < a) (hab : a ≤ b) : monthsTo missing b ≤ monthsTo missing a := by
  unfold monthsTo
  have hk : (missing + b - 1) / b ≤ (missing + a - 1) / a := by
    generalize hq : (missing + a - 1) / a = q
    have h1 := Nat.div_add_mod (missing + a - 1) a
    have h2 := Nat.mod_lt (missing + a - 1) ha
    rw [hq] at h1
    have h3 : missing ≤ a * q := by omega
    have h4 : a * q ≤ b * q := Nat.mul_le_mul_right _ hab
    apply Nat.le_of_lt_succ
    rw [Nat.div_lt_iff_lt_mul (by omega), Nat.succ_mul, Nat.mul_comm q b]
    omega
  omega

end CashFlux.GoalRounds
