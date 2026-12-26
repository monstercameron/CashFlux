// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import "testing"

// Somebody types the start of a category and goes on with Tab, as on paper.
func TestAddUnderACategoryThatIsTyped(t *testing.T) {
	for _, c := range []struct{ name, typed, shows, says, saved string }{
		{name: "one fits", typed: "Clo", shows: "Clothes", saved: "clothes"},
		{name: "none fits", typed: "Vacation", shows: "Vacation", says: "Nothing here is called “Vacation”"},
		{name: "several fit", typed: "o", shows: "o", says: "Several fit “o”"},
		{name: "nothing is typed", shows: "", says: "This field is required."},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := examples()
			s := open(t, f, "/transactions?open=new")
			s.Fill("Amount", "12.50")
			s.Fill("Where", "Harbor Tailor")
			s.User.Press(s.Field("Category"), "ArrowDown")
			s.WaitFor("the categories", func() bool { return len(s.QueryAll(`[role="option"]`)) > 0 })
			s.User.Press(s.Field("Category"), "Escape")
			s.Flush()
			s.Fill("Category", c.typed)
			s.User.Tab()
			s.WaitFor("the field", func() bool { return s.Field("Category").Value() == c.shows })
			if c.says != "" && c.typed != "" {
				s.WaitFor("the reason", has(s, c.says))
			}
			press(t, s, "Add transaction")
			if c.says != "" {
				s.WaitFor("the reason", has(s, c.says))
				s.Flush()
				if len(told(f, &f.drafts)) > 0 {
					t.Fatal("it was saved")
				}
				return
			}
			s.WaitFor("the new one", func() bool { return len(told(f, &f.drafts)) == 1 })
			if d := told(f, &f.drafts)[0]; d.CategoryID != c.saved {
				t.Errorf("saved under %q, not %q", d.CategoryID, c.saved)
			}
		})
	}
}
