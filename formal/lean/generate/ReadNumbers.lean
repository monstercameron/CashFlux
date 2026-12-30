/-
SPDX-License-Identifier: MIT

Writes test vectors for reading and writing amounts across CashFlux:
- kind 0: `money` format/group/accounting/parse round-trip
- kind 1: `money.ParseMinor` direct inputs (valid and refused)
- kind 2: `amountmath.Read` (signs, brackets, DR/CR, U+2212+U+2060, comma decimals, spaces/apostrophes, 0/2/3 decimals, refused)
- kind 3: `ofx.ParseAmount`
- kind 4: `statement` `reader.amount` / `reader.outAndIn` / `reader.value`
- kind 5: `webui/design` `readAmount` / `writeAmount`
- kind 6: `quantity` `Decimal.String`, `Parse`, `Nearest`, `Decimal.Minor`
- kind 7: `currency.ParseQuote`

Go tests:
- internal/money/read_model_test.go (TestReadingMatchesTheProvedModel)
- internal/amountmath/read_model_test.go (TestReadingMatchesTheProvedModel)
- internal/ofx/read_model_test.go (TestReadingMatchesTheProvedModel)
- internal/statement/read_model_test.go (TestReadingMatchesTheProvedModel)
- internal/webui/design/read_model_test.go (TestReadingMatchesTheProvedModel)
- internal/quantity/read_model_test.go (TestReadingMatchesTheProvedModel)
- internal/currency/read_model_test.go (TestReadingMatchesTheProvedModel)
-/
import CashFlux.ReadNumbers
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.ReadNumbers

def b01 (b : Bool) : Nat := if b then 1 else 0

def esc (s : String) : String :=
  String.ofList <| s.toList.foldr (fun c acc =>
    match c with
    | '\\' => '\\' :: '\\' :: acc
    | '\t' => '\\' :: 't' :: acc
    | '\n' => '\\' :: 'n' :: acc
    | '\r' => '\\' :: 'r' :: acc
    | _ => c :: acc) []

def optCharStr : Option Char → String
  | none => ""
  | some c => String.singleton c

def optIntFields : Option Int → String
  | none => "0\t0"
  | some v => s!"1\t{v}"

def signedDraw (seed bits : Nat) : Int :=
  let mag : Int := Int.ofNat (draw (next seed) bits)
  if (seed / 2 ^ 3) % 2 == 0 then mag else -mag

/-! ### Kind 0: money FormatMinorChecked / Group / FormatAccountingChecked / ParseMinor round-trip -/

def kind0Rows : List String :=
  let edgeAmts : List Int :=
    [0, 1, -1, 5, -5, 9, -9, 10, -10, 99, -99, 100, -100, 999, -999, 1000, -1000,
     123456, -24055, 999999, 1000000, -100000000, 1234567890,
     maxInt64, minInt64, minInt64 + 1, maxInt64 - 1]
  let decs : List Nat := [0, 2, 3]
  let symFor (d : Nat) : String :=
    match d with | 0 => "¥" | 3 => "KD" | _ => "$"
  let edgeRows := edgeAmts.flatMap fun a =>
    decs.map fun d =>
      let sym := symFor d
      let plain := (formatMinor a d).getD ""
      let grp := groupStr plain
      let acct := (formatAccounting a d sym).getD ""
      s!"0\t{a}\t{d}\t{sym}\t{plain}\t{grp}\t{acct}"
  let randRows := (randoms 1601 180).map fun s =>
    let d := match s % 5 with | 0 => 0 | 1 => 2 | 2 => 3 | 3 => 4 | _ => 8
    let a := signedDraw s 62
    let sym := match (s / 7) % 4 with | 0 => "$" | 1 => "€" | 2 => "£" | _ => "¥"
    let plain := (formatMinor a d).getD ""
    let grp := groupStr plain
    let acct := (formatAccounting a d sym).getD ""
    s!"0\t{a}\t{d}\t{sym}\t{plain}\t{grp}\t{acct}"
  edgeRows ++ randRows

/-! ### Kind 1: money.ParseMinor direct inputs (valid and refused) -/

def kind1Rows : List String :=
  let cases : List (String × Nat) :=
    [ ("0", 0), ("0", 2), ("0", 3), ("0.00", 2), ("-0.00", 2), ("+0.00", 2),
      ("240.55", 2), ("-240.55", 2), ("+10", 2), ("0.5", 2), (".5", 2), ("5.", 2),
      ("  12.30 ", 2), ("\t12.30\n", 2), ("00000000000000000001.5", 2),
      ("150", 0), ("-7", 0), ("1.250", 3), ("-0.005", 3), (".005", 3),
      ("92233720368547758.07", 2), ("-92233720368547758.08", 2),
      ("9223372036854775.807", 3), ("-9223372036854775.808", 3),
      ("9223372036854775807", 0), ("-9223372036854775808", 0),
      -- Refused: overflow, precision, malformed, too long
      ("92233720368547758.08", 2), ("-92233720368547758.09", 2),
      ("9223372036854775808", 0), ("-9223372036854775809", 0),
      ("1.234", 2), ("150.5", 0), ("1.2345", 3), ("1.000", 2),
      ("", 2), (" ", 2), (".", 2), ("-", 2), ("+", 2), ("--5", 2), ("+-5", 2),
      ("12.3.4", 2), ("1,234.00", 2), ("abc", 2), ("1e3", 2),
      ("1.00", 19), (String.ofList (List.replicate 130 '1'), 2) ]
  cases.map fun (txt, d) =>
    s!"1\t{esc txt}\t{d}\t{optIntFields (parseMinor txt d)}"

/-! ### Kind 2: amountmath.Read -/

def swapDotComma (s : String) : String :=
  String.ofList <| s.toList.map fun c => if c == ',' then '.' else if c == '.' then ',' else c

def replaceCharStr (fromC toC : Char) (s : String) : String :=
  String.ofList <| s.toList.map fun c => if c == fromC then toC else c

def kind2Rows : List String :=
  let curated : List (String × Nat × Option Char × Option Char) :=
    [ ("12.50", 2, none, none), ("12,50", 2, none, none), ("12,5", 2, none, none),
      (",50", 2, none, none), ("12.", 2, none, none), ("1,234.56", 2, none, none),
      ("1.234,56", 2, none, none), ("1.234.567,89", 2, none, none),
      ("1,234", 2, none, none), ("1,234,567", 2, none, none), ("12,34,567.00", 2, none, none),
      ("1 234,56", 2, none, none), ("1\u202f234,56 €", 2, none, none),
      ("1'234.50", 2, none, none), ("$1,234.50", 2, none, none),
      ("-$12.50", 2, none, none), ("$-12.50", 2, none, none),
      ("\u221212.50", 2, none, none), ("\u2212\u2060$12.50", 2, none, none),
      ("\u2212\u2060$1,234.50", 2, none, none), ("\u2212\u2060¥5,000", 0, none, none),
      ("\u2212\u20601 234,500", 3, none, none), ("\u2212\u206092,233,720,368,547,758.08", 2, none, none),
      ("12.50-", 2, none, none), ("(12.50)", 2, none, none), ("($12,50)", 2, none, none),
      ("($1,234.56)", 2, none, none), ("(1 234,500)", 3, none, none),
      ("12.50 DR", 2, none, none), ("-12.50 DR", 2, none, none), ("12.50 dr", 2, none, none),
      ("12.50 CR", 2, none, none), ("12.50 cr", 2, none, none), ("+12.50 CR", 2, none, none),
      ("-0.00", 2, none, none), ("(0.00)", 2, none, none),
      -- 0 decimals (JPY) and 3 decimals (KWD/BHD/TND)
      ("1,234", 0, none, none), ("1234.00", 0, none, none), ("1 234", 0, none, none),
      ("12,500", 3, none, none), ("0,500", 3, none, none), ("12.500", 3, none, none),
      ("12,50", 3, none, none), ("1 234,500", 3, none, none), ("1\u00a0234,500", 3, none, none),
      ("1\u202f234,500", 3, none, none), ("1'234,500", 3, none, none),
      ("1\u2019234,500", 3, none, none), ("1 234.500", 3, none, none), ("1'234.500", 3, none, none),
      -- Extremes
      ("92233720368547758.07", 2, none, none), ("-92233720368547758.08", 2, none, none),
      ("92233720368547758.08", 2, none, none),
      -- Refused: ambiguous, bad grouping, conflicting signs, malformed
      ("1.234", 2, none, none), ("1.000", 2, none, none), ("1,23", 2, none, none),
      ("1,2,3", 2, none, none), ("0,125", 2, none, none), ("1.234.56", 2, none, none),
      ("1,234 567", 2, none, none), ("1234,567", 2, none, none), ("12.345", 2, none, none),
      ("1 234,500", 2, none, none), ("1'234,500", 2, none, none), ("1 234,000", 0, none, none),
      ("12 34,500", 3, none, none), ("0 234,500", 3, none, none),
      ("--5", 2, none, none), ("(-5)", 2, none, none), ("(+5)", 2, none, none),
      ("(\u2212\u20605)", 2, none, none), ("5- CR", 2, none, none), ("-5 CR", 2, none, none),
      ("(5) CR", 2, none, none), ("+5 DR", 2, none, none), ("5-3", 2, none, none),
      ("-5-", 2, none, none), ("(5", 2, none, none), ("5)", 2, none, none),
      ("", 2, none, none), ("$", 2, none, none), (".", 2, none, none),
      ("1e3", 2, none, none), ("NaN", 2, none, none),
      (String.ofList (List.replicate 130 '1'), 2, none, none),
      -- Known separators
      ("1,234.50", 2, some '.', some ','), ("1,234", 2, some '.', some ','),
      ("12,50", 2, some '.', some ','), ("1.234,50", 2, some '.', some ','),
      ("1.234", 2, some ',', some '.'), ("1.234,50", 2, some ',', some '.'),
      ("12,50", 2, some ',', some '.'), ("12.50", 2, some ',', some '.'),
      ("1 234,50", 2, some ',', some '.'), ("1 234,500", 3, some ',', some '.'),
      ("1,234", 3, some ',', none), ("1.234", 3, some ',', none) ]
  let curatedRows := curated.map fun (txt, d, sd, sg) =>
    s!"2\t{esc txt}\t{d}\t{optCharStr sd}\t{optCharStr sg}\t{optIntFields (readWritten txt d sd sg)}"
  let randRows := (randoms 1602 220).map fun s =>
    let d := match s % 3 with | 0 => 0 | 1 => 2 | _ => 3
    let mag : Int := Int.ofNat (draw (next s) 58)
    let plain := (formatMinor mag d).getD "0"
    let grouped := groupStr plain
    let style := (s / 5) % 6
    let (body, sd, sg) : String × Option Char × Option Char :=
      match style with
      | 0 => (grouped, some '.', some ',')
      | 1 => (swapDotComma grouped, some ',', some '.')
      | 2 => (replaceCharStr '.' ',' (replaceCharStr ',' ' ' grouped), some ',', none)
      | 3 => (replaceCharStr ',' '\'' grouped, some '.', none)
      | 4 => (replaceCharStr '.' ',' (replaceCharStr ',' '\'' grouped), some ',', none)
      | _ => (plain, some '.', none)
    let styled :=
      match (s / 13) % 7 with
      | 0 => "-" ++ body
      | 1 => "(" ++ body ++ ")"
      | 2 => body ++ "-"
      | 3 => body ++ " DR"
      | 4 => body ++ " CR"
      | 5 => "\u2212\u2060$" ++ body
      | _ => "$" ++ body
    s!"2\t{esc styled}\t{d}\t{optCharStr sd}\t{optCharStr sg}\t{optIntFields (readWritten styled d sd sg)}"
  curatedRows ++ randRows

/-! ### Kind 3: ofx.ParseAmount -/

def kind3Rows : List String :=
  let cases : List (String × Nat) :=
    [ ("-45.10", 2), ("-45,10", 2), ("+12.50", 2), ("0.00", 2), ("1234.56", 2),
      ("1,234.56", 2), ("1,234", 2), ("1,234", 3), ("1,234", 0), ("1,00", 0),
      ("1,000", 0), ("12.500", 3), ("-0,500", 3), ("1234", 0), ("-5000", 0),
      ("\u2212\u206012.50", 2), ("92233720368547758.07", 2), ("-92233720368547758.08", 2),
      ("92233720368547758.08", 2), ("1.234", 2), ("abc", 2), ("", 2), ("1,234,567", 2) ]
  let curatedRows := cases.map fun (txt, d) =>
    s!"3\t{esc txt}\t{d}\t{optIntFields (ofxParseAmount txt d)}"
  let randRows := (randoms 1603 80).map fun s =>
    let d := match s % 3 with | 0 => 0 | 1 => 2 | _ => 3
    let a := signedDraw s 56
    let plain := (formatMinor a d).getD "0"
    let txt := if (s / 7) % 2 == 0 then plain else replaceCharStr '.' ',' plain
    s!"3\t{esc txt}\t{d}\t{optIntFields (ofxParseAmount txt d)}"
  curatedRows ++ randRows

/-! ### Kind 4: statement reader.effect / reader.outAndIn / reader.fee / reader.value -/

def kind4Rows : List String :=
  -- (hasAmt, directed, card, outNeg, inNeg, turned, amtCell, outCell, inCell, feeCell, dirWord, decimals, decMark)
  let cases : List (Bool × Bool × Bool × Bool × Bool × Bool × String × String × String × String × String × Nat × Option Char) :=
    [ (true, false, false, false, false, false, "-45.10", "", "", "", "", 2, some '.'),
      (true, false, false, false, false, true, "45.10", "", "", "", "", 2, some '.'),
      (true, false, false, false, false, false, "-1 234,500", "", "", "", "", 3, none),
      (true, false, false, false, false, false, "-1'234,500", "", "", "", "", 3, none),
      (true, false, false, false, false, false, "-1\u202f234,500", "", "", "", "", 3, some ','),
      (true, false, false, false, false, false, "\u2212\u20601,250", "", "", "", "", 3, some ','),
      (true, false, false, false, false, false, "1\u202f234,56\u00a0€ dr", "", "", "", "", 2, some ','),
      (true, false, false, false, false, false, "-1.250", "", "", "", "", 2, some ','),
      (true, false, false, false, false, false, "-1,200", "", "", "", "", 0, some '.'),
      (true, false, false, false, false, false, "-92233720368547758.08", "", "", "", "", 2, some '.'), -- MinInt64 refused
      (true, false, false, false, false, false, "-92233720368547758.07", "", "", "", "", 2, some '.'),
      (true, true, false, false, false, false, "45.10", "", "", "", "debit", 2, some '.'),
      (true, true, false, false, false, false, "45.10", "", "", "", "credit", 2, some '.'),
      (true, true, false, false, false, false, "45.10", "", "", "", "Payment", 2, some '.'),
      (true, true, true, false, false, false, "45.10", "", "", "", "Payment", 2, some '.'),
      (true, true, false, false, false, true, "45.10", "", "", "", "debit", 2, some '.'),
      (true, true, false, false, false, false, "1 234,500", "", "", "", "DR", 3, some ','),
      (false, false, false, false, true,  false, "", "", "-82.15", "", "", 2, some '.'), -- a payment to the card at Citi
      (false, false, false, true,  true,  false, "", "-30.00", "", "", "", 2, some '.'),
      (true,  true,  false, false, false, false, "54,10", "", "", "", "Af", 2, some ','),
      (true,  true,  false, false, false, false, "1200,00", "", "", "", "Bij", 2, some ','),
      (true,  true,  false, false, false, false, "7.00", "", "", "", "-", 2, some '.'),
      (true,  true,  false, false, false, false, "7.00", "", "", "", "Cr.", 2, some '.'),
      (true,  true,  false, false, false, false, "7.00", "", "", "", "HAVERY", 2, some '.'),
      (true,  false, false, false, false, false, "-100.00", "", "", "1.50", "", 2, some '.'), -- a fee leaves as well
      (true,  false, false, false, false, false, "100.00", "", "", "1.50", "", 2, some '.'),
      (true,  false, false, false, false, true,  "100.00", "", "", "1.50", "", 2, some '.'),
      (false, false, false, false, false, false, "", "20.00", "", "0.35", "", 2, some '.'),
      (true,  false, false, false, false, false, "0.00", "", "", "8.00", "", 2, some '.'),
      (true,  false, false, false, false, false, "5.00", "", "", "free", "", 2, some '.'),
      (true,  false, false, false, false, false, "-92233720368547758.07", "", "", "0.02", "", 2, some '.'),
      -- Two-column outAndIn
      (false, false, false, false, false, false, "", "45.10", "", "", "", 2, some '.'),
      (false, false, false, false, false, false, "", "", "9.00", "", "", 2, some '.'),
      (false, false, false, false, false, false, "", "-5.00", "", "", "", 2, some '.'),
      (false, false, false, true, false, false, "", "-45.10", "0.00", "", "", 2, some '.'),
      (false, false, false, true, false, false, "", "0.00", "9.00", "", "", 2, some '.'),
      (false, false, false, false, false, false, "", "1.00", "2.00", "", "", 2, some '.'),
      (false, false, false, false, false, false, "", "", "", "", "", 2, some '.'),
      (false, false, false, false, false, false, "", "1 234,500", "", "", "", 3, some ','),
      (false, false, false, false, false, false, "", "", "1'234,500", "", "", 3, some ','),
      (false, false, false, false, false, true, "", "1 234,500", "", "", "", 3, some ',') ]
  let curatedRows := cases.map fun (ha, dir, card, on, inn, turn, ac, oc, ic, fc, dw, d, dm) =>
    let res := statementAmount ha dir card on inn turn ac.toList oc.toList ic.toList fc.toList dw d dm
    s!"4\t{b01 ha}\t{b01 dir}\t{b01 card}\t{b01 on}\t{b01 inn}\t{b01 turn}\t{esc ac}\t{esc oc}\t{esc ic}\t{esc fc}\t{esc dw}\t{d}\t{optCharStr dm}\t{optIntFields res}"
  let randRows := (randoms 1604 80).map fun s =>
    let d := match s % 3 with | 0 => 0 | 1 => 2 | _ => 3
    let mag : Int := Int.ofNat (draw (next s) 46 + 1)
    let plain := (formatMinor mag d).getD "1"
    let grouped := groupStr plain
    let (cell, dm) : String × Option Char :=
      match (s / 3) % 4 with
      | 0 => (grouped, some '.')
      | 1 => (swapDotComma grouped, some ',')
      | 2 => (replaceCharStr '.' ',' (replaceCharStr ',' ' ' grouped), some ',')
      | _ => (replaceCharStr '.' ',' (replaceCharStr ',' '\'' grouped), some ',')
    let ha := (s / 7) % 2 == 0
    let dir := ha && (s / 11) % 2 == 0
    let card := (s / 13) % 2 == 0
    let on := !ha && (s / 17) % 2 == 0
    let inn := !ha && (s / 29) % 2 == 0
    let fc := if (s / 31) % 3 == 0 then (if dm == some ',' then "1,5" else "1.5") else ""
    let turn := (s / 19) % 2 == 0
    let (ac, oc, ic, dw) :=
      if ha then
        if dir then (cell, "", "", if (s / 23) % 3 == 0 then "Payment" else if (s / 23) % 3 == 1 then "debit" else "credit")
        else (if (s / 23) % 2 == 0 then "\u2212\u2060" ++ cell else cell, "", "", "")
      else
        if (s / 23) % 2 == 0 then ("", if on then "-" ++ cell else cell, "", "")
        else ("", "", if inn then "-" ++ cell else cell, "")
    let res := statementAmount ha dir card on inn turn ac.toList oc.toList ic.toList fc.toList dw d dm
    s!"4\t{b01 ha}\t{b01 dir}\t{b01 card}\t{b01 on}\t{b01 inn}\t{b01 turn}\t{esc ac}\t{esc oc}\t{esc ic}\t{esc fc}\t{esc dw}\t{d}\t{optCharStr dm}\t{optIntFields res}"
  curatedRows ++ randRows

/-! ### Kind 5: webui/design readAmount / writeAmount -/

def kind5Rows : List String :=
  -- (text, code, decimals, sym, mark)
  let cases : List (String × String × Nat × String × String) :=
    [ ("1,234.5", "USD", 2, "$", "$"), ("1234.50", "USD", 2, "$", "$"),
      (" $1,234.50 ", "USD", 2, "$", "$"), ("$ 5", "USD", 2, "$", "$"),
      ("USD 5", "USD", 2, "$", "$"), (".5", "USD", 2, "$", "$"), ("5.", "USD", 2, "$", "$"),
      ("0", "USD", 2, "$", "$"), ("-12", "USD", 2, "$", "$"),
      ("\u221212.5", "USD", 2, "$", "$"), ("\u2212\u2060$1,234.50", "USD", 2, "$", "$"),
      ("\u2212\u20601,234.50", "USD", 2, "$", "$"), ("20 \u2212\u2060 3.50", "USD", 2, "$", "$"),
      ("-$12", "USD", 2, "$", "$"), ("$-12", "USD", 2, "$", "$"),
      ("1,234,567", "USD", 2, "$", "$"), ("5000", "JPY", 0, "¥", "¥"),
      ("¥5,000", "JPY", 0, "¥", "¥"), ("\u2212\u2060¥5,000", "JPY", 0, "¥", "¥"),
      ("1,234.500", "KWD", 3, "KWD", ""), ("\u2212\u2060KWD 1,234.500", "KWD", 3, "KWD", ""),
      ("$5", "CAD", 2, "CA$", "$"), ("CA$5", "CAD", 2, "CA$", "$"), ("CHF 5", "CHF", 2, "CHF", ""),
      ("12+8.50", "USD", 2, "$", "$"), ("$20 - $3.50", "USD", 2, "$", "$"),
      ("5 - 8", "USD", 2, "$", "$"), ("+5", "USD", 2, "$", "$"),
      ("1,000 + 1 + 2", "JPY", 0, "¥", "¥"),
      ("92233720368547758.07 - 92233720368547758.08", "USD", 2, "$", "$"),
      ("92,233,720,368,547,758.07", "USD", 2, "$", "$"),
      ("\u2212\u206092,233,720,368,547,758.08", "USD", 2, "$", "$"),
      -- Refused
      ("1,5", "USD", 2, "$", "$"), ("1,50", "USD", 2, "$", "$"),
      ("1.234,50", "USD", 2, "$", "$"), ("12,34,567", "USD", 2, "$", "$"),
      (",500", "USD", 2, "$", "$"), ("1234,567", "USD", 2, "$", "$"),
      ("1,234,", "USD", 2, "$", "$"), ("1.234", "USD", 2, "$", "$"),
      ("1.2.3", "USD", 2, "$", "$"), ("12.5", "JPY", 0, "¥", "¥"),
      ("abc", "USD", 2, "$", "$"), ("€5", "USD", 2, "$", "$"),
      ("--5", "USD", 2, "$", "$"), ("-", "USD", 2, "$", "$"),
      ("1e5", "USD", 2, "$", "$"), ("$", "USD", 2, "$", "$"),
      ("92233720368547758.07+0.01", "USD", 2, "$", "$"),
      ("12+", "USD", 2, "$", "$"), ("++5", "USD", 2, "$", "$"),
      ("2026-03-01", "USD", 2, "$", "$"), ("1+1,5", "USD", 2, "$", "$"),
      ("0,125", "USD", 2, "$", "$"), ("0,500", "KWD", 3, "KWD", ""),
      ("-0,125", "USD", 2, "$", "$"), ("\u2212\u20600,125", "USD", 2, "$", "$"),
      ("01,234", "USD", 2, "$", "$"), ("10 + 0,125", "USD", 2, "$", "$"),
      ("10 - 0,125", "USD", 2, "$", "$") ]
  let curatedRows := cases.map fun (txt, code, d, sym, mark) =>
    s!"5\t{esc txt}\t{code}\t{d}\t{optIntFields (readPageAmount txt d sym code mark)}"
  let randRows := (randoms 1605 80).map fun s =>
    let (code, d, sym, mark) :=
      match s % 3 with
      | 0 => ("JPY", 0, "¥", "¥")
      | 1 => ("USD", 2, "$", "$")
      | _ => ("KWD", 3, "KWD", "")
    let a := signedDraw s 62
    let plain := (formatMinor a d).getD "0"
    let grp := groupStr plain
    let txt :=
      if a < 0 && (s / 5) % 2 == 0 then
        "\u2212\u2060" ++ sym ++ String.ofList (grp.toList.drop 1)
      else if (s / 7) % 2 == 0 then sym ++ grp else grp
    s!"5\t{esc txt}\t{code}\t{d}\t{optIntFields (readPageAmount txt d sym code mark)}"
  curatedRows ++ randRows

/-! ### Kind 6: quantity Parse / Nearest / String / Minor -/

def kind6Rows : List String :=
  -- subkind 0: roundtrip q -> String -> Parse
  let edgeQs : List Int :=
    [0, 1, -1, 10, -10, 100000000, -100000000, 1960000000, -12345678, maxInt64, minInt64, minInt64 + 1]
  let randQs := (randoms 1606 100).map fun s => signedDraw s 62
  let rtRows := (edgeQs ++ randQs).map fun q =>
    s!"6\t0\t{q}\t{formatQuantity q}\t{optIntFields (parseQuantity (formatQuantity q))}"
  -- subkind 1: Parse + Nearest on curated + random >8-decimal numbers
  let curatedTexts : List String :=
    [ "19.6", " 0.00012 ", ".5", "5.", "-0.00000001", "+3", "1.500000000000", "0", "-0",
      "92233720368.54775807", "-92233720368.54775808",
      "0.123456784999", "0.123456785", "-0.123456785", "0.1234567850001", "-0.123456784999",
      " 2.999999999999999999", "0.000000001", "0.000000005", "-0.000000005",
      ".123456785", "-.123456785",
      "92233720368.547758074", "92233720368.547758075",
      "-92233720368.547758084", "-92233720368.547758085",
      "", ".", "-", "1,5", "1e3", "--1", "1.2.3", "92233720369", "one" ]
  let randTexts := (randoms 1607 120).map fun s =>
    let neg := (s % 2) == 0
    let whole := draw (next s) 20
    let k := 9 + (s / 3) % 10
    let fracDigs := (List.range k).map fun i =>
      let r := (next (s + i * 31 + 7) / 2 ^ 16) % 13
      match r with
      | 10 => '9' | 11 => '5' | 12 => '0' | d => digitChar (d % 10)
    (if neg then "-" else "") ++ toString whole ++ "." ++ String.ofList fracDigs
  let pnRows := (curatedTexts ++ randTexts).map fun txt =>
    s!"6\t1\t{esc txt}\t{optIntFields (parseQuantity txt)}\t{optIntFields (nearestQuantity txt)}"
  -- subkind 2: Decimal.Minor
  let minorCases := (edgeQs.take 10 ++ (randoms 1608 60).map (fun s => signedDraw s 54)).flatMap fun q =>
    [0, 2, 3, 8, 9].map fun d =>
      s!"6\t2\t{q}\t{d}\t{optIntFields (quantityMinor q d)}"
  rtRows ++ pnRows ++ minorCases

/-! ### Kind 7: currency.ParseQuote -/

def kind7Rows : List String :=
  let cases : List String :=
    [ "1.08", "1,08", " 1.08 ", "1 234.56", "1 234,567", "1234,567",
      "1 234", "1 234 567,89",
      "0,125", "0,925", ",925", "0.000001", "0.000000000001",
      "999999999999", "999999999999.999999999999", "0001.5000",
      "1,234", " 12,345 ", "123,456", "1,000", "01,234",
      "1,2 34", "1, 234", "1 ,234", "1,23 4", "1.2 34", "1 2,345", "1 2.34", "1 23", "1  234,567", "0 123,456",
      "0", "0.00", "-1.08", "+1.08", "1.234,56", "1,234.56", "1,234,567", "1,234,567.5", "12,34,567", "1,1234", "1,234.", "1.2.3",
      "", " ", "abc", "1000000000000", "0.0000000000001" ]
  let curatedRows := cases.map fun txt =>
    match parseQuote txt with
    | none => s!"7\t{esc txt}\t0\t0\t1"
    | some (n, d) => s!"7\t{esc txt}\t1\t{n}\t{d}"
  let randRows := (randoms 1609 60).map fun s =>
    let w := draw (next s) 18
    let f := draw (next (s + 1)) 18 + 1
    let sep := if s % 2 == 0 then "." else ","
    let txt := s!"{w}{sep}{f}"
    match parseQuote txt with
    | none => s!"7\t{esc txt}\t0\t0\t1"
    | some (n, d) => s!"7\t{esc txt}\t1\t{n}\t{d}"
  curatedRows ++ randRows

def main (args : List String) : IO Unit := do
  write args "read-numbers.tsv"
    (kind0Rows ++ kind1Rows ++ kind2Rows ++ kind3Rows ++ kind4Rows ++ kind5Rows ++ kind6Rows ++ kind7Rows)
