# Admin: what the page does today

Route `/admin`. Code: `internal/screens/admin.go`, `internal/adminclient/client.go`, `internal/app/adminprobe.go`. Read from the code, not from a running server. No kernel area yet (#457).

## What it is for

A short look at the CashFlux server for the person who runs it: how many users and subscriptions, how much storage and AI use, and the newest users. It only reads. Everything else about running a server is in the console at `/console/`.

## The page and the console

| | Admin, `/admin` | Operator console, `/console/` |
|---|---|---|
| What it is | A page of the app | An app of its own (`cmd/cashflux-admin`), served by the server (`internal/server/console.go`) |
| Signing in | The server token from the app's settings | An owner's username and password, or the server's emergency token |
| Overview | 9 figures | The same 9 figures, from the same address |
| Access requests | No | Approve as a new user, attach to an existing one, reject. Refreshed by hand |
| Users | The first 50, five columns | 25 at a time, search, nine columns with workspaces, devices and last sync |
| One user | No | Details, usage over 14 days with estimated AI cost, what they can reach, their devices |
| Changing a user | No | Create, name, role, plan, sign out everywhere, suspend, reinstate, delete |
| Data of a user | No | Move, replace or merge a workspace, with a preview and a way back; new pairing code; remove an unused device user |
| Audit log | No | Yes |
| First owner | No | Yes, once |

Both ask the same `/v1/admin/…` addresses.

## Who may see it

- **The server decides**, for each request: `adminAuthorize` in `internal/server/admin_manage.go:104`. It accepts the server's own token, users named in `CASHFLUX_SERVER_ADMIN_USER_IDS`, and users with the role `owner`. Roles in the household do not matter.
- **The menu entry** is shown after a request for the overview at the start of the app returned 200 (`adminprobe.go:20`). It stays until the app is loaded again. `/admin` can be opened without it.
- The server writes each of these requests to its audit log, the one at the start of the app and refused ones too.

## From top to bottom

1. **Platform overview** (`admin.go:230`), in this order:

| Figure | Field | What it is on the server (`internal/server/repository.go:2837`) |
|---|---|---|
| Total users | `totalUsers` | All users, with suspended ones and unused device users |
| Est. MRR, green | `estimatedMrrCents` | Always in US dollars. Wrong, see below |
| Active, green | `subsActive` | Subscriptions with this status, also those given for free |
| Trialing | `subsTrialing` | The same |
| Past due, red | `subsPastDue` | The same |
| Canceled, red | `subsCanceled` | The same. Other statuses are in none of the four |
| Total storage | `totalBlobBytes` | Attached files, each stored file once. Not the households' records |
| Requests today | `todayRequests` | Requests to the AI service through the server, not visits |
| Tokens today | `todayTokens` | AI tokens. The day is in UTC |

   Below: "Stats as of" with the day the server names (`:242`), and when it was asked, in local time, with "cached within the last 30 seconds" if so (`:313`).
2. **Users** (`:260`): when it was asked, then a table: Email, Provider, Plan, Status, Joined. Newest first, as the server sends them. "—" for no plan or status. Joined is the first ten characters of the server's time (`:277`). Rows cannot be opened.

There is no search, filter, sorting, paging, setting or button apart from Retry.

Colours are fixed: "Past due 0" is red too.

## Rules of the client

- Overview first, then users, only if it succeeded (`:147`). Asks for 50 users from the first one (`:58`).
- Answers are kept 30 seconds, for each server and token (`client.go:23`). Failures are not kept. Only a digest of the token is kept with them.
- Server addresses that would send the token unprotected are refused before any request (`client.go:258`).
- Errors name the operation and the HTTP status, never the address or the token.
- Storage: B, KB with 1 decimal, MB and GB with 2, in steps of 1024 (`admin.go:88`). Counts have commas.

## States

| State | When | Shows |
|---|---|---|
| Sign in | No server address or no token (`:135`) | "Admin console", a paragraph, **Sign in to Cloud**, which opens Settings at Cloud |
| Loading | While asking | Four grey lines. The whole page, also on Retry |
| Not allowed | The overview returned 401 **or** 403 | "Admin access only. Your account does not have operator permissions." |
| Failed | Anything else, or the users failed | "Couldn't load the overview right now." or "Couldn't load users right now.", with "(HTTP 500)" if there was an answer, and **Retry** |
| Ready | Both loaded | The two parts |
| No users | An empty list | "No users found." |

**An older server** that leaves a field out: figures show 0 and texts are empty, as if that were true. Without `day` the line "Stats as of" is left out.

## Expected results for a fixed answer

Server time 2026-12-21, asked at 14:24 in New York.

| Answer | Shown |
|---|---|
| `totalUsers` 1042 | 1,042 |
| `estimatedMrrCents` 123456 | $1,234.56 |
| `totalBlobBytes` 3435973837 | 3.20 GB |
| `totalBlobBytes` 1536 | 1.5 KB |
| `todayTokens` left out | 0 |
| `day` "2026-12-21" | Stats as of 2026-12-21 |
| A user with `createdAt` "2026-12-21T01:00:00Z" | 2026-12-21, although it was Dec 20 in New York |
| A user with `username` "sam", `email` "", `suspended` true | An empty first column; nothing about suspended |
| 51 users | 50 rows |

`internal/adminclient/client_test.go` checks the keeping of answers, the errors and the refused addresses with plain `go test`. `internal/server/admin_test.go` checks the figures. Nothing checks the page's own texts outside a browser.

## Addresses, keys, memory

No parameters, no shortcuts, nothing remembered. Links to the page: only the menu.

## Defects

- **Est. MRR is $0.00 for subscriptions bought through CashFlux**, and wrong in other ways (#542). Do not copy it.
- Wrong sign-in for people with a session, a list that ends at 50, users without a name, suspended not shown, one failure takes both parts away, UTC days, and a sign-in text that promises devices, sessions and an audit log (#543).
- An expired sign-in (401) says "not allowed" instead of asking to sign in again.
- What an older server does not send is shown as 0.
- An answer that arrives late, after the server or token was changed, can replace the newer one: requests are not cancelled.
- After Retry, the overview can be up to 30 seconds old while the users are new.
