---- MODULE SyncReplay ----
(***************************************************************************)
(* How commands are done again after two devices met (syncengine:          *)
(* replay.go). What a goal gives depends on the order in which purchases   *)
(* come, so the commands of one side are done again after those of the     *)
(* other. formal/goals/Meeting.tla has why. This is about what is in the   *)
(* histories besides plain commands.                                       *)
(*                                                                         *)
(* An Undo is done again as an Undo. A purchase that comes back is none    *)
(* that somebody just made: the goal pays what it had paid, and nothing    *)
(* for one from before the goal began.                                     *)
(*                                                                         *)
(* A choice can give up commands of both sides. Then there is no side with *)
(* everything on which the others could be done, so that one side goes     *)
(* back to before the first that is given up, and what stays of it is done *)
(* again as well.                                                          *)
(*                                                                         *)
(* An earlier sync can have worked something out, which is nobody's        *)
(* command. It is not done again. So when it is taken back with the rest,  *)
(* the side goes back to before all of its commands.                       *)
(*                                                                         *)
(* UndoIsUndo, GoesBack and BeforeRepairs switch the guards off one at a   *)
(* time.                                                                   *)
(***************************************************************************)
EXTENDS Integers, Sequences, TLC

CONSTANTS Start, MostPrice, MostSteps,
          UndoIsUndo, GoesBack, BeforeRepairs

Devices == {1, 2}
Old == 3                        \* a purchase from before the goal began, which it never paid
Third == 4                      \* one of a third device, which an earlier sync brought to the first one
Purchases == Devices \cup {Old, Third}

VARIABLES
    hist,  \* device -> its history: what was done to which purchase, its price, and the book before it
    book,  \* device -> what the goal has, and what each purchase costs (0 without one) and got from it
    waits, \* whether a sync brought the purchase of the third device and has not worked out yet what the goal gives
    met    \* what came out, and what one device gives, or <<>>

vars == <<hist, book, waits, met>>

Least(a, b) == IF a < b THEN a ELSE b
\* back is what the goal got back when a purchase was removed.
Begin == [has |-> Start, price |-> [p \in Purchases |-> IF p = Old THEN 1 ELSE 0],
          got |-> [p \in Purchases |-> 0], back |-> [p \in Purchases |-> 0]]

Buy(b, p, cost) == LET now == Least(b.has, cost) IN [b EXCEPT !.has = @ - now, !.price[p] = cost, !.got[p] = now]
Remove(b, p) == [b EXCEPT !.has = @ + b.got[p], !.price[p] = 0, !.got[p] = 0, !.back[p] = b.got[p]]
PutBack(b, p, cost) == [b EXCEPT !.has = @ - b.back[p], !.price[p] = cost, !.got[p] = b.back[p]]

\* One entry of a history, done again. exact says that an Undo is one.
Step(b, e, exact) ==
    CASE e.kind \in {"buy", "came"} -> Buy(b, e.of, e.cost) \* a purchase of somebody else is bought here as well
      [] e.kind \in {"remove", "undo buy"} -> Remove(b, e.of)
      [] e.kind = "undo remove" -> IF exact THEN PutBack(b, e.of, e.cost) ELSE Buy(b, e.of, e.cost)
      [] e.kind = "repair" -> b                             \* nobody's command

RECURSIVE Do(_, _, _)
Do(b, entries, exact) == IF entries = <<>> THEN b ELSE Do(Step(b, Head(entries), exact), Tail(entries), exact)

Init == hist = [d \in Devices |-> <<>>] /\ book = [d \in Devices |-> Begin] /\ waits = FALSE /\ met = <<>>

Add(d, kind, p, cost, next) ==
    /\ met = <<>> /\ Len(hist[d]) < MostSteps
    /\ hist' = [hist EXCEPT ![d] = Append(@, [kind |-> kind, of |-> p, cost |-> cost, before |-> book[d]])]
    /\ book' = [book EXCEPT ![d] = next]
    /\ UNCHANGED met

Buys(d, cost) == book[d].price[d] = 0 /\ Add(d, "buy", d, cost, Buy(book[d], d, cost)) /\ UNCHANGED waits
\* Only the second device does something with the old one: when both do, people choose.
Removes(d, p) ==
    /\ p = d \/ (p = Old /\ d = 2)
    /\ book[d].price[p] > 0 /\ Add(d, "remove", p, book[d].price[p], Remove(book[d], p)) /\ UNCHANGED waits
Last(d) == hist[d][Len(hist[d])]
Undoes(d) ==
    /\ hist[d] # <<>> /\ Last(d).kind \in {"buy", "remove"}
    /\ Add(d, IF Last(d).kind = "buy" THEN "undo buy" ELSE "undo remove", Last(d).of, Last(d).cost,
           [Last(d).before EXCEPT !.back[Last(d).of] = IF Last(d).kind = "buy" THEN book[d].got[Last(d).of] ELSE @])
    /\ UNCHANGED waits
\* An earlier sync. The purchase has its own time in the history, so that commands of this device can come after it that did
\* not know it. What the goal gives is worked out at the end.
Comes(cost) ==
    /\ ~waits /\ book[1].price[Third] = 0 /\ Len(hist[1]) + 1 < MostSteps
    /\ Add(1, "came", Third, cost, [book[1] EXCEPT !.price[Third] = cost]) /\ waits' = TRUE
Repairs == waits /\ Add(1, "repair", Third, 0, Do(Begin, hist[1], TRUE)) /\ waits' = FALSE

----
Is(b) == [has |-> b.has, price |-> b.price, got |-> b.got]
Kept(entries, gone) == SelectSeq(entries, LAMBDA e : e.of \notin gone)
LostIn(entries, gone) == {i \in 1..Len(entries) : entries[i].of \in gone}
Min(S) == CHOOSE x \in S : \A y \in S : x <= y

\* The first entry of a side that is taken back, or one after the last.
From(entries, gone) ==
    IF LostIn(entries, gone) = {} THEN Len(entries) + 1
    ELSE LET first == Min(LostIn(entries, gone)) IN
         IF BeforeRepairs /\ \E i \in first..Len(entries) : entries[i].kind = "repair" THEN 1 ELSE first

\* What a side has without what it gave up, and then the commands of the other side.
DoneFirst(a, gone) ==
    LET z == 3 - a
        at == From(hist[a], gone[a])
        base == IF at > Len(hist[a]) THEN book[a] ELSE hist[a][at].before
        again == Kept(SubSeq(hist[a], at, Len(hist[a])), gone[a])
    IN Do(base, again \o Kept(hist[z], gone[z]), UndoIsUndo)

\* Without going back, the records of both are put together, and the goal is what the server has.
AsTheyAre(gone) ==
    [has |-> book[2].has,
     price |-> [p \in Purchases |-> IF p \in gone[1] \cup gone[2] THEN 0 ELSE IF p \in {1, Third} THEN book[1].price[p] ELSE book[2].price[p]],
     got |-> [p \in Purchases |-> IF p \in gone[1] \cup gone[2] THEN 0 ELSE book[2].got[p]]]

Meet(gone) ==
    /\ met = <<>> /\ ~waits
    /\ LET back(d) == Len(hist[d]) + 1 - From(hist[d], gone[d])
           a == IF back(2) <= back(1) THEN 2 ELSE 1 \* the server's side first, unless less is taken back the other way
           both == LostIn(hist[1], gone[1]) # {} /\ LostIn(hist[2], gone[2]) # {}
       IN met' = <<[is |-> IF both /\ ~GoesBack THEN AsTheyAre(gone) ELSE Is(DoneFirst(a, gone)),
                    one |-> Is(Do(Begin, Kept(hist[a], gone[a]) \o Kept(hist[3 - a], gone[3 - a]), TRUE))]>>
    /\ UNCHANGED <<hist, book, waits>>

Next ==
    \/ \E d \in Devices : Undoes(d) \/ (\E cost \in 1..MostPrice : Buys(d, cost)) \/ (\E p \in Purchases : Removes(d, p))
    \/ Repairs \/ \E cost \in 1..MostPrice : Comes(cost)
    \* A choice gives up everything that a device did to a purchase. Without one, nothing is given up.
    \/ \E one \in SUBSET {1, Third}, two \in SUBSET {2, Old} : Meet(<<one, two>>)

Spec == Init /\ [][Next]_vars

\* Every device has what one device gives that did all that stays.
LikeOne == met = <<>> \/ met[1].is = met[1].one
\* A goal never pays for what was there before it began.
OldIsNotPaid == met = <<>> \/ met[1].is.got[Old] = 0
\* Nothing appears or is lost: the goal has what it did not give.
Adds == met = <<>> \/ met[1].is.has + met[1].is.got[1] + met[1].is.got[2] + met[1].is.got[Old] + met[1].is.got[Third] = Start
====
