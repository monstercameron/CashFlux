// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

func TestPipelineRendersNodesTonesAndConnectors(t *testing.T) {
	f := render.New(t)
	defer f.Cleanup()
	f.Render(Pipeline(PipelineProps{
		AriaLabel: "Sync path",
		TestID:    "pipe",
		Nodes: []PipelineNode{
			{Label: "This device", Value: "MacBook", Detail: "No changes waiting", Tone: PipelinePositive, TestID: "pipe-dev"},
			{Label: "Protection", Value: "Unlocked", Detail: "Encrypted", Tone: PipelineAccent, TestID: "pipe-enc"},
			{Label: "Server", Value: "budget.test", Detail: "Just now", Tone: PipelineWarn, TestID: "pipe-srv"},
		},
	}))
	root := uiNodeByTestID(f, "pipe")
	if root == nil || root.Attr("role") != "group" || root.Attr("aria-label") != "Sync path" {
		t.Fatal("Pipeline root is missing group label")
	}
	dev := uiNodeByTestID(f, "pipe-dev")
	if dev == nil || !containsClass(dev.Attr("class"), "pipeline-node-ok") {
		t.Fatal("Pipeline positive node missing ok class")
	}
	srv := uiNodeByTestID(f, "pipe-srv")
	if srv == nil || !containsClass(srv.Attr("class"), "pipeline-node-warn") {
		t.Fatal("Pipeline warn node missing warn class")
	}
	arrows := 0
	for _, s := range f.AllByTag("span") {
		if containsClass(s.Attr("class"), "pipeline-arrow") {
			arrows++
		}
	}
	if arrows != 2 {
		t.Fatalf("pipeline arrows = %d, want 2", arrows)
	}
	if !strings.Contains(root.Text(), "budget.test") {
		t.Fatalf("pipeline text %q missing server value", root.Text())
	}
}

func TestPipelineEmptyRendersNothing(t *testing.T) {
	f := render.New(t)
	defer f.Cleanup()
	f.Render(Pipeline(PipelineProps{TestID: "empty-pipe"}))
	if uiNodeByTestID(f, "empty-pipe") != nil {
		t.Fatal("empty Pipeline should render nothing")
	}
}
