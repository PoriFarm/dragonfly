package session

import (
	"strings"
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// mergeHolder refuses every merge and counts how often it was asked.
type mergeHolder struct {
	boundHolder
	asked *int
}

func (m mergeHolder) AllowMerge(_, _ item.Stack) bool { *m.asked++; return false }

// A merge the game refuses leaves both stacks where they were, in the anvil and in the grindstone, renamed
// or not. One stack alone asks nobody.
func TestRefusedMergeKeepsBoth(t *testing.T) {
	pick := item.NewStack(item.Pickaxe{Tier: item.ToolTierIron}, 1).Damage(20)
	pos := cube.Pos{0, 64, 0}
	for name, c := range map[string]struct {
		b     world.Block
		slots [2]int
		run   func(r *revertTest, tx *world.Tx, c Controllable) error
	}{
		"anvil": {block.Anvil{}, [2]int{anvilInputSlot, anvilMaterialSlot}, func(r *revertTest, tx *world.Tx, c Controllable) error {
			return r.h.handleCraftRecipeOptional(&protocol.CraftRecipeOptionalStackRequestAction{}, r.s, []string{"새 이름"}, c, tx)
		}},
		"grindstone": {block.Grindstone{}, [2]int{grindstoneFirstInputSlot, grindstoneSecondInputSlot}, func(r *revertTest, tx *world.Tx, c Controllable) error {
			return r.h.handleGrindstoneCraft(r.s, tx, c)
		}},
	} {
		r, asked := newRevertTest(t), 0
		for _, slot := range c.slots {
			_ = r.s.ui.SetItem(slot, pick)
		}
		r.s.containerOpened.Store(true)
		r.s.openedPos.Store(&pos)
		r.do(func(tx *world.Tx) {
			tx.SetBlock(pos, c.b, nil)
			err := c.run(r, tx, mergeHolder{boundHolder{inv: r.s.inv}, &asked})
			if err == nil || !strings.Contains(err.Error(), "merge cancelled") {
				t.Errorf("%s: %v", name, err)
			}
		})
		if asked != 1 {
			t.Errorf("%s: asked %d times", name, asked)
		}
		for _, slot := range c.slots {
			if it, _ := r.s.ui.Item(slot); !it.Equal(pick) {
				t.Errorf("%s: slot %d holds %v", name, slot, it)
			}
		}
	}
}
