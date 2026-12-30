/-
SPDX-License-Identifier: MIT

Writes test vectors for cross-currency conversion with 0-, 2-, and 3-decimal currencies
(internal/currency, Rates.Convert and ConvertBetween).
-/
import CashFlux.CurrencyConvert
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.MainCurrency CashFlux.CurrencyConvert

/-- Currency code index: 0 = JPY (0 dec, scale 1), 1 = EUR (2 dec, scale 100),
2 = GBP (2 dec, scale 100), 3 = KWD (3 dec, scale 1000), 4 = USD (base, 2 dec, scale 100). -/
def scaleOf : Nat → Nat
  | 0 => 1
  | 3 => 1000
  | _ => 100

/-- Format: fromIdx, toIdx, fromNum, fromDen, toNum, toDen, amount, expected, rebasedExpected. -/
def convertVectors : List String :=
  (randoms 401 1600).filterMap fun s =>
    let fromIdx := s % 5
    let toIdx := (s / 5) % 5
    let fromScale := scaleOf fromIdx
    let toScale := scaleOf toIdx
    let fromRate : Worth :=
      if fromIdx = 4 then one
      else ⟨draw (next s) 18 + 1, draw (next (s + 1)) 14 + 1⟩
    let toRate : Worth :=
      if toIdx = 4 then one
      else if fromIdx = toIdx then fromRate
      else ⟨draw (next (s + 2)) 18 + 1, draw (next (s + 3)) 14 + 1⟩
    let w : Worth := ⟨draw (next (s + 4)) 14 + 1, draw (next (s + 5)) 14 + 1⟩
    let mag : Int := draw (next (s + 6)) 36
    let amt : Int := if (s / 29) % 2 = 0 then mag else -mag
    let res := convertCross fromRate toRate fromScale toScale amt
    let reb := convertCross (rebase fromRate w) (rebase toRate w) fromScale toScale amt
    if fits res && fits reb then
      some s!"{fromIdx}\t{toIdx}\t{fromRate.num}\t{fromRate.den}\t{toRate.num}\t{toRate.den}\t{w.num}\t{w.den}\t{amt}\t{res}\t{reb}"
    else none

def main (args : List String) : IO Unit := do
  write args "currency-convert.tsv" convertVectors
