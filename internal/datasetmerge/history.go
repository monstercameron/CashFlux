// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// entry returns an entry of the history of the source as the target gets it. It says what happened there, without the values,
// because an Undo in the target would bring back records as the source had them.
func (j *join) entry(n *node) (tree, error) {
	e, err := withoutValues(n.record)
	if err != nil {
		return nil, err
	}
	about, found := e.EntityID, false
	for i := range e.Changes {
		change := &e.Changes[i]
		now := j.nowInHistory(change.Table, change.ID)
		if change.ID == e.EntityID && !found {
			about, found = now, true
		}
		change.ID = now
	}
	if table := kernel.KindTable(e.EntityType); !found && table != "" && about != "" {
		about = j.nowInHistory(table, about)
	}
	e.EntityID = about
	if e.MemberID != "" {
		e.MemberID = j.now(kernel.Members.Table(), e.MemberID)
	}
	if table := kernel.KindTable(e.Cause); table != "" && e.CauseID != "" {
		e.CauseID = j.nowInHistory(table, e.CauseID)
	}
	for i, id := range e.Undoes {
		e.Undoes[i] = j.now(n.table, id)
	}
	e.ID = j.current(n)
	return as[tree](e)
}

// nowInHistory is now for something that the history tells about. A record that is gone can have an id that the target gives
// one of its own later, and a setting that does not come along is not that of the target. An Undo in the target looks at what
// happened to a record later, so neither may look like one of its own.
func (j *join) nowInHistory(table, id string) string {
	k := key{table, id}
	switch {
	case j.nodes[k] != nil:
		return j.now(table, id)
	case table == kernel.Values.Table():
		if name, ok := j.valueName(id); ok {
			return name
		}
		return id + gone
	case !isKind(table):
		return id + gone // the settings
	case strings.HasPrefix(id, "transfer-"), strings.HasPrefix(id, "loan-"), strings.HasPrefix(id, "workflow-"),
		strings.HasPrefix(id, "billmatch-"), strings.HasPrefix(id, reminderPrefix):
		return id + gone
	}
	return j.now(table, id)
}

func isKind(table string) bool {
	for _, k := range kinds {
		if k.table == table {
			return true
		}
	}
	return false
}

// older returns an entry of the target as withoutValues has it, to compare it with one of the source.
func older(entry tree) (tree, error) {
	e, err := withoutValues(entry)
	if err != nil {
		return nil, err
	}
	return as[tree](e)
}
