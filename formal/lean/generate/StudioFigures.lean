/-
SPDX-License-Identifier: MIT

Writes formulas and what the proved definitions make of them. internal/figures has to agree.
-/
import CashFlux.StudioFigures
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.StudioFigures

/-- The figures f0 to f6 of the test. -/
def book : Book := fun n =>
  match n with
  | 0 => (.amount, 123456 / 100)
  | 1 => (.amount, -8765 / 100)
  | 2 => (.amount, 0)
  | 3 => (.number, 7)
  | 4 => (.number, 1 / 3)
  | 5 => (.yesNo, 1)
  | _ => (.amount, 1 / 100)

/-- A typed number of cents, as it is written. -/
def written (cents : Nat) : String :=
  let rest := toString (cents % 100)
  s!"{cents / 100}.{if rest.length < 2 then "0" ++ rest else rest}"

/-- A formula and its text. -/
def make : Nat → Nat → Expr × String
  | 0, seed =>
    if seed / 256 % 3 = 0 then
      let cents := draw (next seed) 14
      (.lit (cents / 100 : Rat), written cents)
    else
      let n := seed / 1024 % 7
      (.name n, s!"f{n}")
  | depth + 1, seed =>
    let a := make depth (next (seed + 1))
    let b := make (depth - 1) (next (seed + 2))
    let c := make (depth - 1) (next (seed + 3))
    match seed / 4096 % 12 with
    | 0 => (.neg a.1, s!"-{a.2}")
    | 1 | 2 => (.add a.1 b.1, s!"({a.2} + {b.2})")
    | 3 => (.sub a.1 b.1, s!"({a.2} - {b.2})")
    | 4 | 5 => (.mul a.1 b.1, s!"({a.2} * {b.2})")
    | 6 => (.div a.1 b.1, s!"({a.2} / {b.2})")
    | 7 => (.min a.1 b.1, s!"min({a.2}, {b.2})")
    | 8 => (.max a.1 b.1, s!"max({a.2}, {b.2})")
    | 9 => (.less a.1 b.1, s!"({a.2} < {b.2})")
    | 10 => (.same a.1 b.1, s!"({a.2} == {b.2})")
    | _ => (.ite c.1 a.1 b.1, s!"if({c.2}, {a.2}, {b.2})")

/-- formula, unit, and the value in hundredths rounded half away from zero, or why it has none -/
def formulas : List String :=
  (randoms 405 4000).filterMap fun seed =>
    let f := make (seed / 65536 % 4) seed
    match unit book f.1 with
    | none => some s!"{f.2}\tmixed\t0"
    | some u =>
      let name := match u with | .typed => "typed" | .amount => "amount" | .number => "number" | .yesNo => "yesNo"
      match value book f.1 with
      | none => some s!"{f.2}\tzero\t0"
      | some q =>
        let cents := q * 100
        let shown := CashFlux.round cents.num cents.den
        if fits shown then some s!"{f.2}\t{name}\t{shown}" else none

def main (args : List String) : IO _root_.Unit := write args "studio-figures.tsv" formulas
