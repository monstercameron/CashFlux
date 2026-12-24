# Browser tests that are red on the port branch

These are the tests that only run as js/wasm (`bash tools/wasm-test.sh ./internal/app`). This page lists
those that fail on `port/gowebframewerks` now, who repairs each one, and with which commit.

- The list only gets shorter. A row goes when its repair has landed and the test has passed on the branch.
- A new red test is not added here. It stops the commit that brings it. Since December 22, 2026, a commit
  that adds or changes a browser test lands only after that test has run by name in a browser.
- "Red on main too" explains a test and does not excuse it. A wrong amount still gets a repair.
- A run that was ended because it took too long says nothing about the tests after the one that hung.

**State:** December 23, 2026, 08:26. **No browser test is red.** All 11 packages ran to their end in
[run 51329496971][all], on `13df06c43`: `app`, `screens`, `ui`, `uistate`, `store`, `localdb`, `atrest`,
`browserstore`, `ai`, `accountpicker` and `styles`. What `main` does was seen in
[run 51183927222][screens] (`7eadd6e81`, v1.19.162).

[all]: https://github.com/monstercameron/CashFlux/actions/runs/51329496971
[screens]: https://github.com/monstercameron/CashFlux/actions/runs/51183927222

## Off the list

These were red on December 22 and have passed on the branch after their repair.

| Test | What it was | Repair |
|---|---|---|
| `TestActivityHostUndoStandsOnTheChangeItTakesBack`, `TestActivityHostUndoesACommand` | Fault of the tests: an account without a scope, and a second page opened while the first was open (#594) | `534bcabf` |
| `TestSOLP2NotificationCheckTime3300` | Fault of the test: its limit of 150 ms measured the runner. It now compares with reading the same rows in the same run (#746). Red on main too | `88093a40` |
| `TestPrimaryTodoSuggestionsRefreshAtFreshnessDeadlineWithoutWrite` | Old rule: a balance turns old when the day begins, not at an hour (#719) | `38119f8b` |
| `TestAFailedReplacementLeavesTheHouseholdSaving` | Fault of the test: the failure it ordered hit another write, so the replacement succeeded (#651) | `c9be16fa3` |
| `TestRuleFormNewCategoryAndKindFilteredPaths` | Old rule: the form offers income categories for money that comes in and spending ones for money that goes out, and the test looked at another list (#562) | `378fdb59d` |
| `TestSmartImportReviewAndAccountPlacement`, `TestImportUXReviewAutoShownAndFooter` | **Fault in the code (#701).** When there was no key for the address, the dialog said that OpenAI could not read the file, though nothing had been sent. The tests also had no key for the address | `503b5273e`, `a01159a53` |
| `TestImportSmartPlusSendsAggregatedHistoryToAI`, `TestMergeDuplicateToolShowsSurvivorAndUsesCanonicalMerge` | Old rules: a sentence was shortened on purpose, and merging needs an open household | `a01159a53` |
| `TestCSADDStorageFailureUsesCatalogAndKeepsFormOpen` | Old rule: a household that cannot be read refuses the budget before anything is written. That it says so in the right words comes with #718 | `a01159a53` |
| `TestAdminEntryAndPageUseTheSession` | **Fault in the code (#458).** The list of users of a server was asked for without end while the server said "there are more" and sent nobody new. It also stopped every app test after it | `abfc792a2`, and `a35e35c36` for the test |
| `TestINT3WeeklyPlanUsesViewedBaseAfterMidmonthChange` | **Fault in the code (#706).** A weekly limit had been raised from $500.00 to $600.00 during the month. The plan of the viewed week said **$489.25**, worked out with the $500.00 of the 1st; right is **$587.10**, with the $600.00 of that week. Red on main too, with the same two figures | `97fabaa14` |
| `TestLOCKREGFreshAppLockBudgetSurvivesReloadAndUnlock` | **Fault in the code (#710).** Settings read while the budget was locked were given again right after unlocking, and a change in that moment wrote the defaults over the saved ones. `main` still has it, and the repair fits there by itself ([run 51183075250](https://github.com/monstercameron/CashFlux/actions/runs/51183075250)) | `54f608215` |
| `TestGoalContributionHostOverflowDeletedGoalAndCurrencyConflictDoNotMutate` | **Fault in the code (#711).** Money was set aside for a goal that cannot count it. | `1bc7fb99e` |
| `TestV5SUMCategoryFilterSelectionAndScope`, `TestTCS2CategoryPathsUseLiveReviewConfirmation` | Old rules: with a category chosen only that one is listed (#158), and somebody who picks a category for a split entry is asked first (#65). Beside it a **fault in the code (#707)** that no test had noticed: the one category stood under "All categories". Both red on main | `2fd4fac0b` |
| `TestHOSTGATEPullUpdatesMountedLoadingGate`, `TestLegacyMigrationLoadsPromptsEncryptsAndRefusesDowngrade`, `TestQBANBannerFlowsBeforeAppAndHideKeepsQuarantineCopy` | Old rule: the passcode form is a real form now, and the banner has one line more | `86f05db8e` |
| `TestENC35CookieExchangeAndOAuthCode` | Old rule. | `8af880e56` |
| `TestBR2CardFigures…`, `TestBR2ProjectionCommitments…`, `TestCSCOVERRow…`, `TestAssistantGoalCoach…`, `TestCSCALWeekHeader…`, `TestCSCALWeekRow…`, `TestR4CWhoHeader…`, `TestR1HToday…`, `TestR3MCalendarMoney…`, `TestR4CalendarScheduled…` | Old rules, decided since. All red on main | `9f0858d79` |
| `TestR1ACountLine…`, `TestUXT1CategoryLegend…`, `TestV5SUMCategoryBreakdown…`, `TestR4ASearchAllDates…` | Fault of the tests: "this month" with dates written down for October. They passed only while a test before them had left its filter behind | `9f0858d79` |
