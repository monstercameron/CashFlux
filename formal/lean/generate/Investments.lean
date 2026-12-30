/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/holdings compares what shares are worth and what sales
bring with.
-/
import CashFlux.Investments
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Investments

/-- shares, price, places of the currency, value -/
def values : List String :=
  let edge : List (Nat × Nat × Nat) :=
    [(14500000, 100000000, 2), (41260000000, 4120000000, 2), (50000000, 1000000, 2), (1, 1, 2),
     (100000000000000, 1234, 2), (300000000, 150000000, 0), (100000000, 123450000, 3)]
  let random := (randoms 41 600).map fun s => (draw s 50, draw (next s) 45, [0, 2, 3].getD (s % 3) 2)
  (edge ++ random).filterMap fun (shares, price, decimals) =>
    let v := value shares price decimals
    if fits v then some s!"{shares}\t{price}\t{decimals}\t{v}" else none

def show_ (lots : List Lot) : String :=
  ",".intercalate (lots.map fun l => s!"{l.term}:{l.shares}:{l.cost}")

def formatSale (lots : List Lot) (n received : Nat) : String :=
  let parts := sold n lots
  let ps := proceeds received parts
  let g := gains ps parts
  s!"{show_ lots}\t{n}\t{received}\t{show_ parts}\t{show_ (kept n lots)}\t{",".intercalate (ps.map toString)}\t{gainOf 0 g}\t{gainOf 1 g}\t{gainOf 2 g}"

/-- the purchases, shares sold, received; what was used, what is left, what was received for each
part; the gain of an unknown, a long and a short term -/
def sales : List String :=
  let edge := [
    formatSale [⟨1, 100000000, 25000⟩] 100000000 25000,
    formatSale [⟨2, 100000000, 25000⟩] 100000000 25000,
    formatSale [⟨0, 100000000, 25000⟩] 100000000 25000,
    formatSale [⟨1, 100000000, 10000⟩, ⟨2, 100000000, 10000⟩] 200000000 20000,
    formatSale [⟨1, 100000000, 5000⟩, ⟨2, 100000000, 15000⟩] 200000000 20000,
    formatSale [⟨1, 200000000, 50000⟩] 100000000 25000
  ]
  let random := (randoms 43 800).map fun seed =>
    let of (from_ count term : Nat) : List Lot :=
      (randoms from_ count).map fun s => ⟨term, draw s 40 + 1, draw (next s) 40⟩
    let lots := of (seed + 1) (seed / 3 % 2) 0 ++ of (seed + 2) (seed / 7 % 4) 1 ++ of (seed + 3) (seed / 31 % 3 + 1) 2
    let n := if seed % 5 = 0 then shares lots else next seed % shares lots + 1
    let received := if seed % 11 = 0 then 0 else draw (next (seed + 4)) 45
    formatSale lots n received
  edge ++ random

/-- payments, values of the index on their days, its value now; what the payments are worth now -/
def sameMoney : List String :=
  (randoms 47 500).filterMap fun seed =>
    let count := seed / 3 % 6 + 1
    let paid : List Int := (randoms (seed + 1) count).map fun s =>
      let n : Int := draw s 40; if s % 5 = 0 then -n else n
    let values := (randoms (seed + 2) count).map fun s => draw s 45 + 1
    let now := draw (next (seed + 3)) 45 + 1
    let parts := paid.zip values
    let worth := scaled parts now
    let list (l : List String) := ",".intercalate l
    if fits worth then
      some s!"{list (paid.map toString)}\t{list (values.map toString)}\t{now}\t{worth}"
    else none

/-- values, targets in hundredths of a percent; percentages, moves, offs -/
def mix : List String :=
  let format (values targets : List Nat) : String :=
    let list (l : List String) := ",".intercalate l
    s!"{list (values.map toString)}\t{list (targets.map toString)}\t{list ((percents values).map toString)}\t{list ((moves values targets).map toString)}\t{list ((offs values targets).map toString)}"
  let edge := [
    format [100000, 100000, 100000] [3333, 3333, 3334],
    format [2299037, 4224794, 3714261] [2246, 540, 7214]
  ]
  let random := (randoms 53 400).filterMap fun seed =>
    let count := seed / 3 % 6 + 1
    let values := (randoms (seed + 1) count).map fun s => if s % 7 = 0 then 0 else draw s 50
    let targets := Allocation.allocate 10000 ((randoms (seed + 2) count).map fun s => s / 512 % 10 + 1)
    if 0 < values.sum then
      some (format values targets)
    else none
  edge ++ random

def bit (b : Bool) : Nat := if b then 1 else 0

def kindCode : EntryKind → Nat
  | .deposit => 0
  | .withdrawal => 1
  | .returnGain => 2
  | .returnLoss => 3
  | .fee => 4

def showEntry (e : AccountEntry) : String :=
  s!"{e.amount}:{bit e.stated}:{bit e.internalTransfer}:{bit e.externalTransfer}:{bit e.hasHolding}:{bit e.investmentReturn}:{bit e.uncategorized}:{bit e.isCharge}"

def formatReturns (starting : Int) (entries : List AccountEntry) : String :=
  let es := ",".intercalate (entries.map showEntry)
  let ks := ",".intercalate (entries.map fun e => toString (kindCode (classifyEntry e)))
  s!"{starting}\t{es}\t{ks}\t{endingBalance starting entries}\t{totalPaidIn entries}\t{totalTakenOut entries}\t{totalGains entries}\t{totalLosses entries}\t{totalFees entries}"

/-- starting, entries, entry kinds; ending, paidIn, takenOut, gains, losses, fees -/
def investmentReturns : List String :=
  let edge := [
    formatReturns 100000 [],
    formatReturns 1000000 [
      ⟨1050000, false, false, false, false, true, false, false⟩,
      ⟨-38000, false, false, false, false, true, false, true⟩,
      ⟨25000, false, false, false, false, true, false, true⟩,
      ⟨50000, false, false, false, false, false, false, false⟩,
      ⟨-20000, false, false, false, false, false, false, false⟩,
      ⟨-2500, false, false, false, false, false, false, true⟩,
      ⟨3000, false, false, false, true, false, false, false⟩
    ],
    formatReturns 120000 [
      ⟨8000, true, false, false, false, false, false, false⟩,
      ⟨-3000, true, false, false, false, false, false, true⟩,
      ⟨6000, false, true, false, false, false, false, false⟩,
      ⟨-6000, false, true, false, false, false, false, false⟩,
      ⟨30000, false, false, true, false, false, false, false⟩,
      ⟨-10000, false, false, true, false, false, false, false⟩,
      ⟨15000, false, false, false, false, false, true, false⟩,
      ⟨-500, false, false, false, false, false, true, false⟩
    ],
    formatReturns 0 [
      ⟨0, false, false, false, false, true, false, false⟩,
      ⟨0, false, false, false, false, false, false, true⟩,
      ⟨0, false, false, true, false, false, false, false⟩
    ]
  ]
  let random := (randoms 67 400).map fun seed =>
    let starting : Int := (draw seed 36 : Nat)
    let count := seed / 8 % 8 + 1
    let entries : List AccountEntry := (randoms (seed + 1) count).map fun s =>
      let mag : Int := (draw s 32 : Nat)
      let amount : Int := if s % 2 = 0 then mag else -mag
      let stated := s / 16 % 11 == 0
      let internalTransfer := s / 32 % 11 == 0
      let externalTransfer := s / 64 % 9 == 0
      let hasHolding := s / 128 % 9 == 0
      let investmentReturn := s / 256 % 3 == 0
      let uncategorized := s / 512 % 5 == 0
      let isCharge := s / 1024 % 4 == 0
      AccountEntry.mk amount stated internalTransfer externalTransfer hasHolding investmentReturn uncategorized isCharge
    formatReturns starting entries
  edge ++ random

def main (args : List String) : IO Unit := do
  write args "share-values.tsv" values
  write args "share-sales.tsv" sales
  write args "same-money.tsv" sameMoney
  write args "share-mix.tsv" mix
  write args "investment-returns.tsv" investmentReturns
