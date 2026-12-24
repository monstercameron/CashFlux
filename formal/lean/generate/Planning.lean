/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/planning, internal/afford and internal/inflation compare
their figures with.
-/
import CashFlux.Planning
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Planning

def signed (l : List Int) : String := ",".intercalate (l.map toString)

/-- Percentages are in hundredths of a percent, from -20% to 20%. -/
def hundredths (seed : Nat) : Int := if seed % 4 = 0 then 0 else (next seed / 2 ^ 20 % 4001 : Nat) - 2000

/-- start, return, monthly amount, its growth, one-time amount, its month; the balances -/
def plans : List String :=
  (randoms 61 1200).map fun s =>
    let start : Int := (draw (next s) 34 : Nat) - (draw (next (s + 1)) 30 : Nat)
    let monthly : Int := (draw (next (s + 2)) 26 : Nat) - (draw (next (s + 3)) 26 : Nat)
    let once : Int := (draw (next (s + 4)) 32 : Nat) - (draw (next (s + 5)) 32 : Nat)
    let months := next (s + 6) / 2 ^ 20 % 40 + 1
    let at' := next (s + 7) / 2 ^ 20 % 42
    let returns := hundredths (next (s + 8))
    let growth := hundredths (next (s + 9))
    let moves := (List.range months).map fun m =>
      grown (10000 + growth).toNat 10000 monthly (m / 12) + if m + 1 = at' then once else 0
    s!"{start}\t{returns}\t{monthly}\t{growth}\t{once}\t{at'}\t{signed (run (earned returns 10000) start moves)}"

/-- free now, usual month, amount to keep, what a goal asks each month, for how many months, price,
months; what is free then, the first month it fits, or -1, how many months the goal waits, and the first
month it fits from the month asked for on, or -1 -/
def purchases : List String :=
  (randoms 67 1500).map fun s =>
    let now : Int := (draw (next s) 24 : Nat) - (draw (next (s + 1)) 20 : Nat)
    let usual : Int := (draw (next (s + 2)) 20 : Nat) - (draw (next (s + 3)) 19 : Nat)
    let keep : Int := if s % 3 = 0 then 0 else (draw (next (s + 4)) 20 : Nat)
    let each : Int := if s % 4 = 0 then 0 else (draw (next (s + 5)) 18 : Nat)
    let asks := next (s + 6) / 2 ^ 20 % 30
    let price : Int := draw (next (s + 7)) 26 + 1
    let months := next (s + 8) / 2 ^ 20 % 25
    let wait := if s % 2 = 0 then 0 else next (s + 9) / 2 ^ 20 % 12
    let have' := free now usual keep fun m => each * (min (m - wait) asks : Nat)
    let shown := fun (m : Option Nat) => match m with | some m => toString m | none => "-1"
    let first := shown (fits have' price 1201)
    let onwards := shown (fitsFrom have' price months (1201 - months))
    s!"{now}\t{usual}\t{keep}\t{each}\t{asks}\t{price}\t{months}\t{have' months}\t{first}\t{wait}\t{onwards}"

/-- amount, inflation, years; what the amount is worth in today's money -/
def prices : List String :=
  (randoms 71 1500).map fun s =>
    let size : Int := draw (next s) 44
    let amount := if s % 2 = 0 then size else -size
    let rate : Nat := (10000 + hundredths (next (s + 1))).toNat
    let years := next (s + 2) / 2 ^ 20 % 60
    s!"{amount}\t{(rate : Int) - 10000}\t{years}\t{Retirement.inToday rate 10000 amount years}"

/-- the amount to keep, for how many days money is spent, the balance of each day; what can be spent a
day -/
def dailies : List String :=
  (randoms 73 1500).map fun s =>
    let keep : Int := if s % 3 = 0 then 0 else (draw (next s) 18 : Nat)
    let days := next (s + 1) / 2 ^ 20 % 20 + 1
    let last := next (s + 2) / 2 ^ 20 % 30
    let start : Int := (draw (next (s + 3)) 24 : Nat) + if s % 5 = 0 then 0 else 4500000
    let balances := (List.range (last + 1)).map fun i => start - (draw (next (s + 4 + i)) 22 : Nat)
    let free := fun i => balances.getD i 0 - keep
    s!"{keep}\t{days}\t{signed balances}\t{daily free days last}"

/-- a usual month, days; what it comes to in them -/
def shares : List String :=
  (randoms 79 1500).map fun s =>
    let month : Int := (draw (next s) 40 : Nat) - (draw (next (s + 1)) 34 : Nat)
    let days := next (s + 2) / 2 ^ 20 % 400
    s!"{month}\t{days}\t{share month days}"

def main (args : List String) : IO Unit := do
  write args "plan.tsv" plans
  write args "purchase.tsv" purchases
  write args "prices.tsv" prices
  write args "daily.tsv" dailies
  write args "share.tsv" shares
