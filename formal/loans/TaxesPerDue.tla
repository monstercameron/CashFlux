---- MODULE TaxesPerDue ----
(***************************************************************************)
(* The taxes and insurance that a loan payment contains (internal/repay,   *)
(* included.go and included_follow.go; internal/syncengine,                *)
(* repair_loans.go).                                                       *)
(*                                                                         *)
(* A regular payment is two units, whole or in two parts. Due date m is in *)
(* the first half of month m. A payment in the second half fills what is   *)
(* missing for m, when the records go back that far, or when what is owed  *)
(* was confirmed before it was due. Confirmed after it, m is over: what is *)
(* paid later is not for it, and what was paid before stays where it was.  *)
(* That is Payments.judge, for the pages and for what is booked. What is   *)
(* left of a payment is for m + 1.                                         *)
(*                                                                         *)
(* A due date that got two units has one entry, with the payment           *)
(* that completed it. A part that comes on top is for the next due date,   *)
(* which gets its entry with the payment that completes it in its own      *)
(* days. A whole payment on top has none, except that a month with a whole *)
(* payment always has one: a person who pays once a month, on any day,     *)
(* pays the lender taxes once a month.                                     *)
(*                                                                         *)
(* Two devices add, change and remove payments, and somebody saves a new   *)
(* amount. A merge takes what changed on either side and books what is     *)
(* missing then, because each can have a part of one payment.              *)
(*                                                                         *)
(* CheckParts lets parts count together. CheckAhead counts a part on top   *)
(* for the next due date. CheckExtra books nothing for a whole payment on  *)
(* top, CheckMonth looks at the months, CheckKept leaves booked entries as *)
(* they are when the amount changes, and CheckRepair looks at the due      *)
(* dates after a merge. CheckOver and CheckOpen look at the days on which  *)
(* what is owed was confirmed.                                             *)
(*                                                                         *)
(* internal/repay/taxes_model_test.go compares the code with Wanted for    *)
(* every way to make up to three payments in three months.                 *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Months, Steps, CheckParts, CheckAhead, CheckExtra, CheckMonth, CheckKept, CheckRepair, CheckOver, CheckOpen,
    Said \* sets of half months at the beginning of which what is owed was confirmed

VARIABLES
    pays,    \* device -> payment -> [at |-> half month, size |-> units], or None
    booked,  \* device -> key -> the amount of its entry, or 0
    base,    \* what both had after the last merge
    since,   \* the first due date with the new amount, or 0 before it is saved
    said,    \* the one of Said that holds
    steps

vars == <<pays, booked, base, since, said, steps>>

Devices == {1, 2}
Ids == 1..3
Mine == [d \in Devices |-> IF d = 1 THEN {1, 2} ELSE {3}] \* the payments that a device enters itself
None == [at |-> 0, size |-> 0]
Halves == 2..(2 * Months + 1)
Payments == [at : Halves, size : 1..2]
MonthOf(half) == half \div 2
All == 1..Months
Dues == 1..(Months + 1)
\* An entry is found by the month of its payment, and by how many due dates were completed in it before.
Keys == All \X (0..2)

Least(S) == CHOOSE x \in S : \A y \in S : x <= y
Lower(a, b) == IF a < b THEN a ELSE b

\* The payments in order, as a set of ids that is taken from the front.
First(p, left) == CHOOSE i \in left : \A j \in left :
    p[i].at < p[j].at \/ (p[i].at = p[j].at /\ (p[i].size > p[j].size \/ (p[i].size = p[j].size /\ i <= j)))

There(p) == {i \in Ids : p[i] # None}

\* What each due date got, the payment that completed it, and the payments on top of it in order.
Nothing == [got |-> [d \in Dues |-> 0], by |-> [d \in Dues |-> 0], top |-> [d \in Dues |-> {}]]
Give(g, d, i, units) ==
    IF units = 0 THEN g
    ELSE IF g.by[d] # 0 THEN
        IF CheckAhead /\ d + 1 \in Dues /\ g.got[d + 1] + units < 2 THEN [g EXCEPT !.got[d + 1] = @ + units]
        ELSE [g EXCEPT !.top[d] = @ \cup {i}]
    ELSE LET sum == IF CheckParts THEN g.got[d] + units ELSE units
         IN [g EXCEPT !.got[d] = @ + units, !.by[d] = IF sum >= 2 THEN i ELSE 0]

\* Due date m was open for sure, and it was over when a payment was made.
Open(m) == CheckOpen /\ \E c \in said : c <= 2 * m
Over(m, at) == CheckOver /\ \E c \in said : 2 * m < c /\ c <= at

RECURSIVE Allocate(_, _, _)
Allocate(p, left, g) ==
    IF left = {} THEN g
    ELSE LET i == First(p, left)
             m == MonthOf(p[i].at)
             known == g.got[m] > 0 \/ Open(m) \/ \E j \in There(p) : p[j].at < 2 * m - 1
             late == IF p[i].at % 2 = 1 /\ known /\ ~Over(m, p[i].at) THEN Lower(p[i].size, 2 - Lower(2, g.got[m])) ELSE 0
             own == IF p[i].at % 2 = 1 THEN m + 1 ELSE m
         IN Allocate(p, left \ {i}, Give(Give(g, m, i, late), own, i, p[i].size - late))

RECURSIVE Units(_, _)
Units(p, S) == IF S = {} THEN 0 ELSE LET i == CHOOSE x \in S : TRUE IN p[i].size + Units(p, S \ {i})

\* The due dates that have an entry: [due, by, again].
Whole(p) ==
    LET g == Allocate(p, There(p), Nothing)
        done == {[due |-> d, by |-> g.by[d], again |-> FALSE] : d \in {x \in Dues : g.by[x] # 0}}
        \* a whole payment on top in a month in which no due date was completed
        lone == {m \in All : /\ \A w \in done : MonthOf(p[w.by].at) # m
                             /\ \E d \in Dues : Units(p, {i \in g.top[d] : MonthOf(p[i].at) = m}) >= 2}
        extra(m) == CHOOSE d \in Dues : Units(p, {i \in g.top[d] : MonthOf(p[i].at) = m}) >= 2
        top(m) == {i \in g.top[extra(m)] : MonthOf(p[i].at) = m}
        \* the payment with which it is whole
        last(m) == CHOOSE i \in top(m) : LET upto == {j \in top(m) : First(p, {i, j}) = j}
                                        IN Units(p, upto) >= 2 /\ Units(p, upto \ {i}) < 2
        second(w) == \E v \in done : v # w /\ MonthOf(p[v.by].at) = MonthOf(p[w.by].at) /\ (First(p, {v.by, w.by}) = v.by /\ (v.by # w.by \/ v.due < w.due))
        \* the due date had the second payment of a month: then this one is something extra
        ahead(m) == {w \in done : w.due = extra(m) /\ second(w)}
        onTop == UNION {{[due |-> d, by |-> i, again |-> TRUE] : i \in {x \in g.top[d] : p[x].size = 2}} : d \in Dues}
    IN IF ~CheckExtra THEN done \cup onTop
       ELSE IF ~CheckMonth \/ lone = {} THEN done
       ELSE done \cup {[due |-> extra(m), by |-> last(m), again |-> TRUE] : m \in {x \in lone : ahead(x) = {}}}

\* The key of each: the month of the payment, and how many come before it there.
Before(p, v, w) == v # w /\ MonthOf(p[v.by].at) = MonthOf(p[w.by].at) /\
    (IF v.by = w.by THEN v.due < w.due \/ (v.due = w.due /\ w.again) ELSE First(p, {v.by, w.by}) = v.by)
KeyOf(p, ws, w) == <<MonthOf(p[w.by].at), Lower(2, Cardinality({v \in ws : Before(p, v, w)}))>>
Wanted(p) == LET ws == Whole(p) IN {[key |-> KeyOf(p, ws, w), due |-> w.due] : w \in ws}

Amount(due) == IF since # 0 /\ due >= since THEN 2 ELSE 1

\* The entries after a change of the payments. What is booked keeps its amount.
Follow(b, was, is) ==
    LET now == Wanted(is) old == Wanted(was)
    IN [k \in Keys |->
        IF \E w \in now : w.key = k
        THEN IF b[k] # 0 THEN b[k]
             ELSE IF \E w \in old : w.key = k THEN 0 \* somebody deleted it
             ELSE Amount((CHOOSE w \in now : w.key = k).due)
        ELSE IF \E w \in old : w.key = k THEN 0 ELSE b[k]]

NoPays == [i \in Ids |-> None]
NoEntries == [k \in Keys |-> 0]

Init ==
    /\ pays = [d \in Devices |-> NoPays]
    /\ booked = [d \in Devices |-> NoEntries]
    /\ base = [pays |-> NoPays, booked |-> NoEntries]
    /\ since = 0
    /\ said \in Said
    /\ steps = 0

Step == steps < Steps /\ steps' = steps + 1 /\ UNCHANGED said

Save(d, i, to) ==
    /\ Step
    /\ pays[d][i] # to
    /\ (pays[d][i] = None => i \in Mine[d])
    /\ LET is == [pays[d] EXCEPT ![i] = to]
       IN pays' = [pays EXCEPT ![d] = is] /\ booked' = [booked EXCEPT ![d] = Follow(@, pays[d], is)]
    /\ UNCHANGED <<base, since>>

NewAmount(m) ==
    /\ Step
    /\ since = 0
    /\ since' = m
    /\ booked' = IF CheckKept THEN booked
                 ELSE [d \in Devices |-> [k \in Keys |-> IF booked[d][k] = 0 THEN 0 ELSE 2]]
    /\ UNCHANGED <<pays, base>>

Pick(old, a, b) == IF a # old THEN a ELSE b

Merge ==
    /\ Step
    /\ pays[1] # base.pays \/ pays[2] # base.pays
    /\ LET p == [i \in Ids |-> Pick(base.pays[i], pays[1][i], pays[2][i])]
           b == [k \in Keys |-> Pick(base.booked[k], booked[1][k], booked[2][k])]
           want == Wanted(p)
           both == [k \in Keys |->
               IF CheckRepair /\ b[k] = 0 /\ \E w \in want : w.key = k THEN Amount((CHOOSE w \in want : w.key = k).due)
               ELSE IF CheckRepair /\ ~\E w \in want : w.key = k THEN 0
               ELSE b[k]]
       IN /\ pays' = [d \in Devices |-> p]
          /\ booked' = [d \in Devices |-> both]
          /\ base' = [pays |-> p, booked |-> both]
    /\ UNCHANGED since

Next ==
    \/ \E d \in Devices, i \in Ids, to \in Payments \cup {None} : Save(d, i, to)
    \/ \E m \in Dues : NewAmount(m)
    \/ Merge
Spec == Init /\ [][Next]_vars

----
Entries(d) == {k \in Keys : booked[d][k] # 0}
InMonth(d, m) == {i \in There(pays[d]) : MonthOf(pays[d][i].at) = m}

\* When everybody pays in the days of the month's own due date, the sum of the month says it all: one entry
\* when it reaches the regular payment, however many parts it has and whatever comes on top, and else none. A part
\* that came on top in the month before counts with it.
Plain(d) == \A i \in There(pays[d]) : pays[d][i].at % 2 = 0
RECURSIVE Ahead(_, _)
Ahead(p, m) == IF m = 1 THEN 0 ELSE
    LET before == {i \in There(p) : MonthOf(p[i].at) = m - 1}
    IN IF \E i \in before : p[i].size = 1 /\ Ahead(p, m - 1) + Units(p, {j \in before \ {i} : First(p, {i, j}) = j}) >= 2
       THEN 1 ELSE 0
OncePerDue == \A d \in Devices : Plain(d) => \A m \in All :
    Cardinality({k \in Entries(d) : k[1] = m}) = IF Units(pays[d], InMonth(d, m)) + Ahead(pays[d], m) >= 2 THEN 1 ELSE 0

\* Somebody who pays once a month, on any day, has them once a month.
OnceAMonth == \A d \in Devices :
    (\A m \in All : Cardinality(InMonth(d, m)) <= 1) => \A m \in All :
        (\E i \in InMonth(d, m) : pays[d][i].size = 2) =>
            (Entries(d) \cap {<<m, n>> : n \in 0..2} # {} \/ \E i \in There(pays[d]) : pays[d][i].size = 1)

\* No entry without two units that were paid for it.
NeverMoreThanPaid == \A d \in Devices : 2 * Cardinality(Entries(d)) <= Units(pays[d], There(pays[d]))

\* Nothing that is paid after what is owed was confirmed is for a due date before that.
OverIsOver == \A d \in Devices, m \in All : \A c \in {x \in said : 2 * m < x} :
    Allocate(pays[d], There(pays[d]), Nothing).got[m] <= Units(pays[d], {i \in There(pays[d]) : pays[d][i].at < c})

\* A due date after it gets what comes until the next one, up to what it needs.
OpenIsPaid == \A d \in Devices, m \in All :
    ((\E c \in said : c <= 2 * m) /\ 2 * m + 1 \notin said) =>
        Allocate(pays[d], There(pays[d]), Nothing).got[m] >= Lower(2, Units(pays[d], {i \in There(pays[d]) : MonthOf(pays[d][i].at) = m}))

\* A new amount changes nothing that is booked.
EarlierStay == [][since' # since => booked' = booked]_vars
====
