---- MODULE LockChange ----
(***************************************************************************)
(* A new passcode, or none (internal/keep, with the format of              *)
(* internal/saved).                                                        *)
(*                                                                         *)
(* The passcode opens the key of the device's storage. The sign-ins and   *)
(* the key of the AI service are closed with it once more. The storage    *)
(* cannot change its key and its records in one transaction, so the       *)
(* change is stored first, then the key changes, and then the records do. *)
(* The app can stop at any step, any write can fail, and another window   *)
(* saves the household meanwhile. That window has to open again after the *)
(* key has changed, and until then it writes nothing.                      *)
(*                                                                         *)
(* StoreFirst stores the change before the key changes. The records are   *)
(* replaced and the stored change is removed in one transaction. Compare  *)
(* looks in it whether the household is still the one that the change was *)
(* prepared for. Around finishes the change without the household when it *)
(* is another one.                                                         *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS MaxSaves, MaxStops, StoreFirst, Compare, Around

VARIABLES
    step,      \* of the window that changes the passcode: "rest", "stored", "keyed" or "stopped"
    key,       \* the passcode that opens the storage: "old" or "new"
    signIns,   \* the passcode that opens the sign-ins
    pending,   \* the stored change: the household it was prepared for, or None
    prepared,  \* the same in the memory of the window
    household, \* what lies on the device: the number of saves it has
    other,     \* the other window still writes
    stops,     \* how often the app has stopped
    saves      \* ghost: the saves of the other window that it was told are done

vars == <<step, key, signIns, pending, prepared, household, other, stops, saves>>

None == -1

Init ==
    /\ step = "rest"
    /\ key = "old"
    /\ signIns = "old"
    /\ pending = None
    /\ prepared = None
    /\ household = 0
    /\ other = TRUE
    /\ stops = 0
    /\ saves = 0

OtherSaves ==
    /\ other
    /\ saves < MaxSaves
    /\ household' = household + 1
    /\ saves' = saves + 1
    /\ UNCHANGED <<step, key, signIns, pending, prepared, other, stops>>

Store ==
    /\ step = "rest"
    /\ key = "old"
    /\ prepared' = household
    /\ pending' = IF StoreFirst THEN household ELSE None
    /\ step' = "stored"
    /\ UNCHANGED <<key, signIns, household, other, stops, saves>>

\* It is done again after a stop, and then changes nothing.
SetKey ==
    /\ step = "stored"
    /\ key' = "new"
    /\ other' = FALSE
    /\ step' = "keyed"
    /\ UNCHANGED <<signIns, pending, prepared, household, stops, saves>>

Fits == Compare => household = prepared

\* The whole of the household as it was prepared goes back with the records.
Finish ==
    /\ step = "keyed"
    /\ Fits
    /\ signIns' = "new"
    /\ household' = prepared
    /\ pending' = None
    /\ prepared' = None
    /\ step' = "rest"
    /\ UNCHANGED <<key, other, stops, saves>>

FinishAround ==
    /\ step = "keyed"
    /\ Around
    /\ ~Fits
    /\ signIns' = "new"
    /\ pending' = None
    /\ prepared' = None
    /\ step' = "rest"
    /\ UNCHANGED <<key, household, other, stops, saves>>

Stop ==
    /\ stops < MaxStops
    /\ step \in {"stored", "keyed"}
    /\ step' = "stopped"
    /\ prepared' = None
    /\ stops' = stops + 1
    /\ UNCHANGED <<key, signIns, pending, household, other, saves>>

\* The person opens the app with the passcode of the key. Another window can open as well.
Start ==
    /\ step = "stopped"
    /\ prepared' = pending
    /\ step' = IF pending = None THEN "rest" ELSE "stored"
    /\ other' = TRUE
    /\ UNCHANGED <<key, signIns, pending, household, stops, saves>>

Next == OtherSaves \/ Store \/ SetKey \/ Finish \/ FinishAround \/ Stop \/ Start

Spec == Init /\ [][Next]_vars /\ WF_vars(SetKey) /\ WF_vars(Finish) /\ WF_vars(FinishAround) /\ WF_vars(Start)

----
\* Whoever can open the storage can open the sign-ins, or finds what is needed for it.
NeverShutOut == key = signIns \/ pending /= None

\* What another window has saved stays.
NothingLost == household >= saves

\* There is always a way on.
NeverStuck == step = "keyed" => ENABLED (Finish \/ FinishAround)

\* A change that has begun comes to its end, and saving goes on.
Ends == step /= "rest" ~> step = "rest"
====
