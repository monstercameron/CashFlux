// SPDX-License-Identifier: MIT

package app

import (
	"reflect"
	"testing"
)

func TestSupersededWorkspaceRecordKeys(t *testing.T) {
	keys := []string{
		"cashflux:dataset",
		"cashflux:dsrec:default:0001",
		"cashflux:dsrec:default:0002",
		"cashflux:dsrec:ws-personal:0001",
		"cashflux:dsrec:ws-other:0001",
		"cashflux:workspaces",
	}
	got := supersededWorkspaceRecordKeys(keys, "cashflux:dsrec:default:", "cashflux:dsrec:ws-personal:")
	want := []string{
		"cashflux:dsrec:default:0001",
		"cashflux:dsrec:default:0002",
		"cashflux:dsrec:ws-personal:0001",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("supersededWorkspaceRecordKeys() = %v, want %v", got, want)
	}
}
