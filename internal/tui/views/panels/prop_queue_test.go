package panels

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// queueIDs lists the ids of items in queue order.
func queueIDs(items []api.InboxItem) []string {
	var out []string
	for _, it := range PendingItems(items) {
		out = append(out, it.ID)
	}
	return out
}

// Feature: bellu-code-tui, Property 68: Queue reorder and cancel keep the other items
// **Validates: Requirements 21.55, 21.56**
func TestPropQueueReorderAndCancel(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, QueueRows).Draw(rt, "items")
		core := inbox(n) // the Core's copy of the queue
		q := NewQueueManage("s1", plain)
		q.Drain()
		q.Update(Loaded{Panel: KindQueue, SessionID: "s1", Req: "list", Data: core})
		if got := q.Items(); !slices.Equal(got, queueIDs(core)) {
			rt.Fatalf("items %v, want %v", got, queueIDs(core))
		}
		for step := 0; step < rapid.IntRange(1, 12).Draw(rt, "steps"); step++ {
			before := q.Items()
			if len(before) == 0 {
				return
			}
			at := rapid.IntRange(0, len(before)-1).Draw(rt, "item")
			// put the cursor on the chosen item
			q.Key(ck("home"))
			for i := 0; i < at; i++ {
				q.Key(ck("down"))
			}
			switch rapid.IntRange(0, 2).Draw(rt, "op") {
			case 0, 1:
				up := rapid.Bool().Draw(rt, "up")
				key, nb := "alt+down", at+1
				if up {
					key, nb = "alt+up", at-1
				}
				q.Key(ck(key))
				effs := q.Drain().Effects
				if nb < 0 || nb >= len(before) {
					if len(effs) != 0 || !slices.Equal(q.Items(), before) {
						rt.Fatalf("move %s at the end of %v: effects %+v items %v", key, before, effs, q.Items())
					}
					continue
				}
				dir := "down"
				if up {
					dir = "up"
				}
				if len(effs) != 1 || effs[0].Kind != EffQueueMove || effs[0].Args["item_id"] != before[at] || effs[0].Args["dir"] != dir {
					rt.Fatalf("move %s of %s: effects %+v", key, before[at], effs)
				}
				// The Core swaps the sequence numbers of the neighbours.
				var a, b int
				for i := range core {
					switch core[i].ID {
					case before[at]:
						a = i
					case before[nb]:
						b = i
					}
				}
				core[a].Seq, core[b].Seq = core[b].Seq, core[a].Seq
				q.Update(QueueResult{SessionID: "s1", ItemID: before[at], Op: QueueOpMove, Items: core, HasItems: true})
				want := slices.Clone(before)
				want[at], want[nb] = want[nb], want[at]
				if got := q.Items(); !slices.Equal(got, want) {
					rt.Fatalf("move %s of %d in %v: got %v, want %v", key, at, before, got, want)
				}
			case 2:
				q.Key(ck("x"))
				if !q.Confirming() {
					rt.Fatal("cancel asked no confirmation")
				}
				q.Key(ck("y"))
				effs := q.Drain().Effects
				if len(effs) != 1 || effs[0].Kind != EffQueueCancel || effs[0].Args["item_id"] != before[at] {
					rt.Fatalf("cancel of %s: effects %+v", before[at], effs)
				}
				q.Update(QueueResult{SessionID: "s1", ItemID: before[at], Op: QueueOpCancel})
				want := slices.Delete(slices.Clone(before), at, at+1)
				if got := q.Items(); !slices.Equal(got, want) {
					rt.Fatalf("cancel %d of %v: got %v, want %v", at, before, got, want)
				}
				for i := range core {
					if core[i].ID == before[at] {
						core = slices.Delete(core, i, i+1)
						break
					}
				}
			}
		}
	})
}
