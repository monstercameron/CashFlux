// SPDX-License-Identifier: MIT

package ui

import (
	"strconv"
	"strings"
)

// PickerOption describes one selectable Picker or MultiPicker option.
type PickerOption struct {
	// Value is the stable machine-readable choice.
	Value string
	// Label is the visible and accessible option name.
	Label string
	// Secondary is supporting text such as a category path.
	Secondary string
	// Depth indents a hierarchical option.
	Depth int
	// Disabled prevents selection and keyboard activation.
	Disabled bool
	// Create marks an option-shaped sentinel. Picker renders its create row from OnCreate instead.
	Create bool
	// Group is the heading of the section the option belongs to. Consecutive
	// options with the same Group are listed under one heading; an empty Group
	// has no heading.
	Group string
}

// PickerSection is a run of consecutive options, [Start, End), sharing a Group.
type PickerSection struct {
	Group      string
	Start, End int
}

// PickerSections splits options into runs of the same Group, in order. Filtered
// lists keep only the sections that still have options, so a heading never
// shows without anything under it.
func PickerSections(options []PickerOption) []PickerSection {
	var sections []PickerSection
	for index, option := range options {
		if n := len(sections); n > 0 && sections[n-1].Group == option.Group {
			sections[n-1].End = index + 1
			continue
		}
		sections = append(sections, PickerSection{Group: option.Group, Start: index, End: index + 1})
	}
	return sections
}

// pickerClearValue stands in for "no value" inside a picker, because an option
// with an empty Value is treated as a placeholder and never listed. Picker maps
// it back to "" before calling OnCommit.
const pickerClearValue = "\x00picker-clear"

// WithClearOption returns options led by a choice labelled label that commits
// an empty value, such as "All accounts" or "No account". An empty label adds
// nothing. The clear choice has no group, so it sits above every heading.
func WithClearOption(options []PickerOption, label string) []PickerOption {
	if label == "" {
		return options
	}
	return append([]PickerOption{{Value: pickerClearValue, Label: label}}, options...)
}

// PickerCommitValue maps an option value to the value Picker commits.
func PickerCommitValue(value string) string {
	if value == pickerClearValue {
		return ""
	}
	return value
}

// FilterPickerOptions returns non-placeholder options matching query. Disabled
// options remain visible but PickerNextIndex skips them during navigation.
func FilterPickerOptions(options []PickerOption, query string) []PickerOption {
	query = strings.TrimSpace(strings.ToLower(query))
	filtered := make([]PickerOption, 0, len(options))
	for _, option := range options {
		if option.Value == "" || option.Create {
			continue
		}
		if query == "" || strings.Contains(strings.ToLower(option.Label), query) || strings.Contains(strings.ToLower(option.Secondary), query) {
			filtered = append(filtered, option)
		}
	}
	return filtered
}

// PickerNextIndex returns the next enabled option index after current, wrapping
// at either end. It returns -1 when there are no enabled options.
func PickerNextIndex(options []PickerOption, current, delta int) int {
	if len(options) == 0 || delta == 0 {
		return -1
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	index := current
	for range len(options) {
		index += step
		if index < 0 {
			index = len(options) - 1
		} else if index >= len(options) {
			index = 0
		}
		if !options[index].Disabled {
			return index
		}
	}
	return -1
}

// PickerActiveIndex chooses the first enabled option, or -1 when none exist.
func PickerActiveIndex(options []PickerOption) int {
	for index, option := range options {
		if !option.Disabled {
			return index
		}
	}
	return -1
}

// PickerSelectedIndex is the index to highlight when a picker opens: the
// selected option when it is listed and enabled, otherwise the first enabled
// option. An empty selection matches a clear choice.
func PickerSelectedIndex(options []PickerOption, selected string) int {
	for index, option := range options {
		if !option.Disabled && PickerCommitValue(option.Value) == selected && (selected != "" || option.Value == pickerClearValue) {
			return index
		}
	}
	return PickerActiveIndex(options)
}

// PickerOptionID returns the stable DOM id for an option at index.
func PickerOptionID(id string, index int) string {
	return id + "-option-" + strconv.Itoa(index)
}
