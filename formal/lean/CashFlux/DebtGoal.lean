/-
SPDX-License-Identifier: MIT

A goal that pays off a debt. What it has is worked out from the debt, so that no payment counts for the
goal and for the debt again (#734).
Go: paidOff and StillAsks in internal/goalplan/debt.go, Household.Saving in internal/safespend/debts.go.
-/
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

end CashFlux.DebtGoal
