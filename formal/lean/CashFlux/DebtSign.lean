/-
SPDX-License-Identifier: MIT

Rewriting a debt that stores what is owed as a positive number, so that a charge is negative on
every account. Go: debtsign.Convert.
-/
namespace CashFlux.DebtSign

/-- How a row was booked: the way the account stores amounts (a charge is positive), as money in or
out (a charge is negative, which lowered the debt), or as a correction that made the balance what
somebody said it was. -/
inductive Booking where
  | asStored
  | asFlow
  | correction
  deriving DecidableEq, Repr

structure Row where
  kind : Booking
  amount : Int
  deriving DecidableEq, Repr

/-- What the rows add to the stored balance. -/
def sum (rows : List Row) : Int := (rows.map Row.amount).sum

/-- The new amount of a row, given the balance a person saw after it and the new balance before it. -/
def rebook (was now : Int) (r : Row) : Int :=
  match r.kind with
  | .asStored => -r.amount
  | .asFlow => r.amount
  | .correction => was - now

/-- The new amounts. `was` is the balance a person saw so far and `now` the new one. -/
def go (was now : Int) : List Row → List Int
  | [] => []
  | r :: rest =>
    let amount := rebook (was - r.amount) now r
    amount :: go (was - r.amount) (now + amount) rest

/-- A debt with its rows in the order they count. `owed` is set while it stores debt as positive. -/
structure Debt where
  owed : Bool
  opening : Int
  rows : List Row

/-- The balance as a person reads it: money owed is negative. -/
def shown (d : Debt) : Int := if d.owed then -(d.opening + sum d.rows) else d.opening + sum d.rows

def withAmounts : List Row → List Int → List Row
  | r :: rows, a :: amounts => { r with amount := a } :: withAmounts rows amounts
  | _, _ => []

def convert (d : Debt) : Debt :=
  if d.owed then
    { owed := false, opening := -d.opening, rows := withAmounts d.rows (go (-d.opening) (-d.opening) d.rows) }
  else d

/-- **Converting twice is the same as converting once.** -/
theorem convert_twice (d : Debt) : convert (convert d) = convert d := by
  unfold convert
  cases h : d.owed <;> simp [h]

theorem sum_withAmounts (rows : List Row) : ∀ was now, sum (withAmounts rows (go was now rows)) = (go was now rows).sum := by
  induction rows with
  | nil => intro was now; simp [go, withAmounts, sum]
  | cons r rest ih =>
    intro was now
    have h := ih (was - r.amount) (now + rebook (was - r.amount) now r)
    simp only [go, withAmounts, sum, List.map_cons, List.sum_cons] at *
    omega

theorem go_confirmed (c : Row) (hc : c.kind = .correction) (rows : List Row) :
    ∀ was now, now + (go was now (rows ++ [c])).sum = was - sum (rows ++ [c]) := by
  induction rows with
  | nil =>
    intro was now
    simp only [List.nil_append, go, rebook, hc, sum, List.map_cons, List.map_nil, List.sum_cons, List.sum_nil]
    omega
  | cons r rest ih =>
    intro was now
    have h := ih (was - r.amount) (now + rebook (was - r.amount) now r)
    simp only [List.cons_append, go, sum, List.map_cons, List.sum_cons] at *
    omega

/-- **A confirmed balance never changes.** After a correction the account shows what it showed
before the conversion, whatever was wrong in the rows up to there. -/
theorem convert_keeps_confirmed (opening : Int) (rows : List Row) (c : Row) (hc : c.kind = .correction) :
    shown (convert ⟨true, opening, rows ++ [c]⟩) = shown ⟨true, opening, rows ++ [c]⟩ := by
  have h := go_confirmed c hc rows (-opening) (-opening)
  simp only [convert, shown, ite_true, Bool.false_eq_true, ite_false, sum_withAmounts] at *
  omega

/-- What comes later does not reach back: the rows up to any point are converted as if they were
all there is. With the theorem above, every confirmed balance stays, not only the last. -/
theorem go_prefix (rows later : List Row) :
    ∀ was now, (go was now (rows ++ later)).take rows.length = go was now rows := by
  induction rows with
  | nil => intro was now; simp [go]
  | cons r rest ih => intro was now; simp [go, ih]

theorem go_steady (rows : List Row) (h : ∀ r ∈ rows, r.kind ≠ .asFlow) :
    ∀ was, was + (go was was rows).sum = was - sum rows := by
  induction rows with
  | nil => intro was; simp [go, sum]
  | cons r rest ih =>
    intro was
    have hr := h r List.mem_cons_self
    have value : rebook (was - r.amount) was r = -r.amount := by
      cases hk : r.kind with
      | asStored => simp only [rebook, hk]
      | asFlow => exact absurd hk hr
      | correction => simp only [rebook, hk]; omega
    have step : was + rebook (was - r.amount) was r = was - r.amount := by omega
    have later := ih (fun q hq => h q (List.mem_cons_of_mem _ hq)) (was - r.amount)
    simp only [go, List.sum_cons]
    rw [step, value]
    simp only [sum, List.map_cons, List.sum_cons] at *
    omega

/-- **An account without rows typed by hand keeps its balance.** -/
theorem convert_keeps_balance (opening : Int) (rows : List Row) (h : ∀ r ∈ rows, r.kind ≠ .asFlow) :
    shown (convert ⟨true, opening, rows⟩) = shown ⟨true, opening, rows⟩ := by
  have := go_steady rows h (-opening)
  simp only [convert, shown, ite_true, Bool.false_eq_true, ite_false, sum_withAmounts] at *
  omega

/-- **A charge typed by hand raises the debt afterwards.** It is off by twice its amount before,
once because the debt went down and once because it did not go up. -/
theorem convert_typed (opening charge : Int) :
    shown (convert ⟨true, opening, [⟨.asFlow, -charge⟩]⟩) = -opening - charge ∧
      shown ⟨true, opening, [⟨.asFlow, -charge⟩]⟩ = -opening + charge := by
  constructor <;> simp [convert, shown, sum, withAmounts, go, rebook] <;> omega

end CashFlux.DebtSign
