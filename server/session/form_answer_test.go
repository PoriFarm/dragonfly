package session

import (
	"context"
	"log/slog"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/player/form"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// countForm counts its answers.
type countForm struct{ answers *int }

func (countForm) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
func (f countForm) SubmitJSON([]byte, form.Submitter, *world.Tx) error {
	*f.answers++
	return nil
}

// Enter pressed twice within a frame answers a form twice (2026-12-25 client check): the second answer
// is dropped without disconnecting anybody or doing the form's work again. An answer to a form that was
// never sent is still an error.
func TestSecondFormAnswerIsDropped(t *testing.T) {
	h := &ModalFormResponseHandler{forms: map[uint32]form.Form{}}
	s := &Session{packets: make(chan packet.Packet, 200), closeBackground: make(chan struct{}), handlers: map[uint32]packetHandler{packet.IDModalFormResponse: h}}
	s.conf.Log = slog.New(slog.DiscardHandler)
	answer := func(id uint32) error {
		return h.Handle(&packet.ModalFormResponse{FormID: id, ResponseData: protocol.Option([]byte("0"))}, s, nil, nil)
	}
	n := 0
	s.SendForm(countForm{&n})
	for range 3 {
		if err := answer(1); err != nil || n != 1 {
			t.Fatalf("answered %d times: %v", n, err)
		}
	}
	if s.FormOpen() {
		t.Error("the answered form still counts as open")
	}
	// Late, with the next form open: that one is untouched.
	s.SendForm(countForm{&n})
	if err := answer(1); err != nil || n != 1 || !s.FormOpen() {
		t.Fatalf("a late answer reached the next form: %d, %v", n, err)
	}
	if err := answer(2); err != nil || n != 2 {
		t.Fatalf("the next form was not answered: %d, %v", n, err)
	}
	for _, id := range []uint32{0, 3, 99} {
		if answer(id) == nil {
			t.Errorf("an answer to form %d, never sent, was taken", id)
		}
	}
	// A form given up because too many were open is dropped the same way.
	for range 12 {
		s.SendForm(countForm{&n})
	}
	for id := uint32(3); id <= 14; id++ {
		if err := answer(id); err != nil {
			t.Errorf("form %d: %v", id, err)
		}
	}
	// Only so many are remembered.
	for range formsOver {
		s.SendForm(countForm{&n})
		if err := answer(h.currentID.Load()); err != nil {
			t.Fatal(err)
		}
	}
	if answer(1) == nil {
		t.Error("forms are remembered for ever")
	}
}

// A window has no such trouble: a second press that arrives once the first closed it is refused, and
// closing it twice is no error either.
func TestSecondWindowPressIsRefused(t *testing.T) {
	w := world.New()
	defer w.Close()
	icon := item.NewStack(item.Diamond{}, 1).WithCustomName("icon")
	if err := w.Do(func(tx *world.Tx) {
		s := &Session{br: world.DefaultBlockRegistry, packets: make(chan packet.Packet, 200), closeBackground: make(chan struct{}),
			inv: inventory.New(36, nil), ui: inventory.New(54, nil), offHand: inventory.New(1, nil)}
		s.conf.Log = slog.New(slog.DiscardHandler)
		window, buttons := inventory.New(27, nil), &buttonWindow{}
		_ = window.SetItem(5, icon)
		window.Handle(buttons)
		if err := s.OpenVirtualContainer(tx, cube.Pos{0, 64, 0}, "window", window, nil, func(tx *world.Tx) { s.closeCurrentContainer(tx, false) }); err != nil {
			t.Fatal(err)
		}
		s.virtualContainer.ready = true
		h := &ItemStackRequestHandler{changes: map[byte]map[byte]changeInfo{}, responseChanges: map[int32]map[*inventory.Inventory]map[byte]responseChange{}}
		take := &protocol.TakeStackRequestAction{}
		take.Count = 1
		take.Source = protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerLevelEntity}, Slot: 5, StackNetworkID: item_id(icon)}
		take.Destination = protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerHotBar}, Slot: 0}
		pk := &packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -1, Actions: []protocol.StackRequestAction{take}}}}
		for range 3 {
			if err := h.Handle(pk, s, tx, boundHolder{inv: s.inv}); err != nil {
				t.Fatal(err)
			}
		}
		if buttons.taken != 1 {
			t.Errorf("pressed %d times", buttons.taken)
		}
		if got, _ := s.inv.Item(0); !got.Empty() {
			t.Error("the icon left the window")
		}
	}).Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}
