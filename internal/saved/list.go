// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/workspace"
)

// ParkedPrefix is followed by the id of a workspace that is not open. There lies what it holds.
const ParkedPrefix = "cashflux:ws-data:"

// Origin returns the workspace that the dataset belongs to by its backup, or "" when the backup does not
// say. It is for a device whose list of workspaces is lost. The backup counts only when it was written
// together with the dataset, since the current app leaves the one of the workspace before in its place.
func Origin(dataset, backup string) string {
	var second Backup
	if dataset == "" || json.Unmarshal([]byte(backup), &second) != nil || second.Checkpoint != dataset {
		return ""
	}
	return second.Workspace
}

// Listed returns a new list of workspaces for a device whose own one is lost. open is the one that is
// open, and parked are the names under which the others lie. What the person called them is lost as well,
// so they get numbers.
func Listed(open string, parked []string) string {
	list := workspace.Registry{}.Add(open, "Default")
	for _, name := range slices.Sorted(slices.Values(parked)) {
		id := strings.TrimPrefix(name, ParkedPrefix)
		list = list.Add(id, "Recovered "+strconv.Itoa(len(list.Workspaces)))
	}
	raw, _ := json.Marshal(list)
	return string(raw)
}
