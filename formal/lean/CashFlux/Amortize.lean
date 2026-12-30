/-
SPDX-License-Identifier: MIT

Paying off one debt: every month interest is added on what is owed, and then a payment is made.
Go: payoff.Amortize, payoff.LevelPayment and payoff.RoundingAtMost. The rates that begin later are those of
repay.Terms.Later.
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

/-! ### The last payment

A lender rounds the level payment to the nearest unit, and the last payment takes the rest. How much
that can be: each month's interest and the payment are at most half a unit off, and both go on to
earn interest until the end. -/

/-- What is owed after one month in which exactly `want` is paid. Below zero is what was paid too
much, and it earns interest as a debt does. -/
def step (p q want : Nat) (b : Int) : Int := b + round (b * p) q - want

/-- What is owed after `k` such months. -/
def steps (p q want : Nat) (b : Int) : Nat → Int
  | 0 => b
  | k + 1 => step p q want (steps p q want b k)

/-- What rounding can add up to in `k` months, times `q ^ k` to stay in whole numbers: the sum of
`(1 + p / q) ^ j` for each month `j`. Go: payoff.RoundingAtMost. -/
def drift (p q : Int) : Nat → Int
  | 0 => 0
  | k + 1 => drift p q k * (q + p) + q ^ (k + 1)

/-- It is the usual formula `((1 + r) ^ k - 1) / r`. -/
theorem drift_closed (p q : Int) (k : Nat) : p * drift p q k = q * ((q + p) ^ k - q ^ k) := by
  induction k with
  | zero => simp [drift]
  | succ k ih =>
    unfold drift
    rw [Int.pow_succ, Int.pow_succ]
    generalize (q + p) ^ k = x at *
    generalize q ^ k = y at *
    grind

theorem power_nonneg (q k : Nat) : (0 : Int) ≤ (q : Int) ^ k := by
  induction k with
  | zero => simp
  | succ k ih => rw [Int.pow_succ]; exact Int.mul_nonneg ih (by omega)

/-- Rounding the interest of each month moves what is owed by at most half of `drift`. -/
theorem steps_error (p q want : Nat) (hq : 0 < q) (b : Int) (k : Nat) :
    2 * ((q : Int) ^ k * steps p q want b k - exact p q b want k) ≤ drift p q k ∧
      -(drift p q k) ≤ 2 * ((q : Int) ^ k * steps p q want b k - exact p q b want k) := by
  induction k with
  | zero => simp [steps, exact, drift]
  | succ k ih =>
    obtain ⟨h1, h2⟩ := round_accurate (steps p q want b k * p) q hq
    have hp := power_nonneg q k
    have s : (0 : Int) ≤ (q : Int) + p := by omega
    have e1 := Int.mul_le_mul_of_nonneg_left h1 hp
    have e2 := Int.mul_le_mul_of_nonneg_left h2 hp
    have i1 := Int.mul_le_mul_of_nonneg_right ih.1 s
    have i2 := Int.mul_le_mul_of_nonneg_right ih.2 s
    simp only [steps, step, exact, drift]
    rw [Int.pow_succ]
    generalize round (steps p q want b k * p) q = i at *
    generalize steps p q want b k = x at *
    generalize (q : Int) ^ k = y at *
    generalize exact p q b want k = c at *
    generalize drift p q k = d at *
    have whole : 2 * (y * q * (x + i - want) - (c * (q + p) - want * (y * q))) =
        2 * (y * x - c) * (q + p) + y * (2 * (i * q - x * p)) := by grind
    have low : -(d * (q + p) + y * q) = -d * (q + p) + y * -(q : Int) := by grind
    rw [whole, low]
    exact ⟨Int.add_le_add i1 e1, Int.add_le_add i2 e2⟩

/-- Rounding the payment to the nearest unit moves it by at most the other half. -/
theorem exact_small (p q b want n : Nat) (hp : 0 < p)
    (h1 : 2 * ((want : Int) * (q * ((q + p) ^ n - q ^ n)) - b * p * (q + p) ^ n) ≤ q * ((q + p) ^ n - q ^ n))
    (h2 : -(q * ((q + p) ^ n - q ^ n) : Int) ≤ 2 * ((want : Int) * (q * ((q + p) ^ n - q ^ n)) - b * p * (q + p) ^ n)) :
    2 * exact p q b want n ≤ drift p q n ∧ -(drift p q n) ≤ 2 * exact p q b want n := by
  have c := exact_closed p q b want n
  have d := drift_closed p q n
  have hp' : (0 : Int) < p := by omega
  generalize exact (p : Int) q b want n = e at *
  generalize drift (p : Int) q n = g at *
  generalize ((q : Int) + p) ^ n = x at *
  generalize (q : Int) ^ n = y at *
  have twice : (p : Int) * (2 * e) = -(2 * (want * (q * (x - y)) - b * p * x)) := by grind
  have less : (p : Int) * -g = -(q * (x - y)) := by grind
  constructor
  · refine Int.le_of_mul_le_mul_left ?_ hp'
    rw [twice, d]; omega
  · refine Int.le_of_mul_le_mul_left ?_ hp'
    rw [twice, less]; omega

/-- **What is left after the last level payment is at most what rounding adds up to.** -/
theorem rest_small (p q b want n : Nat) (hp : 0 < p) (hq : 0 < q)
    (h1 : 2 * ((want : Int) * (q * ((q + p) ^ n - q ^ n)) - b * p * (q + p) ^ n) ≤ q * ((q + p) ^ n - q ^ n))
    (h2 : -(q * ((q + p) ^ n - q ^ n) : Int) ≤ 2 * ((want : Int) * (q * ((q + p) ^ n - q ^ n)) - b * p * (q + p) ^ n)) :
    (q : Int) ^ n * steps p q want b n ≤ drift p q n ∧ -(drift p q n) ≤ (q : Int) ^ n * steps p q want b n := by
  have a := steps_error p q want hq b n
  have c := exact_small p q b want n hp h1 h2
  constructor <;> omega

/-- The last payment of a schedule. -/
def lastPaid : List Row → Nat → Nat
  | [], paid => paid
  | r :: rest, _ => lastPaid rest r.paid

theorem round_interest (p q b : Nat) : round ((b : Int) * p) q = interest p q b := by
  unfold round interest
  rw [← Int.natCast_mul, ite_eq_right (by omega), Int.natAbs_natCast]

theorem steps_succ (p q want : Nat) (b : Int) (k : Nat) :
    steps p q want b (k + 1) = steps p q want (step p q want b) k := by
  induction k with
  | zero => rfl
  | succ k ih => exact congrArg (step p q want) ih

/-- **While something is left before each payment, there are as many payments as the term has
months, and the last one is the level payment and what is left after it.** -/
theorem pay_runs (p q want : Nat) (n : Nat) :
    ∀ (b x : Nat), interest p q b < want → (∀ k, k < n + 1 → 0 < steps p q want b k) →
      (pay p q want true (n + 1) b).length = n + 1 ∧
        (lastPaid (pay p q want true (n + 1) b) x : Int) = steps p q want b (n + 1) + want := by
  induction n with
  | zero =>
    intro b x _ h
    have h0 : (0 : Int) < b := h 0 (by omega)
    have r := round_interest p q b
    have e : pay p q want true (0 + 1) b = [⟨b + interest p q b, interest p q b, b - b⟩] := by
      conv => lhs; unfold pay
      rw [ite_eq_right (by omega)]
      simp [part, pay]
    rw [e]
    refine ⟨rfl, ?_⟩
    have s : steps p q want b (0 + 1) = b + round ((b : Int) * p) q - want := rfl
    rw [s, r]
    show ((b + interest p q b : Nat) : Int) = b + interest p q b - want + want
    omega
  | succ n ih =>
    intro b x hi h
    have h0 : (0 : Int) < b := h 0 (by omega)
    have h1 : (0 : Int) < b + round ((b : Int) * p) q - want := h 1 (by omega)
    have r := round_interest p q b
    rw [r] at h1
    have off : part want (interest p q b) b false = want - interest p q b := by
      unfold part
      rw [ite_eq_right]
      simp only [Bool.false_or, decide_eq_true_eq]
      omega
    have next : ((b - (want - interest p q b) : Nat) : Int) = step p q want b := by
      unfold step; rw [r]; omega
    have less : interest p q (b - (want - interest p q b)) < want :=
      Nat.lt_of_le_of_lt (interest_mono p q (by omega)) hi
    have rest := ih (b - (want - interest p q b)) (want - interest p q b + interest p q b) less (by
      intro k hk
      rw [next, ← steps_succ]
      exact h (k + 1) (by omega))
    rw [next, ← steps_succ] at rest
    have e : pay p q want true (n + 1 + 1) b =
        ⟨want - interest p q b + interest p q b, interest p q b, b - (want - interest p q b)⟩ ::
          pay p q want true (n + 1) (b - (want - interest p q b)) := by
      conv => lhs; unfold pay
      rw [ite_eq_right (by omega)]
      show (⟨part want (interest p q b) b false + interest p q b, interest p q b,
          b - part want (interest p q b) b false⟩ ::
        pay p q want true (n + 1) (b - part want (interest p q b) b false) : List Row) = _
      rw [off]
    rw [e]
    exact ⟨congrArg (· + 1) rest.1, rest.2⟩

theorem step_past_zero (p q want : Nat) (hq : 0 < q) (b : Int) (h : b ≤ 0) : step p q want b ≤ -(want : Int) := by
  have below : b * p ≤ 0 * (q : Int) := by
    have := Int.mul_le_mul_of_nonneg_right h (show (0 : Int) ≤ p by omega)
    omega
  have r := round_mono q below
  rw [round_exact 0 q hq] at r
  unfold step
  omega

/-- Once nothing is owed, a whole payment too much was made by the end of the next month. -/
theorem steps_past_zero (p q want : Nat) (hq : 0 < q) (b : Int) (k : Nat) (h : steps p q want b k ≤ 0) (j : Nat) :
    steps p q want b (k + j + 1) ≤ -(want : Int) := by
  induction j with
  | zero => exact step_past_zero p q want hq (steps p q want b k) h
  | succ j ih => exact step_past_zero p q want hq (steps p q want b (k + j + 1)) (by omega)

/-- **A level payment above what rounding adds up to is paid in every month of the term, and the
last payment differs from it by at most that.** `want` is the exact payment rounded to the nearest
unit, which is what `h1` and `h2` say; `level_nearest` gives them. -/
theorem last_payment (p q b want n x : Nat) (hp : 0 < p) (hq : 0 < q) (hi : interest p q b < want)
    (h1 : 2 * ((want : Int) * (q * ((q + p) ^ (n + 1) - q ^ (n + 1))) - b * p * (q + p) ^ (n + 1)) ≤ q * ((q + p) ^ (n + 1) - q ^ (n + 1)))
    (h2 : -(q * ((q + p) ^ (n + 1) - q ^ (n + 1)) : Int) ≤ 2 * ((want : Int) * (q * ((q + p) ^ (n + 1) - q ^ (n + 1))) - b * p * (q + p) ^ (n + 1)))
    (enough : drift p q (n + 1) < (q : Int) ^ (n + 1) * want) :
    (pay p q want true (n + 1) b).length = n + 1 ∧
      (q : Int) ^ (n + 1) * (lastPaid (pay p q want true (n + 1) b) x - want) ≤ drift p q (n + 1) ∧
      -(drift p q (n + 1)) ≤ (q : Int) ^ (n + 1) * (lastPaid (pay p q want true (n + 1) b) x - want) := by
  have small := rest_small p q b want (n + 1) hp hq h1 h2
  have owes : ∀ k, k < n + 1 → 0 < steps p q want b k := by
    intro k hk
    apply Int.not_le.mp
    intro past
    have e : n + 1 = k + (n - k) + 1 := by omega
    have low := steps_past_zero p q want hq b k past (n - k)
    rw [← e] at low
    have m := Int.mul_le_mul_of_nonneg_left low (power_nonneg q (n + 1))
    rw [Int.mul_neg] at m
    omega
  have run := pay_runs p q want n b x hi owes
  have d : (lastPaid (pay p q want true (n + 1) b) x : Int) - want = steps p q want b (n + 1) := by omega
  rw [d]
  exact ⟨run.1, small⟩

/-- The payment of a term is the nearest to the exact one, unless that is not above the interest. -/
theorem level_nearest (p q n b : Nat) (hp : 0 < p) (hq : 0 < q) (hn : 0 < n)
    (above : interest p q b < roundNat (b * p * (q + p) ^ n) (q * ((q + p) ^ n - q ^ n))) :
    2 * ((level p q n b : Int) * (q * ((q + p) ^ n - q ^ n)) - b * p * (q + p) ^ n) ≤ q * ((q + p) ^ n - q ^ n) ∧
      -(q * ((q + p) ^ n - q ^ n) : Int) ≤ 2 * ((level p q n b : Int) * (q * ((q + p) ^ n - q ^ n)) - b * p * (q + p) ^ n) := by
  have more : q ^ n < (q + p) ^ n := Nat.pow_lt_pow_left (by omega) (by omega)
  have pos : 0 < q * ((q + p) ^ n - q ^ n) := Nat.mul_pos hq (by omega)
  have l : level p q n b = roundNat (b * p * (q + p) ^ n) (q * ((q + p) ^ n - q ^ n)) := by
    unfold level
    rw [ite_eq_right (by omega)]
    omega
  obtain ⟨r1, r2⟩ := roundNat_bounds (b * p * (q + p) ^ n) (q * ((q + p) ^ n - q ^ n)) pos
  rw [← l] at r1 r2
  have apart : (((q + p) ^ n - q ^ n : Nat) : Int) = (((q + p) ^ n : Nat) : Int) - ((q ^ n : Nat) : Int) := by omega
  have d : ((q * ((q + p) ^ n - q ^ n) : Nat) : Int) = (q : Int) * (((q : Int) + p) ^ n - (q : Int) ^ n) := by
    rw [Int.natCast_mul, apart, Int.natCast_pow, Int.natCast_pow, Int.natCast_add]
  have a : ((b * p * (q + p) ^ n : Nat) : Int) = (b : Int) * p * ((q : Int) + p) ^ n := by
    rw [Int.natCast_mul, Int.natCast_mul, Int.natCast_pow, Int.natCast_add]
  rw [← d, ← a]
  generalize q * ((q + p) ^ n - q ^ n) = m at *
  generalize b * p * (q + p) ^ n = t at *
  generalize level p q n b = v at *
  have e : 2 * m * v = 2 * (v * m) := by rw [Nat.mul_assoc, Nat.mul_comm m]
  rw [e] at r1 r2
  have c : (v : Int) * (m : Int) = ((v * m : Nat) : Int) := (Int.natCast_mul v m).symm
  rw [c]
  constructor <;> omega

/-- Without interest every payment takes its part of the balance. -/
theorem steps_free (q want : Nat) (hq : 0 < q) (b : Int) (k : Nat) :
    steps 0 q want b k = b - k * want := by
  induction k with
  | zero =>
    show b = b - ((0 : Nat) : Int) * want
    omega
  | succ k ih =>
    have nothing : steps 0 q want b k * ((0 : Nat) : Int) = 0 * (q : Int) := by omega
    have more : ((k + 1 : Nat) : Int) = k + 1 := by omega
    show steps 0 q want b k + round (steps 0 q want b k * ((0 : Nat) : Int)) q - want = _
    rw [nothing, round_exact 0 q hq, ih, more, Int.add_mul, Int.one_mul]
    omega

/-- **Without interest** the balance is paid in equal parts that are rounded up, and the last one is
smaller by less than a unit for each month. -/
theorem last_payment_free (q b want n x : Nat) (hq : 0 < q)
    (h1 : b ≤ (n + 1) * want) (h2 : (n + 1) * want < b + (n + 1)) (enough : n + 1 ≤ want) :
    (pay 0 q want true (n + 1) b).length = n + 1 ∧
      lastPaid (pay 0 q want true (n + 1) b) x ≤ want ∧ want < lastPaid (pay 0 q want true (n + 1) b) x + (n + 1) := by
  have none : interest 0 q b = 0 := by
    unfold interest roundNat
    exact Nat.div_eq_of_lt (by omega)
  have parts : (n + 1) * want = n * want + want := Nat.succ_mul n want
  have owes : ∀ k, k < n + 1 → 0 < steps 0 q want b k := by
    intro k hk
    have before : k * want ≤ n * want := Nat.mul_le_mul_right want (by omega)
    rw [steps_free q want hq, ← Int.natCast_mul]
    omega
  have run := pay_runs 0 q want n b x (by omega) owes
  have rest := run.2
  rw [steps_free q want hq, ← Int.natCast_mul] at rest
  exact ⟨run.1, by omega, by omega⟩

/-! ### A rate that changes on the way

A rate can begin on a day that is still to come. Each payment is charged the rate of its own day. A
payment that somebody recorded stays; one that follows from the term is worked out again with every new
rate, for what is owed then and the payments that are left. -/

/-- The rate and the payment with which payment `k` begins, when `n` payments are left. -/
def begins (q extra : Nat) (settle : Bool) (changes : Nat → Option Nat) (k n p want b : Nat) : Nat × Nat :=
  match changes k with
  | none => (p, want)
  | some r => (r, if settle then level r q n b + extra else want)

/-- Pays like `pay`, from payment `k` on. What is owed can grow while the payment is below the interest. -/
def payLater (q extra : Nat) (settle : Bool) (changes : Nat → Option Nat) :
    Nat → Nat → Nat → Nat → Nat → List Row
  | 0, _, _, _, _ => []
  | n + 1, k, p, want, b =>
    if b = 0 then []
    else
      let now := begins q extra settle changes k (n + 1) p want b
      let i := interest now.1 q b
      let paid := if settle && n == 0 || b + i ≤ now.2 then b + i else now.2
      ⟨paid, i, b + i - paid⟩ :: payLater q extra settle changes n (k + 1) now.1 now.2 (b + i - paid)

/-- **The parts make the whole**, whatever the rate does and also while what is owed grows. -/
theorem payLater_ties_out (q extra : Nat) (settle : Bool) (changes : Nat → Option Nat) (n : Nat) :
    ∀ k p want b,
      ((payLater q extra settle changes n k p want b).map Row.paid).sum +
          left (payLater q extra settle changes n k p want b) b =
        b + ((payLater q extra settle changes n k p want b).map Row.interest).sum := by
  induction n with
  | zero => intro k p want b; simp [payLater, left]
  | succ n ih =>
    intro k p want b
    unfold payLater
    split
    · simp [left]
    · simp only [List.map_cons, List.sum_cons, left]
      generalize begins q extra settle changes k (n + 1) p want b = now
      have := ih (k + 1) now.1 now.2 (b + interest now.1 q b -
        if (settle && n == 0 || decide (b + interest now.1 q b ≤ now.2)) = true then b + interest now.1 q b else now.2)
      split at this <;> rename_i h
      · simp only [h, ↓reduceIte]
        omega
      · simp only [h]
        simp only [Bool.or_eq_true, decide_eq_true_eq, not_or, Nat.not_le] at h
        simp only [Bool.false_eq_true, ↓reduceIte]
        omega

/-- **Without a new rate it is the schedule from above**, so everything proved there holds. -/
theorem payLater_constant (q extra : Nat) (settle : Bool) (changes : Nat → Option Nat) (n : Nat) :
    ∀ k p want b, (∀ j, k ≤ j → changes j = none) → interest p q b < want →
      payLater q extra settle changes n k p want b = pay p q want settle n b := by
  induction n with
  | zero => intro k p want b _ _; rfl
  | succ n ih =>
    intro k p want b none' h
    unfold payLater pay
    split
    · rfl
    · have now : begins q extra settle changes k (n + 1) p want b = (p, want) := by
        unfold begins; rw [none' k (Nat.le_refl k)]
      simp only [now, part]
      have hrow : ∀ c : Bool, (if (c || decide (b + interest p q b ≤ want)) = true then b + interest p q b else want) =
          (if (c || decide (b + interest p q b ≤ want)) = true then b else want - interest p q b) + interest p q b := by
        intro c; split <;> omega
      rw [hrow]
      have hleft : ∀ off, b + interest p q b - (off + interest p q b) = b - off := by intro off; omega
      rw [hleft]
      congr 1
      exact ih (k + 1) p want _ (fun j hj => none' j (by omega))
        (Nat.lt_of_le_of_lt (interest_mono p q (by omega)) h)

/-- **A loan with a term still ends with it.** -/
theorem payLater_term_ends (q extra : Nat) (changes : Nat → Option Nat) (n : Nat) :
    ∀ k p want b, 0 < n → left (payLater q extra true changes n k p want b) b = 0 := by
  induction n with
  | zero => intro k p want b h; omega
  | succ n ih =>
    intro k p want b _
    unfold payLater
    split
    · simpa [left]
    · by_cases hn : n = 0
      · subst hn; simp [payLater, left]
      · simp only [left]; exact ih _ _ _ _ (by omega)

/-- **A payment above the interest ends the debt** once the rate changes no more. -/
theorem payLater_ends (q extra : Nat) (settle : Bool) (changes : Nat → Option Nat) (n k p want b : Nat)
    (last : ∀ j, k ≤ j → changes j = none) (h : interest p q b < want) (hn : b ≤ n) :
    left (payLater q extra settle changes n k p want b) b = 0 := by
  rw [payLater_constant q extra settle changes n k p want b last h]
  exact pay_ends p q want settle n b h hn

/-- **One that does not exceed it never does**: at no later time is less owed. So the schedule can stop
at the first payment after the last change, and say so. -/
theorem payLater_never_ends (q extra : Nat) (changes : Nat → Option Nat) (n : Nat) :
    ∀ k p want b, (∀ j, k ≤ j → changes j = none) → want ≤ interest p q b →
      b ≤ left (payLater q extra false changes n k p want b) b := by
  induction n with
  | zero => intro k p want b _ _; exact Nat.le_refl _
  | succ n ih =>
    intro k p want b none' h
    unfold payLater
    split
    · exact Nat.le_refl _
    · rename_i hb
      have now : begins q extra false changes k (n + 1) p want b = (p, want) := by
        unfold begins; rw [none' k (Nat.le_refl k)]
      have more : ¬ (b + interest p q b ≤ want) := by omega
      simp only [now, left, Bool.false_and, Bool.false_or, more, decide_false, Bool.false_eq_true, ↓reduceIte]
      have up : b ≤ b + interest p q b - want := by omega
      exact Nat.le_trans up (ih (k + 1) p want _ (fun j hj => none' j (by omega))
        (Nat.le_trans h (interest_mono p q up)))

/-- Counting the payments from another one on only moves the changes. -/
theorem payLater_shift (q extra : Nat) (settle : Bool) (changes : Nat → Option Nat) (m n : Nat) :
    ∀ k p want b, payLater q extra settle changes n (m + k) p want b =
      payLater q extra settle (fun j => changes (m + j)) n k p want b := by
  induction n with
  | zero => intro k p want b; rfl
  | succ n ih =>
    intro k p want b
    have now : begins q extra settle (fun j => changes (m + j)) k (n + 1) p want b =
        begins q extra settle changes (m + k) (n + 1) p want b := rfl
    unfold payLater
    rw [now]
    split
    · rfl
    · simp only
      congr 1
      exact ih (k + 1) _ _ _

/-- What is left of a schedule after some payments is a schedule from there on. A recorded payment is
still the same. -/
theorem payLater_drop (q extra : Nat) (settle : Bool) (changes : Nat → Option Nat) (m n : Nat) :
    ∀ k p want b, ∃ p' want', (settle = false → want' = want) ∧
      (payLater q extra settle changes (m + n) k p want b).drop m =
        payLater q extra settle changes n (k + m) p' want'
          (left ((payLater q extra settle changes (m + n) k p want b).take m) b) := by
  induction m with
  | zero => intro k p want b; exact ⟨p, want, fun _ => rfl, by simp [left]⟩
  | succ m ih =>
    intro k p want b
    have e : m + 1 + n = (m + n) + 1 := by omega
    rw [e]
    by_cases hb : b = 0
    · refine ⟨p, want, fun _ => rfl, ?_⟩
      have none' : ∀ f j x y, payLater q extra settle changes f j x y 0 = [] := by
        intro f j x y; cases f <;> simp [payLater]
      subst hb
      simp [none', left]
    · let now := begins q extra settle changes k (m + n + 1) p want b
      let i := interest now.1 q b
      let paid := if settle && m + n == 0 || b + i ≤ now.2 then b + i else now.2
      have step : payLater q extra settle changes (m + n + 1) k p want b =
          ⟨paid, i, b + i - paid⟩ :: payLater q extra settle changes (m + n) (k + 1) now.1 now.2 (b + i - paid) := by
        conv => lhs; unfold payLater
        rw [ite_eq_right hb]
      obtain ⟨p', want', same, rest⟩ := ih (k + 1) now.1 now.2 (b + i - paid)
      refine ⟨p', want', ?_, ?_⟩
      · intro free
        rw [same free]
        show (begins q extra settle changes k (m + n + 1) p want b).2 = want
        unfold begins
        cases changes k with
        | none => rfl
        | some r => simp [free]
      · rw [step, List.drop_succ_cons, List.take_succ_cons, left, rest]
        have at' : k + 1 + m = k + (m + 1) := by omega
        rw [at']

/-- **The day on which a debt ends does not jump when a new rate begins.** Of a schedule worked out
before, what is left on that day is the schedule worked out on that day: from what is owed then, with the
new rate, the changes after it, and the payment that was recorded or follows from the term. -/
theorem payLater_no_jump (q extra : Nat) (settle : Bool) (changes : Nat → Option Nat) (m n p want b r : Nat)
    (new : changes m = some r) :
    (payLater q extra settle changes (m + n) 0 p want b).drop m =
      let owed := left ((payLater q extra settle changes (m + n) 0 p want b).take m) b
      payLater q extra settle (fun j => changes (m + j)) n 0 r
        (if settle then level r q n owed + extra else want) owed := by
  obtain ⟨p', want', same, rest⟩ := payLater_drop q extra settle changes m n 0 p want b
  rw [rest]
  dsimp only
  generalize left ((payLater q extra settle changes (m + n) 0 p want b).take m) b = owed
  have at' : 0 + m = m + 0 := by omega
  rw [at', payLater_shift]
  cases n with
  | zero => rfl
  | succ n =>
    have now : ∀ x y, begins q extra settle (fun j => changes (m + j)) 0 (n + 1) x y owed =
        (r, if settle then level r q (n + 1) owed + extra else y) := by
      intro x y; unfold begins; simp only [Nat.add_zero, new]
    unfold payLater
    rw [now, now]
    cases settle with
    | true => rfl
    | false => rw [same rfl]; rfl

end CashFlux.Amortize
