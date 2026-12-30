/-
SPDX-License-Identifier: MIT

A goal that pays off a debt. What it has is worked out from the debt, so that no payment counts for the
goal and for the debt again (#734). Monthly interest is charged on the full remaining debt balance,
not only on a part-balance goal's target, and a payment that does not cover that interest never reaches the goal.
Go: paidOff, StillAsks, course.above and Goal.Owes in internal/goalplan/debt.go, Household.charge in internal/safespend/charges.go, LeastDebt and Paths in internal/goalplan/path.go,
Household.Saving in internal/safespend/debts.go, Household.BankCharge in internal/repay/bank.go. The second half has a rate that changes in a month to come.
-/
import CashFlux.GoalAsk

namespace CashFlux.DebtGoal

/-- What was paid off: what is gone of the debt it began with, and not more than the target. -/
def paid (target base owed : Int) : Int := min (max (base - owed) 0) target

/-- What is still to pay off. -/
def lacks (target base owed : Int) : Int := target - paid target base owed

theorem paid_bounds (target base owed : Int) (h : 0 ≤ target) :
    0 ≤ paid target base owed ∧ paid target base owed ≤ target := by unfold paid; omega

/-- **A goal never lacks more than is owed**, so nobody is asked to pay more than the debt. -/
theorem lacks_at_most_the_debt (target base owed : Int) (h : target ≤ base) (ho : 0 ≤ owed) :
    lacks target base owed ≤ owed := by unfold lacks paid; omega

/-- **A goal for the whole debt lacks what is owed**, to the cent, and is reached when nothing is. -/
theorem lacks_the_debt (target owed : Int) (h : 0 ≤ owed) (ht : owed ≤ target) :
    lacks target target owed = owed := by unfold lacks paid; omega

theorem reached_when_paid (target owed : Int) (h : 0 < target) :
    lacks target target owed ≤ 0 ↔ owed ≤ 0 := by unfold lacks paid; omega

/-- **A payment counts once and in full**, until the goal is reached. -/
theorem payment_counts (target base owed payment : Int) (hb : owed ≤ base) (h : 0 ≤ payment)
    (hp : payment ≤ lacks target base owed) :
    paid target base (owed - payment) = paid target base owed + payment := by
  unfold lacks paid at *; omega

/-- A new charge never makes a goal have more. -/
theorem charge_never_helps (target base owed charge : Int) (h : 0 ≤ charge) :
    paid target base (owed + charge) ≤ paid target base owed := by unfold paid; omega

/-- What the debt is above what it began with, as when interest was charged before anything was paid. -/
def above (base owed : Int) : Int := max (owed - base) 0

/-- What is still to be paid until the goal is reached. -/
def toGo (target base owed : Int) : Int := lacks target base owed + above base owed

/-- **Whoever pays what is still to be paid reaches the goal, and not before**, also when more is owed than at its beginning. -/
theorem toGo_is_the_way (target base owed : Int) (h : 0 ≤ target) (hl : base - target ≤ owed) :
    toGo target base owed = owed - (base - target) := by unfold toGo lacks paid above; omega

/-- What came off the debt in a month that began with an amount owed. It is below zero when the debt grew. -/
def cameOff (target base began owed : Int) : Int :=
  (paid target base owed - above base owed) - (paid target base began - above base began)

/-- **The interest of a card is a part of what a goal pays a month**, as on a loan. What came off the debt and what was charged
are together what was paid, whichever of the two came first and whatever the debt was then. -/
theorem charge_is_part_of_the_payment (target base began charge payment : Int) (h : 0 ≤ target)
    (hb : base - target ≤ began) (hl : base - target ≤ began + charge - payment) :
    cameOff target base began (began + charge - payment) + charge = payment := by
  unfold cameOff paid above; omega

/-- What a goal still asks for in a month is its amount less what was paid, with interest or without. -/
theorem still_asks_the_rest (target base began charge payment amount : Int) (h : 0 ≤ target)
    (hb : base - target ≤ began) (hl : base - target ≤ began + charge - payment) :
    max (amount - (cameOff target base began (began + charge - payment) + charge)) 0 = max (amount - payment) 0 := by
  rw [charge_is_part_of_the_payment target base began charge payment h hb hl]

/-- Of $500.00 a month with $110.00 of interest, $390.00 lower a debt of $5,500.00. -/
example : cameOff 550000 550000 550000 (550000 + 11000 - 50000) = 39000 := by decide

/-- What the entries of a goal say: from each amount owed to the next, what it had more. -/
def entries (target base : Int) : Int → List Int → List Int
  | _, [] => []
  | owed, next :: more => (paid target base next - paid target base owed) :: entries target base next more

/-- **The entries add up to what the goal has.** -/
theorem entries_add_up (target base first : Int) (after : List Int) :
    paid target base first + (entries target base first after).sum
      = paid target base ((first :: after).getLast (by simp)) := by
  induction after generalizing first with
  | nil => simp [entries]
  | cons next more ih =>
    have := ih next
    simp only [entries, List.sum_cons, List.getLast_cons_cons]
    omega

/-- What a goal still asks for when others pay some of its part. -/
def asks (needs others : Int) : Int := max (needs - max others 0) 0

/-- What goes to a debt after its bills, or planned transfers, and all its goals, in their order. -/
def goes (others : Int) (needs : List Int) : Int := needs.foldl (fun so need => so + asks need so) others

theorem asks_is_the_rest (needs others : Int) (h : 0 ≤ others) :
    others + asks needs others = max others needs := by unfold asks; omega

/-- **One payment does for all goals of a debt**: together with the bills they ask for the largest part
that any of them has, and for no part twice. So it is never more than the debt. -/
theorem together_at_most_the_debt (owed others : Int) (needs : List Int) (h : 0 ≤ others) (ho : others ≤ owed)
    (hn : ∀ need ∈ needs, need ≤ owed) : others ≤ goes others needs ∧ goes others needs ≤ owed := by
  induction needs generalizing others with
  | nil => simp [goes, ho]
  | cons need more ih =>
    have step := asks_is_the_rest need others h
    have first := hn need (by simp)
    have rest := ih (others + asks need others) (by omega) (by omega) (fun n hm => hn n (by simp [hm]))
    simp only [goes, List.foldl_cons] at rest ⊢
    omega

/-- Every goal of the debt gets its part. -/
theorem all_get_their_part (others : Int) (needs : List Int) (h : 0 ≤ others) :
    ∀ need ∈ needs, need ≤ goes others needs := by
  induction needs generalizing others with
  | nil => simp
  | cons need more ih =>
    have step := asks_is_the_rest need others h
    have rest := ih (others + asks need others) (by omega)
    have grows : ∀ (l : List Int) (o : Int), o ≤ l.foldl (fun so need => so + asks need so) o := by
      intro l
      induction l with
      | nil => intro o; simp
      | cons a l ih => intro o; have := ih (o + asks a o); simp only [List.foldl_cons]; unfold asks at *; omega
    intro n hm
    rcases List.mem_cons.mp hm with rfl | hm
    · have := grows more (others + asks n others)
      simp only [goes, List.foldl_cons]; omega
    · have := rest n hm
      simp only [goes, List.foldl_cons] at *; exact this

/-! ### Monthly debt interest, part-balance debt goals, non-amortization, and exact monthly ask -/

/-- One month's interest on a remaining debt balance `owed` at monthly rate `p / q` (half away from zero). -/
def debtInterest (p q : Nat) (owed : Int) : Int :=
  if owed ≤ 0 then 0 else round (owed * p) q

theorem debtInterest_nonneg (p q : Nat) (hq : 0 < q) (owed : Int) : 0 ≤ debtInterest p q owed := by
  unfold debtInterest
  split
  · exact Int.le_refl 0
  · have h := round_mono q (show (0 : Int) * q ≤ owed * p by
      rw [Int.zero_mul]; exact Int.mul_nonneg (by omega) (by omega))
    rw [round_exact 0 q hq] at h
    exact h

theorem debtInterest_mono (p q : Nat) (hq : 0 < q) {a b : Int} (h : a ≤ b) :
    debtInterest p q a ≤ debtInterest p q b := by
  unfold debtInterest
  split <;> split
  · exact Int.le_refl 0
  · have h0 := round_mono q (show (0 : Int) * q ≤ b * p by
      rw [Int.zero_mul]; exact Int.mul_nonneg (by omega) (by omega))
    rw [round_exact 0 q hq] at h0
    exact h0
  · omega
  · exact round_mono q (Int.mul_le_mul_of_nonneg_right h (by omega))

theorem debtInterest_zero (q : Nat) (hq : 0 < q) (owed : Int) : debtInterest 0 q owed = 0 := by
  unfold debtInterest
  split
  · rfl
  · have h : owed * ((0 : Nat) : Int) = 0 * (q : Int) := by simp
    rw [h, round_exact 0 q hq]

/-! ### The interest of this month that nobody has entered yet

A card is charged by its bank, and the entry can come before the payment of the month, after it, or never. -/

/-- What the bank of a card still charges this month: a month of interest on what is owed now with the payments of this month
put back, and nothing more once an amount is `entered`, because that is in what is owed.
Go: Household.BankCharge in internal/repay/bank.go, for Goals and for Debt. -/
def expected (p q : Nat) (owed paid : Int) : Option Int → Int
  | some _ => 0
  | none => debtInterest p q (owed + paid)

/-- What is owed in this month with its interest. `began` is without any. -/
def withInterest (p q : Nat) (began paid : Int) (entered : Option Int) : Int :=
  let owed := began - paid + entered.getD 0
  owed + expected p q owed paid entered

/-- **The entered interest takes the place of the expected one**, and never comes on top of it. -/
theorem interest_counts_once (p q : Nat) (began paid charge : Int) :
    withInterest p q began paid (some charge) = began + charge - paid ∧
      withInterest p q began paid none = began + debtInterest p q began - paid := by
  have back : began - paid + 0 + paid = began := by omega
  simp only [withInterest, expected, Option.getD_some, Option.getD_none, back]
  omega

/-- **Whoever enters what was expected changes nothing**, before the payment or after it, so no page names another month then. -/
theorem entering_changes_nothing (p q : Nat) (began paid : Int) :
    withInterest p q began paid (some (debtInterest p q began)) = withInterest p q began paid none := by
  rw [(interest_counts_once p q began paid _).1, (interest_counts_once p q began paid 0).2]

/-- **A payment lowers what is owed by all of it**, whether the bank has charged or not. -/
theorem payment_leaves_the_interest (p q : Nat) (began paid : Int) (entered : Option Int) :
    withInterest p q began paid entered = withInterest p q began 0 entered - paid := by
  cases entered with
  | none => rw [(interest_counts_once p q began paid 0).2, (interest_counts_once p q began 0 0).2]; omega
  | some charge => rw [(interest_counts_once p q began paid charge).1, (interest_counts_once p q began 0 charge).1]; omega

/-- What Debt charges with a payment of next month when this one is paid.
Go: Household.ChargedByBank in internal/repay/bank.go. -/
def nextCharge (p q : Nat) (owed paid : Int) (entered : Option Int) : Int :=
  let still := expected p q owed paid entered
  still + debtInterest p q (owed + still)

/-- **Debt and Goals owe the same next month.** A goal has the interest of this month in what is owed and adds that of the next
one, and Debt charges both with its payment. -/
theorem debt_and_goals_agree (p q : Nat) (began paid : Int) (entered : Option Int) :
    let owed := began - paid + entered.getD 0
    owed + nextCharge p q owed paid entered =
      withInterest p q began paid entered + debtInterest p q (withInterest p q began paid entered) := by
  simp only [nextCharge, withInterest]; omega

/-- Of $5,500.00 at 24 % a year $500.00 are paid before the bank has charged: $5,110.00 are owed with the $110.00 to come. -/
example : withInterest 2400 120000 550000 50000 none = 511000 ∧ nextCharge 2400 120000 500000 50000 none = 11000 + 10220 := by decide

/-- Remaining debt balance after one payment now and `more` later payments, charging monthly
interest `p / q` on the full remaining debt balance between payments and stopping once the
goal's target balance `floor` is reached.
Go: LeastDebt and Paths in internal/goalplan/path.go. -/
def debtAfter (p q : Nat) (payment floor : Int) : Int → Nat → Int
  | owed, 0 => max (owed - payment) floor
  | owed, more + 1 =>
    let b := owed - payment
    if b ≤ floor then floor
    else debtAfter p q payment floor (b + debtInterest p q b) more

theorem debtAfter_ge_floor (p q : Nat) (payment floor owed : Int) (more : Nat) :
    floor ≤ debtAfter p q payment floor owed more := by
  induction more generalizing owed with
  | zero => unfold debtAfter; omega
  | succ n ih =>
    unfold debtAfter
    simp only
    split
    · exact Int.le_refl floor
    · exact ih _

/-- **Larger total debt principal never finishes with less remaining debt**, so a part-balance payoff
goal on a larger debt cannot finish sooner than on a smaller debt. -/
theorem debtAfter_mono_owed (p q : Nat) (hq : 0 < q) (payment floor : Int)
    {a b : Int} (h : a ≤ b) (more : Nat) :
    debtAfter p q payment floor a more ≤ debtAfter p q payment floor b more := by
  induction more generalizing a b with
  | zero => unfold debtAfter; omega
  | succ n ih =>
    unfold debtAfter
    simp only
    split
    · split
      · exact Int.le_refl floor
      · exact debtAfter_ge_floor p q payment floor _ n
    · split
      · omega
      · have hi := debtInterest_mono p q hq (show a - payment ≤ b - payment by omega)
        exact ih (by omega)

/-- **Paying more each month never leaves more debt remaining.** -/
theorem debtAfter_anti_payment (p q : Nat) (hq : 0 < q) (floor owed : Int)
    {less much : Int} (h : less ≤ much) (more : Nat) :
    debtAfter p q much floor owed more ≤ debtAfter p q less floor owed more := by
  induction more generalizing owed with
  | zero => unfold debtAfter; omega
  | succ n ih =>
    unfold debtAfter
    simp only
    split
    · split
      · exact Int.le_refl floor
      · exact debtAfter_ge_floor p q less floor _ n
    · split
      · omega
      · have hi := debtInterest_mono p q hq (show owed - much ≤ owed - less by omega)
        have step1 := ih (owed - much + debtInterest p q (owed - much))
        have step2 := debtAfter_mono_owed p q hq less floor
          (show owed - much + debtInterest p q (owed - much) ≤ owed - less + debtInterest p q (owed - less) by omega) n
        exact Int.le_trans step1 step2

/-- **A non-amortizing payment never reduces the debt below its balance after month 0**: when
`b = owed - payment` is still above `floor` and `payment` does not exceed one month's interest on
the full remaining debt `b`, the balance never falls below `b` in any number of months. -/
theorem non_amortizing_never_reaches (p q : Nat) (hq : 0 < q) (payment floor : Int) (more : Nat) :
    ∀ owed, floor < owed - payment → payment ≤ debtInterest p q (owed - payment) →
      owed - payment ≤ debtAfter p q payment floor owed more := by
  induction more with
  | zero =>
    intro owed _ _
    unfold debtAfter; omega
  | succ n ih =>
    intro owed hgt hno
    unfold debtAfter
    simp only
    split
    · omega
    · have hnext : owed - payment ≤ (owed - payment + debtInterest p q (owed - payment)) - payment := by omega
      have hint := debtInterest_mono p q hq hnext
      have hrec := ih (owed - payment + debtInterest p q (owed - payment)) (by omega) (by omega)
      omega

/-- **A non-amortizing payment never reaches the goal**, full or part-balance. -/
theorem non_amortizing_not_reached (p q : Nat) (hq : 0 < q) (payment floor owed : Int) (more : Nat)
    (hgt : floor < owed - payment) (hno : payment ≤ debtInterest p q (owed - payment)) :
    floor < debtAfter p q payment floor owed more := by
  have := non_amortizing_never_reaches p q hq payment floor more owed hgt hno
  omega

/-- **Debt interest never reduces what is owed**: after `more + 1` payments, at least
`owed - payment * (more + 1)` remains (capped below by `floor`). -/
theorem debtAfter_ge_flat (p q : Nat) (hq : 0 < q) (payment floor : Int) (hp : 0 ≤ payment) (more : Nat) :
    ∀ owed, max (owed - payment * (more + 1)) floor ≤ debtAfter p q payment floor owed more := by
  induction more with
  | zero =>
    intro owed
    unfold debtAfter; omega
  | succ n ih =>
    intro owed
    unfold debtAfter
    simp only
    have hmul : payment * ((n + 1 : Nat) + 1 : Int) = payment * (n + 1) + payment := by grind
    have hpos : 0 ≤ payment * ((n : Int) + 1) := Int.mul_nonneg hp (by omega)
    split
    · rw [hmul]; omega
    · have hi := debtInterest_nonneg p q hq (owed - payment)
      have hrec := ih (owed - payment + debtInterest p q (owed - payment))
      rw [hmul]
      omega

/-- Without interest, each payment reduces the debt by its full amount until `floor`. -/
theorem debtAfter_zero_rate (q : Nat) (hq : 0 < q) (payment floor : Int) (hp : 0 ≤ payment) (more : Nat) :
    ∀ owed, debtAfter 0 q payment floor owed more = max (owed - payment * (more + 1)) floor := by
  induction more with
  | zero =>
    intro owed
    unfold debtAfter; omega
  | succ n ih =>
    intro owed
    unfold debtAfter
    simp only
    have hmul : payment * ((n + 1 : Nat) + 1 : Int) = payment * (n + 1) + payment := by grind
    have hpos : 0 ≤ payment * ((n : Int) + 1) := Int.mul_nonneg hp (by omega)
    split
    · rw [hmul]; omega
    · rw [debtInterest_zero q hq, Int.add_zero, ih, hmul]
      omega

theorem flat_pos (m more : Nat) (hm : 0 < m) : 0 < GoalAsk.flat m (more + 1) := by
  unfold GoalAsk.flat
  have : more + 1 ≤ m + (more + 1) - 1 := by omega
  exact Nat.div_pos this (by omega)

theorem flat_le (m more : Nat) : GoalAsk.flat m (more + 1) ≤ m := by
  unfold GoalAsk.flat
  rcases Nat.eq_zero_or_pos m with rfl | hm
  · exact Nat.le_of_eq (Nat.div_eq_of_lt (by omega))
  · rw [Nat.div_le_iff_le_mul_add_pred (by omega)]
    have : m ≤ (more + 1) * m := Nat.le_mul_of_pos_left m (by omega)
    omega

theorem flat_pred_lt (m more : Nat) (hm : 0 < m) :
    (GoalAsk.flat m (more + 1) - 1) * (more + 1) < m := by
  have hpos := flat_pos m more hm
  have hmul : GoalAsk.flat m (more + 1) * (more + 1) ≤ m + (more + 1) - 1 := by
    unfold GoalAsk.flat
    rw [Nat.mul_comm]
    exact Nat.mul_div_le (m + (more + 1) - 1) (more + 1)
  have hsub : (GoalAsk.flat m (more + 1) - 1) * (more + 1) + (more + 1) =
      GoalAsk.flat m (more + 1) * (more + 1) := by
    calc (GoalAsk.flat m (more + 1) - 1) * (more + 1) + (more + 1)
        = (GoalAsk.flat m (more + 1) - 1 + 1) * (more + 1) := by rw [Nat.add_mul, Nat.one_mul]
      _ = GoalAsk.flat m (more + 1) * (more + 1) := by rw [Nat.sub_add_cancel hpos]
  omega

theorem debtAfter_missing (p q : Nat) (floor missing : Int) (more : Nat) :
    debtAfter p q missing floor (floor + missing) more ≤ floor := by
  cases more with
  | zero => unfold debtAfter; omega
  | succ n =>
    unfold debtAfter
    simp only
    split
    · exact Int.le_refl floor
    · omega

/-- The target remaining debt balance when paying off `missing` of a debt of `owed`. -/
def debtFloor (owed missing : Int) : Int := max (owed - missing) 0

/-- The effective starting debt balance, at least `missing`. -/
def debtStart (owed missing : Int) : Int := debtFloor owed missing + missing

/-- The least monthly payment that reduces a debt of `owed` by `missing` (to `debtFloor owed missing`)
within `more + 1` monthly payments at monthly rate `p / q`.
Go: LeastDebt in internal/goalplan/path.go. -/
def debtAsk (p q : Nat) (pick : Int → Int → Int) (owed missing : Int) (more : Nat) : Int :=
  if missing ≤ 0 then 0
  else
    let floor := debtFloor owed missing
    let start := debtStart owed missing
    let enough := fun each => decide (debtAfter p q each floor start more ≤ floor)
    let low : Int := (GoalAsk.flat missing.toNat (more + 1) : Int) - 1
    GoalAsk.close enough pick missing.toNat low missing

/-- **The monthly amount asked for a debt goal reaches the goal in time, and no smaller amount does.** -/
theorem debtAsk_least (p q : Nat) (hq : 0 < q) (pick : Int → Int → Int)
    (owed missing : Int) (hm : 0 < missing) (more : Nat) :
    debtAfter p q (debtAsk p q pick owed missing more) (debtFloor owed missing) (debtStart owed missing) more
        ≤ debtFloor owed missing ∧
      ∀ each, each < debtAsk p q pick owed missing more →
        debtFloor owed missing < debtAfter p q each (debtFloor owed missing) (debtStart owed missing) more := by
  unfold debtAsk
  rw [ite_eq_right (by omega)]
  simp only
  let low : Int := (GoalAsk.flat missing.toNat (more + 1) : Int) - 1
  have hmNat : 0 < missing.toNat := by omega
  have hpos := flat_pos missing.toNat more hmNat
  have hle := flat_le missing.toNat more
  have hpred := flat_pred_lt missing.toNat more hmNat
  have hlow_nonneg : 0 ≤ low := by omega
  have hlow_lt : low < missing := by omega
  have hlow_mul : low * ((more : Int) + 1) < missing := by
    have hcast : (((GoalAsk.flat missing.toNat (more + 1) - 1) * (more + 1) : Nat) : Int) =
        low * ((more : Int) + 1) := by
      rw [Int.natCast_mul]
      have h1 : ((GoalAsk.flat missing.toNat (more + 1) - 1 : Nat) : Int) = low := by omega
      have h2 : ((more + 1 : Nat) : Int) = (more : Int) + 1 := by omega
      rw [h1, h2]
    omega
  have hlow_short : debtFloor owed missing < debtAfter p q low (debtFloor owed missing) (debtStart owed missing) more := by
    have hflat := debtAfter_ge_flat p q hq low (debtFloor owed missing) hlow_nonneg more (debtStart owed missing)
    unfold debtStart at hflat ⊢
    omega
  have hhigh_ok : debtAfter p q missing (debtFloor owed missing) (debtStart owed missing) more ≤ debtFloor owed missing :=
    debtAfter_missing p q (debtFloor owed missing) missing more
  obtain ⟨a, b⟩ := GoalAsk.close_least
    (fun each => decide (debtAfter p q each (debtFloor owed missing) (debtStart owed missing) more ≤ debtFloor owed missing)) pick
    (fun x y hxy hx => by
      have := debtAfter_anti_payment p q hq (debtFloor owed missing) (debtStart owed missing) hxy more
      simp only [decide_eq_true_eq] at hx ⊢
      omega)
    missing.toNat low missing
    (by simp only [decide_eq_false_iff_not]; omega)
    (by simp only [decide_eq_true_eq]; exact hhigh_ok)
    hlow_lt (by omega)
  refine ⟨by simpa only [decide_eq_true_eq] using a, fun each hlt => ?_⟩
  have hf := b each hlt
  simp only [decide_eq_false_iff_not] at hf
  omega

/-- **The monthly amount asked for a debt goal is at least flat division and at most `missing`.** -/
theorem debtAsk_bounds (p q : Nat) (hq : 0 < q) (pick : Int → Int → Int)
    (owed missing : Int) (hm : 0 < missing) (more : Nat) :
    (GoalAsk.flat missing.toNat (more + 1) : Int) ≤ debtAsk p q pick owed missing more ∧
      debtAsk p q pick owed missing more ≤ missing := by
  obtain ⟨hok, hmin⟩ := debtAsk_least p q hq pick owed missing hm more
  have hmNat : 0 < missing.toNat := by omega
  have hpos := flat_pos missing.toNat more hmNat
  have hpred := flat_pred_lt missing.toNat more hmNat
  have hlo : (GoalAsk.flat missing.toNat (more + 1) : Int) ≤ debtAsk p q pick owed missing more := by
    rcases Decidable.em (debtAsk p q pick owed missing more < (GoalAsk.flat missing.toNat (more + 1) : Int)) with hlt | hge
    · have hlt' : debtAsk p q pick owed missing more ≤ (GoalAsk.flat missing.toNat (more + 1) : Int) - 1 := by omega
      have hlow_nonneg : 0 ≤ (GoalAsk.flat missing.toNat (more + 1) : Int) - 1 := by omega
      have hanti := debtAfter_anti_payment p q hq (debtFloor owed missing) (debtStart owed missing) hlt' more
      have hflat := debtAfter_ge_flat p q hq ((GoalAsk.flat missing.toNat (more + 1) : Int) - 1)
        (debtFloor owed missing) hlow_nonneg more (debtStart owed missing)
      have hcast : (((GoalAsk.flat missing.toNat (more + 1) - 1) * (more + 1) : Nat) : Int) =
          ((GoalAsk.flat missing.toNat (more + 1) : Int) - 1) * ((more : Int) + 1) := by
        rw [Int.natCast_mul]
        have h1 : ((GoalAsk.flat missing.toNat (more + 1) - 1 : Nat) : Int) =
            (GoalAsk.flat missing.toNat (more + 1) : Int) - 1 := by omega
        have h2 : ((more + 1 : Nat) : Int) = (more : Int) + 1 := by omega
        rw [h1, h2]
      unfold debtStart at hflat hok hanti
      omega
    · omega
  have hhi : debtAsk p q pick owed missing more ≤ missing := by
    rcases Decidable.em (missing < debtAsk p q pick owed missing more) with hgt | hle
    · have hnot := hmin missing hgt
      have hmiss := debtAfter_missing p q (debtFloor owed missing) missing more
      unfold debtStart at hnot
      omega
    · omega
  exact ⟨hlo, hhi⟩

/-- **At 0% APR, the monthly amount asked for a debt goal is flat division.** -/
theorem debtAsk_zero_rate (q : Nat) (hq : 0 < q) (pick : Int → Int → Int)
    (owed missing : Int) (hm : 0 < missing) (more : Nat) :
    debtAsk 0 q pick owed missing more = (GoalAsk.flat missing.toNat (more + 1) : Int) := by
  obtain ⟨hlo, _⟩ := debtAsk_bounds 0 q hq pick owed missing hm more
  obtain ⟨_, hmin⟩ := debtAsk_least 0 q hq pick owed missing hm more
  rcases Decidable.em ((GoalAsk.flat missing.toNat (more + 1) : Int) < debtAsk 0 q pick owed missing more) with hgt | hle
  · have hnot := hmin (GoalAsk.flat missing.toNat (more + 1)) hgt
    have hzero := debtAfter_zero_rate q hq (GoalAsk.flat missing.toNat (more + 1))
      (debtFloor owed missing) (by omega) more (debtStart owed missing)
    have henough := GoalAsk.flat_enough missing.toNat more
    have hcast : ((GoalAsk.flat missing.toNat (more + 1) * (more + 1) : Nat) : Int) =
        (GoalAsk.flat missing.toNat (more + 1) : Int) * ((more : Int) + 1) := by
      rw [Int.natCast_mul]
      have : ((more + 1 : Nat) : Int) = (more : Int) + 1 := by omega
      rw [this]
    unfold debtStart at hnot hzero
    omega
  · omega

/-- How many monthly payments (1 for month 0, up to `fuel`) it takes for `payment` a month to
bring `owed` down to `floor`, charging `p / q` on the full remaining debt before every payment
after the first. Returns `none` when `floor` is not reached within `fuel` payments (or never). -/
def debtMonthsAux (p q : Nat) (payment floor : Int) : Nat → Nat → Int → Option Nat
  | 0, _, _ => none
  | fuel + 1, count, owed =>
    let b := owed - payment
    if b ≤ floor then some (count + 1)
    else
      let i := debtInterest p q b
      if payment ≤ i then none
      else debtMonthsAux p q payment floor fuel (count + 1) (b + i)

/-- Months to reach `floor` from `owed` with monthly payment `payment` within `limit` payments. -/
def debtMonths (p q : Nat) (payment floor owed : Int) (limit : Nat) : Option Nat :=
  if owed ≤ floor then some 1
  else debtMonthsAux p q payment floor limit 0 owed

/-- **When `debtMonthsAux` returns `some k`, `k` is the exact first payment count that reaches `floor`.** -/
theorem debtMonthsAux_some (p q : Nat) (payment floor : Int) (fuel : Nat) :
    ∀ count owed k, debtMonthsAux p q payment floor fuel count owed = some k →
      count < k ∧ k ≤ count + fuel ∧
        debtAfter p q payment floor owed (k - count - 1) ≤ floor ∧
        ∀ j, j < k - count - 1 → floor < debtAfter p q payment floor owed j := by
  induction fuel with
  | zero => intro c o k h; simp [debtMonthsAux] at h
  | succ n ih =>
    intro c o k h
    unfold debtMonthsAux at h
    simp only at h
    split at h
    · simp only [Option.some.injEq] at h
      subst h
      have hsub : c + 1 - c - 1 = 0 := by omega
      rw [hsub]
      refine ⟨by omega, by omega, ?_, fun j hj => by omega⟩
      unfold debtAfter; omega
    · split at h
      · simp at h
      · obtain ⟨h1, h2, h3, h4⟩ := ih (c + 1) (o - payment + debtInterest p q (o - payment)) k h
        have hstep : k - c - 1 = (k - (c + 1) - 1) + 1 := by omega
        refine ⟨by omega, by omega, ?_, fun j hj => ?_⟩
        · rw [hstep]; unfold debtAfter; simp only
          split
          · omega
          · exact h3
        · cases j with
          | zero => unfold debtAfter; omega
          | succ m =>
            unfold debtAfter; simp only
            split
            · omega
            · exact h4 m (by omega)

/-- **When `debtMonthsAux` returns `none`, no payment count within `fuel` reaches `floor`.** -/
theorem debtMonthsAux_none (p q : Nat) (hq : 0 < q) (payment floor : Int) (fuel : Nat) :
    ∀ count owed, debtMonthsAux p q payment floor fuel count owed = none →
      ∀ j, j < fuel → floor < debtAfter p q payment floor owed j := by
  induction fuel with
  | zero => intro c o _ j hj; omega
  | succ n ih =>
    intro c o h j hj
    unfold debtMonthsAux at h
    simp only at h
    split at h
    · simp at h
    · cases j with
      | zero => unfold debtAfter; omega
      | succ m =>
        unfold debtAfter; simp only
        split
        · omega
        · split at h
          · have hnext : o - payment ≤ (o - payment + debtInterest p q (o - payment)) - payment := by omega
            have hint := debtInterest_mono p q hq hnext
            exact non_amortizing_not_reached p q hq payment floor
              (o - payment + debtInterest p q (o - payment)) m (by omega) (by omega)
          · exact ih (c + 1) (o - payment + debtInterest p q (o - payment)) h m (by omega)

/-! ### A rate that changes on the way

The rate of a debt can change in a month that is still to come. `rate m` is the monthly rate of the `m`-th
month after the first, in parts of `q`. Go: the later rates of LeastDebt and Paths. -/

/-- `debtAfter` with the rate of each month, from month `m + 1` on. -/
def debtAfterBy (rate : Nat → Nat) (q : Nat) (payment floor : Int) : Nat → Int → Nat → Int
  | _, owed, 0 => max (owed - payment) floor
  | m, owed, more + 1 =>
    let b := owed - payment
    if b ≤ floor then floor
    else debtAfterBy rate q payment floor (m + 1) (b + debtInterest (rate (m + 1)) q b) more

/-- **With one rate it is the calculation from above.** -/
theorem debtAfterBy_constant (p q : Nat) (payment floor : Int) (more : Nat) :
    ∀ m owed, debtAfterBy (fun _ => p) q payment floor m owed more = debtAfter p q payment floor owed more := by
  induction more with
  | zero => intro m owed; rfl
  | succ n ih =>
    intro m owed
    unfold debtAfterBy debtAfter
    simp only [ih]

theorem debtAfterBy_ge_floor (rate : Nat → Nat) (q : Nat) (payment floor : Int) (more : Nat) :
    ∀ m owed, floor ≤ debtAfterBy rate q payment floor m owed more := by
  induction more with
  | zero => intro m owed; unfold debtAfterBy; omega
  | succ n ih =>
    intro m owed
    unfold debtAfterBy
    simp only
    split
    · exact Int.le_refl floor
    · exact ih _ _

/-- **More debt never leaves less**, whatever the rate does. -/
theorem debtAfterBy_mono_owed (rate : Nat → Nat) (q : Nat) (hq : 0 < q) (payment floor : Int) (more : Nat) :
    ∀ (m : Nat) (a b : Int), a ≤ b →
      debtAfterBy rate q payment floor m a more ≤ debtAfterBy rate q payment floor m b more := by
  induction more with
  | zero => intro m a b h; unfold debtAfterBy; omega
  | succ n ih =>
    intro m a b h
    unfold debtAfterBy
    simp only
    split
    · split
      · exact Int.le_refl floor
      · exact debtAfterBy_ge_floor rate q payment floor n _ _
    · split
      · omega
      · have hi := debtInterest_mono (rate (m + 1)) q hq (show a - payment ≤ b - payment by omega)
        exact ih (m + 1) _ _ (by omega)

/-- **Paying more never leaves more.** -/
theorem debtAfterBy_anti_payment (rate : Nat → Nat) (q : Nat) (hq : 0 < q) (floor : Int)
    {less much : Int} (h : less ≤ much) (more : Nat) :
    ∀ m owed, debtAfterBy rate q much floor m owed more ≤ debtAfterBy rate q less floor m owed more := by
  induction more with
  | zero => intro m owed; unfold debtAfterBy; omega
  | succ n ih =>
    intro m owed
    unfold debtAfterBy
    simp only
    split
    · split
      · exact Int.le_refl floor
      · exact debtAfterBy_ge_floor rate q less floor n _ _
    · split
      · omega
      · have hi := debtInterest_mono (rate (m + 1)) q hq (show owed - much ≤ owed - less by omega)
        exact Int.le_trans (ih (m + 1) _) (debtAfterBy_mono_owed rate q hq less floor n (m + 1) _ _ (by omega))

theorem debtAfterBy_ge_flat (rate : Nat → Nat) (q : Nat) (hq : 0 < q) (payment floor : Int) (hp : 0 ≤ payment) (more : Nat) :
    ∀ m owed, max (owed - payment * (more + 1)) floor ≤ debtAfterBy rate q payment floor m owed more := by
  induction more with
  | zero => intro m owed; unfold debtAfterBy; omega
  | succ n ih =>
    intro m owed
    unfold debtAfterBy
    simp only
    have hmul : payment * ((n + 1 : Nat) + 1 : Int) = payment * (n + 1) + payment := by grind
    have hpos : 0 ≤ payment * ((n : Int) + 1) := Int.mul_nonneg hp (by omega)
    split
    · rw [hmul]; omega
    · have hi := debtInterest_nonneg (rate (m + 1)) q hq (owed - payment)
      have hrec := ih (m + 1) (owed - payment + debtInterest (rate (m + 1)) q (owed - payment))
      rw [hmul]
      omega

theorem debtAfterBy_missing (rate : Nat → Nat) (q : Nat) (floor missing : Int) (m more : Nat) :
    debtAfterBy rate q missing floor m (floor + missing) more ≤ floor := by
  cases more with
  | zero => unfold debtAfterBy; omega
  | succ n =>
    unfold debtAfterBy
    simp only
    split
    · exact Int.le_refl floor
    · omega

/-- `debtAsk` with the rate of each month. Go: LeastDebt. -/
def debtAskBy (rate : Nat → Nat) (q : Nat) (pick : Int → Int → Int) (owed missing : Int) (more : Nat) : Int :=
  if missing ≤ 0 then 0
  else
    let floor := debtFloor owed missing
    let enough := fun each => decide (debtAfterBy rate q each floor 0 (debtStart owed missing) more ≤ floor)
    GoalAsk.close enough pick missing.toNat ((GoalAsk.flat missing.toNat (more + 1) : Int) - 1) missing

/-- **What is asked for reaches the goal in time with the rates that are still to come, and no smaller
amount does.** -/
theorem debtAskBy_least (rate : Nat → Nat) (q : Nat) (hq : 0 < q) (pick : Int → Int → Int)
    (owed missing : Int) (hm : 0 < missing) (more : Nat) :
    debtAfterBy rate q (debtAskBy rate q pick owed missing more) (debtFloor owed missing) 0 (debtStart owed missing) more
        ≤ debtFloor owed missing ∧
      ∀ each, each < debtAskBy rate q pick owed missing more →
        debtFloor owed missing < debtAfterBy rate q each (debtFloor owed missing) 0 (debtStart owed missing) more := by
  unfold debtAskBy
  rw [ite_eq_right (by omega)]
  simp only
  have hmNat : 0 < missing.toNat := by omega
  have hpos := flat_pos missing.toNat more hmNat
  have hle := flat_le missing.toNat more
  have hpred := flat_pred_lt missing.toNat more hmNat
  have hcast : (((GoalAsk.flat missing.toNat (more + 1) - 1) * (more + 1) : Nat) : Int) =
      ((GoalAsk.flat missing.toNat (more + 1) : Int) - 1) * ((more : Int) + 1) := by
    rw [Int.natCast_mul]
    have h1 : ((GoalAsk.flat missing.toNat (more + 1) - 1 : Nat) : Int) =
        (GoalAsk.flat missing.toNat (more + 1) : Int) - 1 := by omega
    have h2 : ((more + 1 : Nat) : Int) = (more : Int) + 1 := by omega
    rw [h1, h2]
  generalize hlow : (GoalAsk.flat missing.toNat (more + 1) : Int) - 1 = low at hcast ⊢
  have hshort : debtFloor owed missing <
      debtAfterBy rate q low (debtFloor owed missing) 0 (debtStart owed missing) more := by
    have hflat := debtAfterBy_ge_flat rate q hq low (debtFloor owed missing) (by omega) more 0 (debtStart owed missing)
    unfold debtStart at hflat ⊢
    omega
  have henough := debtAfterBy_missing rate q (debtFloor owed missing) missing 0 more
  obtain ⟨a, b⟩ := GoalAsk.close_least
    (fun each => decide (debtAfterBy rate q each (debtFloor owed missing) 0 (debtStart owed missing) more ≤ debtFloor owed missing)) pick
    (fun x y hxy hx => by
      have := debtAfterBy_anti_payment rate q hq (debtFloor owed missing) hxy more 0 (debtStart owed missing)
      simp only [decide_eq_true_eq] at hx ⊢
      omega)
    missing.toNat low missing
    (by simp only [decide_eq_false_iff_not]; omega)
    (by simp only [decide_eq_true_eq]; exact henough)
    (by omega) (by omega)
  refine ⟨by simpa only [decide_eq_true_eq] using a, fun each hlt => ?_⟩
  have hf := b each hlt
  simp only [decide_eq_false_iff_not] at hf
  omega

/-- The first payment count, up to `limit`, after which the goal is reached. -/
def debtMonthsBy (rate : Nat → Nat) (q : Nat) (payment floor : Int) : Nat → Nat → Int → Option Nat
  | 0, _, _ => none
  | fuel + 1, m, owed =>
    let b := owed - payment
    if b ≤ floor then some (m + 1)
    else debtMonthsBy rate q payment floor fuel (m + 1) (b + debtInterest (rate (m + 1)) q b)

/-- **It is the first month in which nothing of the goal is left.** -/
theorem debtMonthsBy_some (rate : Nat → Nat) (q : Nat) (payment floor : Int) (fuel : Nat) :
    ∀ m owed k, debtMonthsBy rate q payment floor fuel m owed = some k →
      m < k ∧ debtAfterBy rate q payment floor m owed (k - m - 1) ≤ floor ∧
        ∀ j, j < k - m - 1 → floor < debtAfterBy rate q payment floor m owed j := by
  induction fuel with
  | zero => intro m o k h; simp [debtMonthsBy] at h
  | succ n ih =>
    intro m o k h
    unfold debtMonthsBy at h
    simp only at h
    split at h
    · simp only [Option.some.injEq] at h
      subst h
      have hsub : m + 1 - m - 1 = 0 := by omega
      rw [hsub]
      refine ⟨by omega, ?_, fun j hj => by omega⟩
      unfold debtAfterBy; omega
    · obtain ⟨h1, h2, h3⟩ := ih (m + 1) _ k h
      have hstep : k - m - 1 = (k - (m + 1) - 1) + 1 := by omega
      refine ⟨by omega, ?_, fun j hj => ?_⟩
      · rw [hstep]; unfold debtAfterBy; simp only
        split
        · omega
        · exact h2
      · cases j with
        | zero => unfold debtAfterBy; omega
        | succ i =>
          unfold debtAfterBy; simp only
          split
          · omega
          · exact h3 i (by omega)

end CashFlux.DebtGoal
