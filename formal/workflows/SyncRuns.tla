---- MODULE SyncRuns ----
(***************************************************************************)
(* Money that the app moves by itself every week or month, on devices that *)
(* did not meet for a while (syncengine: runs.go, runs_last.go).           *)
(*                                                                         *)
(* Whichever device is open does the turn that is due and marks it as done *)
(* last. Different turns are different transfers, and all of them stay.    *)
(* The same turn is one transfer on every device. When two devices made it *)
(* on different days or with different amounts, the one that came to the   *)
(* server first stays as a whole, and people are told of the other one. A  *)
(* run that somebody has changed since stays before one that nobody        *)
(* touched. When people changed both, a person decides.                    *)
(*                                                                         *)
(* The mark is the later one of both, so that no turn is done again. Undo  *)
(* needs a history in which every change of the mark begins where the last *)
(* one ended, so the runs that a device had not sent go on from what the   *)
(* others left.                                                            *)
(*                                                                         *)
(* TurnsStay, FirstStays, PeopleFirst, Whole, LaterMark, Tells, GoesOn and *)
(* After switch the guards off one at a time.                              *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Devices, LastTurn, MostRuns, MostChanges,
          TurnsStay, FirstStays, PeopleFirst, Whole, LaterMark, Tells, GoesOn, After

Turns == 1..LastTurn
\* A transfer has the day and the amount of the run that made it. changed counts what people did to it.
None == [day |-> 0, amount |-> 0, changed |-> 0]

VARIABLES
    has,     \* device -> turn -> its transfer
    mark,    \* device -> the turn that was done last
    hist,    \* device -> its history: what each run did to the mark
    waits,   \* device -> the turns whose transfer it made or changed and has not sent
    seen,    \* device -> the runs that it has got from the server or sent
    server,  \* the transfers there, the mark, and the history
    told,    \* device -> the runs of which people were told that they are gone
    did,     \* device -> the turns that were done on it, whatever happens later
    changed, \* device -> the turns whose transfer somebody changed on it
    first,   \* turn -> the run that came to the server first
    runs,    \* how many runs there were
    changes  \* how many changes of people

vars == <<has, mark, hist, waits, seen, server, told, did, changed, first, runs, changes>>

Max(S) == CHOOSE x \in S : \A y \in S : x >= y
Ids(entries) == {e.id : e \in entries}
Times(entries) == {e.at : e \in entries} \cup {0}

Init ==
    /\ has = [d \in Devices |-> [t \in Turns |-> None]] /\ mark = [d \in Devices |-> 0]
    /\ hist = [d \in Devices |-> {}] /\ waits = [d \in Devices |-> {}] /\ seen = [d \in Devices |-> {}]
    /\ server = [has |-> [t \in Turns |-> None], mark |-> 0, log |-> {}]
    /\ told = [d \in Devices |-> {}] /\ did = [d \in Devices |-> {}] /\ changed = [d \in Devices |-> {}]
    /\ first = [t \in Turns |-> 0] /\ runs = 0 /\ changes = 0

\* The app does a turn after the last one. It can have left some out: whoever comes late does several as one. at is the
\* time on the clock of the device, which says nothing about the others.
Run(d, t) ==
    /\ runs < MostRuns /\ t > mark[d]
    /\ runs' = runs + 1
    /\ has' = [has EXCEPT ![d][t] = [day |-> runs + 1, amount |-> runs + 1, changed |-> 0]]
    /\ mark' = [mark EXCEPT ![d] = t]
    /\ hist' = [hist EXCEPT ![d] = @ \cup {[id |-> runs + 1, by |-> d, at |-> Max(Times(@)) + 1, from |-> mark[d], to |-> t]}]
    /\ waits' = [waits EXCEPT ![d] = @ \cup {t}]
    /\ did' = [did EXCEPT ![d] = @ \cup {t}]
    /\ UNCHANGED <<seen, server, told, changed, first, changes>>

\* Somebody changes a transfer, for example its note.
Change(d, t) ==
    /\ changes < MostChanges /\ has[d][t] # None
    /\ changes' = changes + 1
    /\ has' = [has EXCEPT ![d][t].changed = changes + 1]
    /\ waits' = [waits EXCEPT ![d] = @ \cup {t}]
    /\ changed' = [changed EXCEPT ![d] = @ \cup {t}]
    /\ UNCHANGED <<mark, hist, seen, server, told, did, first, runs>>

\* What can stay of a turn when a device syncs.
Stays(d, t) ==
    LET mine == has[d][t]
        theirs == server.has[t]
        apart == mine.day # theirs.day
    IN CASE t \notin waits[d] -> {theirs}
         [] theirs = None -> {mine}
         [] mine.changed # 0 /\ theirs.changed # 0 -> {mine, theirs} \* a person decides
         [] mine.changed # 0 -> {IF PeopleFirst \/ ~apart THEN mine ELSE theirs}
         [] ~Whole /\ apart -> {[theirs EXCEPT !.amount = mine.amount]}
         [] OTHER -> {IF FirstStays THEN theirs ELSE mine}

\* What the runs of a device that waits say of the mark after it got those of the others. The last one says it for all.
Correct(unsent, arrived, last) ==
    IF arrived = {} \/ unsent = {} THEN unsent
    ELSE LET late == IF After THEN Max(Times(arrived)) ELSE 0
             newest == Max(Times(unsent))
             now(e) == IF ~GoesOn THEN e
                       ELSE IF e.at = newest THEN [e EXCEPT !.from = server.mark, !.to = last]
                       ELSE [e EXCEPT !.from = 0, !.to = 0]
         IN {[now(e) EXCEPT !.at = @ + late] : e \in unsent}

Sync(d) ==
    LET unsent == {e \in hist[d] : e.id \notin seen[d]}
        arrived == {e \in server.log : e.id \notin seen[d]}
        \* The mark was the reason to give up all that a device had done.
        givesUp == ~TurnsStay /\ unsent # {} /\ arrived # {}
        last == IF givesUp \/ (~LaterMark /\ arrived # {}) THEN server.mark ELSE Max({mark[d], server.mark})
        sends == IF givesUp THEN {} ELSE Correct(unsent, arrived, last)
        turn(t) == IF givesUp THEN {server.has[t]} ELSE Stays(d, t)
        gone(now, side) == {side[t].day : t \in {u \in Turns : side[u] # None /\ side[u].day # now[u].day}}
    IN \E now \in [Turns -> UNION {turn(t) : t \in Turns}] :
       /\ \A t \in Turns : now[t] \in turn(t)
       /\ has' = [has EXCEPT ![d] = now]
       /\ mark' = [mark EXCEPT ![d] = last]
       /\ hist' = [hist EXCEPT ![d] = (@ \ unsent) \cup sends \cup arrived]
       /\ waits' = [waits EXCEPT ![d] = {}]
       /\ seen' = [seen EXCEPT ![d] = @ \cup Ids(server.log) \cup Ids(sends)]
       /\ server' = [has |-> now, mark |-> last, log |-> server.log \cup sends]
       /\ first' = [t \in Turns |-> IF first[t] = 0 THEN now[t].day ELSE first[t]]
       /\ told' = [told EXCEPT ![d] = @ \cup IF Tells THEN gone(now, has[d]) \cup gone(now, server.has) ELSE {}]
       /\ UNCHANGED <<did, changed, runs, changes>>

Next == \E d \in Devices : Sync(d) \/ \E t \in Turns : Run(d, t) \/ Change(d, t)
Spec == Init /\ [][Next]_vars

----
\* Every turn that a device did stays done, in its own transfer.
EveryTurnStays == \A d \in Devices : \A t \in did[d] : has[d][t] # None
\* A transfer has the day and the amount of one run.
OneRun == \A d \in Devices : \A t \in Turns : has[d][t].day = has[d][t].amount
\* As long as nobody changed anything, the run that came to the server first stays.
FirstOne == \A t \in Turns : server.has[t] # None /\ server.has[t].changed = 0 => server.has[t].day = first[t]
\* What somebody changed never gives way to a run that nobody touched.
ChangesStay == \A d \in Devices : \A t \in changed[d] : has[d][t].changed # 0
\* No turn that is there is done again.
NotAgain == \A d \in Devices : \A t \in Turns : has[d][t] # None => t <= mark[d]
\* When the transfer of a run is not there, people were told: where it went, and
\* on the device that made it.
NothingUnsaid == \A d \in Devices : \A e \in hist[d] : e.id \notin {has[d][t].day : t \in Turns} =>
    /\ \E o \in Devices : e.id \in told[o]
    /\ e.by = d => e.id \in told[d]
\* Taken by their times, the changes of the mark follow each other and end at the mark.
Marks(d) == {e \in hist[d] : e.from # e.to}
Unbroken == \A d \in Devices :
    /\ \A e, f \in Marks(d) : e.id # f.id => e.at # f.at
    /\ \A e \in Marks(d) :
        LET before == {f \in Marks(d) : f.at < e.at}
            after == {f \in Marks(d) : f.at > e.at}
        IN /\ e.from = IF before = {} THEN 0 ELSE (CHOOSE f \in before : f.at = Max(Times(before))).to
           /\ after = {} => e.to = mark[d]
\* Devices that have everything, and have nothing to send, have the same as the server.
Same == \A d \in Devices : waits[d] = {} /\ seen[d] = Ids(server.log) /\ (\A o \in Devices : changed[o] = {}) =>
    has[d] = server.has /\ mark[d] = server.mark /\ hist[d] = server.log
====
