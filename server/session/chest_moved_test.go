package session

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// TestChestMoveIsMarked: a request that moves an item between a chest and the bag marks the chest, so that both are
// stored together (world.Tx.MarkMoved). One within the bag does not.
func TestChestMoveIsMarked(t *testing.T) {
	o, pos := newRevertTest(t), cube.Pos{2, 70, 2}
	o.do(func(tx *world.Tx) {
		tx.SetBlock(pos, block.NewChest(), nil)
		tx.SaveMoved()
		chest := tx.Block(pos).(block.Chest).Inventory(tx, pos)
		_ = chest.SetItem(0, item.NewStack(item.Diamond{}, 5))
		_ = o.s.inv.SetItem(0, item.NewStack(item.Diamond{}, 5))
		o.s.openedPos.Store(&pos)
		o.s.openedWindow.Store(chest)
		o.s.containerOpened.Store(true)
		set := func(container byte, slot byte) {
			o.h.setItemInSlot(protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: container}, Slot: slot}, item.NewStack(item.Diamond{}, 2), o.s, tx)
		}
		set(protocol.ContainerInventory, 1)
		if tx.Moved() {
			t.Error("a move within the bag was marked")
		}
		set(protocol.ContainerLevelEntity, 1)
		if !tx.Moved() {
			t.Error("a move into the chest was not marked")
		}
		o.s.containerOpened.Store(false)
	})
}
