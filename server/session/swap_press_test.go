package session

import (
	"context"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// boundHolder is a player whose stacks named "bound" may not leave their own inventory.
type boundHolder struct {
	Controllable
	inv *inventory.Inventory
}

func (b boundHolder) AllowInventoryDestination(inv *inventory.Inventory, _ int, stack item.Stack) bool {
	return stack.CustomName() != "bound" || inv == b.inv
}

// buttonWindow is a window of buttons: it cancels every move and counts the presses.
type buttonWindow struct {
	inventory.NopHandler
	taken, denied int
}

func (b *buttonWindow) HandleTake(c *inventory.Context, _ int, _ item.Stack)  { c.Cancel(); b.taken++ }
func (b *buttonWindow) HandlePlace(c *inventory.Context, _ int, _ item.Stack) { c.Cancel() }
func (b *buttonWindow) HandleDeniedSwap(int)                                  { b.denied++ }

// A hotbar swap on a window of buttons presses once whatever the first hotbar slot holds, and moves
// nothing. In a real chest, or a window that takes items, a bound stack stays refused and presses nothing.
func TestDeniedSwapPressesWindowButton(t *testing.T) {
	w := world.New()
	defer w.Close()
	icon := item.NewStack(item.Diamond{}, 1).WithCustomName("icon")
	stacks := map[string]item.Stack{
		"empty": {}, "plain": item.NewStack(item.Apple{}, 3),
		"full":  item.NewStack(item.Apple{}, 64),
		"bound": item.NewStack(item.Stick{}, 1).WithCustomName("bound"),
	}
	err := w.Do(func(tx *world.Tx) {
		for name, held := range stacks {
			for _, kind := range []string{"buttons", "items", "chest"} {
				for _, windowFirst := range []bool{true, false} {
					s := &Session{br: world.DefaultBlockRegistry, packets: make(chan packet.Packet, 100), closeBackground: make(chan struct{}),
						inv: inventory.New(36, nil), ui: inventory.New(54, nil), offHand: inventory.New(1, nil)}
					window, buttons := inventory.New(27, nil), &buttonWindow{}
					_ = window.SetItem(5, icon)
					_ = s.inv.SetItem(0, held)
					if kind == "buttons" {
						window.Handle(buttons)
					}
					if kind == "chest" {
						s.openedWindow.Store(window)
						s.openedPos.Store(&cube.Pos{0, 64, 0})
						s.containerOpened.Store(true)
					} else {
						if err := s.OpenVirtualContainer(tx, cube.Pos{0, 64, 0}, "window", window, nil, nil); err != nil {
							t.Fatal(err)
						}
						s.virtualContainer.ready = true
					}
					h := &ItemStackRequestHandler{changes: map[byte]map[byte]changeInfo{}, responseChanges: map[int32]map[*inventory.Inventory]map[byte]responseChange{}}
					a := protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerLevelEntity}, Slot: 5, StackNetworkID: item_id(icon)}
					b := protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerHotBar}, Slot: 0, StackNetworkID: item_id(held)}
					if !windowFirst {
						a, b = b, a
					}
					swap := &protocol.SwapStackRequestAction{}
					swap.Source, swap.Destination = a, b
					err := h.handleSwap(swap, s, tx, boundHolder{inv: s.inv})

					inWindow, _ := window.Item(5)
					inBag, _ := s.inv.Item(0)
					moved := !inWindow.Equal(icon) || !inBag.Equal(held)
					wantMoved := kind != "buttons" && name != "bound"
					if moved != wantMoved || (err == nil) != wantMoved {
						t.Errorf("%s in %s (window first %v): moved %v, error %v", name, kind, windowFirst, moved, err)
					}
					presses, wantPresses := buttons.taken+buttons.denied, 0
					if kind == "buttons" {
						wantPresses = 1
					}
					if presses != wantPresses {
						t.Errorf("%s in %s (window first %v): %d presses, want %d", name, kind, windowFirst, presses, wantPresses)
					}
				}
			}
		}
	}).Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}

// A press as the client sends it: the request is refused, both slots go back to the client as they were, and
// no stack has moved, been copied or been lost, however often it is pressed.
func TestPressedButtonGoesBack(t *testing.T) {
	o := newOrderTest(t)
	o.s.inv, o.s.ui, o.s.offHand = inventory.New(36, nil), inventory.New(54, nil), inventory.New(1, nil)
	icon, pick := item.NewStack(item.Paper{}, 1).WithCustomName("§z"), item.NewStack(item.Pickaxe{Tier: item.ToolTierIron}, 1)
	window, buttons := inventory.New(54, nil), &buttonWindow{}
	_, _ = window.SetItem(4, icon), o.s.inv.SetItem(0, pick)
	window.Handle(buttons)
	o.do(func(tx *world.Tx) {
		if err := o.s.OpenVirtualContainer(tx, cube.Pos{0, 64, 0}, "menu", window, nil, nil); err != nil {
			t.Error(err)
		}
	})
	o.latency()
	h := &ItemStackRequestHandler{changes: map[byte]map[byte]changeInfo{}, responseChanges: map[int32]map[*inventory.Inventory]map[byte]responseChange{}}
	for n := 1; n <= 3; n++ {
		for len(o.s.packets) > 0 {
			<-o.s.packets
		}
		swap := &protocol.SwapStackRequestAction{}
		swap.Source = protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerLevelEntity}, Slot: 4, StackNetworkID: item_id(icon)}
		swap.Destination = protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerHotBar}, Slot: 0, StackNetworkID: item_id(pick)}
		o.do(func(tx *world.Tx) {
			_ = h.handleRequest(protocol.ItemStackRequest{RequestID: int32(-2*n - 1), Actions: []protocol.StackRequestAction{swap}}, o.s, tx, boundHolder{inv: o.s.inv})
		})
		refused, slots := 0, map[uint32]map[uint32]int32{}
		for len(o.s.packets) > 0 {
			switch pk := (<-o.s.packets).(type) {
			case *packet.ItemStackResponse:
				if pk.Responses[0].Status == protocol.ItemStackResponseStatusError {
					refused++
				}
			case *packet.InventorySlot:
				if slots[pk.WindowID] == nil {
					slots[pk.WindowID] = map[uint32]int32{}
				}
				slots[pk.WindowID][pk.Slot] = pk.NewItem.StackNetworkID
			}
		}
		if refused != 1 || slots[o.s.openedWindowID.Load()][4] != item_id(icon) || slots[protocol.WindowIDInventory][0] != item_id(pick) {
			t.Errorf("press %d: refused %d, sent %v", n, refused, slots)
		}
		if buttons.taken != n {
			t.Errorf("%d presses counted, want %d", buttons.taken, n)
		}
		inWindow, _ := window.Item(4)
		inBag, _ := o.s.inv.Item(0)
		if !inWindow.Equal(icon) || !inBag.Equal(pick) || len(window.Items()) != 1 || len(o.s.inv.Items()) != 1 {
			t.Error("a stack moved", inWindow, inBag, window.Items(), o.s.inv.Items())
		}
	}
}

// A menu that still waits to be opened asks for the answer once it is open.
func TestSyncWaitsForTheMenu(t *testing.T) {
	o, closed, ran := newOrderTest(t), 0, 0
	o.open(&closed)
	o.do(func(tx *world.Tx) { o.s.SyncVirtualContainer(tx, func(*world.Tx) { ran++ }) })
	o.latency()
	o.do(func(tx *world.Tx) {
		menu := o.s.virtualContainer
		if ran != 0 || !menu.ready || menu.syncToken == 0 {
			t.Error("not asked once open", ran, menu.ready)
		}
		_ = (&virtualContainerLatencyHandler{}).Handle(&packet.NetworkStackLatency{Timestamp: menu.syncToken}, o.s, tx, nil)
		if ran != 1 {
			t.Error("on the answer", ran)
		}
	})
}
