/-
SPDX-License-Identifier: MIT

Writes Schedule C vectors for live app functions:
- `lineof`: schedulec.Form and schedulec.LineOf across 2018..2027 (internal/schedulec/model_test.go)
- `deductible`: kernel/reports/tax.go:deductible via reports.API.Tax (internal/kernel/reports/deductible_model_test.go)
-/
import CashFlux.ScheduleC
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.ScheduleC

def bit (b : Bool) : Nat := if b then 1 else 0

def kindOfCode : Nat → EntryKind
  | 0 => .income
  | 1 => .expense
  | 2 => .transfer
  | 3 => .excluded
  | 4 => .checkpoint
  | _ => .outOfWindow

def codeOfKind : EntryKind → Nat
  | .income => 0
  | .expense => 1
  | .transfer => 2
  | .excluded => 3
  | .checkpoint => 4
  | .outOfWindow => 5

def mkEntry (kind : EntryKind) (amount : Int) (ded : Bool) (lineKey : Nat)
    (noRate : Bool := false) (cur : String := "USD") : Entry :=
  { kind := kind, amount := amount, deductible := ded, lineKey := lineKey,
    noRate := noRate, currency := cur }

def encodeEntry (e : Entry) : String :=
  s!"{codeOfKind e.kind}:{e.amount}:{bit e.deductible}:{e.lineKey}:{bit e.noRate}:{e.currency}"

def encodeOutputLines (year : Nat) (es : List Entry) : String :=
  let pairs := (outputSlots year).filterMap fun slot =>
    let amt := lineTotal year slot es
    if amt == 0 then none else some s!"{slot}:{amt}"
  ",".intercalate pairs

/-- lineof: year, key, formLen, slot -/
def lineOfRows : List String :=
  let years : List Nat := [2018, 2024, 2025, 2026, 2027]
  let keys : List Nat := List.range 26
  years.flatMap fun year =>
    keys.map fun key =>
      s!"lineof\t{year}\t{key}\t{(formSlots year).length}\t{formSlot key year}"

/-- deductible: year, entries (kind:amount:ded:lineKey:noRate:cur), totalDeductible,
outputLines (slot:amount in TaxLine order, slot 0 = unassigned), missingCurrencies -/
def deductibleRows : List String :=
  let edge : List (Nat × List Entry) :=
    [ (2026, [])
    , (2024, [mkEntry .expense (-10000) true 8, mkEntry .expense (-20000) true 9, mkEntry .expense (-40000) true 22])
    , (2025, [mkEntry .expense (-10000) true 8, mkEntry .expense (-20000) true 9, mkEntry .expense (-40000) true 22])
    , (2026, [mkEntry .expense (-10000) true 8, mkEntry .expense (-20000) true 9, mkEntry .expense (-40000) true 22])
    , (2026, [mkEntry .expense (-5000) true 0, mkEntry .expense (-3000) true 24, mkEntry .expense (-7000) false 11])
    , (2026, [mkEntry .income 50000 true 11, mkEntry .transfer (-9000) true 11, mkEntry .excluded (-8000) true 11,
              mkEntry .checkpoint (-7000) true 11, mkEntry .outOfWindow (-6000) true 11, mkEntry .expense (-1500) true 11])
    , (2026, [mkEntry .expense (-500) true 11 true "JPY", mkEntry .expense (-2000) true 11 false "USD",
              mkEntry .expense (-300) true 0 true "BHD", mkEntry .expense (-400) false 11 true "CHF"])
    , (2025, [mkEntry .expense (-500) true 8 true "JPY", mkEntry .expense (-900) true 9 false "USD"])
    , (2026, [mkEntry .expense (-100000000000) true 11, mkEntry .expense (-200000000000) true 16,
              mkEntry .expense (-50000000000) true 0])
    -- Unlinked money back (#922): lowers deductible line totals and flags missing rates.
    , (2026, [mkEntry .expense (-20000) true 11, mkEntry .expense 3500 true 11])
    , (2026, [mkEntry .expense (-2000) true 11, mkEntry .expense 5000 true 11, mkEntry .expense 1000 true 11 true "CHF"])
    ]
  let missingCurs := #["BHD", "JPY", "CHF"]
  let random : List (Nat × List Entry) :=
    (randoms 801 80).map fun seed =>
      let year : Nat :=
        match (seed / 8) % 3 with
        | 0 => 2024
        | 1 => 2025
        | _ => 2026
      let count : Nat := (seed / 32) % 6 + 1
      let es : List Entry :=
        (randoms (next seed) count).map fun s =>
          let kCode : Nat :=
            if s % 10 < 5 then 1
            else if s % 10 < 7 then 0
            else 2 + ((s / 16) % 4)
          let kind := kindOfCode kCode
          let mag : Int := ((draw (next s) 28 : Nat) : Int) + 1
          let amount : Int :=
            match kind with
            | .income => mag
            | .expense => if (s / 64) % 4 == 0 then mag else -mag
            | _ => if (s / 64) % 2 == 0 then -mag else mag
          let ded : Bool := (s / 128) % 4 != 0
          let lineKey : Nat :=
            if (s / 256) % 6 == 0 then 0
            else if (s / 256) % 13 == 0 then 24
            else 1 + ((s / 512) % 23)
          let noRate : Bool := (s / 1024) % 6 == 0
          let cur : String := if noRate then missingCurs[(s / 2048) % 3]! else "USD"
          mkEntry kind amount ded lineKey noRate cur
      (year, es)
  (edge ++ random).filterMap fun (year, es) =>
    let tot := totalDeductions es
    if fits tot then
      let enc := ",".intercalate (es.map encodeEntry)
      let miss := ",".intercalate (missingCurrencies es)
      some s!"deductible\t{year}\t{enc}\t{tot}\t{encodeOutputLines year es}\t{miss}"
    else
      none

def main (args : List String) : IO Unit :=
  write args "schedule-c.tsv" (lineOfRows ++ deductibleRows)
