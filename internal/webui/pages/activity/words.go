// SPDX-License-Identifier: MIT

package activity

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// subject names what a change was about: "Groceries", or "Costco and 11 more". A setting has no
// name, so there it is what happened.
func subject(ctx context.Context, change activity.Change) string {
	switch {
	case change.Name == "":
		return happened(ctx, change)
	case change.Records > 1:
		return i18n.T(ctx, "web.activity.and", i18n.Str("name", change.Name), i18n.Str("count", design.Decimal(int64(change.Records-1), 0)))
	}
	return change.Name
}

// what says what was done to what: "Event added: Wedding". Earlier versions wrote a sentence of
// their own.
func what(ctx context.Context, change activity.Change) string {
	if change.Name == "" || change.State == activity.EarlierVersion {
		return subject(ctx, change)
	}
	return i18n.T(ctx, "web.activity.what", i18n.Str("what", happened(ctx, change)), i18n.Str("name", subject(ctx, change)))
}

// happened says what was done, in the words of the button that did it when there are some: "Money
// moved" says more than "Budgets changed".
func happened(ctx context.Context, change activity.Change) string {
	switch {
	case change.State == activity.EarlierVersion:
		return i18n.T(ctx, "web.activity.earlier")
	case change.Action == activity.Undid || change.Action == activity.PutBack:
		return i18n.T(ctx, "web.activity.did."+string(change.Action))
	}
	if own := "web.activity.did." + change.Command; Copy.Messages[own] != "" {
		return i18n.T(ctx, own)
	}
	return ofKind(ctx, change.Action, change.Kind, change.Records)
}

// ofKind is "Transaction added" or "Transactions added".
func ofKind(ctx context.Context, action activity.Action, kind activity.Kind, records int) string {
	return i18n.Plural(ctx, "web.activity."+string(action)+"."+string(kind), float64(records))
}

// who says who or what made a change, or nothing when that is not known.
func who(ctx context.Context, change activity.Change) string {
	source := change.Source
	if source == activity.ByImport && change.Kind == activity.File {
		source = activity.ByHand // the title says that already: "File imported"
	}
	switch source {
	case activity.ByRule, activity.ByWorkflow, activity.ByItself:
		return i18n.T(ctx, "web.activity.by."+string(change.Source))
	case activity.ByAssistant, activity.ByImport:
		return byWhom(ctx, "web.activity.by."+string(change.Source), change.By)
	}
	if change.By == (activity.Person{}) {
		return ""
	}
	return byWhom(ctx, "web.activity.by", change.By)
}

// byWhom puts a person into a message. "You" and nobody have messages of their own, because the
// words around them change too.
func byWhom(ctx context.Context, key string, person activity.Person) string {
	return i18n.T(ctx, personal(key, person), i18n.Str("name", person.Name))
}

func personal(key string, person activity.Person) string {
	switch {
	case person.You:
		return key + ".you"
	case person.Name == "":
		return key + ".nobody"
	}
	return key
}

// fieldEvent is the event a payment belongs to: activity.FieldEvent, as soon as the kernel has it (#786).
const fieldEvent activity.FieldKey = "event"

// fieldLine is one detail in a list: "Amount: $600.00, was $550.00", and how many more there are.
// What was added has no value before it, and what was removed none after it.
func fieldLine(ctx context.Context, field activity.Field, action activity.Action, more int) string {
	name, now, before := i18n.Str("field", fieldName(ctx, field.Key)), i18n.Str("value", valueText(ctx, field.Key, field.Now)), i18n.Str("before", valueText(ctx, field.Key, field.Before))
	switch {
	case action == activity.Added, field.Key == fieldEvent && field.Before == nil:
		return i18n.T(ctx, "web.activity.set", name, now)
	case action == activity.Removed:
		return i18n.T(ctx, "web.activity.set", name, i18n.Str("value", valueText(ctx, field.Key, field.Before)))
	case field.Before == nil && more > 0:
		return i18n.T(ctx, "web.activity.setMore", name, now, design.Count("count", more))
	case field.Before == nil:
		return i18n.T(ctx, "web.activity.set", name, now)
	case more > 0:
		return i18n.T(ctx, "web.activity.wasMore", name, now, before, design.Count("count", more))
	}
	return i18n.T(ctx, "web.activity.was", name, now, before)
}

// briefField is the most telling detail of a change behind what happened. The amount or the day of
// something that was added or removed needs no name there; "Yes" does. The name of the record is in the
// title already, so the next detail says more, and when there is none, nothing is said twice.
func briefField(ctx context.Context, change activity.Change) string {
	if change.Action != activity.Added && change.Action != activity.Removed {
		field := change.Fields[0]
		if into := field.Before == nil; field.Key == fieldEvent && change.FieldCount == 1 && into != (field.Now == nil) {
			// "Added to an event" and "Taken out of an event" say the rest.
			if into {
				return valueText(ctx, field.Key, field.Now)
			}
			return valueText(ctx, field.Key, field.Before)
		}
		return fieldLine(ctx, field, change.Action, change.FieldCount-1)
	}
	for _, field := range change.Fields {
		value := field.Now
		if change.Action == activity.Removed {
			value = field.Before
		}
		if value == change.Name {
			continue
		}
		if _, answer := value.(bool); answer {
			return fieldLine(ctx, field, change.Action, 0)
		}
		return valueText(ctx, field.Key, value)
	}
	return ""
}

func fieldName(ctx context.Context, key activity.FieldKey) string {
	return i18n.T(ctx, "web.activity.field."+string(key))
}

// wordy are the details that hold a word of the kernel, such as "monthly".
var wordy = map[activity.FieldKey]bool{activity.FieldPeriod: true, activity.FieldRepeats: true, activity.FieldPriority: true, activity.FieldRole: true}

func valueText(ctx context.Context, key activity.FieldKey, value any) string {
	switch v := value.(type) {
	case string:
		if word := "web.activity.value." + v; wordy[key] && Copy.Messages[word] != "" {
			return i18n.T(ctx, word)
		}
	case money.Rate:
		if key == activity.FieldExchange {
			return design.ExchangeText(v)
		}
	}
	return design.ValueText(ctx, value)
}

// fieldList lists details in full. write puts a value and the one before it together.
func fieldList(ctx context.Context, fields []activity.Field, write func(now, before string) string) h.Node {
	items := make([]widgets.Description, len(fields))
	for i, field := range fields {
		text := write(valueText(ctx, field.Key, field.Now), valueText(ctx, field.Key, field.Before))
		items[i] = widgets.Description{Term: kit.Lit(fieldName(ctx, field.Key)), Value: kit.Lit(text)}
	}
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
}
