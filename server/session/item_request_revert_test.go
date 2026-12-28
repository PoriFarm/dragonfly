package session

import (
	"log/slog"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// dropHolder counts what left the player onto the ground.
type dropHolder struct {
	boundHolder
	dropped       *int
	cancel, panic bool
}

func (d dropHolder) Drop(s item.Stack) int {
	if d.panic {
		panic("broken drop")
	}
	if d.cancel {
		return 0
	}
	*d.dropped += s.Count()
	return s.Count()
}

type revertTest struct {
	*orderTest
	h       *ItemStackRequestHandler
	dropped int
}

func newRevertTest(t *testing.T) *revertTest {
	o := newOrderTest(t)
	o.s.inv, o.s.ui, o.s.offHand = inventory.New(36, nil), inventory.New(54, nil), inventory.New(1, nil)
	o.s.conf.Log = slog.New(slog.DiscardHandler)
	return &revertTest{orderTest: o, h: &ItemStackRequestHandler{changes: map[byte]map[byte]changeInfo{}, responseChanges: map[int32]map[*inventory.Inventory]map[byte]responseChange{}}}
}

func slotAt(container, slot byte, inv *inventory.Inventory) protocol.StackRequestSlotInfo {
	it, _ := inv.Item(int(slot))
	id := int32(0)
	if !it.Empty() {
		id = item_id(it)
	}
	return protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: container}, Slot: slot, StackNetworkID: id}
}

func moveAction(from, to protocol.StackRequestSlotInfo, n byte) protocol.StackRequestAction {
	a := &protocol.PlaceStackRequestAction{}
	a.Source, a.Destination, a.Count = from, to, n
	return a
}

func dropAction(from protocol.StackRequestSlotInfo, n byte) protocol.StackRequestAction {
	return &protocol.DropStackRequestAction{Source: from, Count: n}
}

// failing is an action that is always refused.
func failing() protocol.StackRequestAction {
	return dropAction(protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerInventory}, Slot: 30, StackNetworkID: 99999}, 1)
}

func (r *revertTest) total() (n int) {
	for _, inv := range []*inventory.Inventory{r.s.inv, r.s.ui, r.s.offHand} {
		for _, it := range inv.Items() {
			n += it.Count()
		}
	}
	return n + r.dropped
}

func (r *revertTest) request(c dropHolder, actions ...protocol.StackRequestAction) (err error) {
	c.inv, c.dropped = r.s.inv, &r.dropped
	r.do(func(tx *world.Tx) {
		err = r.h.handleRequest(protocol.ItemStackRequest{RequestID: -1, Actions: actions}, r.s, tx, c)
	})
	return err
}

// However a request fails, the player has as many items after it as before.
func TestRefusedRequestKeepsItemCount(t *testing.T) {
	const hotbar, bag, combined, cursor, offhand = protocol.ContainerHotBar, protocol.ContainerInventory, protocol.ContainerCombinedHotBarAndInventory, protocol.ContainerCursor, protocol.ContainerOffhand
	for name, c := range map[string]struct {
		holder  dropHolder
		actions func(r *revertTest) []protocol.StackRequestAction
	}{
		"drop, then refused": {actions: func(r *revertTest) []protocol.StackRequestAction {
			return []protocol.StackRequestAction{dropAction(slotAt(hotbar, 0, r.s.inv), 64), failing()}
		}},
		"drop refused by the server": {holder: dropHolder{cancel: true}, actions: func(r *revertTest) []protocol.StackRequestAction {
			return []protocol.StackRequestAction{dropAction(slotAt(hotbar, 0, r.s.inv), 10)}
		}},
		"moved out of a slot under two numbers": {actions: func(r *revertTest) []protocol.StackRequestAction {
			first := slotAt(hotbar, 0, r.s.inv)
			second := first
			second.Container.ContainerID, second.StackNetworkID = bag, -1
			third := first
			third.Container.ContainerID, third.StackNetworkID = combined, -1
			_ = r.s.ui.SetItem(0, item.Stack{})
			to := slotAt(cursor, 0, r.s.ui)
			return []protocol.StackRequestAction{
				moveAction(first, to, 16),
				moveAction(second, slotAt(bag, 9, r.s.inv), 16),
				moveAction(third, slotAt(bag, 10, r.s.inv), 16),
				failing(),
			}
		}},
		"into the off hand": {actions: func(r *revertTest) []protocol.StackRequestAction {
			return []protocol.StackRequestAction{moveAction(slotAt(hotbar, 0, r.s.inv), protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: offhand}, Slot: 1}, 20), failing()}
		}},
	} {
		// The order of the revert once depended on the order of a map.
		for range 40 {
			r := newRevertTest(t)
			_ = r.s.inv.SetItem(0, item.NewStack(item.Diamond{}, 64))
			before := r.total()
			if err := r.request(c.holder, c.actions(r)...); err == nil {
				t.Fatalf("%s: not refused", name)
			}
			it, _ := r.s.inv.Item(0)
			if r.total() != before || it.Count() != 64 {
				t.Fatalf("%s: %d items became %d, %d left in the slot", name, before, r.total(), it.Count())
			}
		}
	}
}

// A drop that succeeds still leaves the slot and lands on the ground once.
func TestDropLeavesOnce(t *testing.T) {
	r := newRevertTest(t)
	_ = r.s.inv.SetItem(0, item.NewStack(item.Diamond{}, 64))
	if err := r.request(dropHolder{}, dropAction(slotAt(protocol.ContainerHotBar, 0, r.s.inv), 10)); err != nil {
		t.Fatal(err)
	}
	if it, _ := r.s.inv.Item(0); r.dropped != 10 || it.Count() != 54 {
		t.Errorf("dropped %d, left %d", r.dropped, it.Count())
	}
}

// A panic in the middle of a request puts the items back before the session ends and saves them.
func TestPanickingRequestIsReverted(t *testing.T) {
	r := newRevertTest(t)
	_ = r.s.inv.SetItem(0, item.NewStack(item.Diamond{}, 64))
	c := dropHolder{panic: true}
	c.inv, c.dropped = r.s.inv, &r.dropped
	var recovered any
	r.do(func(tx *world.Tx) {
		defer func() { recovered = recover() }()
		_ = r.h.handleRequest(protocol.ItemStackRequest{RequestID: -1, Actions: []protocol.StackRequestAction{
			moveAction(slotAt(protocol.ContainerHotBar, 0, r.s.inv), slotAt(protocol.ContainerInventory, 9, r.s.inv), 30),
			dropAction(protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerHotBar}, Slot: 0, StackNetworkID: -1}, 5),
		}}, r.s, tx, c)
	})
	if it, _ := r.s.inv.Item(0); recovered == nil || it.Count() != 64 || len(r.s.inv.Items()) != 1 {
		t.Errorf("recovered %v, left %d in %d stacks", recovered, it.Count(), len(r.s.inv.Items()))
	}
}

// payingWindow takes the player's first stack as payment while a move into it is refused, as a menu may.
type payingWindow struct {
	inventory.NopHandler
	bag *inventory.Inventory
}

func (p payingWindow) HandlePlace(c *inventory.Context, _ int, _ item.Stack) {
	_ = p.bag.SetItem(0, item.Stack{})
	c.Cancel()
}

// What a menu took during a request does not come back when the request is refused.
func TestRevertKeepsWhatAMenuTook(t *testing.T) {
	r := newRevertTest(t)
	_ = r.s.inv.SetItem(0, item.NewStack(item.Diamond{}, 64))
	window := inventory.New(54, nil)
	window.Handle(payingWindow{bag: r.s.inv})
	r.do(func(tx *world.Tx) {
		if err := r.s.OpenVirtualContainer(tx, cube.Pos{0, 64, 0}, "menu", window, nil, nil); err != nil {
			t.Error(err)
		}
		r.s.virtualContainer.ready = true
	})
	from := slotAt(protocol.ContainerHotBar, 0, r.s.inv)
	again := from
	again.StackNetworkID = -1
	if err := r.request(dropHolder{}, moveAction(from, slotAt(protocol.ContainerInventory, 9, r.s.inv), 4),
		moveAction(again, protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerLevelEntity}, Slot: 3}, 1)); err == nil {
		t.Fatal("not refused")
	}
	if n := r.total(); n != 4 {
		t.Errorf("%d items, want the 4 the menu did not take", n)
	}
}
