# The server on GoWebFrameWire

The sync server moves from hand-made HTTP and gRPC code to
[GoWebFrameWire](https://github.com/monstercameron/GoWebFrameWire) v0.5.0 on Go 1.28rc1. It moves in steps, and the
server works after each of them.

## What it is for

**The client owns the data. The server is blind: it passes sealed data from client to client.** It stores what a
client sealed, says in which order it came, and can read none of it. Everything below follows from that.

## Rules

1. **Only sealed data comes in.** A call that carries household data is refused unless every blob is an envelope of
   `internal/cryptobox`. The server checks the form of the envelope to the last byte (`cryptobox.IsSealed`): the five
   fields, sizes that can be right, and nothing beside them. Ids are at most 200 bytes. It has no key, so it cannot see
   whether the ciphertext is one.
2. **What the server can see is written down** and stays small: who the account is, which device wrote, sizes, times and
   the order of changes. A new readable field needs a decision.
3. **No secret and no blob is logged**, whether a call succeeds or fails.
4. **One contract.** Names, inputs and outputs of the calls are declared once, in a package that the browser and the
   server both use. No framework code is generated.
5. **Everything is refused by default.** A call names who may make it. An account that is deleted, suspended or not
   entitled is refused, as it is today.
6. **Old clients keep working.** `/grpc` stays, unchanged, until no supported version uses it. Both ways use one
   `BlobSyncService`: a device on the old connection hears of a change that came in over the new one, and calls on both
   count against one limit.

## What the server can see

With the calls of step 2: the account, the ids of workspace, device and change, how large each blob is, when it came and
in which order, and which change a snapshot covers. With step 3, a watch event carries only the workspace id and a head
number. `internal/websync` listens on `BlobSync.Watch` while sync is on, the household is not the sample, the app is
unlocked, somebody is signed in, the browser is online, and the window is visible (stopping after 1 minute hidden). Only
one window per browser holds the `cashflux:sync-listen` lock so open windows do not exhaust HTTP/1.1 connections; when
that window closes, hides for more than a minute, locks, signs out, goes offline, or stops sync, another visible window
takes over. Other open windows receive applied updates the same way as after a poll: writing the synced household and
generation to `browserstore` fires `browserstore.Watch`, which runs `keeper.Elsewhere` and `device.Follow`. Incoming
events whose head exceeds the saved `AppliedSeq` sync immediately through the same serialized path as background sync
(ignoring echoes of this device's own writes). Lost streams retry with jittered 1 second to 1 minute backoff (resetting
after 30 seconds open), expired tokens renew through `connection`, permanent refusals (`Unimplemented`,
`PermissionDenied`, `FailedPrecondition`, `InvalidArgument`, `NotFound`) stop watching until the next start or sign-in,
and the 1 minute poll remains as a safety net. With step 4:

- **Keyring blobs (`PutKeyring` / `GetKeyring`)** use `internal/keyring`'s canonical v2 JSON format (checked with
  `keyring.IsSealed`). The server can read the format version, current and retained key versions, key ids, key checks,
  metadata MAC, how many unlock wraps exist and of which kind (`passcode`, `recovery`, `passkey`, `device`), passcode
  salt and iteration count, passkey credential id and PRF salt, and the `id` of each wrap: at most 200 letters, digits
  and `-_.:`, so that nobody writes the name of a person or a device there. It cannot open a wrapped key.
- **Pairing envelopes (`CreatePairing` / `ClaimPairing`)** carry a sealed `internal/cryptobox` envelope (checked with
  `cryptobox.IsSealed`), plus the pairing id (22 to 200 bytes; 24 random bytes in hex when omitted), creation time and expiry
  time (at most 600 seconds). At most 20 of an account wait at once. The messages of the pairing in `internal/keyring`
  have no written form yet. When they get one, the check has to know it.
- **Workspace deletion (`DeleteWorkspace`)** stores only the tombstone timestamp for the account and workspace id.
- **Accounts and devices (`internal/authrpc`, AuthService / AccountService)** store account ids (`local:<username>` for
  local accounts, `<provider>:<subject>` for OAuth), usernames, optional email addresses (OAuth only; empty for local
  accounts), roles, suspension times, subscription plans and states, bcrypt hashes of passwords and recovery codes,
  device labels on pending requests and active sessions, pairing codes (6 digits, single-use, 5 minutes), pending device
  ids and status history (who approved/canceled/expired/redeemed and when), refresh-token hashes and family ids, and
  optional hashed device bindings. Passwords, raw refresh tokens, and recovery codes are never stored in clear or logged.
- **Stored attachments (`UploadBlob` / `DownloadBlob`)** accept only sealed `internal/cryptobox` envelopes (checked with
  `cryptobox.IsSealed`). The server sees the account, workspace id, SHA-256 hash, byte size, creation time, and the
  forced MIME type `application/octet-stream` (client filenames and declared MIME types are dropped on Wire). It cannot
  read an attachment's contents.
- **AI proxy and relay (`internal/accountrpc`, AIService; `internal/airelay`)**: the server can read AI prompts,
  attached images, tool definitions, model names, and AI answers while they pass through the relay or proxy. It keeps
  none of that content and does not log provider keys, prompts, images, or answers; for the proxy it stores only
  per-day request/token/estimated-cost counters and the encrypted BYO provider key. This exception to "blind" is still
  open and undecided.
- **Billing, own-account export/delete, and pairing codes (`internal/accountrpc`, BillingService / AccountService)**:
  billing calls expose the chosen plan interval, provider name (`stripe` or `paypal`), optional idempotency key, and
  subscription status (return URLs come only from server config). Stripe and PayPal webhooks and OAuth redirects remain
  plain HTTP routes. Account export returns the caller's own server rows (profile without password/recovery/token
  hashes, workspace/snapshot/blob metadata, usage counters, subscription handles, AI provider names, audit events, and
  refresh-session count) with `Cache-Control: private, no-store`. Account deletion tombstones the caller's account and
  leaves other accounts intact. Pairing-code minting returns a 6-digit single-use code and expiry.
- **Operator console (`internal/adminrpc`, AdminService)**: operators can read installation totals, user profiles/usage/
  subscriptions, device request lifecycles, audit events, and migration previews/commits/rollbacks. On Wire, both
  `GetUserAccess` and `PreviewMigration` (for `transfer`, `replace`, and `merge`, including duplicate-name warnings)
  omit readable household names. One-time recovery codes and pairing codes are returned only at
  creation/approval/attach/reissue and never listed back or logged. Setup, cookie-session management (`/v1/admin/setup`,
  `/v1/admin/session`, `/v1/admin/session/login`, `/v1/admin/session/refresh`, `/v1/admin/session/logout`), and
  `/v1/admin/dev/seed` stay plain HTTP routes because they set/read cookies or are dev-only. `/_fw/rpc/` never accepts
  cookies as a credential. Cookie-authenticated console sessions call `POST /v1/admin/rpc/{name}` (under `/v1` so the
  access cookie keeps `Path=/v1`), which accepts only `adminrpc.Registry` names, rejects any `Authorization` header,
  enforces same-origin and CSRF checks on every call (reads included), verifies operator authority (including refusing
  non-operators on `ListAuditEvents` and clearing cookies), enforces the procedure's body limit before reading, and
  forwards a bearer-authenticated clone with `Cookie` removed to the same admin Wire handler.
- **Another passcode (`ResealWorkspace` on `internal/syncrpc`)** puts a household that a device has sealed with another
  passcode in the place of everything the server has of it, in one transaction. The changes that are handed in keep their
  numbers, ids and hashes, so other devices read on where they were; earlier changes, all copies, the keys and the name go.
  A mark at the end of the log is the first change that needs the new passcode. From then on the server takes changes and
  names only from devices that have read the mark (`baseSeq`, `expectedHead` or `seen`). It answers `stale` without changing
  anything when there is more in the log than the device has read. The sequence is in `formal/sync/Reseal.tla`.
- **Deleting (`DeleteWorkspace`)** deletes the contents and the name. The number of the last change and the time stay, so
  that other devices hear of it and do not send the household again.
- **Workspace labels (`ListWorkspaces` / `PutWorkspace` on `internal/syncrpc`)** carry the workspace id, version, server
  update time, device id, and a sealed `internal/cryptobox` envelope (checked with `cryptobox.IsSealed`, at most 4 KiB).
  `PutWorkspace` has no `deleted` field and refuses with `FailedPrecondition` if the workspace is deleted in either
  `workspaces` or `ws_head`. Updating a sealed label never increments `workspaces.version` (so old `/grpc` clients keep
  comparing against their dataset version), and blanks readable `name` and `color` in the same transaction; the server
  also opens SQLite with `PRAGMA secure_delete = ON` so blanked values do not remain in free pages. Later `/grpc`
  `PutWorkspace` calls cannot restore them and `/grpc` reads answer with the neutral name `"Household"`. Legacy rows
  created before a sealed label exists return their previous readable name as `oldName` over Wire until a new client
  seals it (preserving `oldName`) on its next sync. Clients write a sealed label only when creating the household,
  when no sealed label exists yet, when the person renamed it on that device after last agreement, or when a label
  cannot be opened after a successful sync with a non-default local name; opened and unreadable labels are cached by
  ciphertext hash and forgotten on lock, sign-out, stop, delete, or passcode change.

The older `/grpc` calls and legacy rows without a sealed label still carry names and colours of workspaces, and the
older `/grpc` calls do not check that data is sealed. Only the client sees to it there.

## When an old credential counts again

Each renewal of a sign-in replaces its credential, and an old one that comes back ends the whole sign-in, because two
people may have it. The answer to a renewal can be lost, though, or come when the device has long given up. The device
then has nothing but the old credential. Ten seconds of patience, as before, signed it out. The rule now:

- **An old credential counts until the server has heard from its successor.** The access token names the credential that
  it was given with, and the first request with it is the proof. The app sends that request at once, but only after it
  has saved the new credential, so that closing the app in between loses nothing.
- **After that it counts for ten seconds more**, for two tabs that asked at once, and then ends the sign-in.
- **A thief gains nothing.** A credential whose successor arrived is worth as little as before. One whose successor never
  arrived is still the credential of the device: whoever stole it gets the one successor there is, and never a second
  one beside it. As soon as they use that, the next renewal of the device brings an old credential and ends the sign-in
  for both. It also needs the binding of the device, and lives no longer than its own thirty days.

`internal/server/refresh_reuse.go` has the rule, and `formal/connection/SignIn.tla` its model (`CheckArrived`,
`CheckSaved`). Not covered: a request that a proxy holds back and delivers after the device has renewed again, a device
that cannot save the new credential and is closed, and the operator console, which sends no binding.

## When somebody forgets the password

A new account and each new password come with a recovery code. The server keeps only a hash of it, so it is shown once,
and the app holds it in the memory of the tab until the person says that it is saved.

- **With the code somebody chooses another password.** The server then ends every sign-in of the account and makes a new
  code. An access token of an ended sign-in counts no longer from then on, whatever is left of its 15 minutes:
  `internal/server/open_sign_in.go` looks at the stored sign-in with each request, and a stream that is open asks again
  before every message and every 15 seconds.
- **It opens the account and not the household.** The household is closed with the passcode of the devices, which the
  server never gets. A new device needs that passcode too, and nobody can recover it. So a reset makes nothing
  unreadable, deletes nothing, and lets the server read nothing that it could not read before.
- **The answer does not tell whether a name has an account.** A wrong name and a wrong code are refused alike.
- **An answer that is lost can be asked for again.** The app sends the same key with the same question, and gets the same
  sign-in and the same new code.

## Why not Wire's tunnel

Wire's gRPC tunnel passes calls on to separate HTTPS services, and it wants to know who somebody is before the socket
opens. CashFlux is one program, and signs in and pairs devices over the socket itself. The calls therefore become typed
procedures of Wire, over plain HTTP. That also leaves out a second protocol in the browser.

## Steps

| Step | What changes | Done when |
|---|---|---|
| 1. Frame | Wire admits, tracks and drains all requests, also those of the old routes. A panic no longer ends a connection without an answer. | Every test of the server passes, and a stop lets running requests finish and still writes the database log back. |
| 2. Blind sync | The four calls of `syncengine.Transport` (append, list, put snapshot, get snapshot) are Wire procedures that take sealed data only. | Two sync engines exchange a household through a real server over the new calls, and readable data is refused. |
| 3. News | Watching a workspace becomes a typed stream that ends when the session does. | A change on one device reaches the other without asking again. |
| 4. Keys and pairing | Keyring and pairing calls move over. | A new device is paired over the new calls. |
| 5. Names | Names and colours of workspaces are sealed as well. | Done: `ListWorkspaces` and `PutWorkspace` over Wire accept sealed labels only (`cryptobox.IsSealed`, at most 4 KiB), blank `name` and `color` atomically, keep them blank against old `/grpc` writes (which see `"Household"`), and migrate legacy `oldName` rows on next sync. |
| 6. Sign-in, files, account, operators | Sign-in, devices, entitlement, and sealed attachments move over Wire (`internal/authrpc`). AI proxy, billing, own-account export/delete, and pairing-code minting move over Wire (`internal/accountrpc`). Operator procedures move over Wire (`internal/adminrpc`): bearer sessions use `/_fw/rpc/` (never cookies), cookie sessions use `POST /v1/admin/rpc/{name}` with same-origin + CSRF checks, and `cmd/cashflux-admin` uses one typed client for both (keeping `adminDo` only for `/v1/admin/setup` and `/v1/admin/session*`). Stripe/PayPal webhooks, OAuth redirects, `/v1/admin/dev/seed`, and `internal/airelay` stay plain HTTP. The new app (`cmd/cashflux-web`) reaches the server through `serverlink.Wire`. | Done: nothing but the old app and other old clients uses `/grpc`. |
| 7. Take away | `/grpc`, GoGRPCBridge and the first sync protocol go. | No supported version needs them. |

Steps 1 and 2 come first. The new app does not sync yet, so step 2 changes nothing for anybody until it is connected.

## Stopping

A stop first turns `/readyz` to 503, tells open Wire `Watch` streams to end at once (without waiting for the drain
deadline), takes in nothing new, lets running ordinary requests finish for at most 10 seconds, and then writes the
database log back, also when time ran out. A socket on `/grpc` stays open as long as an old client runs. It is therefore
not a request to wait for, does not pass through Wire's frame, and ends with the process. `pkg/embed` still gives out
the old bridges without Wire.

## Requests to AI services

`internal/airelay` passes requests on for people who choose that, and always for Jev. The server can read these while
they pass, and keeps nothing. This is the one exception to "blind", and it is not decided yet whether it stays.

## Risks

- **Go 1.28rc1 and Wire 0.5 are not final.** Wire can change before 1.0. Only `internal/server` and the shared contract
  may import it, so that a change stays in one place. No release is made from this branch before Go 1.28 is out, unless
  somebody decides so.
- **Wire is tested with Werks up to v1.21.0**, and CashFlux uses v1.23.1.
- **The contract has fixed limits** (32 MiB for a snapshot, before encoding). A server that is set to take more takes it
  over `/grpc` only.
- **Sealed data is a third larger as JSON.** Limits count the encoded size. A binary form comes when sizes ask for it.
