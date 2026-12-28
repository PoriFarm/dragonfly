package session

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

type writer struct {
	Controllable
	pos    mgl64.Vec3
	dead   bool
	edited *string
}

func (w writer) Position() mgl64.Vec3                       { return w.pos }
func (w writer) EyeHeight() float64                         { return 1.62 }
func (w writer) GameMode() world.GameMode                   { return world.GameModeSurvival }
func (w writer) Dead() bool                                 { return w.dead }
func (w writer) H() *world.EntityHandle                     { return nil }
func (w writer) EditSign(_ cube.Pos, front, _ string) error { *w.edited = front; return nil }

// An edit that comes too late or is too long is dropped and the block shown as it is; the player stays connected.
func TestRefusedEditsKeepPlayer(t *testing.T) {
	o := newOrderTest(t)
	o.s.conf.Log, o.s.inv = slog.New(slog.DiscardHandler), inventory.New(36, nil)
	pos, bp := cube.Pos{0, 64, 0}, protocol.BlockPos{0, 64, 0}
	long, korean := strings.Repeat("a", 257), strings.Repeat("가", 256)
	for name, c := range map[string]struct {
		at     mgl64.Vec3
		dead   bool
		text   string
		edited bool
		resent bool
	}{
		"near":     {mgl64.Vec3{1, 64, 1}, false, "hi", true, false},
		"korean":   {mgl64.Vec3{1, 64, 1}, false, korean, true, false},
		"too long": {mgl64.Vec3{1, 64, 1}, false, long, false, true},
		"moved":    {mgl64.Vec3{20, 64, 1}, false, "hi", false, true},
		"dead":     {mgl64.Vec3{1, 64, 1}, true, "hi", false, true},
		"far":      {mgl64.Vec3{500, 64, 1}, false, "hi", false, false},
	} {
		o.do(func(tx *world.Tx) {
			tx.SetBlock(pos, block.Sign{}, nil)
			for len(o.s.packets) > 0 {
				<-o.s.packets
			}
			var got string
			side := func(s string) map[string]any { return map[string]any{"Text": s} }
			err := BlockActorDataHandler{}.Handle(&packet.BlockActorData{Position: bp, NBTData: map[string]any{"id": "Sign", "FrontText": side(c.text), "BackText": side("")}},
				o.s, tx, writer{pos: c.at, dead: c.dead, edited: &got})
			if err != nil || (got == c.text) != c.edited || (len(o.s.packets) > 0) != c.resent {
				t.Errorf("%s: err %v, edited %v, %d packets", name, err, got != "", len(o.s.packets))
			}
		})
	}
	o.do(func(tx *world.Tx) {
		if err := (LecternUpdateHandler{}).Handle(&packet.LecternUpdate{Position: bp}, o.s, tx, writer{pos: mgl64.Vec3{1, 64, 1}}); err != nil {
			t.Error("lectern gone:", err)
		}
		_ = o.s.inv.SetItem(1, item.NewStack(item.BookAndQuill{}, 1))
		for slot, pk := range map[int32]*packet.BookEdit{0: {Text: "moved"}, 1: {Text: long}} {
			pk.InventorySlot, pk.ActionType = slot, packet.BookActionReplacePage
			if err := (BookEditHandler{}).Handle(pk, o.s, tx, nil); err != nil {
				t.Error("book:", err)
			}
		}
		if it, _ := o.s.inv.Item(1); len(it.Item().(item.BookAndQuill).Pages) != 0 {
			t.Error("a page too long was written")
		}
	})
}
