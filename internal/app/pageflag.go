// SPDX-License-Identifier: MIT

package app

// pageFlag caches a yes/no fact about the loaded page that cannot change until
// the next page load, such as whether the server marked it as the hosted app.
// A probe that cannot answer yet (no document) is asked again next time.
type pageFlag struct {
	known bool
	value bool
}

// get returns the cached answer, running probe until it reports ok.
func (f *pageFlag) get(probe func() (value, ok bool)) bool {
	if !f.known {
		value, ok := probe()
		if !ok {
			return value
		}
		f.known, f.value = true, value
	}
	return f.value
}
