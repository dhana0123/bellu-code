package panels

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
)

func inbox(n int) []api.InboxItem {
	var out []api.InboxItem
	for i := 1; i <= n; i++ {
		d := "queue"
		if i%2 == 0 {
			d = "steer"
		}
		out = append(out, api.InboxItem{ID: fmt.Sprintf("i%d", i), SessionID: "s1", Seq: int64(i), Kind: "prompt",
			Delivery: d, Status: "pending", Text: fmt.Sprintf("prompt %d\nsecond line", i)})
	}
	return out
}

func loadedQueue(t *testing.T, items []api.InboxItem) *QueueManage {
	t.Helper()
	q := NewQueueManage("s1", plain)
	effs := q.Drain().Effects
	if len(effs) != 1 || effs[0].Kind != EffLoad || effs[0].Args["panel"] != string(KindQueue) {
		t.Fatalf("load effect %+v", effs)
	}
	q.Update(Loaded{Panel: KindQueue, SessionID: "s1", Req: "list", Data: items})
	return q
}

func TestQueueShowsPositionFirstLineAndDelivery(t *testing.T) {
	q := loadedQueue(t, inbox(3))
	want := []string{" 1. prompt 1  [queue]", " 2. prompt 2  [steer]", " 3. prompt 3  [queue]"}
	if got := q.Rows(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("rows %q", got)
	}
	items := append(inbox(2), api.InboxItem{ID: "done", Kind: "prompt", Status: "delivered", Seq: 0, Text: "gone"})
	if got := loadedQueue(t, items).Items(); strings.Join(got, ",") != "i1,i2" {
		t.Fatalf("only pending items are listed: %v", got)
	}
}

func TestQueueCapsAtTwentyRowsWithAMoreRow(t *testing.T) {
	q := loadedQueue(t, inbox(25))
	rows := q.Rows()
	if len(rows) != 21 || rows[20] != "    +5 more" || !strings.HasPrefix(rows[19], "20. prompt 20") {
		t.Fatalf("%d rows, last %q", len(rows), rows[len(rows)-1])
	}
	// The +N more row has no item: the keys do nothing there.
	q.Key(ck("end"))
	q.Key(ck("x"))
	q.Key(ck("alt+up"))
	if q.Confirming() || len(q.Drain().Effects) != 0 {
		t.Fatal("keys acted on the +N more row")
	}
}

func TestQueueMoveSendsOneRequestAndNoneAtTheEnds(t *testing.T) {
	q := loadedQueue(t, inbox(3))
	q.Key(ck("alt+up")) // first position
	if effs := q.Drain().Effects; len(effs) != 0 {
		t.Fatalf("request at the first position: %+v", effs)
	}
	q.Key(ck("down"))
	q.Key(ck("alt+up"))
	effs := q.Drain().Effects
	if len(effs) != 1 || effs[0].Kind != EffQueueMove || effs[0].Args["item_id"] != "i2" || effs[0].Args["dir"] != "up" || effs[0].Args["session_id"] != "s1" {
		t.Fatalf("move up: %+v", effs)
	}
	q.Key(ck("alt+down")) // a request is out: no second one
	if len(q.Drain().Effects) != 0 {
		t.Fatal("second request while one is out")
	}
	// The Core confirms with the list as it now is: i2 and i1 swapped.
	swapped := inbox(3)
	swapped[0].Seq, swapped[1].Seq = 2, 1
	q.Update(QueueResult{SessionID: "s1", ItemID: "i2", Op: QueueOpMove, Items: swapped, HasItems: true})
	if got := strings.Join(q.Items(), ","); got != "i2,i1,i3" {
		t.Fatalf("items %s", got)
	}
	if q.cursor != 0 {
		t.Fatalf("cursor %d does not follow the moved item", q.cursor)
	}
	q.Key(ck("end"))
	q.Key(ck("alt+down")) // last position
	if len(q.Drain().Effects) != 0 {
		t.Fatal("request at the last position")
	}
}

func TestQueueCancelNeedsConfirmationAndRemovesTheRowAfterTheCore(t *testing.T) {
	q := loadedQueue(t, inbox(3))
	q.Key(ck("down"))
	q.Key(ck("x"))
	if !q.Confirming() || !strings.Contains(screenOf(q, 70, 8), "Cancel this queued prompt?") {
		t.Fatal("no confirmation")
	}
	q.Key(ck("n")) // any other key keeps the item
	if q.Confirming() || len(q.Drain().Effects) != 0 || len(q.Items()) != 3 {
		t.Fatal("declined cancel changed something")
	}
	q.Key(ck("x"))
	q.Key(ck("y"))
	effs := q.Drain().Effects
	if len(effs) != 1 || effs[0].Kind != EffQueueCancel || effs[0].Args["item_id"] != "i2" {
		t.Fatalf("cancel: %+v", effs)
	}
	if len(q.Items()) != 3 {
		t.Fatal("the row left before the Core confirmed")
	}
	q.Update(QueueResult{SessionID: "s1", ItemID: "i2", Op: QueueOpCancel})
	if got := strings.Join(q.Items(), ","); got != "i1,i3" || len(q.Rows()) != 2 {
		t.Fatalf("items %s rows %q", got, q.Rows())
	}
}

func TestQueueFailureKeepsTheListAndShowsTheError(t *testing.T) {
	q := loadedQueue(t, inbox(2))
	q.Key(ck("down"))
	q.Key(ck("alt+up"))
	q.Drain()
	q.Update(QueueResult{SessionID: "s1", ItemID: "i2", Op: QueueOpMove, Err: "inbox is locked"})
	if got := strings.Join(q.Items(), ","); got != "i1,i2" || !strings.Contains(screenOf(q, 70, 8), "inbox is locked") {
		t.Fatalf("items %s\n%s", got, screenOf(q, 70, 8))
	}
	// The request may be sent again after a failure.
	q.Key(ck("alt+up"))
	if len(q.Drain().Effects) != 1 {
		t.Fatal("blocked after a failure")
	}
}

func TestQueueRefreshesWhenTheItemWasAlreadySent(t *testing.T) {
	q := loadedQueue(t, inbox(2))
	q.Key(ck("x"))
	q.Key(ck("y"))
	q.Drain()
	// The Core answered 409 and the list read after it has only i2.
	q.Update(QueueResult{SessionID: "s1", ItemID: "i1", Op: QueueOpCancel, Sent: true, Err: "item already sent",
		Items: inbox(2)[1:], HasItems: true})
	if got := strings.Join(q.Items(), ","); got != "i2" {
		t.Fatalf("items %s", got)
	}
	// When that read failed, the panel asks for a reload itself.
	q.Update(QueueResult{SessionID: "s1", ItemID: "i2", Op: QueueOpMove, Sent: true, Err: "item already sent"})
	effs := q.Drain().Effects
	if len(effs) != 1 || effs[0].Kind != EffLoad {
		t.Fatalf("no reload: %+v", effs)
	}
}

func TestQueueIgnoresResultsOfOtherSessions(t *testing.T) {
	q := loadedQueue(t, inbox(2))
	q.Update(QueueResult{SessionID: "other", ItemID: "i1", Op: QueueOpCancel})
	if len(q.Items()) != 2 {
		t.Fatal("foreign result applied")
	}
}
