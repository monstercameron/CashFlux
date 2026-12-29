---- MODULE Turned ----
(***************************************************************************)
(* The currency of an account that several devices use without having met   *)
(* (accounts.HoldsForm, KeepForm and Part, syncengine.repairTurned and     *)
(* partSides).                                                             *)
(*                                                                         *)
(* An account has one currency, and its balance counts only what is in it. *)
(* A form refuses another currency once something is recorded, but it only *)
(* knows its own device. Each device can change the currency, record one   *)
(* entry in the currency that the account has there, and delete it again.  *)
(* When a device meets the server, each record comes from the side that    *)
(* changed it, and of two currencies people may choose either. Then the    *)
(* repair looks at both sides:                                             *)
(*  - only one side holds something: the account is again what it was there *)
(*  - both do: what is in the other currency gets an account of its own,   *)
(*    whose id follows from the account and the currency.                  *)
(*                                                                         *)
(* A device can also remove an account on which nothing is recorded. When  *)
(* another one recorded something on it, the account comes back as it was  *)
(* when it was removed, and the repair compares that with the other side.  *)
(*                                                                         *)
(* Refuse, GiveBack, OthersCheck, Separate, LookFirst, Move, SameId and    *)
(* AfterRemoval switch the guards off one at a time.                       *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Devices, Currencies,
          Removers,    \* the devices that may remove the account: all of them, or one to keep the model small
          Refuse,      \* the form refuses to turn an account on which something is recorded
          GiveBack,    \* the account goes back to the side that recorded something
          OthersCheck, \* but only when the other side recorded nothing
          Separate,    \* when both did, the other currency gets an account of its own
          LookFirst,   \* which is only done when the account cannot go back
          Move,        \* "keeps", or what goes wrong with the amounts: "converts" or "drops"
          SameId,      \* every device gives that account the same id
          AfterRemoval \* the repair also looks when one side removed the account

None == [at |-> <<>>, in |-> 0]
Main == <<0, 0>>                \* the account itself; <<c, d>> is the one that was made for currency c

VARIABLES
    server, \* the household as the devices have sent it: the currency of the account, below zero when it was removed in
            \* that currency, and the entry of each device
    own,    \* device -> the household on it
    base,   \* device -> the household when it last met the server
    typed,  \* device -> the currency in which it recorded its entry, or 0
    gone    \* the devices that deleted their entry again

vars == <<server, own, base, typed, gone>>

Begin == [cur |-> 1, entry |-> [d \in Devices |-> None]]
Init == server = Begin /\ own = [d \in Devices |-> Begin] /\ base = own /\ typed = [d \in Devices |-> 0] /\ gone = {}

On(h, place) == {d \in Devices : h.entry[d].at = place}
Holds(h) == On(h, Main) # {}
There(h) == h.cur > 0
Made(h) == {h.entry[d].at : d \in Devices} \ {<<>>, Main}

Turn(d, c) ==
    /\ There(own[d]) /\ c # own[d].cur /\ (Refuse => ~Holds(own[d]))
    /\ own' = [own EXCEPT ![d].cur = c] /\ UNCHANGED <<server, base, typed, gone>>
Remove(d) ==
    /\ d \in Removers /\ There(own[d]) /\ ~Holds(own[d])
    /\ own' = [own EXCEPT ![d].cur = -own[d].cur] /\ UNCHANGED <<server, base, typed, gone>>
Record(d) ==
    /\ typed[d] = 0 /\ There(own[d])
    /\ own' = [own EXCEPT ![d].entry[d] = [at |-> Main, in |-> own[d].cur]]
    /\ typed' = [typed EXCEPT ![d] = own[d].cur] /\ UNCHANGED <<server, base, gone>>
Delete(d) ==
    /\ own[d].entry[d] # None
    /\ own' = [own EXCEPT ![d].entry[d] = None] /\ gone' = gone \cup {d}
    /\ UNCHANGED <<server, base, typed>>

\* Each record comes from the side that changed it since they last met. An account that something is recorded on is there.
Merged(d, cur) ==
    LET h == [cur |-> cur, entry |-> [e \in Devices |-> IF own[d].entry[e] # base[d].entry[e] THEN own[d].entry[e] ELSE server.entry[e]]]
    IN IF Holds(h) /\ ~There(h) THEN [h EXCEPT !.cur = -h.cur] ELSE h
Choices(d) ==
    IF own[d].cur = base[d].cur THEN {server.cur}
    ELSE IF server.cur = base[d].cur THEN {own[d].cur}
    ELSE {own[d].cur, server.cur}

\* Whether a side has the account as another one than it is now. One that removed it says nothing.
Differs(h, a, b) ==
    IF There(a) /\ There(b) THEN a.cur # b.cur
    ELSE AfterRemoval /\ ((There(a) /\ a.cur # h.cur) \/ (There(b) /\ b.cur # h.cur))

\* The sides to which the account has to go back.
Backs(h, a, b) == {side \in {<<a, b>>, <<b, a>>} :
    /\ side[1].cur # h.cur /\ Holds(side[1]) /\ Holds(h)
    /\ (OthersCheck => ~Holds(side[2]))}

Apart(d, h) == [h EXCEPT !.entry = [e \in Devices |->
    LET now == h.entry[e] IN
    IF now.at # Main \/ now.in = h.cur THEN now
    ELSE CASE Move = "drops" -> None
           [] Move = "converts" -> [now EXCEPT !.in = h.cur]
           [] OTHER -> [now EXCEPT !.at = <<now.in, IF SameId THEN 0 ELSE d>>]]]

Repaired(d, h) ==
    LET a == own[d]
        b == server
        backs == Backs(h, a, b)
        both == Holds(a) /\ Holds(b)
    IN IF ~Differs(h, a, b) THEN h
       ELSE IF GiveBack /\ LookFirst /\ backs # {} THEN [h EXCEPT !.cur = (CHOOSE side \in backs : TRUE)[1].cur]
       ELSE IF Separate /\ (both \/ ~LookFirst) THEN Apart(d, h)
       ELSE h

Meet(d) == \E cur \in Choices(d) :
    LET h == Repaired(d, Merged(d, cur)) IN
    /\ (own[d] # base[d] \/ server # base[d])
    /\ server' = h /\ own' = [own EXCEPT ![d] = h] /\ base' = [base EXCEPT ![d] = h]
    /\ UNCHANGED <<typed, gone>>

Next == \E d \in Devices : Record(d) \/ Delete(d) \/ Remove(d) \/ Meet(d) \/ \E c \in Currencies : Turn(d, c)
Spec == Init /\ [][Next]_vars

All == {server} \cup {own[d] : d \in Devices}

\* No account holds entries in two currencies, on no device and at no time, so every balance counts all of them.
OneCurrency == \A h \in All, d \in Devices :
    h.entry[d] # None => h.entry[d].in = (IF h.entry[d].at = Main THEN h.cur ELSE h.entry[d].at[1])
\* An entry has the currency in which somebody typed it.
NothingConverted == \A h \in All, d \in Devices : h.entry[d] # None => h.entry[d].in = typed[d]
\* What somebody recorded is there until that person deletes it, whatever the others do.
NothingLost == \A d \in Devices : typed[d] # 0 /\ d \notin gone => own[d].entry[d] # None
\* No account is made for a currency when nobody recorded anything in another one.
OnlyWhenNeeded == \A h \in All : Made(h) # {} => Cardinality({typed[d] : d \in Devices} \ {0}) > 1
\* There is one account for each currency besides the first, whichever device made it.
OneForEach == \A h \in All : \A x, y \in Made(h) : x[1] = y[1] => x = y
====
