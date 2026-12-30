/-
SPDX-License-Identifier: MIT

The cash of the coming months on Home: what there is today, and after everything that is known to come. What
matters is that a payment counts once, however and whenever somebody says that it was made.

Days count from today. Go: internal/kernel/dashboard/lists.go (`forecast`), which takes what is to come from
internal/kernelread/dues (`Book.Ahead`).
-/
namespace CashFlux.HomeAhead

/-- What is known of one payment. `openDue day` is a due date nobody dealt with, `marked` one that somebody
said was paid or skipped, `matched on` one that a transaction of a day pays, and `entered on` a transaction
that belongs to no due date. -/
inductive State where
  | openDue (day : Int)
  | marked
  | matched (on : Int)
  | entered (on : Int)
  deriving Repr, DecidableEq

structure Payment where
  state : State
  amount : Int
  deriving Repr, DecidableEq

/-- What a payment did to the balance of today: only a transaction does, up to today. -/
def inBalance (p : Payment) : Int :=
  match p.state with
  | .matched on | .entered on => if on ≤ 0 then p.amount else 0
  | .openDue _ | .marked => 0

/-- What it still does up to a day. Money that comes in is expected on its day and not waited for after it;
a bill that is late counts today. -/
def toCome (until_ : Int) (p : Payment) : Int :=
  match p.state with
  | .openDue day => if day ≤ until_ ∧ (0 ≤ day ∨ p.amount < 0) then p.amount else 0
  | .matched on | .entered on => if 0 < on ∧ on ≤ until_ then p.amount else 0
  | .marked => 0

def today (opening : Int) (payments : List Payment) : Int := opening + (payments.map inBalance).sum

def ahead (opening until_ : Int) (payments : List Payment) : Int :=
  today opening payments + (payments.map (toCome until_)).sum

/-- **Paying a bill early changes nothing about the cash of a later day**: today there is less, and the bill
is no longer to come. It holds for a transaction on any day up to that one. -/
theorem paying_early_changes_nothing_later (opening until_ day on amount : Int) (before after : List Payment)
    (hd : 0 ≤ day) (hu : day ≤ until_) (ho : on ≤ until_) :
    ahead opening until_ (before ++ ⟨.matched on, amount⟩ :: after)
      = ahead opening until_ (before ++ ⟨.openDue day, amount⟩ :: after) := by
  unfold ahead today
  simp only [List.map_append, List.map_cons, List.sum_append, List.sum_cons, inBalance, toCome]
  rw [ite_eq_left (show day ≤ until_ ∧ (0 ≤ day ∨ amount < 0) from ⟨hu, Or.inl hd⟩)]
  by_cases h : on ≤ 0
  · have h' : ¬ (0 < on ∧ on ≤ until_) := by omega
    simp only [h, h', ite_true, ite_false]; omega
  · have h' : 0 < on ∧ on ≤ until_ := by omega
    simp only [h, h', ite_true, ite_false, and_self]

/-- **What was marked as paid is not taken off again.** -/
theorem marked_counts_nowhere (opening until_ amount : Int) (rest : List Payment) :
    ahead opening until_ (⟨.marked, amount⟩ :: rest) = ahead opening until_ rest := by
  simp [ahead, today, inBalance, toCome]

/-- **Two of these days differ by what falls between them**, so nothing is counted in both. -/
theorem steps_add_up (opening a b : Int) (payments : List Payment) (h : 0 ≤ a) (hab : a ≤ b) :
    ahead opening b payments - ahead opening a payments
      = (payments.map fun p => match p.state with
          | .openDue day => if a < day ∧ day ≤ b then p.amount else 0
          | .matched on | .entered on => if a < on ∧ on ≤ b then p.amount else 0
          | .marked => 0).sum := by
  unfold ahead
  suffices hs : (payments.map (toCome b)).sum = (payments.map (toCome a)).sum
      + (payments.map fun p => match p.state with
          | .openDue day => if a < day ∧ day ≤ b then p.amount else 0
          | .matched on | .entered on => if a < on ∧ on ≤ b then p.amount else 0
          | .marked => 0).sum by omega
  induction payments with
  | nil => simp
  | cons p rest ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    obtain ⟨s, amount⟩ := p
    cases s <;> simp only [toCome] <;> repeat' split
    all_goals omega

end CashFlux.HomeAhead
