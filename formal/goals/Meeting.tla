---- MODULE Meeting ----
(***************************************************************************)
(* What a fund holds after two devices without a connection met            *)
(* (goals.Funds.Mend, syncengine.workOutAgain).                            *)
(*                                                                         *)
(* A purchase takes what the fund has when it comes, so the order decides. *)
(* One purchase was entered ahead before the devices parted, and its day   *)
(* comes on each of them. Each device can enter and remove a purchase of   *)
(* its own. One of them can move money by hand, and one can correct the    *)
(* purchase that waits: when both did, people choose, see SyncMerge. Then  *)
(* they meet, and the commands of one side are done again after those of   *)
(* the other one. The fund has to hold what one device gives that did all  *)
(* of it. formal/workflows/SyncReplay.tla has the rest of doing commands   *)
(* again: an Undo, what a choice gives up, and what an earlier sync did.   *)
(*                                                                         *)
(* DoAgain, TakeOnce, FollowCorrection, TwoOrders and KeepMoves switch the *)
(* guards off one at a time.                                               *)
(***************************************************************************)
EXTENDS Integers, Sequences, TLC

CONSTANTS Start, MostPrice, MostSteps,
          DoAgain, TakeOnce, FollowCorrection, TwoOrders, KeepMoves

Devices == {1, 2}
Ahead == 3                      \* the purchase that waits; 1 and 2 belong to the devices
Purchases == Devices \cup {Ahead}

VARIABLES
    price0, \* what the purchase that waits cost before the devices parted
    book,  \* device -> the fund, what each purchase costs (0 without one) and took, and whether the day came
    did,   \* device -> its commands since the devices parted
    met    \* the book after they met, or <<>>

vars == <<price0, book, did, met>>

Least(a, b) == IF a < b THEN a ELSE b
Other(d) == 3 - d

Before(price) == [fund |-> Start, price |-> [p \in Purchases |-> IF p = Ahead THEN price ELSE 0],
                  took |-> [p \in Purchases |-> 0], came |-> FALSE, own |-> Start]

Take(b, p) == LET now == Least(b.fund, b.price[p]) IN [b EXCEPT !.fund = @ - now, !.took[p] = now]
GiveBack(b, p) == [b EXCEPT !.fund = @ + b.took[p], !.took[p] = 0]

\* What a command does to a book. A step is its kind, its purchase and an amount.
Step(b, s) ==
    CASE s[1] = "enter" -> Take([b EXCEPT !.price[s[2]] = s[3]], s[2])
      [] s[1] = "remove" -> [GiveBack(b, s[2]) EXCEPT !.price[s[2]] = 0]
      [] s[1] = "correct" -> IF b.came /\ FollowCorrection
                             THEN Take([GiveBack(b, Ahead) EXCEPT !.price[Ahead] = s[3]], Ahead)
                             ELSE [b EXCEPT !.price[Ahead] = s[3]]
      [] s[1] = "move" -> [b EXCEPT !.fund = @ + s[3], !.own = @ + s[3]]
      [] s[1] = "day" -> IF b.came /\ TakeOnce THEN b ELSE [Take(b, Ahead) EXCEPT !.came = TRUE]

\* Nobody can take out what is not there.
Refused(b, s) == s[1] = "move" /\ b.fund + s[3] < 0

RECURSIVE Do(_, _), Works(_, _)
Do(b, steps) == IF steps = <<>> THEN b ELSE Do(Step(b, Head(steps)), Tail(steps))
Works(b, steps) == steps = <<>> \/ (~Refused(b, Head(steps)) /\ Works(Step(b, Head(steps)), Tail(steps)))

Init ==
    /\ price0 \in 1..MostPrice /\ book = [d \in Devices |-> Before(price0)]
    /\ did = [d \in Devices |-> <<>>] /\ met = <<>>

Has(d, kind) == \E i \in 1..Len(did[d]) : did[d][i][1] = kind

Act(d, s) ==
    /\ met = <<>> /\ Len(did[d]) < MostSteps /\ ~Refused(book[d], s)
    /\ book' = [book EXCEPT ![d] = Step(@, s)]
    /\ did' = [did EXCEPT ![d] = Append(@, s)]
    /\ UNCHANGED <<price0, met>>

Enter(d, cost) == book[d].price[d] = 0 /\ Act(d, <<"enter", d, cost>>)
Remove(d) == book[d].price[d] > 0 /\ Act(d, <<"remove", d, 0>>)
Correct(d, cost) == cost # book[d].price[Ahead] /\ ~Has(Other(d), "correct") /\ Act(d, <<"correct", Ahead, cost>>)
Move(d, more) == ~Has(Other(d), "move") /\ Act(d, <<"move", 0, more>>)
Day(d) == ~book[d].came /\ Act(d, <<"day", Ahead, 0>>)

\* What is done again: a hand that moved money counts as work of the app without KeepMoves.
Again(d) == IF KeepMoves THEN did[d] ELSE SelectSeq(did[d], LAMBDA s : s[1] # "move")

\* Without DoAgain the server's goal stays, and only the purchases come together.
Together ==
    IF ~DoAgain THEN [book[2] EXCEPT !.price[1] = book[1].price[1], !.price[Ahead] = IF Has(1, "correct") THEN book[1].price[Ahead] ELSE @]
    ELSE IF Works(book[2], Again(1)) \/ ~TwoOrders THEN Do(book[2], Again(1))
    ELSE Do(book[1], Again(2))

Meet == met = <<>> /\ met' = <<Together>> /\ UNCHANGED <<price0, book, did>>

Next ==
    \/ Meet
    \/ \E d \in Devices : Remove(d) \/ Day(d) \/ Move(d, 1) \/ Move(d, -1)
    \/ \E d \in Devices, cost \in 1..MostPrice : Enter(d, cost) \/ Correct(d, cost)

Spec == Init /\ [][Next]_vars

\* A book of one device, without any of the switches.
Once(b, s) ==
    IF s[1] = "day" /\ b.came THEN b
    ELSE IF s[1] = "correct" /\ b.came THEN Take([GiveBack(b, Ahead) EXCEPT !.price[Ahead] = s[3]], Ahead)
    ELSE Step(b, s)
RECURSIVE OneDevice(_, _), Allowed(_, _), Moved(_)
OneDevice(b, steps) == IF steps = <<>> THEN b ELSE OneDevice(Once(b, Head(steps)), Tail(steps))
Allowed(b, steps) == steps = <<>> \/ (~Refused(b, Head(steps)) /\ Allowed(Once(b, Head(steps)), Tail(steps)))
Moved(steps) == IF steps = <<>> THEN 0 ELSE (IF Head(steps)[1] = "move" THEN Head(steps)[3] ELSE 0) + Moved(Tail(steps))
InOrder(d) == did[d] \o did[Other(d)]

\* The fund is as on one device where somebody did all of it, in an order in which that can be done.
AsOneDevice == met = <<>> \/ \E d \in Devices :
    Allowed(Before(price0), InOrder(d)) /\ met[1] = OneDevice(Before(price0), InOrder(d))
\* One of the two orders can always be done, so nobody has to be asked.
SomeOrderWorks == met = <<>> \/ \E d \in Devices : Allowed(Before(price0), InOrder(d))
\* What people set aside is in the fund, or a purchase has it.
Conserved == met = <<>> \/
    met[1].fund + met[1].took[1] + met[1].took[2] + met[1].took[Ahead] = Start + Moved(did[1]) + Moved(did[2])
NeverBelowZero == met = <<>> \/ met[1].fund >= 0
\* No purchase takes more than it costs.
NoMoreThanItCosts == met = <<>> \/ \A p \in Purchases : met[1].took[p] <= met[1].price[p]
====
