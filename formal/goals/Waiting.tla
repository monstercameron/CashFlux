---- MODULE Waiting ----
(***************************************************************************)
(* What a fund holds while days pass (goals.Funds and                      *)
(* internal/kernelread/goalbook).                                          *)
(*                                                                         *)
(* A purchase or a refund that is entered ahead waits for its day. Nothing *)
(* is saved when a day comes. So what is stored can be behind, and every   *)
(* command and every page first settles what has fallen due, in the order  *)
(* of the days. The ghost is a book in which everything happens on its     *)
(* day: nobody may ever see anything else.                                 *)
(*                                                                         *)
(* SettleFirst, ByDay, AtMost and TakeAgain switch the guards off one at a *)
(* time.                                                                   *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Purchases, \* numbers, which give the order within a day
          LastDay, MostSetAside, MostPrice,
          SettleFirst, ByDay, AtMost, TakeAgain

VARIABLES
    today,
    price, day,    \* purchase -> what it costs, 0 when there is none, and its day
    came, cameOn,  \* purchase -> what its linked refund is worth, 0 without one, and its day
    book,          \* what is stored: the fund, and what each purchase took and got back
    buys, refunds, \* the purchases and the refunds that wait
    own,           \* ghost: what people set aside, less what they took out by hand
    ghost          \* the book in which everything happens on its day

vars == <<today, price, day, came, cameOn, book, buys, refunds, own, ghost>>

Least(a, b) == IF a < b THEN a ELSE b
Later(a, b) == IF a < b THEN b ELSE a

Empty == [fund |-> 0, took |-> [p \in Purchases |-> 0], back |-> [p \in Purchases |-> 0]]

Init ==
    /\ today = 1 /\ own = 0
    /\ price = [p \in Purchases |-> 0] /\ day = [p \in Purchases |-> 1]
    /\ came = [p \in Purchases |-> 0] /\ cameOn = [p \in Purchases |-> 1]
    /\ book = Empty /\ ghost = Empty /\ buys = {} /\ refunds = {}

\* A purchase takes what it costs, or all there is.
Buy(b, p) ==
    LET now == Least(b.fund, price[p]) IN
    [b EXCEPT !.fund = @ - now, !.took[p] = now]

\* What came back of a purchase becomes what its refund is worth. When that is less than before, the
\* purchase takes it again, as far as it is there.
Refund(b, p, worth) ==
    LET due == IF AtMost THEN Least(worth, b.took[p]) ELSE worth
        again == Least(b.fund, b.back[p] - due)
    IN IF due >= b.back[p]
       THEN [b EXCEPT !.fund = @ + due - b.back[p], !.back[p] = due]
       ELSE IF TakeAgain
       THEN [b EXCEPT !.fund = @ - again, !.took[p] = @ - (b.back[p] - due - again), !.back[p] = due]
       ELSE [b EXCEPT !.back[p] = due]

\* Purchases before refunds, and those of one kind by their number.
Rank(kind, p) == (IF kind = "buy" THEN 0 ELSE 10) + p
Place(kind, p, on) == (IF ByDay THEN 100 * on ELSE 0) + Rank(kind, p)

RECURSIVE Settle(_, _, _)
Settle(b, waiting, back) ==
    LET all == {<<"buy", p, day[p]>> : p \in waiting} \cup {<<"refund", p, Later(cameOn[p], day[p])>> : p \in back}
        due == {e \in all : e[3] <= today}
    IN IF due = {} THEN b
       ELSE LET first == CHOOSE e \in due : \A f \in due : Place(e[1], e[2], e[3]) <= Place(f[1], f[2], f[3])
            IN IF first[1] = "buy"
               THEN Settle(Buy(b, first[2]), waiting \ {first[2]}, back)
               ELSE Settle(Refund(b, first[2], came[first[2]]), waiting, back \ {first[2]})

Seen == Settle(book, buys, refunds)
StillAhead(waiting) == {p \in waiting : day[p] > today}
RefundsAhead(waiting) == {p \in waiting : Later(cameOn[p], day[p]) > today}

\* What a command starts from, and what waits after it.
Now == IF SettleFirst THEN Seen ELSE book
BuysNow == IF SettleFirst THEN StillAhead(buys) ELSE buys
RefundsNow == IF SettleFirst THEN RefundsAhead(refunds) ELSE refunds

SetAside ==
    /\ own < MostSetAside /\ own' = own + 1
    /\ book' = [Now EXCEPT !.fund = @ + 1] /\ ghost' = [ghost EXCEPT !.fund = @ + 1]
    /\ buys' = BuysNow /\ refunds' = RefundsNow
    /\ UNCHANGED <<today, price, day, came, cameOn>>

TakeOut ==
    /\ Now.fund > 0 /\ ghost.fund > 0
    /\ book' = [Now EXCEPT !.fund = @ - 1] /\ ghost' = [ghost EXCEPT !.fund = @ - 1]
    /\ buys' = BuysNow /\ refunds' = RefundsNow
    /\ own' = own - 1
    /\ UNCHANGED <<today, price, day, came, cameOn>>

Enter(p, cost, on) ==
    /\ price[p] = 0
    /\ price' = [price EXCEPT ![p] = cost] /\ day' = [day EXCEPT ![p] = on]
    /\ LET take(b) == [b EXCEPT !.fund = @ - Least(@, cost), !.took[p] = Least(b.fund, cost)] IN
       IF on <= today
       THEN book' = take(Now) /\ ghost' = take(ghost) /\ buys' = BuysNow
       ELSE book' = Now /\ ghost' = ghost /\ buys' = BuysNow \cup {p}
    /\ refunds' = RefundsNow
    /\ UNCHANGED <<today, came, cameOn, own>>

\* A purchase goes, with the link of its refund. What it took and did not get back comes back.
Remove(p) ==
    /\ price[p] > 0
    /\ LET give(b) == [b EXCEPT !.fund = @ + b.took[p] - b.back[p], !.took[p] = 0, !.back[p] = 0] IN
       book' = give(Now) /\ ghost' = give(ghost)
    /\ price' = [price EXCEPT ![p] = 0] /\ day' = [day EXCEPT ![p] = 1]
    /\ came' = [came EXCEPT ![p] = 0] /\ cameOn' = [cameOn EXCEPT ![p] = 1]
    /\ buys' = BuysNow \ {p} /\ refunds' = RefundsNow \ {p}
    /\ UNCHANGED <<today, own>>

\* A refund is linked to a purchase. It counts from its own day on, and not before the purchase.
Link(p, worth, on) ==
    /\ price[p] >= worth /\ came[p] = 0
    /\ came' = [came EXCEPT ![p] = worth] /\ cameOn' = [cameOn EXCEPT ![p] = on]
    /\ IF Later(on, day[p]) <= today
       THEN book' = Refund(Now, p, worth) /\ ghost' = Refund(ghost, p, worth) /\ refunds' = RefundsNow
       ELSE book' = Now /\ ghost' = ghost /\ refunds' = RefundsNow \cup {p}
    /\ buys' = BuysNow
    /\ UNCHANGED <<today, price, day, own>>

Unlink(p) ==
    /\ came[p] > 0
    /\ came' = [came EXCEPT ![p] = 0] /\ cameOn' = [cameOn EXCEPT ![p] = 1]
    /\ book' = Refund(Now, p, 0) /\ ghost' = Refund(ghost, p, 0)
    /\ buys' = BuysNow /\ refunds' = RefundsNow \ {p}
    /\ UNCHANGED <<today, price, day, own>>

RECURSIVE BuyAll(_, _), RefundAll(_, _)
BuyAll(b, S) == IF S = {} THEN b
    ELSE LET p == CHOOSE p \in S : \A q \in S : p <= q IN BuyAll(Buy(b, p), S \ {p})
RefundAll(b, S) == IF S = {} THEN b
    ELSE LET p == CHOOSE p \in S : \A q \in S : p <= q IN RefundAll(Refund(b, p, came[p]), S \ {p})

\* A day passes. Nothing is saved.
Pass ==
    /\ today < LastDay /\ today' = today + 1
    /\ ghost' = RefundAll(BuyAll(ghost, {p \in Purchases : price[p] > 0 /\ day[p] = today + 1}),
                          {p \in Purchases : came[p] > 0 /\ Later(cameOn[p], day[p]) = today + 1})
    /\ UNCHANGED <<price, day, came, cameOn, book, buys, refunds, own>>

Next ==
    \/ SetAside \/ TakeOut \/ Pass
    \/ \E p \in Purchases : Remove(p) \/ Unlink(p)
    \/ \E p \in Purchases, amount \in 1..MostPrice, on \in 1..LastDay : Enter(p, amount, on) \/ Link(p, amount, on)

Spec == Init /\ [][Next]_vars

RECURSIVE Sum(_, _)
Sum(f, S) == IF S = {} THEN 0 ELSE LET p == CHOOSE p \in S : TRUE IN f[p] + Sum(f, S \ {p})

\* Whatever was saved when, everybody sees what happened on its day.
AsItHappened == Seen = ghost
NeverBelowZero == Seen.fund >= 0
\* A refund brings back what the purchase took, and no more.
NoMoreThanItTook == \A p \in Purchases : Seen.back[p] <= Seen.took[p]
\* Without refunds nothing has come back.
OnlyWhatCame == \A p \in Purchases : Seen.back[p] <= came[p] /\ (came[p] = 0 => Seen.back[p] = 0)
\* The money of the fund is what people set aside, less what purchases used in the end.
Conserved == Seen.fund + Sum(Seen.took, Purchases) - Sum(Seen.back, Purchases) = own
====
