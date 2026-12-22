/-
SPDX-License-Identifier: MIT

Paying off one debt: every month interest is added on what is owed, and then a payment is made.
Go: payoff.Amortize and payoff.LevelPayment.
-/
import CashFlux.Rounding

namespace CashFlux.Amortize

/-- A month's interest on a balance, at `p / q` a month. -/
def interest (p q balance : Nat) : Nat := roundNat (balance * p) q

/-- **More debt never costs less.** -/
theorem interest_mono (p q : Nat) {a b : Nat} (h : a ≤ b) : interest p q a ≤ interest p q b := by
  have : a * p ≤ b * p := Nat.mul_le_mul_right p h
  exact Nat.div_le_div_right (by omega)

/-- One payment: what was paid, how much of it was interest, and what is owed afterwards. -/
structure Row where
  paid : Nat
  interest : Nat
  left : Nat
  deriving DecidableEq, Repr

/-- What one payment takes off the balance. A payment that covers everything takes only what is
owed, and so does the last one of a loan with a term (`settle`). -/
def part (want interest balance : Nat) (last : Bool) : Nat :=
  if last || balance + interest ≤ want then balance else want - interest

/-- Pays `want` a month for at most the given number of months, until nothing is owed. -/
def pay (p q want : Nat) (settle : Bool) : Nat → Nat → List Row
  | 0, _ => []
  | n + 1, b =>
    if b = 0 then []
    else
      let i := interest p q b
      let off := part want i b (settle && n == 0)
      ⟨off + i, i, b - off⟩ :: pay p q want settle n (b - off)

/-- What is owed after all payments. -/
def left : List Row → Nat → Nat
  | [], b => b
  | r :: rest, _ => left rest r.left

theorem part_le (want i b : Nat) (last : Bool) (h : i < want) : part want i b last ≤ b := by
  unfold part
  split
  · exact Nat.le_refl _
  · rename_i h'
    simp only [Bool.or_eq_true, decide_eq_true_eq, not_or, Nat.not_le] at h'
    omega

theorem part_pos (want i b : Nat) (last : Bool) (h : i < want) (hb : 0 < b) : 0 < part want i b last := by
  unfold part; split <;> omega

/-- **The parts make the whole.** What is paid is the interest and what the debt went down by, to
the cent. A balance never goes below zero, because it is a natural number. -/
theorem pay_ties_out (p q want : Nat) (settle : Bool) (n : Nat) :
    ∀ b, interest p q b < want →
      ((pay p q want settle n b).map Row.paid).sum + left (pay p q want settle n b) b =
        b + ((pay p q want settle n b).map Row.interest).sum := by
  induction n with
  | zero => intro b _; simp [pay, left]
  | succ n ih =>
    intro b h
    unfold pay
    split
    · simp [left]
    · have hle := part_le want (interest p q b) b (settle && n == 0) h
      have := ih (b - part want (interest p q b) b (settle && n == 0))
        (Nat.lt_of_le_of_lt (interest_mono p q (by omega)) h)
      simp only [List.map_cons, List.sum_cons, left]
      omega

/-- **A payment is never more than was asked for**, except the last one of a loan with a term, which
takes the difference. -/
theorem pay_at_most (p q want : Nat) (n : Nat) :
    ∀ b, interest p q b < want → ∀ r ∈ pay p q want false n b, r.paid ≤ want := by
  induction n with
  | zero => intro b _ r hr; simp [pay] at hr
  | succ n ih =>
    intro b h r hr
    unfold pay at hr
    split at hr
    · simp at hr
    · simp only [List.mem_cons] at hr
      rcases hr with hr | hr
      · subst hr
        simp only [part, Bool.false_and, Bool.false_or, decide_eq_true_eq]
        split <;> omega
      · exact ih _ (Nat.lt_of_le_of_lt (interest_mono p q (by omega)) h) r hr

/-- **A loan with a term ends at zero.** -/
theorem pay_term_ends (p q want : Nat) (n : Nat) :
    ∀ b, 0 < n → left (pay p q want true n b) b = 0 := by
  induction n with
  | zero => intro b h; omega
  | succ n ih =>
    intro b _
    unfold pay
    split
    · simpa [left]
    · by_cases hn : n = 0
      · subst hn; simp [part, pay, left]
      · simp only [left]; exact ih _ (by omega)

/-- **A payment above the interest ends the debt**, whatever the balance and the rate. -/
theorem pay_ends (p q want : Nat) (settle : Bool) (n : Nat) :
    ∀ b, interest p q b < want → b ≤ n → left (pay p q want settle n b) b = 0 := by
  induction n with
  | zero => intro b _ h; simp [pay, left]; omega
  | succ n ih =>
    intro b h hn
    unfold pay
    split
    · simpa [left]
    · have hpos := part_pos want (interest p q b) b (settle && n == 0) h (by omega)
      simp only [left]
      exact ih _ (Nat.lt_of_le_of_lt (interest_mono p q (by omega)) h) (by omega)

/-- What is owed when only `want` is paid each month and the unpaid interest is added. -/
def after (p q want b : Nat) : Nat → Nat
  | 0 => b
  | n + 1 => after p q want b n + interest p q (after p q want b n) - want

/-- **A payment that does not exceed the interest never ends the debt**: at no time is less owed
than at the start. -/
theorem never_ends (p q want b : Nat) (h : want ≤ interest p q b) : ∀ n, b ≤ after p q want b n := by
  intro n
  induction n with
  | zero => exact Nat.le_refl _
  | succ n ih =>
    have := interest_mono p q ih
    unfold after
    omega

/-- The payment that ends a debt in exactly `months` equal payments, to the nearest minor unit, and
always above the first interest. Without interest it is the balance in equal parts, rounded up. -/
def level (p q months balance : Nat) : Nat :=
  if p = 0 then (balance + months - 1) / months
  else max (interest p q balance + 1)
    (roundNat (balance * p * (q + p) ^ months) (q * ((q + p) ^ months - q ^ months)))

/-- **It is above the interest**, so the debt goes down with every payment. -/
theorem level_above_interest (p q months balance : Nat) (hp : 0 < p) :
    interest p q balance < level p q months balance := by
  unfold level
  rw [ite_eq_right (by omega)]
  omega

/-- What is owed after `k` months without rounding, times `q ^ k` to stay in whole numbers. -/
def exact (p q b m : Int) : Nat → Int
  | 0 => b
  | k + 1 => exact p q b m k * (q + p) - m * q ^ (k + 1)

theorem exact_closed (p q b m : Int) (k : Nat) :
    p * exact p q b m k = p * b * (q + p) ^ k - m * q * ((q + p) ^ k - q ^ k) := by
  induction k with
  | zero => simp [exact]
  | succ k ih =>
    unfold exact
    rw [Int.pow_succ, Int.pow_succ]
    generalize (q + p) ^ k = x at *
    generalize q ^ k = y at *
    grind

/-- **The formula is the right one.** Before rounding, the payment that `level` rounds leaves nothing
after the last month. -/
theorem level_formula (p q b m : Int) (hp : p ≠ 0) (k : Nat)
    (h : m * (q * ((q + p) ^ k - q ^ k)) = b * p * (q + p) ^ k) : exact p q b m k = 0 := by
  have c := exact_closed p q b m k
  have z : p * exact p q b m k = 0 := by
    rw [c]; generalize (q + p) ^ k = x at *; generalize q ^ k = y at *; grind
  rcases Int.mul_eq_zero.mp z with h' | h'
  · exact absurd h' hp
  · exact h'

end CashFlux.Amortize
