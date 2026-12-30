// SPDX-License-Identifier: MIT

package design

import "testing"

// fakeNode is an element with its name, the control around it and, for a label, what it stands for.
type fakeNode struct {
	name            string
	around, control *fakeNode
}

func (n *fakeNode) Get(name string) *fakeNode {
	if name == "control" {
		return n.control
	}
	return nil
}

func (n *fakeNode) Call(name string, _ ...any) *fakeNode {
	if name == "closest" {
		return n.around
	}
	return nil
}

func (n *fakeNode) Truthy() bool   { return n != nil }
func (n *fakeNode) Bool() bool     { return n != nil }
func (n *fakeNode) Int() int       { return 0 }
func (n *fakeNode) Float() float64 { return 0 }
func (n *fakeNode) String() string { return n.name }

func TestTheWordsBesideAControlStandForIt(t *testing.T) {
	radio := &fakeNode{name: "radio"}
	radio.around = radio
	label := &fakeNode{name: "label", control: radio}
	button := &fakeNode{name: "button"}
	empty := &fakeNode{name: "label without a control"}
	for name, c := range map[string]struct{ pressed, want *fakeNode }{
		"the words of a radio button": {&fakeNode{name: "words", around: label}, radio},
		"the radio button itself":     {radio, radio},
		"the picture in a button":     {&fakeNode{name: "picture", around: button}, button},
		"a label for nothing":         {&fakeNode{name: "words", around: empty}, empty},
	} {
		if got := controlAt(c.pressed); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	plain := &fakeNode{name: "plain text"}
	if got := controlAt(plain); got != plain {
		t.Errorf("text in no control: %s", got)
	}
}
