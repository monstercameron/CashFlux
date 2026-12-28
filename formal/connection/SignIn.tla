---- MODULE SignIn ----
(***************************************************************************)
(* How a device is signed in to a server (internal/kernel/connection).     *)
(*                                                                         *)
(* All tabs share one record: which sign-in this device has and what it    *)
(* renews it with. Each tab knows the sign-in too, in memory, and learns   *)
(* from the others only that something changed. A server gives a new        *)
(* credential at each renewal. It answers the one before once more until   *)
(* it hears from the new one, because an answer can be lost. After that,   *)
(* and a few seconds for tabs that ask at once, the old one ends the whole *)
(* sign-in.                                                                *)
(*                                                                         *)
(* There are three kinds of server:                                        *)
(*   "record" the credential is in the record                              *)
(*   "cookie" it is a cookie that the app can neither read nor delete, and *)
(*            that the browser sends by itself                             *)
(*   "code"   a person typed it. It is never renewed.                      *)
(*                                                                         *)
(* The app can be closed at any step, the server can be out of reach, and  *)
(* its answer can be lost. Not here: how a password is checked, and that   *)
(* the server at an address can become another one (tests in Go), and that *)
(* a request of a closed app reaches the server later.                     *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS
    a, b, x, y,   \* the tabs and the servers
    Tabs, Servers, Kind,
    MaxSignIns, MaxRenewals, MaxCloses,
    Asks,         \* tabs send other requests too. They change nothing that the rest looks at.
    Loss,         \* answers get lost and servers are out of reach
    Turns,        \* one tab at a time renews, signs in or signs out
    ShortRequest, \* a renewal is over before the server stops to answer the old credential, and long
                  \* before the next one
    CheckAddress, \* a credential goes to the server that it is from
    CheckRead,    \* the record is replaced only when it is still the one that was read
    CheckRefused, \* only a refusal ends a sign-in, and no answer does not
    CheckAnswer,  \* an answer counts only for the sign-in that asked
    CheckMark,    \* "signed out" is written down before a cookie is given up
    CheckOrder,   \* the record is deleted before the server is told
    CheckArrived, \* the server gives an old credential up only when it has heard from the new one
    CheckSaved,   \* the new credential is in the record before the server hears from it
    CheckTyped    \* a code that a person typed stays when the server refuses it

\* Which servers there are in a configuration.
CookieAndRecord == (x :> "cookie") @@ (y :> "record")
CodeAndRecord == (x :> "code") @@ (y :> "record")

VARIABLES
    made,    \* how many sign-ins there were. They are numbered from 1.
    home,    \* sign-in -> its server
    live,    \* sign-in -> whether the server still knows it
    now,     \* sign-in -> the number of the credential that is valid
    grace,   \* sign-in -> whether the one before is still answered
    arrived, \* sign-in -> the newest credential that the server has heard from
    rec,     \* [s, g, n]: the sign-in in the record and its credential. s = 0 is none. n counts
             \* its changes, also a deletion: "none" twice need not be the same none.
    cookie,  \* server -> [s, g] of its cookie
    mark,    \* sign-ins that ended here and that their server may not know of yet
    tab,     \* tab -> the sign-in it uses, or 0
    shown,   \* tab -> "out", "in", "expired" or "unreachable"
    heard,   \* tab -> whether it knows of the last change
    turn,    \* the tab whose turn it is, or 0
    pc,      \* tab -> [at, s, g, n, ans]: its step, what it read, and what it got
    ask,     \* tab -> [s, to]: a request that is on its way
    data,    \* tab -> the sign-in that the answer on the page is for
    closes,
    asked,   \* sign-ins that a person ended
    over,    \* sign-ins of which a page said that they ended
    stored,  \* sign-ins that were in the record
    stuck,   \* sign-ins whose record the device could not delete
    told,    \* sign-ins that the server was told to end
    best     \* sign-in -> the newest credential that was in the record

vars == <<made, home, live, now, grace, arrived, rec, cookie, mark, tab, shown, heard, turn, pc, ask, data, closes, asked, over, stored, stuck, told, best>>
server == <<made, home, live, now, grace, arrived>>
ghosts == <<asked, over, stored, stuck, told, best>>

SignIns == 1..MaxSignIns
NoTab == "none"
Rest == [at |-> "rest", s |-> 0, g |-> 0, n |-> 0, ans |-> 0]
None == [s |-> 0, g |-> 0]
NoAsk == [s |-> 0, to |-> CHOOSE v \in Servers : TRUE]
KindOf(s) == Kind[home[s]]
Alike == Permutations(Tabs)

Init ==
    /\ made = 0 /\ home = [s \in SignIns |-> NoAsk.to] /\ live = [s \in SignIns |-> FALSE]
    /\ now = [s \in SignIns |-> 1] /\ grace = [s \in SignIns |-> FALSE]
    /\ arrived = [s \in SignIns |-> 1]
    /\ rec = [s |-> 0, g |-> 0, n |-> 0] /\ cookie = [v \in Servers |-> None] /\ mark = {}
    /\ tab = [t \in Tabs |-> 0] /\ shown = [t \in Tabs |-> "out"] /\ heard = [t \in Tabs |-> TRUE]
    /\ turn = NoTab /\ pc = [t \in Tabs |-> Rest] /\ ask = [t \in Tabs |-> NoAsk] /\ data = [t \in Tabs |-> 0]
    /\ closes = 0 /\ asked = {} /\ over = {} /\ stored = {} /\ stuck = {} /\ told = {} /\ best = [s \in SignIns |-> 0]

Free(t) == pc[t].at = "rest" /\ (~Turns \/ turn = NoTab)
Take(t) == turn' = IF Turns THEN t ELSE turn
\* A step keeps the number that the first one read.
Go(t, at, s, g, ans) == pc' = [pc EXCEPT ![t] = [at |-> at, s |-> s, g |-> g, n |-> IF @.at = "rest" THEN rec.n ELSE @.n, ans |-> ans]]
\* What is there already is not written again.
Put(s, g) == rec' = IF rec.s = s /\ rec.g = g THEN rec ELSE [s |-> s, g |-> g, n |-> rec.n + 1]
Same(t) == ~CheckRead \/ rec.n = pc[t].n
Done(t) == pc' = [pc EXCEPT ![t] = Rest] /\ turn' = IF turn = t THEN NoTab ELSE turn

\* A tab uses sign-in s from now on, and what is on the page of another one goes away.
Use(t, s, what) ==
    /\ tab' = [tab EXCEPT ![t] = s] /\ shown' = [shown EXCEPT ![t] = what]
    /\ data' = [data EXCEPT ![t] = IF s = tab[t] THEN @ ELSE 0]
Adopt(t) == Use(t, rec.s, IF rec.s = 0 THEN "out" ELSE "in")
Tell(t) == heard' = [u \in Tabs |-> u = t]

\* The server hears from credential g of s: a request comes with what it gave together with g.
Arrives(s, g) == arrived' = [arrived EXCEPT ![s] = IF g > @ THEN g ELSE @]

\* The credential that a renewal of s shows the server.
Shows(t, s) == IF KindOf(s) = "cookie" THEN (IF cookie[home[s]].s = s THEN cookie[home[s]].g ELSE 0) ELSE pc[t].g

----
\* Signing in is refused while the device is signed in. One that expired gives way.
SignIn(t, v) ==
    /\ Free(t) /\ made < MaxSignIns /\ heard[t]
    /\ shown[t] \in {"out", "expired"}
    /\ Take(t)
    /\ LET s == made + 1 IN
        /\ made' = s /\ home' = [home EXCEPT ![s] = v] /\ live' = [live EXCEPT ![s] = TRUE]
        /\ cookie' = IF Kind[v] = "cookie" THEN [cookie EXCEPT ![v] = [s |-> s, g |-> 1]] ELSE cookie
        /\ Go(t, "signedin", s, 1, 0)
    /\ UNCHANGED <<now, grace, arrived, rec, mark, tab, shown, heard, ask, data, closes, ghosts>>

\* When they do not take turns, another tab may have signed in or out meanwhile. What it did stays then,
\* and this sign-in is ended like one that a person ends.
Store(t) ==
    /\ pc[t].at = "signedin" /\ Done(t)
    /\ LET s == pc[t].s
       IN IF ~Same(t)
          THEN /\ Adopt(t) /\ heard' = [heard EXCEPT ![t] = TRUE]
               /\ mark' = IF KindOf(s) = "cookie" /\ rec.s # s THEN mark \cup {s} ELSE mark
               /\ UNCHANGED <<rec, stored, best>>
          ELSE /\ Put(s, 1) /\ Use(t, s, "in") /\ Tell(t)
               /\ stored' = stored \cup {s} /\ best' = [best EXCEPT ![s] = 1]
               \* The server has replaced the cookie of the one before.
               /\ mark' = {m \in mark : home[m] # home[s]}
    /\ UNCHANGED <<server, cookie, ask, closes, asked, over, stuck, told>>

----
\* Renewing. The tab reads the record again when it is its turn.
Renew(t) ==
    /\ Free(t) /\ tab[t] # 0 /\ shown[t] # "expired"
    /\ ShortRequest => \A u \in Tabs : pc[u].s = rec.s => pc[u].g = rec.g
    /\ IF rec.s # tab[t]
       THEN Adopt(t) /\ heard' = [heard EXCEPT ![t] = TRUE] /\ UNCHANGED <<pc, turn>>
       ELSE Take(t) /\ Go(t, "renewing", rec.s, rec.g, 0) /\ UNCHANGED <<tab, shown, data, heard>>
    /\ UNCHANGED <<server, rec, cookie, mark, ask, closes, ghosts>>

\* A page that starts and finds no record, but a cookie that the browser would send.
RenewFromCookie(t, v) ==
    /\ Free(t) /\ tab[t] = 0 /\ rec.s = 0 /\ cookie[v].s # 0 /\ shown[t] = "out" /\ heard[t]
    /\ cookie[v].s \notin mark /\ Take(t)
    /\ Go(t, "renewing", cookie[v].s, 0, 0)
    /\ UNCHANGED <<server, rec, cookie, mark, tab, shown, heard, ask, data, closes, ghosts>>

\* What the server does. The answer is the new number, or 0 for a refusal, or -1 for none.
Answered(t) ==
    /\ pc[t].at = "renewing"
    /\ LET s == pc[t].s
           g == Shows(t, s)
           typed == KindOf(s) = "code"
           fits == live[s] /\ (typed \/ g = now[s])
           again == live[s] /\ ~typed /\ g = now[s] - 1 /\ grace[s]
           turnOver == fits /\ ~typed
           gives == IF ~(fits \/ again) THEN 0 ELSE IF turnOver THEN now[s] + 1 ELSE now[s]
       IN /\ turnOver => now[s] < MaxRenewals
          /\ now' = [now EXCEPT ![s] = IF turnOver THEN @ + 1 ELSE @]
          /\ grace' = [grace EXCEPT ![s] = @ \/ turnOver]
          /\ live' = [live EXCEPT ![s] = fits \/ again]
          /\ \E ans \in IF Loss THEN {gives, -1} ELSE {gives} :
                /\ Go(t, "answered", s, pc[t].g, ans)
                /\ IF CheckSaved THEN UNCHANGED arrived ELSE Arrives(s, ans)
                /\ cookie' = IF KindOf(s) = "cookie" /\ ans > 0 THEN [cookie EXCEPT ![home[s]] = [s |-> s, g |-> ans]] ELSE cookie
    /\ UNCHANGED <<made, home, rec, mark, tab, shown, heard, turn, ask, data, closes, ghosts>>

\* The network is down: the server never hears of it.
NoAnswer(t) ==
    /\ Loss /\ pc[t].at = "renewing" /\ Go(t, "answered", pc[t].s, pc[t].g, -1)
    /\ UNCHANGED <<server, rec, cookie, mark, tab, shown, heard, turn, ask, data, closes, ghosts>>

Renewed(t) ==
    /\ pc[t].at = "answered" /\ Done(t)
    /\ Arrives(pc[t].s, pc[t].ans)
    /\ LET s == pc[t].s
           ends == pc[t].ans = 0 \/ (~CheckRefused /\ pc[t].ans = -1)
       IN IF ~Same(t)
          THEN Adopt(t) /\ heard' = [heard EXCEPT ![t] = TRUE] /\ UNCHANGED <<rec, stored, best>>
          ELSE IF pc[t].ans > 0
          THEN /\ Put(s, pc[t].ans) /\ Use(t, s, "in") /\ Tell(t)
               /\ stored' = stored \cup {s} /\ best' = [best EXCEPT ![s] = IF pc[t].ans > @ THEN pc[t].ans ELSE @]
          ELSE IF ends
          THEN /\ IF KindOf(s) = "code" /\ CheckTyped THEN UNCHANGED rec ELSE Put(0, 0)
               /\ Use(t, s, "expired") /\ Tell(t) /\ UNCHANGED <<stored, best>>
          ELSE Use(t, tab[t], IF tab[t] = 0 THEN "out" ELSE "unreachable") /\ UNCHANGED <<rec, heard, stored, best>>
    /\ UNCHANGED <<made, home, live, now, grace, cookie, mark, ask, closes, asked, over, stuck, told>>

\* The server stops to answer the old credential, or somebody changed the code of their own server.
GraceEnds(s) ==
    /\ grace[s] /\ (CheckArrived => arrived[s] = now[s])
    /\ (ShortRequest => \A t \in Tabs : pc[t].s # s)
    /\ grace' = [grace EXCEPT ![s] = FALSE]
    /\ UNCHANGED <<made, home, live, now, arrived, rec, cookie, mark, tab, shown, heard, turn, pc, ask, data, closes, ghosts>>
CodeChanged(s) ==
    /\ s <= made /\ live[s] /\ KindOf(s) = "code" /\ live' = [live EXCEPT ![s] = FALSE]
    /\ UNCHANGED <<made, home, now, grace, arrived, rec, cookie, mark, tab, shown, heard, turn, pc, ask, data, closes, ghosts>>

----
\* Signing out: a mark when the credential is a cookie, then the record, then the server.
SignOut(t) ==
    /\ Free(t) /\ tab[t] # 0 /\ tab[t] = rec.s /\ Take(t)
    /\ asked' = asked \cup {rec.s}
    /\ Go(t, IF CheckOrder THEN "delete" ELSE "tell", rec.s, rec.g, 0)
    /\ mark' = IF CheckMark /\ KindOf(rec.s) = "cookie" THEN mark \cup {rec.s} ELSE mark
    /\ UNCHANGED <<server, rec, cookie, tab, shown, heard, ask, data, closes, over, stored, stuck, told, best>>

\* Without turns the record can be another one by now. It is not this tab's to delete then.
\* A newer credential of the same sign-in is.
Delete(t) ==
    /\ pc[t].at = "delete"
    /\ IF rec.s = pc[t].s THEN Put(0, 0) ELSE UNCHANGED rec
    /\ Use(t, 0, "out") /\ Tell(t)
    /\ over' = over \cup {pc[t].s}
    /\ IF CheckOrder THEN Go(t, "tell", pc[t].s, pc[t].g, 0) /\ UNCHANGED turn ELSE Done(t)
    /\ UNCHANGED <<server, cookie, mark, ask, closes, asked, stored, stuck, told, best>>

\* The device cannot delete the record. The page says so, and the server is told all the same.
CannotDelete(t) ==
    /\ Loss /\ CheckOrder /\ pc[t].at = "delete" /\ Go(t, "tell", pc[t].s, pc[t].g, 0)
    /\ stuck' = stuck \cup {pc[t].s}
    /\ UNCHANGED <<server, rec, cookie, mark, tab, shown, heard, turn, ask, data, closes, asked, over, stored, told, best>>

Forget(s) ==
    /\ live' = [live EXCEPT ![s] = FALSE] /\ mark' = mark \ {s}
    /\ cookie' = [v \in Servers |-> IF cookie[v].s = s THEN None ELSE cookie[v]]

TellServer(t) ==
    /\ pc[t].at = "tell"
    /\ \/ Forget(pc[t].s) /\ told' = told \cup {pc[t].s}
       \/ Loss /\ UNCHANGED <<live, mark, cookie, told>>
    /\ IF CheckOrder THEN Done(t) ELSE Go(t, "delete", pc[t].s, pc[t].g, 0) /\ UNCHANGED turn
    /\ UNCHANGED <<made, home, now, grace, arrived, rec, tab, shown, heard, ask, data, closes, asked, over, stored, stuck, best>>

\* A later start with a network tells the server what it does not know yet.
TellLater(t, s) ==
    /\ Free(t) /\ s \in mark /\ rec.s # s /\ Forget(s)
    /\ UNCHANGED <<made, home, now, grace, arrived, rec, tab, shown, heard, turn, pc, ask, data, closes, ghosts>>

----
\* Anything else a tab asks its server.
Send(t) ==
    /\ Asks /\ shown[t] = "in" /\ ask[t].s = 0
    /\ ask' = [ask EXCEPT ![t] = [s |-> tab[t], to |-> home[IF CheckAddress \/ rec.s = 0 THEN tab[t] ELSE rec.s]]]
    /\ UNCHANGED <<server, rec, cookie, mark, tab, shown, heard, turn, pc, data, closes, ghosts>>
Got(t) ==
    /\ ask[t].s # 0 /\ ask' = [ask EXCEPT ![t] = NoAsk]
    /\ data' = [data EXCEPT ![t] = IF CheckAnswer /\ ask[t].s # tab[t] THEN @ ELSE ask[t].s]
    /\ UNCHANGED <<server, rec, cookie, mark, tab, shown, heard, turn, pc, closes, ghosts>>

Hear(t) ==
    /\ ~heard[t] /\ pc[t].at = "rest" /\ heard' = [heard EXCEPT ![t] = TRUE] /\ Adopt(t)
    /\ UNCHANGED <<server, rec, cookie, mark, turn, pc, ask, closes, ghosts>>

\* Closing a tab and opening it again: its memory is gone, and it reads the record.
Close(t) ==
    /\ closes < MaxCloses /\ closes' = closes + 1
    /\ Done(t) /\ tab' = [tab EXCEPT ![t] = rec.s] /\ shown' = [shown EXCEPT ![t] = IF rec.s = 0 THEN "out" ELSE "in"]
    /\ data' = [data EXCEPT ![t] = 0] /\ ask' = [ask EXCEPT ![t] = NoAsk] /\ heard' = [heard EXCEPT ![t] = TRUE]
    /\ UNCHANGED <<server, rec, cookie, mark, ghosts>>

Next ==
    \/ \E t \in Tabs :
        \/ \E v \in Servers : SignIn(t, v) \/ RenewFromCookie(t, v)
        \/ \E s \in SignIns : TellLater(t, s)
        \/ Store(t) \/ Renew(t) \/ Answered(t) \/ NoAnswer(t) \/ Renewed(t)
        \/ SignOut(t) \/ Delete(t) \/ CannotDelete(t) \/ TellServer(t)
        \/ Send(t) \/ Got(t) \/ Hear(t) \/ Close(t)
    \/ \E s \in SignIns : GraceEnds(s) \/ CodeChanged(s)
Spec == Init /\ [][Next]_vars

----
\* 1. A credential goes only to the server that it is from.
SentHome == \A t \in Tabs : ask[t].s # 0 => ask[t].to = home[ask[t].s]
\* 2. After a page said "signed out", the sign-in is gone here, and nobody who knows of it uses it.
SignedOutStays == \A s \in over : rec.s # s /\ \A t \in Tabs : heard[t] => tab[t] # s
\* ... and the server is told last, so that no dead sign-in stays behind when the app is closed in between.
ToldLast == \A s \in told \ stuck : rec.s # s
\* 3. A sign-in that the server knows ends here only when a person ends it.
NotLost == \A s \in stored : live[s] /\ s \notin asked => rec.s = s
\* ... and a code that was typed also stays when the server refuses it.
TypedStays == \A s \in stored : KindOf(s) = "code" /\ s \notin asked /\ s = made => rec.s = s
\* 4. The record never goes back to an older credential.
NeverOlder == rec.s # 0 => rec.g = best[rec.s]
\* 5. What is on the page is the answer to the sign-in of the page.
OwnAnswers == \A t \in Tabs : data[t] # 0 => data[t] = tab[t]
\* 6. A server ends no sign-in that nobody ended, also when answers are lost and the app is closed.
NeverRevoked == \A s \in stored : live[s] \/ s \in asked \/ KindOf(s) = "code"
====
