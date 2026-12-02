// SPDX-License-Identifier: MIT

package i18n

// notifRedesignKeys holds plain-English copy for the redesigned Notifications
// hub (URL-driven tab strip, job captions, StatusHero + Pipeline summaries,
// filter toolbar, compact feed disclosure, and History archive header).
var notifRedesignKeys = Catalog{
	// Tab-level one-line job captions below the sliding tab bar.
	"notifRedesign.jobNeeds":    "Alerts and overdue items waiting for a decision or quick check-in.",
	"notifRedesign.jobWatching": "Quieter heads-ups kept on your radar so nothing catches you off guard.",
	"notifRedesign.jobHistory":  "Past alerts you've already seen, searchable whenever you need to look back.",

	// StatusHero headlines + subtitles (Needs you).
	"notifRedesign.heroCriticalTitle": "%d critical alerts need you",
	"notifRedesign.heroCriticalSub":   "Start with critical items first — overdue tasks and over-budget alerts sit at the top.",
	"notifRedesign.heroWarningTitle":  "%d warnings to check",
	"notifRedesign.heroWarningSub":    "No critical fires right now. Review these warnings when you have a moment.",
	"notifRedesign.heroActiveTitle":   "%d alerts in your queue",
	"notifRedesign.heroActiveSub":     "Everything below is sorted by urgency so you can clear what matters most.",
	"notifRedesign.heroClearTitle":    "You're all caught up",
	"notifRedesign.heroClearSub":      "Nothing needs your attention right now. New alerts will show up here automatically.",

	// StatusHero headlines + subtitles (Watching).
	"notifRedesign.heroWatchingTitle":      "%d quiet updates on your radar",
	"notifRedesign.heroWatchingSub":        "Low-pressure reminders and informational notes — nothing urgent here.",
	"notifRedesign.heroWatchingEmptyTitle": "Nothing on your watch list",
	"notifRedesign.heroWatchingEmptySub":   "Informational reminders and low-priority heads-ups will collect here.",

	// StatusHero 3-node Pipeline metrics.
	"notifRedesign.pipelineAria":       "Notification queue summary",
	"notifRedesign.nodeCritical":       "Critical",
	"notifRedesign.nodeCriticalDetail": "Needs attention now",
	"notifRedesign.nodeWarning":        "Warnings",
	"notifRedesign.nodeWarningDetail":  "Worth a quick look",
	"notifRedesign.nodeUnread":         "Unread",
	"notifRedesign.nodeUnreadDetail":   "Waiting to be reviewed",
	"notifRedesign.nodeWatching":       "Watching",
	"notifRedesign.nodeWatchingDetail": "Quiet heads-ups",
	"notifRedesign.nodeNeeds":          "Needs you",
	"notifRedesign.nodeNeedsDetail":    "In your action queue",

	// Feed & History section headers and compact expand controls.
	"notifRedesign.feedTitleNeeds":    "Action queue",
	"notifRedesign.feedSubNeeds":      "Sorted with critical items first. Expand grouped alerts or dismiss what's handled.",
	"notifRedesign.feedTitleWatching": "On your radar",
	"notifRedesign.feedSubWatching":   "Informational updates that don't require immediate action.",
	"notifRedesign.showingCount":      "%d of %d",
	"notifRedesign.showMore":          "Show %d more",
	"notifRedesign.showLess":          "Show fewer",

	// History hero & archive card headers.
	"notifRedesign.historyHeroTitle":    "Notification history",
	"notifRedesign.historyHeroSub":      "Alerts you've seen are kept here so you can search or revisit them anytime.",
	"notifRedesign.historyArchiveTitle": "Saved alerts",
	"notifRedesign.historyArchiveSub":   "Filter by keyword or severity to find an earlier notice.",
	"notifRedesign.historyBadgeEmpty":   "Empty",

	// Top-bar Notification tray copy.
	"notifRedesign.trayMarkSeen":      "Mark seen",
	"notifRedesign.trayMoreCount":     "+%d more in Notifications",
	"notifRedesign.traySubtitleOne":   "1 item needs your attention",
	"notifRedesign.traySubtitleMany":  "%d items need your attention",
	"notifRedesign.traySubtitleClear": "You're all caught up",
}

func init() {
	for k, v := range notifRedesignKeys {
		english[k] = v
	}
}
