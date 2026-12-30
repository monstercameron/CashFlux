// SPDX-License-Identifier: MIT

package design

// node is what the browser hands out for an element or an event.
type node[N any] interface {
	Get(name string) N
	Call(name string, args ...any) N
	Truthy() bool
	Bool() bool
	Int() int
	Float() float64
	String() string
}

// controlAt is the control that a press on found is for, or found itself when it is in none. The words beside a check
// box or a radio button stand for it: the browser follows a press on them with one on the control, at the same place
// and with the same count, and that one is no second press.
func controlAt[N node[N]](found N) N {
	control := found.Call("closest", "button, a, label, input, select, textarea, summary, [role]")
	if !control.Truthy() {
		return found
	}
	if labelled := control.Get("control"); labelled.Truthy() {
		return labelled
	}
	return control
}
