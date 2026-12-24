/-
SPDX-License-Identifier: MIT

What a request to an AI service costs, and what the monthly limit still allows.
Go: internal/aicost. Costs are counted in billionths of a dollar.
-/
namespace CashFlux.AssistantCost

/-- Billionths of a dollar in a cent. -/
def perCent : Nat := 10000000

/-- What `inTokens` and `outTokens` cost at a price for one token. -/
def cost (priceIn priceOut inTokens outTokens : Nat) : Nat := priceIn * inTokens + priceOut * outTokens

/-- A cost in cents, rounded up once. -/
def cents (c : Nat) : Nat := c / perCent + if c % perCent = 0 then 0 else 1

/-- **Never too little.** The cents that are shown cover the cost, by less than one cent more. -/
theorem cents_cover (c : Nat) : c ≤ cents c * perCent ∧ cents c * perCent < c + perCent := by
  have h := Nat.div_add_mod c perCent
  have hlt := Nat.mod_lt c (show perCent > 0 by decide)
  unfold cents perCent at *
  split <;> omega

/-- Nothing is shown for nothing, and only then. -/
theorem cents_zero (c : Nat) : cents c = 0 ↔ c = 0 := by
  have h := cents_cover c
  have h0 : cents 0 = 0 := by decide
  constructor
  · intro e; rw [e] at h; omega
  · intro e; rw [e]; exact h0

/-- **The most is the most.** An answer that is not longer than allowed, to a request that is not larger
than counted, costs no more than what was said before. -/
theorem at_most (pIn pOut : Nat) {i i' o o' : Nat} (hi : i ≤ i') (ho : o ≤ o') :
    cost pIn pOut i o ≤ cost pIn pOut i' o' :=
  Nat.add_le_add (Nat.mul_le_mul_left _ hi) (Nat.mul_le_mul_left _ ho)

theorem cents_mono {a b : Nat} (h : a ≤ b) : cents a ≤ cents b := by
  have ha := cents_cover a
  have hb := cents_cover b
  unfold perCent at *
  omega

/-- What remains of a limit, in cents rounded down. `opened` is kept free for requests on their way. -/
def left (limit booked opened : Nat) : Nat := (limit - (booked + opened)) / perCent

/-- What the page says is left can be spent. -/
theorem left_there (limit booked opened : Nat) (h : booked + opened ≤ limit) :
    booked + opened + left limit booked opened * perCent ≤ limit := by
  have := Nat.div_mul_le_self (limit - (booked + opened)) perCent
  unfold left
  omega

/-- A request is allowed when the most it can cost fits beside what is booked and what is open. -/
def allowed (limit booked opened atMost : Nat) : Bool := decide (booked < limit ∧ booked + opened + atMost ≤ limit)

/-- **The limit holds.** After an allowed request is made, and after it is booked at what it really cost,
what is booked and what is open together are still within the limit. -/
theorem limit_holds {limit booked opened atMost real : Nat} (h : allowed limit booked opened atMost = true) (hr : real ≤ atMost) :
    booked + (opened + atMost) ≤ limit ∧ (booked + real) + opened ≤ limit := by
  simp only [allowed, decide_eq_true_eq] at h
  omega

end CashFlux.AssistantCost
