---- MODULE TransferFX ----
(***************************************************************************)
(* Multi-currency transfers with explicit exchange rates and separate fees *)
(* (internal/transfer/transfer.go and transfer.go, save.go, remove.go in   *)
(* internal/kernel/transactions).                                          *)
(*                                                                         *)
(* Transfers move money from a source account (in USD) to either another   *)
(* USD account or a EUR account, with an optional transfer fee charged on  *)
(* the source account as its own non-transfer spending entry.              *)
(*                                                                         *)
(* Cross-currency transfers either convert at the saved rational exchange  *)
(* rate (half away from zero) or record an explicit destination amount.    *)
(* Two pages observe the ledger and may edit, end or remove the transfer   *)
(* from either side while the saved rate table or another page changes.    *)
(*                                                                         *)
(* Guards (each has a dedicated *.broken.cfg that switches only it off):   *)
(*   CheckRate               refuse rate-converted FX when rate is missing *)
(*   CheckPositiveConverted  refuse FX conversion that rounds down to 0    *)
(*   SeparateFee             book fees separately, never folded into legs  *)
(*   CheckExplicitReceived   require positive received on FX transfer edit *)
(*   BothSides               apply create/edit/end/remove/undo to all legs *)
(*   CheckSeen               refuse edits/ends/removes on stale page views *)
(*   CheckSameCurrencyAmount require equal leg magnitudes in one currency  *)
(*   CheckUndo               refuse undoing a transfer after later changes *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS
    Pages,
    CheckRate,
    CheckPositiveConverted,
    SeparateFee,
    CheckExplicitReceived,
    BothSides,
    CheckSeen,
    CheckSameCurrencyAmount,
    CheckUndo

None == "none"

Checking == "checking"
Savings  == "savings"
Euro     == "euro"

USD == "USD"
EUR == "EUR"

CurrOf(a) == IF a = Euro THEN EUR ELSE USD

Pairs == {
    [from |-> Checking, to |-> Savings],
    [from |-> Checking, to |-> Euro]
}

Slots == {"out", "in", "fee"}
TransferSlots == {"out", "in"}

Amounts == {1, 2}
Fees == {0, 1}
ExplicitReceived == {0, 1, 2}

\* Saved exchange rate from USD minor units to EUR minor units as num / den.
NoRate    == [num |-> 0, den |-> 0]
SmallRate == [num |-> 1, den |-> 3] \* 1 -> 0 (rounds to zero), 2 -> 1 (drift +1)
BigRate   == [num |-> 3, den |-> 2] \* 1 -> 2 (exact half tie, drift +1), 2 -> 3 (exact)
AllRates  == {NoRate, SmallRate, BigRate}

MaxChanges == 3

EmptyRow == [
    kind    |-> "none",
    acct    |-> None,
    curr    |-> None,
    dir     |-> 0,
    size    |-> 0,
    other   |-> None,
    version |-> 0
]

NoReq == [
    active   |-> FALSE,
    from     |-> None,
    to       |-> None,
    amt      |-> 0,
    fee      |-> 0,
    rate     |-> NoRate,
    explicit |-> FALSE
]

HasRate(r) == r.num > 0 /\ r.den > 0

\* Exact rational conversion rounded half away from zero, matching Lean's roundNat.
Convert(amt, r) ==
    IF r.den > 0 THEN (2 * amt * r.num + r.den) \div (2 * r.den)
    ELSE 0

VARIABLES
    book,            \* slot -> transaction record (version 0 when absent/deleted)
    fxRate,          \* current saved USD->EUR rate (may be NoRate)
    page,            \* page -> slot -> version shown on that page (0 when absent)
    changes,         \* number of committed mutations, bounding search depth
    req,             \* parameters of the currently active transfer, or NoReq
    createdVer,      \* version stamped on the latest CreateTransfer receipt, or 0
    clobbered,       \* ghost: UndoCreate ran after a leg changed since creation
    blind,           \* ghost: a page acted on a stale transaction version
    usedMissingRate, \* ghost: a rate-converted FX transfer booked without a rate
    feeHidden,       \* ghost: a fee was folded into a transfer leg instead of booked separately
    badCrossEdit     \* ghost: a cross-currency transfer was edited without a positive received amount

vars == <<book, fxRate, page, changes, req, createdVer, clobbered, blind, usedMissingRate, feeHidden, badCrossEdit>>

Init ==
    /\ book = [s \in Slots |-> EmptyRow]
    /\ fxRate \in AllRates
    /\ page = [p \in Pages |-> [s \in Slots |-> 0]]
    /\ changes = 0
    /\ req = NoReq
    /\ createdVer = 0
    /\ clobbered = FALSE
    /\ blind = FALSE
    /\ usedMissingRate = FALSE
    /\ feeHidden = FALSE
    /\ badCrossEdit = FALSE

There(s) == book[s].version > 0
Paired(s) == book[s].other /= None

Look(p) ==
    /\ page' = [page EXCEPT ![p] = [s \in Slots |-> book[s].version]]
    /\ UNCHANGED <<book, fxRate, changes, req, createdVer, clobbered, blind, usedMissingRate, feeHidden, badCrossEdit>>

SetRate(r) ==
    /\ r /= fxRate
    /\ fxRate' = r
    /\ UNCHANGED <<book, page, changes, req, createdVer, clobbered, blind, usedMissingRate, feeHidden, badCrossEdit>>

\* A page command on slot s requires the page to have seen s, s to exist, and (when CheckSeen
\* holds) the current version to match what the page showed.
May(p, s) == page[p][s] > 0 /\ There(s) /\ (CheckSeen => page[p][s] = book[s].version)

CreateTransfer(from, to, amt, fee, explicitRecv) ==
    /\ changes < MaxChanges
    /\ ~There("out") /\ ~There("in") /\ ~There("fee")
    /\ LET sameCurr == CurrOf(from) = CurrOf(to)
           missing  == ~sameCurr /\ explicitRecv = 0 /\ ~HasRate(fxRate)
           arr      == IF sameCurr THEN
                           (IF CheckSameCurrencyAmount THEN amt
                            ELSE IF explicitRecv > 0 THEN explicitRecv ELSE amt)
                       ELSE IF explicitRecv > 0 THEN explicitRecv
                       ELSE IF HasRate(fxRate) THEN Convert(amt, fxRate)
                       ELSE amt \* buggy 1:1 fallback when CheckRate is disabled
           hideFee  == (~SeparateFee) /\ fee > 0
           outSize  == IF hideFee THEN amt + fee ELSE amt
           nextVer  == changes + 2
           outRow   == [kind |-> "transfer", acct |-> from, curr |-> CurrOf(from),
                        dir |-> -1, size |-> outSize, other |-> "in", version |-> nextVer]
           inRow    == [kind |-> "transfer", acct |-> to, curr |-> CurrOf(to),
                        dir |-> 1, size |-> arr, other |-> "out", version |-> nextVer]
           feeRow   == IF fee > 0 /\ ~hideFee THEN
                           [kind |-> "fee", acct |-> from, curr |-> CurrOf(from),
                            dir |-> -1, size |-> fee, other |-> None, version |-> nextVer]
                       ELSE EmptyRow
       IN
       /\ CheckRate => ~missing
       /\ CheckPositiveConverted => (arr > 0)
       /\ book' = IF BothSides THEN
                      [book EXCEPT !["out"] = outRow, !["in"] = inRow, !["fee"] = feeRow]
                  ELSE
                      [book EXCEPT !["out"] = outRow, !["fee"] = feeRow]
       /\ req' = [active |-> TRUE, from |-> from, to |-> to, amt |-> amt, fee |-> fee,
                  rate |-> fxRate, explicit |-> (explicitRecv > 0)]
       /\ createdVer' = nextVer
       /\ usedMissingRate' = (usedMissingRate \/ missing)
       /\ feeHidden' = (feeHidden \/ hideFee)
       /\ changes' = changes + 1
       /\ UNCHANGED <<fxRate, page, clobbered, blind, badCrossEdit>>

EditTransfer(p, s, newAmt, newRecv) ==
    /\ changes < MaxChanges
    /\ s \in TransferSlots
    /\ May(p, s) /\ Paired(s)
    /\ LET u        == book[s].other
           sameCurr == book[s].curr = book[u].curr
           otherAmt == IF sameCurr THEN
                           (IF CheckSameCurrencyAmount THEN newAmt
                            ELSE IF newRecv > 0 THEN newRecv ELSE newAmt)
                       ELSE newRecv
           nextVer  == changes + 2
           newOut   == IF s = "out" THEN newAmt ELSE otherAmt
       IN
       /\ CheckExplicitReceived => (sameCurr \/ newRecv > 0)
       /\ (newAmt /= book[s].size \/ otherAmt /= book[u].size)
       /\ book' = IF BothSides THEN
                      [book EXCEPT ![s] = [book[s] EXCEPT !.size = newAmt, !.version = nextVer],
                                   ![u] = [book[u] EXCEPT !.size = otherAmt, !.version = nextVer]]
                  ELSE
                      [book EXCEPT ![s] = [book[s] EXCEPT !.size = newAmt, !.version = nextVer]]
       /\ req' = [req EXCEPT !.amt = newOut,
                             !.explicit = IF ~sameCurr THEN TRUE ELSE req.explicit]
       /\ badCrossEdit' = (badCrossEdit \/ (~sameCurr /\ newRecv = 0))
       /\ blind' = (blind \/ page[p][s] /= book[s].version)
       /\ changes' = changes + 1
       /\ UNCHANGED <<fxRate, page, createdVer, clobbered, usedMissingRate, feeHidden>>

EndTransfer(p, s) ==
    /\ changes < MaxChanges
    /\ s \in TransferSlots
    /\ May(p, s) /\ Paired(s)
    /\ LET u       == book[s].other
           nextVer == changes + 2
       IN
       /\ book' = IF BothSides THEN
                      [book EXCEPT ![s] = [book[s] EXCEPT !.kind = "payment", !.other = None, !.version = nextVer],
                                   ![u] = [book[u] EXCEPT !.kind = "payment", !.other = None, !.version = nextVer]]
                  ELSE
                      [book EXCEPT ![s] = [book[s] EXCEPT !.kind = "payment", !.other = None, !.version = nextVer]]
       /\ req' = NoReq
       /\ blind' = (blind \/ page[p][s] /= book[s].version)
       /\ changes' = changes + 1
       /\ UNCHANGED <<fxRate, page, createdVer, clobbered, usedMissingRate, feeHidden, badCrossEdit>>

RemoveTransfer(p, s) ==
    /\ changes < MaxChanges
    /\ s \in TransferSlots
    /\ May(p, s)
    /\ LET u == book[s].other
       IN
       /\ book' = IF BothSides /\ Paired(s) THEN
                      [book EXCEPT ![s] = EmptyRow, ![u] = EmptyRow]
                  ELSE
                      [book EXCEPT ![s] = EmptyRow]
       /\ req' = NoReq
       /\ blind' = (blind \/ page[p][s] /= book[s].version)
       /\ changes' = changes + 1
       /\ UNCHANGED <<fxRate, page, createdVer, clobbered, usedMissingRate, feeHidden, badCrossEdit>>

\* Undo the transfer creation receipt: atomically removes out, in, and fee only when nothing has
\* changed since creation (mirrors Kernel.Undo conflict check).
UndoCreate ==
    /\ changes < MaxChanges
    /\ createdVer > 0
    /\ LET stale ==
               \/ book["out"].version /= createdVer
               \/ book["in"].version /= createdVer
               \/ (There("fee") /\ book["fee"].version /= createdVer)
       IN
       /\ CheckUndo => ~stale
       /\ book' = IF BothSides THEN
                      [book EXCEPT !["out"] = EmptyRow, !["in"] = EmptyRow, !["fee"] = EmptyRow]
                  ELSE
                      [book EXCEPT !["out"] = EmptyRow]
       /\ req' = NoReq
       /\ createdVer' = 0
       /\ clobbered' = (clobbered \/ stale)
       /\ changes' = changes + 1
       /\ UNCHANGED <<fxRate, page, blind, usedMissingRate, feeHidden, badCrossEdit>>

Next ==
    \/ \E p \in Pages : Look(p)
    \/ \E r \in AllRates : SetRate(r)
    \/ \E pair \in Pairs, amt \in Amounts, fee \in Fees, explicitRecv \in ExplicitReceived :
         CreateTransfer(pair.from, pair.to, amt, fee, explicitRecv)
    \/ \E p \in Pages, s \in TransferSlots :
         \/ \E newAmt \in Amounts, newRecv \in ExplicitReceived : EditTransfer(p, s, newAmt, newRecv)
         \/ EndTransfer(p, s)
         \/ RemoveTransfer(p, s)
    \/ UndoCreate

Spec == Init /\ [][Next]_vars

----
\* Dual-leg pairing invariant: every paired leg has a live partner on a different account with
\* opposite direction and strictly positive amounts; no fee row is ever a transfer.
PairedLegs ==
    /\ \A s \in Slots : There(s) /\ Paired(s) =>
         LET u == book[s].other IN
           /\ u \in Slots /\ u /= s
           /\ There(u)
           /\ book[s].kind = "transfer" /\ book[u].kind = "transfer"
           /\ book[u].other = s
           /\ book[u].acct /= book[s].acct
           /\ book[s].dir + book[u].dir = 0
           /\ book[s].size > 0 /\ book[u].size > 0
    /\ There("fee") =>
         /\ book["fee"].kind = "fee"
         /\ ~Paired("fee")
         /\ book["fee"].dir = -1
         /\ book["fee"].size > 0

\* Fee visibility invariant: fees are always booked as a separate non-transfer spending row on
\* the source account and never folded into the transfer principal.
FeeNotHidden ==
    /\ ~feeHidden
    /\ (req.active /\ req.fee > 0) =>
         /\ There("fee")
         /\ book["fee"].kind = "fee"
         /\ book["fee"].acct = req.from
         /\ book["fee"].curr = CurrOf(req.from)
         /\ book["fee"].size = req.fee
         /\ There("out") => book["out"].size = req.amt
    /\ (req.active /\ req.fee = 0) => ~There("fee")

\* FX rate guard invariant: a rate-converted cross-currency transfer never books without a
\* positive saved rate whose converted destination amount is strictly positive.
RateRequired ==
    /\ ~usedMissingRate
    /\ (req.active /\ CurrOf(req.from) /= CurrOf(req.to) /\ ~req.explicit) =>
         HasRate(req.rate) /\ Convert(req.amt, req.rate) > 0

\* Conservation invariant: same-currency legs match exactly; rate-converted FX legs match exact
\* half-away-from-zero conversion with drift bounded by half a destination minor unit; source
\* outflow plus fee equals exact requested principal plus fee.
Conservation ==
    /\ ~badCrossEdit
    /\ \A s \in Slots : There(s) /\ Paired(s) =>
         LET u == book[s].other IN
           book[s].curr = book[u].curr => book[s].size = book[u].size
    /\ (req.active /\ There("out") /\ There("in")) =>
         LET outAmt == book["out"].size
             inAmt  == book["in"].size
             feeAmt == IF There("fee") THEN book["fee"].size ELSE 0
         IN
         /\ outAmt + feeAmt = req.amt + req.fee
         /\ IF CurrOf(req.from) = CurrOf(req.to) THEN
                inAmt = outAmt
            ELSE IF ~req.explicit /\ HasRate(req.rate) THEN
                LET drift == inAmt * req.rate.den - outAmt * req.rate.num IN
                /\ inAmt = Convert(outAmt, req.rate)
                /\ 2 * drift <= req.rate.den
                /\ (0 - req.rate.den) <= 2 * drift
            ELSE
                /\ outAmt > 0 /\ inAmt > 0
                /\ book["out"].curr = CurrOf(req.from)
                /\ book["in"].curr = CurrOf(req.to)

\* Optimistic concurrency invariant: no command mutates a version that the page has not seen.
Seen == ~blind

\* Undo safety invariant: undoing a transfer creation never clobbers a later edit, end, or removal.
UndoNoClobber == ~clobbered
====
