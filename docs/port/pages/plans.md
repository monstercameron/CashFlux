# Plans: what the page does today

Route `/plans`. Code: `internal/screens/plans.go` (121 lines), words in `internal/i18n/en_plans.go`. Read from the code, nothing was run. There is no logic: the page is fixed text and one button. "Savings & spending plans" of the Planning page use the same `plans.` keys (`internal/i18n/en.go:1428`) and have nothing to do with this page.

## What it is for

Shows the free app beside CashFlux Cloud, the paid addition: what each costs and what is in it.

## Ways in

| From | When |
|---|---|
| "CashFlux Cloud" at the foot of the menu (`internal/app/cloudmention.go`) | Until sync is in use. Pressing it, or ✕, hides it for 30 days; then it comes back. Hidden on phones |
| "View plans →" in the upgrade sheet (`internal/app/upgradesheet.go:78`) | Never: nothing calls `ShowUpgradeSheet` |
| The address | Not in the menu itself (`internal/screens/screens.go:168`) |

## From top to bottom

| Part | Text, exactly |
|---|---|
| Title, subtitle | "Plans", "Simple, honest pricing." |
| Chip | "Free · on this device" |
| **Free card** | "Free — always"<br>"Everything on this device, forever."<br>"$0 / forever" |
| its list | "Full budgeting, goals, and reports"<br>"Planning, debt payoff, and insights"<br>"AI with your own OpenAI key"<br>"No account required · no expiry" |
| **Cloud card**, highlighted | "Cloud — optional add-on"<br>"Sync, backup, and bundled AI across devices."<br>"$34.99/year", below it smaller "or $3.99/month billed monthly" |
| its list | "Everything in Free"<br>"Multi-device sync (encrypted)"<br>"Automatic encrypted backups"<br>"Bundled AI — no separate key needed" |
| its button | "Start free trial", the only primary button. Opens Settings at Cloud. Below it "14-day free trial. Cancel anytime." |
| Trust line | "Cancel or export anytime · end-to-end encrypted · the app stays free and local." |
| Self-hosting | "Prefer to self-host? Run your own CashFlux server — same app, your data, no lock-in. See Settings → Cloud." |

The prices are shared with Settings and the upgrade sheet (`settings.cloudPriceAnnual`, `settings.cloudPriceMonthly`, `en.go:1848`). "Manage subscription" and "Set up Cloud sync" have keys here that nothing uses.

The upgrade sheet has one term more (`en.go:1803`): "Everything you use today is free and stays on your device. Cloud is an optional add-on — free for 14 days, then $34.99/year. Cancel anytime."

## Free, and subscribed

The page is the same for everybody: free, on trial, subscribed, payment late, ended, own server, any role in the household. It reads no data, needs no connection, and has no loading, empty or error state.

What the app knows about a subscription is shown elsewhere. `GET /v1/billing/status` answers `disabled` (own server without billing), `none`, `trialing`, `active`, `past_due` or `canceled`, with the plan, the end of the paid period and the end of the trial (`internal/server/billing_http.go`). A banner over every page uses it (`internal/app/subscriptionbanner.go`):

| Status | Banner |
|---|---|
| `trialing` | "Cloud trial — 9 days left. Manage subscription →" |
| `past_due` | "Cloud payment failed — update billing to keep syncing (your data stays local). Fix it →" |
| `canceled` | "Cloud subscription ended — back to free local mode. Your data is safe. Resubscribe →" |

What Cloud unlocks is decided by the server alone: sync, attached files and AI through the server (`internal/server/entitlements.go`). An active trial or subscription has them, a late one until the end of the paid period, a canceled one not. Without billing everybody on the server has them. The app itself holds back nothing: there is no check for a paid plan in front of any local feature.

## Prices and promises against the code

| Said | The code |
|---|---|
| Free, forever, no expiry, everything on this device | Borne out: no limit, no expiry date, no check for a plan |
| "No account required" | Borne out for a normal install. A CashFlux server that also serves the app asks for a sign-in first (`internal/app/hostedgate.go`) |
| "AI with your own OpenAI key" | Borne out |
| "$34.99/year", "$3.99/month" | **Not checked by anything.** The amount charged stands behind the price ids at Stripe and PayPal. The server's own figures agree: 399 and 292 cents a month (`billing_http.go:779`). `docs/CLOUD_BUSINESS_PLAN.md` recommends $39.99 and $4.99, "ratify" still open (#638) |
| "14-day free trial" | **Not in the checkout** (#638). The business plan says 30 days without a card. Whether a card is needed is not said |
| "Start free trial" | **Leads nowhere**: signed out, the checkout is refused; signed in, there is no button to subscribe (#639) |
| "Cancel anytime" | Borne out, on the pages of Stripe or PayPal. With PayPal the time already paid is lost (#637), and a renewal is not recorded (#636) |
| Export anytime | Borne out: the backup in Settings, and an export of the server's copy in the account portal. That one leaves out attached files (`docs/SYNC_PRIVACY_REVIEW.md`) |
| "Multi-device sync (encrypted)" | Borne out: without a passcode nothing is sent (`internal/app/sync_client.go:719`) |
| "Automatic encrypted backups" | **Half**: the newest copy and older ones are kept on the server, but nobody can get an older one back (#640) |
| "End-to-end encrypted" | **Records and names of households.** Files are not sent. The server can read the AI key and AI requests (#640), and device ids, times and sizes (`docs/SYNC_PRIVACY_REVIEW.md`) |
| "Bundled AI — no separate key needed" | **Not borne out**: the server uses the person's own key and refuses without one (`internal/server/ai.go:461`, #640) |
| Cloud, as something to buy | **Not there yet**: "CashFlux Cloud also needs an address until a hosted service is configured" (`internal/i18n/en_cloud1.go:82`). The server's terms call billing "planned" (`internal/server/http.go:378`) and billing is off in the example for production. About says "CashFlux runs no shared sync server" (#640) |
| "Run your own CashFlux server — same app, your data, no lock-in" | Borne out: `docs/SELF_HOSTING.md`, MIT licence, no billing by default |

## Settings, keys, memory

None. No parameters in the address, no shortcuts, nothing remembered.

## Defects and confusing behaviour

- "Free · on this device" is shown to people who pay, too (#640).
- Two cards side by side were intended, but the classes `plans-grid`, `plan-card`, `plan-check` and the others have no style rule in the repository: the text stands in one column without cards.
- "Start free trial" does not start a trial, it opens Settings.
- The titles of the plans are paragraphs, not headings, and the lists are not lists, so a screen reader cannot jump between the plans or count what is in them.
- "See Settings → Cloud" is only words.
- Dashes, middle dots and a tick made of text are part of the words.
