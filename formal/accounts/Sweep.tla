---- MODULE Sweep ----
(***************************************************************************)
(* Moving what an account holds above an amount to keep                    *)
(* (internal/kernel/accounts, sweeping.go).                                *)
(*                                                                         *)
(* A rule suggests a transfer at most once per window of days. Two tabs    *)
(* show the suggestion as it was when they last looked. Approving moves    *)
(* the money and marks the rule in one command; dismissing only marks it.  *)
(* Meanwhile money comes in, money is spent and days pass.                 *)
(*                                                                         *)
(* CheckDue is the comparison of the rule's mark, CheckShown the           *)
(* comparison of the amount. The monthly sweep and the monthly round-up    *)
(* use the same mark with a calendar month as the window.                  *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS Tabs, Keep, Start, Most, Window, Days, CheckDue, CheckShown

Never == 0 - Window
None == [amount |-> 0, mark |-> Never]

VARIABLES
    balance,   \* what the account holds
    day,       \* today
    mark,      \* the day the rule was last approved or dismissed
    seen,      \* tab -> the suggestion it shows; amount 0 is none
    swept,     \* ghost: the day of the last sweep
    close,     \* ghost: two sweeps were less than a window apart
    low,       \* ghost: a sweep left less than the amount to keep
    lost       \* ghost: a sweep left more than the amount to keep

vars == <<balance, day, mark, seen, swept, close, low, lost>>

Due == day - mark >= Window
Excess == IF balance > Keep THEN balance - Keep ELSE 0

Init ==
    /\ balance = Start
    /\ day = 0
    /\ mark = Never
    /\ seen = [t \in Tabs |-> None]
    /\ swept = Never
    /\ close = FALSE
    /\ low = FALSE
    /\ lost = FALSE

Look(t) ==
    /\ seen' = [seen EXCEPT ![t] = IF Due THEN [amount |-> Excess, mark |-> mark] ELSE None]
    /\ UNCHANGED <<balance, day, mark, swept, close, low, lost>>

Current(t) == Due /\ seen[t].mark = mark

Approve(t) ==
    /\ seen[t].amount > 0
    /\ CheckDue => Current(t)
    /\ CheckShown => seen[t].amount = Excess
    /\ balance' = balance - seen[t].amount
    /\ mark' = day
    /\ swept' = day
    /\ close' = (close \/ day - swept < Window)
    /\ low' = (low \/ balance' < Keep)
    /\ lost' = (lost \/ balance' > Keep)
    /\ UNCHANGED <<day, seen>>

Dismiss(t) ==
    /\ seen[t].amount > 0
    /\ Current(t)
    /\ mark' = day
    /\ UNCHANGED <<balance, day, seen, swept, close, low, lost>>

Earn == balance < Most /\ balance' = balance + 1 /\ UNCHANGED <<day, mark, seen, swept, close, low, lost>>
Spend == balance > 0 /\ balance' = balance - 1 /\ UNCHANGED <<day, mark, seen, swept, close, low, lost>>
Tomorrow == day < Days /\ day' = day + 1 /\ UNCHANGED <<balance, mark, seen, swept, close, low, lost>>

Next ==
    \/ \E t \in Tabs : Look(t) \/ Approve(t) \/ Dismiss(t)
    \/ Earn \/ Spend \/ Tomorrow

Spec == Init /\ [][Next]_vars

----
OncePerWindow == ~close
KeepsTheFloor == ~low
MovesTheWholeRest == ~lost
====
