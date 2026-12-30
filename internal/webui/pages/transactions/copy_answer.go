// SPDX-License-Identifier: MIT

package transactions

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// answerCopy says each answer once for every kind of time, because the days do not stand in the
// same place in every language.
var answerCopy = i18n.Catalog{Messages: map[string]string{
	"web.transactions.answer.both.now":   "So far in {month}, you spent {spent} and {in} came in.",
	"web.transactions.answer.both.month": "In {month}, you spent {spent} and {in} came in.",
	"web.transactions.answer.both.range": "From {from} to {to}, you spent {spent} and {in} came in.",
	"web.transactions.answer.both.day":   "{day}, you spent {spent} and {in} came in.",
	"web.transactions.answer.both.until": "Until {to}, you spent {spent} and {in} came in.",
	"web.transactions.answer.both.all":   "In all, you spent {spent} and {in} came in.",

	"web.transactions.answer.out.now":   "So far in {month}, you spent {spent}.",
	"web.transactions.answer.out.month": "In {month}, you spent {spent}.",
	"web.transactions.answer.out.range": "From {from} to {to}, you spent {spent}.",
	"web.transactions.answer.out.day":   "{day}, you spent {spent}.",
	"web.transactions.answer.out.until": "Until {to}, you spent {spent}.",
	"web.transactions.answer.out.all":   "In all, you spent {spent}.",

	"web.transactions.answer.in.now":   "So far in {month}, {in} came in, and you spent nothing.",
	"web.transactions.answer.in.month": "In {month}, {in} came in, and you spent nothing.",
	"web.transactions.answer.in.range": "From {from} to {to}, {in} came in, and you spent nothing.",
	"web.transactions.answer.in.day":   "{day}, {in} came in, and you spent nothing.",
	"web.transactions.answer.in.until": "Until {to}, {in} came in, and you spent nothing.",
	"web.transactions.answer.in.all":   "In all, {in} came in, and you spent nothing.",

	"web.transactions.answer.in-only.now":   "So far in {month}, {in} came in.",
	"web.transactions.answer.in-only.month": "In {month}, {in} came in.",
	"web.transactions.answer.in-only.range": "From {from} to {to}, {in} came in.",
	"web.transactions.answer.in-only.day":   "{day}, {in} came in.",
	"web.transactions.answer.in-only.until": "Until {to}, {in} came in.",
	"web.transactions.answer.in-only.all":   "In all, {in} came in.",

	"web.transactions.answer.in-back.now":   "So far in {month}, {in} came in and {back} came back.",
	"web.transactions.answer.in-back.month": "In {month}, {in} came in and {back} came back.",
	"web.transactions.answer.in-back.range": "From {from} to {to}, {in} came in and {back} came back.",
	"web.transactions.answer.in-back.day":   "{day}, {in} came in and {back} came back.",
	"web.transactions.answer.in-back.until": "Until {to}, {in} came in and {back} came back.",
	"web.transactions.answer.in-back.all":   "In all, {in} came in and {back} came back.",

	"web.transactions.answer.back.now":   "So far in {month}, more came back than you spent, {back} in all.",
	"web.transactions.answer.back.month": "In {month}, more came back than you spent, {back} in all.",
	"web.transactions.answer.back.range": "From {from} to {to}, more came back than you spent, {back} in all.",
	"web.transactions.answer.back.day":   "{day}, more came back than you spent, {back} in all.",
	"web.transactions.answer.back.until": "Until {to}, more came back than you spent, {back} in all.",
	"web.transactions.answer.back.all":   "In all, more came back than you spent, {back} in all.",

	"web.transactions.answer.back-only.now":   "So far in {month}, {back} came back.",
	"web.transactions.answer.back-only.month": "In {month}, {back} came back.",
	"web.transactions.answer.back-only.range": "From {from} to {to}, {back} came back.",
	"web.transactions.answer.back-only.day":   "{day}, {back} came back.",
	"web.transactions.answer.back-only.until": "Until {to}, {back} came back.",
	"web.transactions.answer.back-only.all":   "In all, {back} came back.",

	"web.transactions.answer.moved.now":   "So far in {month}, you only moved money between your own accounts, {moved} in all.",
	"web.transactions.answer.moved.month": "In {month}, you only moved money between your own accounts, {moved} in all.",
	"web.transactions.answer.moved.range": "From {from} to {to}, you only moved money between your own accounts, {moved} in all.",
	"web.transactions.answer.moved.day":   "{day}, you only moved money between your own accounts, {moved} in all.",
	"web.transactions.answer.moved.until": "Until {to}, you only moved money between your own accounts, {moved} in all.",
	"web.transactions.answer.moved.all":   "In all, you only moved money between your own accounts, {moved} in all.",

	"web.transactions.answer.holds":      "{name} holds {balance} today. In this time {in} went in and {out} went out.",
	"web.transactions.answer.worth":      "{name} is worth {balance} today. In this time {in} went in and {out} went out.",
	"web.transactions.answer.overdrawn":  "{name} is overdrawn by {balance} today. In this time {in} went in and {out} went out.",
	"web.transactions.answer.owes":       "You owe {balance} on {name} today. In this time {in} went in and {out} went out.",
	"web.transactions.answer.favor":      "You have {balance} in your favor on {name} today. In this time {in} went in and {out} went out.",
	"web.transactions.answer.flow":       "In this time {in} went in and {out} went out of {name}.",
	"web.transactions.answer.aside":      "{amount} of it was paid from what you had set aside.",
	"web.transactions.answer.net.ahead":  "Net: {net} more came in than went out.",
	"web.transactions.answer.net.behind": "Net: {net} more went out than came in.",
	"web.transactions.answer.net.even":   "Spending and income balanced out.",
	"web.transactions.answer.alsoMoved":  "{moved} moved between your accounts (not counted as spending or income).",
	"web.transactions.also.rate":         "That leaves out amounts in {currencies}, which have no exchange rate.",
	"web.transactions.also.parts":        "Of split payments, only the matching parts are counted.",
}, Plurals: map[string]i18n.PluralForms{
	"web.transactions.found":         {One: "{count} transaction matches.", Other: "{count} transactions match."},
	"web.transactions.found-out":     {One: "You spent {spent} on it.", Other: "You spent {spent} on them."},
	"web.transactions.found-in":      {One: "{in} came in.", Other: "{in} came in."},
	"web.transactions.found-both":    {One: "{spent} went out and {in} came in.", Other: "{spent} went out and {in} came in."},
	"web.transactions.found-in-back": {One: "{in} came in and {back} came back.", Other: "{in} came in and {back} came back."},
	"web.transactions.found-back": {
		One:   "More came back than you spent, {back} in all.",
		Other: "More came back than you spent, {back} in all.",
	},
	"web.transactions.found-back-only": {One: "{back} came back.", Other: "{back} came back."},
	"web.transactions.answer.budget": {
		One:   "{count} transaction counts toward {name}, {spent} in all.",
		Other: "{count} transactions count toward {name}, {spent} in all.",
	},
	"web.transactions.answer.budget.noRate": {
		One:   "{count} transaction counts toward {name}.",
		Other: "{count} transactions count toward {name}.",
	},
	"web.transactions.answer.event": {
		One:   "{count} transaction belongs to {name}, {spent} in all.",
		Other: "{count} transactions belong to {name}, {spent} in all.",
	},
	"web.transactions.answer.event.back": {
		One:   "{count} transaction belongs to {name}. More came back than you spent, {back} in all.",
		Other: "{count} transactions belong to {name}. More came back than you spent, {back} in all.",
	},
	"web.transactions.answer.event.back-only": {
		One:   "{count} transaction belongs to {name}. {back} came back.",
		Other: "{count} transactions belong to {name}. {back} came back.",
	},
	"web.transactions.answer.event.noRate": {
		One:   "{count} transaction belongs to {name}.",
		Other: "{count} transactions belong to {name}.",
	},
	"web.transactions.also.left": {
		One:   "{count} more is listed but left out of your reports.",
		Other: "{count} more are listed but left out of your reports.",
	},
	"web.transactions.also.left.of": {
		One:   "{count} of them is listed but left out of your reports.",
		Other: "{count} of them are listed but left out of your reports.",
	},
	"web.transactions.also.left.all": {
		One:   "It is listed but left out of your reports.",
		Other: "They are listed but left out of your reports.",
	},
	"web.transactions.also.later": {
		One:   "{count} more is dated later and not counted yet.",
		Other: "{count} more are dated later and not counted yet.",
	},
	"web.transactions.also.later.of": {
		One:   "{count} of them is dated later and not counted yet.",
		Other: "{count} of them are dated later and not counted yet.",
	},
	"web.transactions.also.later.all": {
		One:   "It is dated later and not counted yet.",
		Other: "They are dated later and not counted yet.",
	},
	"web.transactions.also.uncounted": {
		One:   "{count} more is listed and not counted.",
		Other: "{count} more are listed and not counted.",
	},
	"web.transactions.also.uncounted.of": {
		One:   "{count} of them is listed and not counted.",
		Other: "{count} of them are listed and not counted.",
	},
	"web.transactions.also.uncounted.all": {
		One:   "It is listed and not counted.",
		Other: "They are listed and not counted.",
	},
}}
