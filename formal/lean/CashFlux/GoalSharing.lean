/-
SPDX-License-Identifier: MIT

Calculations of Goals, Allocate, and Planning (Retirement):
- Goals: `convertDown` (`internal/kernel/goals/proposal.go`), `MostWithin` and `EarmarkRoom`
  (`internal/goals/earmark.go`), `Room.Free` (`internal/goalplan/room.go`), and multi-goal
  `sharing.within` proposals across currencies (including JPY, KWD, and rates below 0.001).
- Allocate: `divide`, `byRank`, and `score` (`internal/kernel/allocation/places.go`),
  `book.enough` (`internal/kernel/allocation/book.go`), and `book.give`
  (`internal/kernel/allocation/plan.go`).
- Planning / Retirement: `Retirement.work`, `Retirement.after`, and `Retirement.needed`
  (`internal/kernel/planning/retirement.go`), `stepFor`, `toStep`, and `Then.round`
  (`internal/kernel/planning/rounded.go`), plus the exact smallest balance `minNestEgg` that
  lasts through any withdrawal schedule and its disagreement with the 4% SWR `FIRENumber`.
-/
import CashFlux.CurrencyConvert
import CashFlux.AllocationShare
import CashFlux.Retirement

namespace CashFlux.GoalSharing

open CashFlux CashFlux.MainCurrency CashFlux.CurrencyConvert CashFlux.AllocationShare CashFlux.Retirement

/-! ### 1. Goals: `convertDown`, `MostWithin`, `EarmarkRoom`, and `sharing.within` -/

/-- Exact half-away-from-zero conversion for non-negative minor units with positive ratio `p / q`. -/
def convNat (p q a : Nat) : Nat := roundNat (a * p) q

theorem convNat_mono (p q : Nat) {a b : Nat} (h : a ≤ b) : convNat p q a ≤ convNat p q b := by
  unfold convNat roundNat
  have hm : a * p ≤ b * p := Nat.mul_le_mul_right p h
  exact Nat.div_le_div_right (by omega)

theorem convNat_zero (p q : Nat) (hq : 0 < q) : convNat p q 0 = 0 := by
  unfold convNat roundNat
  exact Nat.div_eq_of_lt (by omega)

theorem convNat_same (p a : Nat) (hp : 0 < p) : convNat p p a = a := by
  unfold convNat roundNat
  have h1 : 2 * (a * p) + p = p + a * (2 * p) := by
    have hmul : 2 * (a * p) = a * (2 * p) := by ac_rfl
    omega
  rw [h1, Nat.add_mul_div_right _ _ (show 0 < 2 * p by omega)]
  have h2 : p / (2 * p) = 0 := Nat.div_eq_of_lt (by omega)
  omega

/-- Exact model of `convertDown` (`internal/kernel/goals/proposal.go:177`):
converts `a` at ratio `p / q`, and decrements by 1 when converting back at `q / p` exceeds `a`. -/
def convertDownNat (p q a : Nat) : Nat :=
  let there := convNat p q a
  if there = 0 then 0
  else if a < convNat q p there then there - 1
  else there

/-- **Converting down never produces an amount worth more than `a` when converted back**, for every
positive exchange ratio `p / q` (including yen to dollars and rates below 0.001). -/
theorem convertDownNat_le_back (p q a : Nat) (hp : 0 < p) (hq : 0 < q) :
    convNat q p (convertDownNat p q a) ≤ a := by
  unfold convertDownNat
  dsimp only
  by_cases hz : convNat p q a = 0
  · rw [ite_eq_left hz, convNat_zero q p hp]
    exact Nat.zero_le a
  · rw [ite_eq_right hz]
    by_cases hov : a < convNat q p (convNat p q a)
    · rw [ite_eq_left hov]
      obtain ⟨h1, _⟩ := roundNat_bounds (a * p) q hq
      obtain ⟨h3, _⟩ := roundNat_bounds ((convNat p q a - 1) * q) p hp
      have hpos : 1 ≤ convNat p q a := by omega
      have hmul : (convNat p q a - 1) * q + q = convNat p q a * q := by
        calc (convNat p q a - 1) * q + q
            = (convNat p q a - 1 + 1) * q := by rw [Nat.add_mul, Nat.one_mul]
          _ = convNat p q a * q := by rw [Nat.sub_add_cancel hpos]
      have hqmul : 2 * q * roundNat (a * p) q = 2 * (roundNat (a * p) q * q) := by ac_rfl
      have hpmul : 2 * p * roundNat ((roundNat (a * p) q - 1) * q) p =
          2 * (roundNat ((roundNat (a * p) q - 1) * q) p * p) := by ac_rfl
      change roundNat ((roundNat (a * p) q - 1) * q) p ≤ a
      change (roundNat (a * p) q - 1) * q + q = roundNat (a * p) q * q at hmul
      change 2 * p * roundNat ((roundNat (a * p) q - 1) * q) p ≤
        2 * ((roundNat (a * p) q - 1) * q) + p at h3
      rcases Nat.lt_or_ge (roundNat ((roundNat (a * p) q - 1) * q) p) (a + 1) with hlt | hge
      · omega
      · have hprod : (a + 1) * p ≤ roundNat ((roundNat (a * p) q - 1) * q) p * p :=
          Nat.mul_le_mul_right p hge
        rw [Nat.add_mul, Nat.one_mul] at hprod
        omega
    · rw [ite_eq_right hov]
      omega

theorem convertDownNat_le_direct (p q a : Nat) : convertDownNat p q a ≤ convNat p q a := by
  unfold convertDownNat
  dsimp only
  split
  · omega
  · split <;> omega

/-- **`convertDownNat` is the largest amount up to the direct conversion that stays within `a`.** -/
theorem convertDownNat_max (p q a x : Nat) (hx : x ≤ convNat p q a) (hback : convNat q p x ≤ a) :
    x ≤ convertDownNat p q a := by
  unfold convertDownNat
  dsimp only
  split
  · omega
  · split
    · rename_i hov
      by_cases heq : x = convNat p q a
      · subst heq; omega
      · omega
    · exact hx

theorem convertDownNat_zero (p q : Nat) (hq : 0 < q) : convertDownNat p q 0 = 0 := by
  unfold convertDownNat
  simp [convNat_zero p q hq]

theorem convertDownNat_same (p a : Nat) (hp : 0 < p) : convertDownNat p p a = a := by
  unfold convertDownNat
  simp only [convNat_same p a hp]
  by_cases ha : a = 0
  · simp [ha]
  · simp [ha]

/-- Binary search inside `goals.MostWithin` (`internal/goals/earmark.go:58-75`). -/
def mostWithinLoop (p q a : Nat) : Nat → Nat → Nat → Nat
  | 0, low, _ => low
  | fuel + 1, low, high =>
    if high ≤ low then low
    else
      let mid := high - (high - low) / 2
      if convNat q p mid ≤ a then mostWithinLoop p q a fuel mid high
      else mostWithinLoop p q a fuel low (mid - 1)

/-- Exact model of `goals.MostWithin`. -/
def mostWithinNat (p q a : Nat) : Nat :=
  let most := convNat p q a
  mostWithinLoop p q a most 0 most

private theorem mostWithinLoop_spec (p q a : Nat) (fuel : Nat) :
    ∀ low high, low ≤ high → high - low ≤ fuel →
      convNat q p low ≤ a →
      (∀ x, low ≤ x → x ≤ high → convNat q p x ≤ a → x ≤ high) →
      let ans := mostWithinLoop p q a fuel low high
      low ≤ ans ∧ ans ≤ high ∧ convNat q p ans ≤ a ∧
        (∀ x, x ≤ high → convNat q p x ≤ a → x ≤ ans) := by
  induction fuel with
  | zero =>
    intro low high hle hdiff hlo _
    have heq : low = high := by omega
    subst heq
    simp only [mostWithinLoop]
    exact ⟨Nat.le_refl _, Nat.le_refl _, hlo, fun x hx _ => hx⟩
  | succ n ih =>
    intro low high hle hdiff hlo _
    unfold mostWithinLoop
    by_cases hdone : high ≤ low
    · rw [ite_eq_left hdone]
      have heq : low = high := by omega
      subst heq
      exact ⟨Nat.le_refl _, Nat.le_refl _, hlo, fun x hx _ => hx⟩
    · rw [ite_eq_right hdone]
      dsimp only
      have hmid_gt : low < high - (high - low) / 2 := by omega
      have hmid_le : high - (high - low) / 2 ≤ high := by omega
      by_cases hok : convNat q p (high - (high - low) / 2) ≤ a
      · rw [ite_eq_left hok]
        obtain ⟨a1, a2, a3, a4⟩ := ih (high - (high - low) / 2) high hmid_le (by omega) hok
          (fun _ _ hxh _ => hxh)
        exact ⟨by omega, a2, a3, a4⟩
      · rw [ite_eq_right hok]
        obtain ⟨a1, a2, a3, a4⟩ := ih low (high - (high - low) / 2 - 1) (by omega) (by omega) hlo
          (fun _ _ hxh _ => hxh)
        refine ⟨a1, by omega, a3, fun x hxh hxok => ?_⟩
        have hxlt : x < high - (high - low) / 2 := by
          rcases Nat.lt_or_ge x (high - (high - low) / 2) with hlt | hge
          · exact hlt
          · have hm := convNat_mono q p hge
            omega
        exact a4 x (by omega) hxok

/-- **`goals.MostWithin` and `kernel/goals.convertDown` always return the exact same amount** for
every currency pair, exchange rate, and non-negative room. -/
theorem mostWithinNat_eq_convertDownNat (p q a : Nat) (hp : 0 < p) (hq : 0 < q) :
    mostWithinNat p q a = convertDownNat p q a := by
  unfold mostWithinNat
  dsimp only
  obtain ⟨_, hle, hback, hmax⟩ :=
    mostWithinLoop_spec p q a (convNat p q a) 0 (convNat p q a) (Nat.zero_le _) (by omega)
      (by rw [convNat_zero q p hp]; exact Nat.zero_le a) (fun _ _ hxh _ => hxh)
  have h1 : mostWithinLoop p q a (convNat p q a) 0 (convNat p q a) ≤ convertDownNat p q a :=
    convertDownNat_max p q a _ hle hback
  have h2 : convertDownNat p q a ≤ mostWithinLoop p q a (convNat p q a) 0 (convNat p q a) :=
    hmax (convertDownNat p q a) (convertDownNat_le_direct p q a) (convertDownNat_le_back p q a hp hq)
  omega

/-- Cross-currency `convertDown` between two currencies with rates `fromRate`, `toRate` and
minor-unit scales `fromScale`, `toScale`. -/
def convertDownCross (fromRate toRate : Worth) (fromScale toScale a : Nat) : Nat :=
  convertDownNat (fromRate.num * toRate.den * toScale) (fromRate.den * toRate.num * fromScale) a

/-- **Cross-currency `convertDown` never converts back to more than the original amount.** -/
theorem convertDownCross_le_back (fromRate toRate : Worth) (fromScale toScale a : Nat)
    (hfn : 0 < fromRate.num) (hfd : 0 < fromRate.den)
    (htn : 0 < toRate.num) (htd : 0 < toRate.den)
    (hfs : 0 < fromScale) (hts : 0 < toScale) :
    convNat (fromRate.den * toRate.num * fromScale) (fromRate.num * toRate.den * toScale)
      (convertDownCross fromRate toRate fromScale toScale a) ≤ a :=
  convertDownNat_le_back _ _ a
    (Nat.mul_pos (Nat.mul_pos hfn htd) hts)
    (Nat.mul_pos (Nat.mul_pos hfd htn) hfs)

/-- Exact model of `(*sharing).within` (`internal/kernel/goals/proposal.go:160`), with the fix that
a rated goal receives 0 whenever `free = 0`. `p / q` converts from the goal's currency to the
household base currency. Returns `(gotInGoalCurrency, remainingFreeInBase)`. -/
def withinStep (p q free amount : Nat) (rated : Bool) : Nat × Nat :=
  if !rated then (amount, free)
  else if free = 0 then (0, 0)
  else
    let val := convNat p q amount
    if free < val then
      let got := convertDownNat q p free
      (got, free - convNat p q got)
    else (amount, free - val)

/-- **When nothing is free, a rated goal gets nothing** — even in a weak currency (rate below 0.001)
where small amounts round to 0 base cents. -/
theorem withinStep_zero_free (p q amount : Nat) :
    withinStep p q 0 amount true = (0, 0) := by
  simp [withinStep]

/-- **`withinStep` conserves every base-currency unit** (deducting only the base value of the
rounded-down foreign amount, never discarding the unspent remainder) and never increases `free`. -/
theorem withinStep_respects_free (p q free amount : Nat) (hp : 0 < p) (hq : 0 < q) :
    let res := withinStep p q free amount true
    convNat p q res.1 + res.2 = free ∧ res.2 ≤ free := by
  unfold withinStep
  simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte]
  by_cases hz : free = 0
  · subst hz
    simp only [↓reduceIte, convNat_zero p q hq]
    exact ⟨trivial, Nat.le_refl 0⟩
  · rw [ite_eq_right hz]
    by_cases hov : free < convNat p q amount
    · rw [ite_eq_left hov]
      dsimp only
      have hback := convertDownNat_le_back q p free hq hp
      exact ⟨by omega, Nat.sub_le free _⟩
    · rw [ite_eq_right hov]
      dsimp only
      exact ⟨by omega, Nat.sub_le free _⟩

/-- One goal row in a multi-goal proposal (`look.proposal` / `sharing.row`).
`p / q` converts from the account's currency to the household's base currency. -/
structure PropGoal where
  acctId : Nat
  p : Nat
  q : Nat
  need : Nat
  rated : Bool
  deriving DecidableEq, Repr

/-- Update one account's remaining free balance. -/
def setAcct (left : Nat → Nat) (a v : Nat) : Nat → Nat :=
  fun x => if x = a then v else left x

/-- Run `sharing.row` across goals in order, returning each proposed amount and final `(free, left)`. -/
def proposeGoals (free : Nat) (left : Nat → Nat) : List PropGoal → List Nat × Nat × (Nat → Nat)
  | [] => ([], free, left)
  | g :: rest =>
    let cap := min g.need (left g.acctId)
    let (got, free') := withinStep g.p g.q free cap g.rated
    let left' := setAcct left g.acctId (left g.acctId - got)
    let (more, freeFin, leftFin) := proposeGoals free' left' rest
    (got :: more, freeFin, leftFin)

/-- Base-currency value sum of all rated proposed amounts (matching `kernel.Summer`). -/
def proposedBaseSum : List PropGoal → List Nat → Nat
  | [], _ => 0
  | _, [] => 0
  | g :: gs, x :: xs => (if g.rated then convNat g.p g.q x else 0) + proposedBaseSum gs xs

/-- Sum of proposed amounts taken from a single account `a`. -/
def proposedFromAcct (a : Nat) : List PropGoal → List Nat → Nat
  | [], _ => 0
  | _, [] => 0
  | g :: gs, x :: xs => (if g.acctId = a then x else 0) + proposedFromAcct a gs xs

theorem withinStep_le_amount (p q free amount : Nat) (rated : Bool) (hp : 0 < p) (hq : 0 < q) :
    (withinStep p q free amount rated).1 ≤ amount := by
  unfold withinStep
  cases rated with
  | false => simp
  | true =>
    simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte]
    by_cases hz : free = 0
    · simp [hz]
    · rw [ite_eq_right hz]
      by_cases hov : free < convNat p q amount
      · rw [ite_eq_left hov]
        have hback := convertDownNat_le_back q p free hq hp
        rcases Nat.lt_or_ge amount (convertDownNat q p free) with hgt | hle
        · have hm := convNat_mono p q (Nat.le_of_lt hgt)
          omega
        · exact hle
      · rw [ite_eq_right hov]
        exact Nat.le_refl amount

/-- **Goals never get more than is free — neither in base currency across all accounts nor in any
individual account, nor above any goal's need.** -/
theorem proposeGoals_within_free (goals : List PropGoal)
    (hr : ∀ g ∈ goals, g.rated = true → 0 < g.p ∧ 0 < g.q) :
    ∀ free left,
      let (gets, freeFin, leftFin) := proposeGoals free left goals
      gets.length = goals.length ∧
      proposedBaseSum goals gets + freeFin = free ∧
      (∀ a, proposedFromAcct a goals gets + leftFin a = left a) ∧
      (∀ (i : Nat) (g : PropGoal) (x : Nat), goals[i]? = some g → gets[i]? = some x → x ≤ g.need) := by
  induction goals with
  | nil =>
    intro free left
    simp [proposeGoals, proposedBaseSum, proposedFromAcct]
  | cons g rest ih =>
    intro free left
    have hrest : ∀ g' ∈ rest, g'.rated = true → 0 < g'.p ∧ 0 < g'.q :=
      fun g' hm => hr g' (List.mem_cons_of_mem g hm)
    obtain ⟨hlen, hbase, hacct, hneed⟩ := ih hrest
      (withinStep g.p g.q free (min g.need (left g.acctId)) g.rated).2
      (setAcct left g.acctId (left g.acctId - (withinStep g.p g.q free (min g.need (left g.acctId)) g.rated).1))
    have hgotLe : (withinStep g.p g.q free (min g.need (left g.acctId)) g.rated).1 ≤ min g.need (left g.acctId) := by
      cases hrg : g.rated with
      | false => simp [withinStep]
      | true =>
        obtain ⟨hp, hq⟩ := hr g List.mem_cons_self hrg
        exact withinStep_le_amount g.p g.q free _ true hp hq
    have hstepBase : (if g.rated then convNat g.p g.q (withinStep g.p g.q free (min g.need (left g.acctId)) g.rated).1 else 0) +
        (withinStep g.p g.q free (min g.need (left g.acctId)) g.rated).2 = free := by
      cases hrg : g.rated with
      | false => simp [withinStep]
      | true =>
        obtain ⟨hp, hq⟩ := hr g List.mem_cons_self hrg
        simpa using (withinStep_respects_free g.p g.q free (min g.need (left g.acctId)) hp hq).1
    simp only [proposeGoals]
    refine ⟨by simp [hlen], ?_, ?_, ?_⟩
    · simp only [proposedBaseSum]
      omega
    · intro a
      have ha := hacct a
      simp only [proposedFromAcct]
      by_cases heq : a = g.acctId
      · subst heq
        have hval : setAcct left g.acctId (left g.acctId - (withinStep g.p g.q free (min g.need (left g.acctId)) g.rated).1) g.acctId =
            left g.acctId - (withinStep g.p g.q free (min g.need (left g.acctId)) g.rated).1 := by simp [setAcct]
        rw [hval] at ha
        simp only [↓reduceIte]
        omega
      · have hne : g.acctId ≠ a := fun h => heq h.symm
        have hval : setAcct left g.acctId (left g.acctId - (withinStep g.p g.q free (min g.need (left g.acctId)) g.rated).1) a =
            left a := by simp [setAcct, heq]
        rw [hval] at ha
        simp only [hne, ↓reduceIte]
        omega
    · intro i g' x hg' hx
      cases i with
      | zero =>
        simp only [List.getElem?_cons_zero, Option.some.injEq] at hg' hx
        subst hg' hx
        omega
      | succ j =>
        simp only [List.getElem?_cons_succ] at hg' hx
        exact hneed j g' x hg' hx

/-- **When nothing is free (`free = 0`), every rated goal in the proposal gets 0.** -/
theorem proposeGoals_zero_free (goals : List PropGoal) :
    ∀ left (i : Nat) (g : PropGoal) (x : Nat), goals[i]? = some g →
      (proposeGoals 0 left goals).1[i]? = some x → g.rated = true → x = 0 := by
  induction goals with
  | nil => intro _ _ _ _ hg; simp at hg
  | cons g rest ih =>
    intro left i g' x hg' hx hrated
    cases hgr : g.rated with
    | true =>
      have hws : withinStep g.p g.q 0 (min g.need (left g.acctId)) true = (0, 0) :=
        withinStep_zero_free g.p g.q _
      simp only [proposeGoals, hgr, hws] at hx
      cases i with
      | zero =>
        simp only [List.getElem?_cons_zero, Option.some.injEq] at hx
        exact hx.symm
      | succ j =>
        simp only [List.getElem?_cons_succ] at hg' hx
        exact ih _ j g' x hg' hx hrated
    | false =>
      have hws : withinStep g.p g.q 0 (min g.need (left g.acctId)) false = (min g.need (left g.acctId), 0) := by
        simp [withinStep]
      simp only [proposeGoals, hgr, hws] at hx
      cases i with
      | zero =>
        simp only [List.getElem?_cons_zero, Option.some.injEq] at hg'
        subst hg'
        rw [hgr] at hrated; cases hrated
      | succ j =>
        simp only [List.getElem?_cons_succ] at hg' hx
        exact ih _ j g' x hg' hx hrated

/-- Exact model of `goals.EarmarkRoom` (`internal/goals/earmark.go:31`): account balance minus
all converted earmarks on that account, floored at 0. -/
def earmarkRoom (balance : Int) (earmarks : List Int) : Int :=
  max 0 (balance - earmarks.sum)

/-- Exact model of `goalplan.Room.Free` (`internal/goalplan/room.go:58`): 0 when any earmark lacks
an exchange rate, otherwise `max(0, balance - aside - going)`. -/
def roomFree (balance aside going : Int) (hasMissing : Bool) : Int :=
  if hasMissing then 0 else max 0 (balance - aside - going)

/-- **`EarmarkRoom` is never negative, and what is free plus what is earmarked up to the balance
always equals the balance.** -/
theorem earmarkRoom_conserves (balance : Int) (earmarks : List Int) :
    0 ≤ earmarkRoom balance earmarks ∧
    earmarkRoom balance earmarks + min balance earmarks.sum = balance := by
  unfold earmarkRoom
  omega

/-- **When any earmark lacks an exchange rate, `Room.Free` is 0** (never guesses what is free). -/
theorem roomFree_missing_zero (balance aside going : Int) :
    roomFree balance aside going true = 0 := rfl

/-- **`Room.Free` is never negative and never exceeds what is unclaimed in the account.** -/
theorem roomFree_within_unclaimed (balance aside going : Int) (hasMissing : Bool) (hg : 0 ≤ going) :
    0 ≤ roomFree balance aside going hasMissing ∧
    roomFree balance aside going hasMissing ≤ max 0 (balance - aside) := by
  unfold roomFree
  cases hasMissing <;> simp <;> omega

/-! ### 2. Allocate: `enough`, `give`, `score`, `byRank`, and `divide` -/

/-- Closed-form counterpart of `(*book).enough` (`internal/kernel/allocation/book.go:221`):
converts `a` at ratio `p / q` (`lacks` → `code`), adding 1 if converting back falls short of `a`. -/
def enoughDirect (p q a : Nat) : Nat :=
  let about := convNat p q a
  if a ≤ convNat q p about then about else about + 1

/-- **One unit above the direct rounded conversion always converts back to at least `a`.** -/
theorem convNat_succ_ge_back (p q a : Nat) (hp : 0 < p) (hq : 0 < q) :
    a ≤ convNat q p (convNat p q a + 1) := by
  obtain ⟨_, h2⟩ := roundNat_bounds (a * p) q hq
  obtain ⟨_, h4⟩ := roundNat_bounds ((convNat p q a + 1) * q) p hp
  have hmul : (roundNat (a * p) q + 1) * q = roundNat (a * p) q * q + q := by
    rw [Nat.add_mul, Nat.one_mul]
  have hqmul : 2 * q * roundNat (a * p) q = 2 * (roundNat (a * p) q * q) := by ac_rfl
  have hpmul : 2 * p * roundNat ((roundNat (a * p) q + 1) * q) p =
      2 * (roundNat ((roundNat (a * p) q + 1) * q) p * p) := by ac_rfl
  change a ≤ roundNat ((roundNat (a * p) q + 1) * q) p
  change 2 * ((roundNat (a * p) q + 1) * q) <
    2 * p * roundNat ((roundNat (a * p) q + 1) * q) p + p at h4
  have hgt : 2 * (a * p) < 2 * (roundNat ((roundNat (a * p) q + 1) * q) p * p) + p := by omega
  rcases Nat.lt_or_ge (roundNat ((roundNat (a * p) q + 1) * q) p) a with hlt | hle
  · have hle' : roundNat ((roundNat (a * p) q + 1) * q) p + 1 ≤ a := by omega
    have hprod : (roundNat ((roundNat (a * p) q + 1) * q) p + 1) * p ≤ a * p :=
      Nat.mul_le_mul_right p hle'
    rw [Nat.add_mul, Nat.one_mul] at hprod
    omega
  · exact hle

/-- **`enoughDirect` always reaches at least everything lacking when converted back**, for every
positive exchange ratio `p / q` (including yen, dinars, and rates below 0.001). -/
theorem enoughDirect_reaches (p q a : Nat) (hp : 0 < p) (hq : 0 < q) :
    a ≤ convNat q p (enoughDirect p q a) := by
  unfold enoughDirect
  dsimp only
  split
  · assumption
  · exact convNat_succ_ge_back p q a hp hq

/-- **Whenever `enoughDirect` steps up above the direct conversion, one unit less falls short.** -/
theorem enoughDirect_minimal_step (p q a : Nat) (hshort : convNat q p (convNat p q a) < a) :
    enoughDirect p q a = convNat p q a + 1 ∧
    convNat q p (enoughDirect p q a - 1) < a := by
  unfold enoughDirect
  dsimp only
  have hnot : ¬(a ≤ convNat q p (convNat p q a)) := by omega
  rw [ite_eq_right hnot]
  exact ⟨rfl, by simpa using hshort⟩

/-- Exact doubling + bisection loop of `(*book).enough` (`internal/kernel/allocation/book.go:221`). -/
def enoughBisect (p q a : Nat) : Nat → Nat → Nat → Nat
  | 0, _, high => high
  | fuel + 1, low, high =>
    if high ≤ low + 1 then high
    else
      let mid := low + (high - low) / 2
      if a ≤ convNat q p mid then enoughBisect p q a fuel low mid
      else enoughBisect p q a fuel mid high

def enoughDouble (p q a : Nat) : Nat → Nat → Nat → Nat → Nat × Nat
  | 0, low, high, _ => (low, high)
  | fuel + 1, low, high, step =>
    if a ≤ convNat q p high then (low, high)
    else enoughDouble p q a fuel high (high + step) (2 * step)

def enoughSearch (p q a : Nat) : Nat :=
  let about := convNat p q a
  let (low, high) := enoughDouble p q a 64 (about - 1) about 1
  enoughBisect p q a 64 low high

/-- **The doubling + bisection search in `book.enough` always matches `enoughDirect` exactly.** -/
theorem enoughSearch_eq_enoughDirect (p q a : Nat) (hp : 0 < p) (hq : 0 < q) :
    enoughSearch p q a = enoughDirect p q a := by
  unfold enoughSearch enoughDirect
  dsimp only
  by_cases hok : a ≤ convNat q p (convNat p q a)
  · simp only [enoughDouble, hok, ↓reduceIte]
    unfold enoughBisect
    have hle : convNat p q a ≤ convNat p q a - 1 + 1 := by omega
    rw [ite_eq_left hle]
  · have hsucc := convNat_succ_ge_back p q a hp hq
    simp only [enoughDouble, hok, ↓reduceIte, hsucc]
    unfold enoughBisect
    have hle : convNat p q a + 1 ≤ convNat p q a + 1 := Nat.le_refl _
    rw [ite_eq_left hle]

/-- Exact model of `arrives` in `(*book).give` (`internal/kernel/allocation/plan.go:274`):
converts `amount` from source currency to place currency (`q / p`) and caps at `lacks`. -/
def giveArrives (p q lacks enough amount : Nat) : Nat :=
  let arrives := convNat q p amount
  if enough ≤ amount ∨ lacks < arrives then lacks else arrives

/-- **`give` never reports more arriving than is lacking, and giving `enough` always arrives as
the full lacking amount without inventing money.** -/
theorem giveArrives_bounds (p q lacks amount : Nat) (hp : 0 < p) (hq : 0 < q) :
    giveArrives p q lacks (enoughDirect p q lacks) amount ≤ lacks ∧
    (enoughDirect p q lacks ≤ amount →
      giveArrives p q lacks (enoughDirect p q lacks) amount = lacks ∧
      lacks ≤ convNat q p amount) := by
  unfold giveArrives
  dsimp only
  constructor
  · split <;> omega
  · intro hge
    have hor : enoughDirect p q lacks ≤ amount ∨ lacks < convNat q p amount := Or.inl hge
    rw [ite_eq_left hor]
    exact ⟨rfl, Nat.le_trans (enoughDirect_reaches p q lacks hp hq) (convNat_mono q p hge)⟩

/-- Exact model of `score` (`internal/kernel/allocation/places.go:296`):
weighted average of points, rounded half up. -/
def scoreLines (lines : List (Nat × Nat)) : Nat :=
  let sum := (lines.map fun l => l.1 * l.2).sum
  let weight := (lines.map Prod.snd).sum
  (2 * sum + weight) / (2 * weight)

/-- **When every line has 0..100 points and total weight is positive, `score` lies in 0..100.** -/
theorem scoreLines_le_100 (lines : List (Nat × Nat))
    (hw : 0 < (lines.map Prod.snd).sum)
    (hpts : ∀ l ∈ lines, l.1 ≤ 100) :
    scoreLines lines ≤ 100 := by
  have hsum : ∀ ls : List (Nat × Nat), (∀ l ∈ ls, l.1 ≤ 100) →
      (ls.map fun l => l.1 * l.2).sum ≤ 100 * (ls.map Prod.snd).sum := by
    intro ls
    induction ls with
    | nil => intro _; simp
    | cons l rest ih =>
      intro hp
      simp only [List.map_cons, List.sum_cons]
      have hl : l.1 ≤ 100 := hp l List.mem_cons_self
      have hr := ih (fun x hx => hp x (List.mem_cons_of_mem l hx))
      have hm : l.1 * l.2 ≤ 100 * l.2 := Nat.mul_le_mul_right l.2 hl
      rw [Nat.mul_add]
      omega
  have hsum' := hsum lines hpts
  unfold scoreLines
  dsimp only
  have hpos : 0 < 2 * (lines.map Prod.snd).sum := by omega
  have hle : 2 * (lines.map fun l => l.1 * l.2).sum + (lines.map Prod.snd).sum <
      101 * (2 * (lines.map Prod.snd).sum) := by omega
  have hdiv : (2 * (lines.map fun l => l.1 * l.2).sum + (lines.map Prod.snd).sum) /
      (2 * (lines.map Prod.snd).sum) < 101 := (Nat.div_lt_iff_lt_mul hpos).mpr hle
  omega

/-- One place in `kernel/allocation.divide` (`internal/kernel/allocation/places.go:381`). -/
structure AllocPlace where
  first : Nat
  most : Nat
  score : Nat
  rank : Nat
  fixed : Option Nat
  deriving DecidableEq, Repr

/-- Insertion sort by key (stable: preserves order on equal keys, matching `slices.SortStableFunc`). -/
def insertByKey {α : Type} (key : α → Nat) (x : α) : List α → List α
  | [] => [x]
  | y :: ys => if key x ≤ key y then x :: y :: ys else y :: insertByKey key x ys

def stableSortByKey {α : Type} (key : α → Nat) : List α → List α
  | [] => []
  | x :: xs => insertByKey key x (stableSortByKey key xs)

private theorem insertByKey_perm {α : Type} (key : α → Nat) (x : α) (xs : List α) :
    List.Perm (insertByKey key x xs) (x :: xs) := by
  induction xs with
  | nil => exact List.Perm.refl _
  | cons y ys ih =>
    unfold insertByKey
    split
    · exact List.Perm.refl _
    · exact List.Perm.trans (List.Perm.cons y ih) (List.Perm.swap x y ys)

theorem stableSortByKey_perm {α : Type} (key : α → Nat) (xs : List α) :
    List.Perm (stableSortByKey key xs) xs := by
  induction xs with
  | nil => exact List.Perm.refl _
  | cons x xs ih =>
    unfold stableSortByKey
    exact List.Perm.trans (insertByKey_perm key x _) (List.Perm.cons x ih)

/-- Indexed place entry for `byRank`: `(originalIndex, rank, room)`. -/
abbrev RankedSlot := Nat × Nat × Nat

/-- Lookup the assigned amount for original index `i` from `(index, got)` pairs. -/
def lookupIdx (pairs : List (Nat × Nat)) (i : Nat) : Nat :=
  match pairs.find? (fun p => p.1 == i) with
  | some p => p.2
  | none => 0

/-- Exact model of `byRank` (`internal/kernel/allocation/places.go:361`):
orders places stably by `rank`, gives each in rank order up to its `room`, and scatters back to
the original slice order. -/
def byRankPairs (amount : Nat) (places : List AllocPlace) (room : List Nat) : List (Nat × Nat) :=
  let indexed := (List.range places.length).map fun i =>
    (i, (places[i]?.map AllocPlace.rank).getD 0, room[i]?.getD 0)
  let sorted := stableSortByKey (fun s => s.2.1) indexed
  let rankedRoom := sorted.map (fun s => s.2.2)
  let parts := AllocationShare.inOrder amount rankedRoom
  (sorted.map Prod.fst).zip parts

def byRankModel (amount : Nat) (places : List AllocPlace) (room : List Nat) : List Nat :=
  let pairs := byRankPairs amount places room
  (List.range places.length).map (lookupIdx pairs)

private theorem inOrder_length (amount : Nat) (most : List Nat) :
    (AllocationShare.inOrder amount most).length = most.length := by
  induction most generalizing amount with
  | nil => rfl
  | cons m rest ih => simp [AllocationShare.inOrder, ih]

private theorem inOrder_le_each (amount : Nat) (most : List Nat) :
    ∀ (i m x : Nat), most[i]? = some m → (AllocationShare.inOrder amount most)[i]? = some x → x ≤ m := by
  induction most generalizing amount with
  | nil => intro _ _ _ h; simp at h
  | cons m rest ih =>
    intro i m' x hm hx
    cases i with
    | zero =>
      simp only [AllocationShare.inOrder, List.getElem?_cons_zero, Option.some.injEq] at hm hx
      subst hm hx
      exact Nat.min_le_right _ _
    | succ j =>
      simp only [AllocationShare.inOrder, List.getElem?_cons_succ] at hm hx
      exact ih (amount - min amount m) j m' x hm hx

private theorem inOrder_full_when_left (amount : Nat) (most : List Nat) :
    (AllocationShare.inOrder amount most).sum < amount →
      ∀ (i m x : Nat), most[i]? = some m → (AllocationShare.inOrder amount most)[i]? = some x → x = m := by
  induction most generalizing amount with
  | nil => intro _ _ _ _ h; simp at h
  | cons m rest ih =>
    intro hlt i m' x hm hx
    have htot := AllocationShare.inOrder_total amount (m :: rest)
    rw [htot] at hlt
    have hmle : m ≤ amount := by simp only [List.sum_cons] at hlt; omega
    have hrestLt : (AllocationShare.inOrder (amount - m) rest).sum < amount - m := by
      rw [AllocationShare.inOrder_total]
      simp only [List.sum_cons] at hlt
      omega
    cases i with
    | zero =>
      simp only [AllocationShare.inOrder, List.getElem?_cons_zero, Option.some.injEq] at hm hx
      subst hm hx
      omega
    | succ j =>
      simp only [AllocationShare.inOrder, List.getElem?_cons_succ, Nat.min_eq_right hmle] at hm hx
      exact ih (amount - m) hrestLt j m' x hm hx

private theorem lookupIdx_of_nodup_mem (pairs : List (Nat × Nat))
    (hnodup : (pairs.map Prod.fst).Nodup) {i v : Nat} (hmem : (i, v) ∈ pairs) :
    lookupIdx pairs i = v := by
  induction pairs with
  | nil => simp at hmem
  | cons p rest ih =>
    simp only [List.map_cons, List.nodup_cons] at hnodup
    unfold lookupIdx
    rcases List.mem_cons.mp hmem with rfl | hrest
    · simp
    · have hne : (p.1 == i) = false := by
        apply beq_false_of_ne
        intro heq
        subst heq
        exact hnodup.1 (List.mem_map.mpr ⟨(p.1, v), hrest, rfl⟩)
      simp only [List.find?_cons, hne]
      exact ih hnodup.2 hrest

private theorem map_lookupIdx_perm_snd (pairs : List (Nat × Nat)) (n : Nat)
    (hperm : List.Perm (pairs.map Prod.fst) (List.range n)) :
    List.Perm ((List.range n).map (lookupIdx pairs)) (pairs.map Prod.snd) := by
  have hnodup : (pairs.map Prod.fst).Nodup := hperm.nodup_iff.mpr List.nodup_range
  have hmap : (pairs.map Prod.fst).map (lookupIdx pairs) = pairs.map Prod.snd := by
    rw [List.map_map]
    apply List.map_congr_left
    intro p hp
    exact lookupIdx_of_nodup_mem pairs hnodup hp
  rw [← hmap]
  exact (hperm.symm).map (lookupIdx pairs)

theorem byRankModel_length (amount : Nat) (places : List AllocPlace) (room : List Nat) :
    (byRankModel amount places room).length = places.length := by
  simp [byRankModel]

private theorem perm_sum_eq {l1 l2 : List Nat} (h : List.Perm l1 l2) : l1.sum = l2.sum := by
  induction h with
  | nil => rfl
  | cons x _ ih => simp only [List.sum_cons, ih]
  | swap x y l => simp only [List.sum_cons]; omega
  | trans _ _ ih1 ih2 => exact Eq.trans ih1 ih2

/-- **`byRank` conserves total, respects every place's room, and leaves money only when every
place is full.** -/
theorem byRankModel_spec (amount : Nat) (places : List AllocPlace) (room : List Nat)
    (hlen : room.length = places.length) :
    let gets := byRankModel amount places room
    gets.length = places.length ∧
    gets.sum = min amount room.sum ∧
    (∀ (i r g : Nat), room[i]? = some r → gets[i]? = some g → g ≤ r) ∧
    (gets.sum < amount → ∀ (i r g : Nat), room[i]? = some r → gets[i]? = some g → g = r) := by
  dsimp only
  let indexed := (List.range places.length).map fun i =>
    (i, (places[i]?.map AllocPlace.rank).getD 0, room[i]?.getD 0)
  let sorted := stableSortByKey (fun s => s.2.1) indexed
  let rankedRoom := sorted.map (fun s => s.2.2)
  let parts := AllocationShare.inOrder amount rankedRoom
  let pairs := (sorted.map Prod.fst).zip parts
  have hpermSorted : List.Perm sorted indexed := stableSortByKey_perm _ indexed
  have hpartsLen : parts.length = sorted.length := by
    simp [parts, rankedRoom, inOrder_length]
  have hpairsFst : pairs.map Prod.fst = sorted.map Prod.fst :=
    List.map_fst_zip (by simp [hpartsLen])
  have hpairsSnd : pairs.map Prod.snd = parts :=
    List.map_snd_zip (by simp [hpartsLen])
  have hidxFst : indexed.map Prod.fst = List.range places.length := by
    simp [indexed, List.map_map, Function.comp_def]
  have hpermFst : List.Perm (pairs.map Prod.fst) (List.range places.length) := by
    rw [hpairsFst, ← hidxFst]
    exact hpermSorted.map Prod.fst
  have hnodupFst : (pairs.map Prod.fst).Nodup := hpermFst.nodup_iff.mpr List.nodup_range
  have hpermGets : List.Perm (byRankModel amount places room) parts := by
    change List.Perm ((List.range places.length).map (lookupIdx pairs)) parts
    rw [← hpairsSnd]
    exact map_lookupIdx_perm_snd pairs places.length hpermFst
  have hidxRoom : indexed.map (fun s => s.2.2) = room := by
    apply List.ext_getElem
    · simp [indexed, hlen]
    · intro i hi1 hi2
      simp only [indexed, List.map_map, Function.comp_def, List.getElem_map, List.getElem_range]
      rw [List.getElem?_eq_getElem hi2]
      rfl
  have hpermRoom : List.Perm rankedRoom room := by
    rw [← hidxRoom]
    exact hpermSorted.map (fun s => s.2.2)
  have hsumEq : (byRankModel amount places room).sum = min amount room.sum := by
    rw [perm_sum_eq hpermGets, AllocationShare.inOrder_total, perm_sum_eq hpermRoom]
  have hslot : ∀ (i r g : Nat), room[i]? = some r → (byRankModel amount places room)[i]? = some g →
      ∃ j : Nat, rankedRoom[j]? = some r ∧ parts[j]? = some g := by
    intro i r g hr hg
    have hi : i < places.length := by
      have := (List.getElem?_eq_some_iff.mp hr).1; omega
    have hgEq : g = lookupIdx pairs i := by
      unfold byRankModel at hg
      rw [List.getElem?_map, List.getElem?_range hi] at hg
      simp only [Option.map_some, Option.some.injEq] at hg
      exact hg.symm
    have hmemIdx : (i, (places[i]?.map AllocPlace.rank).getD 0, r) ∈ indexed := by
      apply List.mem_map.mpr
      exact ⟨i, List.mem_range.mpr hi, by rw [hr]; rfl⟩
    have hmemSorted : (i, (places[i]?.map AllocPlace.rank).getD 0, r) ∈ sorted :=
      hpermSorted.mem_iff.mpr hmemIdx
    obtain ⟨j, hjLt, hjEq⟩ := List.mem_iff_getElem.mp hmemSorted
    have hjParts : j < parts.length := by rw [hpartsLen]; exact hjLt
    have hpairMem : (i, parts[j]) ∈ pairs := by
      apply List.mem_of_getElem? (i := j)
      rw [List.getElem?_zip_eq_some]
      refine ⟨?_, List.getElem?_eq_getElem hjParts⟩
      rw [List.getElem?_map, List.getElem?_eq_getElem hjLt, hjEq]
      rfl
    have hlook : lookupIdx pairs i = parts[j] :=
      lookupIdx_of_nodup_mem pairs hnodupFst hpairMem
    refine ⟨j, ?_, ?_⟩
    · simp only [rankedRoom, List.getElem?_map, List.getElem?_eq_getElem hjLt, hjEq]
      rfl
    · rw [hgEq, hlook, List.getElem?_eq_getElem hjParts]
  refine ⟨byRankModel_length amount places room, hsumEq, ?_, ?_⟩
  · intro i r g hr hg
    obtain ⟨j, hjr, hjg⟩ := hslot i r g hr hg
    exact inOrder_le_each amount rankedRoom j r g hjr hjg
  · intro hlt i r g hr hg
    obtain ⟨j, hjr, hjg⟩ := hslot i r g hr hg
    have hltParts : parts.sum < amount := by rw [← perm_sum_eq hpermGets]; exact hlt
    exact inOrder_full_when_left amount rankedRoom hltParts j r g hjr hjg

/-- Exact model of `divide` (`internal/kernel/allocation/places.go:381`).
Returns `(gets, rest, over)`. -/
def divideModel (amount : Nat) (places : List AllocPlace) (orderSplit : Bool) :
    List Nat × Nat × Nat :=
  let fixedGets := places.map fun c => c.fixed.getD 0
  let fixedSum := fixedGets.sum
  if amount < fixedSum then
    (fixedGets, 0, fixedSum - amount)
  else
    let rest0 := amount - fixedSum
    let firsts := places.map fun c => if c.fixed.isSome then 0 else min c.first c.most
    let room0 := places.map fun c => if c.fixed.isSome then 0 else c.most
    let early := AllocationShare.inOrder rest0 firsts
    let rest1 := rest0 - early.sum
    let room1 := List.zipWith (· - ·) room0 early
    let late :=
      if orderSplit then
        byRankModel rest1 places room1
      else
        AllocationShare.share rest1 (List.zipWith (fun c r => (c.score, r)) places room1)
    let gets := List.zipWith (· + ·) (List.zipWith (· + ·) fixedGets early) late
    let rest2 := rest1 - late.sum
    (gets, rest2, 0)

private theorem sum_zipWith_add (a b : List Nat) (h : a.length = b.length) :
    (List.zipWith (· + ·) a b).sum = a.sum + b.sum := by
  induction a generalizing b with
  | nil => cases b <;> simp_all
  | cons x xs ih =>
    cases b with
    | nil => simp at h
    | cons y ys =>
      simp only [List.length_cons, Nat.succ.injEq] at h
      simp only [List.zipWith_cons_cons, List.sum_cons, ih ys h]
      omega

/-- **In Allocate, the parts and the rest ALWAYS add up** (to `amount` when fixed amounts fit, and
to `amount + over` with `rest = 0` when fixed amounts exceed `amount`). -/
theorem divideModel_conserves (amount : Nat) (places : List AllocPlace) (orderSplit : Bool) :
    let (gets, rest, over) := divideModel amount places orderSplit
    gets.length = places.length ∧
    gets.sum + rest = amount + over ∧
    (over = 0 ∨ rest = 0) := by
  unfold divideModel
  dsimp only
  by_cases hov : amount < (places.map fun c => c.fixed.getD 0).sum
  · rw [ite_eq_left hov]
    dsimp only
    exact ⟨by simp, by omega, Or.inr rfl⟩
  · rw [ite_eq_right hov]
    dsimp only
    generalize hfg : (places.map fun c => c.fixed.getD 0) = fixedGets
    rw [hfg] at hov
    have hfixLen : fixedGets.length = places.length := by rw [← hfg]; simp
    generalize hfi : (places.map fun c => if c.fixed.isSome then 0 else min c.first c.most) = firsts
    have hfirstLen : firsts.length = places.length := by rw [← hfi]; simp
    generalize hr0 : (places.map fun c => if c.fixed.isSome then 0 else c.most) = room0
    have hroom0Len : room0.length = places.length := by rw [← hr0]; simp
    generalize hea : AllocationShare.inOrder (amount - fixedGets.sum) firsts = early
    have hearlyLen : early.length = places.length := by
      rw [← hea, inOrder_length, hfirstLen]
    have hearlySum : early.sum ≤ amount - fixedGets.sum := by
      rw [← hea, AllocationShare.inOrder_total]; exact Nat.min_le_left _ _
    generalize hr1 : List.zipWith (· - ·) room0 early = room1
    have hroom1Len : room1.length = places.length := by
      rw [← hr1]; simp [hroom0Len, hearlyLen]
    have hmidLen : (List.zipWith (· + ·) fixedGets early).length = places.length := by
      simp [hfixLen, hearlyLen]
    cases orderSplit with
    | true =>
      simp only [↓reduceIte]
      obtain ⟨hlateLen, hlateSum, _, _⟩ := byRankModel_spec (amount - fixedGets.sum - early.sum) places room1 hroom1Len
      refine ⟨by simp [hmidLen, hlateLen], ?_, by simp⟩
      rw [sum_zipWith_add _ _ (by omega), sum_zipWith_add _ _ (by omega)]
      have hlateLe : (byRankModel (amount - fixedGets.sum - early.sum) places room1).sum ≤
          amount - fixedGets.sum - early.sum := by
        rw [hlateSum]; exact Nat.min_le_left _ _
      omega
    | false =>
      simp only [Bool.false_eq_true, ↓reduceIte]
      generalize hsp : List.zipWith (fun c r => (c.score, r)) places room1 = sharePlaces
      have hspLen : sharePlaces.length = places.length := by rw [← hsp]; simp [hroom1Len]
      have hlateLen : (AllocationShare.share (amount - fixedGets.sum - early.sum) sharePlaces).length =
          places.length := by
        unfold AllocationShare.share
        rw [AllocationShare.each_length, hspLen]
      have hlateLe : (AllocationShare.share (amount - fixedGets.sum - early.sum) sharePlaces).sum ≤
          amount - fixedGets.sum - early.sum :=
        AllocationShare.each_total _ _ sharePlaces
      refine ⟨by simp [hmidLen, hlateLen], ?_, by simp⟩
      rw [sum_zipWith_add _ _ (by omega), sum_zipWith_add _ _ (by omega)]
      omega

/-- **In Allocate, no non-fixed place EVER gets more than its limit (`most`), fixed places keep
their chosen amounts, and money is left over (`rest > 0`) ONLY when every non-fixed place is
completely full.** -/
theorem divideModel_limits_and_full (amount : Nat) (places : List AllocPlace) (orderSplit : Bool) :
    let (gets, rest, _) := divideModel amount places orderSplit
    (∀ (i : Nat) (c : AllocPlace) (g : Nat), places[i]? = some c → gets[i]? = some g →
      match c.fixed with
      | some chosen => g = chosen
      | none => g ≤ c.most) ∧
    (0 < rest → ∀ (i : Nat) (c : AllocPlace) (g : Nat), places[i]? = some c → gets[i]? = some g →
      c.fixed = none → g = c.most) := by
  unfold divideModel
  dsimp only
  by_cases hov : amount < (places.map fun c => c.fixed.getD 0).sum
  · rw [ite_eq_left hov]
    dsimp only
    refine ⟨?_, fun h => by omega⟩
    intro i c g hc hg
    simp only [List.getElem?_map, hc, Option.map_some, Option.some.injEq] at hg
    subst hg
    cases c.fixed with
    | none => exact Nat.zero_le c.most
    | some chosen => rfl
  · rw [ite_eq_right hov]
    dsimp only
    generalize hfg : (places.map fun c => c.fixed.getD 0) = fixedGets
    generalize hfi : (places.map fun c => if c.fixed.isSome then 0 else min c.first c.most) = firsts
    generalize hr0 : (places.map fun c => if c.fixed.isSome then 0 else c.most) = room0
    generalize hea : AllocationShare.inOrder (amount - fixedGets.sum) firsts = early
    generalize hr1 : List.zipWith (· - ·) room0 early = room1
    have hfirstLen : firsts.length = places.length := by rw [← hfi]; simp
    have hroom0Len : room0.length = places.length := by rw [← hr0]; simp
    have hearlyLen : early.length = places.length := by rw [← hea, inOrder_length, hfirstLen]
    have hroom1Len : room1.length = places.length := by rw [← hr1]; simp [hroom0Len, hearlyLen]
    have slotAt : ∀ (i : Nat) (c : AllocPlace), places[i]? = some c →
        ∃ e r1,
          fixedGets[i]? = some (c.fixed.getD 0) ∧
          early[i]? = some e ∧
          e ≤ (if c.fixed.isSome then 0 else min c.first c.most) ∧
          room1[i]? = some r1 ∧
          r1 = (if c.fixed.isSome then 0 else c.most) - e := by
      intro i c hc
      have hi : i < places.length := (List.getElem?_eq_some_iff.mp hc).1
      have hfixi : fixedGets[i]? = some (c.fixed.getD 0) := by rw [← hfg]; simp [hc]
      have hfi' : firsts[i]? = some (if c.fixed.isSome then 0 else min c.first c.most) := by
        rw [← hfi]; simp [hc]
      have hr0i : room0[i]? = some (if c.fixed.isSome then 0 else c.most) := by
        rw [← hr0]; simp [hc]
      have he : early[i]? = some (early[i]'(by omega)) := List.getElem?_eq_getElem (by omega)
      have hele : early[i]'(by omega) ≤ (if c.fixed.isSome then 0 else min c.first c.most) := by
        have htmp := inOrder_le_each (amount - fixedGets.sum) firsts i _ _ hfi' (by rw [hea]; exact he)
        exact htmp
      refine ⟨early[i]'(by omega), (if c.fixed.isSome then 0 else c.most) - early[i]'(by omega),
        hfixi, he, hele, ?_, rfl⟩
      have hreq : room1[i]? = (List.zipWith (· - ·) room0 early)[i]? := congrArg (·[i]?) hr1.symm
      rw [hreq, List.getElem?_zipWith, hr0i, he]
    cases orderSplit with
    | true =>
      simp only [↓reduceIte]
      obtain ⟨hlateLen, _, hlateLe, hlateFull⟩ :=
        byRankModel_spec (amount - fixedGets.sum - early.sum) places room1 hroom1Len
      refine ⟨?_, ?_⟩
      · intro i c g hc hg
        obtain ⟨e, r1, hfixi, hei, hele, hr1i, hr1eq⟩ := slotAt i c hc
        have hi : i < places.length := (List.getElem?_eq_some_iff.mp hc).1
        have hli : (byRankModel (amount - fixedGets.sum - early.sum) places room1)[i]? =
            some ((byRankModel (amount - fixedGets.sum - early.sum) places room1)[i]'(by omega)) :=
          List.getElem?_eq_getElem (by omega)
        have hge : g = c.fixed.getD 0 + e +
            (byRankModel (amount - fixedGets.sum - early.sum) places room1)[i]'(by omega) := by
          rw [List.getElem?_zipWith, List.getElem?_zipWith, hfixi, hei, hli] at hg
          simp only [Option.some.injEq] at hg
          exact hg.symm
        have hle := hlateLe i r1 _ hr1i hli
        cases hf : c.fixed with
        | some chosen =>
          simp only [hf, Option.isSome_some, Option.getD_some, ↓reduceIte] at hele hr1eq hge
          omega
        | none =>
          simp only [hf, Option.isSome_none, Option.getD_none, Bool.false_eq_true, ↓reduceIte] at hele hr1eq hge
          omega
      · intro hrestPos i c g hc hg hnone
        obtain ⟨e, r1, hfixi, hei, hele, hr1i, hr1eq⟩ := slotAt i c hc
        have hi : i < places.length := (List.getElem?_eq_some_iff.mp hc).1
        have hli : (byRankModel (amount - fixedGets.sum - early.sum) places room1)[i]? =
            some ((byRankModel (amount - fixedGets.sum - early.sum) places room1)[i]'(by omega)) :=
          List.getElem?_eq_getElem (by omega)
        have hge : g = c.fixed.getD 0 + e +
            (byRankModel (amount - fixedGets.sum - early.sum) places room1)[i]'(by omega) := by
          rw [List.getElem?_zipWith, List.getElem?_zipWith, hfixi, hei, hli] at hg
          simp only [Option.some.injEq] at hg
          exact hg.symm
        have hlt : (byRankModel (amount - fixedGets.sum - early.sum) places room1).sum <
            amount - fixedGets.sum - early.sum := by omega
        have heq := hlateFull hlt i r1 _ hr1i hli
        simp only [hnone, Option.isSome_none, Option.getD_none, Bool.false_eq_true, ↓reduceIte] at hele hr1eq hge
        omega
    | false =>
      simp only [Bool.false_eq_true, ↓reduceIte]
      generalize hsp : List.zipWith (fun c r => (c.score, r)) places room1 = sharePlaces
      refine ⟨?_, ?_⟩
      · intro i c g hc hg
        obtain ⟨e, r1, hfixi, hei, hele, hr1i, hr1eq⟩ := slotAt i c hc
        have hspi : sharePlaces[i]? = some (c.score, r1) := by
          have hseq : sharePlaces[i]? = (List.zipWith (fun c r => (c.score, r)) places room1)[i]? :=
            congrArg (·[i]?) hsp.symm
          rw [hseq, List.getElem?_zipWith, hc, hr1i]
        obtain ⟨s, hsi, hsle⟩ :=
          AllocationShare.share_most (amount - fixedGets.sum - early.sum) sharePlaces i (c.score, r1) hspi
        have hge : g = c.fixed.getD 0 + e + s := by
          rw [List.getElem?_zipWith, List.getElem?_zipWith, hfixi, hei, hsi] at hg
          simp only [Option.some.injEq] at hg
          exact hg.symm
        cases hf : c.fixed with
        | some chosen =>
          simp only [hf, Option.isSome_some, Option.getD_some, ↓reduceIte] at hele hr1eq hge
          omega
        | none =>
          simp only [hf, Option.isSome_none, Option.getD_none, Bool.false_eq_true, ↓reduceIte] at hele hr1eq hge
          omega
      · intro hrestPos i c g hc hg hnone
        obtain ⟨e, r1, hfixi, hei, hele, hr1i, hr1eq⟩ := slotAt i c hc
        have hspi : sharePlaces[i]? = some (c.score, r1) := by
          have hseq : sharePlaces[i]? = (List.zipWith (fun c r => (c.score, r)) places room1)[i]? :=
            congrArg (·[i]?) hsp.symm
          rw [hseq, List.getElem?_zipWith, hc, hr1i]
        have hlt : (AllocationShare.share (amount - fixedGets.sum - early.sum) sharePlaces).sum <
            amount - fixedGets.sum - early.sum := by omega
        have hsi :=
          AllocationShare.share_full (amount - fixedGets.sum - early.sum) sharePlaces hlt i (c.score, r1) hspi
        have hge : g = c.fixed.getD 0 + e + r1 := by
          rw [List.getElem?_zipWith, List.getElem?_zipWith, hfixi, hei, hsi] at hg
          simp only [Option.some.injEq] at hg
          exact hg.symm
        simp only [hnone, Option.isSome_none, Option.getD_none, Bool.false_eq_true, ↓reduceIte] at hele hr1eq hge
        omega

/-! ### 3. Planning / Retirement: accumulation, rounding, `minNestEgg`, and `FIRENumber` -/

/-- Nominal balance after `years` of saving (`retirement.Project` / `Retirement.work`).
When `years = 0` (retiring today), returns `start` unchanged. -/
def accumNominal (rNum : Int) (rDen : Nat) (added start : Int) : Nat → Int
  | 0 => start
  | n + 1 => Retirement.save rNum rDen added (accumNominal rNum rDen added start n)

/-- Cumulative nominal growth over `years` of saving. -/
def accumGrowth (rNum : Int) (rDen : Nat) (added start : Int) : Nat → Int
  | 0 => 0
  | n + 1 =>
    let prev := accumNominal rNum rDen added start n
    accumGrowth rNum rDen added start n + (convert rNum rDen prev - prev)

/-- **Accumulation ties out to the cent (`Then.Total = Then.Now + Then.Added + Then.Growth`)**,
including when retiring today (`years = 0`), when inflation exceeds return, or with negative returns. -/
theorem accum_ties_out (rNum : Int) (rDen : Nat) (added start : Int) (years : Nat) :
    accumNominal rNum rDen added start years =
      start + (years : Int) * added + accumGrowth rNum rDen added start years := by
  induction years with
  | zero => simp [accumNominal, accumGrowth]
  | succ n ih =>
    simp only [accumNominal, accumGrowth, Retirement.save]
    push_cast
    rw [Int.add_mul, Int.one_mul]
    omega

/-- **With nothing saved and nothing added, savings remain zero for any return.** -/
theorem accum_nothing_saved (rNum : Int) (rDen : Nat) (hrd : 0 < rDen) (years : Nat) :
    accumNominal rNum rDen 0 0 years = 0 := by
  induction years with
  | zero => rfl
  | succ n ih =>
    simp only [accumNominal, Retirement.save, ih, convert_zero rNum rDen hrd, Int.add_zero]

/-- Exact model of `stepFor` (`internal/kernel/planning/rounded.go:13`). -/
def stepScaleLoop : Nat → Nat → Nat → Nat
  | 0, _, step => step
  | fuel + 1, size, step =>
    if size / step < 10000 then step
    else stepScaleLoop fuel size (step * 10)

def stepForNat (amount : Int) (unit : Nat) : Nat :=
  let size := (amount / (unit : Int)).natAbs
  let base := if 100000 ≤ size then 1000 else if 1000 ≤ size then 100 else 1
  stepScaleLoop 20 size base * unit

private theorem stepScaleLoop_pos (fuel size step : Nat) (hs : 0 < step) :
    0 < stepScaleLoop fuel size step := by
  induction fuel generalizing step with
  | zero => exact hs
  | succ n ih =>
    unfold stepScaleLoop
    split
    · exact hs
    · exact ih (step * 10) (by omega)

/-- **`stepFor` is always positive** whenever the currency's major unit is positive (0, 2, or 3
decimals), for every amount including zero and negatives. -/
theorem stepForNat_pos (amount : Int) (unit : Nat) (hu : 0 < unit) :
    0 < stepForNat amount unit := by
  unfold stepForNat
  apply Nat.mul_pos _ hu
  apply stepScaleLoop_pos
  split
  · omega
  · split <;> omega

/-- Exact model of `toStep` with half-away-from-zero rounding (`internal/kernel/planning/rounded.go:36`). -/
def toStepHalf (amount : Int) (step : Nat) : Int :=
  round amount step * (step : Int)

/-- **`toStepHalf` is always an exact multiple of `step`.** -/
theorem toStepHalf_dvd (amount : Int) (step : Nat) :
    (step : Int) ∣ toStepHalf amount step :=
  ⟨round amount step, by unfold toStepHalf; rw [Int.mul_comm]⟩

/-- Rounded parts of `Then` (`internal/kernel/planning/rounded.go:92`). -/
structure RoundedThen where
  total : Int
  now : Int
  added : Int
  growth : Int
  deriving DecidableEq, Repr

/-- Exact model of `(*Then).round` (`internal/kernel/planning/rounded.go:92`). -/
def roundThen (total now added : Int) (step : Nat) : RoundedThen :=
  let exact := total - now - added
  let rTotal := toStepHalf total step
  let rNow := toStepHalf now step
  let rAdded := toStepHalf added step
  let rest := rTotal - rNow
  let rGrowth := rest - rAdded
  if exact = 0 ∨ (0 < exact ∧ rGrowth < 0) ∨ (exact < 0 ∧ 0 < rGrowth) then
    ⟨rTotal, rNow, rest, 0⟩
  else
    ⟨rTotal, rNow, rAdded, rGrowth⟩

/-- **Rounding `Then` always preserves `Now + Added + Growth = Total`, never invents growth when
exact growth is zero, and never flips a gain into a loss or a loss into a gain.** -/
theorem roundThen_ties_out_and_keeps_sign (total now added : Int) (step : Nat) :
    let t := roundThen total now added step
    let exact := total - now - added
    t.now + t.added + t.growth = t.total ∧
    (exact = 0 → t.growth = 0) ∧
    (0 < exact → 0 ≤ t.growth) ∧
    (exact < 0 → t.growth ≤ 0) := by
  unfold roundThen
  dsimp only
  split
  · rename_i h
    dsimp only
    exact ⟨by omega, fun _ => rfl, fun _ => Int.le_refl 0, fun _ => Int.le_refl 0⟩
  · rename_i h
    dsimp only
    refine ⟨by omega, ?_, ?_, ?_⟩ <;> intro hc <;> omega

/-! ### Exact minimum retirement nest egg (`minNestEgg`) vs 4% SWR (`FIRENumber`) -/

/-- Exact inverse of one year's non-negative growth `roundNat (x * rNum) rDen`: the smallest
non-negative integer `x` whose grown balance is at least `req`. -/
def invGrowNat (rNum rDen req : Nat) : Nat :=
  if req = 0 then 0
  else (2 * rDen * req - rDen + 2 * rNum - 1) / (2 * rNum)

/-- **Characterization of `invGrowNat`**: for any positive return factor `rNum / rDen` and target
`req`, `invGrowNat rNum rDen req` is the exact threshold where `roundNat (x * rNum) rDen ≥ req`. -/
theorem invGrowNat_iff (rNum rDen req x : Nat) (hn : 0 < rNum) (hd : 0 < rDen) :
    req ≤ roundNat (x * rNum) rDen ↔ invGrowNat rNum rDen req ≤ x := by
  unfold invGrowNat
  by_cases hz : req = 0
  · subst hz
    simp
  · rw [ite_eq_right hz]
    have hdiv : (2 * rDen * req - rDen + 2 * rNum - 1) / (2 * rNum) ≤ x ↔
        2 * rDen * req - rDen ≤ 2 * rNum * x := by
      have hpos : 0 < 2 * rNum := by omega
      have hiff := Nat.div_le_iff_le_mul_add_pred hpos (a := 2 * rDen * req - rDen + 2 * rNum - 1) (c := x)
      have hsub : rDen ≤ 2 * rDen * req := by
        have h1 : 1 ≤ req := by omega
        have h2 : rDen * 1 ≤ rDen * req := Nat.mul_le_mul_left rDen h1
        have h3 : 2 * rDen * req = 2 * (rDen * req) := by ac_rfl
        omega
      omega
    rw [hdiv]
    unfold roundNat
    have hpos : 0 < 2 * rDen := by omega
    rw [Nat.le_div_iff_mul_le hpos]
    have hmul1 : req * (2 * rDen) = 2 * rDen * req := by ac_rfl
    have hmul2 : 2 * rNum * x = 2 * (x * rNum) := by ac_rfl
    have hsub : rDen ≤ 2 * rDen * req := by
      have h1 : 1 ≤ req := by omega
      have h2 : rDen * 1 ≤ rDen * req := Nat.mul_le_mul_left rDen h1
      have h3 : 2 * rDen * req = 2 * (rDen * req) := by ac_rfl
      omega
    omega

/-- The exact smallest starting balance (in the money of the day retirement begins) that pays every
year in `wants` in full under annual growth factor `rNum / rDen` (rounded half away from zero each
year, matching `retirement.RunDrawdown`). Works for any schedule: constant, inflation > return,
retiring today, or a pension that lowers withdrawals starting at a later year. -/
def minNestEgg (rNum rDen : Nat) : List Nat → Nat
  | [] => 0
  | w :: later => w + invGrowNat rNum rDen (minNestEgg rNum rDen later)

private theorem convert_nat_eq_roundNat (rNum rDen x : Nat) :
    convert (rNum : Int) rDen (x : Int) = (roundNat (x * rNum) rDen : Int) := by
  unfold convert round
  have hnonneg : ¬((x : Int) * (rNum : Int) < 0) := by
    have : 0 ≤ (x : Int) * (rNum : Int) := Int.mul_nonneg (Int.natCast_nonneg x) (Int.natCast_nonneg rNum)
    omega
  rw [ite_eq_right hnonneg]
  have habs : ((x : Int) * (rNum : Int)).natAbs = x * rNum := by
    rw [← Int.natCast_mul, Int.natAbs_natCast]
  rw [habs]

/-- **The exact threshold theorem for retirement drawdown**: for ALL positive return factors
`rNum / rDen` and ALL withdrawal schedules `wants` (including inflation above return, retiring
today, zero return, and schedules with a pension starting in a later year), a starting balance
`b` covers every year in `wants` IF AND ONLY IF `minNestEgg rNum rDen wants ≤ b`. -/
theorem spend_covers_all_iff (rNum rDen : Nat) (hn : 0 < rNum) (hd : 0 < rDen) (wants : List Nat) :
    ∀ b : Nat,
      (Retirement.spend (convert (rNum : Int) rDen) (b : Int) (wants.map Int.ofNat)).years =
        wants.length ↔ minNestEgg rNum rDen wants ≤ b := by
  induction wants with
  | nil =>
    intro b
    simp [Retirement.spend, minNestEgg]
  | cons w later ih =>
    intro b
    simp only [List.map_cons, List.length_cons, Retirement.spend, minNestEgg]
    have hofNat : Int.ofNat w = (w : Int) := rfl
    rw [hofNat]
    by_cases hlt : (b : Int) < (w : Int)
    · rw [ite_eq_left hlt]
      simp only [Nat.zero_ne_add_one, false_iff]
      omega
    · rw [ite_eq_right hlt]
      dsimp only
      have hwle : w ≤ b := by omega
      have hsub : (b : Int) - (w : Int) = ((b - w : Nat) : Int) := by omega
      rw [hsub, convert_nat_eq_roundNat]
      have hrec := ih (roundNat ((b - w) * rNum) rDen)
      have hiff := invGrowNat_iff rNum rDen (minNestEgg rNum rDen later) (b - w) hn hd
      constructor
      · intro heq
        have h1 : (Retirement.spend (convert (rNum : Int) rDen)
            (roundNat ((b - w) * rNum) rDen : Int) (later.map Int.ofNat)).years = later.length := by
          omega
        have h2 := hiff.mp (hrec.mp h1)
        omega
      · intro hge
        have h2 : minNestEgg rNum rDen later ≤ roundNat ((b - w) * rNum) rDen :=
          hiff.mpr (by omega)
        have h1 := hrec.mpr h2
        omega

/-- **`minNestEgg` is the smallest amount that lasts to the end, and one unit less does not.** -/
theorem minNestEgg_least (rNum rDen : Nat) (hn : 0 < rNum) (hd : 0 < rDen) (wants : List Nat) :
    (Retirement.spend (convert (rNum : Int) rDen) (minNestEgg rNum rDen wants : Int)
        (wants.map Int.ofNat)).years = wants.length ∧
    (∀ b : Nat, b < minNestEgg rNum rDen wants →
      (Retirement.spend (convert (rNum : Int) rDen) (b : Int)
        (wants.map Int.ofNat)).years < wants.length) := by
  refine ⟨(spend_covers_all_iff rNum rDen hn hd wants _).mpr (Nat.le_refl _), fun b hlt => ?_⟩
  have hle := Retirement.spend_years_le (convert (rNum : Int) rDen) (wants.map Int.ofNat) (b : Int)
  rw [List.length_map] at hle
  have hne : (Retirement.spend (convert (rNum : Int) rDen) (b : Int) (wants.map Int.ofNat)).years ≠
      wants.length := by
    intro heq
    have := (spend_covers_all_iff rNum rDen hn hd wants b).mp heq
    omega
  omega

/-- Inflation-indexed spending schedule in `Nat` matching `retirement.RunDrawdown`. -/
def wantsNat (iNum iDen today until' horizon : Nat) : List Nat :=
  (List.range horizon).map fun i => roundNat (today * iNum ^ (until' + i)) (iDen ^ (until' + i))

theorem wantsNat_map_ofNat (iNum iDen today until' horizon : Nat) :
    (wantsNat iNum iDen today until' horizon).map Int.ofNat =
      Retirement.wants iNum iDen (today : Int) until' horizon := by
  unfold wantsNat Retirement.wants Retirement.inYear
  rw [List.map_map]
  apply List.map_congr_left
  intro i _
  exact (convert_nat_eq_roundNat (iNum ^ (until' + i)) (iDen ^ (until' + i)) today).symm

/-- **Exact `FIRENumber` at 4% SWR (`retirement.FIRENumber(spent, 4.0)`)** = `25 * spent`. -/
def fireNumber4 (spent : Nat) : Nat := spent * 25

/-- **Why branch (b) exists (inflation above return)**: at 2% return and 5% inflation, $40,000/yr
spending, retiring today (`until = 0`), horizon 40 years, the 4% SWR rule (`FIRENumber` = $1,000,000)
runs out after 19 years, whereas `minNestEgg` ($2,976,147.05) lasts all 40 years and one cent less
runs out at 39. -/
theorem fireNumber_fails_inflation_above_return :
    let w := wantsNat 105 100 4000000 0 40
    let egg := minNestEgg 102 100 w
    (Retirement.spend (convert 102 100) (fireNumber4 4000000 : Int) (w.map Int.ofNat)).years = 19 ∧
    fireNumber4 4000000 < egg ∧
    (Retirement.spend (convert 102 100) (egg : Int) (w.map Int.ofNat)).years = 40 ∧
    (Retirement.spend (convert 102 100) ((egg - 1 : Nat) : Int) (w.map Int.ofNat)).years = 39 := by
  decide

/-- **Why branch (b) exists (0% return, 0% inflation)**: at 0% return and 0% inflation, $40,000/yr
spending, horizon 40 years, `FIRENumber` ($1,000,000) lasts only 25 years, whereas `minNestEgg` is
$1,600,000 (40 × $40,000). -/
theorem fireNumber_fails_zero_return :
    let w := wantsNat 100 100 4000000 0 40
    let egg := minNestEgg 100 100 w
    (Retirement.spend (convert 100 100) (fireNumber4 4000000 : Int) (w.map Int.ofNat)).years = 25 ∧
    egg = 160000000 ∧
    (Retirement.spend (convert 100 100) (egg : Int) (w.map Int.ofNat)).years = 40 ∧
    (Retirement.spend (convert 100 100) ((egg - 1 : Nat) : Int) (w.map Int.ofNat)).years = 39 := by
  decide

/-- Exact model of `path.inTodayUp`: converts a nominal balance `years` ahead into today's money
rounded UP (`money.RoundCeiling`), so that holding the result today covers `nominal`. -/
def inTodayUpNat (iNum iDen nominal years : Nat) : Nat :=
  if years = 0 then nominal
  else (nominal * iDen ^ years + iNum ^ years - 1) / iNum ^ years

/-- **Rounding up into today's money always covers the nominal amount after `years` of inflation.** -/
theorem inTodayUpNat_covers (iNum iDen nominal years : Nat) (hn : 0 < iNum) (hd : 0 < iDen) :
    nominal ≤ convNat (iNum ^ years) (iDen ^ years) (inTodayUpNat iNum iDen nominal years) := by
  unfold inTodayUpNat
  by_cases hz : years = 0
  · subst hz
    simp only [↓reduceIte, Nat.pow_zero]
    rw [convNat_same 1 nominal (by decide)]
    exact Nat.le_refl nominal
  · rw [ite_eq_right hz]
    have hpi : 0 < iNum ^ years := Nat.pow_pos hn
    have hpd : 0 < iDen ^ years := Nat.pow_pos hd
    have hceil : nominal * iDen ^ years ≤
        ((nominal * iDen ^ years + iNum ^ years - 1) / iNum ^ years) * iNum ^ years := by
      have hdm := Nat.div_add_mod (nominal * iDen ^ years + iNum ^ years - 1) (iNum ^ years)
      have hml := Nat.mod_lt (nominal * iDen ^ years + iNum ^ years - 1) hpi
      rw [Nat.mul_comm] at hdm
      omega
    obtain ⟨_, h2⟩ := roundNat_bounds
      (((nominal * iDen ^ years + iNum ^ years - 1) / iNum ^ years) * iNum ^ years) (iDen ^ years) hpd
    unfold convNat
    have hqmul : 2 * iDen ^ years * roundNat
        (((nominal * iDen ^ years + iNum ^ years - 1) / iNum ^ years) * iNum ^ years) (iDen ^ years) =
        2 * (roundNat (((nominal * iDen ^ years + iNum ^ years - 1) / iNum ^ years) * iNum ^ years)
          (iDen ^ years) * iDen ^ years) := by ac_rfl
    rcases Nat.lt_or_ge (roundNat (((nominal * iDen ^ years + iNum ^ years - 1) / iNum ^ years) * iNum ^ years) (iDen ^ years)) nominal with hlt | hge
    · have hle1 : roundNat (((nominal * iDen ^ years + iNum ^ years - 1) / iNum ^ years) * iNum ^ years) (iDen ^ years) + 1 ≤ nominal := by omega
      have hprod := Nat.mul_le_mul_right (iDen ^ years) hle1
      rw [Nat.add_mul, Nat.one_mul] at hprod
      omega
    · exact hge

/-- Exact model of `Retirement.needed` (`internal/kernel/planning/retirement.go`):
the larger of (a) `FIRENumber(spent, 4%)` and (b) `minNestEgg` for `horizon` years starting today.
Returns `(target, decidedByHorizon)`. -/
def neededTarget (rNum rDen iNum iDen spent horizon : Nat) : Nat × Bool :=
  if spent = 0 then (0, false)
  else
    let fire := fireNumber4 spent
    let lasts := minNestEgg rNum rDen (wantsNat iNum iDen spent 0 horizon)
    if fire < lasts then (lasts, true) else (fire, false)

/-- **Having `neededTarget` today always lasts all `horizon` years.** -/
theorem neededTarget_lasts_today (rNum rDen iNum iDen spent horizon : Nat)
    (hrn : 0 < rNum) (hrd : 0 < rDen) :
    let w := wantsNat iNum iDen spent 0 horizon
    (Retirement.spend (convert (rNum : Int) rDen) ((neededTarget rNum rDen iNum iDen spent horizon).1 : Int)
      (w.map Int.ofNat)).years = horizon := by
  dsimp only
  have hwlen : (wantsNat iNum iDen spent 0 horizon).length = horizon := by simp [wantsNat]
  have hge : minNestEgg rNum rDen (wantsNat iNum iDen spent 0 horizon) ≤
      (neededTarget rNum rDen iNum iDen spent horizon).1 := by
    unfold neededTarget
    by_cases hz : spent = 0
    · subst hz
      simp only [↓reduceIte]
      have hzero : ∀ l : List Nat, (∀ x ∈ l, x = 0) → minNestEgg rNum rDen l = 0 := by
        intro l
        induction l with
        | nil => intro _; rfl
        | cons a rest ih =>
          intro hall
          have ha : a = 0 := hall a List.mem_cons_self
          have hr := ih (fun x hx => hall x (List.mem_cons_of_mem a hx))
          simp [minNestEgg, ha, hr, invGrowNat]
      have hwz : ∀ x ∈ wantsNat iNum iDen 0 0 horizon, x = 0 := by
        intro x hx
        unfold wantsNat at hx
        obtain ⟨i, _, rfl⟩ := List.mem_map.mp hx
        simp only [Nat.zero_mul]
        unfold roundNat
        by_cases hp : iDen ^ (0 + i) = 0
        · rw [hp]
        · exact Nat.div_eq_of_lt (by omega)
      rw [hzero _ hwz]
      exact Nat.le_refl 0
    · rw [ite_eq_right hz]
      dsimp only
      split <;> omega
  have hok := (spend_covers_all_iff rNum rDen hrn hrd (wantsNat iNum iDen spent 0 horizon) _).mpr hge
  rwa [hwlen] at hok

/-- Exact model of `retirement.YearsToLast`: searches `year = start .. start + fuel - 1` for the
earliest year where `accumNominal` reaches BOTH `inYear target year` AND `minNestEgg` for `horizon`
years starting at `year`. -/
def yearsToLastLoop (rNum rDen iNum iDen spent horizon target : Nat) (added now : Int) :
    Nat → Nat → Option Nat
  | 0, _ => none
  | fuel + 1, y =>
    let bal := accumNominal (rNum : Int) rDen added now y
    let targ := Retirement.inYear iNum iDen (target : Int) y
    let egg := minNestEgg rNum rDen (wantsNat iNum iDen spent y horizon)
    if targ ≤ bal ∧ (egg : Int) ≤ bal then some y
    else yearsToLastLoop rNum rDen iNum iDen spent horizon target added now fuel (y + 1)

def yearsToLast (rNum rDen iNum iDen spent horizon target : Nat) (added now : Int) : Option Nat :=
  yearsToLastLoop rNum rDen iNum iDen spent horizon target added now 121 0

private theorem accumNominal_nonneg (rNum rDen : Nat) (added now : Int)
    (ha : 0 ≤ added) (hn : 0 ≤ now) (y : Nat) :
    0 ≤ accumNominal (rNum : Int) rDen added now y := by
  induction y with
  | zero => exact hn
  | succ k ih =>
    simp only [accumNominal, Retirement.save]
    have hbal : accumNominal (rNum : Int) rDen added now k =
        ((accumNominal (rNum : Int) rDen added now k).toNat : Int) := by omega
    rw [hbal, convert_nat_eq_roundNat]
    omega

/-- **Stopping in the year returned by `yearsToLast` ALWAYS reaches `target` in that year's money
AND lasts all `horizon` years (`State == RetirementLasts`), and no earlier year satisfies both.** -/
theorem yearsToLastLoop_sound (rNum rDen iNum iDen spent horizon target : Nat) (added now : Int)
    (hrn : 0 < rNum) (hrd : 0 < rDen) (hadded : 0 ≤ added) (hnow : 0 ≤ now) (fuel : Nat) :
    ∀ start k,
      yearsToLastLoop rNum rDen iNum iDen spent horizon target added now fuel start = some k →
      start ≤ k ∧ k < start + fuel ∧
      Retirement.inYear iNum iDen (target : Int) k ≤ accumNominal (rNum : Int) rDen added now k ∧
      (Retirement.spend (convert (rNum : Int) rDen)
        (max (accumNominal (rNum : Int) rDen added now k) 0)
        ((wantsNat iNum iDen spent k horizon).map Int.ofNat)).years = horizon ∧
      (∀ j, start ≤ j → j < k →
        accumNominal (rNum : Int) rDen added now j < Retirement.inYear iNum iDen (target : Int) j ∨
        (Retirement.spend (convert (rNum : Int) rDen)
          (max (accumNominal (rNum : Int) rDen added now j) 0)
          ((wantsNat iNum iDen spent j horizon).map Int.ofNat)).years < horizon) := by
  induction fuel with
  | zero =>
    intro start k h
    simp [yearsToLastLoop] at h
  | succ n ih =>
    intro start k h
    unfold yearsToLastLoop at h
    dsimp only at h
    split at h
    · rename_i hok
      simp only [Option.some.injEq] at h
      subst h
      have hnonneg : 0 ≤ accumNominal (rNum : Int) rDen added now start :=
        accumNominal_nonneg rNum rDen added now hadded hnow start
      have hmax : max (accumNominal (rNum : Int) rDen added now start) 0 =
          ((accumNominal (rNum : Int) rDen added now start).toNat : Int) := by omega
      have hwlen : (wantsNat iNum iDen spent start horizon).length = horizon := by simp [wantsNat]
      have hlast : (Retirement.spend (convert (rNum : Int) rDen)
          (max (accumNominal (rNum : Int) rDen added now start) 0)
          ((wantsNat iNum iDen spent start horizon).map Int.ofNat)).years = horizon := by
        rw [hmax]
        have hgeEgg : minNestEgg rNum rDen (wantsNat iNum iDen spent start horizon) ≤
            (accumNominal (rNum : Int) rDen added now start).toNat := by
          have := hok.2
          omega
        have hok2 := (spend_covers_all_iff rNum rDen hrn hrd
          (wantsNat iNum iDen spent start horizon)
          (accumNominal (rNum : Int) rDen added now start).toNat).mpr hgeEgg
        rwa [hwlen] at hok2
      exact ⟨Nat.le_refl start, by omega, hok.1, hlast, fun j h1 h2 => by omega⟩
    · rename_i hno
      obtain ⟨hge, hlt, htarg, hlast, hearlier⟩ := ih (start + 1) k h
      refine ⟨by omega, by omega, htarg, hlast, fun j h1 h2 => ?_⟩
      by_cases hj : j = start
      · subst hj
        rcases Decidable.em (Retirement.inYear iNum iDen (target : Int) j ≤
            accumNominal (rNum : Int) rDen added now j) with hok1 | hfail1
        · right
          have hnonneg : 0 ≤ accumNominal (rNum : Int) rDen added now j :=
            accumNominal_nonneg rNum rDen added now hadded hnow j
          have hshort : accumNominal (rNum : Int) rDen added now j <
              (minNestEgg rNum rDen (wantsNat iNum iDen spent j horizon) : Int) := by omega
          have hmax : max (accumNominal (rNum : Int) rDen added now j) 0 =
              ((accumNominal (rNum : Int) rDen added now j).toNat : Int) := by omega
          have hwlen : (wantsNat iNum iDen spent j horizon).length = horizon := by simp [wantsNat]
          have hltNat : (accumNominal (rNum : Int) rDen added now j).toNat <
              minNestEgg rNum rDen (wantsNat iNum iDen spent j horizon) := by omega
          rw [hmax]
          have hless := (minNestEgg_least rNum rDen hrn hrd (wantsNat iNum iDen spent j horizon)).2 _ hltNat
          rwa [hwlen] at hless
        · left; omega
      · exact hearlier j (by omega) h2

/-- **When `yearsToLast` returns `none`, no year in `0..120` both reaches `target` and lasts all
`horizon` years.** -/
theorem yearsToLastLoop_none (rNum rDen iNum iDen spent horizon target : Nat) (added now : Int)
    (hrn : 0 < rNum) (hrd : 0 < rDen) (hadded : 0 ≤ added) (hnow : 0 ≤ now) (fuel : Nat) :
    ∀ start,
      yearsToLastLoop rNum rDen iNum iDen spent horizon target added now fuel start = none →
      ∀ j, start ≤ j → j < start + fuel →
        accumNominal (rNum : Int) rDen added now j < Retirement.inYear iNum iDen (target : Int) j ∨
        (Retirement.spend (convert (rNum : Int) rDen)
          (max (accumNominal (rNum : Int) rDen added now j) 0)
          ((wantsNat iNum iDen spent j horizon).map Int.ofNat)).years < horizon := by
  induction fuel with
  | zero => intro _ _ j h1 h2; omega
  | succ n ih =>
    intro start h j h1 h2
    unfold yearsToLastLoop at h
    dsimp only at h
    split at h
    · simp at h
    · rename_i hno
      by_cases hj : j = start
      · subst hj
        rcases Decidable.em (Retirement.inYear iNum iDen (target : Int) j ≤
            accumNominal (rNum : Int) rDen added now j) with hok1 | hfail1
        · right
          have hnonneg : 0 ≤ accumNominal (rNum : Int) rDen added now j :=
            accumNominal_nonneg rNum rDen added now hadded hnow j
          have hshort : accumNominal (rNum : Int) rDen added now j <
              (minNestEgg rNum rDen (wantsNat iNum iDen spent j horizon) : Int) := by omega
          have hmax : max (accumNominal (rNum : Int) rDen added now j) 0 =
              ((accumNominal (rNum : Int) rDen added now j).toNat : Int) := by omega
          have hwlen : (wantsNat iNum iDen spent j horizon).length = horizon := by simp [wantsNat]
          have hltNat : (accumNominal (rNum : Int) rDen added now j).toNat <
              minNestEgg rNum rDen (wantsNat iNum iDen spent j horizon) := by omega
          rw [hmax]
          have hless := (minNestEgg_least rNum rDen hrn hrd (wantsNat iNum iDen spent j horizon)).2 _ hltNat
          rwa [hwlen] at hless
        · left; omega
      · exact ih (start + 1) h j (by omega) (by omega)

/-- **Exact model of `Retirement.work` + `Retirement.after` + `Retirement.needed` + `round`**
(`internal/kernel/planning/retirement.go` and `rounded.go`) for a complete single-run check.
`reachKind`: `0 = now`, `1 = later`, `2 = never`. `neededByHorizon`: `false = share`, `true = horizon`. -/
structure RetirementResult where
  endNominal : Int
  endReal : Int
  addedTotal : Int
  growthNominal : Int
  lastsYears : Nat
  depleted : Bool
  neededExact : Nat
  neededByHorizon : Bool
  reachKind : Nat
  reachYearOffset : Nat
  step : Nat
  roundedEnd : Int
  roundedNeeded : Int
  thenRounded : RoundedThen
  minEgg : Nat
  deriving DecidableEq, Repr

def retirementModel (now added spent : Nat) (years : Nat)
    (retBps infBps : Int) (unit : Nat) : RetirementResult :=
  let rNum : Int := 10000 + retBps
  let iNum : Nat := (10000 + infBps).toNat
  let rDen : Nat := 10000
  let iDen : Nat := 10000
  let endNom := accumNominal rNum rDen (added : Int) (now : Int) years
  let endReal := if years = 0 then (now : Int) else Retirement.inToday iNum iDen endNom years
  let addedTot : Int := (years : Int) * (added : Int)
  let growthNom : Int := endNom - (now : Int) - addedTot
  let w := wantsNat iNum iDen spent years 40
  let startDraw : Int := max endNom 0
  let dd := Retirement.spend (convert rNum rDen) startDraw (w.map Int.ofNat)
  let depleted := dd.years < 40
  let (neededExact, byHorizon) :=
    if 0 < rNum then neededTarget rNum.toNat rDen iNum iDen spent 40 else (0, false)
  let (reachKind, reachOffset) :=
    if spent = 0 then (0, 0)
    else if 0 < rNum then
      match yearsToLast rNum.toNat rDen iNum iDen spent 40 neededExact (added : Int) (now : Int) with
      | some y => if y = 0 then (0, 0) else (1, y)
      | none => (2, 0)
    else (2, 0)
  let step := stepForNat endReal unit
  let rEnd := toStepHalf endReal step
  let rNeed := toStepHalf (neededExact : Int) step
  let rThen := roundThen endNom (now : Int) addedTot step
  let egg := if 0 < rNum then minNestEgg rNum.toNat rDen w else 0
  ⟨endNom, endReal, addedTot, growthNom, dd.years, depleted, neededExact, byHorizon,
   reachKind, reachOffset, step, rEnd, rNeed, rThen, egg⟩

/-- **In `retirementModel`, `Then` always ties out before and after rounding, `minEgg` is the exact
smallest balance that lasts 40 years, `ReachNow` with retiring today implies `State == RetirementLasts`,
and `ReachLater` implies stopping in `ReachYear` lasts all 40 years.** -/
theorem retirementModel_sound (now added spent years : Nat) (retBps infBps : Int) (unit : Nat)
    (hret : -10000 < retBps) :
    let res := retirementModel now added spent years retBps infBps unit
    let w := wantsNat (10000 + infBps).toNat 10000 spent years 40
    (now : Int) + res.addedTotal + res.growthNominal = res.endNominal ∧
    res.thenRounded.now + res.thenRounded.added + res.thenRounded.growth = res.thenRounded.total ∧
    (Retirement.spend (convert (10000 + retBps) 10000) (res.minEgg : Int) (w.map Int.ofNat)).years = 40 ∧
    (0 < res.minEgg →
      (Retirement.spend (convert (10000 + retBps) 10000) ((res.minEgg - 1 : Nat) : Int)
        (w.map Int.ofNat)).years < 40) ∧
    (res.reachKind = 0 → years = 0 → res.lastsYears = 40 ∧ res.depleted = false) ∧
    (res.reachKind = 1 →
      (Retirement.spend (convert (10000 + retBps) 10000)
        (max (accumNominal (10000 + retBps) 10000 (added : Int) (now : Int) res.reachYearOffset) 0)
        ((wantsNat (10000 + infBps).toNat 10000 spent res.reachYearOffset 40).map Int.ofNat)).years = 40) := by
  unfold retirementModel
  dsimp only
  have hrpos : 0 < 10000 + retBps := by omega
  have hrnat : 0 < (10000 + retBps).toNat := by omega
  have hcast : ((10000 + retBps).toNat : Int) = 10000 + retBps := by omega
  rw [ite_eq_left hrpos]
  let w := wantsNat (10000 + infBps).toNat 10000 spent years 40
  have hwlen : w.length = 40 := by simp [w, wantsNat]
  obtain ⟨hlast, hless⟩ := minNestEgg_least (10000 + retBps).toNat 10000 hrnat (by decide) w
  rw [hcast, hwlen] at hlast hless
  have hrt := (roundThen_ties_out_and_keeps_sign
    (accumNominal (10000 + retBps) 10000 (added : Int) (now : Int) years)
    (now : Int) ((years : Int) * (added : Int))
    (stepForNat (if years = 0 then (now : Int)
      else Retirement.inToday (10000 + infBps).toNat 10000
        (accumNominal (10000 + retBps) 10000 (added : Int) (now : Int) years) years) unit)).1
  have hzeroLasts : ∀ (u : Nat) (bal : Nat),
      (Retirement.spend (convert (10000 + retBps) 10000) (bal : Int)
        ((wantsNat (10000 + infBps).toNat 10000 0 u 40).map Int.ofNat)).years = 40 := by
    intro u bal
    have hlen : (wantsNat (10000 + infBps).toNat 10000 0 u 40).length = 40 := by simp [wantsNat]
    have hzero : ∀ l : List Nat, (∀ x ∈ l, x = 0) → minNestEgg (10000 + retBps).toNat 10000 l = 0 := by
      intro l
      induction l with
      | nil => intro _; rfl
      | cons a rest ih =>
        intro hall
        have ha : a = 0 := hall a List.mem_cons_self
        have hr := ih (fun x hx => hall x (List.mem_cons_of_mem a hx))
        simp [minNestEgg, ha, hr, invGrowNat]
    have hwz : ∀ x ∈ wantsNat (10000 + infBps).toNat 10000 0 u 40, x = 0 := by
      intro x hx
      unfold wantsNat at hx
      obtain ⟨i, _, rfl⟩ := List.mem_map.mp hx
      simp only [Nat.zero_mul]
      unfold roundNat
      have hp : 0 < 10000 ^ (u + i) := Nat.pow_pos (by decide)
      exact Nat.div_eq_of_lt (by omega)
    have hge : minNestEgg (10000 + retBps).toNat 10000
        (wantsNat (10000 + infBps).toNat 10000 0 u 40) ≤ bal := by
      rw [hzero _ hwz]
      exact Nat.zero_le bal
    have hok := (spend_covers_all_iff (10000 + retBps).toNat 10000 hrnat (by decide)
      (wantsNat (10000 + infBps).toNat 10000 0 u 40) bal).mpr hge
    rwa [hcast, hlen] at hok
  refine ⟨by omega, hrt, hlast, fun hpos => ?_, ?_, ?_⟩
  · exact hless (minNestEgg (10000 + retBps).toNat 10000 w - 1) (Nat.sub_lt hpos (by decide))
  · intro hkind hy
    subst hy
    have hmaxNow : max (accumNominal (10000 + retBps) 10000 (added : Int) (now : Int) 0) 0 = (now : Int) := by
      simp [accumNominal]
    by_cases hsp : spent = 0
    · subst hsp
      have h40 := hzeroLasts 0 now
      rw [hmaxNow]
      exact ⟨h40, by simp [h40]⟩
    · simp only [hsp, ↓reduceIte, hrpos] at hkind
      split at hkind
      · rename_i k hyl
        by_cases hk : k = 0
        · subst hk
          have hsound := (yearsToLastLoop_sound (10000 + retBps).toNat 10000 (10000 + infBps).toNat 10000
            spent 40 _ (added : Int) (now : Int) hrnat (by decide) (by omega) (by omega) 121 0 0 hyl).2.2.2.1
          rw [hcast] at hsound
          exact ⟨hsound, by simp [hsound]⟩
        · simp [hk] at hkind
      · simp at hkind
  · intro hkind
    by_cases hsp : spent = 0
    · simp [hsp] at hkind
    · simp only [hsp, ↓reduceIte, hrpos] at hkind ⊢
      split at hkind
      · rename_i k hyl
        by_cases hk : k = 0
        · simp [hk] at hkind
        · have hsound := (yearsToLastLoop_sound (10000 + retBps).toNat 10000 (10000 + infBps).toNat 10000
            spent 40 _ (added : Int) (now : Int) hrnat (by decide) (by omega) (by omega) 121 0 k hyl).2.2.2.1
          rw [hcast] at hsound
          simp only [hk, ↓reduceIte]
          exact hsound
      · simp at hkind

end CashFlux.GoalSharing
