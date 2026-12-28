---- MODULE SyncBills ----
(***************************************************************************)
(* Bills that book themselves, on devices that are not on the same day     *)
(* (syncengine: booked_bills.go, booked_twice.go, worked_out.go).          *)
(*                                                                         *)
(* Every device books what is due up to its own day. It is past midnight   *)
(* on one of them, they are in two time zones, or a clock is wrong, so     *)
(* that one booked more due dates than another. When the devices meet,     *)
(* nobody has to choose: every due date that somebody booked is there, and *)
(* a bill goes on where the one that is further left it.                   *)
(*                                                                         *)
(* Each booked due date then belongs to one command of the history. Undo   *)
(* needs that, and that a command begins where the one before it left the  *)
(* bill. The command that came to the server first keeps the due date. A   *)
(* device corrects its own commands before it sends them, and nobody       *)
(* corrects what is on the server.                                         *)
(*                                                                         *)
(* NobodyAsks, FurtherWins, OneClaims, GoesOn, FirstKeeps and After switch *)
(* the guards off one at a time.                                           *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Devices, Bills, LastDay, MostCommands,
          NobodyAsks, FurtherWins, OneClaims, GoesOn, FirstKeeps, After

Days == 1..LastDay

VARIABLES
    paid,   \* device -> the due dates <<bill, day>> that are booked
    next,   \* device -> bill -> its next due date
    hist,   \* device -> its history: commands that booked something
    seen,   \* device -> the commands that it has got from the server or sent
    log,    \* the history on the server
    server, \* what is booked there, and the next due dates
    did,    \* device -> what was booked on it, whatever happens later
    count   \* how many commands there were

vars == <<paid, next, hist, seen, log, server, did, count>>

Max(S) == CHOOSE x \in S : \A y \in S : x >= y
Min(S) == CHOOSE x \in S : \A y \in S : x <= y

Start == [b \in Bills |-> 1]
Init ==
    /\ paid = [d \in Devices |-> {}] /\ next = [d \in Devices |-> Start] /\ hist = [d \in Devices |-> {}]
    /\ seen = [d \in Devices |-> {}] /\ log = {} /\ server = [paid |-> {}, next |-> Start]
    /\ did = [d \in Devices |-> {}] /\ count = 0

Dates(run) == UNION {{<<b, day>> : day \in run[b]} : b \in Bills}
Ids(entries) == {e.id : e \in entries}
Times(entries) == {e.at : e \in entries} \cup {0}

\* The app books the due dates of some bills up to a day, which can be any. Other bills were booked by hand, or are
\* not due. at is the time on the clock of the device, which goes on there and says nothing about the others.
Post(d, today, which) ==
    LET run == [b \in Bills |-> IF b \in which THEN {day \in Days : next[d][b] <= day /\ day <= today} ELSE {}] IN
    /\ count < MostCommands /\ Dates(run) # {}
    /\ count' = count + 1
    /\ paid' = [paid EXCEPT ![d] = @ \cup Dates(run)]
    /\ did' = [did EXCEPT ![d] = @ \cup Dates(run)]
    /\ next' = [next EXCEPT ![d] = [b \in Bills |-> IF run[b] = {} THEN @[b] ELSE Max(run[b]) + 1]]
    \* from is where the command found the bill, and where an undo puts it.
    /\ hist' = [hist EXCEPT ![d] = @ \cup {[id |-> count + 1, at |-> Max(Times(@)) + 1, days |-> run, from |-> next[d]]}]
    /\ UNCHANGED <<seen, log, server>>

\* What the commands of a device that waits say after it got those of the others.
Correct(unsent, arrived) ==
    LET theirs(b) == UNION {e.days[b] : e \in arrived}
        \* Where somebody else left the bill, if a command goes on from there.
        start(e, b) == IF GoesOn /\ e.days[b] \cap theirs(b) # {} THEN Max(theirs(b)) + 1 ELSE e.from[b]
        now == {[e EXCEPT !.days = [b \in Bills |-> IF OneClaims THEN e.days[b] \ theirs(b) ELSE e.days[b]],
                          !.from = [b \in Bills |-> start(e, b)]] : e \in unsent}
        stay == {e \in now : Dates(e.days) # {}}
        \* All of them move, so that their order stays.
        late == IF After /\ \E e \in stay, o \in arrived, b \in Bills : e.days[b] # {} /\ o.days[b] # {} /\ e.at <= o.at
                THEN Max(Times(arrived)) ELSE 0
    IN {[e EXCEPT !.at = @ + late] : e \in stay}

Sync(d) ==
    LET unsent == {e \in hist[d] : e.id \notin seen[d]}
        arrived == {e \in log : e.id \notin seen[d]}
        asked == ~NobodyAsks /\ \E b \in Bills : /\ next[d][b] # server.next[b]
                                                 /\ (\E e \in unsent : e.days[b] # {}) /\ (\E e \in arrived : e.days[b] # {})
        sends == IF asked THEN {} ELSE IF FirstKeeps THEN Correct(unsent, arrived) ELSE unsent
        got == IF FirstKeeps THEN arrived ELSE Correct(arrived, unsent)
        both == [paid |-> IF asked THEN server.paid ELSE paid[d] \cup server.paid,
                 next |-> [b \in Bills |-> IF asked \/ (~FurtherWins /\ \E e \in arrived : e.days[b] # {}) THEN server.next[b]
                                           ELSE Max({next[d][b], server.next[b]})]]
    IN /\ paid' = [paid EXCEPT ![d] = both.paid]
       /\ next' = [next EXCEPT ![d] = both.next]
       /\ hist' = [hist EXCEPT ![d] = (@ \ unsent) \cup sends \cup got]
       /\ seen' = [seen EXCEPT ![d] = @ \cup Ids(log) \cup Ids(sends)]
       /\ log' = log \cup sends
       /\ server' = both
       /\ UNCHANGED <<did, count>>

Next == \E d \in Devices : Sync(d) \/ \E today \in Days, which \in (SUBSET Bills \ {{}}) : Post(d, today, which)
Spec == Init /\ [][Next]_vars

----
\* No device loses a due date that was booked on it.
BookingsStay == \A d \in Devices : did[d] \subseteq paid[d]
\* A bill goes on after the last due date that is booked, so that none is booked again and none is left out.
NextFits == \A d \in Devices : \A b \in Bills : {day \in Days : <<b, day>> \in paid[d]} = 1..(next[d][b] - 1)
\* Every booked due date belongs to one command, so that an undo knows what to take back.
OneSaysIt == \A d \in Devices : \A p \in paid[d] : Cardinality({e \in hist[d] : p[2] \in e.days[p[1]]}) = 1
\* An undo puts a bill back to where the command found it, which is where everything from there is taken back.
UndoFits == \A d \in Devices : \A e \in hist[d] : \A b \in Bills : e.days[b] # {} => Min(e.days[b]) = e.from[b]
\* The later one of two commands for a bill went on from the other one, so that undoing the newest first works.
InOrder == \A d \in Devices : \A e, f \in hist[d] : \A b \in Bills :
    e.id # f.id /\ e.days[b] # {} /\ f.days[b] # {} /\ Max(e.days[b]) < Min(f.days[b]) => e.at < f.at
\* Devices that have everything from the server have the same history as the server.
SameHistory == \A d \in Devices : seen[d] = Ids(log) /\ Ids(hist[d]) \subseteq Ids(log) => hist[d] = log
====
