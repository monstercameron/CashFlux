/-
SPDX-License-Identifier: MIT

Formulas that people write about their money. Go: internal/figures.

A formula is checked before it is worked out: an amount and a count cannot be added or compared. What
passes means the same in dollars as in cents. A number that was typed takes the unit of what it
stands beside, which is why "income - 500" is 500 of the main currency.
-/
import CashFlux.Rounding

namespace CashFlux.StudioFigures

/-- What a value counts. `typed` is a number written in the formula. -/
inductive Unit where
  | typed | amount | number | yesNo
  deriving DecidableEq, Repr

inductive Expr where
  | lit (q : Rat)
  | name (n : Nat)
  | neg (a : Expr)
  | add (a b : Expr)
  | sub (a b : Expr)
  | mul (a b : Expr)
  | div (a b : Expr)
  | min (a b : Expr)
  | max (a b : Expr)
  | less (a b : Expr)
  | same (a b : Expr)
  | ite (test a b : Expr)
  deriving Repr

/-- In a calculation yes and no are the numbers 1 and 0. -/
def plain : Unit → Unit
  | .yesNo => .number
  | u => u

/-- The unit of two values that stand for the same kind of thing. -/
def join : Unit → Unit → Option Unit
  | .typed, .typed => some .typed
  | .amount, .amount | .typed, .amount | .amount, .typed => some .amount
  | .yesNo, .yesNo => some .yesNo
  | .amount, _ | _, .amount => none
  | _, _ => some .number

def times : Unit → Unit → Option Unit
  | .amount, .amount => none
  | .amount, _ | _, .amount => some .amount
  | .typed, .typed => some .typed
  | _, _ => some .number

def over : Unit → Unit → Option Unit
  | .amount, .amount | .typed, .amount => some .number
  | _, .amount => none
  | .amount, _ => some .amount
  | .typed, .typed => some .typed
  | _, _ => some .number

/-- A figure has a unit and a value. -/
abbrev Book := Nat → Unit × Rat

/-- The check. `none` is a formula that is refused. -/
def unit (b : Book) : Expr → Option Unit
  | .lit _ => some .typed
  | .name n => some (b n).1
  | .neg x => (unit b x).map plain
  | .add x y | .sub x y | .min x y | .max x y =>
    (unit b x).bind fun u => (unit b y).bind fun v => (join u v).map plain
  | .mul x y => (unit b x).bind fun u => (unit b y).bind fun v => times u v
  | .div x y => (unit b x).bind fun u => (unit b y).bind fun v => over u v
  | .less x y | .same x y => (unit b x).bind fun u => (unit b y).bind fun v => (join u v).map fun _ => .yesNo
  | .ite t x y => (unit b t).bind fun _ => (unit b x).bind fun u => (unit b y).bind fun v => join u v

/-- The value. `none` is a division by zero in a part that is needed. -/
def value (b : Book) : Expr → Option Rat
  | .lit q => some q
  | .name n => some (b n).2
  | .neg x => (value b x).map fun a => -a
  | .add x y => (value b x).bind fun a => (value b y).map fun c => a + c
  | .sub x y => (value b x).bind fun a => (value b y).map fun c => a - c
  | .mul x y => (value b x).bind fun a => (value b y).map fun c => a * c
  | .div x y => (value b x).bind fun a => (value b y).bind fun c => if c = 0 then none else some (a / c)
  | .min x y => (value b x).bind fun a => (value b y).map fun c => if c < a then c else a
  | .max x y => (value b x).bind fun a => (value b y).map fun c => if a < c then c else a
  | .less x y => (value b x).bind fun a => (value b y).map fun c => if a < c then 1 else 0
  | .same x y => (value b x).bind fun a => (value b y).map fun c => if a = c then 1 else 0
  | .ite t x y => (value b t).bind fun a => if a = 0 then value b y else value b x

/-- How much a value of a unit grows when money is counted in a unit `k` times as small. -/
def grow (k : Rat) : Unit → Rat
  | .amount => k
  | _ => 1

/-- The same figures with money counted in a unit `k` times as small. -/
def inSmaller (k : Rat) (b : Book) : Book := fun n => ((b n).1, grow k (b n).1 * (b n).2)

/-- The unit of an operand: a typed number takes the one that is wanted. -/
def wanted (own want : Unit) : Unit := if own = .typed then want else own

/-- The formula as it is written for money counted in a unit `k` times as small: every typed number
that stands for an amount is `k` times as large. `want` is the unit of the place it stands in. -/
def rewrite (k : Rat) (b : Book) : Unit → Expr → Expr
  | w, .lit q => .lit (grow k w * q)
  | _, .name n => .name n
  | w, .neg x => .neg (rewrite k b w x)
  | w, .add x y => .add (rewrite k b w x) (rewrite k b w y)
  | w, .sub x y => .sub (rewrite k b w x) (rewrite k b w y)
  | w, .min x y => .min (rewrite k b w x) (rewrite k b w y)
  | w, .max x y => .max (rewrite k b w x) (rewrite k b w y)
  | w, .mul x y =>
    if unit b y = some .amount then .mul (rewrite k b .number x) (rewrite k b .amount y)
    else .mul (rewrite k b w x) (rewrite k b .number y)
  | w, .div x y =>
    if unit b y = some .amount then .div (rewrite k b .amount x) (rewrite k b .amount y)
    else .div (rewrite k b w x) (rewrite k b .number y)
  | _, .less x y => .less (rewrite k b (side b x y) x) (rewrite k b (side b x y) y)
  | _, .same x y => .same (rewrite k b (side b x y) x) (rewrite k b (side b x y) y)
  | w, .ite t x y => .ite (rewrite k b (side b t t) t) (rewrite k b w x) (rewrite k b w y)
where
  /-- Both sides of a comparison are amounts when one of them is. A test stands on both sides. -/
  side (b : Book) (x y : Expr) : Unit :=
    if unit b x = some .amount ∨ unit b y = some .amount then .amount else .number

/-- A place takes a value of its own unit, and a typed number in any. -/
def fits (u w : Unit) : Prop := u = .typed ∨ grow 0 u = grow 0 w

theorem fits_grow {u w : Unit} (h : fits u w) (k : Rat) : u = .typed ∨ grow k u = grow k w := by
  cases u <;> cases w <;> simp_all [fits, grow] <;> exact absurd h (by decide)

theorem join_fits {u v r w : Unit} (h : join u v = some r) (hw : fits (plain r) w) :
    fits u w ∧ fits v w := by
  cases u <;> cases v <;> simp [join] at h <;> subst h <;> cases w <;>
    simp_all [fits, grow, plain]

theorem results_fit {u v r w : Unit} (h : join u v = some r) (hw : fits r w) : fits u w ∧ fits v w := by
  cases u <;> cases v <;> simp [join] at h <;> subst h <;> cases w <;> simp_all [fits, grow]

theorem scale_lt {k a c : Rat} (hk : 0 < k) : (k * a < k * c) = (a < c) :=
  propext (Rat.mul_lt_mul_left hk)

theorem scale_eq {k a c : Rat} (hk : 0 < k) : (k * a = k * c) = (a = c) := by
  apply propext
  constructor
  · intro h
    apply Rat.le_antisymm
    · exact Rat.le_of_mul_le_mul_left (h ▸ Rat.le_refl) hk
    · exact Rat.le_of_mul_le_mul_left (h ▸ Rat.le_refl) hk
  · intro h; rw [h]

theorem scale_zero {k a : Rat} (hk : 0 < k) : (k * a = 0) = (a = 0) := by
  have := scale_eq (a := a) (c := 0) hk
  rwa [Rat.mul_zero] at this

theorem scale_div {k a c : Rat} (hk : 0 < k) : k * a / (k * c) = a / c := by
  have hk0 : k ≠ 0 := fun h => by rw [h] at hk; exact Rat.lt_irrefl hk
  rw [Rat.div_def, Rat.inv_mul_rev, Rat.div_def, Rat.mul_comm k a, Rat.mul_assoc,
    ← Rat.mul_assoc k, Rat.mul_comm k c⁻¹, Rat.mul_assoc c⁻¹, Rat.mul_inv_cancel k hk0, Rat.mul_one]

theorem grow_pos {k : Rat} (hk : 0 < k) (u : Unit) : 0 < grow k u := by
  cases u <;> simp [grow, hk] <;> decide

theorem times_fits {u v r w : Unit} (h : times u v = some r) (hw : fits r w) :
    (v = .amount → fits u .number ∧ grow 0 w = 0) ∧ (v ≠ .amount → fits u w ∧ fits v .number) := by
  cases u <;> cases v <;> simp [times] at h <;> subst h <;> cases w <;> simp_all [fits, grow]

theorem over_fits {u v r w : Unit} (h : over u v = some r) (hw : fits r w) :
    (v = .amount → fits u .amount ∧ grow 0 w = 1) ∧ (v ≠ .amount → fits u w ∧ fits v .number) := by
  cases u <;> cases v <;> simp [over] at h <;> subst h <;> cases w <;> simp_all [fits, grow]

theorem side_fits {b : Book} {x y : Expr} {u v r : Unit} (hx : unit b x = some u) (hy : unit b y = some v)
    (h : join u v = some r) : fits u (rewrite.side b x y) ∧ fits v (rewrite.side b x y) := by
  have e : rewrite.side b x y = if u = .amount ∨ v = .amount then .amount else .number := by
    simp [rewrite.side, hx, hy]
  rw [e]
  clear e hx hy
  cases u <;> cases v <;> simp [join, fits, grow] at h ⊢

/-- **A formula that passes the check means the same in dollars as in cents.** Counting money in a
unit `k` times as small gives `k` times the number for an amount, the same number for a count, a
share or a comparison, and a division by zero exactly where there was one. -/
theorem same_in_cents (k : Rat) (hk : 0 < k) (b : Book) (hb : ∀ n, (b n).1 ≠ .typed) (e : Expr) :
    ∀ u w, unit b e = some u → fits u w →
      value (inSmaller k b) (rewrite k b w e) = (value b e).map fun a => grow k w * a := by
  have eqn : ∀ {u w : Unit}, u ≠ .typed → fits u w → grow k u = grow k w :=
    fun hu h => (fits_grow h k).resolve_left hu
  have one : ∀ {w : Unit}, grow 0 w = 1 → grow k w = 1 := by intro w; cases w <;> simp [grow]
  have big : ∀ {w : Unit}, grow 0 w = 0 → grow k w = k := by intro w; cases w <;> simp [grow]
  have asNumber : grow k .number = 1 := rfl
  have asAmount : grow k .amount = k := rfl
  induction e with
  | lit q => intro u w _ _; simp [rewrite, value]
  | name n =>
    intro u w h hw
    simp only [unit, Option.some.injEq] at h
    subst h
    simp [rewrite, value, inSmaller, eqn (hb n) hw]
  | neg x ih =>
    intro u w h hw
    simp only [unit, Option.map_eq_some_iff] at h
    obtain ⟨v, hv, rfl⟩ := h
    have fv : fits v w := by cases v <;> cases w <;> simp_all [fits, grow, plain]
    simp only [rewrite, value, ih v w hv fv, Option.map_map]
    congr 1; funext a; simp [Rat.mul_neg]
  | add x y ihx ihy =>
    intro u w h hw
    simp only [unit, Option.bind_eq_some_iff, Option.map_eq_some_iff] at h
    obtain ⟨p, hp, q, hq, r, hr, rfl⟩ := h
    obtain ⟨fp, fq⟩ := join_fits hr hw
    simp only [rewrite, value, ihx p w hp fp, ihy q w hq fq]
    cases value b x <;> cases value b y <;> simp [Rat.mul_add]
  | sub x y ihx ihy =>
    intro u w h hw
    simp only [unit, Option.bind_eq_some_iff, Option.map_eq_some_iff] at h
    obtain ⟨p, hp, q, hq, r, hr, rfl⟩ := h
    obtain ⟨fp, fq⟩ := join_fits hr hw
    simp only [rewrite, value, ihx p w hp fp, ihy q w hq fq]
    cases value b x <;> cases value b y <;> simp [Rat.sub_eq_add_neg, Rat.mul_add, Rat.mul_neg]
  | min x y ihx ihy =>
    intro u w h hw
    simp only [unit, Option.bind_eq_some_iff, Option.map_eq_some_iff] at h
    obtain ⟨p, hp, q, hq, r, hr, rfl⟩ := h
    obtain ⟨fp, fq⟩ := join_fits hr hw
    simp only [rewrite, value, ihx p w hp fp, ihy q w hq fq]
    cases value b x <;> cases value b y <;> simp [scale_lt (grow_pos hk w)]
    split <;> rfl
  | max x y ihx ihy =>
    intro u w h hw
    simp only [unit, Option.bind_eq_some_iff, Option.map_eq_some_iff] at h
    obtain ⟨p, hp, q, hq, r, hr, rfl⟩ := h
    obtain ⟨fp, fq⟩ := join_fits hr hw
    simp only [rewrite, value, ihx p w hp fp, ihy q w hq fq]
    cases value b x <;> cases value b y <;> simp [scale_lt (grow_pos hk w)]
    split <;> rfl
  | mul x y ihx ihy =>
    intro u w h hw
    simp only [unit, Option.bind_eq_some_iff] at h
    obtain ⟨p, hp, q, hq, hr⟩ := h
    have f := times_fits hr hw
    by_cases hy : q = .amount
    · subst hy
      obtain ⟨fp, gw⟩ := f.1 rfl
      simp only [rewrite, hq, ite_true, value, ihx p .number hp fp, ihy .amount .amount hq (Or.inr rfl)]
      cases value b x <;> cases value b y <;> simp [big gw, asNumber, asAmount]
      rw [← Rat.mul_assoc, Rat.mul_comm _ k, Rat.mul_assoc]
    · obtain ⟨fp, fq⟩ := f.2 hy
      simp only [rewrite, hq, Option.some.injEq, hy, ite_false, value, ihx p w hp fp, ihy q .number hq fq]
      cases value b x <;> cases value b y <;> simp [asNumber, Rat.mul_assoc]
  | div x y ihx ihy =>
    intro u w h hw
    simp only [unit, Option.bind_eq_some_iff] at h
    obtain ⟨p, hp, q, hq, hr⟩ := h
    have f := over_fits hr hw
    by_cases hy : q = .amount
    · subst hy
      obtain ⟨fp, gw⟩ := f.1 rfl
      simp only [rewrite, hq, ite_true, value, ihx p .amount hp fp, ihy .amount .amount hq (Or.inr rfl)]
      cases value b x <;> cases value b y <;> simp [one gw, asAmount, scale_zero hk, scale_div hk]
    · obtain ⟨fp, fq⟩ := f.2 hy
      simp only [rewrite, hq, Option.some.injEq, hy, ite_false, value, ihx p w hp fp, ihy q .number hq fq]
      cases value b x <;> cases value b y <;> simp [asNumber]
      split <;> simp [Rat.div_def, Rat.mul_assoc]
  | less x y ihx ihy =>
    intro u w h hw
    simp only [unit, Option.bind_eq_some_iff, Option.map_eq_some_iff] at h
    obtain ⟨p, hp, q, hq, r, hr, rfl⟩ := h
    obtain ⟨fp, fq⟩ := side_fits hp hq hr
    have gw : grow k w = 1 := by cases w <;> simp_all [fits, grow]
    simp only [rewrite, value, ihx p _ hp fp, ihy q _ hq fq, gw]
    cases value b x <;> cases value b y <;> simp [scale_lt (grow_pos hk _)]
  | same x y ihx ihy =>
    intro u w h hw
    simp only [unit, Option.bind_eq_some_iff, Option.map_eq_some_iff] at h
    obtain ⟨p, hp, q, hq, r, hr, rfl⟩ := h
    obtain ⟨fp, fq⟩ := side_fits hp hq hr
    have gw : grow k w = 1 := by cases w <;> simp_all [fits, grow]
    simp only [rewrite, value, ihx p _ hp fp, ihy q _ hq fq, gw]
    cases value b x <;> cases value b y <;> simp [scale_eq (grow_pos hk _)]
  | ite t x y iht ihx ihy =>
    intro u w h hw
    simp only [unit, Option.bind_eq_some_iff] at h
    obtain ⟨s, hs, p, hp, q, hq, hr⟩ := h
    have fpq := results_fit hr hw
    have fs : fits s (rewrite.side b t t) := by
      unfold rewrite.side
      rw [hs]
      cases s <;> simp [fits, grow]
    simp only [rewrite, value, iht s _ hs fs, ihx p w hp fpq.1, ihy q w hq fpq.2]
    cases value b t with
    | none => rfl
    | some a =>
      simp only [Option.map_some, Option.bind_some, scale_zero (grow_pos hk _)]
      split <;> rfl

/-- **An amount and a count are never added**, in whatever way they are written. -/
theorem never_mixed (b : Book) (x y : Expr) (hx : unit b x = some .amount) (hy : unit b y = some .number) :
    unit b (.add x y) = none ∧ unit b (.add y x) = none ∧ unit b (.sub x y) = none ∧
    unit b (.less x y) = none ∧ unit b (.same x y) = none := by
  simp [unit, hx, hy, join]

/-- **A sum of amounts has nothing lost in it.** Adding figures and taking one away again gives back
the other to the last cent, which a binary fraction does not. -/
theorem add_sub (b : Book) (x y : Expr) (a c : Rat) (hx : value b x = some a) (hy : value b y = some c) :
    value b (.sub (.add x y) y) = some a := by
  simp [value, hx, hy, Rat.sub_eq_add_neg, Rat.add_assoc, Rat.add_neg_cancel, Rat.add_zero]

end CashFlux.StudioFigures
