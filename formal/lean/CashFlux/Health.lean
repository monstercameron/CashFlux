/-
SPDX-License-Identifier: MIT

How much is missing until a figure of the health score is good.
Go: toReach and toStay in internal/healthscore.
-/
namespace CashFlux.Health

/-- What has to be added to `have_` to come to `percent` of `whole`. -/
def toReach (have_ : Int) (percent whole : Nat) : Int := ((whole * percent + 99) / 100 : Nat) - have_

/-- **It is enough.** -/
theorem reach_enough (have_ : Int) (percent whole : Nat) :
    (whole * percent : Nat) ≤ (have_ + toReach have_ percent whole) * 100 := by
  unfold toReach; omega

/-- **Nothing less is.** -/
theorem reach_least (have_ less : Int) (percent whole : Nat) (h : less < toReach have_ percent whole) :
    (have_ + less) * 100 < (whole * percent : Nat) := by
  unfold toReach at h; omega

/-- What has to be taken off `used` to stay within `percent` of `whole`. -/
def toStay (used : Int) (percent whole : Nat) : Int := used - (whole * percent / 100 : Nat)

/-- **It is enough.** -/
theorem stay_enough (used : Int) (percent whole : Nat) :
    (used - toStay used percent whole) * 100 ≤ (whole * percent : Nat) := by
  unfold toStay; omega

/-- **Nothing less is.** -/
theorem stay_least (used less : Int) (percent whole : Nat) (h : less < toStay used percent whole) :
    (whole * percent : Nat) < (used - less) * 100 := by
  unfold toStay at h; omega

/-- Something is missing exactly when the figure is not good. -/
theorem reach_pos (have_ : Int) (percent whole : Nat) :
    0 < toReach have_ percent whole ↔ have_ * 100 < (whole * percent : Nat) := by
  unfold toReach; omega

theorem stay_pos (used : Int) (percent whole : Nat) :
    0 < toStay used percent whole ↔ (whole * percent : Nat) < used * 100 := by
  unfold toStay; omega

end CashFlux.Health
