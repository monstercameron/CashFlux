---- MODULE BillFund ----
(***************************************************************************)
(* What a budget puts aside for one bill that is spread over months, while *)
(* people change, stop, take up again, remove, pay and skip it             *)
(* (internal/smoothing/fund.go and internal/kernel/recurring/history.go).  *)
(* The sums of a month are proved in CashFlux.Fund; this is the order in   *)
(* which things happen.                                                    *)
(*                                                                         *)
(* A month has two moments, and the bill is due every second month. The    *)
(* bill keeps a list of what it was before each change: until when, for    *)
(* which due day it began to put money aside, through which due day it     *)
(* counts, and which due days the change let go: skipped, moved away or    *)
(* removed, so that nobody pays them any more. Nothing else is stored:     *)
(* what a month counts is worked out from that list, and a payment counts  *)
(* in its own month, by what it is more or less than the bill asked.       *)
(*                                                                         *)
(* `seen` is a ghost: what each month counted when it ended. A later event *)
(* must leave it, except an entry that is dated in that month.             *)
(*                                                                         *)
(* KeepList, CountPaid, GiveBack, FreeRest, CountAhead, LetGo, OwnMonth,   *)
(* UndoAll, PaidBefore and OffsetInFiled switch the guards off one at a    *)
(* time.                                                                   *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS Months, MaxOps, Asks, Pays, Starts,
          KeepList, CountPaid, GiveBack, FreeRest, CountAhead, LetGo, OwnMonth, UndoAll, PaidBefore, OffsetInFiled

Every == 2
End == 2 * Months
Ticks == 1..End
Month(t) == (t + 1) \div 2
None == 0
Horizon == End + 2 * Every
Categories == {1, 2}

VARIABLES
    now,
    past,     \* what the bill was before each change, the oldest first
    bill,     \* what it is: [first, ask, spread, due, gone, cat]
    paid,     \* the payments: due -> [on, amount, cat], or None on a due day without one
    skipped,  \* the due days that somebody skipped
    before,   \* for Undo: what it was before each command
    undone,   \* for Redo
    ops,
    seen      \* ghost

vars == <<now, past, bill, paid, skipped, before, undone, ops, seen>>
Dues == 1..Horizon
NoPay == [on |-> None, amount |-> 0, cat |-> None]

Min(S) == CHOOSE x \in S : \A y \in S : x <= y
Max(S) == CHOOSE x \in S : \A y \in S : x >= y
Up(a, b) == (a + b - 1) \div b
Pos(n) == IF n > 0 THEN n ELSE 0

RECURSIVE SumOver(_, _)
SumOver(S, f) == IF S = {} THEN 0 ELSE LET x == CHOOSE x \in S : TRUE IN f[x] + SumOver(S \ {x}, f)

(* The due days of a version. *)
Rhythm(v) == IF v.spread THEN {d \in Dues : d >= v.first /\ (d - v.first) % (2 * Every) = 0} ELSE {}

From(list, j) == IF j = 1 THEN 1 ELSE list[j - 1].until + 1

(* The version that is in force at the end of month m. *)
Last(list, m) == Max({j \in 1..(Len(list) + 1) : From(list, j) <= 2 * m})
At(list, b, j) == IF j <= Len(list) THEN list[j] ELSE [until |-> End, first |-> b.first, ask |-> b.ask, spread |-> b.spread, through |-> None, letGo |-> {}, full |-> {}, cat |-> b.cat]

(* The due days whose payment counts in full, because it was made while no money was put aside for them. *)
Full(list, k) == UNION {list[j].full : j \in 1..k}

(* The month of the change that ended version j. *)
Ended(list, j) == Month(From(list, j + 1))

(* The version among the first k to which a due day counts when month m ends, or 0. The first one that has it keeps it,
   until a change lets go of it. *)
RECURSIVE Owner(_, _, _)
Owner(list, k, d) ==
    IF k = 0 THEN 0
    ELSE IF d \in list[k].letGo \cup Full(list, k) THEN 0
    ELSE LET older == Owner(list, k - 1, d) IN IF older # 0 THEN older ELSE IF d \in Rhythm(list[k]) /\ d <= list[k].through THEN k ELSE 0

(* What a stop has settled is not asked for again after its month. *)
Settled(list, b, j, m) == \E r \in 1..(m - 1) : Last(list, r) > j /\ ~At(list, b, Last(list, r)).spread

(* The due days that count to versions that are over in month m, each with its version. *)
Closed(list, m) == {x \in (1..(Last(list, m) - 1)) \X Dues : Owner(list, Last(list, m) - 1, x[2]) = x[1]}
ClosedDues(list, b, m) == {x \in Closed(list, m) : ~Settled(list, b, x[1], m)}

AskOf(list, S) == SumOver(S, [x \in S |-> list[x[1]].ask])

(* What a payment that was less leaves in the fund when OwnMonth is off: the rule that was proposed first. *)
Saved(list, b, pays, m) ==
    IF OwnMonth THEN 0
    ELSE LET S == {d \in Dues : pays[d].on # None /\ Month(pays[d].on) = m - 1 /\ d \in Rhythm(At(list, b, Last(list, m))) /\ pays[d].amount < At(list, b, Last(list, m)).ask}
         IN SumOver(S, [d \in S |-> At(list, b, Last(list, m)).ask - pays[d].amount])

(* One month, as CashFlux.Fund.step. *)
Step(list, b, pays, m, fund) ==
    LET k == Last(list, m)
        v == At(list, b, k)
        closed == ClosedDues(list, b, m)
        own == {d \in Rhythm(v) : Owner(list, k - 1, d) = 0 /\ d \notin Full(list, k - 1)}
        due == AskOf(list, {x \in closed : Month(x[2]) = m}) + (IF \E d \in own : Month(d) = m THEN v.ask ELSE 0)
        letGo == {x \in (1..(k - 1)) \X Dues :
                    \E i \in 1..(k - 1) : /\ Ended(list, i) = m /\ x[2] \in list[i].letGo /\ Month(x[2]) < m
                                          /\ x[1] = IF Owner(list, i - 1, x[2]) # 0 THEN Owner(list, i - 1, x[2]) ELSE i}
        h == fund + (IF GiveBack THEN AskOf(list, letGo) ELSE 0) + Saved(list, b, pays, m)
        ahead == IF CountAhead THEN AskOf(list, {x \in closed : Month(x[2]) > m}) ELSE 0
        later == {Month(x[2]) : x \in {y \in closed : Month(y[2]) > m}}
        ownLater == {Month(d) : d \in {e \in own : Month(e) > m}}
        next == IF later # {} THEN Min(later) ELSE IF ownLater # {} THEN Min(ownLater) ELSE None
        ask == IF later # {} THEN AskOf(list, {x \in closed : Month(x[2]) = next}) ELSE v.ask
        part == IF next = None THEN 0 ELSE Up(Pos(ask - h), next - m + 1)
    IN IF ~v.spread
       THEN [fund |-> IF FreeRest THEN 0 ELSE Pos(h - due - ahead),
             counts |-> Pos(due - h) + Pos(ahead - Pos(h - due)) - (IF FreeRest THEN Pos(Pos(h - due) - ahead) ELSE 0)]
       ELSE IF due > 0 THEN [fund |-> Pos(h - due), counts |-> Pos(due - h)]
       ELSE [fund |-> h + part, counts |-> part]

RECURSIVE Fund(_, _, _, _)
Fund(list, b, pays, m) == IF m = 0 THEN 0 ELSE Step(list, b, pays, m, Fund(list, b, pays, m - 1)).fund

(* What the bill asked for a due day that counts, or nothing: then its payment counts in full. *)
Asked(list, b, d) ==
    LET owner == Owner(list, Len(list), d) IN IF owner # 0 THEN list[owner].ask ELSE IF d \in Rhythm(b) \ Full(list, Len(list)) THEN b.ask ELSE 0

Figure(list, b, pays, m) ==
    LET S == {d \in Dues : pays[d].on # None /\ Month(pays[d].on) = m}
    IN Step(list, b, pays, m, Fund(list, b, pays, m - 1)).counts + SumOver(S, [d \in S |-> pays[d].amount - Asked(list, b, d)])

Now(m) == Figure(past, bill, paid, m)

----
(* The one function that writes the list. `to` is what the bill is after the command; its first due day is worked out
   here. *)
Open(d, skips) == paid[d].on = None /\ d \notin skips

Record(to, skips) ==
    LET mine == {d \in Rhythm(bill) : Owner(past, Len(past), d) = 0 /\ d \notin Full(past, Len(past))}
        came == {d \in mine : d < now \/ (d = now /\ ~to.spread)}
        waits(d) == Open(d, skips) /\ d >= to.due /\ ~(to.gone /\ LetGo)
        counts == {d \in mine : (CountPaid /\ paid[d].on # None) \/ (d \in came /\ waits(d))}
        through == IF counts = {} THEN None ELSE Max(counts)
        this == Len(past) + 1
        older == {d \in Dues : Owner(past, Len(past), d) # 0 /\ paid[d].on = None /\ ~waits(d)}
        letGo == older \cup {d \in mine : d \notin counts /\ (d \in came \/ d < through)}
        entry == [until |-> now - 1, first |-> bill.first, ask |-> bill.ask, spread |-> bill.spread, through |-> through, letGo |-> letGo,
                  full |-> {}, cat |-> bill.cat]
        firsts == {d \in Dues : Month(d) >= Month(now) /\ d >= to.due /\ (d - to.due) % (2 * Every) = 0 /\ Open(d, skips)
                     /\ Owner(Append(past, entry), this, d) = 0}
        next == [to EXCEPT !.first = IF to.spread /\ firsts # {} THEN Min(firsts) ELSE Horizon + 1]
        began == From(past, this)
        full == IF PaidBefore THEN {d \in Rhythm(next) : paid[d].on # None /\ Owner(Append(past, entry), this, d) = 0 /\ d \notin Full(past, Len(past))} ELSE {}
        lost == {d \in mine : paid[d].on = None /\ ~waits(d)}
        same == to.spread = bill.spread /\ to.cat = bill.cat /\ (~to.spread \/ (to.ask = bill.ask /\ lost = {} /\ next.first \in mine))
        write == older # {} \/ (~same /\ (counts # {} \/ letGo # {} \/ full # {} \/ began # now))
    IN /\ past' = IF KeepList /\ write THEN Append(past, [entry EXCEPT !.full = full]) ELSE past
       /\ bill' = IF same /\ ~write THEN [to EXCEPT !.first = bill.first] ELSE next

Same(b) == [first |-> b.first, ask |-> b.ask, spread |-> b.spread, due |-> b.due, gone |-> b.gone, cat |-> b.cat]
Snapshot == [past |-> past, bill |-> bill, paid |-> paid, skipped |-> skipped, at |-> now]

Do ==
    /\ ops < MaxOps
    /\ ops' = ops + 1
    /\ before' = Append(before, Snapshot)
    /\ undone' = <<>>
    /\ UNCHANGED now

Change(to) ==
    /\ ~bill.gone /\ to # Same(bill)
    /\ Do
    /\ Record(to, skipped)
    /\ UNCHANGED <<paid, skipped, seen>>

(* The due day that a bill asks for next: the first one that nobody dealt with. *)
NextOpen == LET S == {d \in Dues : d >= bill.due /\ (d - bill.due) % (2 * Every) = 0 /\ Open(d, skipped)} IN IF S = {} THEN None ELSE Min(S)

Price == \E a \in Asks : Change([Same(bill) EXCEPT !.ask = a])
MoveDue == \E d \in now..End : Change([Same(bill) EXCEPT !.due = d])
MoveCat == \E c \in Categories : c # bill.cat /\ Change([Same(bill) EXCEPT !.cat = c])
Switch == Change([Same(bill) EXCEPT !.spread = ~bill.spread])
Remove == Change([Same(bill) EXCEPT !.spread = FALSE, !.gone = TRUE])

Skip ==
    /\ ~bill.gone /\ NextOpen # None
    /\ Do
    /\ skipped' = skipped \cup {NextOpen}
    /\ Record(Same(bill), skipped \cup {NextOpen})
    /\ UNCHANGED <<paid, seen>>

(* A payment is entered now and dated today or before, also in a month that is over. Any open due day can be paid, early
   and late, also when an earlier one is still open. *)
Pay ==
    \E d \in Dues, on \in 1..now, amount \in Pays :
        /\ ~bill.gone /\ d <= now + 3 * Every /\ d >= bill.due /\ (d - bill.due) % (2 * Every) = 0 /\ Open(d, skipped)
        /\ Do
        /\ paid' = [paid EXCEPT ![d] = [on |-> on, amount |-> amount, cat |-> bill.cat]]
        /\ seen' = IF Month(on) < Month(now) THEN [seen EXCEPT ![Month(on)] = @ + amount - Asked(past, bill, d)] ELSE seen
        /\ UNCHANGED <<past, bill, skipped>>

(* What was seen of the months before the command stays. Those from its month on are as if it had not been. *)
Back(to) ==
    /\ past' = IF UndoAll THEN to.past ELSE past
    /\ bill' = to.bill /\ paid' = to.paid /\ skipped' = to.skipped
    /\ UNCHANGED <<now, ops>>
    /\ LET from == Min({Month(to.at)} \cup {Month(paid[d].on) : d \in {e \in Dues : paid[e] # to.paid[e] /\ paid[e].on # None}}
                                      \cup {Month(to.paid[d].on) : d \in {e \in Dues : paid[e] # to.paid[e] /\ to.paid[e].on # None}})
       IN seen' = [m \in 1..Months |-> IF m >= from /\ m < Month(now) THEN Figure(to.past, to.bill, to.paid, m) ELSE seen[m]]

Undo ==
    /\ before # <<>>
    /\ Back(before[Len(before)])
    /\ undone' = Append(undone, [Snapshot EXCEPT !.at = before[Len(before)].at])
    /\ before' = SubSeq(before, 1, Len(before) - 1)

Redo ==
    /\ undone # <<>>
    /\ Back(undone[Len(undone)])
    /\ before' = Append(before, [Snapshot EXCEPT !.at = undone[Len(undone)].at])
    /\ undone' = SubSeq(undone, 1, Len(undone) - 1)

Tick ==
    /\ now < End
    /\ now' = now + 1
    /\ seen' = IF Month(now') > Month(now) THEN [seen EXCEPT ![Month(now)] = Now(Month(now))] ELSE seen
    /\ UNCHANGED <<past, bill, paid, skipped, before, undone, ops>>

Init ==
    /\ now = 1 /\ past = <<>> /\ skipped = {} /\ before = <<>> /\ undone = <<>> /\ ops = 0
    /\ \E d \in Starts, a \in Asks : bill = [first |-> d, ask |-> a, spread |-> TRUE, due |-> d, gone |-> FALSE, cat |-> 1]
    /\ paid = [d \in Dues |-> NoPay]
    /\ seen = [m \in 1..Months |-> 0]

Next == Tick \/ Price \/ MoveDue \/ MoveCat \/ Switch \/ Remove \/ Skip \/ Pay \/ Undo \/ Redo

Spec == Init /\ [][Next]_vars

----
(* **No later event changes a month that is over.** *)
MonthsStay == \A m \in 1..(Month(now) - 1) : Now(m) = seen[m]

RECURSIVE UpTo(_)
UpTo(m) == IF m = 0 THEN 0 ELSE Now(m) + UpTo(m - 1)

Payments == SumOver({d \in Dues : paid[d].on # None}, [d \in {e \in Dues : paid[e].on # None} |-> paid[d].amount])

(* What was asked for due days that have come and wait for their payment. *)
Waiting == AskOf(past, {x \in (1..Len(past)) \X Dues : Owner(past, Len(past), x[2]) = x[1] /\ paid[x[2]].on = None})

(* **The law.** When the bill has stopped, the budgets have counted what was paid for it, and what waits for a payment that
   is still open. A removed bill waits for none, so it is exactly what was paid. *)
TheLaw == ~bill.spread => UpTo(Month(now)) = Payments + Waiting
RemovedIsPaid == bill.gone => UpTo(Month(now)) = Payments

(* No due day is taken off twice: all that the months took for due days, with what is put aside now, is what they put
   aside. *)
Taken == AskOf(past, {x \in Closed(past, Month(now)) : Month(x[2]) <= Month(now)})
OnlyOnce ==
    bill.spread =>
        LET own == {d \in Rhythm(bill) \ Full(past, Len(past)) : Owner(past, Len(past), d) = 0 /\ Month(d) <= Month(now)}
            settled == {x \in Closed(past, Month(now)) : Month(x[2]) > Month(now) /\ Settled(past, bill, x[1], Month(now))}
            off == LET S == {d \in Dues : paid[d].on # None} IN SumOver(S, [d \in S |-> paid[d].amount - Asked(past, bill, d)])
        IN UpTo(Month(now)) = Taken + AskOf(past, settled) + bill.ask * Cardinality(own) + Fund(past, bill, paid, Month(now)) + off

(* The category of the version that owns due day d. *)
OwnerCat(list, b, d) ==
    LET owner == Owner(list, Len(list), d)
    IN IF owner # 0 THEN list[owner].cat ELSE b.cat

(* Where a payment's set-aside offset is applied: in the payment's filed category when
   OffsetInFiled holds, or in the due day's owner category when it is broken (F1/F2). *)
OffsetCat(list, b, p, d) ==
    IF OffsetInFiled THEN p.cat ELSE OwnerCat(list, b, d)

(* **The payment is taken off in the budget in which it is filed.** *)
OffsetMatchesFiled ==
    \A d \in Dues : paid[d].on # None /\ Asked(past, bill, d) > 0 => OffsetCat(past, bill, paid[d], d) = paid[d].cat
====
