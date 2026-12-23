/-
SPDX-License-Identifier: MIT

Where the money went that was kept. Go: internal/kernel/reports, parts.

Everything that came in or went out is booked on an account of one of four places, and a transfer takes
one value from one place to another. The four places are added up one by one. They come to what was
kept, whatever the transfers are worth, also when only one side of one is known.
-/

namespace CashFlux.Kept

/-- The kinds of accounts that Reports tells apart. -/
inductive Place
  | accounts
  | debts
  | savings
  | things
  deriving DecidableEq

/-- What an amount booked in `q` adds to `p`. -/
def share (p q : Place) (v : Int) : Int := if p = q then v else 0

/-- What came in less what went out in a place. -/
def booked (p : Place) : List (Place × Int) → Int
  | [] => 0
  | (q, v) :: rest => share p q v + booked p rest

/-- What transfers brought to a place, less what they took from it. -/
def moved (p : Place) : List (Place × Place × Int) → Int
  | [] => 0
  | (src, dst, v) :: rest => share p dst v - share p src v + moved p rest

/-- What was kept: all that came in less all that went out. -/
def kept : List (Place × Int) → Int
  | [] => 0
  | (_, v) :: rest => v + kept rest

def part (p : Place) (entries : List (Place × Int)) (moves : List (Place × Place × Int)) : Int :=
  booked p entries + moved p moves

theorem share_all (q : Place) (v : Int) :
    share .accounts q v + share .debts q v + share .savings q v + share .things q v = v := by
  cases q <;> simp [share]

theorem booked_all (entries : List (Place × Int)) :
    booked .accounts entries + booked .debts entries + booked .savings entries + booked .things entries
      = kept entries := by
  induction entries with
  | nil => simp [booked, kept]
  | cons e rest ih =>
    obtain ⟨q, v⟩ := e
    have := share_all q v
    simp only [booked, kept]
    omega

theorem moved_all (moves : List (Place × Place × Int)) :
    moved .accounts moves + moved .debts moves + moved .savings moves + moved .things moves = 0 := by
  induction moves with
  | nil => simp [moved]
  | cons m rest ih =>
    obtain ⟨src, dst, v⟩ := m
    have := share_all src v
    have := share_all dst v
    simp only [moved]
    omega

/-- **The parts are what was kept**, to the cent. -/
theorem parts_are_kept (entries : List (Place × Int)) (moves : List (Place × Place × Int)) :
    part .accounts entries moves + part .debts entries moves + part .savings entries moves
      + part .things entries moves = kept entries := by
  have := booked_all entries
  have := moved_all moves
  unfold part
  omega

/-- **A transfer that comes back** is as if it had never been. -/
theorem there_and_back (p src dst : Place) (v : Int) (rest : List (Place × Place × Int)) :
    moved p ((src, dst, v) :: (dst, src, v) :: rest) = moved p rest := by
  simp only [moved]
  omega

/-- **A card that is paid in full** has paid off nothing: what was bought with it and what was paid for it
cancel out. -/
theorem card_paid_in_full (v : Int) :
    part .debts [(.debts, -v)] [(.accounts, .debts, v)] = 0 := by
  simp [part, booked, moved, share]
  try omega

end CashFlux.Kept
