package session

import (
	"context"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// closeTester stands for the player in ContainerCloseHandler.
type closeTester struct{ Controllable }

func (closeTester) MoveItemsToInventory() {}

type orderTest struct {
	t *testing.T
	w *world.World
	s *Session
}

func newOrderTest(t *testing.T) *orderTest {
	w := world.New()
	t.Cleanup(func() { _ = w.Close() })
	return &orderTest{t: t, w: w, s: &Session{br: world.DefaultBlockRegistry, packets: make(chan packet.Packet, 1000), closeBackground: make(chan struct{})}}
}

func (o *orderTest) do(f func(tx *world.Tx)) {
	o.t.Helper()
	if err := o.w.Do(f).Wait(context.Background()); err != nil {
		o.t.Fatal(err)
	}
}

func (o *orderTest) open(closed *int) (id byte) {
	o.t.Helper()
	o.do(func(tx *world.Tx) {
		if err := o.s.OpenVirtualContainer(tx, cube.Pos{0, 64, 0}, "menu", inventory.New(54, nil), func(*world.Tx) { *closed++ }, nil); err != nil {
			o.t.Error(err)
		}
		id = byte(o.s.openedWindowID.Load())
	})
	return id
}

// latency answers the menu's latency request.
func (o *orderTest) latency() {
	o.t.Helper()
	o.do(func(tx *world.Tx) {
		if o.s.virtualContainer == nil {
			o.t.Error("no menu")
			return
		}
		_ = (&virtualContainerLatencyHandler{}).Handle(&packet.NetworkStackLatency{Timestamp: o.s.virtualContainer.token * 1_000_000, NeedsResponse: true}, o.s, tx, nil)
	})
}

func (o *orderTest) report(id byte) {
	o.t.Helper()
	o.do(func(tx *world.Tx) {
		_ = (&ContainerCloseHandler{}).Handle(&packet.ContainerClose{WindowID: id}, o.s, tx, closeTester{})
	})
}

// sent counts the windows opened and closed since the last call.
func (o *orderTest) sent() (opens, closes []byte) {
	for {
		select {
		case p := <-o.s.packets:
			switch pk := p.(type) {
			case *packet.ContainerOpen:
				opens = append(opens, pk.WindowID)
			case *packet.ContainerClose:
				closes = append(closes, pk.WindowID)
			}
		default:
			return
		}
	}
}

// A menu after one the player used waits for the client to be done closing that, however long it takes,
// and is sent once, right then.
func TestMenuWaitsForSlowClose(t *testing.T) {
	o, closed := newOrderTest(t), 0
	old := o.open(&closed)
	o.latency()
	o.do(func(*world.Tx) { o.s.virtualContainer.used = true })
	next := o.open(&closed)
	o.latency()
	o.sent()
	time.Sleep(maxCloseWait + 700*time.Millisecond)
	if opens, _ := o.sent(); len(opens) != 0 {
		t.Fatal("sent while the client was still closing", opens)
	}
	o.report(0xff) // about the menu before: no reason to hurry
	if opens, _ := o.sent(); len(opens) != 0 {
		t.Fatal("sent on a 255", opens)
	}
	o.report(old)
	if opens, _ := o.sent(); len(opens) != 1 || opens[0] != next {
		t.Fatal("not sent on the report", opens)
	}
	o.do(func(*world.Tx) {
		if closed != 1 || o.s.virtualContainer == nil || !o.s.virtualContainer.ready {
			t.Error("the new menu is gone", closed)
		}
	})
}

// The report of the menu before that comes after the next was sent closes nothing, is not answered (the
// answer closed the new window on the client), and has the new one sent once more.
func TestLateCloseSendsMenuOnceMore(t *testing.T) {
	o, closed := newOrderTest(t), 0
	old := o.open(&closed)
	o.latency()
	next := o.open(&closed) // the old one was never used: not waited for long
	o.latency()
	time.Sleep(maxCloseWait + 300*time.Millisecond)
	if opens, _ := o.sent(); len(opens) != 2 || opens[1] != next {
		t.Fatal("not sent without a report", opens)
	}
	for range 3 { // a report twice changes nothing
		o.report(old)
		o.do(func(*world.Tx) {
			if closed != 1 || o.s.virtualContainer == nil {
				t.Error("the late report closed the new menu")
			}
		})
	}
	if _, closes := o.sent(); len(closes) > 2 {
		t.Fatal("answered", closes)
	}
	o.latency()
	if opens, _ := o.sent(); len(opens) != 1 || opens[0] != next {
		t.Fatal("not sent once more", opens)
	}
	// It was up after all and the client refuses the second.
	o.report(0xff)
	if opens, _ := o.sent(); len(opens) != 0 || o.s.virtualContainer == nil || !o.s.virtualContainer.ready {
		t.Fatal("sent a third time", opens)
	}
	o.report(next)
	if closed != 2 || o.s.virtualContainer != nil {
		t.Fatal("cannot be closed by the player", closed)
	}
}

// What waits for a window to be closed runs once: on the report, at once with none closing, and after a
// while without a report.
func TestWhenContainerClosed(t *testing.T) {
	o, closed, ran := newOrderTest(t), 0, 0
	run := func() {
		o.do(func(tx *world.Tx) { o.s.CloseContainer(tx); o.s.WhenContainerClosed(tx, func(*world.Tx) { ran++ }) })
	}
	run()
	if ran != 1 {
		t.Fatal("nothing was closing")
	}
	id := o.open(&closed)
	o.latency()
	o.do(func(*world.Tx) { o.s.virtualContainer.used = true })
	run()
	if ran != 1 {
		t.Fatal("ran before the report")
	}
	o.report(id)
	o.report(id)
	if ran != 2 {
		t.Fatal("on the report", ran)
	}
	o.open(&closed)
	o.latency()
	run()
	time.Sleep(maxCloseWait + 300*time.Millisecond)
	o.do(func(*world.Tx) {
		if ran != 3 || o.s.closingWindow.Load() != 0 {
			t.Error("without a report", ran)
		}
	})
}

// SyncVirtualContainer waits for the client's answer.
func TestSyncVirtualContainer(t *testing.T) {
	o, closed, ran := newOrderTest(t), 0, 0
	o.open(&closed)
	o.latency()
	o.do(func(tx *world.Tx) {
		o.s.SyncVirtualContainer(tx, func(*world.Tx) { ran++ })
		if ran != 0 {
			t.Error("ran before the answer")
		}
		_ = (&virtualContainerLatencyHandler{}).Handle(&packet.NetworkStackLatency{Timestamp: o.s.virtualContainer.syncToken * 1_000_000, NeedsResponse: true}, o.s, tx, nil)
		if ran != 1 || !o.s.virtualContainer.ready {
			t.Error("on the answer", ran)
		}
	})
}

// A menu rewritten for another screen reaches the client as one packet, and a press made on the screen
// before is refused however late it comes, also on a slot that says the same on both.
func TestRewriteVirtualContainer(t *testing.T) {
	o := newOrderTest(t)
	o.s.inv, o.s.ui, o.s.offHand = inventory.New(36, nil), inventory.New(54, nil), inventory.New(1, nil)
	window, buttons := inventory.New(54, nil), &buttonWindow{}
	before := item.NewStack(item.Paper{}, 1).WithCustomName("back")
	_ = window.SetItem(50, before)
	window.Handle(buttons)
	o.do(func(tx *world.Tx) {
		if err := o.s.OpenVirtualContainer(tx, cube.Pos{0, 64, 0}, "menu", window, nil, nil); err != nil {
			t.Fatal(err)
		}
	})
	o.latency()
	for len(o.s.packets) > 0 {
		<-o.s.packets
	}
	after := before.Grow(0)
	o.do(func(tx *world.Tx) {
		o.s.RewriteVirtualContainer(func() {
			for slot := range 20 {
				_ = window.SetItem(slot, item.NewStack(item.Apple{}, 1))
			}
			_ = window.SetItem(50, after)
		})
	})
	content, single := 0, 0
	for len(o.s.packets) > 0 {
		switch pk := (<-o.s.packets).(type) {
		case *packet.InventoryContent:
			content++
			if len(pk.Content) != 54 || pk.Content[50].StackNetworkID != item_id(after) {
				t.Error("content", len(pk.Content))
			}
		case *packet.InventorySlot:
			single++
		}
	}
	if content != 1 || single != 0 {
		t.Errorf("%d contents, %d single slots", content, single)
	}
	press := func(shown item.Stack) error {
		h := &ItemStackRequestHandler{changes: map[byte]map[byte]changeInfo{}, responseChanges: map[int32]map[*inventory.Inventory]map[byte]responseChange{}}
		swap := &protocol.SwapStackRequestAction{}
		swap.Source = protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerLevelEntity}, Slot: 50, StackNetworkID: item_id(shown)}
		swap.Destination = protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerHotBar}, Slot: 0}
		var err error
		o.do(func(tx *world.Tx) { err = h.handleSwap(swap, o.s, tx, boundHolder{inv: o.s.inv}) })
		return err
	}
	if err := press(before); err == nil || buttons.taken != 0 {
		t.Error("a press on the screen before", err, buttons.taken)
	}
	if _ = press(after); buttons.taken != 1 {
		t.Error("a press on the screen shown", buttons.taken)
	}
	// One slot written later goes alone again.
	o.do(func(*world.Tx) { _ = window.SetItem(3, after) })
	if n := len(o.s.packets); n == 0 {
		t.Error("a later slot was not sent")
	}
}
