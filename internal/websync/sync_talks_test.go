// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func homeSays(id string) homeDo {
	return homeTalk("assistant.say", func(tx *kernel.Tx) error {
		c, _, err := kernel.Get(tx, kernel.Conversations, "talk")
		if err != nil {
			return err
		}
		c.ID, c.Title = "talk", "Food in March"
		c.Messages = append(c.Messages, domain.ChatMessage{ID: id, Role: "user", Text: "And " + id + "?", CreatedAt: tx.Now()})
		return kernel.Put(tx, kernel.Conversations, c)
	})
}

func homeRemovesTalk(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
	return homeTalk("assistant.remove", func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Conversations, "talk")
		return err
	})(ctx, h)
}

func homeMovesTile(to string) homeDo {
	return homeTalk("studio.move", func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Placements, domain.Placement{Surface: "dashboard", ID: "spent", SourceLibKey: to})
	})
}

func homeTalk(name string, plan func(*kernel.Tx) error) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		return h.Kernel.Do(ctx, kernel.Command{Name: name, Needs: kernel.Automatic, Plan: plan})
	}
}

func (r *homeRun) talk(dev int) string {
	var out []string
	for _, c := range r.devs[dev].data().Conversations {
		for _, m := range c.Messages {
			out = append(out, m.ID)
		}
	}
	return strings.Join(out, " ")
}

func (r *homeRun) differs(devs ...int) {
	for _, i := range devs {
		r.must(i, "changes who was paid", homeEdit("both", func(d *transactions.Draft) { d.Payee = fmt.Sprintf("Shop %d", i) }))
	}
}

// A conversation with the assistant went on on several devices before they synced. Every message stays and nobody is asked,
// also when one of them removed the conversation meanwhile.
func TestATalkThatWentOnOnSeveralDevices(t *testing.T) {
	for _, order := range homeOrders {
		for _, removed := range []bool{false, true} {
			homeStory(t, fmt.Sprintf("%v removed %v", order, removed), max(2, len(order)), func(r *homeRun) {
				r.must(0, "asks", homeSays("m1"))
				r.meet()
				want := []string{"m1"}
				for i := range r.devs {
					if i == 0 && removed {
						r.must(i, "removes the conversation", homeRemovesTalk)
						continue
					}
					id := fmt.Sprintf("n%d", i)
					r.must(i, "asks", homeSays(id))
					want = append(want, id)
				}
				if r.meet(order...) {
					r.t.Error("somebody had to choose")
				}
				for i := range r.devs {
					if got := r.talk(i); got != strings.Join(want, " ") {
						r.t.Errorf("device %c has %q, want %q", 'a'+i, got, want)
					}
				}
			})
		}
	}
}

// Something else has to be decided. Combine both keeps every message; when one copy is kept whole, the conversation that is
// not all there afterwards is named. A tile that both moved is named each time.
func TestAChoiceNamesTheTalkAndTheTile(t *testing.T) {
	for _, how := range []settings.Resolution{settings.ResolveCombine, settings.ResolveHere, settings.ResolveServer} {
		homeStory(t, string(how), 2, func(r *homeRun) {
			r.choose = func() settings.Resolution { return how }
			r.must(0, "asks", homeSays("m1"))
			r.must(0, "buys", homeBuy("both", "chk", "USD", "c7", 12_00, r.first))
			r.must(0, "puts a tile", homeMovesTile("left"))
			r.meet()
			r.differs(0, 1)
			for i := range r.devs {
				r.must(i, "asks", homeSays(fmt.Sprintf("n%d", i)))
				r.must(i, "moves the tile", homeMovesTile(fmt.Sprint("to ", i)))
			}
			if !r.meet(0, 1) {
				r.t.Error("nobody was asked")
			}
			want, named := map[settings.Resolution]string{settings.ResolveCombine: "m1 n0 n1", settings.ResolveHere: "m1 n1", settings.ResolveServer: "m1 n0"}[how], how != settings.ResolveCombine
			told := strings.Join(r.drops, "\n")
			if got := r.talk(0); got != want || r.talk(1) != want {
				r.t.Errorf("the devices have %q and %q, want %q", got, r.talk(1), want)
			}
			if strings.Contains(told, "{Kind:conversation Name:Food in March") != named {
				r.t.Errorf("the conversation is named: %v, want %v: %s", !named, named, told)
			}
			if !strings.Contains(told, "{Kind:layout") {
				r.t.Errorf("the tile is not named: %s", told)
			}
		})
	}
}

// When nothing of it is lost, nothing is named: the other device only has not got it yet, or removed it here itself.
func TestATalkOfOneDeviceIsNotNamed(t *testing.T) {
	for _, how := range []settings.Resolution{settings.ResolveHere, settings.ResolveServer} {
		homeStory(t, string(how), 2, func(r *homeRun) {
			r.choose = func() settings.Resolution { return how }
			r.must(0, "asks", homeSays("m1"))
			r.must(0, "buys", homeBuy("both", "chk", "USD", "c7", 12_00, r.first))
			r.meet()
			r.differs(0, 1)
			if how == settings.ResolveHere {
				r.must(1, "removes the conversation", homeRemovesTalk)
			} else {
				r.must(0, "asks", homeSays("n0"))
			}
			r.meet(0, 1)
			if told := strings.Join(r.drops, "\n"); strings.Contains(told, "Kind:conversation") || strings.Contains(told, "Kind:layout") {
				r.t.Errorf("told %s", told)
			}
		})
	}
}

// The devices that did not choose hear of the conversation too: the one whose copy went, and a third one that had it
// already. What only was removed on another device is not named, for nobody chose anything.
func TestTheOthersHearWhichTalkWentByAChoice(t *testing.T) {
	for _, chosen := range []bool{true, false} {
		homeStory(t, fmt.Sprint("chosen ", chosen), 3, func(r *homeRun) {
			r.choose = func() settings.Resolution { return settings.ResolveHere }
			r.must(0, "asks", homeSays("m1"))
			r.must(0, "buys", homeBuy("both", "chk", "USD", "c7", 12_00, r.first))
			r.meet()
			if chosen {
				r.differs(0, 1)
				r.must(0, "asks", homeSays("n0"))
				r.must(1, "asks", homeSays("n1"))
			} else {
				r.must(1, "removes the conversation", homeRemovesTalk)
			}
			if asked := r.meet(0, 2, 1); asked != chosen {
				r.t.Errorf("somebody was asked: %v, want %v", asked, chosen)
			}
			for _, i := range []int{0, 2} {
				st, err := r.devs[i].syncer.SyncStatus(r.ctx)
				r.devs[i].must("status", err)
				if named := strings.Contains(fmt.Sprintf("%+v", st.ReplacedNames), "{Kind:conversation Name:Food in March"); named != chosen {
					r.t.Errorf("device %c hears of the conversation: %v, want %v: %+v", 'a'+i, named, chosen, st.ReplacedNames)
				}
			}
		})
	}
}

// A copy says what went by the choice that made it. So the others hear of a tile that is elsewhere now, and nobody hears
// that a choice took what the person who chose had removed or moved before.
func TestTheOthersHearOnlyWhatWentByTheChoice(t *testing.T) {
	cases := []struct {
		name         string
		how          settings.Resolution
		do           func(*homeRun)
		talk, layout bool
	}{
		{"both moved the tile", settings.ResolveHere, func(r *homeRun) {
			r.must(0, "moves the tile", homeMovesTile("right"))
			r.must(1, "moves the tile", homeMovesTile("top"))
		}, false, true},
		{"both moved the tile and combine", settings.ResolveCombine, func(r *homeRun) {
			r.must(0, "moves the tile", homeMovesTile("right"))
			r.must(1, "moves the tile", homeMovesTile("top"))
		}, false, true},
		{"only the others moved it", settings.ResolveHere, func(r *homeRun) {
			r.must(0, "moves the tile", homeMovesTile("right"))
		}, false, true},
		{"only who chose moved it", settings.ResolveHere, func(r *homeRun) {
			r.must(1, "moves the tile", homeMovesTile("top"))
		}, false, false},
		{"removed before the choice", settings.ResolveHere, func(r *homeRun) {
			r.must(1, "removes the conversation", homeRemovesTalk)
		}, false, false},
		{"removed while it went on", settings.ResolveHere, func(r *homeRun) {
			r.must(0, "asks", homeSays("n0"))
			r.must(1, "removes the conversation", homeRemovesTalk)
		}, true, false},
	}
	for _, c := range cases {
		homeStory(t, c.name, 3, func(r *homeRun) {
			r.choose = func() settings.Resolution { return c.how }
			r.must(0, "asks", homeSays("m1"))
			r.must(0, "buys", homeBuy("both", "chk", "USD", "c7", 12_00, r.first))
			r.must(0, "puts a tile", homeMovesTile("left"))
			r.meet()
			r.differs(0, 1)
			c.do(r)
			if !r.meet(0, 2, 1) {
				r.t.Error("nobody was asked")
			}
			for _, i := range []int{0, 2} {
				st, err := r.devs[i].syncer.SyncStatus(r.ctx)
				r.devs[i].must("status", err)
				told := fmt.Sprintf("%+v", st.ReplacedNames)
				if got := strings.Contains(told, "{Kind:conversation Name:Food in March"); got != c.talk {
					r.t.Errorf("device %c hears of the conversation: %v, want %v: %s", 'a'+i, got, c.talk, told)
				}
				if got := strings.Contains(told, "{Kind:layout"); got != c.layout {
					r.t.Errorf("device %c hears of the tile: %v, want %v: %s", 'a'+i, got, c.layout, told)
				}
			}
		})
	}
}
